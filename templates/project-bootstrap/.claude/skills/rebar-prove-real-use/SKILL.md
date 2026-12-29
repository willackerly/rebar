---
name: rebar-prove-real-use
description: Use before declaring any feature, service, UI, or offline/air-gap flow "working," "ready," or "green." Enforces the Real-App Anti-Wrapper Rule, Non-Loopback LAN/TLS verification, Resource/Soak FD+RSS delta checks, provable Topological Air-Gap isolation, and declaring an honest 4-rung receipt (Built | Works on real parts | A person did it | Survived a day).
---

# rebar-prove-real-use — prove it where real users run it

Canonical practices (pointers — do not restate):
- `rebar:practice/test-fidelity` (`rebar doc rebar:practice/test-fidelity --cat`)
- `rebar:practice/airgap-verification` (`rebar doc rebar:practice/airgap-verification --cat`)

## Gate Checklist (before claiming green)

1. **Real app, zero wrappers:** Drive the real production UI/CLI/API surface — never a bespoke demo form or shortcut route bypassing the product.
2. **Real origin, zero security cheats:** Test over real LAN/TLS with valid certificates — never `127.0.0.1`-only and never `--unsafely-treat-insecure-origin-as-secure` or `--disable-web-security` (`rebar run check-decay-patterns` P9/P10).
3. **Soak delta for long-running services:** Capture start/end open FDs, sockets, RSS, and goroutines across sustained load before claiming stability.
4. **Topological air-gap (when claiming offline/DDIL):** Use an isolated VM/bridge/netns with zero host route, zero shared folders, negative-control escape probe, bridge packet capture, cold boot, and skewed clock — never an app checkbox.
5. **Report worst-first & declare the rung:** State longest run duration, failures, and next blocker first, then declare: `Built` | `Works on real parts` | `A person did it` | `Survived a day`.
