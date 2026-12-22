package integrity

import (
	"path/filepath"
	"sort"
	"testing"

	"github.com/willackerly/rebar/cli/internal/testutil"
)

// The contracts category follows .rebarrc contracts_dir; architecture/ may
// then hold unrelated docs, including a stray CONTRACT-*.md, which is not
// protected as a contract.
func TestScanProtectedFilesHonorsContractsDir(t *testing.T) {
	root := t.TempDir()
	testutil.WriteFile(t, root, ".rebarrc", "tier = 3\ncontracts_dir = specs   # contracts\n")
	testutil.WriteFile(t, root, "specs/CONTRACT-S1-FOO.1.0.md", "# S1\n")
	testutil.WriteFile(t, root, "specs/CONTRACT-TEMPLATE.md", "# template\n")
	testutil.WriteFile(t, root, "specs/CONTRACT-S1-FOO.1.0.impl.md", "# impl\n")
	testutil.WriteFile(t, root, "architecture/CONTRACT-S9-OLD.1.0.md", "# stray\n")
	testutil.WriteFile(t, root, "architecture/overview.md", "# notes\n")

	got, err := ScanProtectedFiles(root)
	if err != nil {
		t.Fatal(err)
	}
	contracts := got[CategoryContracts]
	sort.Strings(contracts)
	want := []string{filepath.Join("specs", "CONTRACT-S1-FOO.1.0.md")}
	if len(contracts) != len(want) || contracts[0] != want[0] {
		t.Fatalf("contracts = %v, want %v", contracts, want)
	}
}

func TestScanProtectedFilesDefaultContractsDir(t *testing.T) {
	root := t.TempDir()
	testutil.WriteFile(t, root, ".rebarrc", "tier = 3\n")
	testutil.WriteFile(t, root, "architecture/CONTRACT-S1-FOO.1.0.md", "# S1\n")

	got, err := ScanProtectedFiles(root)
	if err != nil {
		t.Fatal(err)
	}
	if c := got[CategoryContracts]; len(c) != 1 || c[0] != filepath.Join("architecture", "CONTRACT-S1-FOO.1.0.md") {
		t.Fatalf("contracts = %v", c)
	}
}

func TestScanProtectedFilesHonorsContractPrefix(t *testing.T) {
	t.Run("empty prefix tracks semver contracts and excludes templates/registry/docs", func(t *testing.T) {
		root := t.TempDir()
		testutil.WriteFile(t, root, ".rebarrc", "tier = 3\ncontract_prefix = \"\"\n")
		testutil.WriteFile(t, root, "architecture/PARTNER-TOPOLOGY.1.0.md", "# Topology\n")
		testutil.WriteFile(t, root, "architecture/PARTNER-TOPOLOGY.1.0.impl.md", "# Companion\n")
		testutil.WriteFile(t, root, "architecture/CONTRACT-TEMPLATE.md", "# template\n")
		testutil.WriteFile(t, root, "architecture/CONTRACT-SEAM-TEMPLATE.md", "# seam template\n")
		testutil.WriteFile(t, root, "architecture/CONTRACT-REGISTRY.md", "# registry\n")
		testutil.WriteFile(t, root, "architecture/README.md", "# readme\n")
		testutil.WriteFile(t, root, "architecture/DESIGN.md", "# design\n")

		got, err := ScanProtectedFiles(root)
		if err != nil {
			t.Fatal(err)
		}
		want := []string{filepath.Join("architecture", "PARTNER-TOPOLOGY.1.0.md")}
		if c := got[CategoryContracts]; len(c) != 1 || c[0] != want[0] {
			t.Fatalf("contracts = %v, want %v", c, want)
		}
	})

	t.Run("custom prefix SPEC-", func(t *testing.T) {
		root := t.TempDir()
		testutil.WriteFile(t, root, ".rebarrc", "tier = 3\ncontract_prefix = SPEC-\n")
		testutil.WriteFile(t, root, "architecture/SPEC-S1-FOO.1.0.md", "# S1\n")
		testutil.WriteFile(t, root, "architecture/SPEC-TEMPLATE.md", "# template\n")
		testutil.WriteFile(t, root, "architecture/SPEC-S1-FOO.1.0.impl.md", "# impl\n")
		testutil.WriteFile(t, root, "architecture/CONTRACT-S9-OLD.1.0.md", "# old\n")

		got, err := ScanProtectedFiles(root)
		if err != nil {
			t.Fatal(err)
		}
		want := []string{filepath.Join("architecture", "SPEC-S1-FOO.1.0.md")}
		if c := got[CategoryContracts]; len(c) != 1 || c[0] != want[0] {
			t.Fatalf("contracts = %v, want %v", c, want)
		}
	})

	t.Run("REBAR_CONTRACT_PREFIX env overrides .rebarrc", func(t *testing.T) {
		root := t.TempDir()
		testutil.WriteFile(t, root, ".rebarrc", "tier = 3\ncontract_prefix = SPEC-\n")
		testutil.WriteFile(t, root, "architecture/PARTNER-TOPOLOGY.1.0.md", "# Topology\n")
		testutil.WriteFile(t, root, "architecture/SPEC-S1-FOO.1.0.md", "# S1\n")
		t.Setenv("REBAR_CONTRACT_PREFIX", "")

		got, err := ScanProtectedFiles(root)
		if err != nil {
			t.Fatal(err)
		}
		c := got[CategoryContracts]
		sort.Strings(c)
		// Both are valid semver filenames when prefix is empty.
		want := []string{
			filepath.Join("architecture", "PARTNER-TOPOLOGY.1.0.md"),
			filepath.Join("architecture", "SPEC-S1-FOO.1.0.md"),
		}
		if len(c) != 2 || c[0] != want[0] || c[1] != want[1] {
			t.Fatalf("contracts = %v, want %v", c, want)
		}
	})
}

