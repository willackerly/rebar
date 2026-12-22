package cmd

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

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

For every protected file of the merged tree, sync keeps the manifest entry
whose sha256 matches the merged file. A file both sides changed and git
merged cleanly, where each side had signed its own version, is re-signed
(rebar commit; the commit gets an Integrity-resigned: line for it). Anything
else whose entry does not match is listed as needing a human and is NOT
signed: a change made on either side without rebar commit, a content
conflict, a protected file the merge changed that no side has an entry for.
Then sync stops: in merge mode the merge is left in progress for you to
review (finish with rebar commit, or git merge --abort); in rebase mode the
branch is left unchanged.

Decisions come from git (the merged index and each side's tree), not from
the disk: a file you never added to git takes no part (rebar verify reports
it).

The contract registry is regenerated from the merged contracts (and staged
when registry_committed = true).

--rebase replays in a temporary worktree with git hooks disabled for the
replayed commits (their content was checked when they were first
committed); the final re-sign commit goes through rebar commit and its
checks.

Needs a clean work tree: every byte sync signs comes from a commit. Each
side's manifest is read with that side's own .rebarrc, and both must be
readable before anything is merged.

After committing, sync runs rebar verify and exits non-zero if it fails
(the commit stays; fix what verify reports).`,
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
	defer func() {
		for _, d := range sideRoots {
			os.RemoveAll(d)
		}
		sideRoots = nil
	}()
	root := cfg.RepoRoot
	target := args[0]
	if out, _ := git(root, "status", "--porcelain", "--untracked-files=no"); strings.TrimSpace(out) != "" {
		return fmt.Errorf("the work tree has uncommitted changes; commit (rebar commit) or stash them first:\n%s", out)
	}
	for _, f := range []string{"MERGE_HEAD", "CHERRY_PICK_HEAD", "REBASE_HEAD", "rebase-merge", "rebase-apply"} {
		if gitPathExists(root, f) {
			return fmt.Errorf("a merge, rebase or cherry-pick is in progress (%s): finish or abort it first", f)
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

func gitPathExists(root, name string) bool {
	p := gitx.Subst(root, "rev-parse", "--git-path", name)
	if p == "" {
		return false
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(root, p)
	}
	_, err := os.Stat(p)
	return err == nil
}

// treeBlobs lists the blobs of rev's tree: path → blob id, one git process.
func treeBlobs(root, rev string) (map[string]string, error) {
	out, code := gitx.Run(root, nil, "ls-tree", "-r", "-z", "--full-tree", rev)
	if code != 0 {
		return nil, fmt.Errorf("git ls-tree %s failed", rev)
	}
	blobs := map[string]string{}
	for _, rec := range splitNul(out) {
		// "<mode> SP <type> SP <oid> TAB <path>"
		meta, p, ok := strings.Cut(rec, "\t")
		f := strings.Fields(meta)
		if !ok || len(f) != 3 || f[1] != "blob" {
			continue
		}
		blobs[p] = f[2]
	}
	return blobs, nil
}

// indexState reads the index: stage-0 paths with their blob, and the paths
// git left unmerged. Submodules (gitlinks, mode 160000) are another repo's
// commit, not a file: they take no part, except that an unmerged one is
// returned in links so sync reports it.
func indexState(root string) (merged map[string]string, conflicted map[string]bool, links []string) {
	out, _ := gitx.Run(root, nil, "ls-files", "-s", "-z")
	merged, conflicted = map[string]string{}, map[string]bool{}
	for _, rec := range splitNul(out) {
		// "<mode> SP <oid> SP <stage> TAB <path>"
		meta, p, ok := strings.Cut(rec, "\t")
		f := strings.Fields(meta)
		if !ok || len(f) != 3 {
			continue
		}
		if f[0] == "160000" {
			if f[2] != "0" {
				links = append(links, p)
			}
			continue
		}
		if f[2] == "0" {
			merged[p] = f[1]
		} else {
			conflicted[p] = true
		}
	}
	return merged, conflicted, uniqueSorted(links)
}

// hiddenPaths are the index paths flagged assume-unchanged or
// skip-worktree: their work-tree file need not match the index.
func hiddenPaths(root string) map[string]bool {
	out, _ := gitx.Run(root, nil, "ls-files", "-v", "-z")
	hidden := map[string]bool{}
	for _, rec := range splitNul(out) {
		tag, p, ok := strings.Cut(rec, " ")
		if !ok || tag == "" {
			continue
		}
		if tag == "S" || (tag[0] >= 'a' && tag[0] <= 'z') {
			hidden[p] = true
		}
	}
	return hidden
}

// blobHasher hashes blobs in checkout form (git cat-file --filters), the
// form rebar commit hashes from the work tree, memoized by blob and path.
type blobHasher struct {
	root string
	mu   sync.Mutex
	memo map[string]string
}

func (h *blobHasher) hash(p, blob string) (string, bool) {
	key := blob + "\x00" + p
	h.mu.Lock()
	if v, ok := h.memo[key]; ok {
		h.mu.Unlock()
		return v, v != ""
	}
	h.mu.Unlock()
	c := exec.Command("git", "-C", h.root, "cat-file", "--filters", "--path="+p, blob)
	data, err := c.Output()
	sum := ""
	if err == nil {
		s := sha256.Sum256(data)
		sum = hex.EncodeToString(s[:])
	}
	h.mu.Lock()
	h.memo[key] = sum
	h.mu.Unlock()
	return sum, sum != ""
}

// side builds the SyncSide of commit rev. A manifest that exists at rev but
// cannot be parsed is an error, never "no manifest".
func side(root, rev string, h *blobHasher) (integrity.SyncSide, error) {
	blobs, err := treeBlobs(root, rev)
	if err != nil {
		return integrity.SyncSide{}, err
	}
	s := integrity.SyncSide{Blobs: blobs, Hash: h.hash}
	if blob, ok := blobs[manifestRel]; ok {
		data, err := exec.Command("git", "-C", root, "cat-file", "blob", blob).Output()
		if err != nil {
			return s, fmt.Errorf("reading the manifest at %s: %w", rev, err)
		}
		m, err := integrity.ParseManifest(sideConfigRoot(root, rev, blobs), data)
		if err != nil {
			return s, fmt.Errorf("the manifest at %s is unreadable: %w", shortRev(root, rev), err)
		}
		s.Manifest = m
	}
	return s, nil
}

// sideConfigRoot returns a directory holding rev's own .rebarrc (none if
// rev has none), so the side's manifest is read with the contracts dir and
// prefix that side was configured with, not the merged tree's.
func sideConfigRoot(root, rev string, blobs map[string]string) string {
	dir, err := os.MkdirTemp("", "rebar-sync-rc-")
	if err != nil {
		return root
	}
	sideRoots = append(sideRoots, dir)
	if blob, ok := blobs[".rebarrc"]; ok {
		if data, err := exec.Command("git", "-C", root, "cat-file", "blob", blob).Output(); err == nil {
			os.WriteFile(filepath.Join(dir, ".rebarrc"), data, 0o644)
		}
	}
	return dir
}

// sideRoots are the directories sideConfigRoot made; runSync removes them.
var sideRoots []string

func shortRev(root, rev string) string {
	if s := gitx.Subst(root, "rev-parse", "--short", rev); s != "" {
		return s
	}
	return rev
}

const manifestRel = ".rebar/integrity.json"

// settle resolves the manifest and the registry in the merged index and work
// tree at root, stages them, and returns the resolution and the conflicted
// paths that are not protected.
func settle(root, baseRev, oursRev, theirsRev string, assumed map[string]string, oursLabel, theirsLabel string) (*integrity.SyncResolution, []string, error) {
	registry := filepath.ToSlash(filepath.Join(config.ContractsDirFor(root), "CONTRACT-REGISTRY.md"))

	// The registry is derived: regenerate it from the merged contracts.
	if c, ok := checks.Lookup("compute-registry"); ok {
		if _, err := os.Stat(filepath.Join(root, config.ContractsDirFor(root))); err == nil {
			var sink strings.Builder
			c.Run(&checks.Context{Root: root, Dir: root, Stdout: &sink, Stderr: &sink}, nil)
			if out, _ := gitx.Run(root, nil, "ls-files", "--", registry); strings.TrimSpace(out) != "" {
				git(root, "add", "--", registry)
			}
		}
	}
	merged, conflicted, links := indexState(root)
	delete(conflicted, manifestRel)
	delete(merged, manifestRel)

	h := &blobHasher{root: root, memo: map[string]string{}}
	base := integrity.SyncSide{Blobs: map[string]string{}, Hash: h.hash}
	var err error
	if baseRev != "" {
		if base, err = side(root, baseRev, h); err != nil {
			return nil, nil, err
		}
	}
	ours, err := side(root, oursRev, h)
	if err != nil {
		return nil, nil, err
	}
	ours.Assumed, ours.Label = assumed, oursLabel
	theirs, err := side(root, theirsRev, h)
	if err != nil {
		return nil, nil, err
	}
	theirs.Label = theirsLabel
	// The merged content: git just wrote it to the clean work tree, so
	// hashing the file is the checkout form, fast. A path flagged
	// assume-unchanged or skip-worktree may hide an edit there: hash its
	// blob instead.
	hidden := hiddenPaths(root)
	hashMerged := func(p, blob string) (string, bool) {
		if hidden[p] {
			return h.hash(p, blob)
		}
		sha, err := integrity.HashFile(filepath.Join(root, filepath.FromSlash(p)))
		return sha, err == nil
	}
	res, err := integrity.ResolveSync(root, base, ours, theirs, merged, conflicted, hashMerged)
	if err != nil {
		return nil, nil, err
	}
	if err := res.Manifest.Save(filepath.Join(root, ".rebar")); err != nil {
		return nil, nil, err
	}
	if out, code := git(root, "add", "--", manifestRel); code != 0 {
		return nil, nil, fmt.Errorf("staging the manifest: %s", out)
	}

	protected := map[string]bool{}
	for _, p := range res.Human {
		protected[p.Path] = true
	}
	other := links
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

// commitApproved runs rebar commit allowed to sign only what settle
// approved, with an Integrity-resigned: line per re-signed file.
func commitApproved(msg string, allowed map[string]string, resigned, named []string) error {
	commitMessage, commitSignOnly, commitResigned = msg, allowed, resigned
	defer func() { commitSignOnly, commitResigned = nil, nil }()
	return runCommit(nil, named)
}

func syncByMerge(root, target, targetRev string) error {
	baseRev := gitx.Subst(root, "merge-base", "HEAD", targetRev)
	oursRev := gitx.Subst(root, "rev-parse", "HEAD")
	if baseRev == targetRev {
		fmt.Printf("Already up to date with %s.\n", target)
		return nil
	}
	// Both manifests must be readable before anything is merged: a merge
	// left in progress over an unreadable manifest has nothing to settle.
	h := &blobHasher{root: root, memo: map[string]string{}}
	for _, rev := range []string{oursRev, targetRev} {
		if _, err := side(root, rev, h); err != nil {
			return fmt.Errorf("%w\nnothing was merged: fix the manifest first (see rebar verify)", err)
		}
	}
	out, code := git(root, "merge", "--no-commit", "--no-ff", targetRev)
	fmt.Print(out)
	if !gitPathExists(root, "MERGE_HEAD") {
		// git refused to start the merge (e.g. an untracked file it would
		// overwrite) and changed nothing; there is nothing to settle.
		return fmt.Errorf("git merge did not start (exit %d); nothing was merged or committed. Fix what git reports above and rerun rebar sync", code)
	}
	res, other, err := settle(root, baseRev, oursRev, targetRev, nil, "ours (HEAD)", "theirs ("+target+")")
	if err != nil {
		return fmt.Errorf("%w\n(the merge is left in progress: git merge --abort to undo it)", err)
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
	if err := commitApproved(mergeMessage(target), res.Allowed, res.Resign, nil); err != nil {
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
	commits := strings.Fields(gitx.Subst(root, "rev-list", "--reverse", targetRev+"..HEAD"))
	if len(commits) == 0 {
		if out, code := git(root, "merge", "--ff-only", "-q", targetRev); code != 0 {
			return fmt.Errorf("fast-forwarding to %s: %s", target, out)
		}
		fmt.Printf("%s has no commits of its own; fast-forwarded to %s.\n", branch, target)
		return reportVerify(root)
	}

	// Replay in a temporary worktree: the branch and this work tree stay
	// untouched until every commit has replayed.
	tmp, err := os.MkdirTemp("", "rebar-sync-")
	if err != nil {
		return err
	}
	os.Remove(tmp) // git worktree add creates it
	if out, code := git(root, "worktree", "add", "-q", "--detach", tmp, targetRev); code != 0 {
		return fmt.Errorf("creating a worktree to replay in: %s", out)
	}
	defer git(root, "worktree", "remove", "--force", tmp)

	// Files re-signed provisionally: the replay commits their merged content
	// with the provisional entry, and a later replayed commit takes that
	// content as signed by ours (path → sha256).
	assumed := map[string]string{}
	resign := map[string]bool{}
	for i, c := range commits {
		short := shortRev(root, c)
		subject := gitx.Subst(root, "log", "-1", "--format=%s", c)
		pickOut, pickCode := git(tmp, "cherry-pick", "--no-commit", c)
		if pickCode != 0 {
			// A conflict leaves unmerged paths for settle to report. A
			// failure without any (git refused to apply the commit) must
			// not read as "nothing to replay": that dropped the commit.
			if u, _ := gitx.Run(tmp, nil, "ls-files", "-u"); strings.TrimSpace(u) == "" {
				git(tmp, "cherry-pick", "--quit")
				return fmt.Errorf("replaying %s %q: git cherry-pick failed:\n%s(%s unchanged)", short, subject, pickOut, branch)
			}
		}
		head := gitx.Subst(tmp, "rev-parse", "HEAD")
		res, other, err := settle(tmp, c+"^", head, c, assumed, target+" with the commits replayed so far", "your commit "+short)
		// settle regenerates the registry; in the replay worktree an
		// uncommitted copy is only in the way (a later commit that adds
		// the file would not apply over it).
		dropUntrackedRegistry(tmp)
		if err != nil {
			git(tmp, "cherry-pick", "--quit")
			return fmt.Errorf("%w (%s unchanged)", err, branch)
		}
		if len(res.Human) > 0 || len(other) > 0 {
			git(tmp, "cherry-pick", "--quit")
			reportProblems(res, other, fmt.Sprintf(" replaying %s %q (%d/%d)", short, subject, i+1, len(commits)))
			fmt.Printf("\n%s is unchanged. --rebase judges each commit on its own: a commit that\n", branch)
			fmt.Println("changes a protected file without signing it stops the replay even if a later")
			fmt.Printf("commit signs it. Merge instead (rebar sync %s), squash the commits, or fix\n", target)
			fmt.Printf("the files above on %s; then rebar verify, and sign what you reviewed with rebar commit.\n", branch)
			return fmt.Errorf("sync stopped: %d protected file(s) need a human, %d other conflict(s)", len(res.Human), len(other))
		}
		for _, p := range res.Resign {
			resign[p] = true
			assumed[p] = res.ResignTo[p]
		}
		git(tmp, "cherry-pick", "--quit")
		if _, code := gitx.Run(tmp, nil, "diff", "--cached", "--quiet"); code == 0 {
			fmt.Printf("  skipped %s %s (already in %s)\n", short, subject, target)
			continue
		}
		// Hooks off: these commits were checked when first made; the
		// re-sign below goes through rebar commit and its checks.
		if out, code := git(tmp, "-c", "core.hooksPath=/dev/null", "commit", "-q", "--no-edit", "-C", c); code != 0 {
			return fmt.Errorf("committing %s while replaying: %s (%s unchanged)", short, out, branch)
		}
		fmt.Printf("  replayed %s %s\n", short, subject)
	}
	newHead := gitx.Subst(tmp, "rev-parse", "HEAD")
	if out, code := git(root, "checkout", "-q", "-B", branch, newHead); code != 0 {
		return fmt.Errorf("moving %s to the replayed commits: %s", branch, out)
	}
	git(root, "update-ref", "ORIG_HEAD", origHead)
	fmt.Printf("%s now replays %d commit(s) on %s (previous tip: ORIG_HEAD %s).\n", branch, len(commits), target, shortRev(root, origHead))

	// Re-sign, through rebar commit, the files whose final content is what
	// the replay approved and whose entry still does not match.
	var refresh []string
	allowed := map[string]string{}
	for p := range resign {
		if !integrity.MatchesHead(root, p) {
			continue
		}
		sha, err := integrity.HashFile(filepath.Join(root, p))
		if err != nil || sha != assumed[p] {
			continue
		}
		if e := entryFor(root, p); e == nil || e.SHA256 != sha {
			refresh = append(refresh, p)
			allowed[p] = sha
		}
	}
	if len(refresh) > 0 {
		refresh = uniqueSorted(refresh)
		fmt.Println("\nRe-signing (both sides signed their version; git merged them cleanly):")
		for _, p := range refresh {
			fmt.Printf("  %s\n", p)
		}
		if err := commitApproved("chore(rebar): re-sign merged entries after sync onto "+target, allowed, refresh, refresh); err != nil {
			return fmt.Errorf("%w\n%s is rebased, but the re-sign commit failed: its merged files are not signed yet.\n"+
				"Fix the cause, then: rebar commit -m \"re-sign after sync\" %s\n"+
				"Or undo the rebase: git reset --hard ORIG_HEAD", err, branch, strings.Join(refresh, " "))
		}
	}
	return reportVerify(root)
}

// dropUntrackedRegistry removes the registry settle generated in the replay
// worktree at root when git does not track it.
func dropUntrackedRegistry(root string) {
	registry := filepath.ToSlash(filepath.Join(config.ContractsDirFor(root), "CONTRACT-REGISTRY.md"))
	if out, _ := gitx.Run(root, nil, "ls-files", "--", registry); strings.TrimSpace(out) == "" {
		os.Remove(filepath.Join(root, filepath.FromSlash(registry)))
	}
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

// reportVerify prints the verify verdict after a sync, and fails when
// verify does (as rebar verify --strict would).
func reportVerify(root string) error {
	m, err := integrity.LoadManifest(filepath.Join(root, ".rebar"))
	if err != nil {
		return manifestError(err)
	}
	salt, _ := integrity.LoadSalt(filepath.Join(root, ".rebar"))
	r, err := integrity.Verify(root, m, salt)
	if err != nil {
		return err
	}
	if r.Clean {
		fmt.Println("\nIntegrity verified ✓")
		return nil
	}
	fmt.Print(integrity.FormatResult(r))
	return fmt.Errorf("the sync is committed, but rebar verify reports the problems above; fix them with the commands it prints")
}
