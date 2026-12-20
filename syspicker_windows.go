//go:build windows && !guionly

package main

// syspicker_windows.go — the Windows system dialog: IFileOpenDialog with
// pick-folders (or a file), called through COM from this process. No cgo, no
// program is started and no script is built: the start folder reaches the dialog
// as a shell item made by SHCreateItemFromParsingName, never as command text.
//
// The dialog runs on its own goroutine locked to one OS thread with COM started
// there (single-threaded apartment). That thread is never handed back to the
// Go scheduler: when the goroutine ends the thread ends with it. The dialog has
// a small invisible top-most owner window made on the same thread, so it opens in
// front of the browser instead of behind it, and so it can be found and closed
// (WM_CLOSE) when the request goes away or Obelisk stops.

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	modOle32     = windows.NewLazySystemDLL("ole32.dll")
	modShell32   = windows.NewLazySystemDLL("shell32.dll")
	modUser32    = windows.NewLazySystemDLL("user32.dll")
	modKernel32w = windows.NewLazySystemDLL("kernel32.dll")

	procCoInitializeEx     = modOle32.NewProc("CoInitializeEx")
	procCoUninitialize     = modOle32.NewProc("CoUninitialize")
	procCoCreateInstance   = modOle32.NewProc("CoCreateInstance")
	procCoTaskMemFree      = modOle32.NewProc("CoTaskMemFree")
	procSHCreateItemParse  = modShell32.NewProc("SHCreateItemFromParsingName")
	procCreateWindowExW    = modUser32.NewProc("CreateWindowExW")
	procDestroyWindow      = modUser32.NewProc("DestroyWindow")
	procShowWindow         = modUser32.NewProc("ShowWindow")
	procEnumWindows        = modUser32.NewProc("EnumWindows")
	procGetWindowThreadPID = modUser32.NewProc("GetWindowThreadProcessId")
	procPostMessageW       = modUser32.NewProc("PostMessageW")
	procIsWindowVisible    = modUser32.NewProc("IsWindowVisible")
	procSetForegroundWin   = modUser32.NewProc("SetForegroundWindow")
	procGetProcWindowStn   = modUser32.NewProc("GetProcessWindowStation")
	procGetUserObjectInfoW = modUser32.NewProc("GetUserObjectInformationW")
	procGetCurrentThreadID = modKernel32w.NewProc("GetCurrentThreadId")
	procGetWindow          = modUser32.NewProc("GetWindow")
)

var (
	clsidFileOpenDialog = windows.GUID{Data1: 0xDC1C5A9C, Data2: 0xE88A, Data3: 0x4DDE, Data4: [8]byte{0xA5, 0xA1, 0x60, 0xF8, 0x2A, 0x20, 0xAE, 0xF7}}
	iidFileOpenDialog   = windows.GUID{Data1: 0xD57C7288, Data2: 0xD4AD, Data3: 0x4768, Data4: [8]byte{0xBE, 0x02, 0x9D, 0x96, 0x95, 0x32, 0xD9, 0x60}}
	iidShellItem        = windows.GUID{Data1: 0x43826D1E, Data2: 0xE718, Data3: 0x42EE, Data4: [8]byte{0xBC, 0x55, 0xA1, 0xE2, 0x61, 0xC3, 0x7B, 0xFE}}
)

const (
	coinitApartmentThreaded = 0x2
	clsctxInprocServer      = 0x1

	fosPickFolders     = 0x20
	fosForceFileSystem = 0x40
	fosPathMustExist   = 0x800
	fosFileMustExist   = 0x1000

	sigdnFileSysPath = 0x80058000

	hresultCancelled = 0x800704C7 // HRESULT_FROM_WIN32(ERROR_CANCELLED)

	wsPopup         = 0x80000000
	wsExTopmost     = 0x00000008
	wsExToolWindow  = 0x00000080
	swShowNoActive  = 4
	wmClose         = 0x0010
	gwOwner         = 4
	uoiFlags        = 1
	wsfVisible      = 0x0001
	dialogWaitAfter = 150 * time.Millisecond
)

// vtbl calls method number idx of the COM object at obj.
func vtbl(obj unsafe.Pointer, idx uintptr, args ...uintptr) uintptr {
	vt := *(*unsafe.Pointer)(obj)
	fn := *(*uintptr)(unsafe.Add(vt, idx*unsafe.Sizeof(uintptr(0))))
	r, _, _ := syscall.SyscallN(fn, append([]uintptr{uintptr(obj)}, args...)...)
	return r
}

