# Obelisk surfaces audit

Read-only audit of `origin/main` at `dd271ca`, plus PR #69/#70 for the new CLI subcommand.
Each section ends with the bar from the vision file (§3) and what exists.
"Not found" means the audit looked and found no evidence.

## Summary

| Surface | Count | Biggest gaps |
|---|---|---|
| Native app and UI | 1 page (ui/index.html, 5,001 lines), 20 nav views + 2 extra views | Starts with a sign-in link, as designed. No measured start time. |
| HTTP API | 189 route patterns registered in 6 files; with aliases and the file server, 227 mux patterns; plus 4 paths the session layer answers itself = 231 | 130 of 189 patterns are not called by method and path in any test. No API reference doc. Two routes put a key passphrase in a response. |
| CLI | 6 flags, 2 hidden mode switches on main; PR #69 adds 1 subcommand with 3 flags | Exit codes are not documented. README still shows the deprecated `-port`. |
| Docker | 1 Dockerfile, 1 compose file | `:latest` in compose; base images pinned by tag, not digest; runs as root; health check only loads the public page; comment says /data holds catalog.json; no Docker test in CI. |
| Media | Drive folder, LTFS tape, optical, mirror target | Raw tape not built. No live hardware test. |

## 1. Native app and UI

### How it starts

- `main` in main.go:59. It parses flags (main.go:75-81), takes the data folder lock (main.go:103-112), loads config (main.go:114), opens or upgrades the catalog (main.go:122-135), starts the hourly auto-backup (main.go:144-153), then listens (main.go:174).
- Default listen address: `127.0.0.1:7821` (main.go:75).
- A non-loopback address without a token stops the start (main.go:167-173). `isLocalhostAddr` main.go:213.
- The token comes from `OBELISK_AUTH_TOKEN`, then legacy `MNEMO_AUTH_TOKEN`, then `auth_token` in config.json (main.go:159-166).
- Request chain: `denyFraming(apiGuard(auth.middleware(app.swapGate(mux))))` (session_auth.go:581-586).
- The UI is one embedded file: `//go:embed ui` (main.go:34). `ls ui` shows only `index.html`.

### Sign-in link flow

| Step | Code | Test |
|---|---|---|
| Each start makes a new secret, in memory only. | `newSessionAuth` session_auth.go:87 | `TestSession_SecondInstanceCookieDoesNotWork` |
| With no token, the server writes an owner-only sign-in file and opens the browser with `/auth/signin?code=…` (one use, 60 s). `OBELISK_NO_BROWSER` skips the browser. | `startOwnerSignIn` session_signin.go:257-288; `signInLinkLifetime` session_auth.go:53 | `TestSignIn_LinkWorksOnceThenIsRefused`, `TestSignIn_ExpiredLinkIsRefused`, `TestSignIn_BrowserCommandLineHoldsNoLink` |
| On Linux and macOS the browser gets an owner-only local HTML file that forwards to the link, so the link is not on a command line. | session_signin.go:14-17, 187 | `TestSignInCommand_LeavesTheForwardingPageForTheBrowser` |
| `/auth/signin` sets an HttpOnly, SameSite=Strict cookie, puts a page key in localStorage, and replaces the URL with `/`. | `handleSignIn` session_auth.go:321-358 | `TestSession_CookieFlags` |
| Every API call needs the cookie and the `X-Obelisk-Page-Key` header. | `sessionBody` session_auth.go:187 | `TestSession_CookieAloneIsNotASession` |
| Closed tab: `obelisk -signin` proves it holds the file key and gets a sealed new code. | `runSignIn` session_signin.go:291; `handleReenter` session_auth.go:486 | `TestSignIn_CommandGivesTheSameAccountAWayBackIn`, `TestReenter_WrongProofAndReplayAreRefused`, `TestReenter_AnswerHoldsNoUsableCode` |
| With a token: the UI posts it once as a Bearer header to `/api/session/exchange` and follows the one-time link. | ui/index.html:425-442; `handleExchange` session_auth.go:362 | `TestToken_ExchangeGivesAOneTimeLinkAndURLTokenIsRefused` |
| New-tab downloads get a one-use ticket (30 s) bound to the URL and cookie. | ui/index.html:443-450; `handleTicket` session_auth.go:382 | `TestDownloadTicket_WorksOnceForOneURLAndOneSession` |
| Sessions last 24 h and end when Obelisk stops. | `sessionLifetime` session_auth.go:52 | `TestSession_ExpiresAndCannotBeAltered` |

### Views (ui/index.html)

Nav table `NAV_GROUPS` is at ui/index.html:4841-4874. The view map is at ui/index.html:4756. The router is `route()` at ui/index.html:4970.

| Group | View key | Label | Nav line | View function |
|---|---|---|---|---|
| ORGANIZE | home | Home | 4843 | `vHome` 1196 |
| ORGANIZE | vault | Archives | 4844 | `vVault` 1530 |
| ORGANIZE | events | Events / Collections | 4845 | `vEvents` 4369 |
| ORGANIZE | templates | Templates | 4846 | `vTemplates` 4489 |
| INGEST | cardcheck | Check a card | 4849 | `vCardCheck` 3610 |
| INGEST | dock | Inventory drives | 4850 | `vDock` 3435 |
| PROTECT | packages | Packages | 4853 | `vChunks` 2243 |
| PROTECT | burn | Burn | 4854 | `vBurn` 2414 |
| PROTECT | plans | Plans | 4855 | `vPlans` 4638 |
| PROTECT | protection | Profiles | 4856 | `vProtection` 721 |
| CHECK | integrity | Verify | 4859 | `vIntegrity` 1092 |
| CHECK | explore | Explore data | 4860 | `vExplore` 930 |
| CHECK | conflicts | Conflicts | 4861 | `vConflicts` 4559 |
| CHECK | compare | Compare drives | 4862 | `vCompare` 4765 |
| RECOVER | keys | Keys | 4865 | `vKeys` 2967 |
| RECOVER | quarantine | Quarantine | 4866 | `vQuarantine` 4585 |
| SYSTEM | volumes | Volumes | 4869 | `vVolumes` 2541 |
| SYSTEM | locations | Locations | 4870 | `vLocations` 2077 |
| SYSTEM | jobs | Jobs | 4871 | `vJobs` 3199 |
| SYSTEM | settings | Settings | 4872 | `vSettings` 3772 |
| (not in nav) | job | Job detail (`#job/<id>`) | — | `vJobDetail` 3340 |
| (not in nav) | where | Where your data lives (linked from 1283, 1519, 3806) | — | `vWhere` 3579 |

Other screens: owner sign-in dialog (ui/index.html:410), token sign-in dialog (ui/index.html:425), delete-gate dialog `confirmDestructive` (ui/index.html:458), catalog upgrade screen (ui/index.html:4985).

UI tests: `TestUI_EveryDataCallIsAllowed` (ui_calls_test.go:12), `TestUI_NoInlineHandlerInterpolatesData`, `TestUI_DelegatedHandlersPassDataExactly` (ui_handlers_test.go), `TestUIShell_LoadsWithoutSessionAndHoldsNoUserData` (session_auth_test.go:332), `TestSettingsUIReachable` (settings_test.go), `TestCompareScreenWiredInUI`, `TestWhereScreenWiredInUI`, `TestCardCheckUI_ReportsCopiesNotAVerdict`.

### Bar vs what exists

- **Bar:** starts in seconds; every UI action has an API; nothing served without a session except the UI shell.
- **Exists:** every UI action calls `/api/…` through `api()` (ui/index.html:489). The gate denies by default and only embedded UI files are public (session_auth.go:568-578, tested by `TestRoutes_EveryRegisteredRouteNeedsASession`).
- **Gaps:** start time is not measured by any test (not found). The sign-in paths `/auth/signin`, `/api/session/reenter` and `/api/session/exchange` answer without a session, by design; each needs its own proof (code, file key or token). 16 routes have no UI call (table below).

## 2. HTTP API

### Guards that apply to every `/api/` route

