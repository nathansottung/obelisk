# Call brief: the December 2026 audit

Obelisk does what it was built to do: every package it made in this audit, public, private or spread across several media, came back byte for byte using only the three stock tools and the instructions it writes beside the data. The full test suite passes on both catalog engines, every open pull request passes its tests apart from one missing build tag, and nothing the audit found means data already written is unreadable. The problems are in what Obelisk believes and tells you about a copy, in how keys and releases are protected, and in how changes get into the main branch, and each one has a small, clear fix.

What follows is fourteen issues, the most serious first. For each: what it is, why it matters, the choices, and a recommendation. Then a short list of decisions that only need a yes or a no.

## 1. "Verified" can mean the computer remembered the bytes, not that the drive kept them

When Obelisk writes a package, it reads it back and checks the hash before it calls the copy verified. The trouble is that it reads back through the same open file, right after asking the system to flush it. On Windows and Linux that read very often comes from memory, not from the drive. A drive that quietly drops writes, or a fake-capacity memory stick, could be credited as a verified copy.

Why it matters: this is the exact failure Obelisk exists to prevent. Your own ledger already says a copy is verified only by bytes read from the medium.

The choices: one, reopen the file with the system cache turned off and keep calling it verified at write time. Two, call the write-time check what it is, "written and read back", and only credit "verified" after a later read from the medium. Three, both.

Recommendation: both, in that order. First change what is credited, which is a small change with no new risk. Then add the cache-free read, so a fresh copy can be verified straight away again.

## 2. A copy the catalog records can vanish after a power cut

The catalog saves its record of a new copy carefully. But the very last step of writing a file, giving it its final name, is not made permanent on Linux before the catalog records it, and Windows has no equivalent step at all. If the power goes or the drive is pulled at the wrong moment, the catalog can claim a copy that is not on the drive.

Why it matters: the catalog would count that missing copy toward your two required copies, so you would believe you are safe when you are not.

The choices: make the rename permanent before the catalog commit, using the right call on each system; or accept it and rely on later verification to catch it.

Recommendation: make it permanent. It is a few lines, and it pairs naturally with the first fix. The real-drive pull test belongs on the deferred list for the exFAT and USB drills.

## 3. On the main branch, encrypted packages use keys nobody has written down

Your rule is that a key is ready only when it sits in both keystores and has been proven from an offline copy. On the main branch today, each encrypted build makes a brand-new key and uses it at once. Pull request forty-five fixes most of this, but it is waiting on two decisions from you.

Why it matters: if the keystore drives are lost, every package made since is unreadable, forever.

The first decision is how many proven offline copies make a key ready. The pull request asks for one. Your November ruling asks for several. My recommendation is two proven copies, on different media, before the first encrypted write, and one for any later key.

The second decision is one shared key for everything, or a key per package. Main makes a key per package; the pull request moves to one shared key. A key per package makes proving keys impractical, because nobody types back a hundred keys. One shared key means a leaked key exposes everything made with it, and it rules out ever erasing a single package by destroying its key. My recommendation is one shared key by default, with the pull request's "separate key" option kept for packages that may need to be handed over or erased later, and the trade-off stated plainly in the handbook.

Two smaller points on the same pull request. It adds a button that shows the passphrase again, and its proof step accepts text pasted straight back from that screen, so a paste counts as proof of a copy that may not exist. I recommend the proof be typed with the reveal screen closed. And it adds new key fields without raising the catalog's version number, so an older build could quietly drop the proofs. I recommend raising the version.

Until this lands, real data should not be encrypted with the beta builds.

## 4. Two file names that differ only in capital letters break a Windows restore

Your NAS can hold a file and the same name in lower case, side by side. Obelisk will happily pack both into one package. On Windows, the in-app restore stops halfway, and a hand restore with the Windows tar can overwrite one file with the other. The same goes for names Windows reserves, like "CON".

Why it matters: a hand restore that silently loses a file is the worst kind of failure, because nobody notices.

The choices: refuse to build such a package and name the clashing pair; build it and warn in the instructions; or split the pair into separate packages.

Recommendation: refuse, name the pair, and offer to split them. Obelisk already has this check for mirrors; it just is not used for packages.

