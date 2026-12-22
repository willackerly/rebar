package checks

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// paper-lint: mechanical companion to practices/publication-red-team.md
// (Two-Layer Writing P1-P8 + Five-Pass Red-Teaming RT-1..RT-5).
//
// Advisory by default (exits 0 per Working Agreement 05); pass `--strict` to
// exit 1 on any finding, and `--require-ledger` to require an RT-1..RT-5
// sign-off block.
func init() {
	register(&Check{Name: "paper-lint", Run: RunPaperLint})
}

var (
	paperHeadingRE       = regexp.MustCompile(`^(#{1,6})\s+(.+?)\s*$`)
	paperAbstractTitleRE = regexp.MustCompile(`^(?:\d+\.?\s+)?abstract(?:\b|$)`)
	paperIntroTitleRE    = regexp.MustCompile(`^(?:\d+\.?\s+)?(?:introduction|intro)(?:\b|$)`)
	paperInlineCodeRE    = regexp.MustCompile("`[^`]+`")
	paperMDLinkRE        = regexp.MustCompile(`\[[^\]]*\]\([^)]*\)`)
	paperNestedParensRE  = regexp.MustCompile(`\([^)]*\[[^\]]*\][^)]*\)`)
	paperHypeRE          = regexp.MustCompile(`(?i)\b(?:breakthrough|bulletproof|sota|state-of-the-art|game-changing|revolutionary|proves)\b`)
	paperBarePPRE        = regexp.MustCompile(`(?i)[+-]?\d+(?:\.\d+)?\s*pp\b`)
	paperAnchorRangeRE   = regexp.MustCompile(`(?i)(?:from\s+\d+(?:\.\d+)?%\s*(?:to|->|→)\s*\d+(?:\.\d+)?%|\d+(?:\.\d+)?%\s*(?:->|→)\s*\d+(?:\.\d+)?%)`)
	paperInternalIDRE    = regexp.MustCompile(`\b(?:W[0-9]+[A-Za-z0-9_-]*|t[0-9]{1,3}[a-z]?|A[0-9]{2,4})\b`)
	paperCommitSHARE     = regexp.MustCompile(`\b[0-9a-f]{7,40}\b`)
	paperSentenceSplitRE = regexp.MustCompile(`[.!?]+(?:\s+|$)`)
)

type paperFinding struct {
	file string
	line int
	rule string
	msg  string
}

type paperLintOpts struct {
	strict           bool
	requireLedger    bool
	maxAbstractWords int
	maxAvgSentence   int
}

// RunPaperLint runs the paper-lint check against the markdown files in args.
func RunPaperLint(ctx *Context, args []string) int {
	opts := paperLintOpts{
		maxAbstractWords: 200,
		maxAvgSentence:   28,
	}
	var files []string
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--strict":
			opts.strict = true
		case "--require-ledger":
			opts.requireLedger = true
		case "--max-abstract-words":
			if i+1 >= len(args) {
				fmt.Fprintln(ctx.Stderr, "paper-lint: --max-abstract-words requires an integer")
				return 2
			}
			i++
			n, err := strconv.Atoi(args[i])
			if err != nil || n <= 0 {
				fmt.Fprintf(ctx.Stderr, "paper-lint: invalid --max-abstract-words %q\n", args[i])
				return 2
			}
			opts.maxAbstractWords = n
		case "--max-avg-sentence":
			if i+1 >= len(args) {
				fmt.Fprintln(ctx.Stderr, "paper-lint: --max-avg-sentence requires an integer")
				return 2
			}
			i++
			n, err := strconv.Atoi(args[i])
			if err != nil || n <= 0 {
				fmt.Fprintf(ctx.Stderr, "paper-lint: invalid --max-avg-sentence %q\n", args[i])
				return 2
			}
			opts.maxAvgSentence = n
		case "-h", "--help":
			fmt.Fprintln(ctx.Stdout, "Usage: rebar paper-lint [--strict] [--require-ledger] [--max-abstract-words 200] [--max-avg-sentence 28] <file.md...>")
			return 0
		default:
			if strings.HasPrefix(args[i], "-") {
				fmt.Fprintf(ctx.Stderr, "paper-lint: unknown flag %q\n", args[i])
				return 2
			}
			files = append(files, args[i])
		}
	}

	if len(files) == 0 {
		fmt.Fprintln(ctx.Stdout, "paper-lint: OK — 0 file(s) specified (pass markdown paths to lint)")
		return 0
	}

	var all []paperFinding
	for _, f := range files {
		full := f
		if !filepath.IsAbs(full) {
			full = filepath.Join(ctx.WorkDir(), full)
		}
		data, err := os.ReadFile(full)
		if err != nil {
			fmt.Fprintf(ctx.Stderr, "paper-lint: cannot read %s: %v\n", f, err)
			return 2
		}
		all = append(all, lintPaperDoc(f, string(data), opts)...)
	}

	for _, f := range all {
		if f.line > 0 {
			fmt.Fprintf(ctx.Stdout, "  %s:%d: [%s] %s\n", f.file, f.line, f.rule, f.msg)
		} else {
			fmt.Fprintf(ctx.Stdout, "  %s: [%s] %s\n", f.file, f.rule, f.msg)
		}
	}

	mode := "advisory"
	if opts.strict {
		mode = "strict"
	}
	if len(all) == 0 {
		fmt.Fprintf(ctx.Stdout, "paper-lint: OK — checked %d file(s), 0 finding(s) [%s]\n", len(files), mode)
		return 0
	}
	if opts.strict {
		fmt.Fprintf(ctx.Stdout, "paper-lint: FAIL — %d finding(s) across %d file(s) [%s]\n", len(all), len(files), mode)
		return 1
	}
	fmt.Fprintf(ctx.Stdout, "paper-lint: WARN — %d finding(s) across %d file(s) [%s; exit 0 — pass --strict to block]\n", len(all), len(files), mode)
	return 0
}

