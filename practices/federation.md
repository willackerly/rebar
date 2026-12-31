# Cross-Repo Contract Federation — Practice Guide

**Status:** load-bearing doctrine
**Charter anchor:** §1.6 (IS-positive) + §2.10 (IS-not)
**Source:** `feedback/2026-04-28-cross-repo-contract-federation.md`
**Implemented:** 5-commit landing, 2026-04-28 eve

This document codifies the **five principles** that govern every
federation feature in rebar. Future PRs that add federation tooling
must cite which principle they're advancing (or contesting). New
contributors should read this before proposing federation changes.

---

## Principle 1 — Federation as discipline, not infrastructure

Cross-repo coordination is achieved through *plain-text declarations*
(`CONSUMES.md`), *async outbox flushes* (`flush-notifications.sh`),
and the *existing featurerequest gate*. **There is no daemon, no
server, no central registry, no event bus.**

This is the asymmetric stance: federations that succeed (DNS, email,
git itself) are protocols + discipline. Federations that fail are
servers that need to be operated. Rebar's federation is the former.

### What this looks like in practice

- `CONSUMES.md` is a markdown file the consumer maintains by hand
  (or via `rebar contract` commands). Owner discovers consumers by
  greping registered sibling repos. No registration server.
- Notifications are append-only entries in
  `architecture/.state/pending-notifications.md`. Owner flushes when
  ready. No webhooks, no push notifications.
- Reconciliation goes through `ask_<owner>_featurerequest`. Same gate
  used for any other typed ask. No new RPC.

### Concrete forbidden things

- ❌ A `rebar federation` daemon
- ❌ A central index hosted at `federation.rebar.dev`
- ❌ Webhook callbacks on contract revision
- ❌ Real-time consumer→owner heartbeats
- ❌ A "federated steward" that auto-syncs across repos

### What CAN be added without violating this principle

- ✅ Better tooling on the *local* substrate (more CLI commands,
  smarter scan-consumers heuristics, prettier outbox formats)
- ✅ Optional GitHub Actions templates that wire the existing scripts
  into adopters' CI
- ✅ Conventions and best-practices docs

If the proposal requires a process running between repo events, it's
infrastructure, not discipline. CHARTER §2.10 forbids it.

---

## Principle 2 — Composition over inheritance

Local extensions of upstream contracts are **first-class local
contracts**, not metadata on the upstream consumption. There is no
`extends:` field in CONSUMES.md, and there will never be one.

### Why

- *Inheritance* implies behavioral substitutability (Liskov). Rebar
  contracts are behavioral — adding behavior usually breaks the
  parent contract's invariants. The relationship is "extension," not
  "subclass."
- *Reference-form `extends:`* is unverifiable — a consumer could
  claim it while silently changing base behavior. Decorative metadata.
- *Tooling temptation* — `extends:` invites "auto-merge base + extension
  to synthesize the effective contract," which is code generation
  (CHARTER §2.5 violation).
- *Composition is more honest* — a local contract documenting "we
  augment upstream X by adding Y" is fully owned by the consumer,
  fully forkable, fully reconcilable through normal upstreaming.

### What this looks like in practice

When you need more than the owner provides, write a *new* contract:

```markdown
# CONTRACT-C2-AGENTS-MYRBAC.1.0.md
> Augments rebar/C1-AGENTS.2.0 with role-based access control for
> our security model. The base contract stays unchanged; this contract
> defines the new behavior we layer on top.

## Relationship to upstream
This is an extension of `rebar/C1-AGENTS.2.0`. It adds:
- ACL evaluation before any agent action
- Audit log of denied operations
...
```

List the extension in your CONSUMES.md entry's `extension_contracts:`
field so owner can see patterns worth absorbing:

```markdown
## rebar/C1-AGENTS.2.0
- owner_repo: rebar
- contract_id: C1-AGENTS
- version_pinned: 2.0.0
- extension_contracts:
  - C2-AGENTS-MYRBAC.1.0
```

