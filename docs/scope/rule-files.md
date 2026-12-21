# Scope: rule files in source folders

Status: draft for the owner. Nothing here is built. Based on main at `1a01c57`. Code
references are to that commit.

## 1. What it does

You put a small text file in a source folder. It says how well that folder and everything
below it should be protected. Obelisk finds the file when it scans, shows what it would
change, and does nothing until you approve it.

A rule file is another way to **assign a Profile to a folder**. It adds no second policy
system: Profiles stay the only thing that decides a file's protection status.

Three things stay as they are:

- Obelisk only reads sources. It never writes, changes or removes a rule file.
- Obelisk never starts a backup because of a rule file.
- What goes on the media is unchanged, so a restore by hand with `par2`, `gpg` and `tar` is too.

## 2. How Profiles work today

| Today | Where | What it means for rule files |
|---|---|---|
| A Profile holds copies, kinds of media, offsite copies, allowed kinds and months until a verify is due | `profiles.go`, `Profile` | These are the only things a rule file can set |
| An assignment ties a Profile to an archive, or to a folder path in it | `profiles.go`, `Assignment` | An approved rule file becomes one assignment |
| The closest assignment above a file wins, whole. Nothing is merged | `store.go`, `resolveProfileLocked` | Rule files inherit the same way |
| Profile names can repeat; IDs cannot | `store.go`, `AddProfile` | A name that fits two Profiles is refused |
| Built-in Profiles cannot be edited. One in use cannot be deleted | `store.go`, `UpdateProfile`, `DeleteProfile` | Holds for rule files with no new work |
| Offsite belongs to the volume's location, not the Profile | `store.go`, `volumeOffsite` | A rule can ask for offsite copies. It cannot say a drive is offsite |
| Build checks and par2 percentage belong to the archive | `integrity.go`, `Integrity` | A rule file cannot set them |
| A scan records every file. There is no way to leave files out | `pipeline.go`, `ScanFolder` | Leaving files out is not in version 1 (section 8) |
| Nothing runs on a schedule | [ROADMAP.md](../ROADMAP.md), "Rolling re-checks" | A rule file cannot start or time a run |

## 3. Format

**Name:** `obelisk-rules.txt`. It is visible, opens in any text editor, and has one fixed name.
A name in other letter case also counts. Two such files in one folder are an error.

**Contents:** plain UTF-8 text, one `name = value` per line. Lines that start with `#` are
comments. Windows and Unix line ends both work. This needs no new dependency, which YAML or
TOML would.

Pointing at a Profile that exists:

