package integrity

import (
	"bufio"
	"os"
	"path/filepath"
	"regexp"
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
func ScanProtectedFiles(repoRoot string) (map[string][]string, error) {
	result := map[string][]string{
		CategoryEnforcement: {},
		CategoryContracts:   {},
		CategoryTests:       {},
	}

	// Enforcement: scripts/*.sh
	scripts, err := filepath.Glob(filepath.Join(repoRoot, "scripts", "*.sh"))
	if err != nil {
		return nil, err
	}
	for _, s := range scripts {
		rel, _ := filepath.Rel(repoRoot, s)
		result[CategoryEnforcement] = append(result[CategoryEnforcement], rel)
	}

	// Contracts: <contracts_dir>/<contract_prefix>*.md (exclude templates and .impl.md)
	archDir := filepath.Join(repoRoot, config.ContractsDirFor(repoRoot))
	prefix := config.ContractPrefixFor(repoRoot)
	for _, base := range contracts.ListWithPrefix(archDir, prefix) {
		if base == "CONTRACT-TEMPLATE.md" || base == "CONTRACT-REGISTRY.template.md" || base == "CONTRACT-SEAM-TEMPLATE.md" {
			continue
		}
		if prefix != "" && (base == prefix+"TEMPLATE.md" || base == prefix+"REGISTRY.template.md" || base == prefix+"SEAM-TEMPLATE.md") {
			continue
		}
		if contracts.IsCompanion(base) || IsDerived(base) {
			continue
		}
		fullPath := filepath.Join(archDir, base)
		if info, err := os.Stat(fullPath); err != nil || info.IsDir() {
			continue
		}
		rel, _ := filepath.Rel(repoRoot, fullPath)
		result[CategoryContracts] = append(result[CategoryContracts], rel)
	}

	// Tests: find test files recursively
	// Patterns: *.test.*, *.spec.*, *_test.go
	testDirs := []string{"tests", "test", "src", "internal", "cmd", "client", "packages", "lib", "app"}
	seen := map[string]bool{}

	for _, dir := range testDirs {
		base := filepath.Join(repoRoot, dir)
		if _, err := os.Stat(base); os.IsNotExist(err) {
			continue
		}
		filepath.Walk(base, func(path string, info os.FileInfo, err error) error {
			if err != nil {
				return nil
			}
			if info.IsDir() {
				name := info.Name()
				if name == "node_modules" || name == "vendor" || name == "dist" || name == ".git" || name == "__pycache__" {
					return filepath.SkipDir
				}
				return nil
			}
			if isTestFile(info.Name()) {
				rel, _ := filepath.Rel(repoRoot, path)
				if !seen[rel] {
					seen[rel] = true
					result[CategoryTests] = append(result[CategoryTests], rel)
				}
			}
			return nil
		})
	}

	return result, nil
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
