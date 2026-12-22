# REBAR v5.0 Implementation Plan

- **Status:** `v4.1.0` **APPROVED (GO on `lc/v4.1`)** — `Q1`/`Q2`/`Q5`/`Q6` ratified 2026-12-20; `v5.0` Clusters 3/5/6 **HELD** pending `v4.1.0` completion & `Q3`/`Q4` review
- **Date:** 2026-12-20
- **Baseline:** `v4.0.2` (single self-contained Go binary, Tier 3 ENFORCED)
- **Empirical Source:** [`feedback/2026-12-20-fleet-retro-and-redteam-gates.md`](../feedback/2026-12-20-fleet-retro-and-redteam-gates.md) (22 repositories, 1,066 multi-agent sessions, 296 red-team catches, 190 false-green incidents, 287 pitfalls)

---

## 1. Why v5.0

Each major version of rebar has closed one structural lie:

- **v2** established contracts, testing tiers, ASK roles, and multi-agent worktree discipline.
- **v3** closed the **badge lie** (declared `Status:` maturity + `impl-present` steward rename so stub repos stopped displaying green badges).
- **v4** closed the **distribution lie** (one self-contained Go binary with embedded templates and native checks, ending 11-copy script drift).
- **v5** closes the **self-referential verification lie** while **deleting zero-catch ceremony**.

Across 1,066 multi-agent sessions, **190 false-green incidents** proved that when the same agent authors code, fixtures, and tests, 100%-green unit/DOM/mock suites routinely hide P0 security bypasses, broken rendered pixels, permanent lockouts, and invalidated research claims. Meanwhile, six v3/v4 ceremonies (calendar-only 14-day freshness cliffs, tracked non-deterministic steward reports, hand-edited exact-integer `METRICS`, trivial helper `CONTRACT:` headers, passive polling, and 3-reviewer triads on 1-line doc edits) recorded **0 empirical catches** while burning hundreds of agent turns and normalizing `--no-verify`.

**v5.0 Thesis:**
1. **Delete zero-catch friction first** so `rebar check` is fast, tree-clean, polyglot, and never breaks a resting repo on day 15.
2. **Make non-self-referential Red-Team Gates one command** (Blank-Context vs. Open-Box audit split, compiled-binary black-box interop, direct CDP as-rendered PNG capture, wire/KAT fuzzing, zero-waiver binary hygiene, and Anti-Goodhart Skip/Deleted-Test ledgers).
3. **Standardize Two-Layer External Writing (`P1–P8`) + Five-Pass Publication Red-Teaming (`RT-1..RT-5`)** with a mechanical `rebar paper-lint` gate.
4. **Match governance to repo archetype** via an 8-profile `rebar init --profile` and a **3-Gate Archetype Cap** (every profile runs its exact 3 highest-ROI gates and explicitly skips the rest).

**Why a major bump (`v5.0.0`) rather than `v4.x` alone:**
- Default relocation of generated steward outputs (`STEWARD_REPORT.md` / `architecture/.state/`) out of tracked git paths (`CONTRACT:S1-STEWARD` `2.0 -> 3.0`).
- Default switch of `check-freshness` from calendar-only hard-fail to git-diff-aware `on-ref-change` + tiered TTLs (`14d` / `90d` / `immutable`), unifying the 7-day (`rebar audit`) vs. 14-day (`check-freshness`) split.
- New first-class CLI command family (`rebar redteam`, `rebar interop`, `rebar visual-capture`, `rebar check-wire`, `rebar paper-lint`, `rebar sync-metrics`, `rebar gate pin`) and profiled `rebar init --profile`.
- Low-risk, non-breaking pieces can ship early as **`v4.1.0`** (opt-in flags + bug fixes) before default flips land in **`v5.0.0`** (relaxation-not-migration per Working Agreement 06).

---

## 2. CHARTER Alignment Filter (`CHARTER.md` §1 IS vs. §2 IS NOT)

