package main

// optical.go — optical burning defaults and the optional dvdisaster ECC layer.
//
// xorriso is the documented DEFAULT burner: it is free, actively maintained,
// cross-platform, scriptable, and (unlike GUI tools) leaves an auditable command
// line. dvdisaster adds an OPTIONAL second layer of protection that par2 cannot:
// sector-geometry (Reed–Solomon) ECC computed over the whole disc image, so a
// scratch that wipes out a run of physical sectors is recoverable even before a
// single file is read. The two layers are independent and complementary — and,
// crucially, neither is required: the RESTORE.txt paragraph says so in plain words,
// because par2 repair of the payload works regardless of whether dvdisaster was
// ever used.

import (
	"runtime"
	"strings"
)

// opticalKinds are the media kinds that are burned discs (as opposed to tape/HDD).
var opticalKinds = map[string]bool{
	"BD-R25": true, "BD-R50": true, "BD-R100": true, "DVD-R": true, "DVD-DL": true,
}

// isOpticalKind reports whether a media kind is a burnable optical disc.
func isOpticalKind(kind string) bool { return opticalKinds[strings.ToUpper(strings.TrimSpace(kind))] }

// The suggested burn commands. None is saved for anyone: the Settings page offers
// the one for the computer Obelisk runs on, and {SRC}/{LABEL} are filled in at
// burn time (see BurnNext). Neither ejects: the disc is read back straight after.
// The operator sets their real drive.
//
// xorrisoBurnCommand turns Joliet on so Windows sees the full file names.
const xorrisoBurnCommand = `xorriso -outdev /dev/sr0 -volid "{LABEL}" -blank as_needed -joliet on -map "{SRC}" / -commit`

// imgburnFileSystem is the file system ImgBurn is told to write, so that a file
// over 4 GB does not make it stop and ask: UDF has no such limit, ISO9660 does.
// NOT YET TRIED ON A REAL DISC; change it here if a real burn says otherwise.
const imgburnFileSystem = `/FILESYSTEM "UDF" /UDFREVISION "2.50"`

// /ROOTFOLDER YES answers ImgBurn's "Root Folder" question, so the folder's contents
// are at the top of the disc, as with xorriso. Not yet tried on a real disc either.
const imgburnBurnCommand = `"C:\Program Files (x86)\ImgBurn\ImgBurn.exe" /MODE BUILD /BUILDOUTPUTMODE DEVICE /BUILDINPUTMODE STANDARD /DEST E: /SRC "{SRC}" /VOLUMELABEL "{LABEL}" ` + imgburnFileSystem + ` /ROOTFOLDER YES /START /CLOSESUCCESS /NOIMAGEDETAILS`

// defaultBurnCommand is the default away from Windows.
const defaultBurnCommand = xorrisoBurnCommand

// burnGOOS is the system Obelisk runs on. A variable so tests can try the others.
var burnGOOS = runtime.GOOS

// suggestedBurnCommand is the command offered for this computer: the one that
// burns, not the one showing the page.
func suggestedBurnCommand() string {
	if burnGOOS == "windows" {
		return imgburnBurnCommand
	}
	return defaultBurnCommand
}

