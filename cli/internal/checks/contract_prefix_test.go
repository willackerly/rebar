package checks

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/willackerly/rebar/cli/internal/testutil"
)

func runCheckByName(t *testing.T, root, name string, args ...string) (string, string, int) {
	t.Helper()
	c, ok := Lookup(name)
	if !ok {
		t.Fatalf("check %q not registered", name)
	}
	var out, errBuf bytes.Buffer
	code := c.Run(&Context{Root: root, Stdout: &out, Stderr: &errBuf}, args)
	return out.String(), errBuf.String(), code
}

func TestContractPrefixContractRefs(t *testing.T) {
	hdr := func(id string) string { return testutil.Tags.Replace("// @contract:" + id + "\n") }

	t.Run("empty prefix resolves unprefixed files", func(t *testing.T) {
		root := t.TempDir()
		testutil.WriteFile(t, root, ".rebarrc", "tier = 3\ncontract_prefix = \"\"\n")
		testutil.WriteFile(t, root, "architecture/PARTNER-TOPOLOGY.1.0.md", "# Partner Topology\n")
		testutil.WriteFile(t, root, "src/ok.go", hdr("PARTNER-TOPOLOGY.1.0")+"package src\n")
		testutil.WriteFile(t, root, "src/bad.go", hdr("MISSING-ONE.1.0")+"package src\n")

		out, _, code := runCheckByName(t, root, "check-contract-refs")
		if code != 1 {
			t.Fatalf("exit %d, want 1:\n%s", code, out)
		}
		if !strings.Contains(out, "Checked 2 contract references, 1 broken.") {
			t.Fatalf("unexpected summary:\n%s", out)
		}
		if !strings.Contains(out, "Expected: architecture/MISSING-ONE.1.0.md") {
			t.Fatalf("expected unprefixed path in error:\n%s", out)
		}
	})

	t.Run("custom prefix SPEC- via env override", func(t *testing.T) {
		root := t.TempDir()
		testutil.WriteFile(t, root, ".rebarrc", "tier = 3\ncontract_prefix = \"\"\n")
		testutil.WriteFile(t, root, "architecture/SPEC-S1-API.1.0.md", "# API\n")
		testutil.WriteFile(t, root, "src/ok.go", hdr("S1-API.1.0")+"package src\n")
		t.Setenv("REBAR_CONTRACT_PREFIX", "SPEC-")

		out, _, code := runCheckByName(t, root, "check-contract-refs")
		if code != 0 {
			t.Fatalf("exit %d, want 0:\n%s", code, out)
		}
		if !strings.Contains(out, "Checked 1 contract references, 0 broken.") {
			t.Fatalf("unexpected output:\n%s", out)
		}
	})
}

