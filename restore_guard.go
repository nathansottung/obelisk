package main

// restore_guard.go — restore output through the destination guard.
//
// A restore writes only into an output folder authorized by the destination
// guard. Packages are extracted into a private work folder inside it, and each
// file is then published under its real name with the guard's no-replace step:
// a name already taken in the output folder is never replaced, and if any is
// taken the whole restore is refused before anything is published.

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// restoreWork is a restore's private work folder inside the authorized output.
type restoreWork struct {
	rel string // relative to the output folder
	abs string // its real location, for tools that take a path
}

// newRestoreWork creates a uniquely named, new work folder in dest.
func newRestoreWork(dest *DestRoot) (restoreWork, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return restoreWork{}, err
	}
	rel := ".obelisk-restore-" + hex.EncodeToString(b)
	if _, err := dest.Stat(rel); err == nil {
		return restoreWork{}, fmt.Errorf("restore work folder %s already exists", rel)
	}
	if err := dest.MkdirAll(rel + "/x"); err != nil {
		return restoreWork{}, err
	}
	return restoreWork{rel: rel, abs: filepath.Join(dest.Canonical(), rel)}, nil
}

// extracted is where the package's files are unpacked.
func (w restoreWork) extracted() string { return filepath.Join(w.abs, "x") }

// removeWork removes a restore work folder, through the output folder's handle,
// following no links.
func (d *DestRoot) removeWork(rel string) error {
	v, err := destRel(rel)
	if err != nil {
		return err
	}
	return removeKindInRoot(d.root, v, kindRestoreWork)
}

// repairFileNames lists the payload enc and every par2 file of its set (enc.par2,
// enc.vol….par2) in enc's folder, by name.
func repairFileNames(enc string) ([]string, error) {
	src, base := filepath.Dir(enc), filepath.Base(enc)
	entries, err := os.ReadDir(src)
	if err != nil {
		return nil, err
	}
	names := []string{base}
	for _, e := range entries {
		n := e.Name()
		if e.Type().IsRegular() && strings.HasPrefix(n, base+".") && strings.HasSuffix(strings.ToLower(n), ".par2") {
			names = append(names, n)
		}
	}
	return names, nil
}

// copyForRepair copies the payload enc and every par2 file of its set (enc.par2,
// enc.vol….par2) into dir, and returns the copy of the payload. Only enc's folder
// is read; nothing is written there.
func copyForRepair(enc, dir string) (string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	names, err := repairFileNames(enc)
	if err != nil {
		return "", err
	}
	src := filepath.Dir(enc)
	for _, n := range names {
		if err := copyFile(filepath.Join(src, n), filepath.Join(dir, n)); err != nil {
			return "", err
		}
	}
	return filepath.Join(dir, filepath.Base(enc)), nil
}

// unpackSpace is what unpacking takes beside a repair. With the destination guard, one
// file at a time is placed on top of that: it is copied to its real name before the
// unpacked one is removed. Without the guard the files are unpacked straight into the new
// folder, and nothing is placed. For the whole package that is its data size (plus its
// largest file under the guard); for named members, the files they match (plus the largest
// of those). When a member matches no file, it is the whole package's figure. With no
// sizes on record it is the data size, counted once: not knowing must not block a restore
// that may fit. The data size is, when not recorded, the sum of the file sizes, and then
// the size of the payload.
func unpackSpace(c *Chunk, files []ChunkFileRef, payload int64, members []string, guard bool) int64 {
	var all, allMax int64
	for _, f := range files {
		all += f.SizeBytes
		allMax = max(allMax, f.SizeBytes)
	}
	total := c.DataBytes
	if total <= 0 {
		total = all
	}
	if total <= 0 {
		total = payload
	}
	placing := func(big int64) int64 {
		if guard {
			return big
		}
		return 0
	}
	if len(files) == 0 {
		return total
	}
	if len(members) == 0 {
		return total + placing(allMax)
	}
	hit := make([]bool, len(members))
	var sum, big int64
	for _, f := range files {
		name := strings.TrimPrefix(filepath.ToSlash(f.RelPath), "./")
		for i, m := range members {
			m = path.Clean(strings.TrimPrefix(filepath.ToSlash(m), "./"))
			if name == m || strings.HasPrefix(name, m+"/") {
				hit[i] = true
				sum += f.SizeBytes
				big = max(big, f.SizeBytes)
				break
			}
		}
	}
	for _, h := range hit {
		if !h {
			return total + placing(allMax)
		}
	}
	return sum + placing(big)
}

