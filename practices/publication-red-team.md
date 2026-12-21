# Publication & Technical Report Red-Team Protocol

**Read before publishing any external paper, whitepaper, technical brief, or front-page `README.md`.**

---

## Core Principle

Rigor-hardened engineering generates dense audit trails: peer memos, commit hashes, SHA-pinned JSON manifests, and gate receipts. When agents draft external prose directly from those logs, they produce **Lab-Notebook Bleed** — opaque internal IDs in main prose, infrastructure trivia leaking into the Abstract, and 90-word hedge sentences burying the actual contribution.

**Clarity and rigor are orthogonal, not opposites.** A strong technical document reads effortlessly for a sharp cold reader without relaxing a single empirical boundary or dropping a single provenance link.

---

## Release-Channel Headline Discipline (`LC` / `RC` / `main`)

Match claim altitude to release channel maturity:

| Channel | Semver Equivalence | Allowed Claim Altitude |
|---|---|---|
| **`LC` (Lab Candidate)** | `alpha` / `beta` | Vision, intent, experimental observations, and early empirical benchmarks clearly labeled as Lab Candidate. |
| **`RC` (Release Candidate)** | `rc` | Candidate performance claims with explicit scope blocks and reproduction instructions. |
| **`main` (PROD)** | Stable release | **Vision and intent headlines are welcome on `main`.** Unverified empirical performance proof headlines wait for independent audit plus a **`Gaps & Known Limits`** section and live on `LC`/`RC` first. |

---

## Eight Standing Writing Paradigms (`P1–P8`)

### `P1` Cold-Reader First
Write Title, Abstract, Introduction, Method, Results, and Discussion for a sharp domain reader who has never seen the repository, cluster, or git history. Keep unexplained internal milestone IDs, job IDs, wave numbers, host nicknames, and raw commit hashes out of main prose.

### `P2` Two-Layer Separation (Readable Body + Provenance Appendix)
Never delete provenance — relocate it. Keep the Main Body focused on concepts, clean methods, tables/figures, and plain-English scope. Place exact run IDs, commit SHAs, result digests, pre-registration links, and review receipts in **Appendix A (Reproducibility & Provenance Ledger)**, referenced quietly as `[App. A]`.

### `P3` Abstraction-Level Hygiene ("Does This Fact Belong at This Altitude?")

| Section | Belongs Here | Never Belongs Here |
|---|---|---|
| **Title** | Core phenomenon, mechanism, or law | Internal codenames, hardware names, wave numbers |
| **Abstract (`<=200` words)** | (1) Problem, (2) Core mechanism, (3) Headline quantitative results with scope, (4) Key limitation or implication | Cluster topology, node names, internal run IDs, ops workflows (unless topology is the contribution) |
| **Introduction** | Why prior approaches hit a wall, conceptual shift, 3–4 crisp contributions | Chronological diary of failed drafts, internal audit mechanics, raw file paths |
| **Method** | Intuition, clean equations, and one worked example or diagram *first*, then exact algorithm and controls | Inline debug histories, bug fixes from earlier drafts |
| **Experimental Setup** | Exact models, parameter counts, precision, datasets, baselines, and a 1–2 sentence hardware note | Per-job timestamps, scheduler quirks, lease logs (put in Appendix A) |
| **Results** | One-sentence question and answer, clean Table or Figure, one crisp scope sentence | Dense prose dumps of 6+ numbers, nested brackets `(... [...] ...)` |
| **Gaps & Known Limits** | Honest validity boundary, negative or null results, untested regimes, external significance | Excuses, hype words, or ungrounded extrapolation |

> **Default Limitations Heading:** Use **`Gaps & Known Limits`** by default for limitations, untested regimes, and open trade-offs. Reserve *"Where We Lose"* strictly for literal head-to-head metric losses against a named baseline comparator.

### `P4` "State Clearly, Then Qualify Cleanly" (Two-Beat Rhythm)
- **Beat 1:** State the measurement and effect size in one direct, plain-English sentence with zero hype words.
- **Beat 2:** Follow with one clean sentence (or Scope callout) stating replication tier, sample size, comparator, and key caveat.

### `P5` Sentence Budget & Cognitive-Load Ceiling
- Target `<=25–28` words average sentence length in Abstract and Introduction.
- Allow **zero nested parentheses/brackets** in main prose.
- Follow the **Rule of Three** for inline numbers: more than 3–4 numbers belong in a Table or Figure.
- Organize by scientific or engineering logic rather than execution chronology.

