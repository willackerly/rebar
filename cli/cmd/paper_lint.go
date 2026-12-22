package cmd

import (
	"os"
	"strconv"

	"github.com/spf13/cobra"
	"github.com/willackerly/rebar/cli/internal/checks"
)

var (
	paperLintStrict           bool
	paperLintRequireLedger    bool
	paperLintMaxAbstractWords int
	paperLintMaxAvgSentence   int
)

var paperLintCmd = &cobra.Command{
	Use:   "paper-lint [flags] <file.md...>",
	Short: "Lint technical papers and READMEs against Publication Red-Team rules (P1–P8)",
	Long: `Mechanically check external papers, whitepapers, technical briefs, and READMEs
against rebar's Two-Layer Writing (P1–P8) and Five-Pass Publication Red-Team
(RT-1..RT-5) rules (practices/publication-red-team.md).

Advisory by default (exits 0); pass --strict to exit 1 on any finding.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		var passArgs []string
		if paperLintStrict {
			passArgs = append(passArgs, "--strict")
		}
		if paperLintRequireLedger {
			passArgs = append(passArgs, "--require-ledger")
		}
		if paperLintMaxAbstractWords > 0 {
			passArgs = append(passArgs, "--max-abstract-words", strconv.Itoa(paperLintMaxAbstractWords))
		}
		if paperLintMaxAvgSentence > 0 {
			passArgs = append(passArgs, "--max-avg-sentence", strconv.Itoa(paperLintMaxAvgSentence))
		}
		passArgs = append(passArgs, args...)

		cwd, _ := os.Getwd()
		root := cwd
		if cfg != nil && cfg.RepoRoot != "" {
			root = cfg.RepoRoot
		}
		code := checks.RunPaperLint(&checks.Context{
			Root:   root,
			Dir:    cwd,
			Stdout: os.Stdout,
			Stderr: os.Stderr,
		}, passArgs)
		if code != 0 {
			os.Exit(code)
		}
		return nil
	},
}

func init() {
	paperLintCmd.Flags().BoolVar(&paperLintStrict, "strict", false, "exit 1 on any finding (default is advisory exit 0)")
	paperLintCmd.Flags().BoolVar(&paperLintRequireLedger, "require-ledger", false, "require an RT-1..RT-5 sign-off ledger")
	paperLintCmd.Flags().IntVar(&paperLintMaxAbstractWords, "max-abstract-words", 200, "maximum recommended Abstract word count")
	paperLintCmd.Flags().IntVar(&paperLintMaxAvgSentence, "max-avg-sentence", 28, "maximum recommended average words/sentence in Abstract and Introduction")
	rootCmd.AddCommand(paperLintCmd)
}
