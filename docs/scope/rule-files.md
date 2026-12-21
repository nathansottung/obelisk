# Scope: rule files in source folders

Status: draft for the owner, with the rulings of 2026-12-21. Nothing here is built. Planned for
after M3 Dogfood. Based on main at `1a01c57`; code references are to that commit.

## 1. What it does

You put a small text file in a source folder. It says how well that folder and everything below it
should be protected, and which jobs Obelisk should line up to get there. The point is to
**automate the jobs**: you state the goal once, and stop working out by hand what to scan, copy
and verify next.

It works in two halves:

1. **The goal.** An approved rule file assigns a **Profile** to its folder. There is no second
   policy system: Profiles stay the only thing that decides a file's protection status.
2. **The jobs.** Obelisk compares the goal with the verified copies on record and lists the jobs
   that would close the gap. You approve them, then they run.

Three things stay as they are:

- Obelisk only reads sources. It never writes, changes or removes a rule file.
- Nothing runs until you approve it.
- What goes on the media is unchanged, so a restore by hand with `par2`, `gpg` and `tar` is too.

## 2. How Profiles work today

| Today | Where | What it means for rule files |
|---|---|---|
| A Profile holds copies, kinds of media, offsite copies, allowed kinds and months until a verify is due | `profiles.go`, `Profile` | The goal a rule file can set |
| An assignment ties a Profile to an archive, or to a folder path in it | `profiles.go`, `Assignment` | An approved rule file becomes one assignment |
| The closest assignment above a file wins, whole. Nothing is merged | `store.go`, `resolveProfileLocked` | Rule files inherit the same way |
| Profile names can repeat; IDs cannot | `store.go`, `AddProfile` | A name that fits two Profiles is refused |
| Built-in Profiles cannot be edited. One in use cannot be deleted | `store.go`, `UpdateProfile`, `DeleteProfile` | Holds for rule files with no new work |
| Offsite belongs to the volume's location, not the Profile | `store.go`, `volumeOffsite` | A rule can ask for offsite copies. It cannot say a drive is offsite |
| Build checks and par2 percentage belong to the archive | `integrity.go`, `Integrity` | A rule file cannot set them |
| A scan records every file. There is no way to leave files out | `pipeline.go`, `ScanFolder` | Leaving files out is not in version 1 (section 8) |
| **Back up changes** works out what a drive lacks, or what is below its Profile, afresh each time | `incremental.go`, `incrementalDelta` | The base for planned backup jobs, with gaps (section 5) |
| Nothing runs on a schedule | [ROADMAP.md](../ROADMAP.md), "Rolling re-checks" | Planning jobs needs a new, small planner |

## 3. Format

**Name:** `obelisk-rules.txt`. It is visible, opens in any text editor, and has one fixed name. A
name in other letter case also counts. Two such files in one folder are an error.

**Contents:** plain UTF-8 text, one `name = value` per line. Lines that start with `#` are
comments. Windows and Unix line ends both work. This needs no new dependency, which YAML or TOML
would.

Pointing at a Profile that exists, and asking for jobs:

```text
# Client work: keep it safe for good.
obelisk-rules = 1
profile = 3-2-1-standard
plan-jobs = scan, back-up, verify
scan-every-days = 7
```

Or giving the numbers:

```text
obelisk-rules = 1
copies = 3
media-kinds = 2
offsite-copies = 1
allowed-media = tape, hard drive
verify-every-months = 12
```

| Line | Needed | Allowed | Becomes |
|---|---|---|---|
| `obelisk-rules` | Yes, first | `1` | Format version. Not part of the Profile |
| `profile` | This, or the numbers | A Profile's ID, or its exact name. If that fits more than one Profile, by name or ID, it is an error | `Assignment.ProfileID` |
| `copies` | With numbers | 1 to 9 | `RequiredCopies` |
| `media-kinds` | With numbers | 1 to `copies` | `RequiredDistinctMediaKinds` |
| `offsite-copies` | With numbers | 0 to `copies` | `RequiredOffsiteCopies` |
| `allowed-media` | No, default any | hard drive, SSD, flash drive, tape, optical, other | `MediaKindsAllowed` |
| `verify-every-months` | With numbers | 1 to 120 | `VerifyDueMonths` |
| `plan-jobs` | No, default none | Any of `scan`, `back-up`, `verify` | Which jobs Obelisk lines up (section 5). Not part of the Profile |
| `scan-every-days` | With `scan` | 1 to 365 | When a scan is due. Not part of the Profile |

Without `plan-jobs`, a rule only sets the goal and the status you see. A rule needs a Profile or
numbers even when it asks for jobs, so the goal is always written down.

