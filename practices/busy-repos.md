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

## What still conflicts

Changes that really overlap still conflict, as they should:

- two PRs editing the same contract's text, or the same protected file
- two PRs adding entries that sort next to each other at the end of an
  `integrity.json` category (the previous last entry gains a trailing comma)
- two PRs adding contracts whose registry rows are adjacent

To resolve an `integrity.json` conflict, take either side and finish the
merge or rebase. Then run `rebar verify`: the side you dropped leaves entries
that no longer match (`MODIFIED`) or name deleted files (`Missing … deleted by
an earlier commit`), and verify prints the commands that fix them:
`rebar commit -m "…" <paths>` re-signs named files whose committed content
changed, and `rebar commit --prune-missing -m "…"` drops the entries of
renamed or superseded files. Both go through the pre-commit checks and
ratchets and list each path in the commit message. A contract or test the
merge deleted outright keeps counting toward the floors; verify says so, and
dropping its entry takes `--allow-floor-drop`, which names the lowered floors
in the commit message. Don't hand-merge hashes. The same applies
after a squash merge, or any commit made with plain `git commit`; see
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
   a local `merge.ours.driver` setting to do anything, and it never applies
   to PR merges on GitHub.

Regression test: `scripts/tests/merge-friendly.test.sh`, and
`TestBranchesTouchingDifferentFilesMergeCleanly` in `cli/internal/integrity`.
