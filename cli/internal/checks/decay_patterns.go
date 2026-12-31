package checks

import (
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/willackerly/rebar/cli/internal/gitx"
)

// check-decay-patterns: flag soft-hardening patterns (silenced failures,
// inverted assertions, keep-in-sync comments, magic-string gating,
// plausible test-only env names, demo-spec bypasses) in spec, test, test
// config and workflow files. Native port of scripts/check-decay-patterns.sh.
func init() {
	register(&Check{Name: "check-decay-patterns", Run: runDecayPatterns})
}

// A decayPattern is one of the script's scans: grep -nEi regex.
type decayPattern struct {
	id      string
	re      *regexp.Regexp
	message string
	// files picks the files of the scan set it scans (nil: all).
	files func(root string, scan []string) []string
	// skipLine, when non-nil, suppresses context-dependent false positives.
	skipLine func(lines []string, idx int) bool
}

var decayPatterns = []decayPattern{
	{
		id:      "P1-silenced-failure",
		re:      regexp.MustCompile(`(?i)(testInfo\.fail|test\.fail|it\.fail|describe\.fail|expect\.fail)\(`),
		message: "Pattern 1 (silenced failure): use a real failing assertion + CI continue-on-error instead — silencing the test makes the bug invisible to anyone glancing at the dashboard.",
	},
	{
		id:      "P2-inverted-assertion",
		re:      regexp.MustCompile(`(?i)\.(toBe\(null\)|toBeNull\(\)|toEqual\(\[\]\)|not\.toContain)`),
		message: "Pattern 2 (inverted assertion): assertion passes when the thing being tested is broken — a future engineer 'fixing' this test will silently elide the signal. Restate positively + use expected-fail at the workflow level. Or pair with a negative-control test that stages the violation.",
		files: func(_ string, scan []string) []string {
			var sec []string
			for _, f := range scan {
				if globMatch("*security*", f) || globMatch("*audit*", f) || globMatch("*regression*", f) || globMatch("*detector*", f) {
					sec = append(sec, f)
				}
			}
			return sec
		},
	},
	{
		id:      "P4-keep-in-sync",
		re:      regexp.MustCompile(`(?i)(keep[[:space:]]+(this|in|them)[[:space:]]+(in[[:space:]]+)?sync|update[[:space:]]+when[[:space:]]+upgrading|mirrors[[:space:]]+the[[:space:]]+upstream)`),
		message: "Pattern 4 (silent drift on upgrade): a comment saying 'keep in sync' is a wish. Read the source of truth at runtime and throw on parse failure, instead of hand-copying.",
	},
	{
		id:      "P5-magic-string-gating",
		re:      regexp.MustCompile(`(?i)testInfo\.project\.name[[:space:]]*[!=]==?[[:space:]]*['"]`),
		message: "Pattern 5 (magic-string gating): renaming the project silently breaks the gate, no compile error. Use testInfo.project.metadata.<flag> instead — moving metadata with the project definition makes the coupling explicit.",
	},
	{
		id:      "P7-plausible-env-name",
		re:      regexp.MustCompile(`(?i)(VITE_ALLOW_ALL|ALLOW_ALL_HOSTS|DISABLE_AUTH|SKIP_VERIFY|BYPASS_(AUTH|TLS|CORS))`),
		message: "Pattern 7 (too-plausible-to-refuse): this env var name reads like normal infrastructure config — a deploy script copy-paste won't be flagged. Make the name long and obviously test-only (e.g., FOO_PLAYWRIGHT_REAL_CHROME_LOOSENING) and require a second test-only env var to activate.",
	},
	{
		id:      "P8-demo-bypass",
		re:      regexp.MustCompile(`(?i)(loginAs[[:space:]]*\(|installSessionCookie|userManager\.storeUser|sessionStorage\.setItem|localStorage\.setItem|addInitScript|addCookies[[:space:]]*\(|page\.route[[:space:]]*\(|route\.fulfill|page\.evaluate|request\.(post|get|put|delete)[[:space:]]*\()`),
		message: "Pattern 8 (demo-spec bypass): a demo-claiming or uaks-declared spec must use only what a user at a keyboard could do — no state injection, no network mocks, no API-direct user actions. Move the shortcut to a lower-fidelity spec (and name the helper STUB_/INJECT_/BYPASS_), or drop the demo claim. See practices/test-fidelity.md.",
		files:   demoFiles,
	},
	{
		id:      "P9-browser-security-override",
		re:      regexp.MustCompile(`(?i)(--unsafely-treat-insecure-origin-as-secure|--disable-web-security|--allow-running-insecure-content|--ignore-certificate-errors)`),
		message: "Pattern 9 (browser-security override): disabling browser origin/TLS security hides real LAN/HTTPS failures (crypto.subtle, CORS, mixed content, cert trust). Test over a real TLS/LAN origin with valid certificates instead. See practices/test-fidelity.md Gate 4.",
	},
	{
		id:      "P10-silent-skip-live-test",
		re:      regexp.MustCompile(`(?i)(t\.Skipf?|test\.skip|it\.skip|pytest\.skip|unittest\.skip)[[:space:]]*\([^)]*(unreachable|not[[:space:]]+running|not[[:space:]]+configured|connection[[:space:]]+refused|unavailable|offline|no[[:space:]]+(server|network|cluster|endpoint)|cannot[[:space:]]+connect|dial[[:space:]]+tcp|missing[[:space:]]+(env|cred|token|url)|skipping[[:space:]]+(live|e2e|integration))`),
		message: "Pattern 10 (silent-skip live test): live/E2E/integration/airgap tests must fail closed when the system under test is unreachable or unconfigured — silently skipping turns a broken environment into a false green. See practices/test-fidelity.md Gate 4.",
		files:   liveTestFiles,
	},
	{
		id:      "P11-hardcoded-pass-verdict",
		re:      regexp.MustCompile(`(?i)(expect[[:space:]]*\([[:space:]]*(true|1)[[:space:]]*\)[[:space:]]*\.[[:space:]]*(toBe[[:space:]]*\([[:space:]]*(true|1)[[:space:]]*\)|toBeTruthy[[:space:]]*\([[:space:]]*\))|assert\.True[[:space:]]*\([^,]+,[[:space:]]*true[[:space:]]*\)|assertEqual[[:space:]]*\([[:space:]]*1[[:space:]]*,[[:space:]]*1[[:space:]]*\)|^[[:space:]]*assert[[:space:]]+True([[:space:]]*(#.*)?)?$|\b(verdict|test_?result|suite_?status|gate_?result|check_?result)[[:space:]]*[:=][[:space:]]*['"](pass|passed|green)['"])`),
		message: "Pattern 11 (hardcoded pass verdict / tautology assertion): test or harness hardcodes a green verdict instead of asserting real system behavior. Assert actual state/semantics and pair with a negative control. See practices/test-fidelity.md and practices/red-team-protocol.md.",
		files:   testCodeFiles,
		skipLine: isBenignP11Line,
	},
	{
		id:      "P12-toy-or-fake-airgap-bypass",
		re:      regexp.MustCompile(`(?i)([?&](demo|mock|fake_?offline|fake_?airgap|skip_?auth)=(1|true|yes)\b|\b(fakeAirgap|fake_airgap|mockOffline|mock_offline|simulateOffline|simulate_offline|SIMULATE_AIRGAP|FAKE_AIRGAP)\b|\bOFFLINE_MODE[[:space:]]*[:=][[:space:]]*['"]?(1|true)['"]?)`),
		message: "Pattern 12 (toy demo / fake air-gap bypass): never route tests through ?demo=1/?mock=1 shortcuts or in-app fake offline/air-gap toggles. Drive the real production app and use VM/netns topological isolation (tc netem / virtual NIC link cuts) for DDIL proof. See practices/test-fidelity.md Gate 3 and practices/airgap-verification.md.",
		files:   testAndConfigFiles,
	},
}