func comRelease(obj unsafe.Pointer) {
	if obj != nil {
		vtbl(obj, 2)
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

type winDialogResult struct {
	path string
	err  error
}

// systemDialog opens the dialog and returns the chosen path. It returns only when
// the dialog is closed; when ctx ends it closes the dialog window itself.
func systemDialog(ctx context.Context, tool string, file bool, start string) (string, error) {
	res := make(chan winDialogResult, 1)
	var owner atomic.Uintptr
	tidCh := make(chan uint32, 1)
	go func() {
		runtime.LockOSThread() // never unlocked: the thread ends with this goroutine
		tid, _, _ := procGetCurrentThreadID.Call()
		tidCh <- uint32(tid)
		p, err := runWinDialog(ctx, file, start, &owner)
		res <- winDialogResult{p, err}
	}()
	tid := <-tidCh
	for {
		select {
		case r := <-res:
			return r.path, r.err
		case <-ctx.Done():
			// Ask the dialog to close until it has. It may not exist yet (runWinDialog
			// looks at ctx again just before it shows it) or may be mid-open.
			closeDialogWindows(tid, owner.Load())
			select {
			case r := <-res:
				if r.err == nil {
					return "", errPickerCancelled
				}
				return "", r.err
			case <-time.After(200 * time.Millisecond):
			}
		}
	}
}

// topWindow is one visible top-level window: its handle, the thread that made it
// and the window that owns it.
type topWindow struct {
	h, owner uintptr
	tid      uint32
}

var (
	enumMu    sync.Mutex
	enumFound []topWindow
	// One callback for the life of the process: the runtime never frees them, and
	// it allows only a few thousand.
	enumCallback = syscall.NewCallback(func(h uintptr, _ uintptr) uintptr {
		if v, _, _ := procIsWindowVisible.Call(h); v != 0 {
			t, _, _ := procGetWindowThreadPID.Call(h, 0)
			o, _, _ := procGetWindow.Call(h, gwOwner)
			enumFound = append(enumFound, topWindow{h: h, owner: o, tid: uint32(t)})
		}
		return 1
	})
)

func visibleTopWindows() []topWindow {
	enumMu.Lock()
	defer enumMu.Unlock()
	enumFound = nil
	procEnumWindows.Call(enumCallback, 0)
	return append([]topWindow(nil), enumFound...)
}

// closeDialogWindows posts WM_CLOSE to the windows the dialog thread owns through
// its owner window, that is the dialog and nothing else in this process.
func closeDialogWindows(tid uint32, owner uintptr) {
	if owner == 0 {
		return
	}
	for _, w := range visibleTopWindows() {
		if w.tid == tid && w.owner == owner {
			procPostMessageW.Call(w.h, wmClose, 0, 0)
		}
	}
}

func runWinDialog(ctx context.Context, file bool, start string, ownerOut *atomic.Uintptr) (string, error) {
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
	if owner != 0 {
		defer procDestroyWindow.Call(owner)
		procShowWindow.Call(owner, swShowNoActive)
		ownerOut.Store(owner)
	}

	var opts uint32
	if r := vtbl(dlg, 10, uintptr(unsafe.Pointer(&opts))); int32(r) < 0 { // GetOptions
		return "", fmt.Errorf("the dialog options could not be read (0x%08X)", uint32(r))
	}
	if file {
		opts |= fosForceFileSystem | fosFileMustExist
	} else {
		opts |= fosPickFolders | fosForceFileSystem | fosPathMustExist
	}
	vtbl(dlg, 9, uintptr(opts)) // SetOptions
	title := "Choose a folder"
	if file {
		title = "Choose a file"
	}
	if t, err := windows.UTF16PtrFromString(title); err == nil {
		vtbl(dlg, 17, uintptr(unsafe.Pointer(t))) // SetTitle
	}
	if start != "" {
		if sp, err := windows.UTF16PtrFromString(start); err == nil {
			var item unsafe.Pointer
			r, _, _ := procSHCreateItemParse.Call(uintptr(unsafe.Pointer(sp)), 0, uintptr(unsafe.Pointer(&iidShellItem)), uintptr(unsafe.Pointer(&item)))
			if int32(r) >= 0 && item != nil {
				vtbl(dlg, 12, uintptr(item)) // SetFolder
				comRelease(item)
			}
		}
	}

	// The request may already be gone.
	if ctx.Err() != nil {
		return "", errPickerCancelled
	}
	// Bring the dialog forward once it exists; the top-most owner already puts it
	// above the browser, this only asks for the keyboard focus.
	go func() {
		time.Sleep(dialogWaitAfter)
		for i := 0; i < 20 && ctx.Err() == nil; i++ {
			for _, w := range visibleTopWindows() {
				if owner != 0 && w.owner == owner {
					procSetForegroundWin.Call(w.h)
					return
				}
			}
			time.Sleep(dialogWaitAfter)
		}
	}()
	r := vtbl(dlg, 3, owner) // Show: blocks, running its own message loop
	if uint32(r) == hresultCancelled {
		return "", errPickerCancelled
	}
	if int32(r) < 0 {
		return "", fmt.Errorf("the dialog failed (0x%08X)", uint32(r))
	}
	var item unsafe.Pointer
	if r := vtbl(dlg, 20, uintptr(unsafe.Pointer(&item))); int32(r) < 0 || item == nil { // GetResult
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
