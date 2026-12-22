package integrity

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
)

// VerifyResult holds the complete output of an integrity verification.
type VerifyResult struct {
	Files   []FileResult
	Missing []string // in manifest but not on disk
	Stale   []string // the subset of Missing that is not in HEAD either (deleted by an earlier commit)
	// FloorHolding is the subset of Stale with no successor on disk (see
	// Stale.FloorHolding): it still counts toward the ratchet floors, and
	// pruning it lowers them.
	FloorHolding []string
	// NoHead is set outside a git repository or before the first commit:
	// Missing entries cannot be told apart, and none is called stale.
	NoHead    bool
	Untracked []string // on disk but not in manifest; makes the result unclean
	Ratchets  []RatchetResult
	Clean     bool
}

// FileResult is the verification status of a single file.
type FileResult struct {
	Path      string
	Category  string
	HashMatch bool
	HMACMatch bool
	HMACCheck bool // whether HMAC was checked (false if no salt)
	OldHash   string
	NewHash   string
	OldAssert *int
	NewAssert *int
	Detail    string
	// MatchesHead is set for a modified file whose working copy has the
	// content committed in HEAD (see MatchesHead): the change is committed,
	// only its entry is out of date, and re-signing it records HEAD.
	MatchesHead bool
}

// Verify compares the manifest against the filesystem.
// If salt is nil, HMAC checks are skipped (Layer 1 only).
func Verify(repoRoot string, manifest *Manifest, salt []byte) (*VerifyResult, error) {
	result := &VerifyResult{Clean: true}

	// Scan current protected files on disk
	onDisk, err := ScanProtectedFiles(repoRoot)
	if err != nil {
		return nil, fmt.Errorf("scanning files: %w", err)
	}

	// Build lookup of what's on disk
	diskSet := map[string]string{} // path → category
	for cat, paths := range onDisk {
		for _, p := range paths {
			diskSet[p] = cat
		}
	}

	// Build lookup of what's in manifest
	manifestSet := map[string]string{} // path → category
	for cat, files := range manifest.Checksums {
		for path := range files {
			manifestSet[path] = cat
		}
	}

	st := FindStale(repoRoot, manifest)
	stale := st.Paths
	result.FloorHolding = st.FloorHolding()
	result.NoHead = !st.HeadKnown

	// Check each file in manifest
	for cat, files := range manifest.Checksums {
		for path, entry := range files {
			fullPath := filepath.Join(repoRoot, path)
			currentHash, err := HashFile(fullPath)
			if err != nil {
				result.Missing = append(result.Missing, path)
				if stale[path] {
					result.Stale = append(result.Stale, path)
				}
				result.Clean = false
				continue
			}

			fr := FileResult{
				Path:      path,
				Category:  cat,
				HashMatch: currentHash == entry.SHA256,
				OldHash:   entry.SHA256,
				NewHash:   currentHash,
				OldAssert: entry.AssertCount,
			}

			// Check assertion count for test files
			if cat == CategoryTests {
				count, err := CountAssertions(fullPath)
				if err == nil {
					fr.NewAssert = &count
				}
			}

			// Check role HMAC if salt available
			if salt != nil {
				fr.HMACCheck = true
				roleSalt := ComputeRoleSalt(salt, entry.Role)
				expectedHMAC := ComputeRoleHMAC(roleSalt, currentHash)
				fr.HMACMatch = expectedHMAC == entry.RoleHMAC
			}

			if !fr.HashMatch {
				if fr.HMACCheck && !fr.HMACMatch {
					fr.Detail = "MODIFIED outside rebar CLI"
				} else {
					fr.Detail = "MODIFIED (hash mismatch)"
				}
				result.Clean = false
				fr.MatchesHead = MatchesHead(repoRoot, path)
			}

			result.Files = append(result.Files, fr)
		}
	}

	// Check for untracked protected files (on disk but not in manifest).
	// They fail verification: a protected file that was never signed could
	// otherwise be edited freely.
	for path := range diskSet {
		if _, exists := manifestSet[path]; !exists {
			result.Untracked = append(result.Untracked, path)
			result.Clean = false
		}
	}

	sort.Strings(result.Missing)
	sort.Strings(result.Stale)
	sort.Strings(result.Untracked)
	sort.Slice(result.Files, func(i, j int) bool { return result.Files[i].Path < result.Files[j].Path })

	// Compute and check ratchets
	computed, err := ComputeRatchets(repoRoot)
	if err == nil {
		result.Ratchets = CheckRatchets(manifest, computed, st.Superseded)
		for _, r := range result.Ratchets {
			if r.Violated {
				result.Clean = false
			}
		}
	}

	return result, nil
}

