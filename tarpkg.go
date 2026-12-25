package main

// tarpkg.go — the package tar, written and read by Obelisk itself with Go's
// archive/tar. A package is a POSIX pax archive: ustar headers, and each name
// that ustar cannot hold (non-ASCII, or long) in a pax "path" record as UTF-8.
// Every stock tar reads that format (bsdtar on Windows and macOS, GNU tar on
// Linux), so RESTORE.txt's `tar -xf` still restores it by hand.
//
// No external tar runs during a build or an Obelisk restore. The Windows tar
// reads its file list and arguments in the ANSI code page, so it could miss or
// misname a Unicode file (OBX-006).

import (
	"archive/tar"
	"bufio"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
)

// writePackageTar writes the package tar at tarPath: first the BagIt payload
// manifest from staging, then each catalogued file read from srcRoot, under its
// catalogued name. The source is only read. A file that is not a regular file,
// or whose size changes while it is read, fails the build.
func writePackageTar(tarPath, manifestPath, srcRoot string, files []ChunkFileRef) (err error) {
	f, err := os.OpenFile(tarPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := f.Close(); err == nil {
			err = cerr
		}
	}()
	bw := bufio.NewWriterSize(f, 1<<20)
	tw := tar.NewWriter(bw)
	if err := addTarFile(tw, manifestPath, bagPayloadManifestName); err != nil {
		return err
	}
	for _, cf := range files {
		name, err := tarMemberName(cf.RelPath)
		if err != nil {
			return err
		}
		if (linkFinder{}).linked(srcRoot, name) {
			return fmt.Errorf("%s is a link, or is below one, and Obelisk does not follow links: plan again", name)
		}
		if err := addTarFile(tw, filepath.Join(srcRoot, filepath.FromSlash(name)), name); err != nil {
			return err
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	if err := bw.Flush(); err != nil {
		return err
	}
	return f.Sync()
}

// tarMemberName checks a catalogued path is a plain relative path that stays
// inside the package, and returns it as the member name.
func tarMemberName(rel string) (string, error) {
	name := strings.TrimPrefix(rel, "./")
	if name == "" || !fs.ValidPath(name) {
		return "", fmt.Errorf("%q is not a relative path inside the package", rel)
	}
	return name, nil
}

func addTarFile(tw *tar.Writer, p, name string) error {
	// Checked before opening: opening a FIFO put where a file was would block.
	lst, err := os.Lstat(p)
	if err != nil {
		return err
	}
	mode, link, err := sourceEntry(p, lst)
	if err != nil {
		return err
	}
	if link {
		return fmt.Errorf("%s is a link, and Obelisk does not follow links: plan again", name)
	}
	if !mode.IsRegular() {
		return fmt.Errorf("%s is not a regular file", name)
	}
	f, err := os.Open(p)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	if !(st.Mode() &^ fs.ModeIrregular).IsRegular() || !os.SameFile(lst, st) {
		return fmt.Errorf("%s is not a regular file, or was replaced while it was opened", name)
	}
	hdr := &tar.Header{
		Typeflag: tar.TypeReg,
		Name:     name,
		Size:     st.Size(),
		Mode:     int64(st.Mode().Perm()),
		ModTime:  st.ModTime().Truncate(1e9),
		Format:   tar.FormatPAX,
	}
	if err := tw.WriteHeader(hdr); err != nil {
		return fmt.Errorf("adding %s: %w", name, err)
	}
	n, err := io.Copy(tw, io.LimitReader(f, st.Size()))
	if err != nil {
		return fmt.Errorf("reading %s: %w", name, err)
	}
	if n != st.Size() {
		return fmt.Errorf("%s changed size while it was read (%d of %d bytes)", name, n, st.Size())
	}
	var one [1]byte
	if m, _ := f.Read(one[:]); m > 0 {
		return fmt.Errorf("%s grew while it was read", name)
	}
	return nil
}

// mkdirAllRecording makes the folder name and its missing parents inside root,
// recording in made (when set) each folder it created.
func mkdirAllRecording(root *os.Root, name string, made map[string]fileIdent) error {
	if made == nil {
		return root.MkdirAll(name, 0o755)
	}
	cur := ""
	for _, part := range strings.Split(name, "/") {
		cur = path.Join(cur, part)
		if _, err := root.Lstat(cur); err == nil {
			continue
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if err := root.Mkdir(cur, 0o755); err != nil && !errors.Is(err, fs.ErrExist) {
			return err
		}
		if d, err := root.Open(cur); err == nil {
			if id, err := handleIdentity(d); err == nil {
				made[cur] = id
			}
			d.Close()
		}
	}
	return nil
}

// extractTar unpacks a package tar into the folder into, which must exist.
// With members, only those (a member, or every member under a folder member)
// are unpacked, and a member not in the package is an error. Every name must
// stay inside into: names are opened through an os.Root, and a name with "..",
// an absolute path, or (on Windows) a drive or stream separator is refused.
// Only files and folders are unpacked; a package holds nothing else.
func extractTar(r io.Reader, into string, members []string) error {
	return extractTarRecording(r, into, members, nil)
}

// extractTarRecording is extractTar that records, in made, the identity of
// every file and folder it creates (by slash path relative to into), so a
// cleanup can remove only what this extraction made.
func extractTarRecording(r io.Reader, into string, members []string, made map[string]fileIdent) error {
	return extractTarGuarded(r, into, members, made, "")
}

// extractTarGuarded is extractTarRecording that, when probeDir is set, finds out
// (by a probe file in probeDir, a folder this restore made) what the folder does with names and leaves out any member it cannot hold as it
// is. The whole package is still read, so the error names every such member.
func extractTarGuarded(r io.Reader, into string, members []string, made map[string]fileIdent, probeDir string) error {
	root, err := os.OpenRoot(into)
	if err != nil {
		return err
	}
	defer root.Close()
	want := map[string]bool{}
	for _, m := range members {
		n := path.Clean(strings.TrimPrefix(filepath.ToSlash(m), "./"))
		want[n] = false
	}
	selected := func(name string) bool {
		if len(want) == 0 {
			return true
		}
		hit := false
		for m := range want {
			if name == m || strings.HasPrefix(name, m+"/") {
				want[m], hit = true, true
			}
		}
		return hit
	}
	var guard *nameGuard
	if probeDir != "" {
		// Probed in a folder this restore made, never in a folder of the user's.
		wroot, werr := os.OpenRoot(probeDir)
		if werr != nil {
			return werr
		}
		guard = newNameGuard(probeNameRules(wroot))
		wroot.Close()
	}
	tr := tar.NewReader(r)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("reading the package tar: %w", err)
		}
		if hdr.Typeflag == tar.TypeXGlobalHeader {
			continue
		}
		name := strings.TrimSuffix(strings.TrimPrefix(hdr.Name, "./"), "/")
		if !fs.ValidPath(name) || name == "." || (guard == nil && runtime.GOOS == "windows" && strings.ContainsAny(name, `:\`)) {
			return fmt.Errorf("refusing member %q: it is not a relative path inside the restore", hdr.Name)
		}
		if !selected(name) {
			continue
		}
		// After the first name that cannot be held, the rest are only read
		// (to name them all); nothing more is written.
		if guard != nil && (!guard.ok(name, hdr.Typeflag == tar.TypeDir) || len(guard.problems) > 0) {
			continue
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := mkdirAllRecording(root, name, made); err != nil {
				return err
			}
		case tar.TypeReg, tar.TypeRegA:
			if err := extractTarFile(root, tr, hdr, name, made); err != nil {
				return err
			}
		default:
			return fmt.Errorf("refusing member %q: type %q is not a file or folder", hdr.Name, hdr.Typeflag)
		}
	}
	if guard != nil {
		if err := guard.err(); err != nil {
			return err
		}
	}
	var missing []string
	for m, hit := range want {
		if !hit {
			missing = append(missing, m)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("not in the package: %s", strings.Join(missing, ", "))
	}
	return nil
}

func extractTarFile(root *os.Root, tr *tar.Reader, hdr *tar.Header, name string, made map[string]fileIdent) error {
	if dir := path.Dir(name); dir != "." {
		if err := mkdirAllRecording(root, dir, made); err != nil {
			return err
		}
	}
	perm := os.FileMode(hdr.Mode).Perm() | 0o600
	f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		if errors.Is(err, fs.ErrExist) {
			return fmt.Errorf("the package holds %q more than once", name)
		}
		return err
	}
	if made != nil {
		if id, err := handleIdentity(f); err == nil {
			made[name] = id
		}
	}
	if _, err := io.Copy(f, tr); err != nil {
		f.Close()
		return fmt.Errorf("unpacking %s: %w", name, err)
	}
	if err := f.Close(); err != nil {
		return err
	}
	if !hdr.ModTime.IsZero() {
		_ = root.Chtimes(name, hdr.ModTime, hdr.ModTime)
	}
	return nil
}
