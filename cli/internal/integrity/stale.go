package integrity

import (
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/willackerly/rebar/cli/internal/config"
	"github.com/willackerly/rebar/cli/internal/contracts"
	"github.com/willackerly/rebar/cli/internal/gitx"
)

// Stale describes the manifest entries whose file is gone from the project:
// not on disk and not in HEAD. They are left behind when a protected file is
// deleted or renamed by a commit `rebar commit` did not make (a merge, a
// rebase whose integrity.json conflict was resolved by taking one side, a
// squash merge on the forge), so nothing ever pruned their entry.
//
// An entry whose file is missing from disk but still in HEAD is not stale: it
// is a deletion in progress (staged or not), and the commit that makes it is
// what the ratchets judge.
type Stale struct {
	// Paths are the stale entries.
	Paths map[string]bool
	// Superseded is the subset of Paths whose file has a successor on disk,
	// so the entry no longer stands for a file the project lost:
	//   - a contract: a contract file with the same contract ID (the file
	//     name without its version) or with identical content is on disk
	//     (a version bump, a rename, a move);
	//   - a test: a test file with identical content is on disk (a move or
	//     rename);
	//   - an enforcement script: always, as no ratchet counts scripts.
	// Superseded entries are left out of the ratchet floors, and pruning them
	// changes no floor.
	Superseded map[string]bool
	// HeadKnown is false outside a git repository or before the first
	// commit: there is no HEAD to tell a committed deletion from an
	// uncommitted one, so no entry is called stale.
	HeadKnown bool
}

// FloorHolding returns the stale entries that are not superseded, sorted:
// contracts and tests deleted outright outside rebar commit. They keep
// counting toward the ratchet floors, so the deletion is judged by the
// ratchets as a deletion through rebar commit is; pruning them lowers a floor
// and takes --allow-floor-drop.
func (s Stale) FloorHolding() []string {
	var out []string
	for p := range s.Paths {
		if !s.Superseded[p] {
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}

// StalePaths returns the stale entries of m (see Stale).
func StalePaths(repoRoot string, m *Manifest) map[string]bool {
	return FindStale(repoRoot, m).Paths
}

// FindStale finds the stale entries of m and which of them are superseded.
func FindStale(repoRoot string, m *Manifest) Stale {
	s := Stale{Paths: map[string]bool{}, Superseded: map[string]bool{}}
	var missing []string
	for _, files := range m.Checksums {
		for p := range files {
			if _, err := os.Lstat(filepath.Join(repoRoot, p)); err != nil {
				missing = append(missing, p)
			}
		}
	}
	if len(missing) == 0 {
		s.HeadKnown = true // nothing to compare; spare the git call
		return s
	}
	head, ok := headPaths(repoRoot)
	s.HeadKnown = ok
	if !ok {
		return s
	}
	for _, p := range missing {
		if !head[p] {
			s.Paths[p] = true
		}
	}
	if len(s.Paths) == 0 {
		return s
	}

	onDisk, err := ScanProtectedFiles(repoRoot)
	if err != nil {
		return s
	}
	prefix := config.ContractPrefixFor(repoRoot)
	contractIDs := map[string]bool{}
	for _, p := range onDisk[CategoryContracts] {
		contractIDs[contractID(p, prefix)] = true
	}
	hashes := map[string]map[string]bool{} // category → sha256 set, built on demand
	hashesOf := func(cat string) map[string]bool {
		if h, ok := hashes[cat]; ok {
			return h
		}
		set := map[string]bool{}
		for _, p := range onDisk[cat] {
			if h, err := HashFile(filepath.Join(repoRoot, p)); err == nil {
				set[h] = true
			}
		}
		hashes[cat] = set
		return set
	}
	for cat, files := range m.Checksums {
		for p, entry := range files {
			if !s.Paths[p] {
				continue
			}
			switch cat {
			case CategoryContracts:
				if contractIDs[contractID(p, prefix)] || hashesOf(cat)[entry.SHA256] {
					s.Superseded[p] = true
				}
			case CategoryTests:
				if hashesOf(cat)[entry.SHA256] {
					s.Superseded[p] = true
				}
			default:
				s.Superseded[p] = true
			}
		}
	}
	return s
}

// contractID is the contract ID of a contract file path:
// architecture/CONTRACT-FOO.1.2.md → FOO.
func contractID(p, prefix string) string {
	id, _, _ := contracts.ParseNameWithPrefix(path.Base(filepath.ToSlash(p)), prefix)
	return id
}

// headPaths is the set of files in HEAD's tree; ok is false when there is no
// HEAD (no git, not a repository, or no commit yet).
func headPaths(repoRoot string) (set map[string]bool, ok bool) {
	set = map[string]bool{}
	out, code := gitx.Run(repoRoot, nil, "ls-tree", "-r", "-z", "--name-only", "--full-tree", "HEAD")
	if code != 0 {
		return set, false
	}
	for _, p := range strings.Split(out, "\x00") {
		if p != "" {
			set[p] = true
		}
	}
	return set, true
}

// MatchesHead reports whether the working file at the repo-relative path p
// has the content HEAD records for it: what `git add` would store equals
// HEAD's blob. False when p is not in HEAD or git fails. Unlike `git diff`
// or `git add`, it does not trust the index, so an edit hidden by
// `git update-index --assume-unchanged` (or skip-worktree) still counts as a
// difference.
func MatchesHead(repoRoot, p string) bool {
	headBlob, code := gitx.Run(repoRoot, nil, "rev-parse", "--verify", "--quiet", "HEAD:"+p)
	if code != 0 {
		return false
	}
	work, code := gitx.Run(repoRoot, nil, "hash-object", "--path="+p, "--", p)
	if code != 0 {
		return false
	}
	return strings.TrimSpace(work) == strings.TrimSpace(headBlob)
}