// repairSpaceNeed is what a par2 repair of enc, and the restore after it, takes in the
// restore's work folder: the copy of the payload and of its par2 files, the repaired
// payload par2 writes beside the damaged copy (which it keeps as NAME.1), and the
// unpacked files (see unpackSpace).
func repairSpaceNeed(c *Chunk, files []ChunkFileRef, enc string, members []string, guard bool) (int64, error) {
	names, err := repairFileNames(enc)
	if err != nil {
		return 0, err
	}
	var payload, sets int64
	for i, n := range names {
		fi, err := os.Stat(filepath.Join(filepath.Dir(enc), n))
		if err != nil {
			return 0, err
		}
		if i == 0 {
			payload = fi.Size()
		} else {
			sets += fi.Size()
		}
	}
	return 2*payload + sets + unpackSpace(c, files, payload, members, guard), nil
}

// spaceWord is a byte count for a message, rounded up so the amount asked for is enough
// ("0 B" for nothing, never a dash). floorWord rounds down, for what is free, so a free
// amount never reads as more than it is.
func spaceWord(n int64) string { return unitWord(n, true) }
func floorWord(n int64) string { return unitWord(n, false) }

func unitWord(n int64, up bool) string {
	if n <= 0 {
		return "0 B"
	}
	if n < 1000 {
		return fmt.Sprintf("%d B", n)
	}
	units := []string{"KB", "MB", "GB", "TB"}
	unit := int64(1000)
	i := 0
	for ; i < len(units)-1 && n >= unit*1000; i++ {
		unit *= 1000
	}
	tenths := n * 10 / unit
	if up {
		tenths = (n*10 + unit - 1) / unit
	}
	if tenths >= 10000 && i < len(units)-1 { // "1000.0 MB" is 1.0 GB
		i++
		unit *= 1000
		tenths = n * 10 / unit
		if up {
			tenths = (n*10 + unit - 1) / unit
		}
	}
	return fmt.Sprintf("%d.%d %s", tenths/10, tenths%10, units[i])
}

// checkRepairSpace stops a repair that would not fit, before the package is copied for
// it. Free space that cannot be read does not stop it, as the other space checks.
// enc is where the payload is now. When that is in the work folder (a spanned package,
// rejoined there), part of the space is already used: that is added to the advice, not to
// the comparison, which is made against what is free now.
func (a *App) checkRepairSpace(c *Chunk, enc, sourceDir, outputDir string, work restoreWork, members []string, guard bool) error {
	files, _ := a.Store.ChunkFiles(c.ID)
	need, err := repairSpaceNeed(c, files, enc, members, guard)
	if err != nil {
		return nil
	}
	free, err := destFree(work.abs)
	if err != nil || free < 0 || free >= need {
		return nil
	}
	advice, written, where := need, "Nothing was copied. ", filepath.Dir(enc)
	if rel, err := filepath.Rel(work.abs, enc); err == nil && !strings.HasPrefix(rel, "..") {
		names, _ := repairFileNames(enc)
		var used int64
		for _, n := range names {
			if fi, err := os.Stat(filepath.Join(filepath.Dir(enc), n)); err == nil {
				used += fi.Size()
			}
		}
		advice, written, where = need+used, "", sourceDir
	}
	return fmt.Errorf("not enough room to repair %s: the repair needs %s free in %s, but %s is free. The copy under %s is damaged, and par2 repairs a copy in the restore's work folder, so that copy stays as it is. %sTo go on, restore into a folder on a drive with at least %s free",
		c.Name, spaceWord(need), outputDir, freeWord(free), where, written, spaceWord(advice))
}

func freeWord(n int64) string {
	if n <= 0 {
		return "nothing"
	}
	return "only " + floorWord(n)
}