To propose upstreaming, run `rebar contract upstream <ext-path>` —
files an FR via the owner's featurerequest gate. **Never auto-merged.**

---

## Principle 3 — Self-selecting compliance

Adopters opt into the federation by adding a `CONSUMES.md`. Once they
add it (with at least one real entry), `rebar run check-compliance`
requires `rebar contract drift-check` in CI. Single-repo adopters who
don't need federation see no change.

### Why

- *Mandatory federation tooling* would be hostile to single-repo
  adopters (most of rebar's user base today)
- *Optional federation tooling* without compliance gating leads to
  pin-then-forget: consumer pins v1.0, forgets, owner ships v3.0,
  consumer ages out silently
- *Self-selection* threads the needle: federation is opt-in, but the
  moment you opt in, the discipline that makes it work is required

### What this looks like in practice

- Adopter without cross-repo deps: `CONSUMES.md` doesn't exist;
  compliance Check 8 is silent. No federation tooling required.
- Adopter creates `CONSUMES.md` from template but leaves it empty
  (no `## owner/contract` sections): Check 8 reports "no entries —
  federation not yet active." Compliance still passes.
- Adopter adds first real entry: Check 8 fires; requires
  `rebar contract drift-check` to be wired into `ci-check.sh`,
  `pre-commit.sh`, `Makefile`, or `.github/workflows/`. If absent,
  compliance fails with actionable error.

### Phased adoption (deferred future work)

Phase 2 (warn on cross-repo `CONTRACT:` refs without `CONSUMES.md`)
and Phase 3 (require) are deferred until 2+ adopters use the
federation in production. Don't pre-build pressure that's not
warranted.

---

## Principle 4 — Automation tries, doesn't require

Anything we automate is **best-effort**. Failure modes degrade
gracefully to manual fallback. **No automation creates false
confidence** that something happened when it didn't.

### Why

- *Required automation* couples repos. If owner's auto-notify breaks,
  consumers age out. If consumer's auto-update breaks, they drift.
  Coupling is what we pay CHARTER §1.6 + §2.10 to avoid.
- *Best-effort automation* lets the federation lean toward the happy
  path without making it load-bearing. The 80% case gets free
  coordination; the 20% case falls back to manual.
- *False confidence is the failure mode that ends federations*.
  Adopter believes auto-notify fired but it didn't; bug propagates
  silently. The discipline is **visibility-is-non-negotiable** — if
  automation fails, the user MUST know.

### What this looks like in practice

- ✅ Post-commit hook auto-detects version bumps → falls back: owner
  can run `rebar run check-version-bump` manually, or just maintain
  outbox by hand
- ✅ `rebar contract drift-check` runs in CI → falls back: maintainer
  runs it locally, or accepts pin staleness with eyes open
- ✅ `flush-notifications.sh` dispatches via featurerequest gate →
  falls back: owner emails consumers, files issues, or sends nothing
  (their call)

### Concrete forbidden things

- ❌ Auto-merge of upstream extensions into owner's contract
- ❌ Auto-bump of consumer's `version_pinned` without maintainer
  approval
- ❌ Silent failure of any automation step (must surface in `rebar
  status` or stderr)

### What this enables (future work)

The "wonderful world" loop where opportunistic automation closes the
federation circuit:

```
   owner bumps contract
         ↓
   post-commit hook queues notification (auto)
         ↓
   owner runs flush-notifications.sh (manual or scheduled)
         ↓
   ask_<consumer>_featurerequest fires (auto)
         ↓
   consumer's next CI run sees drift-check warning (auto)
         ↓
   consumer's maintainer triages FR, decides upgrade plan (manual)
         ↓
   consumer bumps version_pinned in CONSUMES.md (manual or PR-bot)
         ↓
   drift-check returns to clean (auto)
```

Each arrow is best-effort. If any step doesn't fire, the next manual
fallback exists. Future work explores making more arrows auto-fire
(see `feedback/2026-04-28-auto-federation-experiment.md` for the
proposal). All future automations must satisfy this principle:
**try, don't require; surface failure.**

### The visibility corollary

Every automated action surfaces somewhere a human (or another agent)
will see:

| Automation | Surface |
|------------|---------|
| version-bump detection | stderr message + outbox file growth |
| outbox state | `rebar status` "Federation:" section |
| drift-check failures | CI exit code + actionable text |
| FR dispatch | normal featurerequest landing in consumer's `feedback/` |
| extension upstreaming | normal FR in owner's `feedback/` |

If a future automation lands and you can't trace its effects through
this kind of surface, the implementation is wrong.

---

## Principle 5 — Hold ⇒ sweep. Live traffic ⇒ watch.

A repo that holds a peer `inbox/` **sweeps it at session start**. A repo
carrying live cross-repo traffic additionally **arms the canonical watcher
on it**. Deposited memos are a live channel, not an archive: an unwatched
inbox silently converts every peer's same-day ask into a some-day ask, and
the sender has no way to tell the difference.

Ratified by the owner 2026-07-11, generalizing the field SOP of
2026-07-06 (go-tak-server ↔ tak-tdf ↔ TDFLite-tak coordination).

**Amended 2026-08-02** when inbox-by-default was accepted (sch-repos
PROPOSAL). The original read "a held inbox is a watched inbox," which was
right while inboxes were held only by active coordination clusters. Once
*every* repo holds one — because a dependency is a coordination seat — that
phrasing would conscript every silent upstream into arming a persistent
monitor for a channel receiving a handful of memos a year. That is the
ceremony objection from decision D8, and it is earned. Splitting the two
costs keeps inbox-by-default affordable: **holding** is a directory,
**sweeping** is one `ls`, and **arming** is reserved for seats with traffic
to justify it.

**Own outbound mail is suppressed by sender.** The inbox protocol requires
banking the outbound copy of each memo in your own `inbox/` — both halves of
a conversation in one committed directory, since half a conversation cannot
carry provenance. Combined with watching your own inbox, that means every
memo you *send* fires your own watcher. Observed 2026-08-02 in rebar's first
end-to-end session with the protocol: four outbound memos, four
notifications, zero inbound mail. The watcher now skips deposits whose
`<sender>` filename segment matches `--self` (default: the repo directory
name). Suppressed files still enter the seen-ledger, so changing `--self`
later cannot replay them as a backlog burst. Regression:
`scripts/tests/inbox-watch-self-echo.test.sh`.

### The rules

1. **Same watcher everywhere.** The watcher is `rebar run inbox-watch`
   (built into rebar; upstream `rebar:script/inbox-watch`).
   Repos do not write their own variants — one implementation, pointed
   at each repo's own `inbox/`, is what keeps the emitted
   `NEW INBOX DEPOSIT:` lines a uniform signal every seat understands.
2. **Own inbox only.** A seat watches the inbox(es) it *holds* — never a
   peer's. Watching a peer's inbox self-echoes your own outbound
   deposits and splits provenance (SOP 2026-07-06). Your outbound memos
   are covered by the *peer's* watcher; symmetry is the point.
3. **Check for stale watchers before arming.** A watcher that outlives
   its session gives double coverage and split provenance. The script
   warns at arm time if another instance is running; kill stale ones
   first.
4. **Sweep, then watch.** The watch only covers deposits from arm time
   forward; the cold-start sweep (`ls -lat inbox/ | head`) bounds what
   arrived while no one was listening (`practices/session-lifecycle.md`
   step 4).

### Why it is a principle and not just a practice

Principles 1–4 keep the federation honest about *coupling and
automation*; Principle 5 keeps it honest about *latency*. Append-only
memos (the Peer-Inbox Convention) are the federation's only tasking
channel — the discipline works with zero automation, but only if
arrival is *heard*. The watcher is the smallest possible mechanism that
makes the channel live: session-scoped, zero dependencies, poll-based,
fail-safe to the manual sweep. It deliberately stops short of a daemon
(CHARTER §2.8): if no session is seated in a repo, its memos wait — a
coordinator who needs an answer must ensure a seat exists, not assume
one.

### Consistent with Principle 4

The watcher is best-effort automation: it *tries* to remove read
latency; nothing may *require* it. If the monitor dies, the manual
fallback (`ls -lat inbox/ | head`) is always valid — and a seat that
cannot arm a watcher is degraded, not broken. Silence from a dead
watcher is the false-confidence trap: re-arm before trusting it.

---

## How to use this doc when proposing federation features

When you (or an agent) propose adding to the federation surface, walk
through these checks:

1. **Does it create infrastructure?** (Principle 1) — if yes, it
   needs charter amendment, not just feature work
2. **Does it add `extends:`-like coupling?** (Principle 2) — find a
   composition shape instead
3. **Does it require something of single-repo adopters?**
   (Principle 3) — make the requirement self-selecting via
   CONSUMES.md presence
4. **Does it automate without surfacing?** (Principle 4) — add the
   visibility surface before shipping the automation
5. **Does it add a coordination channel nobody is listening to?**
   (Principle 5) — if it deposits into an inbox, the receiving repo
   must hold and watch that inbox; if it expects a reply, name the
   seat that will hear it

If the proposal survives all five, it fits the doctrine. If not, the
right path is usually a smaller, more honest version of the proposal.

---

## Outbox File Schema (`pending-notifications.md`)

> Format identifier: `rebar-pending-notifications-v1`

The federation outbox at `architecture/.state/pending-notifications.md` is
auto-populated by `rebar run check-version-bump` (post-commit hook) and
consumed by `rebar run flush-notifications` (manual flush).

### File Structure

```markdown
# Pending Consumer Notifications

<!-- format: rebar-pending-notifications-v1 -->

## <CONTRACT_ID>: <OLD_VERSION> → <NEW_VERSION>
- **detected:** <ISO-8601 UTC timestamp>
- **status:** pending | sent | dropped
- **commit:** <short SHA>
- **old_path:** <path to pre-bump contract file>
- **new_path:** <path to post-bump contract file>
- **severity:** auto | breaking | additive | patch | doc-only
```

### Field Reference & Lifecycle

| Field | Set by | Notes |
|---|---|---|
| `detected` | `rebar run check-version-bump` | UTC ISO-8601 timestamp when rename was observed |
| `status` | `check-version-bump` (`pending`) → `flush-notifications` (`sent` / `dropped`) | `pending` surfaces in `rebar status`; owners may manually set `dropped` or delete an entry to suppress dispatch |
| `commit` | `check-version-bump` | Short SHA that introduced the bump |
| `old_path` / `new_path` | `check-version-bump` | Audit trail paths before/after bump |
| `severity` | `check-version-bump` (`auto`) / `flush-notifications` | `auto` defers to flush-time inference; override manually with `breaking \| additive \| patch \| doc-only` |

`rebar run check-version-bump` is append-only (never rewrites existing entries,
avoiding merge/concurrency races) and v1 `flush-notifications` dispatches one FR
per bump per consumer without auto-coalescence. Plain Markdown headings keep
the queue human-scannable and grep/awk-friendly (CHARTER §1.3).

---

## See also

- [`CHARTER.md`](../CHARTER.md) §1.6 + §2.10 — the load-bearing rules
- [`architecture/README.md`](../architecture/README.md) — operational
  reference (file paths, scripts, commands)
- [`feedback/2026-04-28-cross-repo-contract-federation.md`](../feedback/2026-04-28-cross-repo-contract-federation.md) — design source + 7 open-question resolutions
- [`feedback/2026-04-28-auto-federation-experiment.md`](../feedback/2026-04-28-auto-federation-experiment.md) — proposal for next push (opportunistic auto-federation)
- [`templates/project-bootstrap/CONSUMES.md`](../templates/project-bootstrap/CONSUMES.md) — format spec
