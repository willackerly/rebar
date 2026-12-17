package integrity

import (
	"fmt"
	"path/filepath"
	"sort"
)

// RatchetResult reports whether a ratchet was violated.
type RatchetResult struct {
	Name     string
	Min      int
	Current  int
	Violated bool
}

// ComputeRatchets scans the repo and computes current ratchet values.
func ComputeRatchets(repoRoot string) (map[string]int, error) {
	files, err := ScanProtectedFiles(repoRoot)
	if err != nil {
		return nil, fmt.Errorf("scanning files for ratchets: %w", err)
	}

	totalAssertions := 0
	for _, testFile := range files[CategoryTests] {
		count, err := CountAssertions(filepath.Join(repoRoot, testFile))
		if err != nil {
			continue // skip unreadable files
		}
		totalAssertions += count
	}

	return map[string]int{
		"total_assertions": totalAssertions,
		"contract_count":   len(files[CategoryContracts]),
		"test_file_count":  len(files[CategoryTests]),
	}, nil
}

// DerivedFloors computes ratchet floors from the manifest's per-file entries:
// the sum of recorded assertion counts, and the number of tracked contracts and
// test files. Deriving floors (instead of storing a raised minimum) keeps
// commits from rewriting a shared aggregate line that every branch touches.
//
// Entries in stale (see StalePaths: the file is neither on disk nor in HEAD)
// are left out. They record files that are already gone from the project, so
// counting them raises the floor above anything the repo can reach: after a
// contract rename the next commit failed with "contract_count is 3, minimum
// is 4", one per stale entry. A deletion still in progress (the file is in
// HEAD) keeps its entry in the floor, so the commit that deletes a contract or
// a test is judged by the ratchet as before.
func DerivedFloors(manifest *Manifest, stale map[string]bool) map[string]int {
	totalAssertions, contracts, tests := 0, 0, 0
	for path, entry := range manifest.Checksums[CategoryTests] {
		if stale[path] {
			continue
		}
		tests++
		if entry.AssertCount != nil {
			totalAssertions += *entry.AssertCount
		}
	}
	for path := range manifest.Checksums[CategoryContracts] {
		if !stale[path] {
			contracts++
		}
	}
	return map[string]int{
		"total_assertions": totalAssertions,
		"contract_count":   contracts,
		"test_file_count":  tests,
	}
}

// CheckRatchets compares computed values against the manifest's floors,
// leaving out the stale entries (nil: none).
// A floor is the larger of the derived floor and any legacy stored minimum.
// Returns results sorted by name, with Violated=true if current < floor.
func CheckRatchets(manifest *Manifest, computed map[string]int, stale map[string]bool) []RatchetResult {
	floors := DerivedFloors(manifest, stale)
	for name, r := range manifest.Ratchets {
		if r.Min > floors[name] {
			floors[name] = r.Min
		}
	}

	names := make([]string, 0, len(floors))
	for name := range floors {
		names = append(names, name)
	}
	sort.Strings(names)

	var results []RatchetResult
	for _, name := range names {
		current := computed[name]
		results = append(results, RatchetResult{
			Name:     name,
			Min:      floors[name],
			Current:  current,
			Violated: current < floors[name],
		})
	}
	return results
}
