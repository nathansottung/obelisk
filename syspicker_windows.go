//go:build windows && !guionly

package main

// syspicker_windows.go — the Windows system dialog: IFileOpenDialog with
// pick-folders (or a file), called through COM. No cgo and no script: the start
// folder reaches the dialog as a shell item made by SHCreateItemFromParsingName,
// never as command text.
//
// The dialog runs in a child copy of Obelisk (pickerChildArg, syspicker_run.go), not
// in the server: showing it loads many DLLs, including third-party shell extensions,
// and a crash there must not end a build in progress. The server starts the child
// with no console window, reads one JSON line, and on cancel kills it and waits.
// A child that crashes or says nothing means "not available". In the child, COM runs
// on the main goroutine locked to its thread, and the dialog has a small top-most
// owner window so it opens in front of the browser.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	modOle32   = windows.NewLazySystemDLL("ole32.dll")
	modShell32 = windows.NewLazySystemDLL("shell32.dll")
	modUser32  = windows.NewLazySystemDLL("user32.dll")

	procCoInitializeEx     = modOle32.NewProc("CoInitializeEx")
	procCoUninitialize     = modOle32.NewProc("CoUninitialize")
	procCoCreateInstance   = modOle32.NewProc("CoCreateInstance")
	procCoTaskMemFree      = modOle32.NewProc("CoTaskMemFree")
	procSHCreateItemParse  = modShell32.NewProc("SHCreateItemFromParsingName")
	procCreateWindowExW    = modUser32.NewProc("CreateWindowExW")
	procDestroyWindow      = modUser32.NewProc("DestroyWindow")
	procShowWindow         = modUser32.NewProc("ShowWindow")
	procGetProcWindowStn   = modUser32.NewProc("GetProcessWindowStation")
	procGetUserObjectInfoW = modUser32.NewProc("GetUserObjectInformationW")
)

var (
	clsidFileOpenDialog = windows.GUID{Data1: 0xDC1C5A9C, Data2: 0xE88A, Data3: 0x4DDE, Data4: [8]byte{0xA5, 0xA1, 0x60, 0xF8, 0x2A, 0x20, 0xAE, 0xF7}}
	iidFileOpenDialog   = windows.GUID{Data1: 0xD57C7288, Data2: 0xD4AD, Data3: 0x4768, Data4: [8]byte{0xBE, 0x02, 0x9D, 0x96, 0x95, 0x32, 0xD9, 0x60}}
	iidShellItem        = windows.GUID{Data1: 0x43826D1E, Data2: 0xE718, Data3: 0x42EE, Data4: [8]byte{0xBC, 0x55, 0xA1, 0xE2, 0x61, 0xC3, 0x7B, 0xFE}}
)

const (
	coinitApartmentThreaded = 0x2
	clsctxInprocServer      = 0x1

	fosNoChangeDir     = 0x8
	fosPickFolders     = 0x20
	fosForceFileSystem = 0x40
	fosPathMustExist   = 0x800
	fosFileMustExist   = 0x1000

	sigdnFileSysPath = 0x80058000

	hresultCancelled = 0x800704C7 // HRESULT_FROM_WIN32(ERROR_CANCELLED)

	wsPopup        = 0x80000000
	wsExTopmost    = 0x00000008
	wsExToolWindow = 0x00000080
	swShowNoActive = 4
	uoiFlags       = 1
	wsfVisible     = 0x0001
)

// vtbl calls method number idx of the COM object at obj, with up to two arguments
// (pass 0 for an unused one). An argument may be the address of a local, written as
// uintptr(unsafe.Pointer(&x)) in the call itself: //go:uintptrescapes keeps what it
// points to alive and in place until the call returns, which a uintptr alone does
// not when the Go stack grows. The directive needs the function not to be inlined,
// and fixed arguments (a variadic slice would hold stale addresses).
//
//go:uintptrescapes
//go:noinline
func vtbl(obj unsafe.Pointer, idx uintptr, a1, a2 uintptr) uintptr {
	vt := *(*unsafe.Pointer)(obj)
	fn := *(*uintptr)(unsafe.Add(vt, idx*unsafe.Sizeof(uintptr(0))))
	r, _, _ := syscall.SyscallN(fn, uintptr(obj), a1, a2)
	return r
}

// dialogOptions reads the dialog's option flags (IFileDialog::GetOptions).
func dialogOptions(dlg unsafe.Pointer) (uint32, error) {
	var opts uint32
	if r := vtbl(dlg, 10, uintptr(unsafe.Pointer(&opts)), 0); int32(r) < 0 {
		return 0, fmt.Errorf("the dialog options could not be read (0x%08X)", uint32(r))
	}
	return opts, nil
}

// dialogFlags is the option set for a folder or a file dialog, on top of the
// defaults. FOS_NOCHANGEDIR keeps the process's current folder where it was.
func dialogFlags(base uint32, file bool) uint32 {
	if file {
		return base | fosNoChangeDir | fosForceFileSystem | fosFileMustExist
	}
	return base | fosNoChangeDir | fosPickFolders | fosForceFileSystem | fosPathMustExist
}

