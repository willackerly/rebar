package cmd

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"github.com/willackerly/rebar/cli/internal/checks"
	"github.com/willackerly/rebar/cli/internal/config"
	"github.com/willackerly/rebar/cli/internal/gitx"
	"github.com/willackerly/rebar/cli/internal/integrity"
)

var syncRebase bool
var syncMessage string

var syncCmd = &cobra.Command{
	Use:   "sync <target>",
	Short: "Merge (or rebase onto) a branch and settle the integrity manifest",
	Long: `Brings <target> into the current branch and settles what rebar derives or
signs, so the result verifies:

  rebar sync main             git merge main, then commit the merge with rebar commit
  rebar sync main --rebase    replay this branch's commits onto main, one by one

For every protected file, sync keeps the manifest entry whose sha256 matches
the merged file. A file both sides changed and git merged cleanly, where each
side had signed its own version, is re-signed (rebar commit). Anything else
whose entry does not match is listed as needing a human and is NOT signed:
a change made on either side without rebar commit, a content conflict, a
protected file added without an entry. Then sync stops: in merge mode the
merge is left in progress for you to review (finish with rebar commit, or git
merge --abort); in rebase mode the branch is left unchanged.

The contract registry is regenerated from the merged contracts (and staged
when registry_committed = true).

Needs a clean work tree: every byte sync signs comes from a commit.`,
	Args: cobra.ExactArgs(1),
	RunE: runSync,
}

func init() {
	syncCmd.Flags().BoolVar(&syncRebase, "rebase", false, "replay this branch onto <target> instead of merging it")
	syncCmd.Flags().StringVarP(&syncMessage, "message", "m", "", "merge commit message (default: Merge <target>)")
	syncCmd.GroupID = "daily"
	rootCmd.AddCommand(syncCmd)
}

func git(root string, args ...string) (string, int) {
	var errb strings.Builder
	out, code := gitx.Run(root, &errb, args...)
	return out + errb.String(), code
}

func runSync(cmd *cobra.Command, args []string) error {
	root := cfg.RepoRoot
	target := args[0]
	if out, _ := git(root, "status", "--porcelain", "--untracked-files=no"); strings.TrimSpace(out) != "" {
		return fmt.Errorf("the work tree has uncommitted changes; commit (rebar commit) or stash them first:\n%s", out)
	}
	for _, f := range []string{"MERGE_HEAD", "CHERRY_PICK_HEAD", "REBASE_HEAD", "rebase-merge", "rebase-apply"} {
		if p := gitx.Subst(root, "rev-parse", "--git-path", f); p != "" {
			if !filepath.IsAbs(p) {
				p = filepath.Join(root, p)
			}
			if _, err := os.Stat(p); err == nil {
				return fmt.Errorf("a merge, rebase or cherry-pick is in progress (%s): finish or abort it first", f)
			}
		}
	}
	targetRev := gitx.Subst(root, "rev-parse", "--verify", "--quiet", target+"^{commit}")
	if targetRev == "" {
		return fmt.Errorf("%s is not a commit", target)
	}
	if syncRebase {
		return syncByRebase(root, target, targetRev)
	}
	return syncByMerge(root, target, targetRev)
}

// side builds the SyncSide of commit rev.
func side(root, rev string) integrity.SyncSide {
	s := integrity.SyncSide{FileSHA: func(p string) (string, bool) {
		c := exec.Command("git", "-C", root, "cat-file", "blob", rev+":"+p)
		data, err := c.Output()
		if err != nil {
			return "", false
		}
		h := sha256.Sum256(data)
		return hex.EncodeToString(h[:]), true
	}}
	c := exec.Command("git", "-C", root, "cat-file", "blob", rev+":.rebar/integrity.json")
	if data, err := c.Output(); err == nil {
		if m, err := integrity.ParseManifest(data); err == nil {
			s.Manifest = m
		}
	}
	return s
}

// conflictedPaths lists the unmerged paths.
func conflictedPaths(root string) map[string]bool {
	out, _ := gitx.Run(root, nil, "diff", "--name-only", "--diff-filter=U", "-z")
	set := map[string]bool{}
	for _, p := range splitNul(out) {
		set[p] = true
	}
	return set
}

const manifestRel = ".rebar/integrity.json"