// testCodeFiles picks test/spec source files in scan (never configs or workflows).
func testCodeFiles(_ string, scan []string) []string {
	var out []string
	for _, f := range scan {
		if globMatch("*.config.*", f) || globMatch(".github/workflows/*", f) {
			continue
		}
		out = append(out, f)
	}
	return out
}

// testAndConfigFiles picks test/spec and test config files (never CI workflows).
func testAndConfigFiles(_ string, scan []string) []string {
	var out []string
	for _, f := range scan {
		if globMatch(".github/workflows/*", f) {
			continue
		}
		out = append(out, f)
	}
	return out
}

var (
	p11TautologyRE   = regexp.MustCompile(`(?i)(expect[[:space:]]*\([[:space:]]*(true|1)[[:space:]]*\)|assert\.True[[:space:]]*\([^,]+,[[:space:]]*true[[:space:]]*\)|assertEqual[[:space:]]*\([[:space:]]*1[[:space:]]*,[[:space:]]*1[[:space:]]*\)|^[[:space:]]*assert[[:space:]]+True([[:space:]]*(#.*)?)?$)`)
	p11MatcherCtxRE  = regexp.MustCompile(`(?i)(\bexpect\s*\(|\.(?:toEqual|toMatchObject|toStrictEqual|toContainEqual|toHaveBeenCalledWith|toBe)\s*\(|\bassert(?:Equal|DictEqual|In|\.Equal)|require\.Equal|\b(?:deepEqual|strictEqual|deepStrictEqual)\s*\(|==|!=)`)
	p11FailFlipRE    = regexp.MustCompile(`(?i)(\b(?:fail|failed|error|err|false|reject|rejected|deny|denied|block|blocked|red|broken)\b|t\.(?:Error|Errorf|Fatal|Fatalf|Fail))`)
)

