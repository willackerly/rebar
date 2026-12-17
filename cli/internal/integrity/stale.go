package integrity

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/willackerly/rebar/cli/internal/gitx"
)

// StalePaths returns the manifest entries whose file is gone from the
// project: not on disk and not in HEAD. They are left behind when a protected
// file is deleted or renamed by a commit `rebar commit` did not make (a merge,
// a rebase whose integrity.json conflict was resolved by taking one side, a
// squash merge on the forge), so nothing ever pruned their entry.
//
// An entry whose file is missing from disk but still in HEAD is not stale: it
// is a deletion in progress (staged or not), and the commit that makes it is
// what the ratchets judge. Outside a git repository, or before the first
// commit, every entry missing from disk is stale.
func StalePaths(repoRoot string, m *Manifest) map[string]bool {
	stale := map[string]bool{}
	var head map[string]bool
	for _, files := range m.Checksums {
		for path := range files {
			if _, err := os.Lstat(filepath.Join(repoRoot, path)); err == nil {
				continue
			}
			if head == nil {
				head = headPaths(repoRoot)
			}
			if !head[path] {
				stale[path] = true
			}
		}
	}
	return stale
}

// headPaths is the set of files in HEAD's tree, or an empty set when there is
// no HEAD (no git, not a repository, or no commit yet).
func headPaths(repoRoot string) map[string]bool {
	set := map[string]bool{}
	out, code := gitx.Run(repoRoot, nil, "ls-tree", "-r", "-z", "--name-only", "--full-tree", "HEAD")
	if code != 0 {
		return set
	}
	for _, p := range strings.Split(out, "\x00") {
		if p != "" {
			set[p] = true
		}
	}
	return set
}
