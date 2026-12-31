# Practices

Reference guides for specific workflows. AGENTS.md contains the mandatory foundations — these files go deeper on specialized topics.

**Read these when the situation calls for it, not every session.**

| Practice | When to Read |
|----------|-------------|
| [Session Lifecycle](session-lifecycle.md) | Starting, checkpointing, or ending a session; marathon sessions |
| [Peer-Inbox Watching](inbox-watch.md) | Coordination phases with federated peer repos exchanging inbox memos — live deposit notifications |
| [Inbox Protocol](inbox-protocol.md) | Writing the memos themselves — naming grammar, type vocabulary, confidence labels, crossed-memo handling; when a memo beats a synchronous ask |
| [Federation](federation.md) | Owning or consuming contracts across repos; the four principles |
| [Federation Outbox](federation-outbox.md) | Notifying consumers when owned contracts change |
| [Test Fidelity](test-fidelity.md) | Judging what a test actually proves; verification receipt rungs; UAKS; Real-App Anti-Wrapper, Non-Loopback Real-Env, Soak, and P9–P13 anti-toy/anti-skip gates |
| [Air-Gap & DDIL Verification](airgap-verification.md) | Proving offline/DDIL operation via isolated VMs (`tc netem` + virtual NIC link cuts), escape probes, packet capture, cold boot, and skewed clocks |
| [Spike-First Contracts](spike-first-contracts.md) | Writing a contract when the design is still uncertain |
| [Contract Supersession](contract-supersession.md) | Version-bumping, superseding, and migrating implementing files |
| [Multi-Agent Orchestration](multi-agent-orchestration.md) | Planning fan-out, launching subagents, pre-launch audit |
| [Regression Fix Protocol](regression-fix-protocol.md) | Fixing a bug that a test should have caught |
| [Worktree Collaboration](worktree-collaboration.md) | Coordinating parallel agents, merge strategy, conflict resolution |
| [Busy Repos](busy-repos.md) | Several PRs open at once and rebar's generated files conflict on every merge |
| [Red Team Protocol](red-team-protocol.md) | Mandatory periodic independent cross-family adversarial audits (including test-fidelity & anti-toy checks) before releases and per sprint |
| [Publication Red-Team Protocol](publication-red-team.md) | External papers, whitepapers, technical briefs, and front-page READMEs (`P1–P8`, `RT-1..RT-5`, `rebar paper-lint`) |
| [Visual Fidelity](visual-fidelity.md) | Projects that produce visual output (renderers, PDF, images) |
| [UX Restraint & Diagram Clarity](ux-restraint.md) | Designing or reviewing any web UI, dashboard view, architecture/network diagram, or slide series (`<5s` single-JTBD glance, Phase-0 wireframes, Dual Visual Review Gate) |
| [Diagram and Document Assets](diagram-and-document-assets.md) | A figure outgrows an ASCII fence; a deliverable must open in Word or PowerPoint |
| [E2E Testing](e2e-testing.md) | Setting up or debugging E2E test infrastructure |
| [Deployment Patterns](deployment-patterns.md) | Deploying to production, debugging deploy failures |