// burnCommandNote says what a saved burn command is missing that the suggested
// ones now have, or "". The command itself is never changed.
func burnCommandNote(cmd string) string {
	args, err := parseBurnCommand(cmd)
	if err != nil {
		return ""
	}
	// value is the word after the last use of an option (the last one wins), and
	// whether it was given.
	value := func(is func(string) bool) (v string, given bool) {
		for i := 1; i < len(args); i++ {
			if is(args[i]) && i+1 < len(args) {
				v, given = args[i+1], true
			}
		}
		return v, given
	}
	named := func(name string) func(string) bool {
		return func(a string) bool { return strings.EqualFold(a, name) }
	}
	xorrisoCommand := func(name string) func(string) bool {
		return func(a string) bool {
			return strings.HasPrefix(a, "-") && strings.EqualFold(strings.TrimLeft(a, "-"), name)
		}
	}
	switch burnPrograms[strings.TrimSuffix(strings.ToLower(burnProgramName(args[0])), ".exe")] {
	case burnStyleXorriso:
		if _, cdrecord := value(xorrisoCommand("as")); cdrecord { // no -map to add it before
			return ""
		}
		if v, _ := value(xorrisoCommand("joliet")); !strings.EqualFold(v, "on") {
			use := "use the suggested command in Settings"
			if burnGOOS == "windows" {
				use = "switch to ImgBurn, a different program, with the suggested command in Settings"
			}
			return "Your burn command does not turn on Joliet, so Windows may show changed file names on the discs. Add -joliet on before -map, or " + use + "."
		}
	case burnStyleImgBurn:
		if v, _ := value(named("/FILESYSTEM")); !strings.Contains(strings.ToUpper(v), "UDF") {
			return "Your burn command does not choose UDF, so ImgBurn may stop and ask when a file is over 4 GB. Use the suggested command in Settings, with your drive letter."
		}
		if _, given := value(named("/ROOTFOLDER")); !given { // NO is an answer too
			return "Your burn command does not answer ImgBurn's Root Folder question, so it may stop and ask. Use the suggested command in Settings, with your drive letter."
		}
	}
	return ""
}

// xorrisoAdds is what External tools says xorriso is for.
func xorrisoAdds() string {
	if burnGOOS == "windows" {
		return "Burns Blu-ray/DVD discs. A free burner; on Windows the suggested one is ImgBurn."
	}
	return "Burns Blu-ray/DVD discs — the free default burner."
}

// dvdisasterAugmentHint documents the ALTERNATIVE manual flow: augment an ISO with
// an embedded ECC layer BEFORE burning, so the ECC rides inside the disc itself.
// This differs from Obelisk's automatic path (burn_ecc), which computes an
// external <name>.ecc from the disc AFTER it verifies. Kept as reference for
// operators who prefer the embedded style; Obelisk never runs it automatically.
const dvdisasterAugmentHint = `xorriso -as mkisofs -V "{LABEL}" -o {LABEL}.iso "{SRC}"  &&  dvdisaster -i {LABEL}.iso -mRS02 -c   # then burn {LABEL}.iso`

// opticalEccParagraph is appended to RESTORE.txt for optical packages. It states
// the belt-and-suspenders truth: dvdisaster is an OPTIONAL extra layer, and par2
// repair of the payload works whether or not it was ever applied. The ECC file for
// a disc is <name>.ecc; because it is computed AFTER the disc verifies, it rides on
// the NEXT disc in the set or is kept in staging (per burn_ecc_carry) — never on
// the disc it protects.
func opticalEccParagraph(name string, eccEnabled bool) string {
	ecc := name + ".ecc"
	applied := "This disc MAY be covered by a dvdisaster ECC file"
	if eccEnabled {
		applied = "This disc is intended to be covered by a dvdisaster ECC file"
	}
	return `
OPTICAL ECC (optional, second layer) — ` + applied + ` named ` + ecc + `.
dvdisaster (open source, dvdisaster.jcea.es) adds sector-geometry Reed–Solomon ECC
over the whole disc image, healing scratches that wipe out runs of physical sectors.
Because ` + ecc + ` is computed after this disc is verified, it lives on the NEXT
disc in the set or in the operator's staging folder — not on this disc. If this disc
develops read errors and the ECC file is at hand:
     dvdisaster -d <this-drive> -e ` + ecc + ` -f      (repair the disc from its ECC)
It is a COMPLEMENT to par2, not a replacement. **par2 repair of the payload works
regardless** — you never need dvdisaster to restore this package:
     par2 repair PAYLOAD.par2
The three-tool restore (par2 -> gpg -> tar) below is the guarantee; disc-level ECC
is insurance on the physical medium.
`
}
