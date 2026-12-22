package cmd

import (
	"testing"

	"github.com/willackerly/rebar/cli/internal/testutil"
)

func TestCountContractHeadersIncludesMJSAndHonorsExcludes(t *testing.T) {
	hdr := func(id string) string { return testutil.Tags.Replace("// @contract:" + id + "\n") }

	t.Run("counts .mjs and standard extensions while excluding defaults", func(t *testing.T) {
		root := t.TempDir()
		testutil.WriteFile(t, root, "src/index.mjs", hdr("FOO.1.0")+"export const x = 1;\n")
		testutil.WriteFile(t, root, "src/app.go", hdr("FOO.1.0")+"package app\n")
		testutil.WriteFile(t, root, "vendor/dapple/mod.mjs", hdr("OTHER.1.0"))
		testutil.WriteFile(t, root, "node_modules/pkg/a.js", hdr("OTHER.1.0"))
		testutil.WriteFile(t, root, "dist/bundle.mjs", hdr("OTHER.1.0"))
		testutil.WriteFile(t, root, ".claude/worktrees/w1/a.go", hdr("OTHER.1.0"))
		testutil.WriteFile(t, root, ".git/hooks/a.go", hdr("OTHER.1.0"))

		if got := countContractHeaders(root); got != 2 {
			t.Errorf("countContractHeaders = %d, want 2", got)
		}
	})

	t.Run("honors path-based source_exclude_dirs for submodules and worktrees", func(t *testing.T) {
		root := t.TempDir()
		testutil.WriteFile(t, root, ".rebarrc", "source_exclude_dirs = node_modules vendor/dapple/ rig/pins/\n")
		testutil.WriteFile(t, root, "rig/runner.mjs", hdr("RIG.1.0"))
		testutil.WriteFile(t, root, "vendor/local/helper.mjs", hdr("LOCAL.1.0"))
		testutil.WriteFile(t, root, "vendor/dapple/sub.mjs", hdr("SUB.1.0"))
		testutil.WriteFile(t, root, "rig/pins/wt1/work.go", hdr("PIN.1.0"))

		if got := countContractHeaders(root); got != 2 {
			t.Errorf("countContractHeaders = %d, want 2", got)
		}
	})

	t.Run("auditContracts passes when only .mjs files carry contract headers", func(t *testing.T) {
		root := t.TempDir()
		testutil.WriteFile(t, root, "architecture/CONTRACT-FOO.1.0.md", "# Foo\n")
		testutil.WriteFile(t, root, "src/mod.mjs", hdr("FOO.1.0"))

		res := auditContracts(root)
		if res.Score != 10 {
			t.Errorf("auditContracts score = %d, want 10 (checks: %+v)", res.Score, res.Checks)
		}
	})
}

func TestCountSkippedTestsHonorsSourceExcludeDirs(t *testing.T) {
	skipCall := func(kind, name string) string { return kind + "('" + name + "', () => {});\n" }

	t.Run("excludes default vendor, dist, node_modules, .git, .claude", func(t *testing.T) {
		root := t.TempDir()
		testutil.WriteFile(t, root, "src/ok.test.mjs", "it('runs', () => {});\n")
		testutil.WriteFile(t, root, "vendor/dapple/a.test.js", skipCall("it."+"skip", "vendored"))
		testutil.WriteFile(t, root, "node_modules/pkg/b.spec.ts", skipCall("describe."+"skip", "dep"))
		testutil.WriteFile(t, root, "dist/c.test.js", skipCall("x"+"it", "built"))
		testutil.WriteFile(t, root, ".claude/worktrees/w1/d_test.go", "// "+"x"+"test(\n")

		if got := countSkippedTests(root); got != 0 {
			t.Errorf("countSkippedTests = %d, want 0", got)
		}
	})

	t.Run("excludes path-based source_exclude_dirs while catching non-excluded skips", func(t *testing.T) {
		root := t.TempDir()
		testutil.WriteFile(t, root, ".rebarrc", "source_exclude_dirs = node_modules vendor/dapple/ rig/pins/\n")
		testutil.WriteFile(t, root, "vendor/dapple/a.test.js", skipCall("it."+"skip", "sub"))
		testutil.WriteFile(t, root, "rig/pins/wt1/b.spec.mjs", skipCall("x"+"describe", "pin"))
		testutil.WriteFile(t, root, "rig/live.test.mjs", skipCall("it."+"skip", "real"))
		testutil.WriteFile(t, root, "vendor/local/local.test.js", skipCall("x"+"test", "local"))

		if got := countSkippedTests(root); got != 2 {
			t.Errorf("countSkippedTests = %d, want 2", got)
		}
	})

	t.Run("auditTesting passes when skipped tests only live in excluded dirs", func(t *testing.T) {
		root := t.TempDir()
		testutil.WriteFile(t, root, ".rebarrc", "source_exclude_dirs = node_modules vendor/dapple/ rig/pins/\n")
		testutil.WriteFile(t, root, "AGENTS.md", "## Testing\nT0 T1 T2\n")
		testutil.WriteFile(t, root, "vendor/dapple/a.test.js", skipCall("it."+"skip", "sub"))
		testutil.WriteFile(t, root, "rig/pins/wt1/b.test.mjs", skipCall("it."+"skip", "pin"))

		res := auditTesting(root)
		if res.Score != 10 {
			t.Errorf("auditTesting score = %d, want 10 (checks: %+v)", res.Score, res.Checks)
		}
	})

	t.Run("requires identifier boundary for bare JS skip names and supports polyglot static markers", func(t *testing.T) {
		cases := []struct {
			name string
			file string
			body string
			want int
		}{
			{"go os.Exit not matched as xit", "example_test.go", "package p\nimport \"os\"\nfunc f() { os.Exit(79) }\n", 0},
			{"go conditional t.Skip not static skip", "example_test.go", "package p\nfunc f(t T) { t.Skip(\"env\") }\n", 0},
			{"js bare xit matched", "example.test.js", "x" + "it('a', run);\n", 1},
			{"ts test.fixme matched", "example.spec.ts", "test." + "fixme('a', run);\n", 1},
			{"python unittest skip decorator matched", "test_example.py", "@unittest." + "skip(\"x\")\ndef test_a(): pass\n", 1},
			{"python pytest mark skip decorator matched", "test_example.py", "@pytest.mark." + "skip\ndef test_a(): pass\n", 1},
			{"rust ignore attribute matched", "lib_test.rs", "#" + "[ignore]\nfn t() {}\n", 1},
			{"rust ignore with reason matched", "lib_test.rs", "#" + "[ignore = \"slow\"]\nfn t() {}\n", 1},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				root := t.TempDir()
				testutil.WriteFile(t, root, tc.file, tc.body)
				if got := countSkippedTests(root); got != tc.want {
					t.Errorf("countSkippedTests(%s) = %d, want %d", tc.file, got, tc.want)
				}
			})
		}
	})
}