// FormatResult produces human-readable verification output.
func FormatResult(r *VerifyResult) string {
	var b strings.Builder

	// Group files by category
	byCat := map[string][]FileResult{}
	for _, f := range r.Files {
		byCat[f.Category] = append(byCat[f.Category], f)
	}

	catNames := []string{CategoryEnforcement, CategoryContracts, CategoryTests}
	catLabels := map[string]string{
		CategoryEnforcement: "Enforcement scripts",
		CategoryContracts:   "Contracts",
		CategoryTests:       "Tests",
	}

	for _, cat := range catNames {
		files, ok := byCat[cat]
		if !ok || len(files) == 0 {
			continue
		}
		fmt.Fprintf(&b, "\n%s:\n", catLabels[cat])
		for _, f := range files {
			mark := "✓"
			detail := "hash OK"
			if !f.HashMatch {
				mark = "✗"
				detail = f.Detail
			}
			line := fmt.Sprintf("  %s %-45s %s", mark, filepath.Base(f.Path), detail)
			if f.NewAssert != nil && f.OldAssert != nil {
				line += fmt.Sprintf(", assertions: %d (was %d)", *f.NewAssert, *f.OldAssert)
				if *f.NewAssert < *f.OldAssert {
					line += " — RATCHET VIOLATION"
				}
			}
			fmt.Fprintln(&b, line)
		}
	}

	// Modified files: re-signing is offered only where it records what is
	// committed and passes the ratchets.
	var refresh, uncommitted, dropped []string
	for _, f := range r.Files {
		switch {
		case f.HashMatch:
		case f.NewAssert != nil && f.OldAssert != nil && *f.NewAssert < *f.OldAssert:
			dropped = append(dropped, f.Path)
		case f.MatchesHead:
			refresh = append(refresh, f.Path)
		default:
			uncommitted = append(uncommitted, f.Path)
		}
	}
	if len(refresh) > 0 {
		fmt.Fprintln(&b, "\n  Fix: the files above match HEAD; only their entries are out of date.")
		fmt.Fprintln(&b, "  Review how they changed (git log -p -- <path>). If the content is")
		fmt.Fprintln(&b, "  intended (e.g. it arrived by a merge or rebase), re-sign it:")
		fmt.Fprintf(&b, "    rebar commit -m \"chore(rebar): refresh integrity entries\" %s\n", pathArgs(refresh))
	}
	if len(uncommitted) > 0 {
		fmt.Fprintln(&b, "\n  Fix: these files have changes that are not committed:")
		for _, p := range uncommitted {
			fmt.Fprintf(&b, "    %s\n", p)
		}
		fmt.Fprintln(&b, "  Review them (git diff HEAD -- <path>) and commit them as a normal")
		fmt.Fprintln(&b, "  change with rebar commit, or discard them (git restore <path>).")
	}
	if len(dropped) > 0 {
		fmt.Fprintln(&b, "\n  Fix: these test files have fewer assertions than their entries record:")
		for _, p := range dropped {
			fmt.Fprintf(&b, "    %s\n", p)
		}
		fmt.Fprintln(&b, "  Re-signing them fails the total_assertions ratchet. Restore the")
		fmt.Fprintln(&b, "  assertions; or, if the drop is intended, commit it with")
		fmt.Fprintln(&b, "  `rebar commit --allow-floor-drop -m <message> <paths>`, which records")
		fmt.Fprintln(&b, "  a Ratchet-lowered: line for each floor it lowers.")
	}

	// Missing files
	if len(r.Missing) > 0 {
		stale := map[string]bool{}
		for _, p := range r.Stale {
			stale[p] = true
		}
		holding := map[string]bool{}
		for _, p := range r.FloorHolding {
			holding[p] = true
		}
		fmt.Fprintln(&b, "\nMissing (in manifest but not on disk):")
		for _, p := range r.Missing {
			note := "deleted, not committed"
			switch {
			case r.NoHead:
				note = "no git HEAD to compare against"
			case holding[p]:
				note = "deleted by an earlier commit; still counts toward the ratchet floors"
			case stale[p]:
				note = "deleted by an earlier commit"
			}
			fmt.Fprintf(&b, "  ✗ %s (%s)\n", p, note)
		}
		var harmless []string
		for _, p := range r.Stale {
			if !holding[p] {
				harmless = append(harmless, p)
			}
		}
		if len(harmless) > 0 {
			fmt.Fprintln(&b, "\n  Fix: drop the entries of files renamed, moved or superseded by an")
			fmt.Fprintln(&b, "  earlier commit (a successor is on disk, so no floor changes):")
			if len(r.FloorHolding) == 0 {
				fmt.Fprintln(&b, "    rebar commit --prune-missing -m \"chore(rebar): prune integrity entries of deleted files\"")
			} else {
				fmt.Fprintf(&b, "    rebar commit -m \"chore(rebar): prune integrity entries of deleted files\" %s\n", pathArgs(harmless))
			}
		}
		if len(r.FloorHolding) > 0 {
			fmt.Fprintln(&b, "\n  These contracts or tests were deleted outside rebar commit, so the")
			fmt.Fprintln(&b, "  ratchets never judged the deletion; their entries keep the floors")
			fmt.Fprintln(&b, "  where they were. Pruning them lowers contract_count, test_file_count")
			fmt.Fprintln(&b, "  or total_assertions.")
			fmt.Fprintln(&b, "  Fix: restore the files (git log --diff-filter=D -- <path> finds the")
			fmt.Fprintln(&b, "  commit; git checkout <commit>^ -- <path>). If the deletion is")
			fmt.Fprintln(&b, "  intended, record it; the commit gets a Ratchet-lowered: line per floor:")
			fmt.Fprintln(&b, "    rebar commit --prune-missing --allow-floor-drop -m \"chore(rebar): record deleted contracts/tests\"")
		}
		if r.NoHead {
			fmt.Fprintln(&b, "\n  Fix: restore the files. Without a git HEAD, rebar cannot tell whether")
			fmt.Fprintln(&b, "  their deletion was committed, so it suggests no prune.")
		} else if len(r.Missing) > len(r.Stale) {
			fmt.Fprintln(&b, "\n  Fix: commit the deletion with rebar commit (git rm <path> first), or git restore <path>.")
		}
	}

	// Untracked files
	if len(r.Untracked) > 0 {
		fmt.Fprintln(&b, "\nUntracked (on disk but not in manifest):")
		for _, p := range r.Untracked {
			fmt.Fprintf(&b, "  ? %s\n", p)
		}
		fmt.Fprintln(&b, "\n  Fix: add their entries (git add any that git does not track yet):")
		fmt.Fprintf(&b, "    rebar commit -m \"chore(rebar): track protected files\" %s\n", pathArgs(r.Untracked))
	}

	// Ratchets
	hasRatchets := false
	for _, r := range r.Ratchets {
		if r.Min > 0 || r.Current > 0 {
			hasRatchets = true
			break
		}
	}
	if hasRatchets {
		fmt.Fprintln(&b, "\nRatchets:")
		for _, r := range r.Ratchets {
			mark := "✓"
			extra := ""
			if r.Violated {
				mark = "✗"
				extra = "  VIOLATION"
			}
			fmt.Fprintf(&b, "  %s %s: %d (min %d)%s\n", mark, r.Name, r.Current, r.Min, extra)
		}
	}

	// Summary
	if r.Clean && len(r.Untracked) == 0 {
		fmt.Fprintln(&b, "\nRESULT: Integrity verified ✓")
	} else {
		violations := 0
		for _, f := range r.Files {
			if !f.HashMatch {
				violations++
			}
		}
		violations += len(r.Missing)
		for _, rr := range r.Ratchets {
			if rr.Violated {
				violations++
			}
		}
		if violations > 0 {
			fmt.Fprintf(&b, "\nRESULT: %d integrity violation(s) detected\n", violations)
		} else if len(r.Untracked) > 0 {
			fmt.Fprintf(&b, "\nRESULT: %d untracked protected file(s) — name them in rebar commit to track\n", len(r.Untracked))
		}
	}

	return b.String()
}

// pathArgs renders paths as command-line arguments for a fix hint, each
// single-quoted for a POSIX shell: all of them when few enough to paste, else
// a placeholder. A path with a control character (a newline, say) cannot be
// pasted reliably, so it gets the placeholder too.
func pathArgs(paths []string) string {
	if len(paths) > 20 {
		return "<paths listed above>"
	}
	quoted := make([]string, len(paths))
	for i, p := range paths {
		if strings.IndexFunc(p, isControl) >= 0 {
			return "<paths listed above>"
		}
		quoted[i] = "'" + strings.ReplaceAll(p, "'", `'\''`) + "'"
	}
	return strings.Join(quoted, " ")
}

func isControl(r rune) bool { return r < 0x20 || r == 0x7f }