**Numbers and Profiles.** When the numbers equal those of a built-in Profile, that one is used: it
cannot be edited. Otherwise approval makes a custom Profile for this folder alone, for example
"Rules: Weddings 2026". A custom Profile that happens to match is not reused, because an edit made
for another folder would then change this one. Editing the file later makes a new Profile. The old
one stays until you delete it.

**Strict reading.** An unknown line, a repeated line, a number out of range, `profile` together
with numbers, a number line missing, `scan` without `scan-every-days`, more kinds of media asked
for than `allowed-media` lists, or a newer format version makes the whole file an error. The
message names the line and what is wrong. Obelisk never uses half a file and never guesses,
because a mistyped `copeis = 3` that is skipped would leave a folder with less protection than you
think.

## 4. Inheritance

1. A rule file covers its own folder and everything below it.
2. The closest rule wins, **whole**, jobs included. A lower file replaces the one above it; lines
   are not combined. To change one number, write all of them. A lower file with no `plan-jobs`
   line stops jobs being planned for its folder, and the approval page says so.
3. For the **goal**, rule files and assignments made in the app are one set, and the closest wins,
   whichever way it was made. For the **jobs**, only the closest approved rule file counts, so
   setting a Profile in the app never stops jobs without saying so.
4. If both exist for the **same** folder, approval shows the two side by side and asks which to
   keep. Nothing is picked for you. Changing that folder's
   Profile in the app later replaces only the goal. The rule's jobs go on, now towards the new
   goal, and its row says "Goal set in the app". To go back to the rule's own goal, approve it
   again.
5. With no rule file or app assignment above it, a folder uses the archive's Profile, as today.
   With no rule file above it, no jobs are planned.
6. Obelisk does not read rule files above the source folder you added. If one source lies inside
   another, an approved rule on the outer one covers both, because assignments match by path.
7. The same folder in two archives is approved once for each.

Example, for one archive on 3-2-1 Standard:

| Folder | Its own rule | Protection it gets | From |
|---|---|---|---|
| `Photos` | none | 3 copies, 2 kinds, 1 offsite | The archive |
| `Photos/Clients` | `profile = pre-deletion-hold` | 4 copies, 2 kinds, 1 offsite | Its rule file |
| `Photos/Clients/Smith` | none | 4 copies, 2 kinds, 1 offsite | `Clients` |
| `Photos/Clients/Proofs` | `profile = single-copy` | 1 copy, any kind, none offsite | Its rule file. Lower than above, so it needs its own tick |

## 5. From a rule to jobs, with approve before run

There are two approvals: one for the rule, one for the jobs.

**1. Find.** A scan reads each rule file it passes and records its path, SHA-256, contents and any
error as **Waiting**. Nothing else changes. The scan result says "2 rule files are waiting for
you", with a link.

**2. Review the rule.** The page lists each file with:

- the folder, and the file's text exactly as read;
- the Profile now, and the Profile it would get, in numbers;
- how many files and how much data it covers, and how many would change status, for example "1,204
  files go from COMPLETE to PARTIAL";
- the jobs it would line up;
- a marked warning when it **lowers** protection in any way: fewer copies, kinds or offsite
  copies, more kinds of media allowed, a longer time between verifies or scans, or jobs no longer
  planned. A Profile with 0 months means "never due" and is the lowest. The new goal is compared
  with the Profile now **and** with the one the folder would inherit after this approval;
- files that would go from PARTIAL to COMPLETE only because the goal is lower. These drop out of
  backups, so they are shown first.

**3. Approve the rule.** You approve files one by one, or the ones you tick. A rule that lowers
protection has its own tick and is never included in "tick all". Approval covers exactly what was
on screen: the server keeps a digest of the file hashes, the Profiles and the assignments they
replace, reads the files again, and refuses if anything differs. The delete gate
(`destructive.go`) already works this way. New Profiles, assignments, rule records and the log
entry are one save, undone in memory if it fails. The log records each file's path and hash, the
old Profile and the new one. You can also **Reject**; the same contents do not ask again and do
not count as waiting.

**4. Plan the jobs.** Obelisk works out the jobs afresh from the catalog after each scan, write or
verify, and when a known drive is connected. It keeps no list of what it "did last time", as
**Back up changes** does not today. The jobs wait on one page, **Planned jobs**:

| Job | Planned when | What it uses |
|---|---|---|
| Scan | The last scan is older than `scan-every-days` | `ScanFolder` on the whole source folder the rule is in. On a subfolder it would add a second source and count files twice. If several rules in one source ask for scans, the shortest time counts |
| Back up | Files have fewer verified copies, kinds or offsite copies than the goal | A mirror for drives. For tape and optical: plan, build and write, each listed |
| Verify | A copy's last full verify is older than the Profile allows, or it was never verified | Verify, level B. One mirror can hold files of several Profiles: the shortest time counts |

