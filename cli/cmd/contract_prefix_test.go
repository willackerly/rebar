package cmd

import (
	"bytes"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/willackerly/rebar/cli/internal/ask"
	"github.com/willackerly/rebar/cli/internal/testutil"
)

func TestAuditContractsHonorsContractPrefix(t *testing.T) {
	hdr := func(id string) string { return testutil.Tags.Replace("// @contract:" + id + "\n") }

	t.Run("empty prefix counts semver contracts and excludes templates/registry/docs", func(t *testing.T) {
		root := t.TempDir()
		testutil.WriteFile(t, root, ".rebarrc", "tier = 2\ncontract_prefix = \"\"\n")
		testutil.WriteFile(t, root, "architecture/PARTNER-TOPOLOGY.1.0.md", "# Topology\n")
		testutil.WriteFile(t, root, "architecture/AUTH-FLOW.2.0.md", "# Auth\n")
		testutil.WriteFile(t, root, "architecture/PARTNER-TOPOLOGY.1.0.impl.md", "# Companion\n")
		testutil.WriteFile(t, root, "architecture/CONTRACT-TEMPLATE.md", "# template\n")
		testutil.WriteFile(t, root, "architecture/CONTRACT-SEAM-TEMPLATE.md", "# seam template\n")
		testutil.WriteFile(t, root, "architecture/CONTRACT-REGISTRY.md", "# registry\n")
		testutil.WriteFile(t, root, "architecture/README.md", "# readme\n")
		testutil.WriteFile(t, root, "architecture/DESIGN.md", "# design\n")
		testutil.WriteFile(t, root, "src/app.go", hdr("PARTNER-TOPOLOGY.1.0")+"package src\n")

		res := auditContracts(root)
		if res.Score != 10 {
			t.Fatalf("auditContracts score = %d, want 10 (checks: %+v)", res.Score, res.Checks)
		}
		if res.Checks[1].Name != "Contract files (2 found)" {
			t.Fatalf("check = %q, want %q", res.Checks[1].Name, "Contract files (2 found)")
		}
	})

	t.Run("custom prefix SPEC-", func(t *testing.T) {
		root := t.TempDir()
		testutil.WriteFile(t, root, ".rebarrc", "tier = 2\ncontract_prefix = SPEC-\n")
		testutil.WriteFile(t, root, "architecture/SPEC-S1-FOO.1.0.md", "# Foo\n")
		testutil.WriteFile(t, root, "architecture/SPEC-TEMPLATE.md", "# template\n")
		testutil.WriteFile(t, root, "architecture/CONTRACT-S9-OLD.1.0.md", "# old\n")
		testutil.WriteFile(t, root, "src/app.go", hdr("S1-FOO.1.0")+"package src\n")

		res := auditContracts(root)
		if res.Checks[1].Name != "Contract files (1 found)" {
			t.Fatalf("check = %q, want %q", res.Checks[1].Name, "Contract files (1 found)")
		}
	})
}

func TestContextHonorsContractPrefix(t *testing.T) {
	marker := "CONTRACT" + ":"

	t.Run("architect and security roles with empty prefix", func(t *testing.T) {
		repoDir := setupTestRepo(t, map[string]string{
			".rebarrc":                                  "tier = 2\ncontract_prefix = \"\"\n",
			"DESIGN.md":                                 "# Root Design\n",
			"CLAUDE.md":                                 "# Claude Rules\n",
			"architecture/PARTNER-TOPOLOGY.1.0.md":      "# Partner Topology Contract\n",
			"architecture/AUTH-SERVICE.1.0.md":          "# Auth Service Contract\n",
			"architecture/AUTH-NOTES.md":                "# Auth Notes Should Skip\n",
			"architecture/CONTRACT-TEMPLATE.md":         "# Template Should Skip\n",
			"architecture/CONTRACT-SEAM-TEMPLATE.md":    "# Seam Template Should Skip\n",
			"architecture/CONTRACT-REGISTRY.md":         "# Registry Should Skip\n",
			"architecture/README.md":                    "# Arch README Should Skip\n",
			"architecture/DESIGN.md":                    "# Arch Design Should Skip\n",
			"architecture/PARTNER-TOPOLOGY.1.0.impl.md": "# Impl Companion Should Skip\n",
		})
		setupCfg(repoDir)

		archOut := captureOutput(t, func() error {
			return runContext(&cobra.Command{}, []string{"architect"})
		})
		for _, want := range []string{"Root Design", "Partner Topology Contract", "Auth Service Contract"} {
			if !strings.Contains(archOut, want) {
				t.Errorf("architect context missing %q:\n%s", want, archOut)
			}
		}
		for _, skip := range []string{"Should Skip"} {
			if strings.Contains(archOut, skip) {
				t.Errorf("architect context should skip non-contract files:\n%s", archOut)
			}
		}

		secOut := captureOutput(t, func() error {
			return runContext(&cobra.Command{}, []string{"security"})
		})
		if !strings.Contains(secOut, "Auth Service Contract") {
			t.Errorf("security context missing AUTH-SERVICE.1.0.md:\n%s", secOut)
		}
		if strings.Contains(secOut, "Partner Topology Contract") || strings.Contains(secOut, "Should Skip") {
			t.Errorf("security context included non-security or non-contract files:\n%s", secOut)
		}
	})

	t.Run("developer role findBranchContracts with empty and custom prefix", func(t *testing.T) {
		repoDir := setupTestRepo(t, map[string]string{
			".rebarrc":                             "tier = 2\ncontract_prefix = \"\"\n",
			"architecture/PARTNER-TOPOLOGY.1.0.md": "# Topology Contract\n",
			"src/a.go":                             "package src\n",
		})
		setupCfg(repoDir)
		testutil.WriteFile(t, repoDir, "src/a.go", "// "+marker+"PARTNER-TOPOLOGY.1.0\npackage src\n")

		got := findBranchContracts()
		want := []string{"architecture/PARTNER-TOPOLOGY*.md"}
		if !slices.Equal(got, want) {
			t.Fatalf("findBranchContracts(empty) = %v, want %v", got, want)
		}
		devOut := captureOutput(t, func() error {
			return runContext(&cobra.Command{}, []string{"developer"})
		})
		if !strings.Contains(devOut, "═══ architecture/PARTNER-TOPOLOGY.1.0.md ═══") {
			t.Fatalf("developer context missing unprefixed branch contract:\n%s", devOut)
		}

		// Custom prefix SPEC- via env override
		t.Setenv("REBAR_CONTRACT_PREFIX", "SPEC-")
		gotSpec := findBranchContracts()
		wantSpec := []string{"architecture/SPEC-PARTNER-TOPOLOGY*.md"}
		if !slices.Equal(gotSpec, wantSpec) {
			t.Fatalf("findBranchContracts(SPEC-) = %v, want %v", gotSpec, wantSpec)
		}
	})
}