Every 22-seat proposal was screened against [`CHARTER.md`](../CHARTER.md) before entering this plan so v5.0 expands defect-catching power without violating rebar's scope boundaries:

| Retro Proposal | Charter Screen | Design Boundary in v5.0 |
|---|---|---|
| **P0-1: `rebar redteam` (multi-model/multi-lens)** | **§2.3 Not an LLM framework/router** | rebar MUST NOT add LLM provider SDKs or build a model router. `rebar redteam` ships **lens prompt packs** (Blank-Context vs. Open-Box), **archetype selection**, and a **JSON verdict ledger schema + validator** (`rebar redteam init \| validate`). Actual model invocations stay in the user's coding-agent harness (Claude Code, Codex, etc.). |
| **P0-1: `rebar visual-capture`** | **§1.7 One binary; §2.6 language-agnostic** | MUST NOT bundle Chromium or require Node/Playwright. Uses pure-Go Chrome DevTools Protocol (CDP) WebSocket against the host's Chrome/Chromium binary (graceful skip/error if absent), enforcing `Emulation.setDeviceMetricsOverride({mobile: true})` at `390x844` + `1440x900` + themes, writing PNGs outside git. |
| **P0-1: `rebar interop` & `rebar check-wire`** | **§1.1 / §1.7 / §2.6** | Pure Go `net/http` + `crypto/tls` strict-CA probes (zero `-k` bypass) and deterministic JSON/KAT/tamper checks; language-agnostic against any compiled binary or HTTP endpoint. |
| **P0-2: Clean-tree steward, diff-aware freshness, auto-metrics, polyglot audit** | **§1.1 / §1.5 / §1.7 / §1.8** | Core Go CLI improvements inside `cli/internal/checks/`, `cli/internal/steward/`, `cli/cmd/audit.go`. Zero charter tension. |
| **P0-3 / P0-4 / P1-2: `rebar-send --class=fyi`, wake-up routing, worker orchestration** | **§2.8 Not real-time/event-driven; §2.1 Not a build/CI system** | Core `rebar` ships git-native primitives (`rebar gate pin` code-only tree hash, `rebar inbox read <memo>`, `rebar worktree-prep`, `rebar build-ref`). Terminal wake-up routing and `rebar-send` transport flags stay in the coordination harness layer and are documented as an interface convention in [`practices/inbox-protocol.md`](../practices/inbox-protocol.md). |
| **P1-1: Hygiene, binary scan, clean-room smoke, artifact provenance** | **§1.1 / §1.7** | Native Go checks (`check-hygiene`, `check --clean-room`, `verify-artifacts`); reads any private blocklist strictly from optional local `~/.config/rebar/private-blocklist.txt`. |
| **P1-3: Profiles, Boundary-Only Contracts, `AGENTS.md` budget** | **§1.1 / §1.4 / §2.6** | Domain archetypes (`service`, `ui`, `crypto`, `document`, `research`, `embedded`, `visual3d`, `bundle`) stay language-agnostic and strictly map to the 3-Gate Archetype Cap. |
| **P2-1: Host RSS/swap compute guard & daemon heartbeats** | **§2.1 / §2.8** | Ship as a lightweight standalone practice + optional `checks_extra` template script rather than turning `rebar` into a job runner or daemon supervisor. |
| **P2-2: Two-Layer Writing (`P1–P8`) + `RT-1..RT-5` + `rebar paper-lint`** | **§1.1 Information Organization** | First-class practice doc (`practices/publication-red-team.md`), Blank-Context/Open-Box subagent prompt pack, and pure-Go markdown linter (`rebar paper-lint`, advisory by default). |

---

## 3. Six Implementation Clusters

Ordered by **ROI / pain-relief first**: retire zero-catch ceremony in Cluster 1 before adding any new gates in Clusters 2–6.

### Cluster 1 — Retire Zero-Catch Ceremony & Clean-Tree Polyglot Checks (`P0-2`, 20/22 votes)

