package checks

import (
	"bytes"
	"strings"
	"testing"

	"github.com/willackerly/rebar/cli/internal/testutil"
)

func TestJTBDTraceabilityChain(t *testing.T) {
	clearSettings(t)

	hdr := func(id string) string { return testutil.Tags.Replace("// @contract:" + id + "\n") }
	validContract := func(source, status string) string {
		return "# CONTRACT-UPLOAD.1.0\n\n" +
			"**Version:** 1.0\n" +
			"**Status:** " + status + "\n" +
			"**Source:** `" + source + "`\n\n" +
			"## Why this exists\nOperators need resumable file uploads.\n\n" +
			"## Who needs this\n- Maya (`product/personas/maya.md`)\n\n" +
			"## Scenarios\n### Scenario 1\nMaya uploads a file.\n"
	}

	t.Run("complete Persona -> JTBD -> BDD .feature -> Contract -> Code passes", func(t *testing.T) {
		root := t.TempDir()
		testutil.WriteFile(t, root, ".rebarrc", "tier = 3\n")
		testutil.WriteFile(t, root, "product/personas/maya.md", "# Persona: Maya\nField operator.\n")
		testutil.WriteFile(t, root, "product/features/upload.feature", "Feature: Resumable upload\n  Scenario: Maya uploads a file\n")
		testutil.WriteFile(t, root, "architecture/CONTRACT-UPLOAD.1.0.md", validContract("product/features/upload.feature", "active"))
		testutil.WriteFile(t, root, "src/upload.go", hdr("UPLOAD.1.0")+"package src\n")

		var out bytes.Buffer
		if code := runJTBDPresence(&Context{Root: root, Stdout: &out, Stderr: &out}, nil); code != 0 {
			t.Fatalf("complete traceability chain failed (exit %d):\n%s", code, out.String())
		}
	})

	t.Run("catches broken BDD ref, unlinked feature, unlinked persona, and unimplemented active BDD contract", func(t *testing.T) {
		root := t.TempDir()
		testutil.WriteFile(t, root, ".rebarrc", "tier = 3\n")
		testutil.WriteFile(t, root, "product/personas/maya.md", "# Persona: Maya\n")
		testutil.WriteFile(t, root, "product/personas/sam.md", "# Persona: Sam\n")
		testutil.WriteFile(t, root, "product/features/upload.feature", "Feature: Upload\n")
		testutil.WriteFile(t, root, "product/features/orphan.feature", "Feature: Orphan\n")
		testutil.WriteFile(t, root, "architecture/CONTRACT-UPLOAD.1.0.md", validContract("product/features/upload.feature", "active"))
		testutil.WriteFile(t, root, "architecture/CONTRACT-MISSING.1.0.md", validContract("product/features/missing.feature", "draft"))

		var out bytes.Buffer
		if code := runJTBDPresence(&Context{Root: root, Stdout: &out, Stderr: &out}, nil); code != 1 {
			t.Fatalf("expected failure at Tier 3, got %d:\n%s", code, out.String())
		}
		got := out.String()
		for _, want := range []string{
			"BROKEN-BDD-REF: architecture/CONTRACT-MISSING.1.0.md — missing referenced feature product/features/missing.feature",
			"UNIMPLEMENTED-BDD-CONTRACT: architecture/CONTRACT-UPLOAD.1.0.md",
			"UNLINKED-FEATURE: product/features/orphan.feature",
			"UNLINKED-PERSONA: product/personas/sam.md",
		} {
			if !strings.Contains(got, want) {
				t.Errorf("missing expected diagnostic %q:\n%s", want, got)
			}
		}
	})

	t.Run("feature tagging # CONTRACT:<repo>/<ID> links cleanly, scripts/*.mjs counts as code ref, TRACEABILITY.md links features, and UNLINKED-FEATURE is advisory", func(t *testing.T) {
		root := t.TempDir()
		testutil.WriteFile(t, root, ".rebarrc", "tier = 3\n")
		testutil.WriteFile(t, root, "architecture/CONTRACT-SYNC.1.0.md", validContract("product/features/sync.feature", "active"))
		testutil.WriteFile(t, root, "product/personas/maya.md", "# Persona: Maya\n")
		testutil.WriteFile(t, root, "product/features/sync.feature", testutil.Tags.Replace("# @contract:myrepo/SYNC.1.0\nFeature: Sync\n"))
		testutil.WriteFile(t, root, "product/features/indexed.feature", "Feature: Indexed\n")
		testutil.WriteFile(t, root, "product/features/unlinked.feature", "Feature: Unlinked\n")
		testutil.WriteFile(t, root, "TRACEABILITY.md", "| Feature | Owner |\n| `product/features/indexed.feature` | core |\n")
		testutil.WriteFile(t, root, "scripts/sync.mjs", hdr("myrepo/SYNC.1.0")+"export const ok = true;\n")

		var out bytes.Buffer
		if code := runJTBDPresence(&Context{Root: root, Stdout: &out, Stderr: &out}, nil); code != 0 {
			t.Fatalf("expected exit 0 (advisory UNLINKED-FEATURE only), got %d:\n%s", code, out.String())
		}
		got := out.String()
		if strings.Contains(got, "BROKEN-FEATURE-CONTRACT") {
			t.Errorf("namespaced CONTRACT:myrepo/SYNC.1.0 should not fail:\n%s", got)
		}
		if strings.Contains(got, "UNIMPLEMENTED-BDD-CONTRACT") {
			t.Errorf("scripts/sync.mjs with CONTRACT:myrepo/SYNC.1.0 should satisfy code ref:\n%s", got)
		}
		if strings.Contains(got, "indexed.feature") {
			t.Errorf("TRACEABILITY.md should link indexed.feature:\n%s", got)
		}
		if !strings.Contains(got, "WARN: UNLINKED-FEATURE: product/features/unlinked.feature") {
			t.Errorf("expected advisory WARN: UNLINKED-FEATURE for unlinked.feature:\n%s", got)
		}
	})

	t.Run("feature tagging # CONTRACT:<ID> flags genuinely missing contract IDs", func(t *testing.T) {
		root := t.TempDir()
		testutil.WriteFile(t, root, ".rebarrc", "tier = 3\n")
		testutil.WriteFile(t, root, "architecture/CONTRACT-SYNC.1.0.md", "# Sync\n\n## Why this exists\nx\n## Who needs this\nx\n## Scenarios\nx\n")
		testutil.WriteFile(t, root, "product/features/bad.feature", testutil.Tags.Replace("# @contract:myrepo/NOPE.1.0\nFeature: Bad\n"))

		var out bytes.Buffer
		if code := runJTBDPresence(&Context{Root: root, Stdout: &out, Stderr: &out}, nil); code != 1 {
			t.Fatalf("expected failure for missing contract ID in feature, got %d:\n%s", code, out.String())
		}
		if !strings.Contains(out.String(), "BROKEN-FEATURE-CONTRACT: product/features/bad.feature") {
			t.Errorf("expected BROKEN-FEATURE-CONTRACT for bad.feature:\n%s", out.String())
		}
	})
}
