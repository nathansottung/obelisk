package main

// recoverykit.go — the "hand this to a stranger in 2060" export.
//
// One self-contained folder: plain-language instructions that name several
// independent open-source tools per step (so no single project going dark
// can strand the archive), a full media inventory, the 30-year runbook, and
// one QR card per key. It deliberately contains secrets (the QR payloads),
// so the generator shouts about storing it like a keystore.

import (
	_ "embed"
	"encoding/base64"
	"fmt"
	"sort"
	"strings"
	"time"

	qrcode "github.com/skip2/go-qrcode"
)

//go:embed docs/RESTORE_RUNBOOK.md
var restoreRunbook []byte

const recoveryKitWarning = "This kit contains key QR codes whose payloads ARE the package passphrases in the clear. " +
	"Anyone holding this folder can decrypt every encrypted package. Store and transport it as securely as your keystores."

// BuildRecoveryKit writes the kit into outputDir/obelisk-recovery-kit and
// returns a summary. It never fails the whole job over one unreachable key —
// those are recorded as warnings so the rest of the kit still gets written.
func (a *App) BuildRecoveryKit(outputDir string, progress func(float64, string)) (map[string]any, error) {
	cfg, cfgErr := a.LoadConfig()
	if cfgErr != nil {
		return nil, cfgErr
	}
	if strings.TrimSpace(outputDir) == "" {
		return nil, fmt.Errorf("output_dir required")
	}
	// The kit (with its secret QR cards) is WRITTEN here — never into source data.
	// The folder is decided by real location and every file is written beneath
	// it, staged and named once it reads back (see outfolder.go).
	out, err := a.openOutFolder(outputDir)
	if err != nil {
		return nil, err
	}
	defer out.Close()
	// A new kit never meets an earlier one: its name sorts by when it was made,
	// and it names the earlier kits in this folder it supersedes, which are left
	// exactly as they were (export_names.go).
	now := time.Now()
	kitRel := freshExportName(out, exportKinds["kit"].prefix, "", now)
	supersedes := earlierExports(out, exportKinds["kit"], kitRel)
	keysRel := kitRel + "/keys"
	if err := out.MkdirAll(keysRel); err != nil {
		return nil, err
	}
	kit := out.Join(kitRel)

	chunks := a.Store.Chunks(0)
	keys := a.Store.KeyMetas()
	volm := map[int]*Volume{}
	for _, v := range a.Store.Volumes() {
		volm[v.ID] = v
	}
	var warnings []string

	progress(0.15, "inventory")
	versionsMD, err := a.retainedVersionsMD()
	if err != nil {
		return nil, err
	}
	inventory := mediaInventoryMD(chunks, volm) + versionsMD
	if err := out.WriteFile(kitRel+"/"+"MEDIA_INVENTORY.md", []byte(inventory), 0o644); err != nil {
		return nil, err
	}

	progress(0.35, "readme")
	vols := map[int]bool{}
	for _, c := range chunks {
		for _, cp := range c.Copies {
			if !cp.Superseded {
				vols[cp.VolumeID] = true
			}
		}
	}
	info := exportInfo(exportKinds["kit"], kitRel, now, []string{
		fmt.Sprintf("%d package(s) across %d volume(s) (MEDIA_INVENTORY.md)", len(chunks), len(vols)),
		fmt.Sprintf("%d key(s), one QR card each (keys/)", len(keys)),
		"the restore runbook, the format census, each archive's structure export, and the escrow tools",
	}, supersedes)
	if err := out.WriteFile(kitRel+"/"+exportInfoName, info, 0o644); err != nil {
		return nil, err
	}
	if err := out.WriteFile(kitRel+"/"+"README_RECOVERY.md", []byte(recoveryReadmeMD(len(chunks), len(keys))), 0o644); err != nil {
		return nil, err
	}

	progress(0.55, "runbook")
	if err := out.WriteFile(kitRel+"/"+"RESTORE_RUNBOOK.md", restoreRunbook, 0o644); err != nil {
		return nil, err
	}

	// Format sustainability: what formats these archives hold and how to read
	// them — so "which tools open a .NEF in 2050?" travels with the kit.
	progress(0.62, "format census")
	census, err := a.FormatCensus(0)
	if err != nil {
		return nil, err
	}
	if err := out.WriteFile(kitRel+"/"+"FORMATS.md", []byte(formatCensusMD(census)), 0o644); err != nil {
		return nil, err
	}

	// Structure companion: the hash-keyed "what should exist and where" for each
	// archive — the organization scheme, printable, so it survives the catalog. It
	// carries paths + hashes but ZERO file content.
	progress(0.64, "structure companion")
	var structDocs []string
	for _, c := range a.Store.Collections() {
		exp, err := a.StructureExport(c.ID)
		if err != nil || len(exp.Files) == 0 {
			continue
		}
		// A kit that silently drops members is worse than no kit — the operator would
		// trust an incomplete kit. So a failed structure-companion write FAILS the kit
		// job (logged too, for the event trail), rather than producing a partial kit.
		fn := "STRUCTURE-" + safeName(c.Name) + ".md"
		if err := out.WriteFile(kitRel+"/"+fn, []byte(StructureMarkdown(exp)), 0o644); err != nil {
			a.Store.Log("recoverykit", "structure companion write failed: "+err.Error())
			return nil, fmt.Errorf("writing recovery kit member %s: %w", fn, err)
		}
		structDocs = append(structDocs, fn)
		// The machine-readable twins ride along too (re-importable on a fresh machine).
		jn := "STRUCTURE-" + safeName(c.Name) + ".json"
		if err := out.WriteFile(kitRel+"/"+jn, exportJSON(exp), 0o644); err != nil {
			a.Store.Log("recoverykit", "structure companion write failed: "+err.Error())
			return nil, fmt.Errorf("writing recovery kit member %s: %w", jn, err)
		}
		cn := "STRUCTURE-" + safeName(c.Name) + ".csv"
		if err := out.WriteFile(kitRel+"/"+cn, StructureCSV(exp), 0o644); err != nil {
			a.Store.Log("recoverykit", "structure companion write failed: "+err.Error())
			return nil, fmt.Errorf("writing recovery kit member %s: %w", cn, err)
		}
	}

	// Escrow Bundle: the archive preserves its own reader. The Kit always gets the
	// FULL bundle (source + binaries + toolchain) — it is the canonical, off-site
	// belt-and-suspenders home. Never fail the kit over it: a missing cache just
	// means a smaller bundle plus a recorded note.
	progress(0.66, "escrow bundle")
	escrowPlan := a.planEscrow(EscrowFull, cfg.EscrowIncludeReaders, census, cfg)
	escrowSummary, escErr := a.writeEscrowBundleTo(out, kitRel, escrowPlan, func(f float64, m string) { progress(0.66+0.02*f, m) })
	if escErr != nil {
		warnings = append(warnings, "escrow bundle: "+escErr.Error())
	} else if escrowPlan.MissingCount > 0 {
		warnings = append(warnings, fmt.Sprintf("escrow bundle: %d component(s) not cached and omitted (%s) — run 'Fetch escrow cache' then regenerate for a complete bundle",
			escrowPlan.MissingCount, strings.Join(escrowPlan.MissingNames, ", ")))
	}

	progress(0.7, "key QR cards")
	qrWritten := 0
	var keyPages []string // printable one-key-per-page HTML sections (QR + typable grid)
	for i, k := range keys {
		// The .txt card never carries the passphrase — only ref + fingerprint. The
		// secret lives in the QR (.png), the typable key sheet (.sheet.txt), and the
		// printable page (KEYS.html) — all the SAME secret, in scan- and type-able form.
		card := fmt.Sprintf("Obelisk key card\nkey_ref:      %s\nfingerprint:  %s (SHA-256 of the passphrase)\nnote:         %s\n\n"+
			"The passphrase itself is NOT written here in plaintext. It lives inside\n"+
			"%[4]s.png (QR payload  MNEMO1|<key_ref>|<passphrase>), the typable\n"+
			"%[4]s.sheet.txt (retype it — each line self-checks with CRC-16), the printable\n"+
			"KEYS.html key page (QR + typable grid, one key per printed page), and your\n"+
			"keystore files. QR and typed forms carry the SAME secret.\n",
			k.Ref, k.Fingerprint, k.Note, k.Ref)
		if err := out.WriteFile(keysRel+"/"+k.Ref+".txt", []byte(card), 0o600); err != nil {
			return nil, err
		}
		pass, err := a.Passphrase(k.Ref)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("key %s: no reachable keystore holds it — QR card + sheet omitted (%v)", k.Ref, err))
			continue
		}
		png, err := qrcode.Encode("MNEMO1|"+k.Ref+"|"+pass, qrcode.Medium, 320)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("key %s: QR encode failed (%v)", k.Ref, err))
			continue
		}
		if err := out.WriteFile(keysRel+"/"+k.Ref+".png", png, 0o600); err != nil {
			return nil, err
		}
		// Typable key sheet — same secret as the QR, no scanner required.
		if err := out.WriteFile(keysRel+"/"+k.Ref+".sheet.txt",
			[]byte(keySheet(k.Ref, k.Note, k.Fingerprint, pass)), 0o600); err != nil {
			return nil, err
		}
		// Printable page — QR and the typable grid together, one key per page.
		dataURI := "data:image/png;base64," + base64.StdEncoding.EncodeToString(png)
		keyPages = append(keyPages, keyPageHTML(k.Ref, k.Note, k.Fingerprint, pass, dataURI))
		qrWritten++
		progress(0.7+0.28*float64(i+1)/float64(len(keys)), "key QR cards")
	}
	// One printable document, one key per page: open in a browser and print.
	if len(keyPages) > 0 {
		if err := out.WriteFile(keysRel+"/KEYS.html",
			[]byte(keyPagesDocument(strings.Join(keyPages, "\n"))), 0o600); err != nil {
			return nil, err
		}
	}

	a.Store.Log("recoverykit", fmt.Sprintf("%s (%d packages, %d keys, %d QR cards)", kit, len(chunks), len(keys), qrWritten))
	progress(1.0, "done")
	return map[string]any{
		"output_dir": kit, "chunks": len(chunks), "keys": len(keys),
		"qr_cards": qrWritten, "warning": recoveryKitWarning, "warnings": warnings,
		"escrow": escrowSummary, "structure_docs": structDocs,
	}, nil
}