func TestContractPrefixComputeAndCheckRegistry(t *testing.T) {
	hdr := func(id string) string { return testutil.Tags.Replace("// @contract:" + id + "\n") }
	contractBody := "# Partner Topology\n\n**Status:** active\n\n## Purpose\nDefines partner network topology.\n"

	t.Run("empty prefix generates registry excluding templates/docs and checks consistency", func(t *testing.T) {
		root := t.TempDir()
		testutil.WriteFile(t, root, ".rebarrc", "tier = 3\ncontract_prefix = \"\"\nregistry_impl_counts = true\n")
		testutil.WriteFile(t, root, "architecture/PARTNER-TOPOLOGY.1.0.md", contractBody)
		testutil.WriteFile(t, root, "architecture/PARTNER-TOPOLOGY.1.0.impl.md", contractBody)
		testutil.WriteFile(t, root, "architecture/CONTRACT-TEMPLATE.md", contractBody)
		testutil.WriteFile(t, root, "architecture/CONTRACT-SEAM-TEMPLATE.md", contractBody)
		testutil.WriteFile(t, root, "architecture/CONTRACT-REGISTRY.template.md", contractBody)
		testutil.WriteFile(t, root, "architecture/CONTRACT-GAPS.md", contractBody)
		testutil.WriteFile(t, root, "architecture/README.md", "# Architecture\n")
		testutil.WriteFile(t, root, "architecture/DESIGN.md", "# Design\n")
		testutil.WriteFile(t, root, "src/topo.go", hdr("PARTNER-TOPOLOGY.1.0")+hdr("GHOST-ID.1.0")+"package src\n")

		out, errOut, code := runCheckByName(t, root, "compute-registry")
		if code != 0 {
			t.Fatalf("compute-registry exit %d: out=%s err=%s", code, out, errOut)
		}
		regBytes, err := os.ReadFile(filepath.Join(root, "architecture", "CONTRACT-REGISTRY.md"))
		if err != nil {
			t.Fatal(err)
		}
		reg := string(regBytes)
		if !strings.Contains(reg, "| PARTNER-TOPOLOGY | 1.0 | active | 1 | Defines partner network topology. |") {
			t.Fatalf("missing PARTNER-TOPOLOGY row in registry:\n%s", reg)
		}
		if !strings.Contains(reg, "- PARTNER-TOPOLOGY.1.0.md\n") {
			t.Fatalf("missing PARTNER-TOPOLOGY.1.0.md bullet in registry:\n%s", reg)
		}
		if !strings.Contains(reg, "no architecture/GHOST-ID.*.md found") {
			t.Fatalf("shadow ref should omit CONTRACT- prefix:\n%s", reg)
		}
		for _, excluded := range []string{"CONTRACT-TEMPLATE", "CONTRACT-SEAM-TEMPLATE", "CONTRACT-GAPS", "README", "DESIGN", ".impl.md"} {
			if strings.Contains(reg, excluded) {
				t.Fatalf("non-contract %q leaked into registry:\n%s", excluded, reg)
			}
		}

		// compute-registry --check passes on freshly generated registry
		out, _, code = runCheckByName(t, root, "compute-registry", "--check")
		if code != 0 {
			t.Fatalf("compute-registry --check exit %d:\n%s", code, out)
		}

		// check-registry passes for the generated registry + implementing file
		out, _, code = runCheckByName(t, root, "check-registry")
		if code != 0 {
			t.Fatalf("check-registry exit %d:\n%s", code, out)
		}
	})

	t.Run("custom prefix SPEC-", func(t *testing.T) {
		root := t.TempDir()
		testutil.WriteFile(t, root, ".rebarrc", "tier = 3\ncontract_prefix = SPEC-\nregistry_impl_counts = true\n")
		testutil.WriteFile(t, root, "architecture/SPEC-S1-API.2.1.md", contractBody)
		testutil.WriteFile(t, root, "architecture/SPEC-TEMPLATE.md", contractBody)
		testutil.WriteFile(t, root, "architecture/CONTRACT-S9-OLD.1.0.md", contractBody)
		testutil.WriteFile(t, root, "src/api.go", hdr("S1-API.2.1")+hdr("GHOST.1.0")+"package src\n")

		out, _, code := runCheckByName(t, root, "compute-registry", "--stdout")
		if code != 0 {
			t.Fatalf("compute-registry --stdout exit %d:\n%s", code, out)
		}
		if !strings.Contains(out, "| S1-API | 2.1 | active | 1 |") {
			t.Fatalf("missing S1-API row:\n%s", out)
		}
		if !strings.Contains(out, "- SPEC-S1-API.2.1.md\n") {
			t.Fatalf("missing SPEC-S1-API.2.1.md bullet:\n%s", out)
		}
		if !strings.Contains(out, "no architecture/SPEC-GHOST.*.md found") {
			t.Fatalf("shadow ref should use SPEC- prefix:\n%s", out)
		}
		if strings.Contains(out, "S9-OLD") || strings.Contains(out, "TEMPLATE") {
			t.Fatalf("unrelated files leaked into SPEC- registry:\n%s", out)
		}
	})
}