1. `denyFraming` sets CSP `frame-ancestors 'none'` and `X-Frame-Options: DENY` (session_auth.go:589-595).
2. `apiGuard` (main.go:251-280): Host must be loopback on the bound port; for non-GET, Origin/Referer must match; `X-Requested-By: obelisk-ui` (or legacy `mnemosyne-ui`, main.go:56) is required, except a same-origin top-level GET navigation. No CORS headers are ever sent.
3. Session gate (session_auth.go:244-283): cookie + page key, or `Authorization: Bearer <token>` (session_auth.go:200), or a one-use download ticket on a GET (session_auth.go:219).
4. Swap gate: during a restore or data-folder swap, edits wait, then get 409 (STATUS.md:28; swapgate_test.go, 8 tests).
5. Delete gate for destructive ops (destructive.go:1-22).

### Routes the session layer answers before the mux (4)

| Method | Path | Handler | Needs | Test |
|---|---|---|---|---|
| GET | `/auth/signin?code=…` | session_auth.go:321 | One-time code (60 s) in the URL; loopback Host | `TestSignIn_LinkWorksOnceThenIsRefused` |
| POST | `/api/session/reenter` | session_auth.go:486 | HMAC proof from the owner-only sign-in file | `TestReenter_WrongProofAndReplayAreRefused` |
| POST | `/api/session/exchange` | session_auth.go:362 | Bearer token | `TestToken_ExchangeGivesAOneTimeLinkAndURLTokenIsRefused` |
| POST | `/api/session/ticket` | session_auth.go:382 | Session | `TestDownloadTicket_WorksOnceForOneURLAndOneSession` |

The file server `/` (session_auth.go:563) serves the UI shell with no session.

### Aliases

`register` (main.go:691-698) adds `/api/archives…` for each of the 25 `/api/collections…` patterns, and `/api/packages…` for each of the 12 `/api/chunks…` patterns. 37 aliases. Documented in README.md:1392-1401.

### Route count

| Where | Patterns |
|---|---|
| main.go | 175 |
| compare_routes.go | 9 |
| destructive.go | 2 |
| export_gate.go | 1 |
| leftovers.go | 1 |
| mirror_previous_gate.go | 1 |
| **Registered patterns** | **189** |
| + aliases | 37 |
| + file server `/` | 1 |
| **Mux patterns** | **227** |
| + session-layer paths | 4 |
| **Total paths** | **231** |

How the count was made: grep of `HandleFunc("METHOD /…")` and `register(mux, "…")` in non-test Go files. `TestRoutes_EveryRegisteredRouteNeedsASession` builds its list from the real mux (`newAppMux`, session_auth.go:559) and requires at least 100 patterns; it does not pin the exact number.

### Every registered route

"Auth beyond session": every route below needs a session (or Bearer token). Every GET also accepts a one-use download ticket in `?ticket=` (session_auth.go:219-241).
"Test": a test function that calls this method and path, found by grep of `*_test.go`. Every route is also hit, without a session, by `TestRoutes_EveryRegisteredRouteNeedsASession` and, with a stub handler, by `TestRoutes_ValidSessionIsAcceptedOnEveryRoute`. Those two are not listed per row.
"UI call": the first line in ui/index.html whose text matches the path (method not checked).