func TestContractFederationHonorsContractPrefix(t *testing.T) {
	t.Run("listOwnerVersions honors empty and custom prefix", func(t *testing.T) {
		owner := t.TempDir()
		testutil.WriteFile(t, owner, ".rebarrc", "contract_prefix = \"\"\n")
		testutil.WriteFile(t, owner, "architecture/PARTNER-TOPOLOGY.1.0.md", "# v1\n")
		testutil.WriteFile(t, owner, "architecture/PARTNER-TOPOLOGY.2.1.md", "# v2.1\n")
		testutil.WriteFile(t, owner, "architecture/PARTNER-TOPOLOGY.1.10.md", "# v1.10\n")

		vers, err := listOwnerVersions(owner, "PARTNER-TOPOLOGY")
		if err != nil {
			t.Fatal(err)
		}
		want := []string{"1.0", "1.10", "2.1"}
		if !slices.Equal(vers, want) {
			t.Fatalf("listOwnerVersions(empty) = %v, want %v", vers, want)
		}

		ownerSpec := t.TempDir()
		testutil.WriteFile(t, ownerSpec, ".rebarrc", "contract_prefix = SPEC-\n")
		testutil.WriteFile(t, ownerSpec, "architecture/SPEC-C1-AUTH.1.0.md", "# v1\n")
		testutil.WriteFile(t, ownerSpec, "architecture/SPEC-C1-AUTH.2.0.md", "# v2\n")

		versSpec, err := listOwnerVersions(ownerSpec, "C1-AUTH")
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(versSpec, []string{"1.0", "2.0"}) {
			t.Fatalf("listOwnerVersions(SPEC-) = %v, want [1.0 2.0]", versSpec)
		}
	})

	t.Run("findUpstreamForExtension honors empty prefix", func(t *testing.T) {
		root := t.TempDir()
		testutil.WriteFile(t, root, ".rebarrc", "contract_prefix = \"\"\n")
		consumes := "# Consumes\n\n## rebar/C2-AGENTS.1.0\n- **extension_contracts:**\n  - C2-AGENTS-MYRBAC\n"
		consumesPath := testutil.WriteFile(t, root, "CONSUMES.md", consumes)
		extPath := filepath.Join(root, "architecture", "C2-AGENTS-MYRBAC.1.0.md")
		setupCfg(root)

		upstream, err := findUpstreamForExtension(consumesPath, extPath)
		if err != nil {
			t.Fatal(err)
		}
		if upstream != "rebar/C2-AGENTS.1.0" {
			t.Fatalf("findUpstreamForExtension = %q, want %q", upstream, "rebar/C2-AGENTS.1.0")
		}
	})
}

func TestAskInitCountsContractsWithContractPrefix(t *testing.T) {
	root := t.TempDir()
	testutil.WriteFile(t, root, ".rebarrc", "contract_prefix = \"\"\n")
	testutil.WriteFile(t, root, "README.md", "# Demo\n")
	testutil.WriteFile(t, root, "architecture/PARTNER-TOPOLOGY.1.0.md", "# Topology\n")
	testutil.WriteFile(t, root, "architecture/AUTH-FLOW.1.0.md", "# Auth\n")
	testutil.WriteFile(t, root, "architecture/CONTRACT-TEMPLATE.md", "# template\n")
	testutil.WriteFile(t, root, "architecture/CONTRACT-REGISTRY.md", "# registry\n")
	testutil.WriteFile(t, root, "architecture/README.md", "# readme\n")
	testutil.WriteFile(t, root, "architecture/DESIGN.md", "# design\n")

	var out, errBuf bytes.Buffer
	if code := ask.RunIn(root, []string{"init"}, &out, &errBuf); code != 0 {
		t.Fatalf("ask init exit %d: out=%s err=%s", code, out.String(), errBuf.String())
	}
	if !strings.Contains(out.String(), "`architecture/` (2 contracts)") {
		t.Fatalf("ask init output should report 2 contracts:\n%s", out.String())
	}
}
