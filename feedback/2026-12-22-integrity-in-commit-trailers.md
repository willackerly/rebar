# Integrity in commit trailers, no manifest (design note, a future major)

**Source:** maintainer decision 2026-12-22, item E of
[2026-12-22-merge-friendly-manifest-and-sync.md](2026-12-22-merge-friendly-manifest-and-sync.md)
**Type:** design note. Research only: **not implemented**, and no code on any
branch.
**Status:** proposed for a future major release. The maintainer first called
it "rebar 5"; on 2026-12-22 the manifest work that would have been 5.0.0
shipped as v4.1.0 instead, so the trailers design isn't tied to a version.

## Idea

Drop `.rebar/integrity.json`. A commit that changes protected files records,
in its own message, what it signed:

```
contract: tighten AUTH token TTL

Rebar-Signed: architecture/CONTRACT-S1-AUTH.2.1.md sha256=3f9a… role=architect
Rebar-Signed: tests/test_auth.py sha256=77c0… role=tester asserts=48
Rebar-Removed: architecture/CONTRACT-S1-AUTH.2.0.md
```

Nothing shared is rewritten, so there's nothing to merge or conflict on. The
signed state of a file is the most recent trailer for it, walking back
through history.

## How verify works

- **Walk.** For each protected file `P` in the tree at `HEAD`, find the
  nearest commit reachable from `HEAD` that touched `P`
  (`git log -1 --format=%H -- P`, or one batched `git log --name-only` pass
  over the history). Then:
  - that commit carries a `Rebar-Signed: P sha256=X` trailer, and `X` equals
    the hash of `P` at `HEAD` (and on disk): clean;
  - it carries no trailer for `P`: the last change to `P` was unsigned, so
    `P` fails;
  - `P` was never touched by a commit with a trailer: untracked.
- **Cost.** One `git log --format=%H%x00%B --name-only` over the history
  since a checkpoint, kept in a local cache keyed by commit (`.git/rebar/`).
  Large repos need the checkpoint (below), not a walk to the root.
- **Checkpoint.** A `Rebar-Baseline:` trailer, written by `rebar init` or by
  a periodic `rebar checkpoint`, lists every protected file's hash, so the
  walk stops at it. The same mechanism migrates a schema 2.0 manifest: the
  checkpoint commit carries the manifest's entries and deletes the file.
- **Ratchets.** The floors (`contract_count`, `test_file_count`,
  `total_assertions`) come from the `asserts=` values and the signed set at
  `HEAD`, as the derived floors do now.

## Merge commits

- **Merge commit (true merge).** "The last commit that touched `P`" isn't
  linear. For `P` unchanged by the merge relative to one parent, follow that
  parent. For `P` whose merged content differs from both parents, the merge
  commit itself must carry `Rebar-Signed: P`. That's what `rebar sync`
  writes, under today's no-bless rule (a class-2 re-sign or a human
  `rebar commit`).
- **Plain `git merge` with no trailer**, where the merged content matches one
  parent's signed content: verify follows that parent and passes. Where it
  matches neither: it fails, the same as today's MODIFIED.

## Squash merges and merge-button commits

**Squash merge (forge).** The squash commit's message is assembled by the
forge, usually from the PR's commit messages. GitHub's default concatenates
them, so the trailers survive, but anyone who edits the message can drop
them, and GitLab's squash message template may not include bodies at all.

- If a trailer survives and matches: clean.
- If not: verify fails on every protected file the PR touched, until someone
  runs `rebar commit --resign <paths>` on main.
- Mitigation: a CI job on the PR checks that the squash template keeps
  trailers, or the project disables squash for PRs that touch protected
  files.

**Merge-button merge commits** (no squash) carry no trailers of their own:

- Different-file changes are covered by the parent-following rule above.
- Same-file overlaps conflict on the forge anyway, since it's a content
  overlap, and get resolved locally with `rebar sync`.

**Rebase-and-merge (forge)** rewrites commits but keeps messages, so the
trailers survive. The hashes still match, because rebase-and-merge refuses
conflicts.

## Signed commits

Trailers sit inside the commit object, so a GPG- or SSH-signed commit signs
them too. That's stronger than today's `role_hmac`, which is per-clone and
unverifiable elsewhere:

- `rebar verify --signatures` can require that every commit carrying a
  `Rebar-Signed:` trailer is signed by a key in `.rebar/trusted-keys`
  (Ed25519 SSH keys already fit), with role mapping as in `policy.go`.
- Forge-created commits (squash, merge button) are signed by the forge's key
  (GitHub's web-flow key), not a person's. The policy needs a rule for that
  key: accept as "merge only, no new content", which verify can check
  because a merge-button commit may not introduce content matching neither
  parent.

## What gets simpler, what gets harder

- **Simpler:**
  - no manifest merge, ever; no `rebar migrate-manifest` beyond the
    checkpoint;
  - the history *is* the audit log;
  - `role_hmac` can go.
- **Harder:**
  - verify cost and caching;
  - squash-message fragility;
  - shallow CI clones: the walk needs history back to a checkpoint. Use
    `fetch-depth: 0`, or a checkpoint at a known depth;
  - `git filter-repo` or message rewrites break the record;
  - tools that amend messages (some forge bots) can drop trailers.

## Open questions

1. Is trailer loss on squash merges acceptable, with a CI guard, or does it
   rule squash out for protected-file PRs?
2. How to checkpoint: periodic `rebar checkpoint` commits, or a checkpoint
   only at release tags?
3. Should verify require signed commits when trailers are present (opt-in
   policy), or keep authenticity separate as today?
4. Shallow clones in CI: require `fetch-depth: 0`, or teach verify to fetch
   up to the nearest checkpoint?
5. Do the generated artifacts (registry) ever need signing in this model?
   Assumed no, as in schema 2.0: checked by regeneration.
6. Migration: should the checkpoint commit delete `.rebar/integrity.json`, or
   keep it read-only for one release so older CLIs fail clearly?
