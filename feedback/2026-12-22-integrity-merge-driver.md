# integrity.json still conflicts when two branches re-sign the same file

**Source:** a downstream repo and a monorepo consumer (rebar v4.0.2), 2026-12-22
**Type:** bug + feature
**Status:** SHELVED 2026-12-22 by maintainer decision. Superseded by
[2026-12-22-merge-friendly-manifest-and-sync.md](2026-12-22-merge-friendly-manifest-and-sync.md).
The implementation is kept, unmerged, on branch `feat/integrity-merge-driver`
as the shelved alternative. Disposition Q3 of
[2026-11-14-busy-repo-merge-conflicts.md](2026-11-14-busy-repo-merge-conflicts.md)
("Skip. No local merge driver") **stands**.

> **Why shelved** (maintainer, 2026-12-22): a merge driver has to be
> installed in every clone (git config isn't versioned), and forge merge
> buttons (GitHub, GitLab) never run it. The superseding proposal removes the
> need: the registry is no longer protected or committed, the manifest is
> one line per entry so plain git merges it, and `rebar sync` settles the
> real overlaps. The analysis below is kept as the record of the option.

## Evidence

**Field report [R].** In both consumer repos `.rebar/integrity.json`
conflicts on nearly every merge or rebase between branches that both touched
protected files. A contract change almost always also touches shared
protected files (`architecture/CONTRACT-REGISTRY.md`, a contracts README), so
both branches rewrite the same entries: new `sha256`, `role_hmac` and
`modified_at`. The protected files themselves merge cleanly. The workaround
in use:

```bash
git checkout --ours .rebar/integrity.json
rebar run compute-registry
git add -A
rebar commit -m "Merge ..."   # re-signs the staged entries
rebar verify
```

**Reproduced [M]** with the installed v4.0.2 against a throwaway repo:
contracts A and B plus a shared registry-style contract. Branch `fa` edits A
and the top of the shared file, `fb` edits B and the bottom, and each commits
with `rebar commit`:

```
$ git merge --no-edit fb
Auto-merging .rebar/integrity.json
CONFLICT (content): Merge conflict in .rebar/integrity.json
Auto-merging architecture/CONTRACT-REG.1.0.md
Automatic merge failed; fix conflicts and then commit the result.
```

The shared file merged and the manifest did not. With this branch's binary
and the driver installed, the same script prints `Merge made by the 'ort'
strategy.`, and `rebar verify` names the shared file as the only entry to
re-sign (scratch script: the fixture in
`scripts/tests/integrity-merge-driver.test.sh`).

**Why the 2026-11-14 fix doesn't cover it [V].** That fix made the manifest
header stable and derived the ratchet floors from the entries, so branches
that touch *different* protected files merge cleanly
(`TestBranchesTouchingDifferentFilesMergeCleanly`). Its Q3 declined a driver
because "with the header stable the remaining conflicts are real overlaps."
The case here is an overlap in the manifest but not in the files: both
branches edit the shared file in places that merge, and both re-sign it.
Each side's entry is wrong for the merged file anyway, so the conflict asks
the person to choose between two wrong answers. Git can't merge the entry by
lines either: `sha256` and `role_hmac` are hashes, not text.

## How signing works today [V]

- `sha256`: SHA-256 of the file (`integrity.HashFile`).
- `role_hmac`: `HMAC-SHA256(HMAC-SHA256(salt, "role:<role>"), sha256)`, keyed
  by `.rebar/salt`. The salt is 32 random bytes from `rebar init`,
  **gitignored, one per clone**. A teammate's `role_hmac` never matches your
  salt, and `Verify` checks the HMAC only to word the detail of a hash
  mismatch ("MODIFIED outside rebar CLI"). The tamper signal that actually
  carries across clones is `sha256` compared with the file on disk.
- `modified_at` is the time of signing.
- `rebar commit` signs the staged protected files, plus named unchanged files
  whose content matches HEAD (the v4.0.2 refresh). `rebar verify` compares
  every entry with the disk and flags MODIFIED, Missing and Untracked files
  and ratchet violations. `--strict` exits 1 on anything but Untracked.
  `rebar push` refuses when the result isn't Clean.
- Ed25519 `signatures` (opt-in) sign `sha256` with the role and repo ID.

So a correct merged entry needs the merged file's hash, which only exists
once the merge is done.

## Options

**(a) A per-entry git merge driver.** Add `.gitattributes`
`.rebar/integrity.json merge=rebar-integrity`, and set
`merge.rebar-integrity.driver = rebar merge-integrity %O %A %B %P` in each
clone. The driver does a three-way merge per entry, compared by `sha256`.
*Pro:* fixes the reported case locally, for merges, rebases, cherry-picks
and `merge --squash`. Signs nothing. *Con:* git config isn't versioned, so
each clone has to install it. Forge merge buttons ignore it.

**(b) Drop the volatile fields** (`modified_at`, or `role_hmac`). This
shrinks the hunks but doesn't fix the case: `sha256` still differs on both
sides for the shared file. It also changes the schema every adopter parses.
*Rejected as the fix.* It's worth a look later as a cleanup:
`modified_at` isn't read by any check.

**(c) Per-file manifest shards** (`.rebar/integrity/<path>.json`).
Different files already merge cleanly today, and the same file still
conflicts, now in a shard. This option needs a migration, a new on-disk
layout and twice the files. *Rejected.*

**(d) `merge=ours` plus a mandatory re-sign.** This drops every entry that
only the other side changed or added. Their files then show as MODIFIED
(more to re-sign, which blesses more content) or as **Untracked**, and
Untracked doesn't fail `verify --strict` or `push`. It also needs a
configured driver to do anything (`merge.ours.driver`; see 2026-11-14), and
forges ignore it. *Rejected:* strictly worse than (a), which is "ours" with
per-entry precision.

**Chosen: (a).** It's also the only option that removes the conflict without
changing what's signed or how it's verified.

## Design (as implemented)

### Merge rules (`integrity.MergeManifests`)

Per entry (category + path), with O, A and B as the base, ours and theirs.
Entries are compared by `sha256`. `role_hmac` and `modified_at` differ
between clones for the same content (per-clone salt), so they aren't a
conflict.

| Case | Result |
|------|--------|
| A and B record the same content | A |
| only B changed it (A = O) | B |
| only A changed it (B = O) | A |
| both changed it, differently | **A, listed for re-sign** |
| deleted on one side, unchanged on the other | deleted |
| deleted on one side, changed on the other | the changed entry (fail-closed: a stale entry is reported, a missing one is only Untracked) |
| added on one side | kept |
| added on both, different content | **A, listed for re-sign** |
| header field | theirs if only theirs changed it, else ours |
| legacy `ratchets` | union, each at the higher `min` (stricter) |

**What the driver cannot do, by design:** re-sign. Git calls a merge driver
while the merge is still in memory (merge-ort), before the merged protected
files are written to the working tree, so their hashes are unknown. Even if
they were known, signing in the driver would bless an auto-merge nobody
reviewed. The driver prints the entries that need re-signing to stderr (git
shows it during the merge) and exits 0. The re-sign happens later, in the
existing v4.0.2 flow:

- **Merge commit made by git (the default):** `rebar verify` reports the
  shared file as MODIFIED, notes that it matches HEAD, and prints
  `rebar commit -m "chore(rebar): refresh integrity entries" <path>`.
- **`git merge --no-commit`, then `rebar commit -m "Merge …"`:** the merge
  commit is fully signed in one step. The shared file is staged, so it's
  re-signed. A change in `rebar commit` (below) keeps the entries the driver
  took from the side that changed the file.
- **Rebase:** the driver runs for each replayed commit. The rebase finishes,
  and verify and the re-sign happen once at the end. In a rebase "ours" is
  the upstream, so the upstream entry is the one kept for re-sign.

### Security argument

1. **The driver never creates an entry.** Every entry in the result is copied
   whole from O, A or B (`TestMergeManifestsNeverSynthesizesEntries`), so it
   can't produce a hash for content that no side signed.
2. **Verify is unchanged.** It still compares each entry with the file on
   disk. A protected file edited with plain git on a branch keeps its old
   entry, and after a driver merge it fails `verify --strict` (test T6). An
   edit made during the merge fails too, and verify doesn't offer to re-sign
   it because it doesn't match HEAD (T7).
3. **The driver can't remove an entry for a file whose content changed.** A
   delete only wins against an unchanged entry, which is the same result as
   a line merge.
4. **Missing driver means the old behaviour.** If the attribute is set but
   the config isn't, git line-merges and conflicts as before (T8, [M]). A
   clone without the driver is noisier, not weaker. (Caveat [M]: if
   `merge.rebar-integrity.name` is set without `.driver`, git aborts with
   "custom merge driver rebar-integrity lacks command line". `install`
   always sets both.)
5. **Bad input means a conflict.** If any side isn't valid JSON, the driver
   falls back to `git merge-file` conflict markers and exits non-zero (T9).
6. **The re-sign step is a human act, as it is today.** `rebar commit`
   re-signs what's staged or named, and the person reviews the merge. The
   driver adds no new way to bless content. It shrinks the set to the files
   both sides changed.

`.gitattributes` itself is unprotected. Someone who removes the line only
brings the conflicts back.

### Installation (git config isn't versioned)

- **`rebar merge-driver install`** (new). It adds the `.gitattributes` line,
  rewriting `merge=ours` or any other `merge` attribute on the manifest's
  line, and sets `merge.rebar-integrity.{name,driver}` with `git config
  --local`. The driver path is this binary, through `~/.rebar/current` when
  that's the active install, so upgrades carry over. It's idempotent, and
  it never touches the manifest.
- **`rebar merge-driver status`**: reports both halves.
- **`rebar init`** runs the install when the directory is a git repo.
- **`rebar status`** prints a `Merge:` line when this clone lacks the driver.
  **`rebar verify`** prints a stderr note when `.gitattributes` asks for the
  driver and this clone hasn't configured it. Both are advisory, per working
  agreement 05.
- **Not** `rebar init --merge-driver`. On an initialized repo `rebar init`
  re-hashes and re-signs **every** protected file on disk ([V] `runInit`).
  Telling adopters to run it in an existing clone would bless any
  uncommitted edits. A dedicated command avoids that. (That `init` hazard
  predates this change; see Q4.)
- **CI:** nothing to do. CI checks out a commit and verifies it. Server-side
  merge refs (GitHub `refs/pull/N/merge`, GitLab merged-results pipelines)
  never run local drivers, and a merge with conflicts gets no merge ref at
  all.
- **Forge merge buttons** ignore drivers, as the 2026-11-14 doc says. The
  flow that works: rebase or merge the target branch locally (the driver
  runs there), re-sign, push. The MR is then conflict-free.

### Side change in `rebar commit`

A staged protected file whose entry already records its content (same
`sha256`, role and assertion count, and the same HMAC when this clone has a
salt) keeps its entry instead of being re-stamped. Without this, committing
a merge would rewrite `modified_at` and `role_hmac` on every file theirs
changed, and recreate the churn that the next merge conflicts on. The v4.0.2
refresh path already had this check, and the two now share
`sameSignature`. Pinned by T4 (a mutation that disables it fails T4 [M]).

## Interaction with "N untracked protected file(s)"

The driver doesn't cause Untracked files, and it can't fix the existing ones:
an Untracked file was never given an entry on any side. Two likely sources:

1. **[V]** Files committed with plain `git commit`. `rebar commit` adds
   entries only for staged or named protected files.
2. **[U]** The current workaround, used in a *rebase*. `git checkout --ours`
   (the upstream) plus `rebase --continue` drops the entries that the
   replayed commit *added*. In a merge, the follow-up `rebar commit` re-adds
   them because they're staged. In a rebase nothing does. The driver keeps
   entries added on either side, so this source stops.

Untracked files don't fail `verify --strict` or `rebar push` today. That's
weaker than the MODIFIED path: a protected file that has never been signed
can be edited freely. To clear it, run the command `rebar verify` prints:
`rebar commit -m "chore(rebar): track protected files" <paths>`. Whether
Untracked should fail `--strict` is Q3.

## Deliverables (this branch)

| File | What |
|------|------|
| `cli/internal/integrity/merge.go` (+test) | `MergeManifests`, `ReadManifestFile` |
| `cli/internal/integrity/manifest.go` | `Manifest.WriteFile` (Save uses it) |
| `cli/cmd/merge_driver.go` | `rebar merge-integrity` (hidden), `rebar merge-driver install|status` |
| `cli/cmd/init.go`, `status.go`, `verify.go`, `root.go` | install on init; advisory notices |
| `cli/cmd/commit.go` | keep already-current entries of staged files |
| `scripts/tests/integrity-merge-driver.test.sh` | T1–T10 end to end, including the negative tests |
| `practices/busy-repos.md`, `TROUBLESHOOTING.md`, `UPGRADING.md`, `docs/REBAR-CLI-INTEGRITY.md`, `CHANGELOG.md` | docs and migration |

## Open questions for maintainer

1. **Reverse 2026-11-14 Q3?** Lean: yes. The forge objection still holds,
   but the pain is in local merges and rebases, which is where these
   adopters resolve conflicts, and the driver is inert where it doesn't
   run.
2. **Should the driver exit non-zero when it lists entries to re-sign?**
   That would force the re-sign into the merge commit, at the cost of a
   "conflict" stop on every such merge and every rebase step, which is the
   symptom being fixed. Lean: no (exit 0, stderr list, and verify catches
   it). That follows working agreement 05.
3. **Should Untracked fail `verify --strict` / `rebar push`?** Lean: yes, as
   a separate change with a minor bump. It isn't needed for this fix.
4. **Should `rebar init` on an initialized repo stop re-signing everything?**
   Today it blesses any edit on disk. Lean: only add missing entries unless
   `--force` is given. Separate change.
5. **Drop `modified_at` from new entries (option b) as a cleanup?** Lean:
   not now. It costs a schema change and nothing reads it.
6. **Version.** New command plus a behaviour change in `rebar commit`, so
   minor: v4.1.0.
