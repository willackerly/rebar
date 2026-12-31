package checks

import (
	"bytes"
	"strings"
	"testing"

	"github.com/willackerly/rebar/cli/internal/testutil"
)

func TestDecayPatternsP9AndP10(t *testing.T) {
	// Split literal trigger tokens so scanning this test file never self-trips.
	flagInsecureOrigin := "--unsafely-treat-" + "insecure-origin-as-secure=http://example.test"
	flagDisableWebSec := "--disable-" + "web-security"
	goSilentSkip := "t." + "Skip(\"server unreachable: connection refused\")"
	pwSilentSkip := "test." + "skip(true, 'backend not running')"

	t.Run("P9 fails closed on browser security overrides in tests and playwright config", func(t *testing.T) {
		root := t.TempDir()
		testutil.WriteFile(t, root, "playwright.config.ts", "export default { args: ['"+flagInsecureOrigin+"'] };\n")
		testutil.WriteFile(t, root, "e2e/app.spec.ts", "const arg = '"+flagDisableWebSec+"';\n")

		var out bytes.Buffer
		code := runDecayPatterns(&Context{Root: root, Stdout: &out, Stderr: &out}, []string{"--paths", "playwright.config.ts", "e2e/app.spec.ts"})
		if code != 1 {
			t.Fatalf("expected exit 1 for P9 browser-security overrides, got %d:\n%s", code, out.String())
		}
		got := out.String()
		if !strings.Contains(got, "playwright.config.ts:1:P9-browser-security-override") ||
			!strings.Contains(got, "e2e/app.spec.ts:1:P9-browser-security-override") {
			t.Errorf("missing expected P9 findings:\n%s", got)
		}
	})

	t.Run("P10 fails closed on silent-skip live/e2e/airgap tests but ignores plain unit capability skips", func(t *testing.T) {
		root := t.TempDir()
		testutil.WriteFile(t, root, "e2e/live_flow_test.go", "package e2e\nfunc TestLive(t *testing.T) { "+goSilentSkip+"; t.Errorf(\"fail\") }\n")
		testutil.WriteFile(t, root, "tests/airgap.spec.ts", "test('airgap', () => { "+pwSilentSkip+"; expect(1).toBe(2); });\n")
		testutil.WriteFile(t, root, "tests/e2e_unconfigured_test.py", "def test_live():\n    pytest."+"skip('missing env URL')\n    assert True == False\n")
		testutil.WriteFile(t, root, "pkg/unit_test.go", "package pkg\nfunc TestUnit(t *testing.T) { t."+"Skip(\"no symlinks on platform\"); t.Errorf(\"x\") }\n")

		var out bytes.Buffer
		code := runDecayPatterns(&Context{Root: root, Stdout: &out, Stderr: &out}, []string{"--paths", "e2e/live_flow_test.go", "tests/airgap.spec.ts", "tests/e2e_unconfigured_test.py", "pkg/unit_test.go"})
		if code != 1 {
			t.Fatalf("expected exit 1 for P10 silent-skip live tests, got %d:\n%s", code, out.String())
		}
		got := out.String()
		if !strings.Contains(got, "e2e/live_flow_test.go:2:P10-silent-skip-live-test") ||
			!strings.Contains(got, "tests/airgap.spec.ts:1:P10-silent-skip-live-test") ||
			!strings.Contains(got, "tests/e2e_unconfigured_test.py:2:P10-silent-skip-live-test") {
			t.Errorf("missing expected P10 findings:\n%s", got)
		}
		if strings.Contains(got, "pkg/unit_test.go") {
			t.Errorf("plain unit capability skip should not trip P10:\n%s", got)
		}
	})
}

