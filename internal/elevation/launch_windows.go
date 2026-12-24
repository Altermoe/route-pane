package elevation

import (
	"os"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// SHELLEXECUTEINFOW. ShellExecuteW does not return the child process handle
// needed to authenticate the client of our pipe.
type shellExecuteInfo struct {
	size, mask                       uint32
	window                           windows.Handle
	verb, file, arguments, directory *uint16
	show                             int32
	instance, idList                 windows.Handle
	class                            *uint16
	classKey                         windows.Handle
	hotKey                           uint32
	icon, process                    windows.Handle
}

var shellExecuteEx = windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteExW")

func execute(info *shellExecuteInfo) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED|windows.COINIT_DISABLE_OLE1DDE)
	if err != nil && err != syscall.Errno(windows.S_FALSE) {
		return err
	}
	defer windows.CoUninitialize()
	if ok, _, err := shellExecuteEx.Call(uintptr(unsafe.Pointer(info))); ok == 0 {
		return err
	}
	return nil
}

func launch(id string, run func(*shellExecuteInfo) error) (windows.Handle, error) {
	exe, err := os.Executable()
	if err != nil {
		return 0, err
	}
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return 0, err
	}
	const (
		noCloseProcess = 0x40
		noAsync        = 0x100
		noErrorUI      = 0x400
	)
	info := shellExecuteInfo{mask: noCloseProcess | noAsync | noErrorUI, show: windows.SW_HIDE}
	info.size = uint32(unsafe.Sizeof(info))
	info.verb, _ = windows.UTF16PtrFromString("runas")
	info.file, _ = windows.UTF16PtrFromString(exe)
	info.directory, _ = windows.UTF16PtrFromString(dir)
	info.arguments, _ = windows.UTF16PtrFromString("-" + HelperFlag + "=" + id)

	if err := run(&info); err != nil {
		if err == windows.ERROR_CANCELLED {
			return 0, ErrCancelled
		}
		return 0, err
	}
	if info.process == 0 || info.process == windows.InvalidHandle {
		return 0, windows.ERROR_INVALID_HANDLE
	}
	return info.process, nil
}
