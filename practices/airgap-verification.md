# Air-Gap & DDIL Verification Protocol

**Referenced from AGENTS.md. Read before claiming that any product, service, or workflow operates offline, in a Denied/Disrupted/Intermittent/Limited (DDIL) environment, or across a true air gap.**

---

## Core Principle: Topological Isolation Over App Checkboxes

Never simulate an air gap with an application checkbox, an environment flag (`OFFLINE=1`), or stopping a single daemon on a developer workstation.

App-level toggles fail systematically as air-gap proof:
- A sibling library, browser CDN script, font fetch, OCSP/CRL probe, or telemetry client still silently reaches the internet through the host's default route.
- Cached DNS entries, OS keychain credentials, or shared host volumes mask missing offline bundles and cold-boot failures.
- Turning off one server hides hard dependencies on a second service (identity provider, package mirror, NTP, or key server).

**Rule:** True air-gap verification requires **provable topological network isolation** enforced below the application layer (hypervisor virtual bridge, isolated VM, network namespace, or kernel firewall) with a negative-control escape probe proving zero egress.

---

## Seven Mandatory Verification Controls

Every air-gap or DDIL readiness claim must satisfy all seven controls:

### 1. Isolated Network Topology (Zero Host Route, Zero Shared Folders)
- Run the system under test inside an isolated VM, container network namespace, or dedicated isolated virtual bridge.
- Configure **zero default gateway** to the public internet, **zero routing to the host LAN**, and **zero shared host filesystem mounts** (`virtiofs`, SMB, bind-mounted `$HOME` caches).
- Transfer only the explicitly packaged deployment bundle (same artifact a real operator would carry across the gap).

### 2. Control-VM Escape-Probe Sanity Check (Mandatory Negative Control)
Before running the product workload, prove that isolation is actually enforced from *inside* the isolated guest:
- DNS lookup of a public domain must fail closed.
- Direct TCP/HTTPS connect to a public IP (bypassing DNS) must fail closed.
- Route/ping to the host workstation's external gateway must fail closed.

If *any* escape probe succeeds, abort immediately — the isolation boundary is leaking and any subsequent pass is invalid.

### 3. Isolated-Bridge Packet Capture
- Capture traffic on the isolated virtual bridge (`tcpdump` / packet trace) for the duration of the end-to-end run.
- Verify **zero** unexpected outbound SYN, DNS, OCSP, CDN, or telemetry packets attempting to leave the isolated boundary.
- Inspect failed connection attempts — silent 30-second timeouts on unreachable CDNs or font hosts are real UX/reliability bugs even if the page eventually renders.

### 4. Cold Boot Inside the Air Gap
- Power-cycle or cold-start every service and client *after* entering topological isolation.
- Never warm caches, fetch JWKS/trust bundles, or pre-authenticate online and then unplug the wire as the sole test — prove the stack boots, initializes, and serves real users from a cold isolated state.

### 5. Skewed-Clock Resilience
- Offset the isolated guest's system clock forward and backward beyond standard JWT/TLS skew tolerances (for example, `+/- 10 minutes` and `+/- 24 hours`) without NTP access.
- Verify either bounded graceful operation or clear, actionable operator diagnostics — never silent hangs or opaque 500 crashes.

### 6. Lease, TTL, and Credential Survival
- Exercise token/session expiry, cached policy/key TTL boundaries, and service restarts while isolated.
- Confirm that offline-valid credentials continue functioning within their authorized window and that expired credentials fail closed with diagnostic messages.

### 7. Honest Receipt & Verification Rung
Record air-gap results in the delivery receipt following [`practices/test-fidelity.md`](test-fidelity.md):
- Report **worst-first** (longest run duration, failures, next blocker before pass counts).
- Declare the achieved verification rung (`Works on real parts`, `A person did it`, or `Survived a day`).
- Attach the negative-control escape-probe output and packet-capture summary as evidence.

---

## Anti-Patterns (Automatic Rejection)

| Anti-Pattern | Why It Fails | Required Replacement |
|---|---|---|
| `OFFLINE_MODE=true` checkbox or mock HTTP interceptor | Leaves browser CDNs, OS DNS, and secondary SDKs unchecked | Topological VM / netns / isolated bridge with zero default route |
| Stopping one upstream server on a laptop | Host internet, DNS, and cached `~/.config` still live | Isolated guest with zero shared folders and escape-probe negative control |
| Online warm-start then unplugging Wi-Fi | Hides cold-boot key/bundle/bootstrap failures | Cold boot every component *inside* isolation |
| Silent `t.Skip` / `test.skip` when endpoint unreachable | Reports green CI when the test never ran | Fail closed (enforced by `check-decay-patterns` P10) |

---

## Related Practices

- [`test-fidelity.md`](test-fidelity.md) — verification receipt rungs, Real-App Anti-Wrapper Rule, Non-Loopback Real-Env Rule, and Resource/Soak Hygiene Gate
- [`e2e-testing.md`](e2e-testing.md) — managed test stacks and real-browser journey driving
- [`ux-restraint.md`](ux-restraint.md) — Dual Visual Review Gate for operator/admin air-gap UIs