func TestContractPrefixJTBDCompliancePrefixUniqueness(t *testing.T) {
	jtbdOK := "# Contract\n\n**Status:** active\n\n## Why this exists\nNeeded.\n\n## Who needs this\nUsers.\n\n## Scenarios\nWorks.\n"

	t.Run("check-jtbd-presence with empty prefix", func(t *testing.T) {
		root := t.TempDir()
		testutil.WriteFile(t, root, ".rebarrc", "tier = 3\ncontract_prefix = \"\"\n")
		testutil.WriteFile(t, root, "architecture/PARTNER-TOPOLOGY.1.0.md", jtbdOK)
		testutil.WriteFile(t, root, "architecture/CONTRACT-TEMPLATE.md", "# empty template\n")
		testutil.WriteFile(t, root, "architecture/CONTRACT-SEAM-TEMPLATE.md", "# empty seam\n")
		testutil.WriteFile(t, root, "architecture/CONTRACT-REGISTRY.md", "# registry\n")
		testutil.WriteFile(t, root, "architecture/README.md", "# readme\n")
		testutil.WriteFile(t, root, "architecture/DESIGN.md", "# design\n")

		out, _, code := runCheckByName(t, root, "check-jtbd-presence")
		if code != 0 {
			t.Fatalf("check-jtbd-presence exit %d:\n%s", code, out)
		}
		if !strings.Contains(out, "Checked 1 latest-version contract(s), 0 superseded skipped, 0 with missing JTBD sections.") {
			t.Fatalf("unexpected output:\n%s", out)
		}
	})

	t.Run("check-prefix-uniqueness with empty and custom prefixes", func(t *testing.T) {
		root := t.TempDir()
		testutil.WriteFile(t, root, ".rebarrc", "tier = 3\ncontract_prefix = \"\"\n")
		reg := "# Contract Registry\n\n## Contract Files\n\n- S1-FOO.1.0.md\n- S1-BAR.1.0.md\n\n## Contract Health\n\n- **S1-SHADOW** — referenced in source, no architecture/S1-SHADOW.*.md found\n"
		testutil.WriteFile(t, root, "architecture/CONTRACT-REGISTRY.md", reg)

		out, _, code := runCheckByName(t, root, "check-prefix-uniqueness")
		if code != 1 {
			t.Fatalf("expected collision failure, got exit %d:\n%s", code, out)
		}
		if !strings.Contains(out, "S1: S1-BAR, S1-FOO") {
			t.Fatalf("expected S1 collision (without shadow bullet):\n%s", out)
		}

		// Custom prefix SPEC-
		root2 := t.TempDir()
		testutil.WriteFile(t, root2, ".rebarrc", "tier = 3\ncontract_prefix = SPEC-\n")
		reg2 := "# Contract Registry\n\n## Contract Files\n\n- SPEC-S1-FOO.1.0.md\n- SPEC-S1-BAR.1.0.md\n"
		testutil.WriteFile(t, root2, "architecture/CONTRACT-REGISTRY.md", reg2)

		out2, _, code2 := runCheckByName(t, root2, "check-prefix-uniqueness")
		if code2 != 1 || !strings.Contains(out2, "S1: S1-BAR, S1-FOO") {
			t.Fatalf("SPEC- collision check exit %d:\n%s", code2, out2)
		}
	})

	t.Run("check-compliance maturity with empty prefix excludes templates/docs", func(t *testing.T) {
		root := t.TempDir()
		testutil.WriteFile(t, root, ".rebar-version", "v4.0.0\n")
		testutil.WriteFile(t, root, ".rebarrc", "tier = 1\ncontract_prefix = \"\"\n")
		testutil.WriteFile(t, root, "README.md", "# Demo\n> **rebar v4.0.0** | **Tier 1: PARTIAL**\n")
		testutil.WriteFile(t, root, "architecture/PARTNER-TOPOLOGY.1.0.md", jtbdOK)
		testutil.WriteFile(t, root, "architecture/AUTH-FLOW.1.0.md", jtbdOK)
		testutil.WriteFile(t, root, "architecture/CONTRACT-TEMPLATE.md", "**Status:** stub\n")
		testutil.WriteFile(t, root, "architecture/CONTRACT-SEAM-TEMPLATE.md", "**Status:** stub\n")
		testutil.WriteFile(t, root, "architecture/CONTRACT-REGISTRY.md", "**Status:** stub\n")
		testutil.WriteFile(t, root, "architecture/README.md", "**Status:** stub\n")
		testutil.WriteFile(t, root, "architecture/DESIGN.md", "**Status:** stub\n")

		out, _, code := runCheckByName(t, root, "check-compliance")
		if code != 0 {
			t.Fatalf("check-compliance exit %d:\n%s", code, out)
		}
		if !strings.Contains(out, "OK: 2 of 2 live contract(s) declare maturity — 0 stub-or-draft-or-undeclared (0.0%)") {
			t.Fatalf("unexpected compliance maturity output:\n%s", out)
		}
	})
}

func TestContractPrefixVersionBump(t *testing.T) {
	testutil.IsolateGitConfig(t)
	root := testutil.InitRepo(t)
	testutil.WriteFile(t, root, ".rebarrc", "tier = 3\ncontract_prefix = \"\"\n")
	testutil.WriteFile(t, root, "architecture/PARTNER-TOPOLOGY.1.0.md", "# Partner Topology\n\nBody text that stays similar across versions.\n")
	testutil.WriteFile(t, root, "architecture/README.md", "# Architecture README\n\nOverview text.\n")
	testutil.Git(t, root, "add", "-A")
	testutil.Git(t, root, "commit", "-q", "-m", "initial")

	testutil.Git(t, root, "mv", "architecture/PARTNER-TOPOLOGY.1.0.md", "architecture/PARTNER-TOPOLOGY.2.0.md")
	testutil.Git(t, root, "mv", "architecture/README.md", "architecture/DESIGN.md")
	testutil.Git(t, root, "commit", "-q", "-m", "bump topology and rename readme")

	_, errOut, code := runCheckByName(t, root, "check-version-bump")
	if code != 0 {
		t.Fatalf("check-version-bump exit %d: %s", code, errOut)
	}
	outbox, err := os.ReadFile(filepath.Join(root, "architecture", ".state", "pending-notifications.md"))
	if err != nil {
		t.Fatalf("outbox not written: %v", err)
	}
	text := string(outbox)
	if !strings.Contains(text, "## PARTNER-TOPOLOGY: 1.0 → 2.0") {
		t.Fatalf("missing version bump entry:\n%s", text)
	}
	if strings.Contains(text, "README") || strings.Contains(text, "DESIGN") {
		t.Fatalf("non-contract rename recorded in outbox:\n%s", text)
	}
}