func lintPaperDoc(display, body string, opts paperLintOpts) []paperFinding {
	var findings []paperFinding
	lines := strings.Split(body, "\n")

	inFence := false
	section := "other" // "abstract", "intro", "appendix", "other"
	inAppendix := false
	abstractStartLine := 0
	introStartLine := 0
	var abstractProse []string
	var introProse []string

	for idx, raw := range lines {
		lineno := idx + 1
		trimmed := strings.TrimSpace(strings.TrimSuffix(raw, "\r"))

		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}

		if m := paperHeadingRE.FindStringSubmatch(trimmed); m != nil {
			title := strings.ToLower(strings.TrimSpace(m[2]))
			switch {
			case strings.HasPrefix(title, "appendix") || strings.Contains(title, "provenance") || strings.Contains(title, "reproducibility"):
				section = "appendix"
				inAppendix = true
			case paperAbstractTitleRE.MatchString(title):
				section = "abstract"
				if abstractStartLine == 0 {
					abstractStartLine = lineno
				}
			case paperIntroTitleRE.MatchString(title):
				section = "intro"
				if introStartLine == 0 {
					introStartLine = lineno
				}
			default:
				if !inAppendix {
					section = "other"
				}
			}
			continue
		}

		if trimmed == "" || strings.HasPrefix(trimmed, "|") || strings.HasPrefix(trimmed, "<!--") {
			continue
		}

		// Strip inline code and markdown link targets so docs quoting syntax or
		// referencing URLs do not trigger prose rules.
		prose := stripInlineCodeAndLinks(trimmed)

		if section == "abstract" && !strings.HasPrefix(trimmed, ">") {
			abstractProse = append(abstractProse, prose)
		} else if section == "intro" && !strings.HasPrefix(trimmed, ">") {
			introProse = append(introProse, prose)
		}

		// P5: zero nested parentheses/brackets in main prose.
		if !inAppendix && paperNestedParensRE.MatchString(prose) {
			findings = append(findings, paperFinding{
				file: display, line: lineno, rule: "nested-parens",
				msg: "nested brackets inside parentheses (... [...] ...) in main prose (P5)",
			})
		}

		// P7: banned hype words outside inline code/fences.
		if !inAppendix {
			if m := paperHypeRE.FindString(prose); m != "" {
				findings = append(findings, paperFinding{
					file: display, line: lineno, rule: "hype-word",
					msg: fmt.Sprintf("avoid hype term %q in main prose (P7)", m),
				})
			}
		}

		// P8: bare percentage-point delta lacking absolute baseline anchor.
		if !inAppendix && paperBarePPRE.MatchString(prose) && !paperAnchorRangeRE.MatchString(prose) {
			findings = append(findings, paperFinding{
				file: display, line: lineno, rule: "bare-pp",
				msg: "percentage-point (pp) shift lacks an explicit 'from X% to Y%' baseline anchor (P8)",
			})
		}

		// P1/P2: leaked internal IDs or raw commit SHAs in main prose outside Appendix A.
		if !inAppendix {
			for _, id := range paperInternalIDRE.FindAllString(prose, -1) {
				if isBenignToken(id) {
					continue
				}
				findings = append(findings, paperFinding{
					file: display, line: lineno, rule: "internal-id",
					msg: fmt.Sprintf("possible internal ID %q in main prose — move to Appendix A (P1/P2)", id),
				})
				break
			}
			for _, sha := range paperCommitSHARE.FindAllString(prose, -1) {
				if looksLikeCommitSHA(sha) {
					findings = append(findings, paperFinding{
						file: display, line: lineno, rule: "commit-sha",
						msg: fmt.Sprintf("possible raw commit hash %q in main prose — move to Appendix A (P1/P2)", sha),
					})
					break
				}
			}
		}
	}

	// P3: Abstract word cap.
	if len(abstractProse) > 0 {
		joined := strings.Join(abstractProse, " ")
		words := len(strings.Fields(joined))
		if words > opts.maxAbstractWords {
			findings = append(findings, paperFinding{
				file: display, line: abstractStartLine, rule: "abstract-length",
				msg: fmt.Sprintf("Abstract has %d words (recommended <= %d; P3)", words, opts.maxAbstractWords),
			})
		}
		if avg, n := avgSentenceWords(joined); n >= 2 && avg > float64(opts.maxAvgSentence) {
			findings = append(findings, paperFinding{
				file: display, line: abstractStartLine, rule: "sentence-length",
				msg: fmt.Sprintf("Abstract averages %.1f words/sentence across %d sentences (recommended <= %d; P5)", avg, n, opts.maxAvgSentence),
			})
		}
	}

	// P5: Introduction average sentence length.
	if len(introProse) > 0 {
		joined := strings.Join(introProse, " ")
		if avg, n := avgSentenceWords(joined); n >= 2 && avg > float64(opts.maxAvgSentence) {
			findings = append(findings, paperFinding{
				file: display, line: introStartLine, rule: "sentence-length",
				msg: fmt.Sprintf("Introduction averages %.1f words/sentence across %d sentences (recommended <= %d; P5)", avg, n, opts.maxAvgSentence),
			})
		}
	}

	// Optional RT-1..RT-5 sign-off ledger check.
	if opts.requireLedger {
		var missing []string
		for _, pass := range []string{"RT-1", "RT-2", "RT-3", "RT-4", "RT-5"} {
			if !strings.Contains(body, pass) {
				missing = append(missing, pass)
			}
		}
		if len(missing) > 0 {
			findings = append(findings, paperFinding{
				file: display, line: 0, rule: "missing-ledger",
				msg: "missing Publication Red-Team sign-off passes: " + strings.Join(missing, ", "),
			})
		}
	}

	return findings
}

