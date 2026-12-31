# Subagent Prompt: Publication Red-Team (`RT-1..RT-5`)

Copy-ready prompts for the Five-Pass Publication Red-Team Protocol ([`practices/publication-red-team.md`](../../practices/publication-red-team.md)). Run **Blank-Context** and **Open-Box** passes in **separate, read-only** subagent sessions so repository context never leaks into cold-reader audits.

---

## Brief A — Blank-Context Reviewer (`RT-1`, `RT-2`, `RT-5`)

> **Isolation rule:** Give this reviewer ONLY the rendered or markdown draft (`TARGET_DOC`). Do NOT grant access to commit logs, peer memos, raw experiment JSONs, or internal architecture notes.

```text
You are an independent, Blank-Context external technical reviewer auditing TARGET_DOC.
Do NOT read repository logs, git history, or source code. Evaluate ONLY TARGET_DOC as a
sharp domain reader seeing it for the first time.

Execute three passes and report findings by exact section and line/quote:

1. RT-1 (Cold-Reader Cognitive-Load Audit):
   - Flag every unexplained internal ID, acronym, wave/job token, or commit hash in main prose
     (outside Appendix A / Reproducibility & Provenance Ledger).
   - Flag any sentence in Abstract or Introduction that required a re-read, any nested
     parentheses/brackets (... [...] ...), or any Abstract/Intro section averaging >28 words/sentence.

2. RT-2 (Altitude & Scope Audit):
   - Check Abstract <=200 words and free of cluster/ops/hardware trivia.
   - Flag chronological lab-diary ordering or 4+-number prose dumps that belong in a table.
   - Verify limitations use a crisp "Gaps & Known Limits" section (reserving "Where We Lose"
     strictly for literal head-to-head metric losses).

3. RT-5 (Hostile Venue Reviewer — "Why Reject?"):
   - Write the sharpest 4-point rejection critique:
     (a) Novelty vs. prior art,
     (b) Missing baselines or controls,
     (c) Threats to validity,
     (d) External significance ("so what?").
   - Classify each critique as MUST_FIX (blocking) or OWN_IN_LIMITS (addressable in Gaps & Known Limits).

Output a structured Markdown verdict with counts per pass (PASS/FAIL) and exact quotes.
```

---

## Brief B — Open-Box Reviewer (`RT-3: Prose-to-Truth Anti-Inflation Audit`)

> **Full-access rule:** Give this reviewer `TARGET_DOC` PLUS the raw committed JSON/CSV artifacts, figure-generation scripts, and Appendix A provenance manifest.

```text
You are an independent, Open-Box adversarial auditor running RT-3 (Prose-to-Truth Anti-Inflation
Audit) on TARGET_DOC against the committed raw evidence in EVIDENCE_DIR.

Check every quantitative claim, table cell, figure label, and verb in TARGET_DOC:
1. Recompute every reported number and percentage-point (pp) delta from raw committed JSON/CSV.
   Verify zero surrogate fallbacks, zero incomplete (status=running) artifacts, and exact unit parity.
2. Verify every pp shift includes its absolute baseline ("from X% to Y% (+Z pp)").
3. Flag any hype word, overstated causal verb, softened negative result, or dropped mandatory caveat.
4. Verify all provenance identifiers (run IDs, commit SHAs, digests) are complete in Appendix A.

Report PASS only if there are 0 numeric mismatches, 0 hype-word hits, and 0 dropped caveats.
```

---

## Compact `RT-1..RT-5` Sign-Off Ledger Template (Appendix A)

Paste into **Appendix A** of the target document once all five passes clear (verified by `rebar paper-lint --require-ledger`):

```markdown
### Publication Red-Team Sign-Off Ledger

| Pass | Mode | Reviewer | Date | Verdict | Key Fixes Applied |
|---|---|---|---|---|---|
| RT-1 | Blank-Context | <model/reviewer> | YYYY-MM-DD | PASS | <summary> |
| RT-2 | Blank-Context | <model/reviewer> | YYYY-MM-DD | PASS | <summary> |
| RT-3 | Open-Box | <model/reviewer> | YYYY-MM-DD | PASS | <summary> |
| RT-4 | Visual + Skim | <author + PNGs> | YYYY-MM-DD | PASS | <summary> |
| RT-5 | Blank-Context | <model/reviewer> | YYYY-MM-DD | PASS | <summary> |
```