| # | Method | Path | Handler | Auth beyond session | Test that calls it (method + path) | UI call | Note |
|---|---|---|---|---|---|---|---|
| 1 | GET | `/api/reference` | compare_routes.go:21 | — (a GET may also use a one-use download ticket) | not found by method; path appears in TestCompare_Routes (compare_test.go) | ui/index.html:4766 |  |
| 2 | POST | `/api/reference` | compare_routes.go:26 | — | TestCompare_Routes (compare_test.go) | ui/index.html:4766 |  |
| 3 | GET | `/api/scans` | compare_routes.go:55 | — (a GET may also use a one-use download ticket) | not found | ui/index.html:4766 |  |
| 4 | POST | `/api/compare` | compare_routes.go:65 | — | TestCompare_Routes (compare_test.go) | ui/index.html:4766 |  |
| 5 | GET | `/api/xdrive/lists` | compare_routes.go:80 | — (a GET may also use a one-use download ticket) | not found by method; path appears in TestCompareScreenWiredInUI (compare_test.go) | ui/index.html:4820 |  |
| 6 | GET | `/api/compare/runs` | compare_routes.go:89 | — (a GET may also use a one-use download ticket) | TestCompare_Routes (compare_test.go) | ui/index.html:4766 |  |
| 7 | GET | `/api/compare/runs/{id}` | compare_routes.go:94 | — (a GET may also use a one-use download ticket) | TestCompare_Routes (compare_test.go) | ui/index.html:4806 |  |
| 8 | GET | `/api/compare/runs/{id}/export` | compare_routes.go:116 | — (a GET may also use a one-use download ticket) | TestCompare_Export (compare_test.go) | ui/index.html:4811 |  |
| 9 | GET | `/api/xdrive/lists/export` | compare_routes.go:136 | — (a GET may also use a one-use download ticket) | TestCompare_Export (compare_test.go) | ui/index.html:4821 |  |
| 10 | POST | `/api/destructive/prepare` | destructive.go:263 | — | not found | ui/index.html:460 | Returns a one-use token bound to `X-Obelisk-Session`. |
| 11 | POST | `/api/destructive/execute` | destructive.go:279 | One-use token + same `X-Obelisk-Session` + typed word (destructive.go:12-19) | TestCatalogUpgrade_RunsAsAVisibleJobAndKeepsEveryRecord (catalog_upgrade_test.go) | ui/index.html:483 |  |
| 12 | GET | `/api/exports` | export_gate.go:77 | — (a GET may also use a one-use download ticket) | not found | ui/index.html:4152 |  |
| 13 | GET | `/api/leftovers` | leftovers.go:111 | — (a GET may also use a one-use download ticket) | not found | ui/index.html:4162 |  |
| 14 | GET | `/api/health` | main.go:705 | — (a GET may also use a one-use download ticket) | TestAuthMiddleware (auth_test.go); TestCatalogUpgrade_RunsAsAVisibleJobAndKeepsEveryRecord (catalog_upgrade_test.go) | ui/index.html:4989 | Needs a session too; the Docker health check does not use it. |
| 15 | GET | `/api/preflight` | main.go:712 | — (a GET may also use a one-use download ticket) | not found | ui/index.html:681 |  |
| 16 | GET | `/api/home` | main.go:718 | — (a GET may also use a one-use download ticket) | TestAPIGuard_SameOriginWithHeaderPasses (apiguard_test.go); TestAPIGuard_MissingHeaderForbidden (apiguard_test.go) (+4 more) | ui/index.html:1197 |  |
| 17 | GET | `/api/media` | main.go:722 | — (a GET may also use a one-use download ticket) | not found | none found |  |
| 18 | GET | `/api/pathinfo` | main.go:723 | — (a GET may also use a one-use download ticket) | not found | ui/index.html:4177 |  |
| 19 | GET | `/api/browse` | main.go:739 | — (a GET may also use a one-use download ticket) | TestSwapGate_AStalledRequestDoesNotHoldTheAppOff (swapgate_test.go) | ui/index.html:4103 |  |
| 20 | GET | `/api/sysinfo` | main.go:754 | — (a GET may also use a one-use download ticket) | not found | ui/index.html:4127 |  |
| 21 | GET | `/api/perf` | main.go:766 | — (a GET may also use a one-use download ticket) | TestPerfEndpointFastNoCatalogLock (perf_test.go) | ui/index.html:3094 |  |
| 22 | GET | `/api/tools` | main.go:771 | — (a GET may also use a one-use download ticket) | not found | ui/index.html:4076 |  |
| 23 | GET | `/api/data-map` | main.go:777 | — (a GET may also use a one-use download ticket) | not found by method; path appears in TestWhereScreenWiredInUI (datamap_test.go) | ui/index.html:3580 |  |
| 24 | GET | `/api/mounts` | main.go:783 | — (a GET may also use a one-use download ticket) | not found | ui/index.html:3611 |  |
| 25 | POST | `/api/card-check` | main.go:788 | — | not found | ui/index.html:3632 |  |
| 26 | GET | `/api/config` | main.go:812 | — (a GET may also use a one-use download ticket) | TestConfigBoundary_RefusedReadsObserveNoMutation (config_boundary_test.go); TestAPIGuard_NonLoopbackHostRefused (hardening_test.go) (+7 more) | ui/index.html:1202 |  |
| 27 | PUT | `/api/config` | main.go:820 | — | TestConfigBoundary_RefusedReadsObserveNoMutation (config_boundary_test.go); TestConfigBoundary_HTTPPublicationFailure (config_boundary_test.go) (+8 more) | ui/index.html:1202 |  |
| 28 | POST | `/api/config/remove-token` | main.go:843 | — | TestSettings_RemoveToken (removetoken_test.go) | ui/index.html:4344 | Removes the stored token from config.json. |
| 29 | GET | `/api/config/held-settings` | main.go:857 | — (a GET may also use a one-use download ticket) | not found | ui/index.html:4348 |  |
| 30 | POST | `/api/config/held-settings/apply` | main.go:861 | — | not found | ui/index.html:4348 |  |
| 31 | POST | `/api/config/held-settings/discard` | main.go:869 | — | not found | ui/index.html:4350 |  |
| 32 | GET | `/api/setup` | main.go:874 | — (a GET may also use a one-use download ticket) | TestConfigBoundary_RefusedReadsObserveNoMutation (config_boundary_test.go); TestConfigAPI_NeverReturnsToken (hardening_test.go) | ui/index.html:1202 |  |
| 33 | POST | `/api/setup` | main.go:878 | — | TestConfigBoundary_RefusedReadsObserveNoMutation (config_boundary_test.go) | ui/index.html:1202 |  |
| 34 | POST | `/api/catalog/export` | main.go:899 | — | not found | ui/index.html:4316 |  |
| 35 | POST | `/api/appbackup/export` | main.go:919 | — | TestSecret_AppearsInNoLogJobRecordOrBackup (session_auth_test.go) | ui/index.html:4303 |  |
| 36 | POST | `/api/appbackup/inspect` | main.go:948 | — | not found | ui/index.html:4338 |  |
| 37 | POST | `/api/appbackup/restore` | main.go:964 | Always answers 428; the action runs only through the delete gate (op `appbackup-restore`), destructive.go:240 | TestDestructive_OldRoutesNeedConfirmation (destructive_test.go) | none found |  |
| 38 | GET | `/api/data-migration` | main.go:970 | — (a GET may also use a one-use download ticket) | TestCatalogUpgrade_RunsAsAVisibleJobAndKeepsEveryRecord (catalog_upgrade_test.go) | ui/index.html:1192 |  |
| 39 | POST | `/api/data-migration` | main.go:974 | — | TestCatalogUpgrade_RunsAsAVisibleJobAndKeepsEveryRecord (catalog_upgrade_test.go) | ui/index.html:1192 |  |
| 40 | GET | `/api/integrity` | main.go:984 | — (a GET may also use a one-use download ticket) | not found | ui/index.html:1093 |  |
| 41 | PUT | `/api/integrity` | main.go:989 | — | not found | ui/index.html:1093 |  |
| 42 | GET | `/api/collections/{id}/integrity` | main.go:1000 | — (a GET may also use a one-use download ticket) | not found by method; path appears in TestFastArchiveAttestsReducedIntegrity (integrity_test.go) | ui/index.html:765 |  |
| 43 | PUT | `/api/collections/{id}/integrity` | main.go:1009 | — | TestFastArchiveAttestsReducedIntegrity (integrity_test.go) | ui/index.html:765 |  |
| 44 | GET | `/api/space-advice` | main.go:1028 | — (a GET may also use a one-use download ticket) | not found | ui/index.html:2226 |  |
| 45 | GET | `/api/collections` | main.go:1037 | — (a GET may also use a one-use download ticket) | not found by method; path appears in TestIntegration_VersionRetentionRoundTrip (integration_test.go) | ui/index.html:722 |  |
| 46 | POST | `/api/collections` | main.go:1061 | — | TestIntegration_VersionRetentionRoundTrip (integration_test.go); TestFastArchiveAttestsReducedIntegrity (integrity_test.go) (+3 more) | ui/index.html:722 |  |
| 47 | POST | `/api/collections/{id}/retire` | main.go:1089 | — | not found | ui/index.html:1616 |  |
| 48 | POST | `/api/collections/{id}/unretire` | main.go:1102 | — | not found | ui/index.html:1615 |  |
| 49 | POST | `/api/collections/{id}/structure-export-save` | main.go:1115 | — | not found | ui/index.html:1667 |  |
| 50 | GET | `/api/collections/{id}/removal-info` | main.go:1134 | — (a GET may also use a one-use download ticket) | not found | ui/index.html:1637 |  |
| 51 | DELETE | `/api/collections/{id}` | main.go:1166 | Always answers 428; the action runs only through the delete gate (op `archive-remove`), destructive.go:240 | TestDestructive_ArchiveRemoval (destructive_paths_test.go) | ui/index.html:765 |  |
| 52 | POST | `/api/collections/{id}/scan` | main.go:1176 | — | TestIntegration_VersionRetentionRoundTrip (integration_test.go); TestFastArchiveAttestsReducedIntegrity (integrity_test.go) (+3 more) | ui/index.html:2211 |  |
| 53 | POST | `/api/collections/{id}/adopt-folder` | main.go:1211 | — | not found | ui/index.html:2135 |  |
| 54 | POST | `/api/collections/{id}/reconcile` | main.go:1229 | — | not found | ui/index.html:1673 |  |
| 55 | GET | `/api/collections/{id}/drift` | main.go:1264 | — (a GET may also use a one-use download ticket) | not found | ui/index.html:2023 |  |
| 56 | GET | `/api/collections/{id}/folders` | main.go:1277 | — (a GET may also use a one-use download ticket) | not found | ui/index.html:1792 |  |
| 57 | POST | `/api/mirror` | main.go:1302 | — | TestDestChoiceAPI_MirrorWaitsForChoice (destchoice_api_windows_test.go); TestDestChoiceAPI_MissingFolderNeedsConfirmedCreate (destchoice_api_windows_test.go) | ui/index.html:1818 |  |
| 58 | POST | `/api/destinations/check` | main.go:1375 | — | TestDestChoiceAPI_MirrorWaitsForChoice (destchoice_api_windows_test.go); TestDestChoiceAPI_MissingFolderNeedsConfirmedCreate (destchoice_api_windows_test.go) | ui/index.html:1843 |  |
| 59 | POST | `/api/destinations/create` | main.go:1380 | — | TestDestChoiceAPI_MissingFolderNeedsConfirmedCreate (destchoice_api_windows_test.go) | ui/index.html:1852 |  |
| 60 | POST | `/api/destinations/use-anyway` | main.go:1391 | — | TestDestChoiceAPI_MirrorWaitsForChoice (destchoice_api_windows_test.go) | ui/index.html:1900 |  |
| 61 | POST | `/api/destinations/make-private/preview` | main.go:1401 | — | TestDestChoiceAPI_MakePrivate (destchoice_api_windows_test.go); TestMakePrivate_PreviewNamesStillSharedFolders (destprivate_review_windows_test.go) | ui/index.html:1903 |  |
| 62 | POST | `/api/destinations/make-private/apply` | main.go:1409 | — | TestDestChoiceAPI_MakePrivate (destchoice_api_windows_test.go) | ui/index.html:1915 |  |
| 63 | POST | `/api/collections/{id}/backup-delta` | main.go:1422 | — | not found | ui/index.html:1996 |  |
| 64 | POST | `/api/collections/{id}/backup-changes` | main.go:1440 | — | TestDestChoiceAPI_PackageModeNotGated (destchoice_api_windows_test.go) | ui/index.html:1969 |  |
| 65 | GET | `/api/collections/{id}/backup-history` | main.go:1488 | — (a GET may also use a one-use download ticket) | not found | ui/index.html:2011 |  |
| 66 | GET | `/api/search` | main.go:1492 | — (a GET may also use a one-use download ticket) | TestIntegration_VersionRetentionRoundTrip (integration_test.go) | ui/index.html:2154 |  |
| 67 | GET | `/api/events` | main.go:1515 | — (a GET may also use a one-use download ticket) | not found | ui/index.html:2145 |  |
| 68 | POST | `/api/events` | main.go:1525 | — | not found | ui/index.html:2145 |  |
| 69 | POST | `/api/events/batch` | main.go:1548 | — | not found | ui/index.html:4484 |  |
| 70 | POST | `/api/events/cluster` | main.go:1580 | — | not found | ui/index.html:4444 |  |
| 71 | GET | `/api/events/{id}` | main.go:1595 | — (a GET may also use a one-use download ticket) | not found | ui/index.html:4390 |  |
| 72 | POST | `/api/events/{id}/update` | main.go:1622 | — | not found | ui/index.html:4433 |  |
| 73 | POST | `/api/events/{id}/delete` | main.go:1651 | Always answers 428; the action runs only through the delete gate (op `record-delete`), destructive.go:240 | TestDestructive_RecordDeletes (destructive_paths_test.go) | none found |  |
| 74 | GET | `/api/events/{id}/suggestions` | main.go:1656 | — (a GET may also use a one-use download ticket) | not found | ui/index.html:4408 |  |
| 75 | POST | `/api/events/{id}/assign` | main.go:1669 | — | not found | ui/index.html:4416 |  |
| 76 | POST | `/api/events/{id}/unassign` | main.go:1683 | — | not found | none found |  |
| 77 | GET | `/api/templates` | main.go:1694 | — (a GET may also use a one-use download ticket) | not found | ui/index.html:4463 |  |
| 78 | POST | `/api/templates` | main.go:1698 | — | not found | ui/index.html:4463 |  |
| 79 | POST | `/api/templates/{id}/update` | main.go:1714 | — | not found | ui/index.html:4543 |  |
| 80 | POST | `/api/templates/{id}/delete` | main.go:1739 | Always answers 428; the action runs only through the delete gate (op `record-delete`), destructive.go:240 | TestDestructive_RecordDeletes (destructive_paths_test.go) | none found |  |
| 81 | POST | `/api/templates/preview` | main.go:1744 | — | not found | ui/index.html:4530 |  |
| 82 | POST | `/api/infer-structure` | main.go:1764 | — | not found | ui/index.html:4452 |  |
| 83 | GET | `/api/conflicts` | main.go:1783 | — (a GET may also use a one-use download ticket) | not found | ui/index.html:4560 |  |
| 84 | POST | `/api/conflicts/detect` | main.go:1797 | — | not found | none found |  |
| 85 | POST | `/api/conflicts/{id}/resolve` | main.go:1813 | — | not found | ui/index.html:4579 |  |
| 86 | GET | `/api/quarantine` | main.go:1833 | — (a GET may also use a one-use download ticket) | not found by method; path appears in TestDestructive_Quarantine (destructive_paths_test.go) | ui/index.html:4586 |  |
| 87 | GET | `/api/quarantine/consequence` | main.go:1840 | — (a GET may also use a one-use download ticket) | not found | ui/index.html:4625 |  |
| 88 | POST | `/api/quarantine` | main.go:1852 | Always answers 428; the action runs only through the delete gate (op `quarantine`), destructive.go:240 | TestDestructive_Quarantine (destructive_paths_test.go) | ui/index.html:4586 |  |
| 89 | POST | `/api/quarantine/{id}/restore` | main.go:1856 | — | not found | ui/index.html:4633 |  |
| 90 | POST | `/api/quarantine/reconcile` | main.go:1865 | — | not found | none found |  |
| 91 | GET | `/api/plans` | main.go:1870 | — (a GET may also use a one-use download ticket) | not found | ui/index.html:3520 |  |
| 92 | POST | `/api/plans` | main.go:1887 | — | not found | ui/index.html:3520 |  |
| 93 | GET | `/api/plans/{id}` | main.go:1908 | — (a GET may also use a one-use download ticket) | not found | ui/index.html:3520 |  |
| 94 | POST | `/api/plans/{id}/update` | main.go:1931 | — | not found | ui/index.html:4721 |  |
| 95 | POST | `/api/plans/{id}/delete` | main.go:1964 | Always answers 428; the action runs only through the delete gate (op `record-delete`), destructive.go:240 | TestDestructive_RecordDeletes (destructive_paths_test.go) | none found |  |
| 96 | GET | `/api/plans/{id}/tree` | main.go:1968 | — (a GET may also use a one-use download ticket) | not found | ui/index.html:4700 |  |
| 97 | POST | `/api/plans/{id}/compile` | main.go:1982 | — | not found | ui/index.html:4711 |  |
| 98 | POST | `/api/plans/{id}/override` | main.go:1991 | — | not found | ui/index.html:4716 |  |
| 99 | POST | `/api/plans/{id}/move-folder` | main.go:2000 | — | not found | none found |  |
| 100 | POST | `/api/plans/{id}/park` | main.go:2009 | — | not found | ui/index.html:4714 |  |
| 101 | POST | `/api/plans/{id}/adopt-destination` | main.go:2018 | — | not found | ui/index.html:4728 |  |
| 102 | POST | `/api/plans/{id}/execute` | main.go:2025 | — | not found | ui/index.html:3524 |  |
| 103 | POST | `/api/plans/{id}/close` | main.go:2044 | — | not found | none found |  |
| 104 | GET | `/api/collections/{id}/structure-export` | main.go:2055 | — (a GET may also use a one-use download ticket) | TestAPIGuard_SameOriginNavigationDownloadAllowed (apiguard_test.go) | ui/index.html:1552 |  |
| 105 | POST | `/api/import/structure` | main.go:2072 | — | not found | ui/index.html:4745 |  |
| 106 | GET | `/api/plans/{id}/export` | main.go:2086 | — (a GET may also use a one-use download ticket) | not found | ui/index.html:4673 |  |
| 107 | POST | `/api/import/plan` | main.go:2095 | — | not found | ui/index.html:4746 |  |
| 108 | GET | `/api/formats` | main.go:2110 | — (a GET may also use a one-use download ticket) | not found | none found |  |
| 109 | GET | `/api/census` | main.go:2113 | — (a GET may also use a one-use download ticket) | not found | ui/index.html:1176 |  |
| 110 | GET | `/api/collections/{id}/census` | main.go:2122 | — (a GET may also use a one-use download ticket) | not found | none found |  |
| 111 | GET | `/api/collections/{id}/treemap` | main.go:2139 | — (a GET may also use a one-use download ticket) | not found | ui/index.html:859 |  |
| 112 | GET | `/api/collections/{id}/tree` | main.go:2157 | — (a GET may also use a one-use download ticket) | not found | ui/index.html:1696 |  |
| 113 | GET | `/api/collections/{id}/explore-stats` | main.go:2176 | — (a GET may also use a one-use download ticket) | not found | ui/index.html:907 |  |
| 114 | POST | `/api/collections/{id}/bagit-export` | main.go:2192 | — | not found | ui/index.html:2205 |  |
| 115 | POST | `/api/chunks/{id}/bagit-export` | main.go:2211 | — | not found | ui/index.html:2303 |  |
| 116 | POST | `/api/plan` | main.go:2231 | — | TestAPIGuard_SameOriginPostPasses (apiguard_test.go); TestAPIGuard_ForeignOriginForbidden (apiguard_test.go) (+3 more) | ui/index.html:2224 |  |
| 117 | GET | `/api/chunks` | main.go:2244 | — (a GET may also use a one-use download ticket) | TestAPIGuard_CrossSiteNavigationRefused (hardening_test.go) | ui/index.html:628 |  |
| 118 | GET | `/api/chunks/{id}` | main.go:2248 | — (a GET may also use a one-use download ticket) | TestIntegration_Spanning (integration_test.go); TestIntegration_Throttle (integration_test.go) (+1 more) | ui/index.html:628 |  |
| 119 | POST | `/api/chunks/{id}/refill` | main.go:2262 | — | TestPerCopy_RefillAPI (per_copy_test.go) | ui/index.html:2515 |  |
| 120 | POST | `/api/chunks/{id}/copies/settle` | main.go:2282 | — | TestCopyID_SettleRoute (copy_id_test.go) | ui/index.html:2510 |  |
| 121 | POST | `/api/chunks/{id}/build` | main.go:2295 | — | TestFastArchiveAttestsReducedIntegrity (integrity_test.go); TestKeyPlacement_BuildStagingOnKeystoreDrive (key_placement_test.go) (+3 more) | ui/index.html:2334 |  |
| 122 | POST | `/api/chunks/{id}/write` | main.go:2333 | — | TestIntegration_AdoptOwnChunkIsDuplicate (adopt_test.go); TestDestructive_RewriteCopy (destructive_paths_test.go) (+10 more) | ui/index.html:2354 |  |
| 123 | POST | `/api/chunks/{id}/rewrite-copy` | main.go:2372 | Always answers 428; the action runs only through the delete gate (op `rewrite-copy`), destructive.go:240 | TestDestructive_RewriteCopy (destructive_paths_test.go) | none found |  |
| 124 | POST | `/api/chunks/{id}/span-write` | main.go:2375 | — | TestIntegration_Spanning (integration_test.go) | ui/index.html:2320 |  |
| 125 | POST | `/api/chunks/{id}/verify` | main.go:2408 | — | TestIntegration_FullChainCorruptRepairRestore (integration_test.go) | ui/index.html:2385 |  |
| 126 | POST | `/api/chunks/{id}/read-medium-manifest` | main.go:2416 | — | TestIntegration_PrivacyMode (integration_test.go) | ui/index.html:2922 |  |
| 127 | GET | `/api/verify-levels` | main.go:2424 | — (a GET may also use a one-use download ticket) | not found | none found |  |
| 128 | POST | `/api/verify-campaign` | main.go:2427 | — | not found | ui/index.html:678 |  |
| 129 | POST | `/api/adopt` | main.go:2439 | — | not found | ui/index.html:2945 |  |
| 130 | POST | `/api/chunks/{id}/restore` | main.go:2463 | — | TestIntegration_FullChainCorruptRepairRestore (integration_test.go); TestIntegration_Spanning (integration_test.go) (+4 more) | ui/index.html:2408 |  |
| 131 | GET | `/api/files/{id}` | main.go:2494 | — (a GET may also use a one-use download ticket) | TestIntegration_VersionRetentionRoundTrip (integration_test.go) | ui/index.html:2166 |  |
| 132 | POST | `/api/files/{id}/restore` | main.go:2519 | — | TestIntegration_VersionRetentionRoundTrip (integration_test.go) | ui/index.html:2194 |  |
| 133 | GET | `/api/keys` | main.go:2555 | — (a GET may also use a one-use download ticket) | not found by method; path appears in TestGUIOnlyBinary (gui_only_build_test.go) | ui/index.html:2968 |  |
| 134 | POST | `/api/keys` | main.go:2558 | — | TestIntegration_KeystoreEnforcement (integration_test.go) | ui/index.html:2968 | **Returns the new passphrase in the JSON reply** (main.go:2564). |
| 135 | POST | `/api/keys/sync` | main.go:2566 | — | TestKeystoreLock_NormalPathAndSyncReport (keystore_lock_more_test.go); TestKeystoreValidation_PublicationFailureAPI (keystore_validation_test.go) | ui/index.html:2978 |  |
| 136 | GET | `/api/keys/{ref}/qr.png` | main.go:2574 | — (a GET may also use a one-use download ticket) | not found | ui/index.html:2987 | **Returns a QR PNG that encodes the passphrase** (main.go:2575-2581). Opened in a new tab with a one-use ticket in the URL (ui/index.html:2987). |
| 137 | GET | `/api/burnqueues` | main.go:2591 | — (a GET may also use a one-use download ticket) | not found | ui/index.html:2415 |  |
| 138 | POST | `/api/burnqueues` | main.go:2594 | — | not found | ui/index.html:2415 |  |
| 139 | POST | `/api/burnqueues/{id}/next` | main.go:2603 | — | not found | ui/index.html:2471 |  |
| 140 | POST | `/api/burnqueues/{id}/reset` | main.go:2614 | — | not found | ui/index.html:2474 |  |
| 141 | POST | `/api/recoverykit` | main.go:2624 | — | not found | ui/index.html:3022 |  |
| 142 | POST | `/api/keysheet/verify` | main.go:2648 | — | not found | ui/index.html:3005 | Takes a typed key sheet in the body; reply has no secret (comment at main.go:2644-2647). |
| 143 | GET | `/api/escrow` | main.go:2673 | — (a GET may also use a one-use download ticket) | not found | ui/index.html:4184 |  |
| 144 | POST | `/api/escrow/fetch` | main.go:2694 | — | not found | ui/index.html:4198 |  |
| 145 | GET | `/api/volumes` | main.go:2716 | — (a GET may also use a one-use download ticket) | not found | ui/index.html:939 |  |
| 146 | POST | `/api/volumes` | main.go:2764 | — | not found | ui/index.html:939 |  |
| 147 | POST | `/api/volumes/{id}/identify` | main.go:2785 | — | not found | ui/index.html:2915 |  |
| 148 | POST | `/api/volumes/{id}/drive-encryption` | main.go:2810 | — | not found | ui/index.html:2767 |  |
| 149 | POST | `/api/volumes/{id}/assign-barcode` | main.go:2832 | — | not found | ui/index.html:2782 |  |
| 150 | GET | `/api/volumes/next-barcode` | main.go:2853 | — (a GET may also use a one-use download ticket) | not found | ui/index.html:2780 |  |
| 151 | GET | `/api/volumes/{id}/label` | main.go:2862 | — (a GET may also use a one-use download ticket) | not found | ui/index.html:2784 |  |
| 152 | GET | `/api/volumes/by-barcode` | main.go:2882 | — (a GET may also use a one-use download ticket) | not found | ui/index.html:2679 |  |
| 153 | GET | `/api/volumes/{id}` | main.go:2890 | — (a GET may also use a one-use download ticket) | TestPerCopy_OldSetStaysInVolumeViewsAndTheKit (per_copy_review_test.go) | ui/index.html:2101 |  |
| 154 | POST | `/api/volumes/{id}/health` | main.go:2961 | — | not found | ui/index.html:2905 |  |
| 155 | GET | `/api/volumes/{id}/snapshot` | main.go:2993 | — (a GET may also use a one-use download ticket) | not found | ui/index.html:2714 |  |
| 156 | GET | `/api/volumes/{id}/scans` | main.go:3024 | — (a GET may also use a one-use download ticket) | not found | ui/index.html:2741 |  |
| 157 | GET | `/api/volumes/{id}/treemap` | main.go:3038 | — (a GET may also use a one-use download ticket) | not found | ui/index.html:2747 |  |
| 158 | POST | `/api/volumes/{id}/verify-mirror` | main.go:3067 | — | not found | ui/index.html:2801 |  |
| 159 | GET | `/api/volumes/{id}/finalize-preview` | main.go:3083 | — (a GET may also use a one-use download ticket) | not found | ui/index.html:2833 |  |
| 160 | POST | `/api/volumes/{id}/finalize` | main.go:3097 | — | not found | ui/index.html:2852 |  |
| 161 | POST | `/api/volumes/{id}/unseal` | main.go:3114 | — | not found | ui/index.html:2864 |  |
| 162 | GET | `/api/tape/status` | main.go:3131 | — (a GET may also use a one-use download ticket) | not found | ui/index.html:2338 |  |
| 163 | POST | `/api/tape/check` | main.go:3137 | — | not found | ui/index.html:2665 |  |
| 164 | GET | `/api/tape/encryption` | main.go:3158 | — (a GET may also use a one-use download ticket) | not found | ui/index.html:2619 |  |
| 165 | POST | `/api/tape/drive-key` | main.go:3172 | — | not found | ui/index.html:2647 | Changes the tape drive key with only `confirm:true` in the body, not the typed-word gate. |
| 166 | POST | `/api/dock/sessions` | main.go:3235 | — | not found | ui/index.html:3456 |  |
| 167 | GET | `/api/dock/session` | main.go:3244 | — (a GET may also use a one-use download ticket) | not found | ui/index.html:3437 |  |
| 168 | GET | `/api/dock/session/{id}` | main.go:3247 | — (a GET may also use a one-use download ticket) | not found | ui/index.html:3469 |  |
| 169 | GET | `/api/dock/session/{id}/candidates` | main.go:3256 | — (a GET may also use a one-use download ticket) | not found | ui/index.html:3503 |  |
| 170 | POST | `/api/dock/session/{id}/ingest` | main.go:3264 | — | not found | ui/index.html:3535 |  |
| 171 | POST | `/api/dock/session/{id}/close` | main.go:3278 | — | not found | ui/index.html:3571 |  |
| 172 | GET | `/api/dock/session/{id}/report` | main.go:3286 | — (a GET may also use a one-use download ticket) | not found | ui/index.html:3469 |  |
| 173 | POST | `/api/volumes/{id}/offsite` | main.go:3302 | — | not found | none found |  |
| 174 | GET | `/api/locations` | main.go:3315 | — (a GET may also use a one-use download ticket) | TestCatalogUpgrade_RunsAsAVisibleJobAndKeepsEveryRecord (catalog_upgrade_test.go) | ui/index.html:2078 |  |
| 175 | POST | `/api/locations` | main.go:3318 | — | TestCatalogUpgrade_RunsAsAVisibleJobAndKeepsEveryRecord (catalog_upgrade_test.go); TestCatalogUpgrade_ARefusedUpgradeChangesNothing (catalog_upgrade_test.go) (+3 more) | ui/index.html:2078 |  |
| 176 | POST | `/api/locations/{id}` | main.go:3330 | — | not found | ui/index.html:2109 |  |
| 177 | POST | `/api/volumes/{id}/location` | main.go:3341 | — | not found | ui/index.html:2101 |  |
| 178 | GET | `/api/profiles` | main.go:3349 | — (a GET may also use a one-use download ticket) | not found | ui/index.html:722 |  |
| 179 | POST | `/api/profiles` | main.go:3352 | — | not found | ui/index.html:722 |  |
| 180 | POST | `/api/profiles/{id}/duplicate` | main.go:3364 | — | not found | ui/index.html:1052 |  |
| 181 | PUT | `/api/profiles/{id}` | main.go:3380 | — | not found by method; path appears in TestDestructive_RecordDeletes (destructive_paths_test.go) | ui/index.html:1049 |  |
| 182 | DELETE | `/api/profiles/{id}` | main.go:3392 | Always answers 428; the action runs only through the delete gate (op `record-delete`), destructive.go:240 | TestDestructive_RecordDeletes (destructive_paths_test.go) | ui/index.html:1049 |  |
| 183 | POST | `/api/collections/{id}/assign` | main.go:3398 | — | not found | ui/index.html:814 |  |
| 184 | GET | `/api/collections/{id}/protection` | main.go:3411 | — (a GET may also use a one-use download ticket) | not found | ui/index.html:765 |  |
| 185 | GET | `/api/protection` | main.go:3427 | — (a GET may also use a one-use download ticket) | not found | ui/index.html:722 |  |
| 186 | POST | `/api/protection/recompute` | main.go:3449 | — | not found | ui/index.html:759 |  |
| 187 | GET | `/api/jobs` | main.go:3474 | — (a GET may also use a one-use download ticket) | TestCatalogUpgrade_EndToEndOnARealV8DataFolder (catalog_upgrade_e2e_test.go); TestCatalogUpgrade_RunsAsAVisibleJobAndKeepsEveryRecord (catalog_upgrade_test.go) (+5 more) | ui/index.html:3054 |  |
| 188 | GET | `/api/jobs/{id}` | main.go:3476 | — (a GET may also use a one-use download ticket) | TestDurableCompletion_H_NoUnqualifiedCompletedIsObservable (durable_completion_followup_test.go); TestSeeingWhatHappened_BuildArtifact (seeing_what_happened_test.go) | ui/index.html:3343 |  |
| 189 | GET | `/api/mirror-previous` | mirror_previous_gate.go:108 | — (a GET may also use a one-use download ticket) | not found | none found |  |

