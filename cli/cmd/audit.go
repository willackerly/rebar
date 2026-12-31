package cmd

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"
	rebarchecks "github.com/willackerly/rebar/cli/internal/checks"
	"github.com/willackerly/rebar/cli/internal/config"
	"github.com/willackerly/rebar/cli/internal/contracts"
	"github.com/willackerly/rebar/cli/internal/sourcescan"
)

var (
	auditAll string // directory to scan for repos
	auditFix bool   // auto-fix quick wins
)

var auditCmd = &cobra.Command{
	Use:   "audit [path]",
	Short: "Assess REBAR compliance for a project",
	Long: `Runs a structured compliance audit against the REBAR methodology.
Without arguments, audits the current directory.

  rebar audit              # audit current repo
  rebar audit /path/to/repo  # audit specific repo
  rebar audit --all ~/dev  # audit all repos in a directory
  rebar audit --fix        # audit + auto-fix quick wins`,
	Args: cobra.MaximumNArgs(1),
	RunE: runAudit,
}

func init() {
	auditCmd.Flags().StringVar(&auditAll, "all", "", "scan all repos in this directory")
	auditCmd.Flags().BoolVar(&auditFix, "fix", false, "auto-fix quick wins (create .rebarrc, install hook, etc.)")
	// auditCmd is registered in root.go with GroupID
}

type auditResult struct {
	Section string
	Score   int // 0-10
	Weight  int // percentage
	Checks  []checkResult
}

type checkResult struct {
	Name   string
	Pass   bool
	Detail string
}

func runAudit(cmd *cobra.Command, args []string) error {
	if auditAll != "" {
		return runAuditAll(auditAll)
	}

	root := ""
	if len(args) > 0 {
		root = args[0]
	} else if cfg != nil {
		root = cfg.RepoRoot
	} else {
		var err error
		root, err = os.Getwd()
		if err != nil {
			return err
		}
	}

	score, results := auditRepo(root)

	if auditFix {
		fixed := applyFixes(root)
		if fixed > 0 {
			fmt.Printf("\n  Applied %d fix(es). Re-running audit...\n\n", fixed)
			score, results = auditRepo(root)
		}
	}

	printAuditReport(root, score, results)
	return nil
}

type repoScore struct {
	Name  string // display name (parent/child for nested)
	Path  string
	Score float64
	Tier  string
}

// skipForRepoScan returns true for directory names that should never be
// descended into during --all repo discovery (caches, deps, build output).
func skipForRepoScan(name string) bool {
	if strings.HasPrefix(name, ".") {
		return true
	}
	switch name {
	case "node_modules", "vendor", "dist", "build", "target",
		"out", ".next", ".nuxt", "coverage":
		return true
	}
	return false
}

// collectRepos walks `dir` to find git repos, recursing into non-repo
// subdirectories up to `depth` levels. Each found repo gets a display name
// that includes its parent path relative to the original --all root, so
// `~/dev/opentdf/TDFLite` shows up as `opentdf/TDFLite` in the table.
func collectRepos(dir, prefix string, depth int, scores *[]repoScore) {
	if depth <= 0 {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if skipForRepoScan(e.Name()) {
			continue
		}
		path := filepath.Join(dir, e.Name())
		displayName := e.Name()
		if prefix != "" {
			displayName = prefix + "/" + displayName
		}
		if _, err := os.Stat(filepath.Join(path, ".git")); err == nil {
			// Git repo: audit it.
			score, _ := auditRepo(path)
			tier := auditTier(path)
			*scores = append(*scores, repoScore{Name: displayName, Path: path, Score: score, Tier: tier})
		} else if depth > 1 {
			// Not a repo — descend one more level to find nested repos
			// (e.g., ~/dev/opentdf/TDFLite under ~/dev).
			collectRepos(path, displayName, depth-1, scores)
		}
	}
}