// par2Repaired says whether par2 really rebuilt the copied payload: it left the damaged
// file as NAME.1, or the file's size or time changed during the repair (before is what it
// was before). A copy that read well the second time has neither.
func par2Repaired(copied string, before os.FileInfo) bool {
	if _, err := os.Stat(copied + ".1"); err == nil {
		return true
	}
	now, err := os.Stat(copied)
	if err != nil || before == nil || now.Size() != before.Size() {
		return true
	}
	// exFAT, FAT and some shares round a time, even later: only a clear move counts.
	d := now.ModTime().Sub(before.ModTime())
	return d > 2*time.Second || d < -2*time.Second
}

// restoredCount is the number of the user's files among n restored: the package's own list of files (see writePackageTar), unpacked beside
// the user's files. It is not one of them.
// Obelisk builds no package with a file of that name at the top, so when the list was
// unpacked one is taken off, unless the list itself was asked for by name.
func restoredCount(n int, hadList bool, members []string) int {
	if !hadList {
		return n
	}
	for _, m := range members {
		if path.Clean(strings.TrimPrefix(filepath.ToSlash(m), "./")) == bagPayloadManifestName {
			return n
		}
	}
	return n - 1
}

// repairedNote says what a successful repair did and did not do.
func repairedNote(c *Chunk, sourceDir string) string {
	return fmt.Sprintf("The copy of %s at %s was damaged. Obelisk repaired it with par2 in its own work folder, and the restored files come from the repaired data. The damaged copy itself was NOT changed and is still damaged: replace it with a good copy, or repair it by hand with par2 (segment files must be joined into one file first).", c.Name, sourceDir)
}

// notRepairedWarning is for a copy that par2 found damaged on its check and then found
// whole when it came to repair it: nothing was repaired.
func notRepairedWarning(c *Chunk, sourceDir string) string {
	return fmt.Sprintf("The first check of the copy of %s at %s found it damaged, but the second read of it was good, so par2 repaired nothing. The files come from that second read. A drive that reads differently each time may be failing: check it.", c.Name, sourceDir)
}

// publishRestored moves what was extracted into w to its real names in dest.
// Every name is checked first: if any file would replace something already in
// the output folder, or a folder would replace a file, nothing is published and
// the restore is refused, naming what is in the way. Files are then published
// with copy-then-verify and the no-replace step, so a name taken in the
// meantime is refused too. Links and other special entries are not restored
// and are reported. Returns the number of files restored.
func publishRestored(dest *DestRoot, w restoreWork, made map[string]fileIdent) (int, []string, error) {
	root := w.extracted()
	var files, dirs, warnings []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == root {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		switch {
		case d.IsDir():
			dirs = append(dirs, rel)
		case d.Type().IsRegular():
			files = append(files, rel)
		default:
			warnings = append(warnings, fmt.Sprintf("%s was not restored: it is a link or special file, not a regular file", rel))
		}
		return nil
	})
	if err != nil {
		return 0, nil, fmt.Errorf("reading the extracted files: %w", err)
	}
	var taken []string
	for _, rel := range dirs {
		if fi, err := dest.Stat(rel); err == nil && !fi.IsDir() {
			taken = append(taken, rel)
		}
	}
	for _, rel := range files {
		if _, err := dest.Stat(rel); err == nil {
			taken = append(taken, rel)
		}
	}
	if len(taken) > 0 {
		shown := taken
		if len(shown) > 5 {
			shown = shown[:5]
		}
		more := ""
		if len(taken) > len(shown) {
			more = fmt.Sprintf(" and %d more", len(taken)-len(shown))
		}
		return 0, nil, fmt.Errorf("refusing to restore into %s: %d name(s) it would write are already taken there (%s%s). Obelisk never replaces a file when restoring; restore into an empty folder, or move those aside",
			dest.Name(), len(taken), strings.Join(shown, ", "), more)
	}
	for _, rel := range dirs {
		if err := dest.MkdirAll(rel); err != nil {
			return 0, warnings, err
		}
	}
	n := 0
	for _, rel := range files {
		p := filepath.Join(root, filepath.FromSlash(rel))
		var meta *fileMeta
		if fi, err := os.Lstat(p); err == nil {
			meta = &fileMeta{mode: fi.Mode().Perm(), mtime: fi.ModTime()}
		}
		if _, _, err := copyVerifyNewToRoot(dest, p, rel, "", meta, nil, nil); err != nil {
			if errors.Is(err, fs.ErrExist) {
				return n, warnings, fmt.Errorf("restore stopped: %s appeared in the output folder while restoring and was not replaced (%d file(s) were restored before it)", rel, n)
			}
			return n, warnings, fmt.Errorf("restore %s: %w (%d file(s) were restored before it)", rel, err, n)
		}
		if id, ok := made[rel]; ok { // free the space as we go; the work folder is removed at the end
			_ = removeMadePath(p, id)
		}
		n++
	}
	// Folders last, deepest first, so adding their contents does not change the
	// times they are given.
	for i := len(dirs) - 1; i >= 0; i-- {
		rel := dirs[i]
		if fi, err := os.Lstat(filepath.Join(root, filepath.FromSlash(rel))); err == nil {
			if err := dest.setFolderMeta(rel, fi.Mode().Perm(), fi.ModTime()); err != nil {
				warnings = append(warnings, fmt.Sprintf("the time or mode of folder %s was not restored: %v", rel, err))
			}
		}
	}
	return n, warnings, nil
}