### Flags

**Works without a session beyond the UI shell:** only the 3 sign-in paths above (`/auth/signin`, `/api/session/reenter`, `/api/session/exchange`). Each needs its own proof. No registered `/api/` route was found that skips the session gate (session_auth.go:244-283; `TestRoutes_EveryRegisteredRouteNeedsASession`).

**Secret in a response:**

- `POST /api/keys` returns `passphrase` in its JSON reply (main.go:2558-2565). PR #45 removes it.
- `GET /api/keys/{ref}/qr.png` returns a PNG whose QR encodes `MNEMO1|ref|passphrase` (main.go:2574-2588). It is a GET, opened in a new tab (ui/index.html:2987). PR #45 removes this route (`TestKeyReady_NoGetRouteServesTheKey`).
- `POST /api/recoverykit` writes key QR codes to a folder; the UI warns about it (ui/index.html:3015). The reply itself was not found to hold a secret.

**Secret in a URL:**

- `/auth/signin?code=…` carries a one-time sign-in code (session_auth.go:378, session_signin.go:278). It is single-use, 60 s, and replaced in history by `location.replace('/')` (session_auth.go:356).
- `?ticket=…` on downloads is a one-use, 30 s ticket tied to the cookie (session_auth.go:413-429). This includes the QR download above.
- `obelisk -signin -print-link` prints the one-time link to stdout (session_signin.go:326).
- The Bearer token is never accepted in a URL (`TestToken_ExchangeGivesAOneTimeLinkAndURLTokenIsRefused`).