// isBenignP11Line suppresses two empirically observed P11 false-positive shapes
// while always keeping tautology assertions (expect(true).toBe(true), etc.):
//  1. verdict: 'pass' inside an assertion matcher (e.g. expect(x).toEqual({ verdict: 'pass' }))
//     on the same line or within the preceding 3 lines of a multi-line matcher.
//  2. imperative default-then-flip (e.g. s.Verdict = "PASS" followed within 10 lines
//     by a conditional flip to FAIL/ERROR/false).
func isBenignP11Line(lines []string, idx int) bool {
	line := lines[idx]
	if p11TautologyRE.MatchString(line) {
		return false
	}
	// Check same line and up to 3 preceding lines for an enclosing assertion matcher.
	start := idx - 3
	if start < 0 {
		start = 0
	}
	for i := start; i <= idx; i++ {
		if p11MatcherCtxRE.MatchString(lines[i]) {
			return true
		}
	}
	// Look ahead up to 10 lines for an imperative conditional flip to fail/error/false.
	end := idx + 10
	if end >= len(lines) {
		end = len(lines) - 1
	}
	for i := idx + 1; i <= end; i++ {
		if p11FailFlipRE.MatchString(lines[i]) {
			return true
		}
	}
	return false
}

// Structural detectors for P13-assertion-free-test (file-level advisory check).
var (
	jsTestDefRE   = regexp.MustCompile(`\b(?:test|it)\s*\(`)
	jsAssertRE    = regexp.MustCompile(`\b(?:expect|assert|should|strictEqual|deepEqual|deepStrictEqual|notEqual|fail)\s*[.(]|\b(?:assert|require|expect|check|ensure|verify|must|need)[A-Z_][A-Za-z0-9_]*\s*\(|\bthrow\s+new\s+Error\b|\.(?:toBe|toEqual|toContain|toMatch|toThrow|toHave|toBeVisible|toBeHidden|toBeTruthy|toBeFalsy|toBeDefined|toBeUndefined|toBeNull|toHaveCount|toHaveText|toHaveURL|toHaveTitle|toHaveAttribute|toHaveScreenshot|rejects|resolves)\b`)
	pyTestDefRE   = regexp.MustCompile(`(?m)^\s*(?:async\s+)?def\s+test_[A-Za-z0-9_]+\s*\(`)
	pyAssertRE    = regexp.MustCompile(`\bassert\b|\bself\.assert[A-Za-z0-9_]*\s*\(|\bpytest\.(?:raises|fail|warns|approx)\b|\b(?:assert|require|expect|check|ensure|verify|must|need)_[a-z0-9_]+\s*\(|\b(?:check|ensure|need|verify|require)\s*\(|\braise\s+(?:AssertionError|ValueError|RuntimeError|Exception)\b`)
	goTestDefRE   = regexp.MustCompile(`(?m)^func\s+Test[A-Za-z0-9_]+\s*\(\s*[a-zA-Z_][a-zA-Z0-9_]*\s+\*testing\.T\s*\)`)
	goAssertRE    = regexp.MustCompile(`\b[a-zA-Z_][a-zA-Z0-9_]*\.(?:Error|Errorf|Fatal|Fatalf|Fail|FailNow)\s*\(|\b(?:assert|require)\.[A-Za-z0-9_]+\s*\(|\b(?:assert|require|expect|check|ensure|verify|must|need)[A-Z][A-Za-z0-9_]*\s*\(|\bpanic\s*\(|\b[A-Za-z_][A-Za-z0-9_]*\s*\(\s*t\s*[,)]`)
)