// setFolderMeta gives a folder in the output its mode and modification time,
// through the output folder's handle.
func (d *DestRoot) setFolderMeta(rel string, mode fs.FileMode, mtime time.Time) error {
	v, err := destRel(rel)
	if err != nil {
		return err
	}
	if err := d.root.Chmod(v, mode); err != nil {
		return err
	}
	return d.root.Chtimes(v, mtime, mtime)
}

// destGuardAvailable reports whether the destination guard can authorize a
// folder on this platform. A variable so tests can exercise the new-folder
// restore that platforms without the guard use.
var destGuardAvailable = destGuardPlatform

// restoreTarget is where a restore writes: an output folder authorized by the
// destination guard, or, where the guard is not available, a new folder this
// restore created (newRestoreFolder).
type restoreTarget struct {
	dest    *DestRoot // nil for a new folder
	out     string    // the new folder (dest == nil)
	work    restoreWork
	into    string // where the package is unpacked
	notes   []string
	created bool // out was created by this restore
	// made records, by slash path relative to into, each file and folder the
	// extraction created, so cleanup removes only those.
	made map[string]fileIdent
	root *os.Root  // a handle on the new folder (dest == nil)
	id   fileIdent // the new folder's identity
	// unreserve ends the new folder's reservation as a live output (dest == nil;
	// a DestRoot holds its own).
	unreserve func()
}

// madeSet is where the extraction records what it creates.
func (t *restoreTarget) madeSet() map[string]fileIdent {
	if t.made == nil {
		t.made = map[string]fileIdent{}
	}
	return t.made
}

// openRestoreTarget prepares where a restore into outputDir writes.
func (a *App) openRestoreTarget(outputDir string) (*restoreTarget, error) {
	if !destGuardAvailable {
		return a.newRestoreFolder(outputDir)
	}
	dest, err := a.Store.AuthorizeDestination(outputDir)
	if err != nil {
		return nil, err
	}
	work, err := newRestoreWork(dest)
	if err != nil {
		dest.Close()
		return nil, err
	}
	return &restoreTarget{dest: dest, work: work, into: work.extracted(), notes: dest.Notes()}, nil
}

// probeDir is where a restore makes its name probe: its private work folder, in
// the destination under the guard or inside the new folder without it. Never a
// folder of the user's; the work folder is removed before files are counted.
func (t *restoreTarget) probeDir() string {
	return t.work.abs
}