**Other notes:**

- `GET /api/config` redacts the token and returns only `auth_token_set` (main.go:372-377; `TestConfigAPI_NeverReturnsToken`).
- `POST /api/tape/drive-key` changes the tape drive's encryption key with only `confirm:true` in the body (main.go:3183-3186), not the typed-word gate.
- 8 old direct routes always answer 428 and point to the gate (main.go:965, 1174, 1652, 1740, 1853, 1965, 2373, 3393; `TestDestructive_OldRoutesNeedConfirmation`). 10 gate ops exist (destructive_ops.go:16-406, export_gate.go:16, leftovers.go:80, mirror_previous_gate.go:69).
- Routes with no UI call: `GET /api/media`, `POST /api/appbackup/restore` (428 by design), `POST /api/events/{id}/delete`, `POST /api/events/{id}/unassign`, `POST /api/templates/{id}/delete`, `POST /api/conflicts/detect`, `POST /api/quarantine/reconcile`, `POST /api/plans/{id}/delete`, `POST /api/plans/{id}/move-folder`, `POST /api/plans/{id}/close`, `GET /api/formats`, `GET /api/collections/{id}/census`, `POST /api/chunks/{id}/rewrite-copy` (428 by design), `GET /api/verify-levels`, `POST /api/volumes/{id}/offsite`, `GET /api/mirror-previous`. The delete ones run from the UI through the gate instead.