**Goal:** Make `rebar check` tree-clean, polyglot-accurate, and immune to resting-repo calendar cliffs and manual metric churn.

| Deliverable | Location | Est. LOC | Notes |
|---|---|---:|---|
| Clean-tree Steward outputs | `cli/internal/steward/`, `architecture/CONTRACT-S1-STEWARD.3.0.md` | ~180 | Default steward state & report path moves to gitignored `.rebar/state/` (or `.git/rebar/`, see Q1); `--write-root` keeps legacy `STEWARD_REPORT.md` opt-in for transition. |
| Git-diff-aware freshness + tiered TTLs | `cli/internal/checks/freshness.go`, `cli/cmd/audit.go` | ~220 | Support `freshness: on-ref-change` and `freshness-ttl: 14d \| 90d \| immutable` (for ADRs/archives/postmortems); ignore `inbox/` and `__pycache__` commits; unify `rebar audit` and `check-freshness` thresholds; downgrade resting-repo calendar drift to advisory. |
| Auto-synced metrics & registry | `cli/cmd/sync_metrics.go`, `cli/internal/checks/compute_registry.go` | ~280 | `rebar sync-metrics` computes `METRICS` from `.rebarrc` rules + optional test-runner JSON (`go test -json`, `pytest --json-report`, `vitest --reporter=json`); `rebar sync-registry` preserves curated columns and parses YAML `status:` frontmatter. |
| Polyglot `rebar audit` skip-marker fix + Anti-Goodhart Ledger (`Gate A2`) | `cli/cmd/audit.go`, `cli/internal/checks/test_ledger.go` | ~260 | Require identifier boundaries on JS skip markers (fixes false-positive match on `os.Exit(79)` matching bare `xit(`), add Go (`t.Skip`, `t.Fatal`/`t.Error`), Python (`pytest.skip`, `unittest.skip`), Rust (`#[ignore]`), `node --test`, `CTest`, `Swift`; add `rebar run check-test-ledger` comparing staged/branch delta for new skips and deleted tests against a Skip/Deleted-Test Ledger. |
| Fast staged check & `--quiet-pass` | `cli/cmd/check.go`, `cli/internal/suite/` | ~120 | Single-pass `--staged` fast path + `--quiet-pass` flag so pre-commit hooks run in `<2s` without terminal spam. |

**Retirements executed in Cluster 1 (relaxation, not migration):**
- Calendar-only 14-day hard-fails on untouched or archived documents.
- Git-tracked `STEWARD_REPORT.md` / `architecture/.state/*.json` churn on read-only checks.
- Hand-edited exact-integer `METRICS` counters.

---

### Cluster 2 — Native Zero-Waiver Hygiene, Clean-Room Smoke & Artifact Provenance (`P1-1` / `Gate A3`, 11/22 votes)

**Goal:** Promote our bash hygiene guard into the `rebar` binary and add compiled-binary scanning, clean-room archive verification, and fail-closed artifact provenance.

| Deliverable | Location | Est. LOC | Notes |
|---|---|---:|---|
| Native `check-hygiene` check | `cli/internal/checks/hygiene.go` | ~380 | Native Go port of [`scripts/check-public-hygiene.sh`](../scripts/check-public-hygiene.sh) (optional local `~/.config/rebar/private-blocklist.txt` / `REBAR_PRIVATE_BLOCKLIST`, RFC 1918/CGNAT/link-local/ULA IPs, workstation home paths including `.mcp.json`, non-allowlisted emails, secret/PEM prefixes). Adds `--no-waivers --binary <paths...>` scanning unstripped ELF/Mach-O/PE binaries for leaked blocklist/PII/vendor strings in `<2s`. |
| Clean-room archive smoke (`rebar check --clean-room`) | `cli/cmd/clean_room.go` | ~180 | Exports `HEAD` via `git archive` into a temp directory with an isolated `HOME` and optional user smoke command (`.rebarrc clean_room_cmd`), catching dev-host state leaks and hardcoded paths. |
| Production bundle & artifact provenance checks | `cli/internal/checks/verify_artifacts.go`, `cli/internal/checks/decay_patterns.go` | ~260 | `rebar run verify-artifacts` verifies referenced JSON results carry `status=completed`, SHA-256 digest match, zero surrogate fallback flags, and `.superseded_by.json` sidecar handling; extends `check-decay-patterns` with `P9` (vacuous negative assertions like `status != 200` / bare `err != nil` without typed reason code) and optional `bundle_audit_dir` test-hook scan. |