func mediaInventoryMD(chunks []*Chunk, volm map[int]*Volume) string {
	var b strings.Builder
	b.WriteString("# Media Inventory\n\n")
	b.WriteString("Generated " + time.Now().UTC().Format(time.RFC3339) + " — every package Obelisk has cataloged.\n\n")
	b.WriteString("`Payload SHA-256` is the hash of the file as written to the medium: the ciphertext ")
	b.WriteString("`<name>.tar.gpg` for encrypted packages, the plain tar `<name>.tar` for unencrypted ones ")
	b.WriteString("(the `Payload` column gives each package's exact filename). It is what you check with `sha256sum` before restoring.\n\n")
	if len(chunks) == 0 {
		b.WriteString("_No packages cataloged yet._\n")
		return b.String()
	}
	anyPrivate := false
	b.WriteString("| Package | Payload file | Media | Written destination | Size (bytes) | Payload SHA-256 | Encrypted | Manifest | Key ref | Files |\n")
	b.WriteString("|-------|--------------|-------|---------------------|-------------:|-----------------|-----------|----------|---------|------:|\n")
	for _, c := range chunks {
		dest := c.WrittenDest
		if dest == "" {
			dest = "(not yet written)"
		}
		key := c.KeyRef
		enc := "no"
		if c.Encrypted {
			enc = "yes"
		}
		if key == "" {
			key = "—"
		}
		hash := c.EncHash
		if hash == "" {
			hash = "(not built)"
		}
		manifest := "plaintext"
		if c.PrivateManifest {
			manifest, anyPrivate = "encrypted (.gpg)", true
		}
		b.WriteString(fmt.Sprintf("| %s | `%s` | %s | %s | %d | `%s` | %s | %s | %s | %d |\n",
			mdCell(c.Name), payloadName(c), mdCell(c.MediaKind), mdCell(dest), c.EncBytes, hash, enc, manifest, mdCell(key), c.FileCount))
	}
	if anyPrivate {
		b.WriteString("\n**Private media:** packages marked `encrypted (.gpg)` above shipped their file " +
			"listing to the medium as `NAME.manifest.json.gpg` (no plaintext filenames on the tape/disc). " +
			"To read one, decrypt with the package's key passphrase (QR card in `keys/`):\n\n" +
			"    gpg -d NAME.manifest.json.gpg\n")
	}

	// Physical volumes: the drives/tapes/discs themselves, with the device
	// identity resolved at register/adopt time — so a serial on a shelf label can
	// be matched back to the catalog, and a dead drive identified by model/serial.
	writeVolumesTable(&b, volm)

	// Copies & placement: where each package physically lives, straight from the
	// catalog's copies and (for spanned packages) per-segment records.
	b.WriteString("\n## Copies & placement\n\n")
	b.WriteString("Which physical volume each package lives on, and — for spanned packages — the exact tape each segment was written to. Locate a medium here, then follow its `RESTORE.txt`.\n")
	for _, c := range chunks {
		b.WriteString("\n### " + c.Name + "\n\n")
		writeCopiesTable(&b, c, volm)
		if c.Spanned && len(c.Segments) > 0 {
			writeSegmentsTable(&b, c, volm)
		}
	}
	return b.String()
}

