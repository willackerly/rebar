# Red Team Protocol

**Referenced from AGENTS.md. Read before running adversarial quality reviews.**

---

## Mandatory Periodic Independent Audits

Green CI is not proof of correctness. Same-author tests systematically drift into closed-loop false greens — hardcoded `'pass'` harnesses, assertion-free `console.log` E2E specs, count-only assertions hiding semantic corruption, toy `?demo=1` routes, fake offline checkboxes, and silently skipped critical tests.

### Required Cadence
1. **Release / promotion gate:** Before every `RC` or `main` promotion.
2. **High-risk milestone gate:** After any milestone touching auth, crypto, data integrity, UI workflows, offline/DDIL behavior, or external dependencies.
3. **Periodic standing cadence:** At least once per active sprint (or every ~20 feature commits / weekly on fast-moving repos), **even when CI is 100% green**.

### Independence Rule (Break Closed-Loop Drift)
- **Fresh context:** The auditor MUST run in a clean session with zero shared author history.
- **Cross-family where feasible:** Prefer an auditor from a different model family or a second human/agent team so shared blind spots do not cancel out.
- **No self-grading:** The author who wrote the implementation and its test suite cannot sign off on the periodic adversarial audit.
- **Mechanical pre-scan:** Run `rebar run check-decay-patterns --all` (P1–P13) before manual review so trivial bypasses, hardcoded pass verdicts, fake air-gap flags, silent live-test skips, and assertion-free specs fail mechanically first.

---

## How It Works

A red team review uses **five adversarial personas**, each examining
the codebase from a different angle. The personas are complementary — each
finds classes of bugs the others miss.

**Two modes:**

| Mode | How | When |
|------|-----|------|
| **Single-agent** | One independent agent wears all 5 hats, produces a unified report | Quick review, smaller scope |
| **Fan-out** | One independent agent per persona, each produces independent findings | Deep review, release gate, periodic audit |

For single-agent mode, use `agents/subagent-prompts/red-team.md`.
For fan-out, assign each persona to a separate fresh-context agent with the relevant
section of the template.

---

## The Five Personas

### 1. Adversarial User

**Mindset:** "I'm going to try every wrong input, every edge case, every
abuse scenario. I want to break this."

**Looks for:**
- What happens with empty inputs, null values, extreme lengths?
- What happens when I do things out of order?
- What happens when I spam-click, double-submit, or navigate away mid-operation?
- What happens with Unicode, RTL text, emoji, special characters?
- What can I access that I shouldn't be able to?

**Output:** Bug reports with exact reproduction steps.

### 2. Performance Engineer

**Mindset:** "I'm going to find every O(n^2), every memory leak, every
unnecessary re-render, every bundle bloat."

**Looks for:**
- Nested loops over large collections (O(n^2) or worse)
- Unbounded growth: caches without eviction, arrays that only grow, event
  listeners that only add
- Unnecessary re-renders (React: missing memoization, unstable references)
- Large bundle imports (importing all of lodash for one function)
- Database queries in loops (N+1 problem)
- Synchronous I/O on the main thread

**Output:** Performance findings with estimated impact and suggested fix.

### 3. Security Analyst

**Mindset:** "I'm an attacker. What's the cheapest path to exfiltration,
escalation, or denial of service?"

**Looks for:**
- Input injection: SQL, XSS, command injection, path traversal
- Auth/authz gaps: missing checks, client-only validation, token handling
- Crypto misuse: weak algorithms, nonce reuse, missing key zeroization
- Data exposure: secrets in logs, debug endpoints in prod, verbose errors
- Dependency risks: known CVEs, unmaintained packages, supply chain

**Output:** Security findings with severity (Critical/High/Medium/Low),
attack vector, blast radius, and remediation.

For a deeper security-focused review, use the standalone
`agents/subagent-prompts/security-surface-scan.md` template.

### 4. Fidelity & Anti-Toy Auditor

**Mindset:** "Are the tests grading real behavior, and does the system preserve data accurately across every transformation — or is a green suite hiding broken semantics?"

**Looks for (Test Fidelity & Anti-Toy):**
- Hardcoded `'pass'` verdicts or tautology assertions (`expect(true).toBe(true)`, `verdict = "pass"`) — also checked by `check-decay-patterns` P11
- Assertion-free tests (`console.log` / `print`-only E2E specs that exit 0 on broken pages) — also checked by P13
- Count-only or shape-only assertions (`length > 0`, `status === 200`) that hide semantic corruption, wrong content, or inverted logic
- Toy demo routes, wrappers, or query shortcuts (`?demo=1`, `?mock=1`) bypassing the real production app — also checked by P12
- Fake in-app offline/air-gap checkboxes instead of VM/netns topological isolation (`practices/airgap-verification.md`) — also checked by P12
- Silently skipped or unlinked critical tests (`t.Skip` / `test.skip` / `pytest.skip` without a linked tracking issue or failing closed) — also checked by P10