// settle resolves the manifest and the registry in the merged work tree,
// stages them, and returns the resolution and the other conflicted paths.
func settle(root, baseRev, oursRev, theirsRev string) (*integrity.SyncResolution, []string, error) {
	conflicted := conflictedPaths(root)
	registry := filepath.ToSlash(filepath.Join(config.ContractsDirFor(root), "CONTRACT-REGISTRY.md"))

	// The registry is derived: regenerate it from the merged contracts.
	if c, ok := checks.Lookup("compute-registry"); ok {
		if _, err := os.Stat(filepath.Join(root, config.ContractsDirFor(root))); err == nil {
			var sink strings.Builder
			c.Run(&checks.Context{Root: root, Dir: root, Stdout: &sink, Stderr: &sink}, nil)
			if out, _ := gitx.Run(root, nil, "ls-files", "--", registry); strings.TrimSpace(out) != "" {
				git(root, "add", "--", registry)
				delete(conflicted, registry)
			}
		}
	}

	base := integrity.SyncSide{FileSHA: func(string) (string, bool) { return "", false }}
	if baseRev != "" {
		base = side(root, baseRev)
	}
	res, err := integrity.ResolveSync(root, base, side(root, oursRev), side(root, theirsRev), conflicted)
	if err != nil {
		return nil, nil, err
	}
	if err := res.Manifest.Save(filepath.Join(root, ".rebar")); err != nil {
		return nil, nil, err
	}
	if out, code := git(root, "add", "--", manifestRel); code != 0 {
		return nil, nil, fmt.Errorf("staging the manifest: %s", out)
	}
	delete(conflicted, manifestRel)

	protected := map[string]bool{}
	for _, p := range res.Human {
		protected[p.Path] = true
	}
	var other []string
	for p := range conflicted {
		if !protected[p] {
			other = append(other, p)
		}
	}
	return res, uniqueSorted(other), nil
}

func reportProblems(res *integrity.SyncResolution, other []string, where string) {
	if len(res.Human) > 0 {
		fmt.Printf("\nProtected files that need a human%s (not signed):\n", where)
		for _, p := range res.Human {
			fmt.Printf("  ✗ %s — %s\n", p.Path, p.Reason)
		}
	}
	if len(other) > 0 {
		fmt.Printf("\nOther files with conflicts%s:\n", where)
		for _, p := range other {
			fmt.Printf("  ✗ %s\n", p)
		}
	}
}

func syncByMerge(root, target, targetRev string) error {
	baseRev := gitx.Subst(root, "merge-base", "HEAD", targetRev)
	oursRev := gitx.Subst(root, "rev-parse", "HEAD")
	if baseRev == targetRev {
		fmt.Printf("Already up to date with %s.\n", target)
		return nil
	}
	out, _ := git(root, "merge", "--no-commit", "--no-ff", targetRev)
	fmt.Print(out)
	res, other, err := settle(root, baseRev, oursRev, targetRev)
	if err != nil {
		return err
	}
	if len(res.Human) > 0 || len(other) > 0 {
		reportProblems(res, other, "")
		fmt.Println("\nThe merge is left in progress; the manifest keeps the entries it could match.")
		fmt.Println("Review the files above. To finish: fix them, `git add` them, then")
		fmt.Printf("  rebar commit -m %q\n", mergeMessage(target))
		fmt.Println("which signs what you staged. Or give up: git merge --abort")
		return fmt.Errorf("sync stopped: %d protected file(s) need a human, %d other conflict(s)", len(res.Human), len(other))
	}
	if len(res.Resign) > 0 {
		fmt.Println("\nRe-signing (both sides signed their version; git merged them cleanly):")
		for _, p := range res.Resign {
			fmt.Printf("  %s\n", p)
		}
	}
	commitMessage = mergeMessage(target)
	if err := runCommit(nil, nil); err != nil {
		return fmt.Errorf("committing the merge: %w (the merge is left in progress)", err)
	}
	return reportVerify(root)
}

func mergeMessage(target string) string {
	if syncMessage != "" {
		return syncMessage
	}
	return "Merge " + target
}