### Bar vs what exists

- **Bar:** session-bound, Host and Origin checked, `X-Requested-By`, one-time tokens for destructive actions; every route listed and tested; no secret ever in a response or URL.
- **Exists:** all guards above, each with tests. All 189 patterns are proven to need a session.
- **Gaps:** 130 of 189 patterns have no test that calls them by method and path. No API reference document lists the routes (README.md:1392 covers only the aliases). Two routes return a passphrase (fixed on PR #45 only). One-time codes and tickets travel in URLs (short-lived, single use). The tape drive-key route is not behind the typed-word gate.

## 3. CLI

### Flags on main (main.go:75-81)

| Flag | Type | Default | What it does | Documented |
|---|---|---|---|---|
| `-listen` | string | `127.0.0.1:7821` | Listen address. Non-loopback needs a token. | README.md:221, 269-294; handbook/01 |
| `-port` | int | `0` | Deprecated. Overrides the port of `-listen` (main.go:84-90). | README.md:376 shows it as the main flag (drift); help text says deprecated |
| `-data` | string | `~/.obelisk`, or `~/.mnemo` if only that has a catalog.json (main.go:324-341) | Data folder (catalog.db, config.json). | README.md; handbook/01 |
| `-init-config` | bool | `false` | First-use settings; never overwrites damaged ones; keeps serving. | README.md:245-318, 370; handbook/01 |
| `-signin` | bool | `false` | Get a new sign-in link from the running Obelisk; touches no data folder (main.go:91-94). | README.md:214-235; handbook/01 |
| `-print-link` | bool | `false` | With `-signin`, print the link instead of opening a browser. | README.md:229 |

### Mode switches (first argument)

| Argument | Code | What it does | Documented |
|---|---|---|---|
| `--gui-disposable-inventory [--ignore-ds-store[=true\|false]] <source> <new-catalog>` | main.go:60-66; gui_inventory.go:445 | Disposable inventory for the Windows alpha | scripts/windows-alpha/SUPPORTED.md |
| `--gui-catalog-readonly <catalog-file>` | main.go:68-74; gui_catalog.go:304 | Read-only catalog reader on stdin/stdout | scripts/windows-alpha/SUPPORTED.md; scripts/gui-preview/README.md |
| `recover-catalog` (PR #69/#70 only) | pr/69 main.go hunk at line 60; pr/69 catalog_recover.go:17 | See below | pr/69 docs/RESTORE_RUNBOOK.md "Recovering the catalog on a clean machine" |

### PR #69 `recover-catalog` (from `git show pr/69:catalog_recover.go`)

| Flag | Default | What it does |
|---|---|---|
| `-from` | `""` | Portable catalog JSON file (catalog_recover.go:20) |
| `-sha256` | `""` | The 64-hex digest recorded at export (catalog_recover.go:21) |
| `-data` | `""` | New data folder to create (catalog_recover.go:22) |

All three are required (catalog_recover.go:26-28). It checks the digest and schema before it makes anything (catalog_recover.go:30-57), makes the folder with `os.Mkdir` so an existing one is refused (catalog_recover.go:60-62), takes the data-folder lock (catalog_recover.go:63), and publishes catalog.json without replacing (catalog_recover.go:69-77). Then the user runs `obelisk -data <folder> -init-config`. Tests: `TestRecoverPortableCatalogAcrossEngines`, `TestRecoverPortableCatalogRejectsBeforeCreatingFolder` (pr/69 catalog_recover_test.go:14, 57); PR #70 adds a real-binary run to `TestConfigInitCLI_Lifecycle`.

### Exit codes (from code; not documented anywhere found)

| Code | When | Where |
|---|---|---|
| 0 | Clean stop on interrupt or SIGTERM | main.go:206 |
| 0 | `-signin` succeeded | session_signin.go:326, 337 |
| 1 | `log.Fatal` / `log.Fatalf`: bad config, catalog open failure, refused non-loopback bind, listen failure | main.go:116, 124, 131, 167, 176, 180, 208 |
| 1 | Catalog save failed on shutdown | main.go:204 |
| 1 | `-signin` failed | session_signin.go:292-294 |
| 1 | A GUI mode failed | main.go:63, 71 |
| 1 | `recover-catalog` failed (PR #69) | pr/69 main.go hunk |
| 2 | GUI-only build given any other argument | main_gui.go:45 |
| 2 | Bad flag (Go `flag` default `ExitOnError`) | main.go:81 |
| 3 | The data folder is owned by another Obelisk | main.go:110 |

A grep of README.md, docs/*.md and docs/handbook for "exit code" finds only the burn command's exit code (handbook/06-discs-and-drives.md:33).

### Environment variables

| Variable | Use | Where |
|---|---|---|
| `OBELISK_AUTH_TOKEN` | Access token | main.go:159; config.go:447 |
| `MNEMO_AUTH_TOKEN` | Legacy token name | main.go:161 |
| `OBELISK_NO_BROWSER` | Do not open a browser at start | session_signin.go:271 |
| `OBELISK_CATALOG_ENGINE` | `json` keeps catalog.json; `sqlite` | store.go:1382 |
| `XDG_RUNTIME_DIR` | Where the sign-in file goes on Linux | session_signin.go:86 |

### Bar vs what exists

- **Bar:** every command documented, with exit codes; every destructive command behind the same gate as the UI.
- **Exists:** all six flags appear in README.md. No CLI command deletes or overwrites: `-init-config` refuses to overwrite (README.md:303-318; `TestConfigInitCLI_Lifecycle`), and `recover-catalog` only creates a new folder.
- **Gaps:** exit codes are not documented. README.md:376 shows `-port` (deprecated). The refusal message at main.go:167-172 recommends `MNEMO_AUTH_TOKEN`, the old name, while README.md:207 recommends `OBELISK_AUTH_TOKEN`. `-init-config` keeps serving after it initializes (README.md:272), which the docs explain but is easy to miss.

## 4. Docker

### Dockerfile, line by line

| Lines | What | Note |
|---|---|---|
| 1 | `# syntax=docker/dockerfile:1` | Floating syntax tag |
| 3-10 | Comments: container is the NAS "brain"; tape, optical, dock, SMART stay native | Matches README.md:184-194 |
| 14-15 | `ARG GO_VERSION=1.27.0`; `FROM golang:${GO_VERSION}-alpine AS build` | Pinned by tag, not digest. CI checks it equals go.mod (scripts/ci/go-version.sh:8-10). |
| 16-21 | `go mod download`; `CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.appVersion=${VERSION}"` | `VERSION` defaults to `docker` (line 20) |
| 24 | `FROM alpine:3.20` | Pinned by minor tag, not digest |
| 27 | `apk add --no-cache tar gnupg par2cmdline ca-certificates wget` | Package versions not pinned |
| 29 | Binary to `/usr/local/bin/obelisk` | |
| 31-33 | `VOLUME ["/data", "/staging"]`; comment "/data — catalog.json, config.json, daily backups" | **Drift:** catalog.db is the default (STATUS.md:28; README.md:180 says catalog.db) |
| 35 | `EXPOSE 7821` | |
| — | No `USER` line | Runs as root |
| 41-42 | `ENTRYPOINT ["obelisk"]`; `CMD ["-listen","0.0.0.0:7821","-data","/data"]` | 0.0.0.0 needs a token or the start is refused (main.go:167) |
| 44-47 | `HEALTHCHECK … wget -qO- http://127.0.0.1:7821/` | Loads only the public UI shell. Proves the server answers, not that the catalog opened or tools work. |
| — | No `ENV` lines | Token comes from the run environment |

### docker-compose.yml, line by line

| Lines | What | Note |
|---|---|---|
| 1-10 | Steps: token in `.env`, one-time init, `up -d`, paste token | |
| 15 | `image: ghcr.io/nathansottung/obelisk:latest` | **Drift:** `:latest`, not a version. README.md:173, 252, 268, 281 and 342 also use `:latest`. |
| 17 | `# build: .` | Alternative |
| 18-19 | `container_name: obelisk`; `restart: unless-stopped` | |
| 20 | `command: ["-listen","0.0.0.0:7821","-data","/data"]` | |
| 21-22 | `ports: "7821:7821"` | Published on all host interfaces |
| 23-26 | `OBELISK_AUTH_TOKEN: "${OBELISK_AUTH_TOKEN:?…}"` | Compose fails if unset |
| 27-31 | `./data:/data`, `./staging:/staging` | |
| 40-41 | `/mnt/tank/photos:/sources/photos:ro`, `/mnt/tank/documents:/sources/documents:ro` | Sources read-only, as the vision says |
| 42-48 | Health check: `wget -qO- http://127.0.0.1:7821/`, every 30 s | Same as Dockerfile |

Other facts:

- `/staging` is declared but `staging_dir` defaults to empty (pipeline.go:114-121). No code that sets it to `/staging` was found. The user must set it in Settings.
- Release workflow tags `{{version}}`, `{{major}}.{{minor}}`, and `latest` only for non-prerelease tags (.github/workflows/release.yml:144-156). Actions are pinned by commit SHA.
- CI does not build or test the image (grep of .github/workflows/ci.yml for `docker`: no match). CI only checks the Go version line (scripts/ci/go-version.sh:8-10).
- `-init-config` needs hard-link support on `/data` (README.md:258-260).

### Bar vs what exists

- **Bar:** image pinned by version, not `:latest`; docs match the SQLite catalog; a health check that proves more than "the page loads"; hardware work stays native.
- **Exists:** sources `:ro`; token required for 0.0.0.0; hardware work kept native (Dockerfile:5-7, README.md:184-194); versioned tags are published by the release workflow.
- **Gaps:** compose and README use `:latest`; base images and apk packages are not pinned by digest or version; Dockerfile:31 says catalog.json; the health check only loads `/`; no `USER` (root); no CI test of the image; `/staging` is not wired to `staging_dir` by default.

## 5. Media

### What is written

| Item | Where on the medium | Writing code | Tests |
|---|---|---|---|
| Payload `NAME.tar` (plain) or `NAME.tar.gpg` | Package folder | `writePackageTar` tarpkg.go:31 (called pipeline.go:1468); `gpgEncrypt` pipeline.go:1508; `payloadName` pipeline.go:1742 | tar_writer_test.go (5), tar_unicode_names_test.go (5), `TestIntegration_PlaintextPackage` |
| par2 set `NAME.tar[.gpg].par2` + volumes | Package folder | `runPar2Create` pipeline.go:1690 (called pipeline.go:1564) | `TestIntegration_FullChainCorruptRepairRestore` |
| Manifest `NAME.manifest.json`, or only `NAME.manifest.json.gpg` on private media | Package folder | `writeManifest` pipeline.go:1788; private copy pipeline.go:1590-1595; held off private media by `stagedOnlyFile` burn_manifest.go:20-31 | `TestIntegration_PrivacyMode`; private_sidecar_test.go (5) |
| `RESTORE.txt` | Package folder (every tape in a span) | `writeRestoreTxt` pipeline.go:1906; `spannedRestoreTxt` pipeline.go:2009; optical note pipeline.go:1987 | `TestHandRestore_FromRESTORE_txt`, `TestHandRestore_SpannedFromRESTORE_txt`; `TestOpticalRestoreNote` (features_5253_test.go) |
| BagIt tag files | Package folder | `writeBagItTags` (called pipeline.go:1614) | `TestWriteBagItTags`, `TestWriteBagItTags_ManifestOnDiskIsEncoded` |
| `COPY-ID.txt` (format version + random ID) | Package folder | `writeCopyIDFile` copy_id.go:90; called writer.go:513 (write), span.go:306 (span), burner.go:228-236 (burn) | copy_id_test.go (16); `TestCopyID_*` |
| `filelist.txt` | Never on media. Treated as staging-only. | `stagedOnlyFile` burn_manifest.go:22. No current writer found. | burn_manifest_test.go (7) |
| Spanned segments `NAME.segNNN` | One per tape; par2 on the last (KNOWN_ISSUES.md:76) | span.go:259; join list pipeline.go:1837-1841 | `TestIntegration_Spanning`; `TestSpanWrite_WholeSetIsChecked` |
| `OBELISK_SEAL/` with `FINALIZATION.json`, `catalog_snapshot.json`, `INVENTORY.md`, escrow bundle | Root of a finalized volume | `App.FinalizeVolume` finalize.go:167; files finalize.go:383-441 | `TestFinalizeSealsAndWritesSidecar`, `TestFinalize_ReplacesOnlyItsOwnSeal`, `TestAdopt_PrivateMediumStaysPrivateWhenSealed` |
| `OBELISK_DOCK/` with `catalog_snapshot.json`, `INVENTORY.md` | Root of a mirror target | mirror.go:592-695 | `TestMirror_CopyVerifyTreeAndCoverage` |
| `_obelisk-previous/<run>/` | Mirror target | mirror_previous.go | mirror_previous_test.go (7) |
| `.ecc` (dvdisaster) | Staging, or carried onto the next disc | `App.generateDiscEcc` dvdisaster.go:110; carry burner.go:343-372 | `TestGenerateDiscEcc_MissingToolIsNonFatal` |

### Per medium

| Medium | How Obelisk writes | What lands | Hardware test |
|---|---|---|---|
| Drive folder (HDD/SSD) | `App.WriteChunk` writer.go:300 into a guarded folder | Package folder (table above); mirror target gets `OBELISK_DOCK` | Not needed; covered by tests above |
| LTO / LTFS tape | The tape is a mounted folder; same `WriteChunk`; `SpanWriteNext` span.go:112 for big packages. LTFS mounts are detected (ltfs_unix.go:14). | Package folder or one segment per tape, RESTORE.txt on each | None. Tape diagnostics parsers only (tape_test.go) |
| Blu-ray / DVD | Burn queue `App.BurnNext` burner.go:137 runs the configured burn command on the staged folder | Package folder; COPY-ID.txt added in staging (burner.go:233-236); staged-only files held aside (burn_manifest.go:41) | None. Burn command tested with stubs (burncmd_test.go) |
| Raw tape (no LTFS) | Not built ("raw-tape (/dev/nst0) backend later", writer.go:5) | — | — |

### Bar vs what exists

- **Bar:** packages on drives, Blu-ray and LTO (LTFS), each with manifests, RESTORE.txt, COPY-ID.txt and an OBELISK_SEAL; restorable by a stranger with the medium alone.
- **Exists:** manifest, RESTORE.txt, par2 and COPY-ID.txt on every new package copy. Hand restore from RESTORE.txt alone is proven in CI for plain, private and spanned packages (`TestHandRestore_*`, `TestPrivateMedium_*`).
- **Gaps:** `OBELISK_SEAL` is written only when the user finalizes a volume (finalize.go:167); a plain write does not add it. An encrypted package also needs its key, which is off the medium by design (key placement, KNOWN_ISSUES.md:28); a stranger needs the Recovery Kit or key sheet too. Copies written before PR #35 have no COPY-ID.txt (KNOWN_ISSUES.md:98). Media written before PR #31 may leak names (KNOWN_ISSUES.md:43). No test runs against a real tape drive or burner.

## 6. GUI-only build (Windows alpha)

- Built with `-tags guionly`; main.go is excluded (main.go:1), so there is no HTTP server or embedded UI in it (main_gui.go:5-11). Proven by `TestGUIOnlyBinary` (gui_only_build_test.go:90).
- Accepts only `--gui-disposable-inventory` and `--gui-catalog-readonly`; anything else exits 2 (main_gui.go:44-45).
- A Node launcher (`scripts/windows-alpha/Launch.cmd`, launcher.mjs) and a loopback preview server (scripts/gui-preview/server.mjs:30 checks the Host is `127.0.0.1:<port>`) sit outside Go.
- Limits and "still unqualified" items: scripts/windows-alpha/SUPPORTED.md.
- **Bar:** not in vision §3. **Gap:** its own docs list it as unqualified on a clean machine, at scale and on other systems (SUPPORTED.md).

## 7. Planned surfaces (vision §3 "Planned")

TrueNAS app, macOS, ntfy alerts, rclone cloud volumes, TL2000 autoloader: none found in code. README.md:335-358 gives TrueNAS steps for the generic container only. macOS binaries are built but untested (README.md:142-143).

## Things the audit was unsure about

- The per-route "Test" column comes from grep. A test that builds a path another way (a table of paths, a helper) may be missed. Rows marked "path appears in" have the path in a test but the method was not confirmed.
- Route counts are static. The tests were not run, by rule.
- PR #45 changes many routes; only its main.go route lines were checked, not its full behaviour.

## Live check of the native binary (lead auditor, 2026-12-11)

The `windows/amd64` build from step 2 (`CGO_ENABLED=0`, main `dd271ca`) was started on a test port with a fresh data folder under `%USERPROFILE%\obelisk-test-tmp2\api-smoke`, a random sentinel token in `OBELISK_AUTH_TOKEN`, and `-listen 127.0.0.1:7899 -init-config`. It answered within half a second. Startup line: `Obelisk 0.9.0-dev — http://127.0.0.1:7899 (data: … · auth: ON — access token required)`.

| Request | Result |
| --- | --- |
| `GET /` with no session | 200, the UI shell |
| `GET /api/health` with no `X-Requested-By` | 403 |
| `GET /api/health` with the header, no token | 401 |
| `GET /api/health` with header and token | 200 `{"ok":true,"schema_version":9,"version":"0.9.0-dev"}` |
| `POST /api/collections` with `Origin: http://evil.example` | 403 |
| `GET /api/config` | 200; shows `auth_token_set:false` (the token came from the environment, not settings), no secret in the body |
| `POST /api/collections` then `POST /api/collections/1/scan` | 200; the scan job reached COMPLETED and the archive shows 2 files, 19 bytes |

After stopping the process: the token appeared in neither stdout, stderr nor any file in the data folder.

The health check returns only `ok`, version and schema version. It does not check that the catalog opens for writing, that staging is writable, or that gpg, par2 and tar are found, so the Docker `HEALTHCHECK` (which loads `/`) and `/api/health` both prove only that the server answers. Vision §3 asks for "health check that proves more than the page loads".