func runAuditAll(dir string) error {
	if _, err := os.Stat(dir); err != nil {
		return fmt.Errorf("reading directory: %w", err)
	}

	var scores []repoScore
	collectRepos(dir, "", 2, &scores)

	sort.Slice(scores, func(i, j int) bool { return scores[i].Score > scores[j].Score })

	// Right-size the name column to the longest display name (min 20).
	nameWidth := 20
	for _, s := range scores {
		if len(s.Name) > nameWidth {
			nameWidth = len(s.Name)
		}
	}

	fmt.Println()
	fmt.Printf("  %-*s %6s  %s\n", nameWidth, "REPOSITORY", "SCORE", "TIER")
	fmt.Printf("  %-*s %6s  %s\n", nameWidth, strings.Repeat("─", 10), "─────", "────")
	for _, s := range scores {
		bar := scoreBar(s.Score)
		fmt.Printf("  %-*s %5.1f  %s  tier %s\n", nameWidth, s.Name, s.Score, bar, s.Tier)
	}
	fmt.Println()

	return nil
}

func auditRepo(root string) (float64, []auditResult) {
	results := []auditResult{
		auditStructure(root),
		auditContracts(root),
		auditEnforcement(root),
		auditAgents(root),
		auditLifecycle(root),
		auditAccuracy(root),
		auditTesting(root),
	}

	// Weighted score
	total := 0.0
	totalWeight := 0
	for _, r := range results {
		total += float64(r.Score) * float64(r.Weight) / 100.0
		totalWeight += r.Weight
	}
	if totalWeight > 0 {
		total = total * 100.0 / float64(totalWeight)
	}

	return total, results
}

// --- Section Auditors ---

func auditStructure(root string) auditResult {
	checks := []checkResult{
		fileExists(root, "README.md", "Project README"),
		fileContains(root, "README.md", "rebar v", "Rebar badge in README"),
		fileExists(root, "QUICKCONTEXT.md", "QUICKCONTEXT.md"),
		fileContainsAny(root, "QUICKCONTEXT.md", []string{"last-synced", "freshness:"}, "QUICKCONTEXT has last-synced or freshness date"),
		fileExists(root, "TODO.md", "TODO.md"),
		fileExists(root, "AGENTS.md", "AGENTS.md"),
		fileExists(root, ".rebarrc", ".rebarrc tier declaration"),
		fileExists(root, ".rebar-version", ".rebar-version file"),
	}
	return auditResult{Section: "Structural Presence", Score: scoreChecks(checks), Weight: 15, Checks: checks}
}

func auditContracts(root string) auditResult {
	contractsDir := config.ContractsDirFor(root)
	archDir := filepath.Join(root, contractsDir)
	checks := []checkResult{
		dirExists(root, contractsDir, contractsDir+"/ directory"),
	}

	// Count contract files
	prefix := config.ContractPrefixFor(root)
	contractCount := 0
	for _, name := range contracts.ListWithPrefix(archDir, prefix) {
		if contracts.IsIndexWithPrefix(name, prefix) || contracts.IsCompanion(name) {
			continue
		}
		if strings.HasPrefix(name, "CONTRACT-TEMPLATE") ||
			strings.HasPrefix(name, "CONTRACT-REGISTRY") ||
			strings.HasPrefix(name, "CONTRACT-SEAM-TEMPLATE") {
			continue
		}
		if prefix != "" && (strings.HasPrefix(name, prefix+"TEMPLATE") ||
			strings.HasPrefix(name, prefix+"REGISTRY") ||
			strings.HasPrefix(name, prefix+"SEAM-TEMPLATE")) {
			continue
		}
		if info, err := os.Stat(filepath.Join(archDir, name)); err != nil || info.IsDir() {
			continue
		}
		contractCount++
	}
	checks = append(checks, checkResult{
		Name: fmt.Sprintf("Contract files (%d found)", contractCount),
		Pass: contractCount > 0,
	})

	// Check for CONTRACT: headers in source
	headerCount := countContractHeaders(root)
	checks = append(checks, checkResult{
		Name:   fmt.Sprintf("CONTRACT: headers in source (%d files)", headerCount),
		Pass:   headerCount > 0,
		Detail: fmt.Sprintf("%d source files with CONTRACT: headers", headerCount),
	})

	return auditResult{Section: "Contract System", Score: scoreChecks(checks), Weight: 20, Checks: checks}
}

