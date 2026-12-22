# Busy Repos — Keeping Generated Files Merge-Friendly

**Read when several PRs are open at once and rebar files conflict on every merge.**

---

## The problem

Rebar commits generated files: `.rebar/integrity.json`,
`architecture/CONTRACT-REGISTRY.md` and `METRICS`. A generated file causes a
merge conflict when every branch rewrites the same line, even if the branches
change unrelated things. In one busy adopter (virtru-analyze, 2026-11), over
30 days `integrity.json` changed in 133 commits, the registry in 84 and
`METRICS` in 52. Most of those diffs were one of these lines:

| File | Line every branch rewrote | Fixed by |
|------|---------------------------|----------|
| `.rebar/integrity.json` | `generated_at` restamped on every `rebar commit` | CLI: the header is written once by `rebar init` |
| `.rebar/integrity.json` | `ratchets` `min`/`current`, raised on every commit that adds a test | CLI: floors are derived from the per-file entries |
| `CONTRACT-REGISTRY.md` | `<!-- Generated: <timestamp> -->` | Script: no timestamp, C collation |
| `CONTRACT-REGISTRY.md` | `Impl Files` count, changed by any PR that adds a `CONTRACT:` header | Default since 3.1: counts are left out (`registry_impl_counts`) |
| `METRICS` | `test_files = 352`, changed by any PR that adds a test | Config: write `test_files >= 352` |

GitHub's merge button and merge queue ignore `.gitattributes` merge drivers,
so `merge=ours` or `merge=union` does not help on PRs. The files have to be
conflict-free by construction.

## What is automatic

With this version of the CLI and scripts, no setup is needed for these:

- **`integrity.json` header is stable.** `rebar commit` and `rebar sign` change
  only the entries of the files they touch. Two branches that touch different
  protected files merge cleanly, including neighboring entries.
- **Ratchet floors are derived.** The floor for `total_assertions` is the sum of
  the recorded per-file `assertion_count`; `contract_count` and
  `test_file_count` are the number of tracked entries. Entries of files that
  are neither on disk nor in HEAD (left by merges that renamed them) don't
  count when a successor is on disk: the same contract ID, or identical
  content (v4.0.2). Floors stored by older
  versions stay as a frozen lower bound and are never raised. The first
  `rebar commit` after upgrading drops their `current` lines once; that edit is
  identical on every branch, so it merges cleanly.
- **The registry is deterministic.** No timestamp, and glob order does not
  depend on the caller's locale, so two machines regenerating the same
  contracts produce identical bytes.

## What to configure

Two derived counts can't merge correctly however they are written. If two PRs
each add an implementing file for the same contract, both change its count from
13 to 14. Git merges the identical change cleanly and main says 14 when the real
count is 15, so main's `compute-registry.sh --check` fails. Since 3.1 these
counts are left out of the committed registry by default (`.rebarrc`
`registry_impl_counts`, default `false`): the registry has no `Impl Files`
column and no Contract Health section. Don't set it to `true` in a busy repo.
Read them on demand:

```bash
rebar run compute-registry --health   # impl counts + zombie/shadow contracts
rebar run check-registry              # orphan contracts, exits 1 on untracked ones
```

For `METRICS`, use floors for counts that most PRs change:

```ini
# METRICS
test_files >= 352       # passes while the real count is at least 352
ci_workflows >= 33
go_modules = 16         # exact: changes rarely, worth a deliberate edit
```

Raise a floor occasionally (for example at release time), not in every PR.

## The manifest and the registry (v4.1)

Rebar v4.0 still conflicted on `integrity.json` whenever two branches re-signed
the same protected file. Every contract change re-signed
`CONTRACT-REGISTRY.md`, so in practice that was nearly every merge. v4.1
removes the cause instead of adding a merge driver (drivers have to be
installed in every clone, and forge merge buttons never run them):