### `P6` Figure-First Comprehension ("60-Second Skim Test")
Reading only Title, Abstract, Section Headings, and Figures + Captions should convey 80% of the thesis, mechanism, evidence, and limits in 60 seconds. Every figure caption states:
1. What is shown,
2. The comparator or control, and
3. The single takeaway.

### `P7` Claim-to-Evidence Integrity Lock
Removing jargon must never inflate a claim. Avoid hype terms (`breakthrough`, `bulletproof`, `SOTA`, unqualified `proves`, `game-changing`, `revolutionary`). Keep evidence tiers unmistakable in plain English (`[DISCOVERY]` exploratory probe, `[PILOT]` pre-specified pilot, `[CONFIRMATORY]` frozen pre-registered held-out test), and report negative or null results as first-class findings.

### `P8` Absolute `"From X% -> To Y%"` Anchors & Plain-English Statistics
Never state a bare percentage-point (`pp`) shift without its starting and ending baseline in the same breath — for example, *"improved from 72.0% to 84.5% (+12.5 pp)"*. Define experimental units and statistical intervals in plain English on first use.

---

## Five-Pass Publication Red-Team Protocol (`RT-1..RT-5`)

Pair **Blank-Context** review (catching unstated assumptions, jargon, altitude leaks, and venue critiques) with **Open-Box** review (catching silent numeric drift and dropped caveats):

| Pass | Reviewer Mode | Audit Questions | Hard Pass Gate |
|---|---|---|---|
| **RT-1: Cold-Reader Cognitive-Load Audit** | **Blank-Context** read-only reviewer (never reads repo logs or code) | Flag every token or acronym incomprehensible without repo access, every sentence requiring a re-read, and any paragraph with `>28`-word average or nested brackets. | `0` unexplained internal IDs/acronyms in main prose; `0` re-read flags in Abstract and Intro. |
| **RT-2: Altitude & Scope Audit** | **Blank-Context** read-only reviewer | Audit every sentence against the `P3` Altitude Table; flag ops/hardware trivia in Abstract or Intro, chronological lab-diary ordering, and 4+-number prose dumps. | `0` ops/hardware trivia leaks in Title, Abstract, or Intro; clean logical arc. |
| **RT-3: Prose-to-Truth Anti-Inflation Audit** | **Open-Box** peer reviewer against raw committed JSON/CSV & verified memos | Recompute every table and claim against committed raw evidence; flag dropped scope qualifiers, softened negatives, overstated verbs, or numeric drift. | `0` numeric mismatches, `0` hype-word hits, `0` dropped mandatory caveats. |
| **RT-4: 60-Second Skim & As-Rendered Visual Audit** | Author + direct multimodal PNG/PDF inspection | Read only Title, Abstract, Headings, and Figures/Captions; directly inspect every rendered page and PNG for clipping, label overlap, tiny fonts, or illegible legends. | Self-contained 60-second narrative; `0` visual or layout defects. |
| **RT-5: Hostile Venue Reviewer ("Why Reject?")** | **Blank-Context** senior venue reviewer persona | Write the sharpest 4-point rejection review: (1) novelty vs. prior art, (2) missing baselines/controls, (3) threats to validity, (4) external significance ("so what?"). | Every valid critique answered with existing evidence or explicitly owned in `Gaps & Known Limits`. |

---

## Mechanical Companion: `rebar paper-lint`

Run the advisory mechanical pre-check before launching `RT-1..RT-5`:

```bash
rebar paper-lint docs/whitepaper.md                    # advisory (exit 0)
rebar paper-lint --strict --require-ledger paper.md    # blocking pre-publication gate
```

`rebar paper-lint` mechanically checks Abstract word count (`<=200`), Abstract/Intro average sentence length (`<=28`), nested parentheses/brackets, banned hype words, bare `pp` deltas without `from X% -> to Y%` anchors, leaked internal IDs/hashes outside Appendix A, and optional `RT-1..RT-5` ledger presence.

For ready-to-run Blank-Context and Open-Box reviewer briefs, see [`agents/subagent-prompts/publication-red-team.md`](../agents/subagent-prompts/publication-red-team.md).
