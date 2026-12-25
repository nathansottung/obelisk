package main

// finalize.go — the "close the box and label it" ceremony.
//
// Finalizing a volume is an explicit, gated act that declares it DONE and
// ready to store away. It is deliberately more than a flag: preconditions are enforced
// (a forced override demands a typed confirmation and is audit-logged), the
// medium is made self-documenting (a seal record + regenerated inventory +
// catalog snapshot written onto the volume itself), and the volume is SEALED so
// stray writes can't quietly change what the label promises. Unsealing is the
// explicit, audit-logged way back.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// sealSidecarDir is the single folder the finalize ceremony writes onto a volume.
// New seals are written under the Obelisk name; the legacy Mnemosyne folder is
// still recognized on read forever (see ARCHITECTURE.md "Name compatibility").
const sealSidecarDir = "OBELISK_SEAL"
const sealSidecarDirLegacy = "MNEMOSYNE_SEAL"

// finalizeCheck is one enforced precondition and its verdict.
type finalizeCheck struct {
	Key    string `json:"key"`
	Label  string `json:"label"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

// finalizeAssessment is the full precondition read for a volume: the checks, and
// the counts/bytes/free-space the seal record will carry.
type finalizeAssessment struct {
	Checks     []finalizeCheck `json:"checks"`
	Packages   int             `json:"packages"`
	Bytes      int64           `json:"bytes"`
	FreeBytes  int64           `json:"free_bytes"`
	TotalBytes int64           `json:"total_bytes"`
	OK         bool            `json:"ok"`
}

// volumeChunks returns the packages with a live (non-superseded copy or segment)
// presence on volume v, plus the package count and on-medium byte total.
func (a *App) volumeChunks(v *Volume) (chunks []*Chunk, packages int, bytes int64) {
	for _, c := range a.Store.Chunks(0) {
		onCopy, onSeg := false, false
		for _, cp := range c.Copies {
			if !cp.Superseded && cp.VolumeID == v.ID {
				onCopy = true
			}
		}
		var segBytes int64
		for _, sg := range c.allTapes() {
			if sg.VolumeID == v.ID {
				onSeg = true
				segBytes += sg.Bytes
			}
		}
		if !onCopy && !onSeg {
			continue
		}
		chunks = append(chunks, c)
		packages++
		if onCopy {
			bytes += c.EncBytes
		} else {
			bytes += segBytes
		}
	}
	return
}

// AssessFinalize evaluates the finalize preconditions for v mounted at mountPath.
// All three are enforced; a forced seal overrides the failing ones (with a typed
// reason). mountPath may be empty for a preview — the space check then reports it
// could not be read.
func (a *App) AssessFinalize(v *Volume, mountPath string, cfg Config) finalizeAssessment {
	var as finalizeAssessment
	chunks, packages, bytes := a.volumeChunks(v)
	as.Packages, as.Bytes = packages, bytes

	// (1) content present.
	as.Checks = append(as.Checks, finalizeCheck{Key: "content", Label: "Has content", OK: packages > 0,
		Detail: fmt.Sprintf("%d package(s) on this volume", packages)})

	// (2) every copy on the volume verified within N days.
	cutoff := time.Now().AddDate(0, 0, -cfg.FinalizeVerifyDays)
	var stale []string
	for _, c := range chunks {
		for _, cp := range c.Copies {
			if cp.Superseded || cp.VolumeID != v.ID {
				continue
			}
			if cp.repairFilesLost() {
				stale = append(stale, c.Name+" (repair files missing or damaged)")
			} else if cp.VerifyOK == nil || !*cp.VerifyOK {
				stale = append(stale, c.Name+" (unverified)")
			} else if cp.LastVerifiedAt == nil || cp.LastVerifiedAt.Before(cutoff) {
				stale = append(stale, c.Name+" (verify stale)")
			}
		}
		for _, sg := range c.allTapes() {
			if sg.VolumeID == v.ID && sg.Status != "VERIFIED" {
				stale = append(stale, fmt.Sprintf("%s segment %d (%s)", c.Name, sg.Index, sg.Status))
			}
		}
	}
	verifyDetail := fmt.Sprintf("all copies verified within %d days", cfg.FinalizeVerifyDays)
	if packages == 0 {
		verifyDetail = "no copies on this volume"
	} else if len(stale) > 0 {
		verifyDetail = fmt.Sprintf("%d not current: %s", len(stale), joinCap(stale, 5))
	}
	as.Checks = append(as.Checks, finalizeCheck{Key: "verify", Label: "Copies verified", OK: packages > 0 && len(stale) == 0, Detail: verifyDetail})

	// (3) free-space buffer respected — full drives die young.
	if strings.TrimSpace(mountPath) == "" {
		as.Checks = append(as.Checks, finalizeCheck{Key: "space", Label: "Free-space buffer", OK: false, Detail: "mount path not provided — cannot read free space"})
	} else if free, total, err := diskUsage(mountPath); err != nil {
		as.Checks = append(as.Checks, finalizeCheck{Key: "space", Label: "Free-space buffer", OK: false, Detail: "could not read free space at " + mountPath + ": " + err.Error()})
	} else {
		as.FreeBytes, as.TotalBytes = free, total
		pct := 0.0
		if total > 0 {
			pct = float64(free) / float64(total) * 100
		}
		as.Checks = append(as.Checks, finalizeCheck{Key: "space", Label: "Free-space buffer", OK: total > 0 && pct >= cfg.BufferPct,
			Detail: fmt.Sprintf("%.1f%% free (%s of %s) — need ≥ %.1f%%", pct, humanBytes(free), humanBytes(total), cfg.BufferPct)})
	}

	// (4) SMART not failing (only when data exists and gating is on).
	smartOK, smartDetail := true, "SMART gating off"
	if cfg.SmartBlockFinalize {
		if len(v.SmartHistory) == 0 {
			smartDetail = "no SMART reading on record — not blocking"
		} else {
			last := v.SmartHistory[len(v.SmartHistory)-1]
			switch {
			case last.Passed != nil && !*last.Passed:
				smartOK, smartDetail = false, "SMART self-assessment reports FAILING"
			case last.Advisory:
				smartOK, smartDetail = false, nonEmpty(last.AdvisoryWhy, "SMART advisory — migrate copies off this volume")
			default:
				smartDetail = "SMART not failing"
			}
		}
	}
	as.Checks = append(as.Checks, finalizeCheck{Key: "smart", Label: "SMART health", OK: smartOK, Detail: smartDetail})

	as.OK = true
	for _, c := range as.Checks {
		if !c.OK {
			as.OK = false
		}
	}
	return as
}

// FinalizeVolume runs the ceremony. When preconditions fail and force is false it
// returns a non-error "blocked" result carrying the assessment; when force is set
// it demands a typed confirmation reason and records every overridden check.
func (a *App) FinalizeVolume(v *Volume, mountPath, by string, force bool, forceReason string) (map[string]any, error) {
	if strings.TrimSpace(mountPath) == "" {
		return nil, fmt.Errorf("mount_path required (where the volume is mounted — the seal sidecar is written there)")
	}
	// Decided by real location before anything is assessed or sealed.
	if err := a.outFolderReady(mountPath); err != nil {
		return nil, err
	}
	if v.Sealed {
		return nil, fmt.Errorf("%s is already SEALED — unseal it first if you need to re-finalize", v.Label)
	}
	cfg, cfgErr := a.LoadConfig()
	if cfgErr != nil {
		return nil, cfgErr
	}
	as := a.AssessFinalize(v, mountPath, cfg)

	var overrides []string
	forced := false
	if !as.OK {
		for _, c := range as.Checks {
			if !c.OK {
				overrides = append(overrides, c.Label+": "+c.Detail)
			}
		}
		if !force {
			return map[string]any{"ok": false, "blocked": true, "assessment": as}, nil
		}
		if strings.TrimSpace(forceReason) == "" {
			return nil, fmt.Errorf("forced finalize requires a typed confirmation reason — the override is audit-logged")
		}
		forced = true
	}

	if strings.TrimSpace(by) == "" {
		by = "operator"
	}
	now := time.Now().UTC()
	fin := Finalization{At: now, By: by, Action: "SEALED", Packages: as.Packages, Bytes: as.Bytes,
		FreeBytes: as.FreeBytes, TotalBytes: as.TotalBytes, Forced: forced}
	if forced {
		fin.ForceReason, fin.Overrides = forceReason, overrides
	}

	sidecar, err := a.writeFinalizeSidecar(mountPath, v, as, fin, cfg)
	if err != nil {
		return nil, fmt.Errorf("writing seal sidecar: %w", err)
	}
	fin.Sidecar = sidecar

	v.Sealed, v.SealedAt = true, &now
	v.Finalizations = append(v.Finalizations, fin)
	a.Store.UpdateVolume(v)

	detail := fmt.Sprintf("%s SEALED by %s — %d package(s), %s", v.Label, by, as.Packages, humanBytes(as.Bytes))
	if forced {
		detail += " · FORCED (" + forceReason + ") overriding: " + strings.Join(overrides, "; ")
	}
	a.Store.Log("finalize", detail)

	return map[string]any{"ok": true, "volume": v, "finalization": fin, "assessment": as,
		"label_url": fmt.Sprintf("/api/volumes/%d/label", v.ID)}, nil
}

// UnsealVolume re-enables writes to a sealed volume. The reason is required and
// audit-logged, and recorded as an UNSEALED entry in the ceremony history.
func (a *App) UnsealVolume(v *Volume, by, reason string) error {
	if !v.Sealed {
		return fmt.Errorf("%s is not sealed", v.Label)
	}
	if strings.TrimSpace(reason) == "" {
		return fmt.Errorf("unseal requires a reason — it is audit-logged")
	}
	if strings.TrimSpace(by) == "" {
		by = "operator"
	}
	now := time.Now().UTC()
	v.Sealed, v.SealedAt = false, nil
	v.Finalizations = append(v.Finalizations, Finalization{At: now, By: by, Action: "UNSEALED", ForceReason: reason})
	a.Store.UpdateVolume(v)
	a.Store.Log("finalize", fmt.Sprintf("%s UNSEALED by %s — %s (writes re-enabled)", v.Label, by, reason))
	return nil
}

// writeFinalizeSidecar makes the medium self-documenting: FINALIZATION.json (the
// seal record + checks), catalog_snapshot.json (machine-readable contents), and
// INVENTORY.md (the human trail). Written through the destination guard: the
// medium is decided by where it really is, and each file is staged and named
// once it reads back.
//
// isOwnSealFile reports whether existing, the file at rel, is a seal file
// Obelisk wrote: each of the three is recognised by its own marker.
func isOwnSealFile(out *outFolder, rel string, existing []byte) bool {
	rel = filepath.ToSlash(rel)
	// The escrow bundle inside the seal: a file is Obelisk's own when the
	// bundle's own SHA-256SUMS lists it with exactly this content; the list
	// itself when every line is a hash and a name.
	if bundle := sealSidecarDir + "/" + escrowBundleDir + "/"; strings.HasPrefix(rel, bundle) {
		inner := strings.TrimPrefix(rel, bundle)
		if inner == "SHA-256SUMS" {
			return sumsListLooksOwn(existing)
		}
		f, err := out.openRel(bundle + "SHA-256SUMS")
		if err != nil {
			return false
		}
		sums, err := io.ReadAll(io.LimitReader(f, 1<<20))
		f.Close()
		if err != nil || !sumsListLooksOwn(sums) {
			return false
		}
		want := sha256Hex(existing) + "  " + inner
		for _, line := range strings.Split(string(sums), "\n") {
			if strings.TrimSpace(line) == want {
				return true
			}
		}
		return false
	}
	dir, name := path.Split(rel)
	if strings.TrimSuffix(dir, "/") != sealSidecarDir {
		return false
	}
	jsonHas := func(key string) bool {
		var m map[string]any
		if json.Unmarshal(existing, &m) != nil {
			return false
		}
		_, ok := m[key]
		return ok
	}
	switch name {
	case "FINALIZATION.json":
		return jsonHas("obelisk_finalization")
	case "catalog_snapshot.json":
		return jsonHas("obelisk_seal_snapshot")
	case "INVENTORY.md":
		return bytes.HasPrefix(existing, []byte("# Obelisk — sealed volume inventory")) || bytes.HasPrefix(existing, []byte("# Mnemosyne"))
	}
	return false
}

// sumsListLooksOwn reports a SHA-256SUMS file as Obelisk writes it: every line a
// 64-digit hash, two spaces and a name.
func sumsListLooksOwn(b []byte) bool {
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	if len(lines) == 0 || len(b) == 0 {
		return false
	}
	for _, l := range lines {
		h, name, ok := strings.Cut(l, "  ")
		if !ok || len(h) != 64 || name == "" || strings.Trim(h, "0123456789abcdef") != "" {
			return false
		}
	}
	return true
}

func (a *App) writeFinalizeSidecar(mountPath string, v *Volume, as finalizeAssessment, fin Finalization, cfg Config) (string, error) {
	out, err := a.openOutFolder(mountPath)
	if err != nil {
		return "", err
	}
	defer out.Close()
	// A seal written before is replaced (atomically: staged, read back, renamed)
	// only when its content shows it is Obelisk's own seal; anything else at
	// those names is left as it is and the seal is refused.
	out.keepOwn = func(rel string, existing []byte) bool { return isOwnSealFile(out, rel, existing) }
	if err := out.MkdirAll(sealSidecarDir); err != nil {
		return "", err
	}
	dir := out.Join(sealSidecarDir)
	now := time.Now().UTC()
	chunks, _, _ := a.volumeChunks(v)

	type invPkg struct {
		Name           string         `json:"name"`
		Bytes          int64          `json:"bytes"`
		Encrypted      bool           `json:"encrypted"`
		Spanned        bool           `json:"spanned,omitempty"`
		LastVerifiedAt *time.Time     `json:"last_verified_at,omitempty"`
		CheckFailed    bool           `json:"check_failed,omitempty"`    // the last check of this copy failed
		CheckFailedAt  *time.Time     `json:"check_failed_at,omitempty"` // when, if the record holds it
		Unconfirmed    bool           `json:"drive_unconfirmed,omitempty"`
		Integrity      *BuildVerified `json:"integrity,omitempty"` // effective integrity this package was built with
		Files          []string       `json:"files"`
		EncryptedList  string         `json:"encrypted_file_list,omitempty"` // private: the names are only here
	}
	pkgs := make([]invPkg, 0, len(chunks))
	tally := newExtTally() // format census of what this sealed volume holds
	for _, c := range chunks {
		var lv, cf *time.Time
		failed, unconfirmed := false, false
		for _, cp := range c.Copies {
			if !cp.Superseded && cp.VolumeID == v.ID {
				unconfirmed = cp.DriveUnconfirmed
				lv = copyPassedAt(&cp)
				if at, f := copyFailedAt(&cp); f {
					failed, cf = true, timePtr(at)
				}
			}
		}
		if c.PrivateManifest { // neither its names nor its file types go on the medium
			pkgs = append(pkgs, invPkg{Name: c.Name, Bytes: c.EncBytes, Encrypted: c.Encrypted, Spanned: c.Spanned, Unconfirmed: unconfirmed,
				LastVerifiedAt: lv, CheckFailed: failed, CheckFailedAt: cf, Integrity: c.BuildVerified, Files: []string{}, EncryptedList: mediumManifestName(c)})
			continue
		}
		listed, err := a.Store.ChunkFiles(c.ID)
		if err != nil {
			return "", err
		}
		files := make([]string, 0, len(listed))
		for _, cf := range listed {
			files = append(files, cf.RelPath)
			tally.add(cf.RelPath, cf.SizeBytes)
		}
		pkgs = append(pkgs, invPkg{Name: c.Name, Bytes: c.EncBytes, Encrypted: c.Encrypted,
			Spanned: c.Spanned, Unconfirmed: unconfirmed, LastVerifiedAt: lv, CheckFailed: failed, CheckFailedAt: cf, Integrity: c.BuildVerified, Files: files})
	}
	census := a.censusFromTally(tally)

	// Escrow Bundle onto the medium itself, per policy — budgeted HONESTLY against
	// the medium's free space so a nearly-full DVD-R is skipped gracefully with a
	// note rather than failing the seal.
	escrowNote := a.writeSidecarEscrow(out, sealSidecarDir, census, as.FreeBytes, cfg)

	frec := map[string]any{"obelisk_finalization": 1, "generated_utc": now.Format(time.RFC3339),
		"volume": v, "finalization": fin, "checks": as.Checks}
	if b, err := json.MarshalIndent(frec, "", "  "); err == nil {
		if err := out.WriteFile(sealSidecarDir+"/FINALIZATION.json", b, 0o644); err != nil {
			return dir, err
		}
	}
	snap := map[string]any{"obelisk_seal_snapshot": 1, "generated_utc": now.Format(time.RFC3339),
		"volume": v, "package_count": len(pkgs), "packages": pkgs, "formats": census}
	sb, _ := json.MarshalIndent(snap, "", "  ")
	if err := out.WriteFile(sealSidecarDir+"/catalog_snapshot.json", sb, 0o644); err != nil {
		return dir, err
	}

	var b strings.Builder
	b.WriteString("# Obelisk — sealed volume inventory\n\n")
	b.WriteString(fmt.Sprintf("**%s** sealed %s by %s.\n\n", v.Label, now.Format("2006-01-02 15:04 MST"), fin.By))
	b.WriteString(fmt.Sprintf("- **Barcode:** `%s`\n", nonEmpty(v.Barcode, "—")))
	if v.Serial != "" {
		b.WriteString(fmt.Sprintf("- **Serial:** `%s`\n", v.Serial))
	}
	if v.Location != "" {
		b.WriteString(fmt.Sprintf("- **Location:** %s (%s)\n", v.Location, offsiteWord(v.Offsite)))
	}
	b.WriteString(fmt.Sprintf("- **Packages:** %d · **On-medium bytes:** %s\n", fin.Packages, humanBytes(fin.Bytes)))
	if fin.Forced {
		b.WriteString(fmt.Sprintf("- **FORCED seal:** %s — overriding: %s\n", fin.ForceReason, strings.Join(fin.Overrides, "; ")))
	}
	if v.DriveEncrypted {
		b.WriteString("\n> ### DRIVE-ENCRYPTED\n>\n> " + driveEncWarning + "\n")
		if v.DriveEncNote != "" {
			b.WriteString(">\n> Drive key: " + v.DriveEncNote + "\n")
		} else {
			b.WriteString(">\n> **Drive key location NOT recorded.**\n")
		}
		b.WriteString("\n")
	}
	b.WriteString("\nThis medium is SEALED: the catalog refuses further writes to it until an explicit, audit-logged unseal.\n\n")
	for _, p := range pkgs {
		b.WriteString(fmt.Sprintf("## %s — %s%s\n\n", p.Name, humanBytes(p.Bytes), map[bool]string{true: " · encrypted", false: ""}[p.Encrypted]))
		if p.Unconfirmed {
			b.WriteString("Drive not confirmed: Obelisk could not check which drive this copy is on.\n")
		}
		if p.EncryptedList != "" {
			b.WriteString(fmt.Sprintf("File names are encrypted in `%s`.\n", p.EncryptedList))
		}
		for i, f := range p.Files {
			if i >= 2000 {
				b.WriteString(fmt.Sprintf("_…and %d more (see catalog_snapshot.json)_\n", len(p.Files)-i))
				break
			}
			b.WriteString(fmt.Sprintf("- `%s`\n", f))
		}
		b.WriteString("\n")
	}
	b.WriteString("---\n\n")
	b.WriteString(fmt.Sprintf("**Formats:** %.0f%% of these bytes are in OPEN or DOCUMENTED formats.\n\n", census.SafePct))
	b.WriteString("```\n" + readersReference(census) + "```\n")
	b.WriteString("\n---\n\n## Escrow bundle\n\n" + escrowNote + "\n")
	if err := out.WriteFile(sealSidecarDir+"/INVENTORY.md", []byte(b.String()), 0o644); err != nil {
		return dir, err
	}
	return dir, nil
}

// escrowMediaSafetyBytes is a small headroom kept free beyond the estimated
// bundle size, so writing the escrow never itself trips the free-space buffer.
const escrowMediaSafetyBytes = 16 * 1000 * 1000 // 16 MB

// writeSidecarEscrow writes the Escrow Bundle into the seal sidecar per
// escrow_on_media, budgeting against the medium's free space. It returns a
// human note for INVENTORY.md and NEVER fails the seal: on any error or a
// space shortfall it records the skip instead of writing.
func (a *App) writeSidecarEscrow(out *outFolder, base string, census Census, freeBytes int64, cfg Config) string {
	mode := normEscrowMode(cfg.EscrowOnMedia)
	if mode == EscrowOff {
		return "Not written (`escrow_on_media` = off). The full Escrow Bundle lives in the Recovery Kit."
	}
	plan := a.planEscrow(mode, cfg.EscrowIncludeReaders, census, cfg)
	est := plan.estimatedBundleBytes()

	// Budget honestly BEFORE writing. Unknown free space (0) is treated as "cannot
	// confirm room" — skip rather than risk filling a small medium.
	if freeBytes <= 0 {
		return fmt.Sprintf("Skipped: free space could not be read; the `%s` bundle (~%s) was not written to avoid overfilling the medium. It remains in the Recovery Kit.", mode, humanBytes(est))
	}
	if est+escrowMediaSafetyBytes > freeBytes {
		a.Store.Log("escrow", fmt.Sprintf("skipped on-media bundle: est %s + margin > %s free", humanBytes(est), humanBytes(freeBytes)))
		return fmt.Sprintf("Skipped on this space-constrained medium: the `%s` bundle needs ~%s but only %s is free. This is expected on small media (e.g. DVD-R) — the full Escrow Bundle lives in the Recovery Kit.", mode, humanBytes(est), humanBytes(freeBytes))
	}

	sum, err := a.writeEscrowBundleTo(out, base, plan, nil)
	if err != nil {
		return "Skipped (error): " + err.Error() + " — the full Escrow Bundle lives in the Recovery Kit."
	}
	wrote, _ := sum["bytes"].(int64)
	note := fmt.Sprintf("Wrote the `%s` bundle to `%s/%s/` — %s across %v component(s). It preserves Obelisk's own reader (binaries%s) so this medium's software travels with it; the three-tool restore never needs it. See its `ESCROW_README.md`.",
		mode, sealSidecarDir, escrowBundleDir, humanBytes(wrote), sum["components"], map[string]string{EscrowFull: " + source", EscrowBinariesOnly: ""}[mode])
	if plan.MissingCount > 0 {
		note += fmt.Sprintf(" Note: %d component(s) were not cached and omitted (%s).", plan.MissingCount, strings.Join(plan.MissingNames, ", "))
	}
	return note
}

// joinCap joins up to n items, appending "(+k more)" when truncated.
func joinCap(items []string, n int) string {
	if len(items) <= n {
		return strings.Join(items, ", ")
	}
	return strings.Join(items[:n], ", ") + fmt.Sprintf(" (+%d more)", len(items)-n)
}