// writeVolumesTable lists every registered volume with its physical device
// identity (serial/model/capacity), the "which drive is this, really?" record.
func writeVolumesTable(b *strings.Builder, volm map[int]*Volume) {
	// Stable order by ID; skip the auto "(unregistered)" bucket when it's the only
	// thing present and carries no identity.
	ids := make([]int, 0, len(volm))
	for id := range volm {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	rows := 0
	var body strings.Builder
	anyNote := false
	for _, id := range ids {
		v := volm[id]
		if v == nil {
			continue
		}
		serial := v.Serial
		if serial == "" {
			serial = "—"
		} else if v.DeviceNote != "" {
			serial += " *"
			anyNote = true
		}
		model := v.Model
		if model == "" {
			model = "—"
		}
		cap := "—"
		if v.DeviceSize > 0 {
			cap = humanBytes(v.DeviceSize)
		}
		barcode := v.Barcode
		if barcode == "" {
			barcode = "—"
		}
		loc := v.Location
		if loc == "" {
			loc = "—"
		}
		label := v.Label
		if v.DriveEncrypted {
			label += " (drive-encrypted)" // drive-level AES — flagged loud in the notes below
		}
		body.WriteString(fmt.Sprintf("| %s | %s | %s | %s | %s | %s | %s |\n",
			mdCell(label), mdCell(barcode), mdCell(v.Kind), mdCell(loc), mdCell(serial), mdCell(model), cap))
		rows++
	}
	if rows == 0 {
		return
	}
	b.WriteString("\n## Physical volumes\n\n")
	b.WriteString("Every registered medium and — where the OS could resolve it — the drive's real serial, model, and capacity (captured when the volume was registered or media adopted).\n\n")
	b.WriteString("| Label | Barcode | Kind | Location | Serial | Model | Capacity |\n")
	b.WriteString("|-------|---------|------|----------|--------|-------|---------:|\n")
	b.WriteString(body.String())
	if anyNote {
		b.WriteString("\n\\* Serial reported via a USB/1394 bridge or dock may be the enclosure's, not the drive's — treat it as a hint, not a fingerprint.\n")
	}
	// Drive-level AES (stenc/LTO hardware) is a decade-scale trap — shout about it.
	var enc []*Volume
	for _, id := range ids {
		if v := volm[id]; v != nil && v.DriveEncrypted {
			enc = append(enc, v)
		}
	}
	if len(enc) > 0 {
		b.WriteString("\n> ### DRIVE-ENCRYPTED MEDIA — READ THIS\n>\n> " + driveEncWarning + "\n>\n")
		for _, v := range enc {
			line := "> - This medium **ALSO requires a drive-level key** — **" + mdCell(v.Label) + "**"
			if v.Barcode != "" {
				line += " (barcode `" + mdCell(v.Barcode) + "`)"
			}
			if v.DriveEncNote != "" {
				line += " — drive key: " + mdCell(v.DriveEncNote)
			} else {
				line += " — **drive key location NOT recorded** — find it before you need it."
			}
			line += " (see `stenc`; this is separate from — and required in addition to — the gpg passphrase)."
			b.WriteString(line + "\n")
		}
	}
}

// volDesc renders a volume as "Label (location)" for inline placement text,
// falling back to the raw id or "(unregistered)" when the volume is unknown.
func volDesc(volm map[int]*Volume, id int) string {
	if v := volm[id]; v != nil {
		if v.Location != "" {
			return v.Label + " (" + v.Location + ")"
		}
		return v.Label
	}
	if id == 0 {
		return "(unregistered)"
	}
	return fmt.Sprintf("vol#%d", id)
}

func copyResult(cp Copy) string {
	res := "not yet verified"
	if cp.VerifyOK != nil {
		if *cp.VerifyOK {
			res = "verified ✓"
		} else {
			res = "FAILED ✗"
		}
	}
	if at, failed := copyFailedAt(&cp); failed {
		// A failed check is dated as the check it was, not as a verification.
		res = "FAILED its last check ✗"
		if d := dateOf(at); d != "" {
			res += " " + d
		}
		if cp.Repairable {
			res = "FAILED its last check, but par2 says it can be repaired"
			if d := dateOf(at); d != "" {
				res += " " + d
			}
		}
	} else if cp.LastVerifiedAt != nil {
		res += " " + cp.LastVerifiedAt.UTC().Format("2006-01-02")
	}
	if cp.repairFilesLost() {
		res = repairLostText
		if cp.LastVerifiedAt != nil {
			res += " " + cp.LastVerifiedAt.UTC().Format("2006-01-02")
		}
	}
	switch {
	case cp.Unidentified == idConflict:
		res = "two media hold its copy ID; choose which one is the copy"
	case cp.Unidentified != "" && len(cp.Segments) > 0: // no check reads a whole set
		res = "not identified, write the set again to confirm"
	case cp.Unidentified != "":
		res = "not identified, verify to confirm"
		if cp.LastVerifiedAt != nil {
			res += " (last verified " + cp.LastVerifiedAt.UTC().Format("2006-01-02") + ")"
		}
	}
	if cp.Superseded {
		res += " (superseded — re-written)"
	}
	return res
}

func writeCopiesTable(b *strings.Builder, c *Chunk, volm map[int]*Volume) {
	if len(c.Copies) == 0 {
		if c.Spanned {
			b.WriteString("_Recorded as a single spanned copy once every segment is written; see segment placement below._\n")
		} else {
			b.WriteString("_Not yet written to any volume._\n")
		}
		return
	}
	b.WriteString("**Copies**\n\n")
	b.WriteString("| Volume | Barcode | Kind | Location | Last verify | Key ref | Payload SHA-256 | Path |\n")
	b.WriteString("|--------|---------|------|----------|-------------|---------|-----------------|------|\n")
	for _, cp := range c.Copies {
		label, barcode, kind, loc := "(unregistered)", "—", "—", "—"
		if v := volm[cp.VolumeID]; v != nil {
			label = v.Label
			if v.Barcode != "" {
				barcode = v.Barcode
			}
			if v.Kind != "" {
				kind = v.Kind
			}
			if v.Location != "" {
				loc = v.Location
			}
		}
		vals := c.valuesOf(&cp)
		key := vals.KeyRef
		if key == "" {
			key = "—"
		}
		b.WriteString(fmt.Sprintf("| %s | %s | %s | %s | %s | %s | %s | %s |\n",
			mdCell(label), mdCell(barcode), mdCell(kind), mdCell(loc), mdCell(copyResult(cp)), mdCell(key), mdCell(vals.PayloadHash), mdCell(cp.Path)))
	}
}

func writeSegmentsTable(b *strings.Builder, c *Chunk, volm map[int]*Volume) {
	b.WriteString("\n**Spanned segments** — the payload was byte-split across these media (rejoin per `RESTORE.txt`):\n\n")
	b.WriteString("| Segment | Bytes | Hash (prefix) | Status | Volume | Destination |\n")
	b.WriteString("|---------|------:|---------------|--------|--------|-------------|\n")
	for _, set := range c.tapeSets() {
		for _, sg := range set {
			name := fmt.Sprintf("%d of %d", sg.Index, len(set))
			if sg.Par2 {
				name += " · par2 set"
			}
			hp := "—"
			if sg.Hash != "" {
				n := len(sg.Hash)
				if n > 16 {
					n = 16
				}
				hp = "`" + sg.Hash[:n] + "…`"
			}
			dest := sg.Dest
			if dest == "" {
				dest = "(not yet written)"
			}
			b.WriteString(fmt.Sprintf("| %s | %d | %s | %s | %s | %s |\n",
				mdCell(name), sg.Bytes, hp, mdCell(sg.Status), mdCell(volDesc(volm, sg.VolumeID)), mdCell(dest)))
		}
	}
}

// mdCell keeps a value from breaking the one-line table row.
func mdCell(s string) string {
	s = strings.ReplaceAll(s, "|", "\\|")
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r", " "), "\n", " ")
}

func recoveryReadmeMD(nChunks, nKeys int) string {
	return fmt.Sprintf(`# Obelisk Recovery Kit

**Audience: anyone, decades from now, with no Obelisk software installed.**

This folder is everything a stranger needs to read the archive back off its
media by hand. Obelisk is a convenience; it is never required. Restoration
needs only widely-implemented, standardized, open-source tools — and for every
step below there are **several independent programs** to choose from, so no
single project going dark can strand your data.

> **SECURITY WARNING**
> %s
>
> The `+"`keys/`"+` folder holds, per key, a QR code and a **typable** backup of
> the SAME secret. **Each QR image encodes a passphrase in the clear** (payload
> `+"`MNEMO1|<key_ref>|<passphrase>`"+`); the `+"`.sheet.txt`"+` and the printable
> `+"`KEYS.html`"+` (one key per page) print those characters for retyping, each
> line self-checking with a CRC-16 and the whole passphrase proven by its SHA-256
> fingerprint. Treat this entire kit like a keystore: same locked, off-site,
> access-controlled storage. The `+"`.txt`"+` card beside each QR lists only the
> key_ref and fingerprint — never the passphrase in readable text.

This kit describes %d package(s) and %d key(s). See `+"`MEDIA_INVENTORY.md`"+` for
the full per-package table and `+"`RESTORE_RUNBOOK.md`"+` for the deep-dive.

The `+"`escrow-bundle/`"+` folder is **software escrow** — Obelisk's own static
binaries and source, plus the source of the restore tools (par2cmdline, GnuPG),
so the software that wrote these media travels with them. It is belt-and-suspenders,
never required: read `+"`escrow-bundle/ESCROW_README.md`"+`. The three-tool restore
above needs none of it.

---

## What a package looks like on a medium

Each package is a small folder on its medium. The payload's filename tells you
which kind it is: **`+"`NAME.tar.gpg`"+`** (encrypted) or **`+"`NAME.tar`"+`**
(plaintext). The `+"`.par2`"+` parity files always follow that payload name.

    NAME/
      NAME.tar.gpg   or  NAME.tar   the payload (see "Encrypted vs plaintext" below)
      <payload>.par2                parity index (Reed–Solomon error correction)
      <payload>.vol*.par2           parity blocks (typically ~10%% redundancy)
      NAME.manifest.json            full file list, hashes, encrypted flag, key_ref,
                                    and payload_file (the exact payload filename)
        or NAME.manifest.json.gpg   the same manifest, encrypted, on private media
      RESTORE.txt                   package-specific copy of these steps

**Private media** carry `+"`NAME.manifest.json.gpg`"+` and no plaintext
`+"`NAME.manifest.json`"+`, so a lost medium shows no file names. Read it with the
package's passphrase:

    gpg -d NAME.manifest.json.gpg

There is **no compression anywhere** — what you extract is byte-identical to
the originals.

## Encrypted vs plaintext packages — check first

Look at the payload's name in the package folder: `+"`NAME.tar.gpg`"+` is normally
encrypted and `+"`NAME.tar`"+` is plaintext. To confirm, read the `+"`\"encrypted\"`"+`
field (or `+"`\"payload_file\"`"+`) in the manifest (a text editor for
`+"`NAME.manifest.json`"+`, `+"`gpg -d`"+` for `+"`NAME.manifest.json.gpg`"+`), or check
the **Encrypted** / **Payload file** columns in `+"`MEDIA_INVENTORY.md`"+`:

- **encrypted: true**  — the payload is `+"`NAME.tar.gpg`"+`, OpenPGP/AES-256
  ciphertext. Do all three steps: **repair → decrypt → extract**. You need the
  passphrase for its `+"`key_ref`"+` (scan the matching QR in `+"`keys/`"+`, or read it from a keystore).
- **encrypted: false** — the payload is `+"`NAME.tar`"+`, a *plain tar* (no `+"`.gpg`"+`
  suffix, nothing to decrypt). **Skip decryption entirely.** Do two steps:
  **repair → extract**. No key, no passphrase. (Media written by older Obelisk
  versions may still name a plaintext payload `+"`NAME.tar.gpg`"+`; it is likewise a
  plain tar — extract it directly.)

---

## Step 1 — Repair (both package types, no passphrase needed)

Parity is computed over the payload file, so a scratched or bit-rotted medium
can be healed *without any key present*.

Pick any PAR2 2.0 implementation:
- **par2cmdline** — the reference CLI (github.com/Parchive/par2cmdline)
- **MultiPar** — Windows GUI/CLI (multipar), reads the same %%.par2 files

Use the `+"`.par2`"+` next to the payload — `+"`NAME.tar.gpg.par2`"+` for an encrypted
package, `+"`NAME.tar.par2`"+` for a plaintext one:

    par2 verify NAME.tar.gpg.par2     # encrypted  (or NAME.tar.par2 for plaintext)
    par2 repair NAME.tar.gpg.par2     # only if verify reports damage

## Step 2 — Decrypt (encrypted packages ONLY)

The payload is standard OpenPGP symmetric encryption (RFC 4880/9580, AES-256).
Pick any OpenPGP implementation:
- **GnuPG (gpg)** — gnupg.org; on Windows via Gpg4win
- **Sequoia-PGP (sq)** — sequoia-pgp.org, a modern independent Rust implementation

Get the passphrase for the package's key_ref by scanning `+"`keys/<key_ref>.png`"+`
(the text after the last `+"`|`"+` in the QR payload) or reading it from a keystore.

    # GnuPG:
    gpg --decrypt --output NAME.tar NAME.tar.gpg
    # Sequoia (equivalent):
    sq decrypt --output NAME.tar NAME.tar.gpg

Low on disk? Pipe straight into extraction instead of staging the tar:

    gpg --decrypt NAME.tar.gpg | tar -x

## Step 3 — Extract (both package types)

The payload is a POSIX pax/ustar tar (IEEE 1003.1), readable by:
- **GNU tar** (Linux/most Unix)
- **bsdtar / libarchive** (`+"`tar`"+` on macOS and Windows 10+)
- **7-Zip** (7-zip.org) — opens `+"`.tar`"+` on Windows via GUI or `+"`7z x`"+`

    # encrypted package, after Step 2 produced NAME.tar:
    tar -xf NAME.tar
    # plaintext package — extract the payload (NAME.tar) directly, no decryption:
    tar -xf NAME.tar
    # one file only (either case), give its path from the manifest:
    tar -xf NAME.tar "some/path/inside/the/archive.ext"

---

## Verifying integrity without restoring

`+"`RESTORE.txt`"+` and the manifest record the SHA-256 of the payload (manifest key
`+"`ciphertext_hash`"+`, which for plaintext packages is simply the tar's hash). On
private media, use the hash in `+"`RESTORE.txt`"+`, which needs no passphrase. Hash the
payload with any tool of the era — substitute `+"`NAME.tar`"+` below for a plaintext
package:

    # Linux / macOS / Git Bash:
    sha256sum NAME.tar.gpg
    # Windows PowerShell:
    Get-FileHash NAME.tar.gpg -Algorithm SHA256
    # Windows classic cmd:
    certutil -hashfile NAME.tar.gpg SHA256

A match means the medium is intact; you can do this with no key present.

## Where the passphrases live

Never in the catalog database. They exist only in:
1. **Keystore files** (`+"`keystore.json`"+`) — plain JSON, kept on ≥2 different
   physical devices.
2. **The QR cards in this kit's `+"`keys/`"+` folder** — one PNG per key_ref.
3. **The typable backups beside each QR** — `+"`<key_ref>.sheet.txt`"+` and the
   printable `+"`KEYS.html`"+` (one key per page) print the passphrase as grouped
   characters you can retype without any scanner; each line self-checks with a
   CRC-16, and the whole passphrase is proven by its SHA-256 fingerprint. The QR
   and typed forms are the **same secret** — either recovers the key.

Because these are symmetric AES-256 passphrases (not GPG keypairs), the `+"`paperkey`"+`
tool does not apply — the typable backup here is the passphrase itself.

Losing every copy of a key means that package's encrypted data is gone for good —
that is exactly what AES-256 guarantees. Guard this kit accordingly.
`, recoveryKitWarning, nChunks, nKeys)
}