// newRestoreFolder is a restore's output where the destination guard is not
// available. The folder must not exist yet and its parent must. Before anything
// is created, the parent is opened and matched against every registered source
// by identity (volume and file ID of it and each folder above it, as quarantine
// does), so no spelling of a source (another letter case, a firmlink, a link)
// can put the new folder inside one; the path check on real locations is applied
// too. The folder is then created by this restore (mode 0700; creation fails if
// anything appeared at that name), opened, and checked again by identity. From
// then on the restore reaches it through that handle where it can: the work
// folder is made in it, what was unpacked is checked through it, and a failed
// restore empties it through it. tar is given its path, which is checked to
// still be the same folder before and after unpacking.
func (a *App) newRestoreFolder(outputDir string) (*restoreTarget, error) {
	abs, err := filepath.Abs(outputDir)
	if err != nil {
		return nil, err
	}
	if err := a.Store.checkNewRestoreFolder(abs, outputDir); err != nil {
		return nil, err
	}
	// Held by path while it is created; the reservation below holds it by identity.
	releaseCreate, err := a.Store.reserveOutputPath(abs)
	if err != nil {
		return nil, err
	}
	defer releaseCreate()
	if err := os.Mkdir(abs, 0o700); err != nil {
		return nil, fmt.Errorf("cannot create the restore folder %s: %w", outputDir, err)
	}
	r, err := os.OpenRoot(abs)
	if err != nil {
		_ = rmdir(abs) // removes only an empty folder, never a file
		return nil, fmt.Errorf("cannot open the restore folder %s: %w", outputDir, err)
	}
	tgt := &restoreTarget{out: abs, into: abs, created: true, root: r, made: map[string]fileIdent{}}
	fail := func(err error) (*restoreTarget, error) {
		if tgt.unreserve != nil {
			tgt.unreserve()
		}
		r.Close()
		_ = rmdir(abs) // still empty: removes only an empty folder, never a file
		return nil, err
	}
	if tgt.id, err = rootIdentity(r); err != nil {
		return fail(err)
	}
	real, err := rootCanonicalPath(r)
	if err != nil {
		return fail(err)
	}
	chain, err := identityChain(real, tgt.id)
	if err != nil {
		return fail(fmt.Errorf("refusing to restore into %s: %w", outputDir, err))
	}
	if err := a.Store.outsideSourcesByIdentity(chain, outputDir); err != nil {
		return fail(err)
	}
	if err := newRestoreFolderPathCheck(a.Store, real); err != nil {
		return fail(err)
	}
	_, unreserve, err := a.Store.reserveOutput(gateFolderAt(real, tgt.id), outputDir, abs, rootVolumeID(r))
	if err != nil {
		return fail(err)
	}
	tgt.unreserve = unreserve
	if entries, err := fs.ReadDir(r.FS(), "."); err != nil || len(entries) != 0 {
		return fail(fmt.Errorf("the restore folder %s is not empty: something else wrote into it", outputDir))
	}
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return fail(err)
	}
	work := ".obelisk-restore-" + hex.EncodeToString(b)
	if err := r.Mkdir(work, 0o700); err != nil {
		return fail(err)
	}
	tgt.work = restoreWork{rel: work, abs: filepath.Join(abs, work)}
	tgt.notes = []string{fmt.Sprintf("On %s a restore goes only into a new folder; Obelisk created %s for it.", runtime.GOOS, outputDir)}
	return tgt, nil
}

// newRestoreFolderPathCheck is the path check on real locations for a new
// restore folder. A variable so a test can switch it off to show the identity
// match refuses on its own.
var newRestoreFolderPathCheck = (*Store).CheckOutsideSources

// checkNewRestoreFolder is the check before a new restore folder is created:
// it must not exist, its parent must, and neither the parent nor any folder
// above it may be a registered source, by identity or by real location.
func (s *Store) checkNewRestoreFolder(abs, display string) error {
	if _, err := os.Lstat(abs); err == nil {
		return fmt.Errorf("on %s a restore goes only into a new folder, and %s already exists. Choose a folder that does not exist yet; Obelisk creates it", runtime.GOOS, display)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("cannot check %s: %w", display, err)
	}
	parent := filepath.Dir(abs)
	pr, err := os.OpenRoot(parent)
	if err != nil {
		return fmt.Errorf("the folder that would hold %s does not exist or cannot be opened; create it first: %w", display, err)
	}
	pid, idErr := rootIdentity(pr)
	preal, realErr := rootCanonicalPath(pr)
	pr.Close()
	if idErr != nil || realErr != nil {
		return fmt.Errorf("cannot establish what holds %s: %w", display, errors.Join(idErr, realErr))
	}
	chain, err := identityChain(preal, pid)
	if err != nil {
		return fmt.Errorf("refusing to restore into %s: %w", display, err)
	}
	if err := s.outsideSourcesByIdentity(chain, display); err != nil {
		return err
	}
	return newRestoreFolderPathCheck(s, filepath.Join(preal, filepath.Base(abs)))
}

