// Package elevation exchanges one request and one result with an elevated
// copy of RoutePane. Neither endpoint listens for subsequent commands.
package elevation

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	HelperFlag = "route-helper"
	idSize     = 16
	maxMessage = 64 << 10
	handshake  = 15 * time.Second
	// Allow the service to finish its bounded PowerShell/netsh checks and rollback.
	resultTimeout = 2 * time.Minute
	// Avoid GENERIC_WRITE, which includes FILE_CREATE_PIPE_INSTANCE.
	clientAccess = windows.FILE_GENERIC_READ | windows.FILE_WRITE_DATA
)

var (
	ErrCancelled    = errors.New("已取消 Windows 授权，未更改路由。")
	ErrUncertain    = errors.New("未能确认写入结果，请先刷新路由表并核对备份。")
	serverSessionID = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetNamedPipeServerSessionId")
)

// Run requests Windows consent once. Only the random pipe ID goes on the
// command line. Open the first and only instance before disclosing the ID.
func Run(request []byte) ([]byte, error) {
	if len(request) == 0 || len(request) > maxMessage {
		return nil, windows.ERROR_INVALID_DATA
	}
	var nonce [idSize]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return nil, err
	}
	id := hex.EncodeToString(nonce[:])
	// Built-in Administrators includes an alternate account used at UAC.
	pipe, err := createPipe(id, "BA")
	if err != nil {
		return nil, err
	}
	child, err := launch(id, execute)
	if err != nil {
		windows.CloseHandle(pipe)
		return nil, err
	}
	defer windows.CloseHandle(child)
	return exchange(pipe, child, request)
}

func pipeName(id string) (*uint16, error) {
	if len(id) != idSize*2 {
		return nil, windows.ERROR_INVALID_NAME
	}
	if _, err := hex.DecodeString(id); err != nil {
		return nil, windows.ERROR_INVALID_NAME
	}
	return windows.UTF16PtrFromString("\\\\.\\pipe\\RoutePane-" + id)
}

func createPipe(id, sid string) (windows.Handle, error) {
	name, err := pipeName(id)
	if err != nil {
		return 0, err
	}
	sd, err := windows.SecurityDescriptorFromString(fmt.Sprintf("D:P(A;;0x%x;;;%s)", clientAccess, sid))
	if err != nil {
		return 0, err
	}
	sa := windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(sa))
	return windows.CreateNamedPipe(name, windows.PIPE_ACCESS_DUPLEX|windows.FILE_FLAG_OVERLAPPED|windows.FILE_FLAG_FIRST_PIPE_INSTANCE,
		windows.PIPE_REJECT_REMOTE_CLIENTS, 1, maxMessage+4, maxMessage+4, 0, &sa)
}

// Wait for the connection or an early child exit. Never reconnect to a
// different client, even if a process beats the real helper to the pipe.
func connect(pipe, child windows.Handle) error {
	event, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(event)
	ov := &windows.Overlapped{HEvent: event}
	switch err := windows.ConnectNamedPipe(pipe, ov); err {
	case nil, windows.ERROR_PIPE_CONNECTED:
		return nil
	case windows.ERROR_IO_PENDING:
		var n uint32
		result, err := windows.WaitForMultipleObjects([]windows.Handle{event, child}, false, uint32(handshake.Milliseconds()))
		if err != nil || result != windows.WAIT_OBJECT_0 {
			// Drain the pending operation before releasing ov and its event.
			windows.CancelIoEx(pipe, ov)
			windows.GetOverlappedResult(pipe, ov, &n, true)
			if err != nil {
				return err
			}
			return windows.ERROR_PIPE_NOT_CONNECTED
		}
		return windows.GetOverlappedResult(pipe, ov, &n, true)
	default:
		return err
	}
}