Each row gives the reason, the files and size, and what it is waiting for: "Ready", "Connect Drive
3", or "Needs a drive kept offsite". Backup rows also say "From the scan on (date)", since files
added after that scan are not known yet. **The rule file never names a drive.** You pick, once for
each archive in the app, which registered drives planned jobs may use and the folder on each.
Obelisk suggests the drive that closes the gap and has room. Two volumes on one physical disk
count once. A drive whose identity cannot be read waits for you to confirm it. Files in a package
that is planned, built or staged but not written yet show as "in progress". Such a package counts as one copy on its way; other missing copies are
still planned. A failed package does not count, and the row says how long a package has been
waiting.

**5. Approve the jobs, then they run.** You tick the jobs and press **Run the ticked jobs**. They
run one after another. Approval covers a list: each file with its hash, and the drive and folder.
Before a job starts, Obelisk works it out again and checks that the drive is the same physical
drive and has the space. Files no longer needed are dropped. Any file, version, drive or folder
not on the list sends the job back to waiting. The job copies that list and nothing else. A file
whose contents no longer match the approved hash when it is read is not copied, and the job says
to scan again.
Approvals of jobs do not survive a restart.

Obelisk also reads the known rule files again. New ones are found by the next scan.

| What it finds | What happens |
|---|---|
| All as approved | The job runs |
| A changed file | It goes on with the last approved rules, and says so: "Run with the rules approved on (date). A changed rule file is waiting" |
| A file with an error, unreadable or gone | The same. The approved rule stays in force |

**An edited, broken or deleted rule file never changes protection or jobs by itself.** The last
approved rule holds until you approve the change, so a bad file cannot stop a backup. Removing a
rule for good is an approval too. It shows the Profile the folder falls back to, and needs the
extra tick if that is lower.

If the Profile a rule points at is edited in the app, status follows the Profile at once, as it
does for any assignment today. So before such an edit is saved, the app lists the folders whose
rules use the Profile, and lowering it needs the extra tick. The rule's row then shows both sets
of numbers.

**Gaps in today's code** that have to be closed first:

- **Edited files.** A file that was edited and scanned again still counts the copies of its older
  version, so it can stay COMPLETE and no backup would be planned. Only copies whose recorded hash
  is the file's current hash may count. This must be fixed in the status itself, not only in the
  planner.
- **Files the drive already holds.** Picking files below their Profile does not look at the chosen
  drive, and a second copy there adds no protection. The planner must leave out files that already
  have a counted copy of their current version on that drive. It must not use the volume check of
  **Back up changes**: that goes by content alone, so it would leave out a second file with the
  same content, and an unverified copy, for ever.
- **Overdue verifies.** A file whose verify is overdue also counts as below its Profile, so it
  would be copied again. If that is all that is wrong, it needs a verify. If it is short of a copy
  too, it needs both.
- **Kinds of media that are not allowed.** Such a copy still counts in the numbers. It must not
  count for planning, and the row says that the old copy keeps the status out of policy.
- **A list of files.** `BackupChanges` works out its own list when it starts. It needs a form that
  takes the approved list.
- **Checks made by the web handler.** The sealed-volume check and the destination questions are in
  `main.go`, not in `BackupChanges`. Planned jobs must pass the same checks as the button.
- **Folder names on the drive.** They depend on how many source folders are in the run, so they
  could shift between jobs. They need to be fixed for each archive.

## 6. Safety limits

Anyone who can write to a source folder can write a rule file. A client's folder, a download or a
restored drive can bring one along. So a rule file is a **request**, never an instruction.

**A rule file can never:**

- delete, move, rename or overwrite anything, or say that a source is safe to delete;
- name a drive, path, network address or command;
- start a run, or choose or add the drives that planned jobs may use;
- turn off or weaken a check, par2, encryption or private media;
- name a key or keystore, or hold a passphrase;
- mark a drive offsite, or count a copy that is not verified;
- approve itself, another rule file or a job.

**A planned job can never** delete anything. It replaces only Obelisk's own earlier copy of a
file, and keeps that copy first, as today. If something else is in the way, that file is not
copied and the job says so. It cannot write to a sealed volume, register a drive, use one you did
not pick, or write an encrypted package past a missing keystore. When one job fails, the jobs
after it that use the same drive go back to waiting.

**Reading limits:**

- Only an ordinary file inside the source folder. Links and junctions are not followed.
- At most 16 KB, and 1,000 rule files for each source. Past 1,000, no new ones can be approved
  until there are fewer. Approved rules stay in force.
- The text is shown as plain text. Control, invisible and text-direction characters are an error.
  A byte order mark at the start is accepted, because some Windows editors add one.
- A rule file that could not be read is a scan problem, listed like any other. It is never taken
  as "no rule".