func comRelease(obj unsafe.Pointer) {
	if obj != nil {
		vtbl(obj, 2, 0, 0)
	}
}

// platformPickerFacts: the Windows session is a desktop session when this
// process's window station is the visible one. A service (session 0) or an SSH
// login has a window station that is not visible, so no dialog is offered there.
func platformPickerFacts() (session, wsl, remote bool, tool string) {
	h, _, _ := procGetProcWindowStn.Call()
	if h == 0 {
		return false, false, false, ""
	}
	var info struct{ Inherit, Reserved, Flags uint32 }
	var n uint32
	r, _, _ := procGetUserObjectInfoW.Call(h, uoiFlags, uintptr(unsafe.Pointer(&info)), unsafe.Sizeof(info), uintptr(unsafe.Pointer(&n)))
	if r == 0 || info.Flags&wsfVisible == 0 {
		return false, false, false, ""
	}
	return true, false, false, "native"
}

// systemDialog runs the dialog in a child copy of this program and returns the path.
func systemDialog(ctx context.Context, tool string, file bool, start string) (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("%w: %v", errPickerUnavailable, err)
	}
	cmd := helperCommandContext(ctx, exe, pickerChildArg)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	return runChildDialog(ctx, cmd, file, start)
}

// nativeDialog is what the child runs: the dialog itself, on this thread.
func nativeDialog(file bool, start string) (string, error) {
	runtime.LockOSThread()
	return runWinDialog(file, start)
}

func runWinDialog(file bool, start string) (string, error) {
	hr, _, _ := procCoInitializeEx.Call(0, coinitApartmentThreaded)
	if int32(hr) < 0 {
		return "", fmt.Errorf("COM did not start (0x%08X)", uint32(hr))
	}
	defer procCoUninitialize.Call()

	var dlg unsafe.Pointer
	hr, _, _ = procCoCreateInstance.Call(uintptr(unsafe.Pointer(&clsidFileOpenDialog)), 0, clsctxInprocServer,
		uintptr(unsafe.Pointer(&iidFileOpenDialog)), uintptr(unsafe.Pointer(&dlg)))
	if int32(hr) < 0 || dlg == nil {
		return "", fmt.Errorf("the dialog could not be created (0x%08X)", uint32(hr))
	}
	defer comRelease(dlg)

	// The owner: a zero-size top-most tool window, so the dialog (always above its
	// owner) opens in front of the browser and has no taskbar button of its own.
	cls, _ := windows.UTF16PtrFromString("STATIC")
	owner, _, _ := procCreateWindowExW.Call(wsExTopmost|wsExToolWindow, uintptr(unsafe.Pointer(cls)), 0, wsPopup, 0, 0, 0, 0, 0, 0, 0, 0)
	runtime.KeepAlive(cls)
	if owner != 0 {
		defer procDestroyWindow.Call(owner)
		procShowWindow.Call(owner, swShowNoActive)
	}

	opts, err := dialogOptions(dlg)
	if err != nil {
		return "", err
	}
	if r := vtbl(dlg, 9, uintptr(dialogFlags(opts, file)), 0); int32(r) < 0 { // SetOptions
		return "", fmt.Errorf("the dialog options could not be set (0x%08X)", uint32(r))
	}
	title := "Choose a folder"
	if file {
		title = "Choose a file"
	}
	if t, err := windows.UTF16PtrFromString(title); err == nil {
		vtbl(dlg, 17, uintptr(unsafe.Pointer(t)), 0) // SetTitle
		runtime.KeepAlive(t)
	}
	if start != "" {
		if sp, err := windows.UTF16PtrFromString(start); err == nil {
			var item unsafe.Pointer
			r, _, _ := procSHCreateItemParse.Call(uintptr(unsafe.Pointer(sp)), 0, uintptr(unsafe.Pointer(&iidShellItem)), uintptr(unsafe.Pointer(&item)))
			runtime.KeepAlive(sp)
			if int32(r) >= 0 && item != nil {
				vtbl(dlg, 12, uintptr(item), 0) // SetFolder
				comRelease(item)
			}
		}
	}

	r := vtbl(dlg, 3, owner, 0) // Show: blocks, running its own message loop
	if uint32(r) == hresultCancelled {
		return "", errPickerCancelled
	}
	if int32(r) < 0 {
		return "", fmt.Errorf("the dialog failed (0x%08X)", uint32(r))
	}
	var item unsafe.Pointer
	if r := vtbl(dlg, 20, uintptr(unsafe.Pointer(&item)), 0); int32(r) < 0 || item == nil { // GetResult
		return "", errors.New("the dialog returned no result")
	}
	defer comRelease(item)
	var wide *uint16
	if r := vtbl(item, 5, sigdnFileSysPath, uintptr(unsafe.Pointer(&wide))); int32(r) < 0 || wide == nil { // GetDisplayName
		return "", errors.New("the chosen item has no file system path")
	}
	defer procCoTaskMemFree.Call(uintptr(unsafe.Pointer(wide)))
	return windows.UTF16PtrToString(wide), nil
}
