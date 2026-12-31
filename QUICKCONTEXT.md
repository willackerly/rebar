# QUICKCONTEXT — rebar (main, v4 line)

last-synced: 2026-12-31
<!-- freshness: 2026-12-31 -->
**Branch:** `lc/v4.1` — **`v4.1.0-alpha.1`** (Lab Candidate pre-release off `main` `v4.0.2`, keeping `origin/main` untouched for fleet review) — adds v4.1.0 Clusters 1/2/4, `practices/ux-restraint.md`, `practices/airgap-verification.md` (VMs-as-SOP with `tc netem` + virtual NIC link cuts), upgraded `practices/test-fidelity.md` + `practices/red-team-protocol.md` (mandatory periodic independent audits), end-to-end `Persona → JTBD → BDD .feature → Contract → Code` traceability checks, P9–P13 anti-toy/anti-skip decay checks, `rebar-prove-real-use` & `rebar-ux-restraint` thin skills + `rebar sync-skills`, `CONTRACT:S3-MCP-SERVER.2.0` (collapsed `ask` + 4 read-only deterministic `rebar_*` MCP tools), and One-in-One-out trims (`federation-outbox.md` folded into `federation.md`, resolved `inbox/` memos cleared from HEAD); 3.1 line at `v3.1.2` (2026-11-18, security) gets serious security fixes for now (SECURITY.md)
**Tier:** 3 (ENFORCED) — rebar dogfoods its own methodology

---

## Current State

- **`v4.0.0` (2026-11-19)** — rebar is one self-contained Go binary per
  platform (darwin/linux × amd64/arm64): every check, the suites, steward,
  the utilities, ASK and the MCP server (official Go MCP SDK) are native and
  the bootstrap templates embedded; the bash/python implementations are
  gone (`bin/ask*` remain as shims). Releases carry SHA-256 checksums and
  build-provenance attestations and are govulncheck-gated. The Go-native
  stack #23 → #53 merged into `release/v4.0.0-rc`; `v4.0.0-rc.1` and
  `rc.2` (field-test fixes, #61) were field-tested (installers, attestation,
  govulncheck, new+check, MCP stdio); 4.0.0 is rc.2 plus version strings and
  docs. Breaking changes: CHANGELOG `## v4.0.0`, UPGRADING "3.x → 4.0".
  `bin/rebar` is no longer tracked: `(cd cli && go build -o ../bin/rebar .)`.
- **`v3.0.0` final released 2026-11-14** — graduation of the v3 line by
  **project-owner decision**, not by full measurement. Criteria 2–4 were met
  2026-08-02; criterion 1 (two migrated repos ≥2 weeks clean) was never
  re-verified after its expected 2026-08-16 close, and beta.3/beta.4 shipped
  after it. Recorded as D12 + a final scoreboard in `docs/v3-beta-plan.md`.
  No code change since beta.4. Tag `v2.0.0` remains the stable v2 point.
- **`v3.1.2` (2026-11-18)** — security: ask-server/ask-mcp-server HTTP mode
  (default 127.0.0.1, question-only, agent-name validation, request limits);
  `bin/install` → `bin/rebar-install`; installer `latest` from Releases, no
  silent source build; `--since` day-boundary fix.
- **`v3.1.1` (2026-11-17)** — maintenance: rebuilt with a current Go (v3.1.0's
  go1.25.0 binaries carry 59 stdlib CVEs), govulncheck in CI/release/weekly,
  Dependabot, script fixes, bash 3.2 decay-patterns crash, SIGPIPE-proof tests.
