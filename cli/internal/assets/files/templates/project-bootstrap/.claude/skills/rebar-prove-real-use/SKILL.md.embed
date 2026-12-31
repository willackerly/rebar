---
name: rebar-prove-real-use
description: Use before declaring any feature, service, UI, or offline/air-gap flow "working," "ready," or "green." Enforces the Real-App Anti-Wrapper Rule, Non-Loopback LAN/TLS verification, Resource/Soak FD+RSS delta checks, provable Topological Air-Gap isolation, and declaring an honest 4-rung receipt (Built | Works on real parts | A person did it | Survived a day).
---

# rebar-prove-real-use — prove it where real users run it

Canonical practices (pointers — do not restate):
- `rebar:practice/test-fidelity` (`rebar doc rebar:practice/test-fidelity --cat`)
- `rebar:practice/airgap-verification` (`rebar doc rebar:practice/airgap-verification --cat`)
- `rebar:practice/red-team-protocol` (`rebar doc rebar:practice/red-team-protocol --cat`)

## Gate Checklist (before claiming green)

1. **Real app, zero wrappers or toys:** Drive the real production UI/CLI/API surface — never `?demo=1`/`?mock=1` shortcuts, bespoke demo wrappers, hardcoded pass verdicts, or assertion-free specs (`rebar run check-decay-patterns --all` P11–P13).
2. **Real origin, zero security cheats:** Test over real LAN/TLS with valid certificates — never `127.0.0.1`-only, never browser security overrides (P9), and never silent live-test skips (P10).
3. **Soak delta for long-running services:** Capture start/end open FDs, sockets, RSS, and goroutines across sustained load before claiming stability.
4. **Isolated VMs for air-gap & DDIL chaos:** Use isolated KVM/Hyper-V/`vz` VMs + `tc netem` + virtual NIC link cuts (`virsh domif-setlink`), zero host-NIC mutations, zero shared folders, negative-control escape probe, packet capture, cold boot, and skewed clock — never an app checkbox (P12).
5. **Periodic independent audit & honest receipt:** Schedule fresh-context cross-family adversarial audits, report worst-first (longest run, failures, next blocker), and declare: `Built` | `Works on real parts` | `A person did it` | `Survived a day`.