**What approval is tied to:** the archive, the folder's path and the file's exact contents. A
copied or moved folder asks again. So does a new catalog. Approvals are kept in the catalog and
come back with it. Rule files on adopted drives and in restored folders are ignored unless you add
that folder as a source.

**Rule files are backed up like any other file.** Their contents are readable wherever the folder
is, so do not put anything private in the comments.

## 7. What it would touch

- **Catalog:** a new record for each rule file (archive, folder, path, SHA-256, contents, error,
  state, approved when, assignment made, jobs asked for), an optional link from an assignment to
  it, and the drives and folders picked for planned jobs. Removing an archive removes its rule
  records too. This is a schema change on both engines, with a new frozen fixture made by the old
  code.
- **Old versions:** an older Obelisk must not open the new catalog and drop the link. Follow the
  existing newer-schema rule: it opens read-only.
- **Code:** a new `rulefiles.go` for reading and checking; `ScanFolder` to find them;
  `SetAssignment` needs a form that saves several at once; a planner that turns goals into jobs,
  starting them through the existing scan, back up, build, write and verify jobs.
- **Needed first:** the gaps in section 5, every screen reading one copy record (M2), and correct
  copy credit when a mirror is repeated, moves folder or covers several source folders. A planner
  acting on wrong counts would skip a backup that is needed. See
  [KNOWN_ISSUES.md](../KNOWN_ISSUES.md).
- **UI:** a review page under the archive's protection page, the **Planned jobs** page, and a
  "from a rule file" mark beside inherited and explicit. No new status colors.
- **Making one:** a button that shows the text for a folder's current Profile, to copy or
  download. You save it in the folder yourself, because Obelisk does not write to sources.

## 8. Not in version 1

- **Running without asking.** The next step after version 1. When approving a rule you could tick
  "Run these jobs without asking again", for that exact rule, the drives you picked and a size
  limit you set. Obelisk would have to be open. It should wait until version 1 has been used on
  real data (question 1).
- **Leaving files out.** Ruled: later. A file left out must be listed as "left out by a rule",
  counted in every total and never shown as protected, so every screen that counts files changes.
- **Choosing where copies go.** A rule file could later suggest a location by name. The person
  still picks the drive.
- **Requiring encryption.** Fits the design, since it can only make things stricter. It waits for
  M5 Encryption.
- **Combining lines from several rule files.**

## 9. Acceptance tests

Written first, and run on both engines.

| Test | Expected |
|---|---|
| A found rule file is not approved | Status, assignments and Profiles are unchanged |
| Closest rule wins, across files and app assignments | The table in section 4 |
| Unknown, repeated, out-of-range or mixed lines | The whole file is refused, naming the line |
| File edited between review and approve | Approval refused, nothing saved |
| Approved file edited, broken, deleted or unreadable | The approved Profile still applies |
| Rule that lowers protection | Marked, and left out of "tick all" |
| Save fails halfway through several approvals | None of them applies |
| Rule file is a link, is too big, or holds control characters or HTML | Refused, or shown as plain text |
| Scan, review and approve on a read-only source | Works, and the source is unchanged byte for byte |
| Run with a changed rule file waiting | Uses the last approved rule and says so |
| Files short of a copy, one drive holding some of them | The job for that drive leaves those files out |
| A copy only overdue for a verify | A verify is planned, not a second copy |
| Goal met, everything current | No jobs are planned |
| Job gains or swaps a file, or the drive is swapped, after approval | The job goes back to waiting |
| File edited and scanned after its copies were made | A backup is planned |
| Two files with the same content, one of them short of a copy | A backup is planned for it |
| Files in a package that is not written yet | Shown as in progress, not planned again |
| Destination holds a file of the user's | Not copied, not overwritten, and the job says so |
| Drive sealed after approval | The job is refused |
| Profile set in the app on or below a rule file's folder | The goal changes; the jobs do not stop |
| Goal lowered to a Profile that is "never due" | Marked as lower |
| Obelisk is stopped between jobs | Nothing is credited that was not verified; the rest is planned again |

## 10. Rulings and questions

**Ruled by the owner on 2026-12-21**

- The point is automating jobs from rules. Leaving files out can come later.
- A rule may lower protection, with its own tick.
- A run may go on with the last approved rules while a changed rule file waits.
- The file is a visible `obelisk-rules.txt`.
- It comes after M3.

**Still open**

1. **May approved jobs later run without asking each time?** This draft asks for every run.
   Suggested: yes, as the step after version 1, within the limits in section 8.
2. **Which drives may planned jobs use:** picked for each archive, or one list for all? Suggested:
   for each archive, so client work and family photos can go to different drives.

## 11. Size

Large. Five small PRs, each useful alone: read and check the format; catalog records and the scan;
review and approve; the planner, showing jobs only; approve and run the jobs, with the handbook
page. The planner that only shows jobs comes before anything can run, so its choices can be
checked on real data first.