func auditEnforcement(root string) auditResult {
	checks := []checkResult{hookInstalled(root)}

	// The checks are built into rebar (named after the scripts they
	// replaced), so they are always available.
	for _, script := range []string{"ci-check.sh", "check-contract-refs.sh", "check-todos.sh", "refresh-context.sh"} {
		_, builtIn := rebarchecks.Lookup(script)
		checks = append(checks, checkResult{
			Name:   script + " available",
			Pass:   builtIn,
			Detail: "built into rebar",
		})
	}

	return auditResult{Section: "Enforcement & Scripts", Score: scoreChecks(checks), Weight: 15, Checks: checks}
}

func auditAgents(root string) auditResult {
	checks := []checkResult{
		dirExists(root, "agents", "agents/ directory"),
		fileExists(root, "agents/subagent-guidelines.md", "subagent-guidelines.md"),
	}

	// Count agent roles
	roles := countAgentRoles(root)
	checks = append(checks, checkResult{
		Name: fmt.Sprintf("Agent roles (%d found)", roles),
		Pass: roles > 0,
	})

	return auditResult{Section: "Agent Coordination", Score: scoreChecks(checks), Weight: 10, Checks: checks}
}

func auditLifecycle(root string) auditResult {
	checks := []checkResult{
		fileContains(root, "AGENTS.md", "session", "AGENTS.md mentions session lifecycle"),
		fileContains(root, "QUICKCONTEXT.md", "What's Next", "QUICKCONTEXT has What's Next section"),
	}

	// Check TODO length
	todoLines := countFileLines(root, "TODO.md")
	openItems := countPattern(root, "TODO.md", "- [ ]")
	checks = append(checks, checkResult{
		Name:   fmt.Sprintf("TODO.md is concise (%d lines, %d open items)", todoLines, openItems),
		Pass:   todoLines < 200 || openItems < 30,
		Detail: fmt.Sprintf("%d total lines, %d open items", todoLines, openItems),
	})

	return auditResult{Section: "Session Lifecycle", Score: scoreChecks(checks), Weight: 10, Checks: checks}
}

func auditAccuracy(root string) auditResult {
	checks := []checkResult{}

	// Check QUICKCONTEXT freshness
	lastSynced := extractDateFromFile(root, "QUICKCONTEXT.md")
	if lastSynced != "" {
		syncTime, err := time.Parse("2006-01-02", lastSynced)
		if err == nil {
			days := int(time.Since(syncTime).Hours() / 24)
			checks = append(checks, checkResult{
				Name:   fmt.Sprintf("QUICKCONTEXT freshness (%d days old)", days),
				Pass:   days <= 7,
				Detail: fmt.Sprintf("last-synced: %s (%d days ago)", lastSynced, days),
			})
		}
	} else {
		checks = append(checks, checkResult{Name: "QUICKCONTEXT freshness", Pass: false, Detail: "no last-synced date found"})
	}

	// Check if METRICS file exists
	metricsExists := false
	for _, name := range []string{"METRICS", "METRICS.md"} {
		if _, err := os.Stat(filepath.Join(root, name)); err == nil {
			metricsExists = true
			break
		}
	}
	checks = append(checks, checkResult{Name: "METRICS file exists", Pass: metricsExists})

	return auditResult{Section: "Content Accuracy", Score: scoreChecks(checks), Weight: 20, Checks: checks}
}

func auditTesting(root string) auditResult {
	checks := []checkResult{
		fileContainsAny(root, "AGENTS.md", []string{"T0", "T1", "T2", "Tier 0", "Tier 1", "Tier 2", "Tier 3", "Typecheck", "Targeted", "Package"}, "Testing tiers defined"),
	}

	// Check for static skipped-test markers (JS/TS .skip/xit/xdescribe/xtest/test.fixme,
	// Python @pytest.mark.skip/@unittest.skip, Rust #[ignore]).
	skipCount := countSkippedTests(root)
	checks = append(checks, checkResult{
		Name:   fmt.Sprintf("No skipped-test markers (%d file(s) found)", skipCount),
		Pass:   skipCount == 0,
		Detail: fmt.Sprintf("%d test file(s) with static skip markers in codebase", skipCount),
	})

	return auditResult{Section: "Testing Cascade", Score: scoreChecks(checks), Weight: 10, Checks: checks}
}

// --- Check Helpers ---