- **`v3.1.0` (2026-11-16)** — the 3.1 line graduated after three release
  candidates field-tested on virtru-analyze (#457); plus `metrics_strict`
  failing on zero declarations. Next: the Go-native stack (#23 → …) for 4.0.
- **`v3.1.0-rc.3` (2026-11-16) on `release/v3.1.0-rc`** — #33, fixes from
  running rc.2 in virtru-analyze's CI (#457): root flags before `run`,
  SETUP CI snippet cleanup, migrate keeps sourced ground-truth copies,
  `metrics_strict`, `metric.<key>.tracked`, TTY-only colour; #30 CI guard.
- **`v3.1.0-rc.2` (2026-11-15)** — rc.1 plus #27
  (`refresh-context.sh` exit 141 with many commits since the last sync, found
  testing rc.1 on virtru-analyze). rc.1 was a pre-release with:
  #14 self-contained install + `checks_enable`, #8 `contract_namespace`, #19
  scanners exclude directories by name, #17 versioned installer + release
  workflow, #20 CLI errors/commit pruning, #21 v3.0.0 merged in, #18
  `rebar migrate`, #22, #24 runbooks (UPGRADING.md). CI runs on PRs into
  `main` and `release/**` (#15). Test it, fix forward into the rc branch, tag
  `rc.N`; when happy, PR `release/v3.1.0-rc` → `main` and tag `v3.1.0`.
  Draft for 4.0: #23 (Go-native checks).
- **main has been the v3 line since 2026-07-04**: built, tagged
  `v3.0.0-beta`, adversarially reviewed, merged here, then annealed through
  `-beta.2` (2026-08-02), `-beta.3` and `-beta.4` (2026-11-14).
- **`v3.0.0-beta.3` released 2026-11-14** — merge-friendly generated files
  for busy repos (#9, #10): the `integrity.json` header is no longer
  restamped, ratchet floors are derived, the registry has no timestamp and
  can leave out code-derived impl counts (`registry_impl_counts`), and
  `METRICS` accepts `>=` floors. See `practices/busy-repos.md`.
- **`v3.0.0-beta.4` released 2026-11-14** — installer fix: the one-line
  `curl … | bash` install now works under macOS `/bin/bash` 3.2 (#12).
- **Contract prefix numbering is retired** (beta.2): the full descriptive
  name is the key — `CONTRACT-BLOBSTORE.2.1.md`, not `C1-BLOBSTORE`. A
  relaxation, not a migration: existing numbered contracts stay, never
  renumber, never mass-rename. Top-level README callout + conventions.md
  §Contract Naming.
- **Two new practices:** `inbox-protocol.md` (memo grammar, types,
  confidence labels) and `diagram-and-document-assets.md` (rebar's first
  diagram convention — `.pptv.svg` atoms, pinned to office180
  `0.1.0-alpha.4`).
- The two-vocabulary honesty split is live: **declared maturity**
  (`Status:` on contracts, stub→verified) weighted into the compliance
  badge, and **computed lifecycle** renamed `verified` → `impl-present`
  (S1-STEWARD 2.0)
- **SessionStart hook** fires here and in `rebar init/new/adopt`
  projects — the `<rebar-cold-start>` block is harness fact, not prose
- **Peer-inbox paradigm** (field-verified, tak cluster) + four Claude
  Skills shipped; **`rebar:` abstract refs** (conventions §Cross-Repo
  References) resolved by `scripts/rebar-doc.sh` / `rebar doc`
- **8 rebar-adopted repos** in the MCP swarm; **37 ASK agents** via the
  rebar-ask MCP server; federation tooling (CONSUMES.md, drift-check,
  outbox) live
- `ci-check.sh` runs 15 checks; `rebar audit` 10.0/10 when this file
  is fresh (audit's QUICKCONTEXT threshold is 7 days, tighter than
  `check-freshness.sh`'s 14 — a repo can read fresh on one surface and
  stale on the other; see Known issues)

## Active Branches

| Branch | Purpose | Where to look |
|--------|---------|---------------|
| `main` | **the v3 line** (`v3.0.0` final) | this file + `docs/v3-beta-plan.md` |
| `release/v3.1.0-rc` | v3.1.0 assembly (#14, #8, `rebar migrate`, versioned installer) | the branch's PRs |
| `v3.0.0-beta` | merged into main 2026-07-04; retained for provenance with the tag | history only |
| `v3.0.0-alpha` / `v3.0.1-alpha` | retired (never built; see plan D1) | history only |

## In Progress

- **v3.1.0 on `release/v3.1.0-rc`** — see Current State.

- **Quiet 2026-08-12 → 2026-11-14**, then beta.3 (#9, #10) from
  virtru-analyze's busy-repo feedback
  (`feedback/2026-11-14-busy-repo-merge-conflicts.md`); its queued
  `registry_impl_counts` default flip landed in `v3.1.0-rc.1`.

- **Watcher re-armed 2026-08-12** with own-sender suppression
  (`--self`, default = repo dir name). Two stale pre-fix watchers on
  this inbox were cleared first — see Outstanding actions.

## Outstanding actions

Ordered roughly by cost.

| # | Action | Owner | Notes |
|---|---|---|---|
| 1 | Announce `v3.0.0` | rebar / Will | After the tag is pushed: announce through the outbox/inbox channels (the plan's last graduation step). |
| 2 | ~~Leaked test watcher~~ | rebar | **Fixed in 3.1 (b9fbb58):** `inbox-watch-lock.test.sh` recorded watcher PIDs inside a `$(…)` subshell, so its EXIT cleanup never saw them. |
| 3 | `TDFLite` runs **two** live watchers on one inbox | TDFLite seat | PIDs armed 2026-08-02 and 2026-08-04, both on `TDFLite/inbox` — the split-provenance case Principle 5 warns about. Report; not rebar's to kill. |
| 4 | `pdf-signer-web` watches `vendor/dapple/inbox` | pdf-signer-web seat | Watching a vendored peer's inbox is the self-echo / peer-surveillance case (SOP 2026-07-06). Report. |
| 5 | office180 `text-fit` unusable for consumers | office180 | Font fixtures are not in the published `files`; the one command defending the no-reflow constraint cannot run out of the box. Open in their inbox since 2026-08-02. |
| 6 | `sch-repos` is **not a git repo** | Will | Two rebar memos sit there with no provenance and no durability. Sharpened by their own reachability argument. |
| 7 | Emit the canonical `Status:` regex from tooling | rebar | sch-repos' option 2 — the durable fix for prose/parser drift. Currently documented, not mechanized. |
| 8 | `rebar inbox` vs `ask inbox` verb naming | **Will** | rebar seat ruled `rebar inbox` (the peer/agent inbox overload is already flagged in conventions.md). This contradicts Will's stated instinct, so it needs his sign-off before `_atlas` builds slice 2. |
| 9 | rebar's own `CONSUMES.md` | Will | Declaring the office180 PPTV pin would be rebar's first consumed contract, and inverts owner→consumer direction. Open federation-posture question. |
| 10 | 14 pre-window feedback items | rebar | Out of scope for criterion 3 (which reads "filed during the window"), but the real backlog. See `feedback/INVENTORY.md`. |

## What's Next — proposed go-forward

**Now — `v4.0.0` is out.** Install it (`… | bash -s -- v4.0.0`) and
move adopters with UPGRADING.md § "Upgrading from 3.x to 4.0" (`rebar
migrate`, version bump, CI pin). 3.1.x gets serious security fixes only,
for now (SECURITY.md; the owner sets the end date). 4.1 drops the compatibility tarballs for the 3.1.x installers;
move to go-sdk v1.9.0 when stable and drop the `"arguments": null` guard.

**Done — `v3.0.0` tagged and released 2026-11-14.** After the release PR merges, tag
the merge commit and announce (action 1).

**Done — `v3.1.0` (2026-11-16), `v3.1.1`, `v3.1.2`.** #14, #8, `rebar
migrate` and the versioned installer shipped in 3.1.0.

**Also staged for v3.1+:**
1. **`rebar watch` as a shipped command** (`_atlas` slice 1) — kills the
   copy-distribution hazard (11 copies, 2 versions, measured 2026-07-30).
   Pure lift of a proven script; the vendored copy becomes a shim.
2. **`rebar inbox` pull-with-memory + `rebar_inbox_check` MCP tool**
   (`_atlas` slices 2–3) — gated on action 8 above.
3. **Auto-federation experiments**
   (`feedback/2026-04-28-auto-federation-experiment.md`) — 7 maintainer
   questions still open; research-only until answered.

**Not planned, deliberately:** mass-renaming numbered contracts (the
relaxation is explicitly not a migration), a blocking pre-commit inbox
gate (advisory only — blocking trades durability for coordination), and
an events ledger in the peer lane (the inbox *is* the trail).

## Known issues / non-blockers

- v3 compliance weighting intentionally demotes badges over mostly
  stub/draft (or undeclared-once-any-declares) contract sets — that's
  the feature. Pre-v3 repos (zero `Status:` fields) get one advisory.
- `rebar new` compliance floor is ~6.9/10 (fresh projects lack tests
  and contracts by definition).
- Auto-federation experiments stay research-only until the 7 open
  questions are answered.
- **Two freshness thresholds disagree by design-accident:**
  `check-freshness.sh` warns at 14 days, `rebar audit` marks
  QUICKCONTEXT stale at 7. On 2026-08-12 this file was simultaneously
  PASS on cold-start and 5/10 on audit. Not wrong, but a repo reading
  fresh on one surface and stale on another is the shape of drift this
  methodology exists to catch.

## Verification (run before trusting this file)

```bash
git log --oneline -15                 # cluster commits + review fixes + merge
(cd cli && go build -o ../bin/rebar .)   # bin/rebar is not tracked (4.0): build it first
scripts/ci-check.sh                   # 15 checks, all pass expected
bin/rebar audit                       # 10/10 expected (9/10 if this file is >7d old)
scripts/cold-start-checks.sh          # the hook's block, on demand
bin/rebar doc rebar:practice/inbox-watch   # abstract-ref resolution
cat docs/v3-beta-plan.md              # plan + decision log D1-D12 + graduation
```

## Cross-device handoff (2026-08-12)

Everything lives on `main` at origin (plus tags `v2.0.0`,
`v3.0.0-beta`, `v3.0.0-beta.2`, `v3.0.0-beta.3`, `v3.0.0-beta.4`,
`v3.0.0`). Resume with:

```bash
git fetch origin && git checkout main
cat QUICKCONTEXT.md docs/v3-beta-plan.md
```

All load-bearing context lives in-repo per the in-repo persistence
preference; auto-memory does not travel. Durable working-agreement
context is checked in at `.claude-memory-commits/` — read its
`README.md` first.
