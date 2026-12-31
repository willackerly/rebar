# Air-Gap & DDIL Verification Protocol

**Referenced from AGENTS.md. Read before claiming that any product, service, or workflow operates offline, in a Denied/Disrupted/Intermittent/Limited (DDIL) environment, or across a true air gap.**

---

## Core Principle: Isolated VMs & Topological Fault Injection Over App Checkboxes

Never simulate an air gap or DDIL link with an application checkbox, an environment flag (`OFFLINE_MODE=1`), a mock HTTP interceptor, or stopping a single daemon on a developer workstation — and never mutate the developer or CI host's primary networking.

App-level toggles fail systematically as offline proof:
- Sibling libraries, browser CDN scripts, font fetches, OCSP/CRL probes, and telemetry clients still reach the internet over the host's default route.
- Cached DNS entries, OS keychains, and shared host volumes mask missing offline bundles and cold-boot failures.
- Host-level firewall experiments risk locking out SSH, VPN, or CI control planes and cannot test asymmetric multi-node partitions.

**Rule:** True air-gap and DDIL verification MUST run inside **isolated VMs** with **below-the-application network topology and fault injection** (`tc netem` + virtual NIC link cuts) and a negative-control escape probe proving zero unintended egress. Fake offline/air-gap toggles in tests fail mechanically under `rebar run check-decay-patterns` (`P12`).

---

## VMs-as-SOP for Arbitrary DDIL & Multi-Node Chaos Testing

Use isolated guest VMs on a private virtual switch/bridge as the standard REBAR testbed whenever testing degraded links, hard network cuts, or multi-node partition heals:

- **Hypervisor stack (vendor-neutral):**
  - **Linux:** KVM / QEMU / libvirt (`virsh` + isolated libvirt bridge)
  - **macOS (Apple Silicon):** Apple Virtualization.framework (`vz`, Lima, Tart, or UTM)
  - **Windows:** Hyper-V (`New-VMSwitch -SwitchType Private` + `Disconnect-VMNetworkAdapter`)
- **Host protection:** Keep all chaos rules inside the guest VMs or on their dedicated virtual bridge/tap interfaces — **zero** mutations to the host workstation's primary NIC or default route.

### Three Mandatory Below-the-App Fault Injectors

| Scenario | Mechanical Fault Injector (Below the App) | What to Verify |
|---|---|---|
| **Degraded / intermittent link** | Linux kernel `tc qdisc replace dev <iface> root netem delay 250ms 50ms loss 15% rate 256kbit` (add `corrupt`/`duplicate` for protocol stress) | Bounded retries, backpressure, clear UX progress/diagnostics, zero silent corruption |
| **Hard link cut (cable pull)** | Hypervisor virtual NIC disconnect (`virsh domif-setlink <vm> <iface> down`, Hyper-V `Disconnect-VMNetworkAdapter`, or guest `ip link set <data-iface> down`) | Fail-closed or queued offline behavior; zero unhandled crashes or infinite hangs |
| **Multi-node asymmetric partition & heal** | Combine per-VM fault states across 3+ guest VMs (e.g., Node A degraded via `tc netem`, Node B hard-cut via `domif-setlink ... down`, Node C healthy), then restore (`domif-setlink ... up` + `tc qdisc del dev <iface> root`) | Clean partition heal, deterministic state convergence, zero duplicate/lost transactions, bounded FD/RSS recovery |

---

## Seven Mandatory Verification Controls

Every air-gap or DDIL readiness claim must satisfy all seven controls:

### 1. Isolated VM Network Topology (Zero Host Route, Zero Shared Folders)
- Run all nodes under test inside isolated VMs on a private virtual bridge with **zero default gateway** to the public internet, **zero routing to the host LAN**, and **zero shared host filesystem mounts** (`virtiofs`, SMB, bind-mounted `$HOME` caches).
- Transfer only the explicitly packaged deployment artifact a real operator would carry across the gap.

### 2. Control-VM Escape-Probe Sanity Check (Mandatory Negative Control)
Before running the product workload, prove isolation from *inside* each isolated guest:
- DNS lookup of a public domain must fail closed.
- Direct TCP/HTTPS connect to a public IP (bypassing DNS) must fail closed.
- Route/ping to the host workstation's external gateway must fail closed.

If *any* escape probe succeeds, abort immediately — the boundary is leaking and any subsequent pass is invalid.

### 3. Isolated-Bridge Packet Capture
- Capture traffic on the isolated virtual bridge (`tcpdump` / packet trace) across the full run.
- Verify **zero** unexpected outbound SYN, DNS, OCSP, CDN, or telemetry packets attempting to escape, and flag silent 30-second timeouts on unreachable third-party hosts as real defects.

### 4. Cold Boot Inside the Air Gap
- Power-cycle or cold-start every VM, service, and client *after* entering topological isolation.
- Never warm caches, fetch JWKS/trust bundles, or pre-authenticate online before pulling the virtual NIC as the sole test.

### 5. Skewed-Clock Resilience
- Offset guest clocks forward and backward beyond JWT/TLS skew tolerances (for example, `+/- 10 minutes` and `+/- 24 hours`) without NTP access.
- Verify bounded graceful operation or actionable operator diagnostics — never silent hangs or opaque 500 crashes.

### 6. Lease, TTL, Partition-Heal, and Credential Survival
- Exercise token/session expiry, cached policy/key TTL boundaries, service restarts, and virtual NIC cut-and-heal cycles while isolated.
- Confirm offline-valid credentials survive within their authorized window, expired credentials fail closed with diagnostics, and post-heal replication converges cleanly.

### 7. Honest Receipt & Verification Rung
Record results following [`practices/test-fidelity.md`](test-fidelity.md):
- Report **worst-first** (longest run duration, failures, next blocker before pass counts).
- Declare the achieved verification rung (`Works on real parts`, `A person did it`, or `Survived a day`).
- Attach the negative-control escape-probe output, `tc netem` / `domif-setlink` fault matrix, and packet-capture summary as evidence.

---

## Anti-Patterns (Automatic Rejection)

| Anti-Pattern | Why It Fails | Required Replacement |
|---|---|---|
| `OFFLINE_MODE=true` checkbox or mock HTTP interceptor | Leaves browser CDNs, OS DNS, and secondary SDKs unchecked (`check-decay-patterns` P12) | Isolated VMs + private virtual bridge + `tc netem` / `virsh domif-setlink` |
| Mutating the host workstation's primary NIC/firewall | Risks breaking host SSH/VPN/CI control plane; cannot test multi-node asymmetric partitions | Isolated KVM/Hyper-V/`vz` guest VMs with fault injection confined to guest/bridge interfaces |
| Online warm-start then unplugging Wi-Fi | Hides cold-boot key/bundle/bootstrap failures | Cold boot every component *inside* isolation |
| Silent `t.Skip` / `test.skip` when endpoint unreachable | Reports green CI when the test never ran (`check-decay-patterns` P10) | Fail closed |

---

## Related Practices

- [`test-fidelity.md`](test-fidelity.md) — verification receipt rungs, Real-App Anti-Wrapper Rule, Non-Loopback Real-Env Rule, and P9–P13 mechanical checks
- [`red-team-protocol.md`](red-team-protocol.md) — periodic independent cross-family adversarial audits
- [`e2e-testing.md`](e2e-testing.md) — managed test stacks and real-browser journey driving
- [`ux-restraint.md`](ux-restraint.md) — Dual Visual Review Gate for operator/admin air-gap UIs
