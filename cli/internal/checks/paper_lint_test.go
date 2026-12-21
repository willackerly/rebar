package checks

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/willackerly/rebar/cli/internal/testutil"
)

func TestPaperLint(t *testing.T) {
	t.Run("n=0 empty file and clean two-layer paper pass", func(t *testing.T) {
		root := t.TempDir()
		testutil.WriteFile(t, root, "empty.md", "")
		testutil.WriteFile(t, root, "clean.md", `# Clean Architecture Evaluation

## Abstract

We measure verification error rates across twenty-two repositories. Independent review improved detection from 61.0% to 94.5% (+33.5 pp) across all evaluated suites. Remaining edge cases are documented under Gaps & Known Limits.

## Introduction

Self-referential testing fails when one author writes both code and fixtures. Splitting review into blank-context and open-box passes catches disjoint defects.

## Gaps & Known Limits

Hardware-in-the-loop measurements remain limited to two embedded targets.

## Appendix A: Reproducibility & Provenance Ledger

Run A154 pinned at commit c86495f on terminal t13s.
| RT-1 | RT-2 | RT-3 | RT-4 | RT-5 |
`)
		var out bytes.Buffer
		ctx := &Context{Root: root, Stdout: &out, Stderr: &out}
		if code := RunPaperLint(ctx, []string{"--strict", "empty.md"}); code != 0 {
			t.Fatalf("empty.md exit %d:\n%s", code, out.String())
		}
		out.Reset()
		if code := RunPaperLint(ctx, []string{"--strict", "--require-ledger", "clean.md"}); code != 0 {
			t.Fatalf("clean.md exit %d:\n%s", code, out.String())
		}
	})

	t.Run("catches P1-P8 violations, advisory exits 0, --strict exits 1", func(t *testing.T) {
		root := t.TempDir()
		longAbstract := strings.Repeat("word ", 210) + "."
		longSentence := strings.Repeat("clause ", 35) + ". " + strings.Repeat("clause ", 35) + "."
		doc := "# Draft\n\n## Abstract\n\n" + longAbstract + "\n\n## Introduction\n\n" + longSentence + "\n\n" +
			"## Results\n\n" +
			"This breakthrough improved accuracy by +12.5 pp.\n" +
			"Measured in our setup (see [internal note] for details).\n" +
			"Tracked in milestone A154 at commit c86495f.\n" +
			"Code fences and inline code `breakthrough` are ignored:\n```text\nThis breakthrough +9 pp A154 c86495f\n```\n"
		testutil.WriteFile(t, root, "draft.md", doc)

		// Advisory mode (default): prints warnings, exits 0.
		var out bytes.Buffer
		ctx := &Context{Root: root, Stdout: &out, Stderr: &out}
		if code := RunPaperLint(ctx, []string{"--require-ledger", "draft.md"}); code != 0 {
			t.Fatalf("advisory mode must exit 0, got %d:\n%s", code, out.String())
		}
		got := out.String()
		for _, rule := range []string{"[abstract-length]", "[sentence-length]", "[hype-word]", "[bare-pp]", "[nested-parens]", "[internal-id]", "[commit-sha]", "[missing-ledger]"} {
			if !strings.Contains(got, rule) {
				t.Errorf("missing expected finding %s:\n%s", rule, got)
			}
		}

		// Strict mode: exits 1.
		out.Reset()
		if code := RunPaperLint(ctx, []string{"--strict", "--require-ledger", "draft.md"}); code != 1 {
			t.Fatalf("strict mode must exit 1, got %d:\n%s", code, out.String())
		}
	})

	t.Run("self-reference lint of practices/publication-red-team.md passes strict", func(t *testing.T) {
		root, _ := filepath.Abs(filepath.Join("..", "..", ".."))
		var out bytes.Buffer
		ctx := &Context{Root: root, Stdout: &out, Stderr: &out}
		if code := RunPaperLint(ctx, []string{"--strict", "--require-ledger", "practices/publication-red-team.md"}); code != 0 {
			t.Fatalf("self-reference lint failed (exit %d):\n%s", code, out.String())
		}
	})
}