**Looks for (Data & Visual Fidelity):**
- Data loss in format conversions (import/export, serialization)
- Silent truncation (strings, numbers, precision), encoding drift (UTF-8, binary, base64), type coercion surprises
- Visual fidelity: rendered output matches source data and passes the Dual Visual Review Gate (`practices/visual-fidelity.md`, `practices/ux-restraint.md`)

**Output:** Fidelity & anti-toy findings with file:line, exact false-green mechanism, before/after comparison, and severity. See [`practices/test-fidelity.md`](test-fidelity.md).

### 5. API/Contract Reviewer

**Mindset:** "Does this code do what its contract says? Are the interfaces
clean, the error handling consistent, the types correct?"

**Looks for:**
- Contract violations: behavior doesn't match specification
- Error handling: inconsistent error types, swallowed errors, missing cases
- Type safety: `any` casts, unchecked type assertions, unsafe conversions
- Interface design: leaky abstractions, God objects, unclear boundaries
- Missing contracts: behavior exists but no contract covers it

**Output:** Contract findings with severity, file:line, and suggested fix.

This persona is closely related to the `architect` role agent and the
`agents/subagent-prompts/contract-audit.md` template.

---

## Running a Red Team

### Step 1: Define Scope

What are you reviewing? Be specific:
- A single component: `src/auth/`
- A feature area: "everything related to document signing"
- A recent change set: "all commits since v2.1.0"
- The full application: "everything"

### Step 2: Launch the Review

**Single-agent mode (quick):**
```
Agent(prompt: "Read agents/subagent-guidelines.md for behavioral rules.
              Read agents/subagent-prompts/red-team.md for your task.
              Parameters: TARGET=src/auth/ OUTPUT=agents/results/red-team-auth.json")
```

**Fan-out mode (deep):**
Launch 3-5 agents, each with one persona and the relevant scope.
Use worktree isolation if any persona might suggest code changes.

### Step 3: Triage the Report

1. **Group findings by root cause**, not by persona. If the adversarial
   user and the security analyst both found the same input validation gap,
   that's one issue with two symptoms, not two issues.

2. **Prioritize:** Critical → High → Medium → Low

3. **Build the fix DAG:** Which fixes are independent? Which depend on
   others? Independent fixes can be parallelized.

### Step 4: Fix, Verify, and File the Audit Receipt

1. Fan out agents on independent fix clusters
2. Run the relevant test suite + `rebar run check-decay-patterns --all` after each fix
3. Re-run the specific red team checks that found the issues (verify negative controls fail RED before fixing and pass GREEN after)
4. File a **worst-first** audit receipt: longest run duration, open Critical/High findings, and next blocker *before* pass totals, plus the achieved verification rung (`Built | Works on real parts | A person did it | Survived a day`)

---

## Related Practices & Templates

| If you need... | Use... |
|----------------|--------|
| Full code & test-fidelity red team | `agents/subagent-prompts/red-team.md` (this protocol) |
| External paper / README red team | [`publication-red-team.md`](publication-red-team.md) (`RT-1..RT-5`, `rebar paper-lint`) |
| Test-fidelity ladder & P1–P13 gates | [`test-fidelity.md`](test-fidelity.md) |
| VM-based DDIL & air-gap chaos | [`airgap-verification.md`](airgap-verification.md) |
| Deep security / UX / contract pass | `security-surface-scan.md`, `ux-review.md`, `contract-audit.md` |

**Recommended workflow for releases:**
1. Run `rebar run check-decay-patterns --all` (mechanical anti-toy / anti-skip pre-scan)
2. Independent cross-family red team (breadth across all 5 personas) → fix Critical/High clusters
3. Specialized depth reviews where clusters appeared → re-run full verification cascade

---

## Anti-Patterns

### 1. "We'll red-team it after launch"

After launch, you're fixing bugs under pressure. Red team before launch,
when you can fix things calmly.

### 2. "The security persona found nothing, so we're secure"

One persona's "nothing found" means nothing when the scope was limited.
Security review is complementary to, not a substitute for, a dedicated
security surface scan.

### 3. "We fixed all 18 issues, ship it"

The fix for issue #7 might have introduced issue #19. Always re-run the
test suite after the fix campaign, and consider a mini red-team on the
fix commits themselves.
