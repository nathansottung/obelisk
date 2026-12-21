package main

// destchoice.go — the user's decision about a destination with findings.
//
// Some destinations are acceptable only once the user has chosen what to do: a
// folder other accounts on this PC can change through a group Windows grants by
// default or through a specific account a tool added, a drive root, or a drive whose
// filesystem (exFAT, FAT32) cannot record permissions at all. Obelisk refuses to
// write to such a folder until the user picks one of three choices, none of them
// preselected (Make private is offered only for the groups Windows grants):
//
//   - Make this folder private: Obelisk removes the other groups from that one
//     folder's permissions, after showing the exact change and a second confirm.
//     Only the folder's own permissions change; nothing inside it is touched.
//   - Use it anyway: the user types "Continue". The choice is recorded against the
//     folder's volume and identity, with a fingerprint of the permissions from the
//     folder up to its drive root and the date. Any later change to those
//     permissions, or to the filesystem, makes Obelisk ask again.
//   - Pick another folder.
//
// All of this is enforced here, server-side: AuthorizeDestination refuses with a
// *DestinationChoiceError until a matching choice exists.

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"
)

// destUseAnywayWord is what the user types to use a folder anyway.
const destUseAnywayWord = "Continue"

// DestinationChoice is a recorded "Use it anyway" decision.
type DestinationChoice struct {
	Volume      uint64    `json:"volume"`      // volume serial (Windows) or device (Linux)
	Folder      uint64    `json:"folder"`      // the destination folder's own file ID on that volume
	Path        string    `json:"path"`        // where the folder was when the choice was made
	Fingerprint string    `json:"fingerprint"` // real owner, permissions and filesystem, folder up to drive root
	Choice      string    `json:"choice"`
	ChosenAt    time.Time `json:"chosen_at"`
	Findings    []string  `json:"findings,omitempty"` // what the user was told, for the record
	Keys        []string  `json:"keys,omitempty"`     // the kinds of finding the user accepted (findingKey)
	Intended    string    `json:"intended,omitempty"` // the folder the user chose to write into
}

// DestinationCheck is the answer to "can Obelisk write here?" for the UI and API.
type DestinationCheck struct {
	Path        string             `json:"path"`
	Folder      string             `json:"folder,omitempty"` // the folder written into
	Status      string             `json:"status"`           // pass | choose | chosen | refuse
	Reason      string             `json:"reason,omitempty"` // for refuse
	Findings    []destFinding      `json:"findings,omitempty"`
	Fingerprint string             `json:"fingerprint,omitempty"`
	Notice      *DestinationNotice `json:"notice,omitempty"`
	ChosenAt    *time.Time         `json:"chosen_at,omitempty"`
	// NewFolderOnly: this platform has no destination guard, so the only write
	// allowed is a restore into a folder that does not exist yet (see
	// newRestoreFolder). The UI then skips the guard's questions.
	NewFolderOnly bool `json:"new_folder_only,omitempty"`
}

// Destination check statuses.
const (
	destStatusPass   = "pass"   // nothing to decide
	destStatusChoose = "choose" // findings, and no matching choice: ask the user
	destStatusChosen = "chosen" // findings covered by a recorded choice
	destStatusRefuse = "refuse"
	// The folder does not exist yet. Nothing is created until the user confirms
	// Create (CreateDestination); its permissions are then read and checked.
	destStatusCreate = "create"
)

// Destination choices offered in a notice.
const (
	destChoiceMakePrivate = "make_private"
	destChoiceUseAnyway   = "use_anyway"
	destChoicePickAnother = "pick_another"
	destChoiceCreate      = "create"
)

// DestinationNotice is the plain-words explanation shown before a choice.
type DestinationNotice struct {
	Title   string              `json:"title"`
	Lines   []string            `json:"lines"`             // each begins with ✗ or ✓
	Details []string            `json:"details,omitempty"` // the longer list behind a "Details" disclosure
	Choices []DestinationOption `json:"choices"`           // in order; none preselected
	Text    string              `json:"text"`              // the whole notice as plain text
}