// exchange takes ownership of pipe. The child handle remains open through
// the response, so the PID cannot be reused during the exchange.
func exchange(pipe, child windows.Handle, request []byte) ([]byte, error) {
	if err := connect(pipe, child); err != nil {
		windows.CloseHandle(pipe)
		return nil, err
	}
	f := os.NewFile(uintptr(pipe), "RoutePane")
	defer f.Close()
	pid, err := windows.GetProcessId(child)
	if err != nil {
		return nil, err
	}
	var client uint32
	if err := windows.GetNamedPipeClientProcessId(pipe, &client); err != nil || client != pid {
		return nil, windows.ERROR_ACCESS_DENIED
	}
	if err := writeFrame(f, request); err != nil {
		return nil, ErrUncertain
	}
	response, err := readFrame(f, resultTimeout)
	if err != nil {
		return nil, ErrUncertain
	}
	return response, nil
}

// Serve is the entire elevated lifetime. The handler must independently
// validate its input and the live routing state before changing anything.
func Serve(pipeID string, handler func([]byte) []byte) error {
	if !windows.GetCurrentProcessToken().IsElevated() {
		return windows.ERROR_ELEVATION_REQUIRED
	}
	return serveOne(pipeID, handler)
}

func serveOne(id string, handler func([]byte) []byte) error {
	name, err := pipeName(id)
	if err != nil {
		return err
	}
	const flags = windows.FILE_FLAG_OVERLAPPED | windows.SECURITY_SQOS_PRESENT | windows.SECURITY_ANONYMOUS
	pipe, err := windows.CreateFile(name, clientAccess, 0, nil, windows.OPEN_EXISTING, flags, 0)
	if err != nil {
		return err
	}
	f := os.NewFile(uintptr(pipe), "RoutePane")
	defer f.Close()
	// Check the pipe's session directly. Asking for the server process's
	// session by PID requires additional rights across user accounts.
	var here, there uint32
	if err := windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &here); err != nil {
		return err
	}
	if ok, _, _ := serverSessionID.Call(uintptr(pipe), uintptr(unsafe.Pointer(&there))); ok == 0 || here != there {
		return windows.ERROR_ACCESS_DENIED
	}
	var pid uint32
	if err := windows.GetNamedPipeServerProcessId(pipe, &pid); err != nil {
		return err
	}
	if err := verifyImage(pid); err != nil {
		return err
	}
	request, err := readFrame(f, handshake)
	if err != nil {
		return err
	}
	return writeFrame(f, handler(request))
}

func verifyImage(pid uint32) error {
	parent, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(parent)
	// Compare native paths to avoid per-user drive mappings.
	image := func(process windows.Handle) (string, error) {
		buf := make([]uint16, 32768)
		n := uint32(len(buf))
		if err := windows.QueryFullProcessImageName(process, windows.PROCESS_NAME_NATIVE, &buf[0], &n); err != nil {
			return "", err
		}
		return windows.UTF16ToString(buf[:n]), nil
	}
	self, err := image(windows.CurrentProcess())
	if err != nil {
		return err
	}
	if peer, err := image(parent); err != nil || peer != self {
		return windows.ERROR_ACCESS_DENIED
	}
	return nil
}

// Go's poller supplies deadlines on handles opened with FILE_FLAG_OVERLAPPED.
func writeFrame(f *os.File, data []byte) error {
	if len(data) == 0 || len(data) > maxMessage {
		return windows.ERROR_INVALID_DATA
	}
	if err := f.SetWriteDeadline(time.Now().Add(handshake)); err != nil {
		return err
	}
	frame := make([]byte, 4+len(data))
	binary.LittleEndian.PutUint32(frame, uint32(len(data)))
	copy(frame[4:], data)
	_, err := f.Write(frame)
	return err
}

func readFrame(f *os.File, timeout time.Duration) ([]byte, error) {
	if err := f.SetReadDeadline(time.Now().Add(timeout)); err != nil {
		return nil, err
	}
	var header [4]byte
	if _, err := io.ReadFull(f, header[:]); err != nil {
		return nil, err
	}
	n := binary.LittleEndian.Uint32(header[:])
	if n == 0 || n > maxMessage {
		return nil, windows.ERROR_INVALID_DATA
	}
	data := make([]byte, n)
	_, err := io.ReadFull(f, data)
	return data, err
}