func TestDecayPatternsP11ToP13(t *testing.T) {
	// Split literal trigger tokens so scanning this test file never self-trips.
	jsTautology := "expect(" + "true).toBe(" + "true)"
	goTautology := "assert." + "True(t, " + "true)"
	hardVerdict := "gate_" + "result = 'pass'"
	toyRoute := "https://app.example.test/?" + "demo=1"
	fakeToggle := "const fake" + "Airgap = true;"
	offlineEnv := "OFFLINE_" + "MODE=true"

	t.Run("P11 catches hardcoded pass verdicts and tautology assertions without flagging matchers or default-then-flip", func(t *testing.T) {
		root := t.TempDir()
		testutil.WriteFile(t, root, "web/app.spec.ts", "test('t', () => { "+jsTautology+"; });\n")
		testutil.WriteFile(t, root, "svc/flow_test.go", "package svc\nimport \"testing\"\nfunc TestFlow(t *testing.T) { "+goTautology+" }\n")
		testutil.WriteFile(t, root, "tests/harness_test.py", "def test_gate():\n    "+hardVerdict+"\n    assert len(items) == 3\n")
		testutil.WriteFile(t, root, "web/ok.spec.ts", "test('ok', () => { const res = { status: 'ok' }; expect(res).toEqual({ verdict: 'pass' }); });\n")
		testutil.WriteFile(t, root, "web/multiline_matcher.spec.ts", "test('ok', () => {\n  expect(res).toMatchObject({\n    verdict: 'pass',\n  });\n});\n")
		testutil.WriteFile(t, root, "svc/flip_test.go", "package svc\nimport \"testing\"\nfunc TestFlip(t *testing.T) {\n\ts.Verdict = \"PASS\"\n\tif !ok {\n\t\ts.Verdict = \"FAIL\"\n\t}\n\tif s.Verdict != \"PASS\" { t.Fail() }\n}\n")

		var out bytes.Buffer
		code := runDecayPatterns(&Context{Root: root, Stdout: &out, Stderr: &out}, []string{
			"--paths", "web/app.spec.ts", "svc/flow_test.go", "tests/harness_test.py",
			"web/ok.spec.ts", "web/multiline_matcher.spec.ts", "svc/flip_test.go",
		})
		if code != 1 {
			t.Fatalf("expected exit 1 for P11 findings, got %d:\n%s", code, out.String())
		}
		got := out.String()
		for _, want := range []string{
			"web/app.spec.ts:1:P11-hardcoded-pass-verdict",
			"svc/flow_test.go:3:P11-hardcoded-pass-verdict",
			"tests/harness_test.py:2:P11-hardcoded-pass-verdict",
		} {
			if !strings.Contains(got, want) {
				t.Errorf("missing %s in:\n%s", want, got)
			}
		}
		for _, benign := range []string{"web/ok.spec.ts", "web/multiline_matcher.spec.ts", "svc/flip_test.go"} {
			if strings.Contains(got, benign) {
				t.Errorf("benign %s should not trip P11:\n%s", benign, got)
			}
		}
	})

	t.Run("P12 catches toy demo routes and fake airgap/offline toggles", func(t *testing.T) {
		root := t.TempDir()
		testutil.WriteFile(t, root, "e2e/demo.spec.ts", "test('ui', async ({page}) => { await page.goto('"+toyRoute+"'); expect(page).toBeDefined(); });\n")
		testutil.WriteFile(t, root, "e2e/offline.spec.ts", "test('offline', () => { "+fakeToggle+" expect(1).toBe(2); });\n")
		testutil.WriteFile(t, root, "playwright.config.ts", "export default { env: '"+offlineEnv+"' };\n")
		testutil.WriteFile(t, root, "e2e/real.spec.ts", "test('real', async ({page}) => { await page.goto('https://app.example.test/login'); expect(page).toHaveURL(/login/); });\n")

		var out bytes.Buffer
		code := runDecayPatterns(&Context{Root: root, Stdout: &out, Stderr: &out}, []string{"--paths", "e2e/demo.spec.ts", "e2e/offline.spec.ts", "playwright.config.ts", "e2e/real.spec.ts"})
		if code != 1 {
			t.Fatalf("expected exit 1 for P12 findings, got %d:\n%s", code, out.String())
		}
		got := out.String()
		for _, want := range []string{
			"e2e/demo.spec.ts:1:P12-toy-or-fake-airgap-bypass",
			"e2e/offline.spec.ts:1:P12-toy-or-fake-airgap-bypass",
			"playwright.config.ts:1:P12-toy-or-fake-airgap-bypass",
		} {
			if !strings.Contains(got, want) {
				t.Errorf("missing %s in:\n%s", want, got)
			}
		}
		if strings.Contains(got, "e2e/real.spec.ts") {
			t.Errorf("real URL spec should not trip P12:\n%s", got)
		}
	})

	t.Run("P13 is advisory by default, blocks with --strict-p13, and recognizes custom assertion helpers", func(t *testing.T) {
		root := t.TempDir()
		testutil.WriteFile(t, root, "e2e/log_only.spec.ts", "test('logs only', async ({page}) => { console.log(await page.title()); });\n")
		testutil.WriteFile(t, root, "tests/print_only_test.py", "def test_prints():\n    print('looks good')\n")
		testutil.WriteFile(t, root, "pkg/noop_test.go", "package pkg\nimport (\n\t\"fmt\"\n\t\"testing\"\n)\nfunc TestNoop(t *testing.T) { fmt.Println(\"ok\") }\n")
		testutil.WriteFile(t, root, "pkg/helper_func_test.go", "package pkg\nfunc TestHelper() string { return \"x\" }\n")
		testutil.WriteFile(t, root, "pkg/helper_call_test.go", "package pkg\nimport \"testing\"\nfunc TestViaHelper(t *testing.T) { verifyThing(t, \"ok\") }\n")
		testutil.WriteFile(t, root, "e2e/custom_helper.spec.ts", "test('helper', () => { assertVerdict(res); assertAnswerLacks(ans, 'bad'); });\n")
		testutil.WriteFile(t, root, "tests/py_helper_test.py", "def test_check():\n    ensure(ok)\n    if not ok:\n        raise ValueError('bad')\n")
		testutil.WriteFile(t, root, "e2e/asserts.spec.ts", "test('real', async ({page}) => { await expect(page.getByText('Ready')).toBeVisible(); });\n")

		paths := []string{
			"--paths", "e2e/log_only.spec.ts", "tests/print_only_test.py", "pkg/noop_test.go",
			"pkg/helper_func_test.go", "pkg/helper_call_test.go", "e2e/custom_helper.spec.ts",
			"tests/py_helper_test.py", "e2e/asserts.spec.ts",
		}
		// Default mode: P13 is advisory (exit 0) and still prints the 3 assertion-free specs.
		var out bytes.Buffer
		code := runDecayPatterns(&Context{Root: root, Stdout: &out, Stderr: &out}, paths)
		if code != 0 {
			t.Fatalf("expected advisory exit 0 for P13-only findings, got %d:\n%s", code, out.String())
		}
		got := out.String()
		for _, want := range []string{
			"e2e/log_only.spec.ts:1:P13-assertion-free-test",
			"tests/print_only_test.py:1:P13-assertion-free-test",
			"pkg/noop_test.go:1:P13-assertion-free-test",
		} {
			if !strings.Contains(got, want) {
				t.Errorf("missing %s in:\n%s", want, got)
			}
		}
		for _, clean := range []string{"pkg/helper_func_test.go", "pkg/helper_call_test.go", "e2e/custom_helper.spec.ts", "tests/py_helper_test.py", "e2e/asserts.spec.ts"} {
			if strings.Contains(got, clean) {
				t.Errorf("valid helper/assert test %s should not trip P13:\n%s", clean, got)
			}
		}

		// Strict mode: --strict-p13 exits 1.
		var strictOut bytes.Buffer
		strictArgs := append([]string{"--strict-p13"}, paths...)
		if strictCode := runDecayPatterns(&Context{Root: root, Stdout: &strictOut, Stderr: &strictOut}, strictArgs); strictCode != 1 {
			t.Fatalf("expected exit 1 with --strict-p13, got %d:\n%s", strictCode, strictOut.String())
		}
	})
}
