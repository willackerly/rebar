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
// Entries in exclude are left out: the superseded stale entries (see
// Stale.Superseded), whose file was renamed, moved or replaced by a new
// version outside rebar commit while its successor is on disk. Counting them
// raised the floor above anything the repo can reach: after a contract rename
// the next commit failed with "contract_count is 3, minimum is 4", one per
// stale entry. A stale entry with no successor still counts, so a contract or
// test deleted outright outside rebar commit keeps its floor until the
// deletion is recorded with --allow-floor-drop.
func DerivedFloors(manifest *Manifest, exclude map[string]bool) map[string]int {
	totalAssertions, contracts, tests := 0, 0, 0
	for path, entry := range manifest.Checksums[CategoryTests] {
		if exclude[path] {
			continue
		}
		tests++
		if entry.AssertCount != nil {
			totalAssertions += *entry.AssertCount
		}
	}
	for path := range manifest.Checksums[CategoryContracts] {
		if !exclude[path] {
			contracts++
		}
	}
	return map[string]int{
		"total_assertions": totalAssertions,
		"contract_count":   contracts,
		"test_file_count":  tests,
	}
}

// Floors are the floors the ratchets enforce: for each metric, the larger of
// the derived floor (entries in exclude left out) and any legacy stored
// minimum.
func Floors(manifest *Manifest, exclude map[string]bool) map[string]int {
	floors := DerivedFloors(manifest, exclude)
	for name, r := range manifest.Ratchets {
		if r.Min > floors[name] {
			floors[name] = r.Min
		}
	}
	return floors
}

// CheckRatchets compares computed values against the manifest's floors
// (see Floors), leaving out the entries in exclude (nil: none).
// Returns results sorted by name, with Violated=true if current < floor.
func CheckRatchets(manifest *Manifest, computed map[string]int, exclude map[string]bool) []RatchetResult {
	floors := Floors(manifest, exclude)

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
