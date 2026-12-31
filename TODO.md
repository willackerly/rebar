# TODO — rebar

**Last synced:** 2026-12-31

The canonical, vote-shaped backlog lives in [`feedback/INVENTORY.md`](feedback/INVENTORY.md).
This file holds short-horizon work actively in flight or awaiting maintainer sign-off.

---

## P0 — In Flight

- [ ] **Graduate `lc/v4.1` → `v4.1.0` (`main`)** once Lab Candidate soak and
      maintainer sign-off complete (Clusters 1, 2, 4, `practices/ux-restraint.md`,
      `practices/airgap-verification.md` VMs-as-SOP, `P9–P13` anti-toy/anti-skip
      decay checks, `rebar sync-skills`, and `CONTRACT:S3-MCP-SERVER.2.0`).

## P1 — Imminent

- [ ] **Hold `v5.0` Clusters 3, 5, 6** (`redteam`/`interop`/`visual-capture`/
      `check-wire`, `init --profile`, `gate pin`/`inbox read`/`worktree-prep`/
      `build-ref`) until `v4.1.0` graduates.
- [ ] **Harness-backed watcher limitation:** Background `inbox-watch` tasks can
      be reaped silently when a session ends; codify pull-with-memory sweep as
      the default session-start safeguard.
- [ ] **Triage `feedback/2026-07-02-reflexive-push-durability-rule.md`**
      (steward unpushed-commit warning).

## P2 — Maintainer Queue

- [ ] **Public `inbox/` archive decision:** Confirm whether the 14 resolved
      historical memos in `inbox/` should be archived into `inbox/archive/`
      (keeping `inbox/` clean on the public repo).
- [ ] **`rebar inbox` vs `ask inbox` naming** — sign-off needed before building
      pull-with-memory inbox CLI.
- [ ] **Emit canonical `Status:` regex from tooling** so docs cannot drift from
      the parser.

See [`feedback/INVENTORY.md`](feedback/INVENTORY.md) § Maintainer Queue for the
full ranked backlog.

## Discoveries

<!-- The Steward parses this section. Each entry: BUG / DISCOVERY / DRIFT / DISPUTE
     scoped to a contract ID. Open issues only — close by removing the entry. -->

_None currently._

---

## Recently complete

- ✓ 2026-12-31: **SOP scrub (`lc/v4.1`)** — mandatory periodic independent
  adversarial audits + `P11–P13` anti-toy/anti-skip decay checks, VMs-as-SOP for
  DDIL chaos (`tc netem` + virtual NIC link cuts), and One-in-One-out doc trims
- ✓ 2026-12-28: **`CONTRACT:S3-MCP-SERVER.2.0` + `rebar sync-skills` (`lc/v4.1`)** —
  collapsed 5 read-only MCP tools, end-to-end `Persona → JTBD → BDD → Contract → Code`
  tie-through, `practices/ux-restraint.md`, `practices/airgap-verification.md`, P9/P10
- ✓ 2026-12-16: **Shipped `v4.0.2`** (Go-native single binary, integrity manifest
  repair, `contract_prefix`, SHA-256 checksums + provenance attestations)
- ✓ 2026-11-16: **Shipped `v3.1.0`–`v3.1.2`** (security hardening, leaked watcher
  fix `b9fbb58`, `rebar migrate`, declarative config)
- ✓ 2026-11-14: **Graduated `v3.0.0`** (merge-friendly generated files,
  contract prefix numbering retired, `rebar:` abstract refs)
