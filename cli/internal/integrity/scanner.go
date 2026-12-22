package integrity

import (
	"bufio"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/willackerly/rebar/cli/internal/config"
	"github.com/willackerly/rebar/cli/internal/contracts"
)

// DefaultRoleForCategory returns the expected role for a file category.
func DefaultRoleForCategory(category string) string {
	switch category {
	case CategoryEnforcement:
		return "steward"
	case CategoryContracts:
		return "architect"
	case CategoryTests:
		return "tester"
	default:
		return "developer"
	}
}

// ScanProtectedFiles discovers all protected files in the repo, grouped by category.
// Returns relative paths (relative to repoRoot).
//
// It only gathers candidates from the disk (scripts/*.sh, the files of the
// contracts dir, the files under the test dirs); ClassifyPath decides
// whether and how each is protected, so the scan, `rebar sync` (which
// classifies the paths of git trees) and the manifest parser can never
// disagree.
func ScanProtectedFiles(repoRoot string) (map[string][]string, error) {
	result := map[string][]string{
		CategoryEnforcement: {},
		CategoryContracts:   {},
		CategoryTests:       {},
	}
	seen := map[string]bool{}
	consider := func(full string) {
		rel, err := filepath.Rel(repoRoot, full)
		if err != nil || seen[rel] {
			return
		}
		seen[rel] = true
		if cat, ok := ClassifyPath(repoRoot, rel); ok {
			result[cat] = append(result[cat], rel)
		}
	}

	// scripts/*.sh
	scripts, err := filepath.Glob(filepath.Join(repoRoot, "scripts", "*.sh"))
	if err != nil {
		return nil, err
	}
	for _, s := range scripts {
		if info, err := os.Stat(s); err == nil && !info.IsDir() {
			consider(s)
		}
	}

	// The files directly in the contracts dir.
	archDir := filepath.Join(repoRoot, config.ContractsDirFor(repoRoot))
	if entries, err := os.ReadDir(archDir); err == nil {
		for _, e := range entries {
			full := filepath.Join(archDir, e.Name())
			if info, err := os.Stat(full); err == nil && !info.IsDir() {
				consider(full)
			}
		}
	}

	// Every file under the test dirs, except in skipped dirs and in nested
	// git repositories (submodules: their files belong to another repo).
	for dir := range testDirs {
		base := filepath.Join(repoRoot, dir)
		if _, err := os.Stat(base); os.IsNotExist(err) {
			continue
		}
		filepath.Walk(base, func(path string, info os.FileInfo, err error) error {
			if err != nil {
				return nil
			}
			if info.IsDir() {
				if skippedDirs[info.Name()] {
					return filepath.SkipDir
				}
				if _, err := os.Lstat(filepath.Join(path, ".git")); err == nil {
					return filepath.SkipDir
				}
				return nil
			}
			consider(path)
			return nil
		})
	}
	for _, paths := range result {
		sort.Strings(paths)
	}
	return result, nil
}

// isContract reports whether base, in the contracts dir, is a contract:
// it has the contract prefix, and is not a template, a companion or the
// derived registry.
func isContract(repoRoot, rel, base string) bool {
	prefix := config.ContractPrefixFor(repoRoot)
	if !contracts.MatchName(base, prefix) || IsDerived(repoRoot, rel) || contracts.IsCompanion(base) {
		return false
	}
	switch base {
	case "CONTRACT-TEMPLATE.md", "CONTRACT-REGISTRY.template.md", "CONTRACT-SEAM-TEMPLATE.md":
		return false
	}
	if prefix != "" && (base == prefix+"TEMPLATE.md" || base == prefix+"REGISTRY.template.md" || base == prefix+"SEAM-TEMPLATE.md") {
		return false
	}
	return true
}

func isTestFile(name string) bool {
	// Compiled Python (tests/__pycache__/test_x.cpython-311-pytest-9.2.0.pyc)
	// matched test_* and was reported as an untracked protected file.
	if strings.HasSuffix(name, ".pyc") || strings.HasSuffix(name, ".pyo") {
		return false
	}
	// *.test.ts, *.test.js, *.test.tsx, *.spec.ts, etc.
	if strings.Contains(name, ".test.") || strings.Contains(name, ".spec.") {
		return true
	}
	// *_test.go
	if strings.HasSuffix(name, "_test.go") {
		return true
	}
	// *_test.py
	if strings.HasSuffix(name, "_test.py") || strings.HasPrefix(name, "test_") {
		return true
	}
	return false
}

// Patterns that count as assertions in test files.
var assertionPatterns = regexp.MustCompile(
	`(?i)\b(assert|expect|should|it\s*\(|test\s*\(|describe\s*\(|check\s*\()\b`,
)

// CountAssertions counts assertion-like patterns in a test file.
// This is a heuristic — it counts lines containing assertion keywords.
func CountAssertions(path string) (int, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()

	count := 0
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := scanner.Text()
		// Skip comments
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "//") || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "*") {
			continue
		}
		if assertionPatterns.MatchString(line) {
			count++
		}
	}
	return count, scanner.Err()
}

// testDirs are the top-level directories searched for test files.
var testDirs = map[string]bool{"tests": true, "test": true, "src": true, "internal": true, "cmd": true, "client": true, "packages": true, "lib": true, "app": true}

// skippedDirs are directory names the test search never enters.
var skippedDirs = map[string]bool{"node_modules": true, "vendor": true, "dist": true, ".git": true, "__pycache__": true}

// ClassifyPath applies ScanProtectedFiles' rules to one repo-relative,
// slash-separated path without touching the disk: the category of the
// protected file it names, or ok=false. `rebar sync` classifies the paths of
// the merged tree with it, so a file that is only in the work tree (not
// added to git) never takes part in a merge decision.
func ClassifyPath(repoRoot, rel string) (category string, ok bool) {
	rel = filepath.ToSlash(rel)
	dir, base := path.Split(rel)
	dir = strings.TrimSuffix(dir, "/")
	if dir == "scripts" && strings.HasSuffix(base, ".sh") {
		return CategoryEnforcement, true
	}
	contractsDir := strings.TrimSuffix(filepath.ToSlash(config.ContractsDirFor(repoRoot)), "/")
	if dir == contractsDir && isContract(repoRoot, rel, base) {
		// A contract is a contract even when its name also looks like a
		// test (CONTRACT-openapi.spec.md): one category per path.
		return CategoryContracts, true
	}
	// Anything else in the contracts dir falls through to the test rules
	// (a contracts dir under src/ can hold test files).
	parts := strings.Split(rel, "/")
	if len(parts) < 2 || !testDirs[parts[0]] {
		return "", false
	}
	for _, p := range parts[1 : len(parts)-1] {
		if skippedDirs[p] {
			return "", false
		}
	}
	if isTestFile(base) {
		return CategoryTests, true
	}
	return "", false
}