// outsideSourcesByIdentity refuses when any entry of chain (a folder and the
// folders above it) is a registered source, matched by identity. An identity
// with no file ID (some network shares report none) matches nothing; the path
// checks cover those.
func (s *Store) outsideSourcesByIdentity(chain []idEntry, display string) error {
	snap, err := s.sourceSnapshot()
	if err != nil {
		return err
	}
	for _, src := range snap.srcs {
		if src.offline || src.gate == nil || len(src.gate.chain) == 0 {
			continue
		}
		sid := src.gate.chain[0].id
		if sid.idx == 0 {
			continue
		}
		for _, e := range chain {
			if e.id == sid {
				return fmt.Errorf("refusing: %s would be inside registered source %s (%s is that folder); Obelisk never writes into source data", display, src.registered, e.path)
			}
		}
	}
	return nil
}

// stillTheFolder checks that the new folder's path still names the folder that
// was created and is held open.
func (t *restoreTarget) stillTheFolder() error {
	id, err := pathIdentity(t.out)
	if err != nil || id != t.id {
		return fmt.Errorf("the restore folder %s was replaced while restoring; stopped", t.out)
	}
	return nil
}

// publish gives the unpacked files their real names (see publishRestored). In
// a new folder they are already in place: the work folder is removed and what
// was unpacked is checked through the folder's handle. Links and other special
// entries are removed and reported, as a guarded restore does not restore them.
func (t *restoreTarget) publish() (int, []string, error) {
	if t.dest != nil {
		return publishRestored(t.dest, t.work, t.made)
	}
	if err := t.stillTheFolder(); err != nil {
		return 0, nil, err
	}
	if err := removeKindInRoot(t.root, t.work.rel, kindRestoreWork); err != nil {
		return 0, nil, err
	}
	n := 0
	var warnings, special []string
	err := fs.WalkDir(t.root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case p == "." || d.IsDir():
		case d.Type().IsRegular():
			n++
		default:
			special = append(special, p)
		}
		return nil
	})
	// The restore unpacks only files and folders, so a link or special entry here
	// did not come from it: it is left as it is and reported.
	for _, p := range special {
		warnings = append(warnings, fmt.Sprintf("%s is in the restore folder but did not come from the package (it is a link or special file); it was left as it is", p))
	}
	return n, warnings, err
}

// closeRestoreTarget removes the work folder, and empties and removes a new
// restore folder that a failed restore leaves behind (everything in it came
// from this restore). The new folder is emptied through its handle; the folder
// itself is removed only while its path still names it.
func (a *App) closeRestoreTarget(t *restoreTarget, succeeded bool) {
	if t.dest != nil {
		if err := t.dest.removeWork(t.work.rel); err != nil {
			a.Store.Log("restore", fmt.Sprintf("could not remove the work folder %s in %s: %v", t.work.rel, t.dest.Name(), err))
		}
		t.dest.Close()
		return
	}
	if t.unreserve != nil {
		defer t.unreserve()
	}
	defer t.root.Close()
	_ = removeKindInRoot(t.root, t.work.rel, kindRestoreWork)
	if succeeded || !t.created {
		return
	}
	// Only what this restore unpacked (recorded by identity as it was made) is
	// removed; anything else that is there now is left, and the folder with it.
	left, err := removeMadeTree(t.root, t.made)
	if entries, rerr := fs.ReadDir(t.root.FS(), "."); rerr == nil && len(entries) > 0 {
		for _, e := range entries {
			left = append(left, e.Name())
		}
		a.Store.Log("restore", fmt.Sprintf("the restore into %s failed; %d item(s) there did not come from it and were left: %s", t.out, len(left), strings.Join(left, ", ")))
		return
	}
	if err == nil {
		if err = t.stillTheFolder(); err == nil {
			err = removeEmptyFolder(t.out, t.id) // removes only an empty folder, never a file
		}
	}
	if err != nil {
		a.Store.Log("restore", fmt.Sprintf("could not remove the restore folder %s after the restore failed: %v", t.out, err))
	}
}