// Python bytecode next to test_*.py is not a test file: where pytest had
// run, rebar verify listed tests/__pycache__/test_*.pyc files as untracked
// protected files.
func TestScanProtectedFilesSkipsPythonBytecode(t *testing.T) {
	root := t.TempDir()
	testutil.WriteFile(t, root, "tests/test_rollup.py", "def test_x():\n    assert True\n")
	testutil.WriteFile(t, root, "tests/__pycache__/test_rollup.cpython-311-pytest-9.2.0.pyc", "\x00")
	testutil.WriteFile(t, root, "tests/test_stray.pyc", "\x00")
	got, err := ScanProtectedFiles(root)
	if err != nil {
		t.Fatal(err)
	}
	tests := got[CategoryTests]
	if len(tests) != 1 || tests[0] != filepath.Join("tests", "test_rollup.py") {
		t.Errorf("tests = %v, want only tests/test_rollup.py", tests)
	}
}

// The scan and ClassifyPath are one rule: with the contracts dir under a
// test dir (src/contracts), a test file there is a protected test for both,
// and a contract named like a test (CONTRACT-openapi.spec.md) is a contract
// only, never in two categories. Files of a nested repository (a submodule)
// are not scanned.
func TestScanProtectedFilesAgreesWithClassifyPath(t *testing.T) {
	root := t.TempDir()
	testutil.WriteFile(t, root, ".rebarrc", "contracts_dir = src/contracts\n")
	testutil.WriteFile(t, root, "src/contracts/CONTRACT-A.1.0.md", "# A\n")
	testutil.WriteFile(t, root, "src/contracts/CONTRACT-openapi.spec.md", "# openapi\n")
	testutil.WriteFile(t, root, "src/contracts/y.test.ts", "expect(1)\n")
	testutil.WriteFile(t, root, "src/contracts/notes.md", "# notes\n")
	testutil.WriteFile(t, root, "tests/test_x.py", "assert True\n")
	testutil.WriteFile(t, root, "tests/test_sub/.git", "gitdir: ../../.git/modules/test_sub\n")
	testutil.WriteFile(t, root, "tests/test_sub/test_inner.py", "assert True\n")

	got, err := ScanProtectedFiles(root)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"src/contracts/CONTRACT-A.1.0.md":        CategoryContracts,
		"src/contracts/CONTRACT-openapi.spec.md": CategoryContracts,
		"src/contracts/y.test.ts":                CategoryTests,
		"tests/test_x.py":                        CategoryTests,
	}
	n := 0
	for cat, paths := range got {
		for _, p := range paths {
			p = filepath.ToSlash(p)
			n++
			if want[p] != cat {
				t.Errorf("scan: %s in %q, want %q", p, cat, want[p])
			}
			if c, ok := ClassifyPath(root, p); !ok || c != cat {
				t.Errorf("ClassifyPath(%s) = %q, %v; the scan says %q", p, c, ok, cat)
			}
		}
	}
	if n != len(want) {
		t.Errorf("scan = %v, want %v", got, want)
	}
	if _, ok := ClassifyPath(root, "src/contracts/notes.md"); ok {
		t.Error("src/contracts/notes.md classified as protected")
	}
}