```text
# Client work: keep it safe for good.
obelisk-rules = 1
profile = 3-2-1-standard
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
| `profile` | This, or the numbers | A Profile's ID, or its exact name if only one has it | `Assignment.ProfileID` |
| `copies` | With numbers | 1 to 9 | `RequiredCopies` |
| `media-kinds` | No, default 1 | 1 to `copies` | `RequiredDistinctMediaKinds` |
| `offsite-copies` | No, default 0 | 0 to `copies` | `RequiredOffsiteCopies` |
| `allowed-media` | No, default any | hard drive, SSD, flash drive, tape, optical, other | `MediaKindsAllowed` |
| `verify-every-months` | No, default 12 | 1 to 120 | `VerifyDueMonths` |

**Numbers and Profiles.** When the numbers equal those of an existing Profile, that one is
used. Otherwise approval makes a custom Profile named after the folder, for example
"Rules: Weddings 2026". Editing the file later makes a new Profile for that folder instead of
changing one that other folders may share. The old one stays until you delete it.

**Strict reading.** An unknown line, a repeated line, a number out of range, `profile` together
with numbers, or a newer format version makes the whole file an error. The message names the
line and what is wrong. Obelisk never uses half a file and never guesses, because a mistyped
`copeis = 3` that is skipped would leave a folder with less protection than you think.

## 4. Inheritance

1. A rule file covers its own folder and everything below it.
2. The closest rule wins, **whole**. A lower file replaces the one above it; lines are not
   combined. To change one number, write all of them.
3. Rule files and assignments made in the app are one set. The closest wins, whichever way it
   was made.
4. If both exist for the **same** folder, approval shows the two side by side and asks which to
   keep. Nothing is picked for you.
5. With no rule file above it, a folder uses the archive's Profile, as today.
6. Obelisk does not look above the source folder you added. It lists nothing it finds there.
7. The same folder in two archives is approved once for each.

Example, for one archive on 3-2-1 Standard:

| Folder | Its own rule | Protection it gets | From |
|---|---|---|---|
| `Photos` | none | 3 copies, 2 kinds, 1 offsite | The archive |
| `Photos/Clients` | `profile = pre-deletion-hold` | 4 copies, 2 kinds, 1 offsite | Its rule file |
| `Photos/Clients/Smith` | none | 4 copies, 2 kinds, 1 offsite | `Clients` |
| `Photos/Clients/Proofs` | `copies = 1` | 1 copy, any kind, none offsite | Its rule file. Lower than above, so it needs its own tick |

## 5. Approve before run

Approving a rule and running a backup are two separate decisions.

**Find.** A scan reads each rule file it passes and records its path, SHA-256, contents and any
error as **Waiting**. Protection does not change. The scan result says "2 rule files are waiting
for you", with a link.

**Review.** The page lists each file with:

- the folder, and the file's text exactly as read;
- the Profile now, and the Profile it would get, in numbers;
- how many files and how much data it covers;
- how many files would change status, for example "1,204 files go from COMPLETE to PARTIAL";
- a marked warning when it **lowers** protection in any way: fewer copies, kinds or offsite
  copies, more kinds of media allowed, or a longer time between verifies.

**Approve.** You approve files one by one or the ones you tick. A rule that lowers protection is
never included in "tick all". Approval covers exactly what was on screen: the server keeps a
digest of the file hashes, the Profiles and the assignments they replace, reads the files again,
and refuses if anything differs. The delete gate (`destructive.go`) already works this way. All
the assignments are saved together or not at all, and the log records who gave each rule (the
file's path and hash), the old Profile and the new one. You can also **Reject**; the same
contents do not ask again.

**Run.** Backing up stays the action it is today: **Back up changes** shows the files, size and
free space (`BackupDeltaPreview`), and you choose the drive and start it. Before it starts,
Obelisk reads the rule files in scope again.

| What it finds | What happens |
|---|---|
| All as approved | The preview says which rules apply, and you can start |
| A new or changed file | It stops and offers **Review the rules** or **Run with the rules approved on (date)** |
| A file with an error, unreadable or gone | The same two choices. The approved rule stays in force |

**An edited, broken or deleted rule file never changes protection by itself.** The last approved
rule holds until you approve the change. This also means a bad file cannot stop you from backing
up. Removing a rule for good is an approval too, and shows the Profile the folder falls back to.

If the Profile a rule points at is edited in the app, status follows the Profile at once, as it
does for any assignment today. The rule's row then says "The Profile changed after you approved
this", with both sets of numbers.

## 6. Safety limits

Anyone who can write to a source folder can write a rule file. A client's folder, a download or
a restored drive can bring one along. So a rule file is a **request**, never an instruction.

**A rule file can never:**

- delete, move, rename or overwrite anything, or say that a source is safe to delete;
- name a drive, path, network address or command;
- start, schedule or stop a run;
- turn off or weaken a check, par2, encryption or private media;
- name a key or keystore, or hold a passphrase;
- mark a drive offsite, or count a copy that is not verified;
- approve itself or another rule file.

**Reading limits:**

- Only an ordinary file inside the source folder. Links and junctions are not followed.
- At most 16 KB, and 1,000 rule files for each source. More than that is reported, never cut short.
- The text is shown as plain text. Control characters are an error.
- A rule file that could not be read is a scan problem, listed like any other. It is never taken
  as "no rule".

**What approval is tied to:** the archive, the folder's path and the file's exact contents. A
copied or moved folder asks again. So does a new catalog. Approvals are kept in the catalog and
come back with it. Rule files on adopted drives and in restored folders are ignored unless you
add that folder as a source.

**Rule files are backed up like any other file.** Their contents are readable wherever the
folder is, so do not put anything private in the comments.

## 7. What it would touch

- **Catalog:** a new record for each rule file (archive, folder, path, SHA-256, contents, error,
  state, approved when, assignment made), and an optional link from an assignment to it. This is
  a schema change on both engines, with a new frozen fixture made by the old code.
- **Old versions:** an older Obelisk must not open the new catalog and drop the link. Follow the
  existing newer-schema rule: it opens read-only.
- **Code:** a new `rulefiles.go` for reading and checking; `ScanFolder` to find them;
  `SetAssignment` needs a form that saves several at once; `BackupChanges` to read them again.
- **UI:** a review page under the archive's protection page, and a "from a rule file" mark
  beside inherited and explicit. No new status colors.
- **Making one:** a button that shows the text for a folder's current Profile, to copy or
  download. You save it in the folder yourself, because Obelisk does not write to sources.

## 8. Not in version 1

- **Leaving files out.** The most likely request, and the one that can lose data: a file left out
  must be listed as "left out by a rule", counted in every total and never shown as protected.
  Every screen that counts files would have to change. It needs its own scope.
- **Choosing where copies go.** A rule file could later suggest a location by name. The person
  still picks the drive.
- **Requiring encryption.** Fits the design, since it can only make things stricter. It waits for
  M5 Encryption.
- **Combining lines from several rule files.**
- **Automatic runs.** They need a scheduler, and a ruling that a run may start with nobody there.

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
| Run with a changed rule file | Stops with the two choices |

## 10. Questions for the owner

1. **May a rule file lower protection?** Suggested: yes, with its own tick. The other choice is
   raise-only, which is safer but cannot say "these proofs need one copy".
2. **Name:** `obelisk-rules.txt`, or a hidden `.obelisk`? Suggested: the visible one, so nobody
   copies a folder without knowing it is there.
3. **When a rule file is waiting, may a run go on with the last approved rules?** Suggested: yes.
   Blocking it would let a bad file stop a backup.
4. **Is leaving files out the main reason you want this?** If so, its scope should come first,
   since version 1 would not meet the need.
5. **Which milestone?** Suggested: after M3 Dogfood. It relies on every screen reading one copy
   record (M2), and tape and encryption do not wait for it.

## 11. Size

Medium. Four small PRs: read and check the format; catalog records and the scan; review and
approve; the check before a run, with the handbook page. The first can be built and tested with
no change to the catalog.