// isAssertionFreeTest reports whether test file f defines at least one test case
// yet contains zero assertion/failure primitives (e.g., console.log-only specs).
func isAssertionFreeTest(f string, data []byte) bool {
	switch {
	case strings.HasSuffix(f, ".go"):
		return goTestDefRE.Match(data) && !goAssertRE.Match(data)
	case strings.HasSuffix(f, ".py"):
		return pyTestDefRE.Match(data) && !pyAssertRE.Match(data)
	case strings.HasSuffix(f, ".ts"), strings.HasSuffix(f, ".tsx"),
		strings.HasSuffix(f, ".js"), strings.HasSuffix(f, ".jsx"), strings.HasSuffix(f, ".mjs"):
		return jsTestDefRE.Match(data) && !jsAssertRE.Match(data)
	default:
		return false
	}
}

// liveTestFiles picks files in scan whose path marks them as live, E2E,
// integration, qualification, air-gap, or smoke tests (never configs/workflows).
func liveTestFiles(_ string, scan []string) []string {
	var live []string
	for _, f := range scan {
		if globMatch("*.config.*", f) || globMatch(".github/workflows/*", f) {
			continue
		}
		low := strings.ToLower(f)
		if globMatch("*live*", low) || globMatch("*e2e*", low) || globMatch("*integration*", low) ||
			globMatch("*qual*", low) || globMatch("*airgap*", low) || globMatch("*smoke*", low) {
			live = append(live, f)
		}
	}
	return live
}

// uaksDeclaration opts a file into P8 (grep -qE, case-sensitive).
var uaksDeclaration = regexp.MustCompile(`(//|#|--)[[:space:]]*fidelity:[[:space:]]*uaks`)

// decayScanGlobs are the case patterns of the files the script scans.
var decayScanGlobs = []string{
	"*.spec.ts", "*.spec.tsx", "*.spec.js", "*.spec.jsx", "*.spec.mjs",
	"*.test.ts", "*.test.tsx", "*.test.js", "*.test.jsx", "*.test.mjs",
	"*_test.go", "*_spec.rb", "*_test.py", "*test_*.py",
	"*playwright*.config.*", "*vitest*.config.*", "*jest*.config.*",
	".github/workflows/*.yml", ".github/workflows/*.yaml",
}

