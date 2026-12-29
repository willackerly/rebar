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
		testutil.WriteFile(t, root, "e2e/live_flow_test.go", "package e2e\nfunc TestLive() { "+goSilentSkip+" }\n")
		testutil.WriteFile(t, root, "tests/airgap.spec.ts", pwSilentSkip+"\n")
		testutil.WriteFile(t, root, "pkg/unit_test.go", "package pkg\nfunc TestUnit() { t."+"Skip(\"no symlinks on platform\") }\n")

		var out bytes.Buffer
		code := runDecayPatterns(&Context{Root: root, Stdout: &out, Stderr: &out}, []string{"--paths", "e2e/live_flow_test.go", "tests/airgap.spec.ts", "pkg/unit_test.go"})
		if code != 1 {
			t.Fatalf("expected exit 1 for P10 silent-skip live tests, got %d:\n%s", code, out.String())
		}
		got := out.String()
		if !strings.Contains(got, "e2e/live_flow_test.go:2:P10-silent-skip-live-test") ||
			!strings.Contains(got, "tests/airgap.spec.ts:1:P10-silent-skip-live-test") {
			t.Errorf("missing expected P10 findings:\n%s", got)
		}
		if strings.Contains(got, "pkg/unit_test.go") {
			t.Errorf("plain unit capability skip should not trip P10:\n%s", got)
		}
	})
}
