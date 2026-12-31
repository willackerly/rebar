package checks

// The checks' --help text: the header comment of the script each check
// replaced, as `sed -n '2,/^$/p' "$0" | sed 's/^# \{0,1\}//'` printed it,
// with the usage lines naming `rebar run <check>` (the scripts are gone);
// the --help golden cases keep it in step.
var scriptHelp = map[string]string{
	"check-fix-commit": "" +
		"check-fix-commit — Gate G enforcement: fix:/regression: commits must\n" +
		"document where the symptom was reproduced.\n" +
		"\n" +
		"Source: feedback/processed/2026-04-24-process-gates-G-through-L.md §Gate G.\n" +
		"\n" +
		"Rule: any commit prefixed `fix:`, `fix(...)`, or `regression:` /\n" +
		"`regression(...)` MUST contain a `Reproduced on:` line in the body\n" +
		"referencing a SHA, deploy URL, log excerpt, or screenshot link. Without\n" +
		"this, the author is fixing a phantom — the user-reported symptom hasn't\n" +
		"been observed independently before fixing began.\n" +
		"\n" +
		"Modes:\n" +
		"  rebar run check-fix-commit                       # check HEAD's commit msg\n" +
		"  rebar run check-fix-commit <commit-msg-file>     # check given file (commit-msg hook usage)\n" +
		"  rebar run check-fix-commit --range <sha>..<sha>  # audit a range of commits\n" +
		"  rebar run check-fix-commit --warn                # flag but don't fail\n" +
		"\n" +
		"Exit code: 0 if all qualifying commits are clean, 1 if any violations.\n" +
		"\n",
	"check-bypass-flags": "" +
		"check-bypass-flags — Gate I enforcement: bypass flags require ticket refs.\n" +
		"\n" +
		"Source: feedback/processed/2026-04-24-process-gates-G-through-L.md §Gate I.\n" +
		"\n" +
		"Rule: any commit whose body mentions a test-bypass flag (--skip-stress,\n" +
		"--skip-tests, --no-verify, --force, SKIP_TESTS=1, etc.) MUST contain a\n" +
		"`Bypass tickets:` line listing the broken-test IDs being deferred. Without\n" +
		"this, the bypass is a quiet escape hatch that ships regressions in\n" +
		"regression-fix PRs.\n" +
		"\n" +
		"The rule covers the COMMIT MESSAGE — it's the audit trail for why a bypass\n" +
		"was chosen. The actual flag invocation (e.g., wrapping promote-to-prod) is\n" +
		"project-specific and lives in your project's deploy scripts.\n" +
		"\n" +
		"Modes:\n" +
		"  rebar run check-bypass-flags                       # check HEAD's commit msg\n" +
		"  rebar run check-bypass-flags <commit-msg-file>     # check given file (commit-msg hook usage)\n" +
		"  rebar run check-bypass-flags --range <sha>..<sha>  # audit a range of commits\n" +
		"  rebar run check-bypass-flags --warn                # flag but don't fail\n" +
		"\n" +
		"Exit code: 0 if all qualifying commits are clean, 1 if any violations.\n" +
		"\n",
	"check-doc-refs": "" +
		"check-doc-refs — Verify that every file referenced from a tracked *.md\n" +
		"is itself tracked in git.\n" +
		"\n" +
		"Catches a class of drift the Tier 2 suite (rebar check) misses: a load-bearing doc\n" +
		"(e.g., FEDERATION-STORIES-DRAFT.md) is added to the working tree, cited\n" +
		"from another doc, but never `git add`-ed. The current repo passes; a\n" +
		"fresh clone fails to resolve the link.\n" +
		"\n" +
		"Source: rebar/feedback/2026-04-21-filedag-cross-ref-and-federation-coord.md §1\n" +
		"\n" +
		"Usage:\n" +
		"  rebar run check-doc-refs           # report broken refs, exit 1 if any\n" +
		"  rebar run check-doc-refs --quiet   # only print failures\n" +
		"  rebar run check-doc-refs --json    # JSON summary on stdout\n" +
		"\n" +
		"Heuristics:\n" +
		"  - Walks every tracked *.md file (`git ls-files '*.md'`).\n" +
		"  - Extracts markdown-link targets: `[text](TARGET)`.\n" +
		"  - Skips: external URLs (http*, mailto, tel, ftp), anchor-only refs (#x),\n" +
		"    home-relative refs (~/...), template placeholders ({...}), allowlisted\n" +
		"    paths from .rebar/doc-refs-allow.txt (one path per line, # for comments).\n" +
		"  - Resolves remaining targets relative to the source file's directory.\n" +
		"  - Fails if resolved target is not in `git ls-files`.\n" +
		"\n",
	"check-decay-patterns": "" +
		"check-decay-patterns — Flag soft-hardening, anti-toy, and anti-skip patterns\n" +
		"that look like done work but ship false greens or longer-fuse failure modes.\n" +
		"\n" +
		"Sources: rebar/feedback/2026-04-24-fidelity-decay-soft-hardening-patterns.md\n" +
		"         rebar/feedback/processed/2026-04-27-e2e-test-bypass-closed-loop-verification-drift.md (P8)\n" +
		"         rebar/practices/test-fidelity.md (P8-P13)\n" +
		"\n" +
		"Thirteen named patterns (grep/structural subset enforced here):\n" +
		"  P1  silenced failure (test.fail / expect.fail)\n" +
		"  P2  inverted assertion in security/audit/regression specs\n" +
		"  P4  keep-in-sync comments (silent drift on upgrade)\n" +
		"  P5  magic-string gating on project.name\n" +
		"  P7  plausible test-only env var names (DISABLE_AUTH, SKIP_VERIFY, ...)\n" +
		"  P8  demo-spec / fidelity:uaks bypasses (loginAs, page.route, storage writes)\n" +
		"  P9  browser-security overrides (--disable-web-security, --ignore-certificate-errors)\n" +
		"  P10 silent-skip live/e2e/integration/airgap tests on unreachable/unconfigured env\n" +
		"  P11 hardcoded pass verdicts / tautology assertions\n" +
		"  P12 toy demo routes (?demo=1/?mock=1) & fake in-app offline/air-gap toggles\n" +
		"  P13 assertion-free test files (advisory by default; --strict-p13 to block)\n" +
		"\n" +
		"Modes:\n" +
		"  rebar run check-decay-patterns              # scan staged files\n" +
		"  rebar run check-decay-patterns --all        # scan everything tracked\n" +
		"  rebar run check-decay-patterns --paths a b  # scan specific paths\n" +
		"  rebar run check-decay-patterns --warn       # flag but don't fail\n" +
		"  rebar run check-decay-patterns --strict-p13 # make P13 blocking\n" +
		"\n" +
		"Exit code: 0 if no blocking findings (or --warn), 1 if blocking findings.\n" +
		"\n",
}
