//go:build windows && !guionly

package main

import (
	"runtime"
	"testing"
	"unsafe"
)

// The real dialog never opens in a test, so the identifiers it is made from are
// checked as text: a wrong one makes CoCreateInstance fail with "no such interface".
func TestWindowsDialogIdentifiers(t *testing.T) {
	for name, c := range map[string][2]string{
		"CLSID_FileOpenDialog": {clsidFileOpenDialog.String(), "{DC1C5A9C-E88A-4DDE-A5A1-60F82A20AEF7}"},
		"IID_IFileOpenDialog":  {iidFileOpenDialog.String(), "{D57C7288-D4AD-4768-BE02-9D969532D960}"},
		"IID_IShellItem":       {iidShellItem.String(), "{43826D1E-E718-42EE-BC55-A1E261C37BFE}"},
	} {
		if c[0] != c[1] {
			t.Errorf("%s = %s, want %s", name, c[0], c[1])
		}
	}
}

//go:noinline
func atDepth(n int, f func()) byte {
	var pad [256]byte // a frame that is not optimised away
	pad[n%len(pad)] = byte(n)
	if n > 0 {
		pad[0] += atDepth(n-1, f)
	} else {
		f()
	}
	return pad[0]
}

// A COM call whose argument is the address of a local must still reach that local
// when the Go stack grows during the call. The dialog is created but never shown.
func TestVtblSurvivesStackGrowth(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if hr, _, _ := procCoInitializeEx.Call(0, coinitApartmentThreaded); int32(hr) < 0 {
		t.Skipf("COM did not start: 0x%08X", uint32(hr))
	}
	defer procCoUninitialize.Call()
	var dlg unsafe.Pointer
	hr, _, _ := procCoCreateInstance.Call(uintptr(unsafe.Pointer(&clsidFileOpenDialog)), 0, clsctxInprocServer,
		uintptr(unsafe.Pointer(&iidFileOpenDialog)), uintptr(unsafe.Pointer(&dlg)))
	if int32(hr) < 0 || dlg == nil {
		t.Skipf("the dialog object could not be created: 0x%08X", uint32(hr))
	}
	defer comRelease(dlg)
	const want = fosPickFolders | fosForceFileSystem | fosPathMustExist
	if r := vtbl(dlg, 9, uintptr(want), 0); int32(r) < 0 { // SetOptions
		t.Fatalf("SetOptions: 0x%08X", uint32(r))
	}
	base, err := dialogOptions(dlg)
	if err != nil || base&want != want {
		t.Fatalf("options before the test: %#x, %v", base, err)
	}
	bad := 0
	for depth := 0; depth < 3000; depth++ {
		atDepth(depth, func() {
			if got, err := dialogOptions(dlg); err != nil || got != base {
				bad++
			}
		})
	}
	if bad != 0 {
		t.Errorf("GetOptions returned a wrong value at %d of 3000 stack depths", bad)
	}
}