func syncByRebase(root, target, targetRev string) error {
	branch := gitx.Subst(root, "symbolic-ref", "--short", "-q", "HEAD")
	if branch == "" {
		return fmt.Errorf("rebar sync --rebase needs a branch checked out (HEAD is detached)")
	}
	origHead := gitx.Subst(root, "rev-parse", "HEAD")
	if merges := gitx.Subst(root, "rev-list", "--merges", targetRev+"..HEAD"); merges != "" {
		return fmt.Errorf("%s has merge commits since %s; rebar sync --rebase replays linear history only: use rebar sync %s (merge)", branch, target, target)
	}
	var commits []string
	for _, c := range strings.Fields(gitx.Subst(root, "rev-list", "--reverse", targetRev+"..HEAD")) {
		commits = append(commits, c)
	}
	if len(commits) == 0 {
		if out, code := git(root, "merge", "--ff-only", "-q", targetRev); code != 0 {
			return fmt.Errorf("fast-forwarding to %s: %s", target, out)
		}
		fmt.Printf("%s has no commits of its own; fast-forwarded to %s.\n", branch, target)
		return reportVerify(root)
	}

	// Replay in a temporary worktree: the branch and this work tree stay
	// untouched until every commit has replayed and verified its entries.
	tmp, err := os.MkdirTemp("", "rebar-sync-")
	if err != nil {
		return err
	}
	os.Remove(tmp) // git worktree add creates it
	if out, code := git(root, "worktree", "add", "-q", "--detach", tmp, targetRev); code != 0 {
		return fmt.Errorf("creating a worktree to replay in: %s", out)
	}
	defer git(root, "worktree", "remove", "--force", tmp)

	resign := map[string]bool{}
	for i, c := range commits {
		short := gitx.Subst(root, "rev-parse", "--short", c)
		subject := gitx.Subst(root, "log", "-1", "--format=%s", c)
		git(tmp, "cherry-pick", "--no-commit", c)
		head := gitx.Subst(tmp, "rev-parse", "HEAD")
		res, other, err := settle(tmp, c+"^", head, c)
		if err != nil {
			git(tmp, "cherry-pick", "--quit")
			return err
		}
		if len(res.Human) > 0 || len(other) > 0 {
			git(tmp, "cherry-pick", "--quit")
			reportProblems(res, other, fmt.Sprintf(" replaying %s %q (%d/%d)", short, subject, i+1, len(commits)))
			fmt.Printf("\n%s is unchanged. Fix the files above on %s, or rebase by hand (git rebase),\n", branch, branch)
			fmt.Println("then run rebar verify and sign what you reviewed with rebar commit.")
			return fmt.Errorf("sync stopped: %d protected file(s) need a human, %d other conflict(s)", len(res.Human), len(other))
		}
		for _, p := range res.Resign {
			resign[p] = true
		}
		git(tmp, "cherry-pick", "--quit")
		if _, code := gitx.Run(tmp, nil, "diff", "--cached", "--quiet"); code == 0 {
			fmt.Printf("  skipped %s %s (already in %s)\n", short, subject, target)
			continue
		}
		if out, code := git(tmp, "commit", "-q", "--no-edit", "-C", c); code != 0 {
			return fmt.Errorf("committing %s while replaying: %s (%s unchanged)", short, out, branch)
		}
		fmt.Printf("  replayed %s %s\n", short, subject)
	}
	newHead := gitx.Subst(tmp, "rev-parse", "HEAD")
	if out, code := git(root, "checkout", "-q", "-B", branch, newHead); code != 0 {
		return fmt.Errorf("moving %s to the replayed commits: %s", branch, out)
	}
	git(root, "update-ref", "ORIG_HEAD", origHead)
	fmt.Printf("%s now replays %d commit(s) on %s (previous tip: ORIG_HEAD %s).\n", branch, len(commits), target, origHead[:7])

	// Re-sign, through rebar commit, the files whose merged content each side
	// had signed and whose entry still does not match.
	var refresh []string
	for p := range resign {
		if !integrity.MatchesHead(root, p) {
			continue
		}
		if e := entryFor(root, p); e == nil || !fileMatches(root, p, e.SHA256) {
			refresh = append(refresh, p)
		}
	}
	if len(refresh) > 0 {
		refresh = uniqueSorted(refresh)
		fmt.Println("\nRe-signing (both sides signed their version; git merged them cleanly):")
		for _, p := range refresh {
			fmt.Printf("  %s\n", p)
		}
		commitMessage = "chore(rebar): re-sign merged entries after sync onto " + target
		if err := runCommit(nil, refresh); err != nil {
			return err
		}
	}
	return reportVerify(root)
}

func entryFor(root, p string) *integrity.FileEntry {
	m, err := integrity.LoadManifest(filepath.Join(root, ".rebar"))
	if err != nil {
		return nil
	}
	for _, files := range m.Checksums {
		if e, ok := files[p]; ok {
			return &e
		}
	}
	return nil
}

func fileMatches(root, p, sha string) bool {
	h, err := integrity.HashFile(filepath.Join(root, p))
	return err == nil && h == sha
}

// reportVerify prints the verify verdict after a sync.
func reportVerify(root string) error {
	m, err := integrity.LoadManifest(filepath.Join(root, ".rebar"))
	if err != nil {
		return err
	}
	salt, _ := integrity.LoadSalt(filepath.Join(root, ".rebar"))
	r, err := integrity.Verify(root, m, salt)
	if err != nil {
		return err
	}
	if r.Clean && len(r.Untracked) == 0 {
		fmt.Println("\nIntegrity verified ✓")
		return nil
	}
	fmt.Print(integrity.FormatResult(r))
	return nil
}