// demoFiles are the files P8 scans: demo-claiming specs by name, and any
// spec that declares `fidelity: uaks`; never configs or workflows.
func demoFiles(root string, scan []string) []string {
	var demo []string
	for _, f := range scan {
		if globMatch("*.config.*", f) || globMatch(".github/workflows/*", f) {
			continue
		}
		base := f[strings.LastIndexByte(f, '/')+1:]
		switch {
		case globMatch("demo-*", base), globMatch("ui-demo-*", base), globMatch("*uaks*", base), globMatch("*user-at-keyboard*", base):
			demo = append(demo, f)
		default:
			if data, err := os.ReadFile(rootPath(root, f)); err == nil && anyLineMatches(uaksDeclaration, data) {
				demo = append(demo, f)
			}
		}
	}
	return demo
}

func runDecayPatterns(ctx *Context, args []string) int {
	mode := "staged"
	warnOnly := false
	strictP13 := false
	var explicit []string
	for i := 0; i < len(args); i++ {
		switch a := args[i]; a {
		case "--all":
			mode = "all"
		case "--paths":
			mode = "explicit"
			for i+1 < len(args) && !strings.HasPrefix(args[i+1], "--") {
				i++
				explicit = append(explicit, args[i])
			}
		case "--warn":
			warnOnly = true
		case "--strict-p13":
			strictP13 = true
		case "-h", "--help":
			fmt.Fprint(ctx.Stdout, scriptHelp["check-decay-patterns"])
			return 0
		default:
			fmt.Fprintf(ctx.Stderr, "check-decay-patterns: unknown arg '%s'\n", a)
			return 2
		}
	}
	root := ctx.Root // the script cds to the project root
	w := ctx.Stdout

	var files []string
	switch mode {
	case "staged":
		out, _ := gitx.Run(root, nil, "diff", "--cached", "--name-only", "--diff-filter=ACMR")
		files = gitx.Lines(out)
		if len(files) == 0 {
			// Working-tree changes, for runs outside a hook.
			out, _ = gitx.Run(root, nil, "diff", "--name-only", "--diff-filter=ACMR")
			files = gitx.Lines(out)
		}
	case "all":
		out, _ := gitx.Run(root, ctx.Stderr, "ls-files")
		files = gitx.Lines(out)
	case "explicit":
		files = explicit
	}
	if len(files) == 0 {
		fmt.Fprintln(w, "check-decay-patterns: no files to scan.")
		return 0
	}

	var scan []string
	for _, f := range files {
		if !isRegular(rootPath(root, f)) {
			continue
		}
		for _, g := range decayScanGlobs {
			if globMatch(g, f) {
				scan = append(scan, f)
				break
			}
		}
	}
	if len(scan) == 0 {
		fmt.Fprintln(w, "check-decay-patterns: no spec/config/workflow files in scan set.")
		return 0
	}

	var allow []byte
	allowFile := root + "/.rebar/decay-patterns-allow.txt"
	allowed := func(key string) bool {
		if !isRegular(allowFile) {
			return false
		}
		if allow == nil {
			allow, _ = os.ReadFile(allowFile)
		}
		for _, line := range textLines(allow) {
			if line == key {
				return true
			}
		}
		return false
	}

	var findings []string
	var advisoryFindings []string
	for _, p := range decayPatterns {
		targets := scan
		if p.files != nil {
			if targets = p.files(root, scan); len(targets) == 0 {
				continue
			}
		}
		for _, f := range targets {
			data, err := os.ReadFile(rootPath(root, f))
			if err != nil || hasNULBlock(data) {
				// A binary file: GNU grep prints no lines for it.
				continue
			}
			lines := textLines(data)
			for n, line := range lines {
				if !p.re.MatchString(line) {
					continue
				}
				if p.skipLine != nil && p.skipLine(lines, n) {
					continue
				}
				key := fmt.Sprintf("%s:%d:%s", f, n+1, p.id)
				if !allowed(key) {
					findings = append(findings, key+":"+p.message)
				}
			}
		}
	}

	for _, f := range testCodeFiles(root, scan) {
		data, err := os.ReadFile(rootPath(root, f))
		if err != nil || hasNULBlock(data) {
			continue
		}
		if isAssertionFreeTest(f, data) {
			key := fmt.Sprintf("%s:1:P13-assertion-free-test", f)
			if !allowed(key) {
				msg := key + ":Pattern 13 (assertion-free test, advisory): test file defines test cases but contains no obvious assertion or helper call (e.g., console.log/print-only E2E spec). Assert semantic outcomes or allowlist if assertions live in an imported harness. See practices/test-fidelity.md and practices/red-team-protocol.md."
				if strictP13 {
					findings = append(findings, msg)
				} else {
					advisoryFindings = append(advisoryFindings, msg)
				}
			}
		}
	}

	if len(findings) == 0 && len(advisoryFindings) == 0 {
		fmt.Fprintf(w, "check-decay-patterns: OK — no soft-hardening patterns detected in %d file(s).\n", len(scan))
		return 0
	}
	if len(findings) == 0 {
		fmt.Fprintf(w, "check-decay-patterns: 0 blocking, %d advisory finding(s) across %d file(s) (pass --strict-p13 to fail on P13)\n\n", len(advisoryFindings), len(scan))
		fmt.Fprint(w, "Each line: <file>:<line>:<pattern-id>:<guidance>\n\n")
		for _, f := range advisoryFindings {
			fmt.Fprintln(w, f)
		}
		return 0
	}
	fmt.Fprintf(w, "check-decay-patterns: %d finding(s) in scan set\n\n", len(findings))
	fmt.Fprint(w, "Each line: <file>:<line>:<pattern-id>:<guidance>\n\n")
	for _, f := range findings {
		fmt.Fprintln(w, f)
	}
	if len(advisoryFindings) > 0 {
		fmt.Fprintf(w, "\nAdvisory (%d finding(s); pass --strict-p13 to fail on P13):\n", len(advisoryFindings))
		for _, f := range advisoryFindings {
			fmt.Fprintln(w, f)
		}
	}
	fmt.Fprint(w, "\n",
		"If a finding is intentional + reviewed, allowlist by adding\n",
		"  <file>:<line>:<pattern-id>\n",
		"to .rebar/decay-patterns-allow.txt (one per line, # for comments).\n",
		"\n",
		"References: feedback/2026-04-24-fidelity-decay-soft-hardening-patterns.md\n",
		"            feedback/processed/2026-04-27-e2e-test-bypass-closed-loop-verification-drift.md (P8)\n",
		"            practices/test-fidelity.md (fidelity ladder + gates)\n")
	if warnOnly {
		return 0
	}
	return 1
}

// rootPath is a path the script uses after cd-ing to root.
func rootPath(root, p string) string {
	if strings.HasPrefix(p, "/") {
		return p
	}
	return root + "/" + p
}

// anyLineMatches is grep -q re on a file's text.
func anyLineMatches(re *regexp.Regexp, data []byte) bool {
	for _, line := range textLines(data) {
		if re.MatchString(line) {
			return true
		}
	}
	return false
}

// globMatch is a bash case pattern made of literal text and *, which
// matches any string (slashes included).
func globMatch(pattern, s string) bool {
	parts := strings.Split(pattern, "*")
	if len(parts) == 1 {
		return pattern == s
	}
	if !strings.HasPrefix(s, parts[0]) {
		return false
	}
	s = s[len(parts[0]):]
	last := parts[len(parts)-1]
	for _, part := range parts[1 : len(parts)-1] {
		i := strings.Index(s, part)
		if i < 0 {
			return false
		}
		s = s[i+len(part):]
	}
	return len(s) >= len(last) && strings.HasSuffix(s, last)
}
