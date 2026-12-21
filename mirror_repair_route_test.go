//go:build !guionly

package main

import (
	"os"
	"path/filepath"
	"testing"
)

// A mirror whose copy failed its check: which button on the Archives page puts it right?
// Mirror backup does; Back up changes names the damaged file and leaves it.
func TestMirrorRepairRoute(t *testing.T) {
	for _, route := range []string{"mirror", "changes"} {
		t.Run(route, func(t *testing.T) {
			app, cid, _, vol := mirrorSetup(t, "Rep", map[string]string{"a.jpg": "AAAA", "b.jpg": "BBBB"})
			dest := t.TempDir()
			if _, err := app.MirrorToVolume(cid, nil, dest, vol.ID, 0, "", noProgMirror); err != nil {
				t.Fatal(err)
			}
			var damaged string
			_ = filepath.WalkDir(dest, func(p string, d os.DirEntry, err error) error {
				if err == nil && !d.IsDir() && filepath.Base(p) == "a.jpg" {
					damaged = p
				}
				return nil
			})
			if err := os.WriteFile(damaged, []byte("AA"), 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := app.VerifyCampaign(dest, VerifyA, noProg); err != nil {
				t.Fatal(err)
			}
			count := func() int {
				n := 0
				for _, c := range app.Store.Chunks(cid) {
					if c.Mirror {
						n += c.VerifiedCopyCount()
					}
				}
				return n
			}
			if count() != 0 {
				t.Fatal("setup: the damaged mirror still counts")
			}
			var err error
			if route == "mirror" {
				_, err = app.MirrorToVolume(cid, nil, dest, vol.ID, 0, "", noProgMirror)
			} else {
				_, err = app.BackupChanges(cid, nil, vol.ID, BaseVolume, ModeMirror, dest, 0, "", noProgMirror)
			}
			if err != nil {
				t.Fatal(err)
			}
			b, _ := os.ReadFile(damaged)
			if route == "mirror" && (string(b) != "AAAA" || count() != 1) {
				t.Errorf("Mirror backup must rewrite the damaged file and restore the copy: file %q, verified copies %d", b, count())
			}
			// Back up changes only names a damaged file and leaves it (mirror_failed.go), so the
			// Archives page does not offer it for a mirror that failed its check.
			if route == "changes" && (string(b) != "AA" || count() != 0) {
				t.Errorf("Back up changes is documented to leave a damaged mirror file: file %q, verified copies %d", b, count())
			}
		})
	}
}