## 5. Releases are not signed, and the two public downloads predate the safety work

There is a checksum file beside each release, but it sits next to the files it covers, so anyone who can swap a file can swap the checksum. Your ruling says releases are signed by the build workflow, with no personal key. The workflow does not sign today. And the two pre-releases still on the download page, from August and September, predate all the November safety fixes.

Why it matters: the archive escrow copies Obelisk itself onto your media for the future. An unsigned copy there cannot be tied to you.

The choices for signing: keyless signatures from the build system, called attestations, which need no key held by a person; or a traditional signing key, which your ruling rules out. Windows code signing is a separate question with a yearly cost.

Recommendation: attestations now, with a short "check your download" section in the readme. For the old releases, add a one-line note that they are superseded and unsigned. I would not delete them; that removes history.

## 6. Agents are told to merge, and the main branch requires no review

The project instructions on main still say "when the checks pass, merge". Your vision says agents never merge. The repository's protection requires zero approving reviews. Twenty-six pull requests are open, and none has a review or a comment.

Why it matters: one unreviewed merge could carry a wrong ruling or a feature that touches source data straight into main. Pull request sixty-four, for example, contains a flow that would delete source files.

Recommendation: remove the merge instruction from the agent files, and turn on "require one approving review" for the main branch yourself. That turns a written rule into one the repository enforces.

## 7. The Docker image runs as root on an old base, pulled by "latest"

The container runs as the administrator account inside, on a base system that went out of support in April, carrying older versions of the encryption and repair tools. The example setup pulls the "latest" tag, which is probably frozen at the September pre-release, before the sign-in and delete-gate fixes. To be fair, the example does mount your sources read-only, but the app never checks that.

Why it matters: anyone running Obelisk on a NAS today is running the oldest, least protected version as root.

Recommendation: a supported base pinned exactly, a non-root user, a pinned version tag in the example, and a health check that actually checks the catalog and the three tools. Docker is not installed on this laptop, so the image itself is on the deferred list.

## 8. A passphrase can be served in a way the browser may keep on disk

On main, the key's QR code is served on a plain page request, without the header that tells the browser not to cache it. The page that creates a key also returns the passphrase in its reply. Your rule is no secret ever in a reply or a web address.

The choices: allow exactly one display at creation, in a reply marked "do not store", and never on a plain page request; or only ever show the passphrase inside a printed key card made in the page.

Recommendation: the first, written into the rule so later work has a clear test. Pull request forty-five removes the QR route; until it lands, add the "do not store" header.

## 9. The catalog knows everything that private media hide

When you choose private media, file names are hidden on the drive itself. But the catalog still holds every name and path, every drive serial, your drive notes and where each drive's key is kept, and it is not encrypted. On Linux and Mac its files are readable by any account on the machine. Its backups and exports carry the same. The small summary file written onto mirrored and sealed drives also carries your drive notes in plain text.

Why it matters: "once private, always private" is one of your rules. A stolen catalog, or a stolen NAS share, reveals what the media were made to hide.

The choices: make the catalog files owner-only now; encrypt the copies that leave the data folder; or encrypt the catalog itself, which costs speed and breaks "open it with any tool".

Recommendation: owner-only files now, encrypted copies before the "full catalog on every synced drive" plan ships, and a plain warning on the private media setting that the catalog still holds the names. Write only identity fields onto the drives, not your notes.

## 10. Nothing can ever be erased

Keystores only ever add keys. Removing an archive keeps every package and first writes a fresh plain list of every path. That is the right default for an archive. But if a client ever asks you, under European privacy law, to erase their photographs, there is no way to do it, and on write-once discs and tape the data cannot be removed anyway.

The one technique that could work is destroying a package's key, so its data becomes unreadable everywhere. That only works with a key per package, it needs every copy of the key destroyed, including printed cards and password manager entries, and the names would still sit in the catalog and on non-private media.

Recommendation: rule now that archives are permanent and not meant for erasure, and say so in the handbook. Keep the separate-key option alive so an "erasable archive" can be offered later. Add a simple record for media you dispose of, with a date and a method. Obelisk itself should still never wipe anything.

