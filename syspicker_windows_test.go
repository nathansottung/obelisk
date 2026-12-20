//go:build windows && !guionly

package main

import "testing"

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