**Blocking justification (Working Agreement 05):** `check-hygiene` blocks in pre-commit because leaking private repo names, LAN IPs, PII, or secrets into a public git history is irreversible without history rewrite, and the committer directly controls every staged line. `verify-artifacts` and `P9` start **advisory** (exit 0).

---

### Cluster 3 — First-Class Non-Self-Referential Red-Team Gate Pack (`P0-1` / `Gates S1, S2, S3, A1`, 21/22 votes)

**Goal:** Turn the four Tier-S/A empirical defect stoppers into crisp, composable, one-command primitives grounded in the **Blank-Context vs. Open-Box split**.

| Deliverable | Location | Est. LOC | Notes |
|---|---|---:|---|
| `rebar redteam` (Blank-Context vs. Open-Box orchestrator & ledger) | `cli/cmd/redteam.go`, `practices/red-team-protocol.md`, `agents/subagent-prompts/red-team-*.md` | ~320 | Upgrades [`practices/red-team-protocol.md`](../practices/red-team-protocol.md) with the **Blank-Context vs. Open-Box Split**, the **8-Archetype Gate Selection Matrix** (exact 3 mandatory gates + explicit skips), and 3 disjoint adversarial lens prompt packs (Concurrency/TOCTOU/State-Machines, Policy/Contracts/Security, Real-Binary Load/Wire/Memory). `rebar redteam init --archetype <type> --mode blank\|open\|both` emits ready-to-run briefs; `rebar redteam validate <ledger.json>` verifies structured `CRITICAL/MAJOR/MINOR` verdict schema and non-empty evidence fields. |
| `rebar interop` (`Gate S1` black-box live-wire probe) | `cli/cmd/interop.go`, `cli/internal/interop/` | ~360 | Pure-Go strict-CA HTTP/TLS probe (forbids `-k` / `InsecureSkipVerify` by construction) verifying RFC 9110 `401 WWW-Authenticate`, CORS `OPTIONS` preflight, DPoP `htu` / proxy header parity, and mandatory RED negative-control assertions (`calls > 0`, exact status + typed reason code). Config-driven via `.rebar-interop.json` or flags. |
| `rebar visual-capture` (`Gate S3` CDP as-rendered PNG capture) | `cli/cmd/visual_capture.go`, `cli/internal/cdp/` | ~400 | Pure-Go CDP driver connecting to local Chrome/Chromium; captures desktop (`1440x900`) + true CDP mobile (`390x844` via `Emulation.setDeviceMetricsOverride({mobile: true})`, avoiding macOS Chrome's `500px` `--window-size` clamp) + Light/Dark themes into gitignored `.rebar/captures/`. Asserts non-blank ink ratio, zero horizontal overflow, zero console/page errors, and emits a PNG inspection manifest reminding the agent to directly open and inspect every PNG. |
| `rebar check-wire` & `rebar kat verify` (`Gate A1`) | `cli/cmd/wire.go`, `cli/internal/wire/` | ~280 | Deterministic JSON Schema + all-zero `omitempty` drift check, 1-byte tamper matrix runner, and cross-language KAT vector checksum/parity verifier. |

---

### Cluster 4 — Publication Red-Team SOP (`P1–P8` + `RT-1..RT-5`) & `rebar paper-lint` (`P2-2`, 5/22 votes)

**Goal:** Eliminate "Lab-Notebook Bleed," hype inflation, broken cross-refs, and visual figure defects in external papers, whitepapers, technical briefs, and front-page `README.md` docs.

| Deliverable | Location | Est. LOC | Notes |
|---|---|---:|---|
| Publication Red-Team Practice SOP | `practices/publication-red-team.md` | ~260 | Codifies the Eight Standing Writing Paradigms (`P1–P8`), the Section Abstraction-Altitude Table (`P3`), Two-Layer Separation (clean Main Body + Appendix A Provenance Ledger), and the **Five-Pass Publication Red-Team Protocol (`RT-1..RT-5`)** explicitly splitting Blank-Context (`RT-1`, `RT-2`, `RT-4`, `RT-5`) from Open-Box (`RT-3` raw-JSON recomputation). |
| Publication Red-Team Prompt Pack | `agents/subagent-prompts/publication-red-team.md` | ~140 | Copy-ready Blank-Context (`RT-1/2/5`) and Open-Box (`RT-3`) reviewer briefs plus a compact `RT-1..RT-5` sign-off ledger template. |
| `rebar paper-lint` (advisory by default) | `cli/cmd/paper_lint.go`, `cli/internal/checks/paper_lint.go` | ~340 | Fence-aware Go markdown/LaTeX-lite linter checking: (1) Abstract word count (`<=200` words), (2) Abstract & Intro average sentence length (`<=28` words), (3) zero nested parentheses/brackets `(... [...] ...)` in main prose, (4) banned hype words (`breakthrough`, `bulletproof`, `SOTA`, unqualified `proves`), (5) bare percentage-point (`pp`) deltas lacking `from X% -> to Y%` baseline anchors, (6) leaked internal wave/job/milestone IDs or commit SHAs outside Appendix A, and (7) optional `--require-ledger` check for an `RT-1..RT-5` sign-off block. Advisory (exit 0) by default; `--strict` exits 1. |

---

### Cluster 5 — Profiled `rebar init`, Boundary-Only Contracts & `AGENTS.md` Budget (`P1-3` + `Gate S4`, 8/22 votes)

**Goal:** Stop shipping web-app boilerplate into research repos or 50 trivial helper contracts into web apps, and prevent top-banner `AGENTS.md` rule truncation.

| Deliverable | Location | Est. LOC | Notes |
|---|---|---:|---|
| 8-Archetype `rebar init --profile` | `cli/cmd/init.go`, `cli/cmd/new.go`, `profiles/` | ~300 | Supports `--profile service\|ui\|crypto\|document\|research\|embedded\|visual3d\|bundle`. Auto-writes `.gitignore` entries (`.inbox-watch.lock`, `.rebar/state/`, `.rebar/captures/`), optional `CLAUDE.md -> AGENTS.md` symlink, and seeds `.rebarrc` with that archetype's exact 3 mandatory gates. `--profile research` ships Pre-Registration + Binary KILL + Confounder/Causal-Ablation + `$0` Real-Data Dry-Run templates (`Gate S4`) and skips software UI/test-count boilerplate. |
| Boundary-Only Contract Rule + `wire_hash` split | `conventions.md`, `architecture/CONTRACT-TEMPLATE.md`, `cli/internal/contracts/` | ~160 | Codifies that `CONTRACT-*.md` applies **only** to trust, wire, persistence, and user-surface boundaries (relaxation, not migration — existing contracts keep working). Adds optional `wire_hash` computation over normative fenced schema blocks so editorial prose fixes do not force downstream consumer repins. |
| `AGENTS.md` line budget (`<=200` lines, advisory) | `cli/internal/checks/compliance.go` | ~60 | Warns when `AGENTS.md` exceeds `agents_max_lines` (default `200`, configurable in `.rebarrc`), curbing top-banner bloat that truncates active rules in agent context windows. |
| `rebar consumes check` | `cli/cmd/contract.go` | ~120 | Enhances `rebar contract drift-check` with pinned-SHA / `wire_hash` verification against sibling repos when present locally. |

---

### Cluster 6 — Coordination, Clean-Ref Peer Builds & Worktree Ergonomics (`P0-3`, `P0-4`, `P1-2`, 17/22 & 12/22 votes)

**Goal:** Eliminate inbox-on-`main` pin churn, dirty-tree peer build races, and broken Tier-2 worktree launches without turning rebar into an event daemon.

| Deliverable | Location | Est. LOC | Notes |
|---|---|---:|---|
| Code-only gate pinning & branch-safe inbox reading | `cli/cmd/gate.go`, `cli/cmd/inbox.go` | ~240 | `rebar gate pin` computes a deterministic git tree hash excluding `inbox/` and generated reports so peer memos never invalidate code verification pins. `rebar inbox read <memo>` reads memos from `origin/main` (or configured ref) even when the seat is checked out on a feature branch. |
| `rebar worktree-prep` & headless preflight | `cli/cmd/worktree.go`, `practices/worktree-collaboration.md` | ~220 | Repairs relative workspace symlinks (`pnpm`/`link:`), hydrates shared build outputs when configured, creates gitignored `.rebar/worker-handoff/<slug>/`, and runs a non-interactive preflight check (verifying git/tool/auth readiness before spawning Tier-2 workers). |
| Clean-ref peer builder & Pre-Release Live-Qual template | `cli/cmd/build_ref.go`, `practices/live-qualification.md` | ~200 | `rebar build-ref <repo> <sha> <out-bin>` builds a peer binary from an immutable git commit (via temporary `git worktree` / `git archive`) stamping `code_sha` metadata. Documents the Pre-Release Live-Qualification checklist (`5x -race`, mandatory RED negative controls, sibling-callsite check, `>1,000`-entity/churn smoke, 3-layer boundary matrix). |
| Inbox protocol convention update | `practices/inbox-protocol.md` | ~80 | Standardizes `class: fyi \| action` memo header convention (zero-wake FYI receipts vs. immediate wake on `ASK`/`CORRECTION`/`FREEZE`/`HANDOFF`) and case-ID lineage (`ASK -> fix SHA -> independent replay`) for coordination harnesses. |

---

## 4. Red-Team / Failure Modes of This v5.0 Plan

Applying Working Agreements 02, 05, and 06 against our own proposal before writing code:

1. **Failure Mode 1 — Gate Proliferation Recreating the Ceremony We Just Deleted.**
   - *Risk:* Shipping 8 new commands could tempt adopters to turn every check on everywhere, replacing calendar-freshness friction with red-team friction.
   - *Mitigation:* Enforce the **3-Gate Archetype Cap** in `rebar init --profile` and `rebar redteam` — each archetype enables exactly 3 high-ROI gates and explicitly documents what to skip. Start every new heuristic check (`paper-lint`, `verify-artifacts`, `P9`, `AGENTS.md <= 200`) **advisory** (exit 0) per Working Agreement 05.
2. **Failure Mode 2 — Scope Creep Into an LLM Router or Browser Distribution (`CHARTER` §1.7 / §2.3 Violation).**
   - *Risk:* `rebar redteam` adding provider API keys or `rebar visual-capture` pulling Playwright/Node breaks the single-binary, harness-agnostic core.
   - *Mitigation:* Hard design rule — zero LLM SDKs and zero Node/browser binaries inside `cli/go.mod`. `rebar redteam` produces/validates briefs and JSON ledgers; `rebar visual-capture` speaks raw CDP over WebSocket to system Chrome/Chromium and skips cleanly with an actionable install message when Chrome is absent.
3. **Failure Mode 3 — Self-Reference & Smallest-Input Regressions (Working Agreement 06).**
   - *Risk:* `rebar paper-lint` flagging fenced code blocks, its own docs, or `n=0`/`n=1` short READMEs; `rebar audit` miscounting skip markers in comments or `os.Exit(79)` (already observed in the wild); `check-hygiene` flagging RFC 4193/5737 doc CIDRs.
   - *Mitigation:* Every new parser/linter ships with mandatory `n=0`, `n=1`, fenced-block, and self-reference regression tests (following the `scripts/tests/public-hygiene.test.sh` T1–T9 pattern).
4. **Failure Mode 4 — Breaking Existing v4.x Adopters on Upgrade.**
   - *Risk:* Moving `STEWARD_REPORT.md` or changing `check-freshness` defaults mid-4.x breaks CI scripts that parse root `STEWARD_REPORT.md`.
   - *Mitigation:* Ship non-breaking additions and opt-in `.rebarrc` keys in **`v4.1.0`** first; flip defaults in **`v5.0.0`** alongside a `rebar migrate` step and an explicit [`UPGRADING.md`](../UPGRADING.md) section.
5. **Failure Mode 5 — `inbox/` Ref Migration Breaking `git log` Visibility.**
   - *Risk:* Moving peer memos from `inbox/` on `main` to an orphan ref `refs/rebar/inbox` hides memos from GitHub web browsing and standard `git grep`.
   - *Mitigation:* Default to **code-only tree hashing (`rebar gate pin`) + ignoring `inbox/` in staleness checks** first (solves 90% of pin-churn pain with zero visibility loss); keep `refs/rebar/inbox` as an optional experimental mode only if push contention persists.
6. **Failure Mode 6 — False Confidence from Automated Visual Assertions Alone.**
   - *Risk:* Agents treat `rebar visual-capture` exit 0 (non-blank ink + zero console errors) as sufficient and skip opening the PNGs—reintroducing False-Green Mode #3.
   - *Mitigation:* `rebar visual-capture` always prints a prominent `ACTION REQUIRED: inspect captured PNGs directly before declaring PASS` footer with exact file paths, and its JSON receipt marks `"visual_inspection": "pending_agent_review"` until an inspection receipt is recorded.

---

## 5. Release Channels (`LC` / `RC` / `main`) & Phased Graduation Plan

To keep agent cognitive load low while protecting public `main` trustworthiness, rebar uses a **3-tier release-channel model**:

| Channel | Branch / Tag Pattern | Semver Equivalence | Purpose & Trust Guarantee | Headline / Claim Discipline |
|---|---|---|---|---|
| **`LC` (Lab Candidate)** | `lc/<minor>` (e.g. `lc/v4.1`), `vX.Y.Z-alpha.N` / `vX.Y.Z-beta.N` | **Explicitly equivalent to `alpha`/`beta`** | Fast iteration and early-adopter dogfooding ("may break"; interfaces still annealing). Zero private/PII leaks still strictly enforced before any public push. | Vision, intent, experimental metrics, and early empirical benchmarks welcome here; clearly marked Lab Candidate. |
| **`RC` (Release Candidate)** | `release/vX.Y.Z-rc`, `vX.Y.Z-rc.N` | Release Candidate (`rc`) | Live soak, cross-repo integration testing, and upgrade-path verification before graduation. | Candidate release notes and pre-release benchmarks allowed with explicit scope/caveat blocks. |
| **`main` (PROD)** | `main`, `vX.Y.Z` | Stable Production Release | Audited, CI-green, `govulncheck`-clean, trustworthy for external adopters. | **Vision and intent headlines are welcome on `main`**, but **unverified empirical performance proof headlines wait for audit + `Gaps & Known Limits`** and live on `LC`/`RC` first. |

| Milestone | Channel | Contents | Estimated Total LOC | Exit / Graduation Criteria |
|---|---|---|---:|---|
| **`v4.1.0`** *(GO — shipping on `lc/v4.1` first)* | `lc/v4.1` → `RC` → `main` | Cluster 1 pain-killers (`audit.go` identifier-boundary polyglot skip fix, `on-ref-change` / `immutable` opt-in freshness, `.rebar/state/` opt-in steward, advisory `AGENTS.md <= 200`, fast `--staged`/`--quiet-pass`) + Cluster 2 native `check-hygiene` (`--no-waivers --binary`, `init --public`) + `rebar check --clean-room` + Cluster 4 `practices/publication-red-team.md` (`Gaps & Known Limits` default) & advisory `rebar paper-lint` | ~1,400 | `go test -timeout 20m ./...`, `rebar check` 100% green on Ubuntu + macOS bash 3.2, `scripts/check-public-hygiene.sh --range origin/main..HEAD` 0 violations, `govulncheck` clean, dogfooded on `rebar` itself. |
| **`v5.0.0-alpha` (`LC`)** *(HELD pending `v4.1.0` & Q3/Q4)* | `lc/v5.0` | Cluster 3 (`rebar redteam`, `rebar interop`, `rebar visual-capture`, `rebar check-wire`) + Cluster 5 (`rebar init --profile`, Boundary-Only Contracts, `wire_hash`) + Cluster 6 (`rebar gate pin`, `rebar inbox read`, `rebar worktree-prep`, `rebar build-ref`) | ~2,500 | Each new gate validated against at least one real public repo (e.g., `rebar`, `office180-md-office-converter`, `LiteBCH`, `binary-tdf-v13`, `opentdf/platform`) with at least one seeded RED negative control caught per gate. |
| **`v5.0.0`** *(Default Flips & Graduation)* | `release/v5.0.0-rc` → `main` | Flip defaults: gitignored `.rebar/state/` steward (`S1-STEWARD 3.0`), `on-ref-change` freshness default, `rebar migrate` v4→v5 rules, `UPGRADING.md`, `CHARTER.md` check (no amendment needed if §2 boundaries held). | ~400 | Zero regressions across `>=3` dogfooding repos; `rebar check` + `rebar check --clean-room` + `rebar run check-hygiene` green on `rebar` itself; release checksums + `govulncheck` passing. |

---

## 6. Maintainer Decisions & Open Questions (Will)

**Ratified 2026-12-20 (`Q1`, `Q2`, `Q5`, `Q6` — GO on `v4.1.0` via `lc/v4.1`):**

1. **Q1 — RATIFIED: `.rebar/state/`** — Default gitignored steward state path is `.rebar/state/` (opt-in via `steward_state_dir = .rebar/state` in `v4.1.0`; default flip held for `v5.0`).
2. **Q2 — RATIFIED: Ship `v4.1.0` first on `lc/v4.1`** — Land Cluster 1 pain-killers, Cluster 2 native `check-hygiene` + `--clean-room`, and Cluster 4 Publication Red-Team SOP + advisory `rebar paper-lint` first; hold Clusters 3/5/6 until `v4.1.0` completes.
3. **Q5 — RATIFIED: Advisory `AGENTS.md <= 200` lines** — Emits `WARN` (exit 0) in `check-compliance`, configurable via `agents_max_lines` in `.rebarrc`.
4. **Q6 — RATIFIED: Opt-in `check-hygiene`** — Enabled via `.rebarrc checks_enable = check-hygiene` (or `rebar init --public`) so private repos are not blocked on RFC-1918 IPs, while public repos (including `rebar` itself) enforce it on every commit.

**Still Open (for `v5.0` Clusters 3/5/6 review after `v4.1.0`):**

5. **Q3 — For `P0-3` (inbox/code decoupling), keep memos in `inbox/` on `main` + add `rebar gate pin` (code-only tree hash), or move memos to an orphan `refs/rebar/inbox` git ref?**
   - *Lean:* **Keep `inbox/` on `main` + ship `rebar gate pin` and `rebar inbox read <memo>` first.** Preserves GitHub readability and `git grep` while eliminating code-pin invalidation; revisit `refs/rebar/inbox` only if push races remain painful.
6. **Q4 — Should `rebar visual-capture` be a built-in Go CDP subcommand in `rebar` (zero external deps, requires system Chrome) or an optional external companion script?**
   - *Lean:* **Built-in pure-Go CDP subcommand** (`cli/internal/cdp/`, ~400 LOC, zero Node/Playwright deps). Solves the macOS Chrome `500px` mobile-clamp footgun once for every UI/document/paper repo.