## 11. The activity log cannot be used as evidence

There is an activity log, but no screen shows it in full, it records no user, it has no protection against editing, and it does not record when a key's passphrase is shown. Sessions last a fixed twenty-four hours with no sign-out button.

Why it matters: if you ever need to show a client or an auditor what happened to their files, you cannot.

Recommendation: an export of the log with a simple tamper-evident chain, entries for key reveals, exports, restores and sign-ins, a sign-out button, and an idle time-out when Obelisk is reachable from another machine. None of this blocks the beta.

## 12. Two places where restore depends on more than the three stock tools

On Windows, the built-in tar can refuse names outside the Western alphabet. The instructions point to 7-Zip; version 26.06 was tested in this audit and restored every name correctly. And a spanned package's repair data sits on one medium only, so if that one is lost, a damaged span cannot be repaired.

The choices for names: accept 7-Zip as part of the Windows restore path; refuse non-Western names; or keep a rename map in the package.

Recommendation: accept 7-Zip, name the tested version, and say so in the doctrine. For spans, put a second copy of the repair data on the last data medium when it fits, and say in the instructions which media carry it.

## 13. The test that proved scale, and what to promise

Your ledger says prove three million files for the beta. Your November ruling says the beta publishes a measured limit, and three million waits for version one. The build system proves one million on every change. This audit measured the catalog itself: about four hundred and fifty megabytes per million files in the database, with short paths; your longer real paths will make it larger. Several of the scope documents still treat three million as a beta gate.

Recommendation: the November ruling stands. Correct the ledger, and measure on your own NAS, read-only, to set the beta number.

## 14. Your whole-machine backup idea

You asked about backing up a whole computer for a move to a new one, on Windows, Mac and Linux. Obelisk cannot image the disk it is running on, so a separate imaging tool would have to make the image, and Obelisk would archive that image as an ordinary package. That package still restores by hand to the image file, but turning the image back into a working computer needs the imaging tool, which is outside your stock-tools rule.

The choices: a file-level "moving to a new computer" handoff, which fits the doctrine fully and could come any time; archiving images made by other tools after version one; or leaving whole-machine backup to the operating system and saying so.

Recommendation: the file-level handoff first, and images after version one, but only if you rule that "restores by hand to the image file" is good enough. Imaging the running disk stays out of Obelisk.

## Quick decisions

These need only a yes or a no.

First, close pull request sixty-four and re-file it as a proposal. It records two things as confirmed by you on December tenth that you have not confirmed, includes a project that is not Obelisk, and contains a flow that deletes source files. Do you confirm those two items, a full catalog on each synced drive and reconcile on reconnect? And will Obelisk ever remove a source file? I recommend never, for version one.

Second, the post-quantum rule as written: keep data encrypted with the strong symmetric cipher it already uses, and any public-key feature must be post-quantum or not ship. I recommend yes. Today's packages already use the safe part.

Third, the ransomware tripwire: advisory only, or able to pause jobs? I recommend an optional pause, with advisory as the default, as your wish list says.

Fourth, a support bundle before the beta, with every path, name and serial replaced by a stable code. I recommend yes; beta testers will need it on the first bug.

Fifth, mark the two old pre-releases as superseded. I recommend yes.

Sixth, the one-disk keystore rule stays as it is, with no override. I recommend yes, and that first-run setup says a second device is needed before encryption is chosen.

## What was not tested

This laptop has one internal disk, no external drive, no disc or tape drive, no Docker, and no Linux or Mac machine. So the real-drive drills, exFAT and NTFS USB, the Blu-ray pilot, the tape drill, a pulled drive, a stranger restoring from the printed card, and the Docker image, are all on the deferred list, each with the command or steps to run it. A skipped test is not a passed test.

## About the second opinion

The second opinion did not come from the other tool, which was not connected in this session. It came from a fresh Claude helper that had not seen the work. It found real mistakes, including six features I had marked as working that should have been marked partly working, several hazards I had missed, and three pull request recommendations that needed changing. Every point it raised is recorded with my response. That is useful, but it is not the independent review by the other tool that your vision asks for.