// DestinationOption is one choice in a notice.
type DestinationOption struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Detail string `json:"detail"`
}

// DestinationChoiceError refuses a write until the user has chosen. It carries
// the notice so a caller can show it.
type DestinationChoiceError struct {
	Check *DestinationCheck
}

func (e *DestinationChoiceError) Error() string {
	return fmt.Sprintf("choose what to do about %s before Obelisk writes there: %s", e.Check.Folder, e.Check.Notice.Title)
}

// destFingerprint condenses the permissions and filesystem of a folder and every
// folder above it. Any change to any of them changes the fingerprint.
func destFingerprint(chain []destLevel) string {
	h := sha256.New()
	for _, l := range chain {
		fmt.Fprintf(h, "%s\x00%s\x00%s\x00", normPath(l.path), l.fs, l.perms)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// CheckDestination reports, without writing into it, whether Obelisk may write
// to path and what the user must decide first.
func (s *Store) CheckDestination(path string) *DestinationCheck {
	in, err := s.inspectDestination(path)
	if err != nil {
		return &DestinationCheck{Path: path, Status: destStatusRefuse, Reason: err.Error(), NewFolderOnly: !destGuardAvailable}
	}
	defer in.anchor.Close()
	c := s.checkFromInspection(in)
	c.NewFolderOnly = !destGuardAvailable
	return c
}

func (s *Store) checkFromInspection(in *destInspection) *DestinationCheck {
	c := &DestinationCheck{Path: in.display, Folder: in.intended, Findings: in.findings, Fingerprint: in.fingerprint}
	switch {
	case len(in.missing) > 0:
		c.Status = destStatusCreate
		c.Notice = destCreateNotice(in)
	case len(in.findings) == 0:
		c.Status = destStatusPass
	case in.choice != nil:
		c.Status = destStatusChosen
		t := in.choice.ChosenAt
		c.ChosenAt = &t
	default:
		c.Status = destStatusChoose
		c.Notice = destNotice(in.intended, in.findings, in.stale, in.created, destCanMakePrivate(in))
	}
	return c
}

// destCanMakePrivate reports whether "Make this folder private" can resolve every
// finding: the folder exists, keeps permissions, is not a drive root, and the only
// findings are groups Windows grants on that folder itself.
func destCanMakePrivate(in *destInspection) bool {
	if !destMakePrivateSupported || len(in.findings) == 0 {
		return false
	}
	for _, f := range in.findings {
		if f.Kind != destFindingSharedGroup || normPath(f.Folder) != normPath(in.anchorCanon) {
			return false
		}
	}
	return true
}

// coveringChoice finds a recorded choice that still covers the inspected
// destination: one made for this very folder (same volume and file ID) whose
// fingerprint, the real permissions of the folder and every folder above it, is
// unchanged. A choice for this folder whose fingerprint no longer matches, or one
// made at this path for a folder that has since been replaced, is returned as
// stale, so the notice can say why Obelisk is asking again.
func (s *Store) coveringChoice(in *destInspection) (valid, stale *DestinationChoice) {
	s.mu.Lock()
	choices := make([]*DestinationChoice, 0, len(s.c.DestinationChoices))
	for _, c := range s.c.DestinationChoices {
		cp := *c
		cp.Keys = append([]string(nil), c.Keys...)
		choices = append(choices, &cp)
	}
	s.mu.Unlock()
	for _, c := range choices {
		// A choice recorded before destinations were created ahead of the question
		// was held by an existing parent for a folder below it; it covers nothing.
		if c.Intended != "" && normPath(c.Intended) != normPath(c.Path) {
			continue
		}
		if c.Volume == in.anchorID.vol && c.Folder == in.anchorID.idx {
			if c.Fingerprint == in.fingerprint {
				return c, nil
			}
			stale = c
			continue
		}
		if stale == nil && normPath(c.Path) == normPath(in.anchorCanon) {
			stale = c // the folder at this path was deleted (or moved) and replaced
		}
	}
	return nil, stale
}

// ChooseUseAnyway records the user's "Use it anyway" for path. typed must be
// exactly "Continue", and fingerprint must be the one the user was shown: if the
// folder changed since, the user must look again.
func (s *Store) ChooseUseAnyway(path, fingerprint, typed string) (*DestinationCheck, error) {
	if strings.TrimSpace(typed) != destUseAnywayWord {
		return nil, fmt.Errorf("type %s to use this folder anyway", destUseAnywayWord)
	}
	in, err := s.inspectDestination(path)
	if err != nil {
		return nil, err
	}
	defer in.anchor.Close()
	if len(in.findings) == 0 {
		return s.checkFromInspection(in), nil
	}
	if fingerprint != in.fingerprint {
		return nil, fmt.Errorf("the permissions of %s changed since you looked; check the folder again", in.intended)
	}
	rec := &DestinationChoice{Volume: in.anchorID.vol, Folder: in.anchorID.idx, Path: in.anchorCanon,
		Fingerprint: in.fingerprint, Choice: destChoiceUseAnyway, ChosenAt: time.Now().UTC()}
	rec.Intended = in.intended
	for _, f := range in.findings {
		rec.Findings = append(rec.Findings, destFindingSummary(f))
		if k := findingKey(f); !destContains(rec.Keys, k) {
			rec.Keys = append(rec.Keys, k)
		}
	}
	s.mu.Lock()
	kept := s.c.DestinationChoices[:0]
	for _, c := range s.c.DestinationChoices {
		if (c.Volume != rec.Volume || c.Folder != rec.Folder) && normPath(c.Path) != normPath(rec.Path) {
			kept = append(kept, c)
		}
	}
	s.c.DestinationChoices = append(kept, rec)
	err = s.writeCatalog() // not save(): a batching job must not hold back the user's choice
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	s.Log("destination", fmt.Sprintf("use anyway: %s (%s)", in.intended, strings.Join(rec.Findings, "; ")))
	in.choice = rec
	return s.checkFromInspection(in), nil
}

func destFindingSummary(f destFinding) string {
	switch f.Kind {
	case destFindingSharedGroup, destFindingNamedAccount:
		return f.Group + " can change " + f.Folder
	case destFindingDriveRoot:
		return f.Group + " can create folders in the drive root " + f.Folder
	case destFindingUnchecked:
		return f.Folder + " is on " + f.FS + ": permissions, hard links and file IDs not checked"
	}
	return f.Kind + " " + f.Folder
}

// ---- Make this folder private ------------------------------------------------

// DestinationPrivatePlan is the exact permission change "Make this folder
// private" will make, shown before it is applied.
type DestinationPrivatePlan struct {
	Folder  string   `json:"folder"`
	Before  []string `json:"before"`
	After   []string `json:"after"`
	Removed []string `json:"removed"`
	Token   string   `json:"token"`
	// StillShared lists folders inside (relative paths) that keep a grant for the
	// groups being removed: Make private changes only the folder itself.
	StillShared     []string `json:"still_shared"`
	StillSharedMore int      `json:"still_shared_more,omitempty"` // further folders not listed
	Note            string   `json:"note"`
	// The exact security descriptors, for anyone who wants to compare them.
	BeforeSDDL string `json:"before_sddl"`
	AfterSDDL  string `json:"after_sddl"`
}

// destPrivateChange is a platform-computed permission change for one folder.
type destPrivateChange struct {
	id                      fileIdent
	before, after           string
	beforeLines, afterLines []string
	removedLines            []string
	stillShared             []string
	stillSharedMore         int
}

type pendingPrivate struct {
	path    string
	change  *destPrivateChange
	expires time.Time
}

var (
	privateMu      sync.Mutex
	privatePending = map[string]*pendingPrivate{}
)

// destPrivateTTL is how long a shown permission change may be applied.
const destPrivateTTL = 10 * time.Minute

// PreviewMakePrivate works out the exact permission change that would make path
// private and returns it with a one-use token. Nothing is changed.
func (s *Store) PreviewMakePrivate(path string) (*DestinationPrivatePlan, error) {
	in, err := s.inspectDestination(path)
	if err != nil {
		return nil, err
	}
	defer in.anchor.Close()
	if !destCanMakePrivate(in) {
		return nil, fmt.Errorf("Obelisk can only make an existing NTFS folder private when the other groups are granted on that folder itself; choose Use it anyway or pick another folder")
	}
	var groups []string
	for _, f := range in.findings {
		groups = append(groups, f.SID)
	}
	ch, err := planPrivateFolder(in.anchorCanon, groups)
	if err != nil {
		return nil, err
	}
	if ch.id != in.anchorID {
		return nil, fmt.Errorf("%s changed while Obelisk was looking at it; check the folder again", in.anchorCanon)
	}
	tok := make([]byte, 16)
	if _, err := rand.Read(tok); err != nil {
		return nil, err
	}
	token := hex.EncodeToString(tok)
	privateMu.Lock()
	for k, p := range privatePending {
		if time.Now().After(p.expires) {
			delete(privatePending, k)
		}
	}
	privatePending[token] = &pendingPrivate{path: in.anchorCanon, change: ch, expires: time.Now().Add(destPrivateTTL)}
	privateMu.Unlock()
	note := fmt.Sprintf("Only the permissions of %s itself change, and it stops taking permissions from the folder above it. Files and folders already inside keep the permissions they have.", in.anchorCanon)
	if n := len(ch.stillShared) + ch.stillSharedMore; n > 0 {
		note += fmt.Sprintf(" Other accounts can still change %d folder(s) inside, listed here; Obelisk won't write into those.", n)
	}
	shared := ch.stillShared
	if shared == nil {
		shared = []string{}
	}
	return &DestinationPrivatePlan{Folder: in.anchorCanon, Before: ch.beforeLines, After: ch.afterLines,
		Removed: ch.removedLines, Token: token, BeforeSDDL: ch.before, AfterSDDL: ch.after,
		StillShared: shared, StillSharedMore: ch.stillSharedMore, Note: note}, nil
}

// ApplyMakePrivate applies the change a preview showed. confirmed is the user's
// second confirmation. The token is used once; the folder must still be the same
// folder with the same permissions as when the change was shown. Only that
// folder's permissions change; nothing inside it is touched.
func (s *Store) ApplyMakePrivate(path, token string, confirmed bool) (*DestinationCheck, error) {
	if !confirmed {
		return nil, fmt.Errorf("confirm the permission change before Obelisk makes it")
	}
	privateMu.Lock()
	p := privatePending[token]
	delete(privatePending, token)
	privateMu.Unlock()
	if p == nil || time.Now().After(p.expires) {
		return nil, fmt.Errorf("that permission change has expired or was already used; preview it again")
	}
	// Compare the folder, not its spelling: a short (8.3) name, a junction or a
	// different case can name the same folder the change was shown for.
	r, err := os.OpenRoot(strings.TrimSpace(path))
	if err != nil {
		return nil, fmt.Errorf("cannot open %s: %w", path, err)
	}
	id, err := rootIdentity(r)
	r.Close()
	if err != nil || id != p.change.id {
		return nil, fmt.Errorf("that permission change was shown for %s, not %s", p.path, path)
	}
	// It may have become a source since the change was shown. Obelisk never changes
	// a source, so this is decided on the sources now and held during the change.
	releasePrivate, err := s.reserveOutputPath(p.path)
	if err != nil {
		return nil, err
	}
	defer releasePrivate()
	if err := applyPrivateFolder(p.path, p.change); err != nil {
		return nil, err
	}
	s.Log("destination", "made private: "+p.path+" (removed "+strings.Join(p.change.removedLines, "; ")+")")
	return s.CheckDestination(path), nil
}

// ---- the notice ---------------------------------------------------------------

// destNotice writes the plain-words notice for a destination's findings.
func destNotice(folder string, findings []destFinding, stale *DestinationChoice, created []string, canMakePrivate bool) *DestinationNotice {
	n := &DestinationNotice{}
	var groups, named []string
	var root, unchecked *destFinding
	groupFolder, namedFolder := folder, folder
	perms := false
	for i := range findings {
		f := &findings[i]
		switch f.Kind {
		case destFindingSharedGroup:
			if !destContains(groups, f.Group) {
				groups = append(groups, f.Group)
			}
			groupFolder = f.Folder
			perms = perms || f.Permissions
		case destFindingNamedAccount:
			if !destContains(named, f.Group) {
				named = append(named, f.Group)
			}
			namedFolder = f.Folder
		case destFindingDriveRoot:
			root = f
		case destFindingUnchecked:
			unchecked = f
		}
	}
	if stale != nil {
		n.Lines = append(n.Lines, fmt.Sprintf("✗ You chose to use this folder on %s, but the folder, its permissions or its drive have changed since, so Obelisk is asking again.", stale.ChosenAt.Format("2 January 2006")))
	}
	if len(created) > 0 {
		n.Lines = append(n.Lines, fmt.Sprintf("✓ Obelisk created the empty folder %s so it could read the permissions it was given. Nothing else is written there until you choose.", strings.Join(created, ", ")))
	}
	switch {
	case len(groups) > 0:
		n.Title = "Other accounts on this PC can change this folder"
		can := "add, change and delete files in it"
		why := "✗ Why it matters: Another account on this PC could change or delete your backup copies, and you might not find out until you need them."
		if perms {
			can = "add, change and delete files in it, and change who can use it"
			why = "✗ Why it matters: Another account on this PC could change or delete your backup copies, and could also change the folder's permissions, for example to undo Make private or to lock you out."
		}
		n.Lines = append(n.Lines,
			fmt.Sprintf("✗ What we found: %s lets %s %s. %s Windows sets this up for folders made directly on a drive.", groupFolder, joinAnd(groups), can, groupMeaning(groups)),
			why)
		if groupFolder != folder {
			n.Lines = append(n.Lines, fmt.Sprintf("✗ Obelisk will write into %s, inside that folder, so the same applies there.", folder))
		}
	case root != nil:
		n.Title = "This is the top folder of a drive"
		n.Lines = append(n.Lines,
			fmt.Sprintf("✗ What we found: %s is the top folder of its drive, and Windows lets %s (anyone who signs in to this PC) create folders there.", root.Folder, root.Group),
			"✗ Why it matters: Another account on this PC could create a folder with the name Obelisk is about to use. Obelisk will not write into a folder another account made, so your backup could stop part-way.")
	case len(named) > 0:
		n.Title = "Another account on this PC can change this folder"
	case unchecked != nil:
		n.Title = "This drive can't record who may change files"
	}
	if len(named) > 0 {
		n.Lines = append(n.Lines,
			strings.TrimRight(fmt.Sprintf("✗ What we found: %s lets %s add, change and delete files in it. Windows does not set this up by default, so a person or a program added it. %s", namedFolder, joinAnd(named), groupMeaning(named)), " "),
			"✗ Why it matters: That account, or a program running as it, could change or delete your backup copies, and you might not find out until you need them.")
		if namedFolder != folder {
			n.Lines = append(n.Lines, fmt.Sprintf("✗ Obelisk will write into %s, inside that folder, so the same applies there.", folder))
		}
	}
	if unchecked != nil {
		n.Lines = append(n.Lines,
			fmt.Sprintf("✗ What we found: %s is on %s drive, which can't record who may change files.", unchecked.Folder, withArticle(unchecked.FS)),
			"✗ What that means: any account, on any PC this drive is plugged into, could change or delete your backup copies. Obelisk still reads every copy back and compares it with the original.")
		if unchecked.MaxFile > 0 {
			n.Lines = append(n.Lines, "✗ File size: "+unchecked.FS+" can't hold a file larger than 4 GB. Obelisk refuses such a job before it copies anything.")
		}
		n.Details = append(n.Details,
			fmt.Sprintf("✗ Checks that could not run: %s has no folder permissions, no hard links and no stable file IDs.", unchecked.FS),
			"✗ Who can change the folder: any account, on any PC this drive is plugged into.",
			"✗ Whether a file is the one Obelisk checked a moment ago: a file swapped during a copy might go unnoticed.",
			"✓ Hard links: "+unchecked.FS+" can't make them, so a backup copy can't share its contents with another file. You lose nothing here.")
	}
	if len(named) > 0 {
		n.Lines = append(n.Lines, "✓ Who it's fine for: If you know why "+joinAnd(named)+" has this access and you trust it, this is usually fine. If you don't recognize it, pick another folder.")
	} else if unchecked != nil && len(groups) == 0 && root == nil {
		n.Lines = append(n.Lines, "✓ Who it's fine for: If this drive stays with you and only your own PCs use it, this is usually fine.")
	} else {
		n.Lines = append(n.Lines, "✓ Who it's fine for: If you're the only person who signs in to this PC, this is usually fine.")
	}

	pickAnother := "Nothing is written here. Choose a different folder, such as one inside your user folder or on another drive."
	if len(created) > 0 {
		pickAnother = "Nothing more is written here, and you can delete the empty folder Obelisk made. Choose a different folder, such as one inside your user folder or on another drive."
	}
	if canMakePrivate {
		n.Choices = append(n.Choices, DestinationOption{ID: destChoiceMakePrivate, Label: "Make this folder private",
			Detail: fmt.Sprintf("Obelisk removes %s from the permissions of %s, so only you, Administrators and Windows itself can change it. You'll see the exact change and confirm it first. Files and folders already inside keep the permissions they have, so other accounts may still be able to change them; Obelisk won't write into any of those.", joinAnd(groups), groupFolder)})
	}
	n.Choices = append(n.Choices,
		DestinationOption{ID: destChoiceUseAnyway, Label: "Use it anyway",
			Detail: fmt.Sprintf("Type %s to confirm. Obelisk records your choice for this folder, with today's date, and asks again if its permissions or its drive change.", destUseAnywayWord)},
		DestinationOption{ID: destChoicePickAnother, Label: "Pick another folder",
			Detail: pickAnother})

	var b strings.Builder
	b.WriteString(n.Title + "\n\n")
	for _, l := range n.Lines {
		b.WriteString(l + "\n")
	}
	if len(n.Details) > 0 {
		b.WriteString("\nDetails:\n")
		for _, l := range n.Details {
			b.WriteString(l + "\n")
		}
	}
	b.WriteString("\nChoose one:\n")
	for _, c := range n.Choices {
		b.WriteString("  ( ) " + c.Label + ": " + c.Detail + "\n")
	}
	n.Text = strings.TrimRight(b.String(), "\n")
	return n
}

func groupMeaning(groups []string) string {
	var parts []string
	for _, g := range groups {
		switch g {
		case "Authenticated Users":
			parts = append(parts, "Authenticated Users means anyone who signs in to this PC.")
		case "Users":
			parts = append(parts, "Users means every standard account on this PC.")
		}
	}
	return strings.Join(parts, " ")
}

func joinAnd(items []string) string {
	switch len(items) {
	case 0:
		return ""
	case 1:
		return items[0]
	}
	return strings.Join(items[:len(items)-1], ", ") + " and " + items[len(items)-1]
}

func destContains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// destBeforeCreate is a test seam: it runs after the check and before folders are made.
var destBeforeCreate func()

// CreateDestination creates a destination that does not exist yet, once the user
// has confirmed "Create <folder>", and then checks it like any other: its real
// permissions are read and, when they need it, the user is asked about them.
//
// folder must be the folder the check showed (DestinationCheck.Folder), so a
// confirmation shown for one place cannot create another. The folders are created
// one at a time below the existing one, each parent decided against the sources
// and the platform policy first (createDestComponents). Nothing is written into
// them.
func (s *Store) CreateDestination(path, folder string, confirmed bool) (*DestinationCheck, error) {
	in, err := s.inspectDestination(path)
	if err != nil {
		return nil, err
	}
	if len(in.missing) == 0 {
		defer in.anchor.Close()
		return s.checkFromInspection(in), nil // it exists: nothing to create
	}
	if normPath(folder) != normPath(in.intended) {
		in.anchor.Close()
		return nil, fmt.Errorf("that confirmation was for %s, not %s; check the destination again", folder, in.intended)
	}
	if !confirmed {
		in.anchor.Close()
		return nil, fmt.Errorf("confirm Create %s before Obelisk makes the folder", in.intended)
	}
	if destBeforeCreate != nil {
		destBeforeCreate()
	}
	// Decided on the sources as they are now, and held while the folders are made.
	snap, releaseCreate, err := s.reserveOutputPathSnap(in.intended)
	if err != nil {
		in.anchor.Close()
		return nil, err
	}
	defer releaseCreate()
	root, _, created, err := createDestComponents(in.anchor, in.anchorCanon, in.missing, snap, in.display)
	// The folders just made, by identity, so an undo removes only those.
	createdIDs := folderIdentities(created)
	if err != nil {
		return nil, withCreatedNote(err, removeMadeFolders(created, createdIDs))
	}
	root.Close()
	if err := flushMadeFolders(created); err != nil {
		return nil, withCreatedNote(fmt.Errorf("the drive did not confirm that the new folder is stored: %w", err), removeMadeFolders(created, createdIDs))
	}
	s.Log("destination", "created "+strings.Join(created, ", "))
	after, err := s.inspectDestination(path)
	if err != nil {
		return nil, withCreatedNote(err, removeMadeFolders(created, createdIDs))
	}
	defer after.anchor.Close()
	if len(after.missing) > 0 {
		return nil, fmt.Errorf("%s still does not exist after creating it; check the destination again", in.intended)
	}
	after.created = created
	return s.checkFromInspection(after), nil
}

// destCreateNotice asks to create a destination that does not exist yet.
func destCreateNotice(in *destInspection) *DestinationNotice {
	// The folder is named once. It is a question, not a problem: nothing is wrong yet.
	n := &DestinationNotice{Title: "Create this folder?"}
	what := "Obelisk makes it empty"
	if len(in.missing) > 1 {
		above := "folder above it that is"
		if len(in.missing) > 2 {
			above = "folders above it that are"
		}
		what = fmt.Sprintf("Obelisk makes it, and the %d %s missing, empty", len(in.missing)-1, above)
	}
	n.Lines = append(n.Lines,
		in.intended,
		what+", then reads the permissions it gets and checks them before writing anything there. If other accounts could change it, you are asked about that next.")
	n.Choices = []DestinationOption{
		{ID: destChoiceCreate, Label: "Create folder", Detail: "Make the folder, then check it."},
		{ID: destChoicePickAnother, Label: "Pick another folder", Detail: "Nothing is created or written. Choose a folder that already exists, or another place to create one."},
	}
	var b strings.Builder
	b.WriteString(n.Title + "\n\n")
	for _, l := range n.Lines {
		b.WriteString(l + "\n")
	}
	b.WriteString("\nChoose one:\n")
	for _, c := range n.Choices {
		b.WriteString("  ( ) " + c.Label + ": " + c.Detail + "\n")
	}
	n.Text = strings.TrimRight(b.String(), "\n")
	return n
}

// withArticle puts "a" or "an" before a file system name as it is said: an exFAT
// drive, a FAT32 drive, an NTFS drive.
func withArticle(fs string) string {
	if strings.HasPrefix(strings.ToLower(fs), "exfat") || strings.HasPrefix(strings.ToLower(fs), "ntfs") {
		return "an " + fs
	}
	return "a " + fs
}