func stripInlineCodeAndLinks(s string) string {
	s = paperInlineCodeRE.ReplaceAllString(s, " ")
	s = paperMDLinkRE.ReplaceAllString(s, " ")
	return s
}

func isBenignToken(tok string) bool {
	// Common hardware/architecture/paper tokens (A100, A10, A10G, etc.)
	switch tok {
	case "A100", "A10", "A40", "A30", "A6000":
		return true
	}
	return false
}

// looksLikeCommitSHA returns true for 7-40 char lowercase hex tokens that mix
// both digits and hex letters a-f (avoiding ordinary English words like
// "deafened"/"facade" and pure decimal numbers).
func looksLikeCommitSHA(tok string) bool {
	hasDigit, hasHexAlpha := false, false
	for i := 0; i < len(tok); i++ {
		c := tok[i]
		if c >= '0' && c <= '9' {
			hasDigit = true
		} else if c >= 'a' && c <= 'f' {
			hasHexAlpha = true
		}
	}
	return hasDigit && hasHexAlpha
}

func avgSentenceWords(prose string) (float64, int) {
	parts := paperSentenceSplitRE.Split(strings.TrimSpace(prose), -1)
	totalWords, sentences := 0, 0
	for _, p := range parts {
		w := len(strings.Fields(p))
		if w == 0 {
			continue
		}
		totalWords += w
		sentences++
	}
	if sentences == 0 {
		return 0, 0
	}
	return float64(totalWords) / float64(sentences), sentences
}
