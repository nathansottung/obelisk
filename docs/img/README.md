# Screenshots — capture these

These are the screenshots we would like to have. None of them exist yet, so
no page embeds them. When one is captured, commit it here and then add the
embed to the page that needs it.

| File | View | What to show |
|------|------|--------------|
| `home.png` | Home tab (default) | the pipeline-map strip (Catalog → Package → Write → Verify) with live counts, and the per-archive health table showing package-status stamps, protection, drift, and verify-due |
| `getting-started.png` | Home tab, empty catalog | the Getting Started checklist with a mix of ✓ done and numbered next-step buttons (run against a fresh `-data` dir) |
| `vault.png` | Archives tab | archives list, the file-search box with a result showing copies/volumes, and a drift badge |
| `packages.png` | Packages tab | a few packages across the lifecycle rail (PLANNED → STAGED → VERIFIED), build timings + copy tags visible |
| `volumes.png` | Volumes tab | registered volumes with barcode/location/last-verified, and one expanded showing its packages + files |
| `verify.png` | Packages / a package detail | verify history, an "under-protected (1 of 2 copies)" tag, and ring-buffer telemetry from a throttled write |

Optional extras worth having: `burn.png` (burn queue disc squares),
`recoverykit.png` (Settings/Keys → recovery kit warning), `settings.png`
(Preflight tool checks + LTFS row).

To grab them: run the binary (`obelisk -port 7821`), open
<http://127.0.0.1:7821>, and screenshot each tab. A throwaway `-data` dir with
a small sample archive makes for clean, representative shots.