func fileExists(root, rel, name string) checkResult {
	_, err := os.Stat(filepath.Join(root, rel))
	return checkResult{Name: name, Pass: err == nil}
}

func dirExists(root, rel, name string) checkResult {
	info, err := os.Stat(filepath.Join(root, rel))
	return checkResult{Name: name, Pass: err == nil && info.IsDir()}
}

func fileContains(root, rel, pattern, name string) checkResult {
	data, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		return checkResult{Name: name, Pass: false}
	}
	return checkResult{Name: name, Pass: strings.Contains(strings.ToLower(string(data)), strings.ToLower(pattern))}
}

func fileContainsAny(root, rel string, patterns []string, name string) checkResult {
	data, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		return checkResult{Name: name, Pass: false}
	}
	lower := strings.ToLower(string(data))
	for _, p := range patterns {
		if strings.Contains(lower, strings.ToLower(p)) {
			return checkResult{Name: name, Pass: true}
		}
	}
	return checkResult{Name: name, Pass: false}
}

func hookInstalled(root string) checkResult {
	hookPath := filepath.Join(root, ".git", "hooks", "pre-commit")
	info, err := os.Lstat(hookPath)
	if err != nil {
		return checkResult{Name: "Pre-commit hook installed", Pass: false}
	}
	return checkResult{Name: "Pre-commit hook installed", Pass: info.Mode()&os.ModeSymlink != 0 || info.Mode().IsRegular()}
}

var (
	auditHeaderGlobs = []string{"*.go", "*.ts", "*.tsx", "*.py", "*.rs", "*.js", "*.mjs"}
	auditTestGlobs   = []string{"*.test.*", "*_test.*", "*.spec.*", "test_*.py"}
	// skippedTestRE matches static declarative skip markers across JS/TS,
	// Python decorators, and Rust #[ignore]. Bare JS skip names (xit/xdescribe/
	// xtest) require a word boundary so identifiers like os.Exit(79) do not match.
	skippedTestRE = regexp.MustCompile(`\.skip\(|\.skip\b|\b(?:xit|xdescribe|xtest)\s*\(|\btest\.fixme\s*\(|@pytest\.mark\.skip\b|@unittest\.skip\b|#\[ignore(?:\s*=\s*"[^"]*")?\]`)
)

// countMatchingFiles counts regular files under root whose base name matches
// one of nameGlobs and whose contents satisfy match, honoring .rebarrc
// source_exclude_dirs (plus .git and .claude).
func countMatchingFiles(root string, nameGlobs []string, match func([]byte) bool) int {
	excludeDirs := append(sourcescan.ScopeFor(root).ExcludeDirs, ".venv", "venv")
	walkRoot := root
	if real, err := filepath.EvalSymlinks(root); err == nil {
		walkRoot = real
	}
	count := 0
	_ = filepath.WalkDir(walkRoot, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if d != nil && d.IsDir() && p != walkRoot {
				return fs.SkipDir
			}
			return nil
		}
		if p == walkRoot {
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		rel, _ := filepath.Rel(walkRoot, p)
		if d.IsDir() {
			if sourcescan.MatchesExcludedDir(excludeDirs, rel) {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() || !matchesAnyGlob(nameGlobs, d.Name()) {
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return nil
		}
		if match(data) {
			count++
		}
		return nil
	})
	return count
}

func matchesAnyGlob(globs []string, name string) bool {
	for _, g := range globs {
		if sourcescan.Match(g, name) {
			return true
		}
	}
	return false
}

func countContractHeaders(root string) int {
	return countMatchingFiles(root, auditHeaderGlobs, func(data []byte) bool {
		return bytes.Contains(data, []byte("CONTRACT:"))
	})
}

func countAgentRoles(root string) int {
	agentsDir := filepath.Join(root, "agents")
	entries, err := os.ReadDir(agentsDir)
	if err != nil {
		return 0
	}
	count := 0
	for _, e := range entries {
		if e.IsDir() {
			if _, err := os.Stat(filepath.Join(agentsDir, e.Name(), "AGENT.md")); err == nil {
				count++
			}
		}
	}
	return count
}

func countFileLines(root, rel string) int {
	data, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		return 0
	}
	return len(strings.Split(string(data), "\n"))
}