- **The registry is derived, not protected.** It has no manifest entry.
  `compute-registry --check`, run by `rebar verify` and `rebar check`, checks
  it against the contracts. By default it isn't committed either
  (`registry_committed = false`): it's gitignored and generated where it's
  read. Set `registry_committed = true` to keep it browsable on the forge.
- **The manifest is one line per entry** (schema 2.0), sorted by path, with a
  blank line between entries and no timestamps. Plain git, and so the merge
  button, merges most branches that change different files (the lists below).
- **`rebar sync <branch>`** settles what plain git can't. It keeps the entry
  whose hash matches the merged file. It re-signs a file only when git
  cleanly merged two versions that each side had signed, and names it in an
  `Integrity-resigned:` line of the commit. Anything else (an unsigned
  change, a content conflict, a protected file no side signed) is listed for
  a person and not signed.

## What merges, what still conflicts

Measured with plain `git merge`, no driver. These merge:

- two branches changing different protected files, neighbouring entries
  included;
- two branches adding protected files whose entries sort into different gaps;
- a change to a file and an entry added right after it.

These conflict in `integrity.json`:

- two branches changing the same protected file (one line, plus the file's
  own text if the edits overlap);
- two branches adding entries in the same gap (for example, both after the
  last entry, or two new tests that sort next to each other);
- an entry added right before an entry the other branch changed;
- a deletion next to an entry the other branch changed (in some cases,
  depending on which neighbour; plan for it);
- and, if the registry is committed, two branches adding contracts whose
  registry rows are adjacent.

Merge or rebase with `rebar sync <target>` (or `rebar sync <target> --rebase`)
and it settles the manifest. Without it, take either side of
`integrity.json`, finish, then run `rebar verify` and the commands it prints:
`rebar commit -m "…" <paths>` re-signs named files whose committed content
changed, and `rebar commit --prune-missing -m "…"` drops the entries of
renamed or superseded files. A contract or test the merge deleted outright
keeps counting toward the floors; dropping its entry takes
`--allow-floor-drop`. Don't hand-merge hashes. See
[TROUBLESHOOTING.md](../TROUBLESHOOTING.md#-integrity-manifest-rebarintegrityjson).

## Adopting in an existing repo

Upgrade with [UPGRADING.md](../UPGRADING.md): install the new version,
`rebar migrate` your copied scripts, then steps 5, 6 and 9 there cover what
matters for a busy repo. In short:

1. Land the whole upgrade (migrate, registry, `.rebarrc`, METRICS, manifest)
   in one PR, merged while few others are open: it regenerates the registry
   and rewrites `METRICS`, `.rebarrc` and `integrity.json`, so every open
   branch rebases onto it once.
2. Regenerate the registry (`rebar run compute-registry`) in that same PR, so
   the purpose-style change and the dropped counts column (both 3.1
   defaults) cost one regeneration, not two.
3. Turn churning `METRICS` lines into `>=` floors.
4. Commit with the 3.1 CLI (`rebar commit`): it keeps the manifest header
   stable and drops the old ratchet `current` lines once. Pin that version in
   CI ([SETUP.md § Run rebar in CI](../SETUP.md#run-rebar-in-ci)) so no
   older CLI rewrites them again.
5. Remove `.rebar/integrity.json merge=ours` from `.gitattributes`. It needs
   a local `merge.ours.driver` setting to do anything, it never applies to
   PR merges on GitHub, and taking our side drops entries the other branch
   added.
6. v4.1: run `rebar migrate-manifest` in that PR (schema 2.0, registry no
   longer committed) and bring other branches up to date with
   `rebar sync <main>`. See UPGRADING.md § Upgrading from v4.0 to v4.1.

Regression tests: `scripts/tests/merge-friendly.test.sh`,
`scripts/tests/merge-friendly-manifest.test.sh`, and in `cli/internal/integrity`
`TestBranchesTouchingDifferentFilesMergeCleanly`,
`TestNeighbouringEntriesMergeSameEntryConflictsOnOneLine` and
`TestResolveSyncClasses`.
