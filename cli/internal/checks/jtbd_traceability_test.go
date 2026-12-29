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

	t.Run("feature tagging # CONTRACT:<ID> links cleanly and flags missing contract IDs", func(t *testing.T) {
		root := t.TempDir()
		testutil.WriteFile(t, root, ".rebarrc", "tier = 3\n")
		testutil.WriteFile(t, root, "architecture/CONTRACT-SYNC.1.0.md", "# Sync\n\n## Why this exists\nx\n## Who needs this\nx\n## Scenarios\nx\n")
		testutil.WriteFile(t, root, "product/features/sync.feature", testutil.Tags.Replace("# @contract:SYNC.1.0\nFeature: Sync\n"))
		testutil.WriteFile(t, root, "product/features/bad.feature", testutil.Tags.Replace("# @contract:NOPE.1.0\nFeature: Bad\n"))

		var out bytes.Buffer
		if code := runJTBDPresence(&Context{Root: root, Stdout: &out, Stderr: &out}, nil); code != 1 {
			t.Fatalf("expected failure for missing contract ID in feature, got %d:\n%s", code, out.String())
		}
		got := out.String()
		if strings.Contains(got, "sync.feature") {
			t.Errorf("sync.feature should be linked:\n%s", got)
		}
		if !strings.Contains(got, "BROKEN-FEATURE-CONTRACT: product/features/bad.feature") {
			t.Errorf("expected BROKEN-FEATURE-CONTRACT for bad.feature:\n%s", got)
		}
	})
}
