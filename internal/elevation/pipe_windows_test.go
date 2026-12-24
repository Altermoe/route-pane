package elevation

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func testID() string {
	var id [idSize]byte
	rand.Read(id[:])
	return hex.EncodeToString(id[:])
}

func TestLaunchRequestsConsentForSameExecutable(t *testing.T) {
	id := testID()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	_, err = launch(id, func(info *shellExecuteInfo) error {
		str := windows.UTF16PtrToString
		if str(info.verb) != "runas" || str(info.file) != exe ||
			str(info.arguments) != "-route-helper="+id || info.mask&0x40 == 0 || info.show != windows.SW_HIDE {
			t.Fatal("unexpected elevation arguments")
		}
		return windows.ERROR_CANCELLED
	})
	if !errors.Is(err, ErrCancelled) {
		t.Fatalf("UAC cancellation: %v", err)
	}
	if _, err := launch(id, func(*shellExecuteInfo) error { return nil }); !errors.Is(err, windows.ERROR_INVALID_HANDLE) {
		t.Fatalf("missing process handle: %v", err)
	}
}

func testPipe(t *testing.T) (string, windows.Handle) {
	t.Helper()
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	id := testID()
	h, err := createPipe(id, user.User.Sid.String())
	if err != nil {
		t.Fatal(err)
	}
	return id, h
}

func processHandle(t *testing.T, pid int) windows.Handle {
	t.Helper()
	proc, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { windows.CloseHandle(proc) })
	return proc
}

// Launch only the ordinary Go test binary. This path does not invoke runas
// or call any routing code, even on an elevated CI runner.
func TestPipeExchange(t *testing.T) {
	if id := os.Getenv("ROUTEPANE_ECHO_TEST"); id != "" {
		rejected := os.Getenv("ROUTEPANE_WRONG_PID") == "true"
		err := serveOne(id, func(b []byte) []byte {
			if rejected {
				t.Fatal("request sent before authenticating the client")
			}
			return bytes.ToUpper(b)
		})
		if err != nil && !rejected {
			t.Fatal(err)
		}
		return
	}
	t.Run("accepted", func(t *testing.T) { testExchange(t, false) })
	t.Run("wrong pid", func(t *testing.T) { testExchange(t, true) })
}

func testExchange(t *testing.T, wrongPID bool) {
	id, h := testPipe(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-test.run=^TestPipeExchange$")
	cmd.Env = append(os.Environ(), "ROUTEPANE_ECHO_TEST="+id)
	if wrongPID {
		cmd.Env = append(cmd.Env, "ROUTEPANE_WRONG_PID=true")
	}
	var out bytes.Buffer
	cmd.Stderr, cmd.Stdout = &out, &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pid := cmd.Process.Pid
	if wrongPID {
		pid = os.Getpid()
	}
	request := bytes.Repeat([]byte("a"), maxMessage)
	response, err := exchange(h, processHandle(t, pid), request)
	if childErr := cmd.Wait(); childErr != nil {
		t.Fatalf("child failed: %v, %s", childErr, out.String())
	}
	if wrongPID {
		if !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
			t.Fatalf("wrong PID accepted: %v", err)
		}
		return
	}
	if err != nil || !bytes.Equal(response, bytes.ToUpper(request)) {
		t.Fatalf("round trip: %v, received %d bytes", err, len(response))
	}
}

func TestRejectInvalidPipeOrPrivileges(t *testing.T) {
	for _, id := range []string{"", "123", strings.Repeat("x", idSize*2), testID() + " -port=1", "..\\other"} {
		if _, err := pipeName(id); err == nil {
			t.Fatalf("accepted %q", id)
		}
	}
	if verifyImage(uint32(os.Getppid())) == nil {
		t.Fatal("accepted a different process image")
	}
	if !windows.GetCurrentProcessToken().IsElevated() {
		if err := Serve(testID(), nil); !errors.Is(err, windows.ERROR_ELEVATION_REQUIRED) {
			t.Fatalf("ordinary helper: %v", err)
		}
	}
}

func TestPipeRestrictedToAdministrators(t *testing.T) {
	id := testID()
	pipe, err := createPipe(id, "BA")
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(pipe)
	if other, err := createPipe(id, "BA"); err == nil {
		windows.CloseHandle(other)
		t.Fatal("second pipe instance created")
	}
	if !windows.GetCurrentProcessToken().IsElevated() {
		if err := serveOne(id, nil); !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
			t.Fatalf("ordinary client: %v", err)
		}
	}
}

func TestLostReceipt(t *testing.T) {
	id, h := testPipe(t)
	done := make(chan error, 1)
	go func() {
		done <- serveOne(id, func([]byte) []byte { return nil })
	}()
	_, err := exchange(h, processHandle(t, os.Getpid()), []byte("write"))
	if sendErr := <-done; !errors.Is(sendErr, windows.ERROR_INVALID_DATA) || !errors.Is(err, ErrUncertain) {
		t.Fatalf("missing response: %v, %v", sendErr, err)
	}
}

func TestPipeReadDeadline(t *testing.T) {
	id, h := testPipe(t)
	name, _ := pipeName(id)
	client, err := windows.CreateFile(name, clientAccess, 0, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OVERLAPPED, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(client)
	if err := connect(h, windows.CurrentProcess()); err != nil {
		t.Fatal(err)
	}
	f := os.NewFile(uintptr(h), "test")
	defer f.Close()
	if _, err := readFrame(f, 20*time.Millisecond); !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("read timeout: %v", err)
	}
}