func countPattern(root, rel, pattern string) int {
	data, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		return 0
	}
	return strings.Count(string(data), pattern)
}

func extractDateFromFile(root, rel string) string {
	data, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		return ""
	}
	text := string(data)
	if d := extractDate(text, "last-synced:"); d != "" {
		return d
	}
	return extractDate(text, "freshness:")
}

func countSkippedTests(root string) int {
	return countMatchingFiles(root, auditTestGlobs, skippedTestRE.Match)
}

func scoreChecks(checks []checkResult) int {
	if len(checks) == 0 {
		return 0
	}
	passed := 0
	for _, c := range checks {
		if c.Pass {
			passed++
		}
	}
	return passed * 10 / len(checks)
}

// --- Output ---

func printAuditReport(root string, score float64, results []auditResult) {
	name := filepath.Base(root)

	fmt.Println()
	fmt.Printf("  REBAR Compliance: %s — %.1f/10\n", name, score)
	fmt.Printf("  %s\n", scoreBar(score))
	fmt.Println()

	for _, r := range results {
		status := "PASS"
		if r.Score < 5 {
			status = "FAIL"
		} else if r.Score < 8 {
			status = "PARTIAL"
		}
		fmt.Printf("  %-25s %d/10  %s\n", r.Section, r.Score, status)
		for _, c := range r.Checks {
			mark := "  ✓"
			if !c.Pass {
				mark = "  ✗"
			}
			fmt.Printf("    %s %s\n", mark, c.Name)
		}
		fmt.Println()
	}
}

func scoreBar(score float64) string {
	filled := int(score)
	empty := 10 - filled
	if filled < 0 {
		filled = 0
	}
	if empty < 0 {
		empty = 0
	}
	return "[" + strings.Repeat("█", filled) + strings.Repeat("░", empty) + "]"
}

// --- Auto-Fix ---

func applyFixes(root string) int {
	fixed := 0

	// .rebarrc
	rcPath := filepath.Join(root, ".rebarrc")
	if _, err := os.Stat(rcPath); os.IsNotExist(err) {
		os.WriteFile(rcPath, []byte("# REBAR Configuration\ntier = 1\n"), 0644)
		fmt.Println("  ✓ Created .rebarrc (tier 1)")
		fixed++
	}

	// .rebar-version
	versionPath := filepath.Join(root, ".rebar-version")
	if _, err := os.Stat(versionPath); os.IsNotExist(err) {
		os.WriteFile(versionPath, []byte(badgeVersion()+"\n"), 0644)
		fmt.Println("  ✓ Created .rebar-version")
		fixed++
	}

	// Pre-commit hook
	hookPath := filepath.Join(root, ".git", "hooks", "pre-commit")
	scriptPath := filepath.Join(root, "scripts", "pre-commit.sh")
	if _, err := os.Stat(hookPath); os.IsNotExist(err) {
		if _, err := os.Stat(scriptPath); err == nil {
			os.Symlink("../../scripts/pre-commit.sh", hookPath)
			fmt.Println("  ✓ Installed pre-commit hook")
			fixed++
		}
	}

	// contracts directory (architecture/ unless .rebarrc contracts_dir says otherwise)
	contractsDir := config.ContractsDirFor(root)
	archDir := filepath.Join(root, contractsDir)
	if _, err := os.Stat(archDir); os.IsNotExist(err) {
		os.MkdirAll(archDir, 0755)
		writeContractTemplate(archDir)
		fmt.Printf("  ✓ Created %s/ with contract template\n", contractsDir)
		fixed++
	}

	return fixed
}

// auditTier is the tier column of `rebar audit --all` for the repo at path:
// the .rebarrc tier ("none" without one), plus the checks force-enabled by
// checks_enable, e.g. "1 +check-ground-truth".
func auditTier(path string) string {
	tier := config.RCValue(path, "tier")
	if tier == "" {
		tier = config.RCValue(path, "rebar_tier")
	}
	if tier == "" {
		return "none"
	}
	// Each repo's own setting; REBAR_CHECKS_ENABLE would apply to all of them.
	for _, name := range strings.Fields(config.RCValue(path, "checks_enable")) {
		tier += " +" + strings.TrimSuffix(name, ".sh")
	}
	return tier
}
