package cmd

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/willackerly/rebar/cli/internal/gitx"
	"github.com/willackerly/rebar/cli/internal/integrity"
)

var commitMessage string
var commitRole string
var commitPruneMissing bool

var commitCmd = &cobra.Command{
	Use:   "commit [files...]",
	Short: "Enforced commit — runs checks, updates integrity manifest",
	Long: `Like git commit, but with structural enforcement:
  - Runs pre-commit checks (no bypass possible)
  - Updates integrity hashes for protected files
  - Checks ratchets (assertion counts cannot decrease)
  - Changes only the manifest entries of staged files, so branches merge cleanly
  - NO --no-verify flag exists

Refreshing the manifest after a merge or rebase:
  A protected file named on the command line is re-signed even when git has
  nothing to stage for it (its content is already committed, e.g. it arrived
  by a merge, rebase or squash merge that rebar commit did not make). A named
  file that is gone from disk and from git loses its manifest entry.
  --prune-missing drops every entry whose file is neither on disk nor in HEAD.
  Such a commit may change only .rebar/integrity.json; its message lists each
  re-signed and pruned path (Integrity-refreshed: / Integrity-pruned:).`,
	RunE: runCommit,
}

func init() {
	commitCmd.Flags().StringVarP(&commitMessage, "message", "m", "", "commit message")
	commitCmd.Flags().StringVar(&commitRole, "role", "", "override role for HMAC signing")
	commitCmd.Flags().BoolVar(&commitPruneMissing, "prune-missing", false,
		"drop manifest entries of files that are neither on disk nor in HEAD (deleted by an earlier commit)")
}

func runCommit(cmd *cobra.Command, args []string) error {
	if commitMessage == "" {
		return fmt.Errorf("commit message required (-m)")
	}

	// 1. Run pre-commit checks
	fmt.Println("Running pre-commit checks...")
	if exitCode, found, err := runRebarScript("pre-commit.sh"); err != nil {
		return fmt.Errorf("running pre-commit: %w", err)
	} else if found {
		if exitCode != 0 {
			return fmt.Errorf("pre-commit checks failed (exit %d) — fix issues and retry", exitCode)
		}
		fmt.Println("Pre-commit checks passed ✓")
	}

	// 2. Load or create manifest
	manifest, err := integrity.LoadManifest(cfg.RebarDir)
	if err != nil {
		// No manifest yet — that's OK, we'll create one
		repoID := ""
		if data, err := os.ReadFile(filepath.Join(cfg.RebarDir, "repo-id")); err == nil {
			repoID = strings.TrimSpace(string(data))
		}
		manifest = integrity.NewManifest(repoID)
	}

	salt, _ := integrity.LoadSalt(cfg.RebarDir)

	// Entries of files already gone from the project (not on disk, not in
	// HEAD), computed before anything is staged. They never count toward
	// the ratchet floors, and --prune-missing / a named path removes them.
	stale := integrity.StalePaths(cfg.RepoRoot, manifest)

	// 3. Stage the files passed as args. A named path that is gone from disk
	// and from the index cannot be staged ("pathspec did not match"); if its
	// manifest entry is stale it is a prune request, else an error.
	named := make([]string, 0, len(args))
	var toAdd, prune []string
	for _, arg := range args {
		path := repoRelative(cfg.RepoRoot, arg)
		named = append(named, path)
		if stale[path] {
			prune = append(prune, path)
			continue
		}
		if deletionStaged(cfg.RepoRoot, path) {
			continue // git add would fail; the staged deletion is pruned below
		}
		toAdd = append(toAdd, arg)
	}
	if len(toAdd) > 0 {
		addCmd := exec.Command("git", append([]string{"-C", cfg.RepoRoot, "add", "--"}, toAdd...)...)
		if out, err := addCmd.CombinedOutput(); err != nil {
			return fmt.Errorf("staging files: %s", string(out))
		}
	}
	if commitPruneMissing {
		for path := range stale {
			prune = append(prune, path)
		}
	}
	prune = uniqueSorted(prune)

	stagedOut, err := exec.Command("git", "-C", cfg.RepoRoot, "diff", "--cached", "--name-only", "-z").Output()
	if err != nil {
		return fmt.Errorf("getting staged files: %w", err)
	}
	staged := splitNul(string(stagedOut))
	stagedSet := map[string]bool{}
	for _, f := range staged {
		stagedSet[f] = true
	}

	// 4. Check ratchets against the floors recorded before this commit,
	// leaving out the stale entries: they count files the project no
	// longer has, and inflated contract_count after renames.
	computed, err := integrity.ComputeRatchets(cfg.RepoRoot)
	if err == nil {
		results := integrity.CheckRatchets(manifest, computed, stale)
		for _, r := range results {
			if r.Violated {
				return fmt.Errorf("ratchet violation: %s is %d, minimum is %d — cannot decrease", r.Name, r.Current, r.Min)
			}
		}
	}

	// 5. Update hashes for staged protected files, and re-sign the named
	// protected files git had nothing to stage for. The latter are
	// unchanged against HEAD (git add above found nothing to stage), so
	// their content is what is already committed: re-signing them records
	// the committed state; it cannot bless an uncommitted edit.
	protectedFiles, _ := integrity.ScanProtectedFiles(cfg.RepoRoot)
	protectedSet := map[string]string{} // path → category
	for cat, paths := range protectedFiles {
		for _, p := range paths {
			protectedSet[p] = cat
		}
	}

	sign := func(file, cat string) (integrity.FileEntry, error) {
		fullPath := filepath.Join(cfg.RepoRoot, file)
		hash, err := integrity.HashFile(fullPath)
		if err != nil {
			return integrity.FileEntry{}, err
		}
		role := commitRole
		if role == "" {
			role = integrity.DefaultRoleForCategory(cat)
		}
		entry := integrity.FileEntry{
			SHA256:     hash,
			Role:       role,
			ModifiedAt: time.Now().UTC(),
		}
		if salt != nil {
			roleSalt := integrity.ComputeRoleSalt(salt, role)
			entry.RoleHMAC = integrity.ComputeRoleHMAC(roleSalt, hash)
		}
		if cat == integrity.CategoryTests {
			if count, err := integrity.CountAssertions(fullPath); err == nil {
				entry.AssertCount = &count
			}
		}
		return entry, nil
	}
	put := func(cat, file string, entry integrity.FileEntry) {
		if manifest.Checksums[cat] == nil {
			manifest.Checksums[cat] = map[string]integrity.FileEntry{}
		}
		manifest.Checksums[cat][file] = entry
	}

	updated := 0
	for _, file := range staged {
		cat, isProtected := protectedSet[file]
		if !isProtected {
			continue
		}
		entry, err := sign(file, cat)
		if err != nil {
			fmt.Fprintf(os.Stderr, "warning: could not hash %s: %v\n", file, err)
			continue
		}
		put(cat, file, entry)
		updated++
	}

	var refreshed, current []string
	for _, file := range uniqueSorted(named) {
		if stagedSet[file] || stale[file] {
			continue
		}
		cat, isProtected := protectedSet[file]
		if !isProtected {
			continue
		}
		entry, err := sign(file, cat)
		if err != nil {
			fmt.Fprintf(os.Stderr, "warning: could not hash %s: %v\n", file, err)
			continue
		}
		if old, ok := manifest.Checksums[cat][file]; ok && old.SHA256 == entry.SHA256 {
			// Already current: leave the entry (and its modified_at) alone,
			// so a refresh never rewrites lines other branches also touch.
			current = append(current, file)
			continue
		}
		put(cat, file, entry)
		refreshed = append(refreshed, file)
	}

	for _, path := range prune {
		for _, files := range manifest.Checksums {
			delete(files, path)
		}
	}

	if len(staged) == 0 && len(refreshed) == 0 && len(prune) == 0 {
		if len(current) > 0 {
			fmt.Printf("Integrity: entries already current for %s — nothing to commit\n", strings.Join(current, ", "))
			return nil
		}
		return fmt.Errorf("nothing staged to commit — stage files first or pass them as arguments\n" +
			"(after a merge or rebase: name unchanged protected files to re-sign them, or use --prune-missing; see 'rebar verify')")
	}

	// Staged deletions (a rename counts as delete + add) leave the manifest:
	// otherwise `rebar verify --strict` reports them as Missing forever.
	pruned := pruneStagedDeletions(manifest, cfg.RepoRoot)

	// 6. Save manifest and stage it
	if err := manifest.Save(cfg.RebarDir); err != nil {
		return fmt.Errorf("saving manifest: %w", err)
	}

	manifestPath := filepath.Join(cfg.RebarDir, "integrity.json")
	relManifest, _ := filepath.Rel(cfg.RepoRoot, manifestPath)
	stageCmd := exec.Command("git", "-C", cfg.RepoRoot, "add", relManifest)
	if out, err := stageCmd.CombinedOutput(); err != nil {
		return fmt.Errorf("staging manifest: %s", string(out))
	}

	// 7. Commit. Re-signed and pruned entries are named in the message, so
	// a manifest-only commit says what it changed and why in `git log`.
	gitCommit := exec.Command("git", "-C", cfg.RepoRoot, "commit", "-m", integrityMessage(commitMessage, refreshed, prune))
	gitCommit.Stdout = os.Stdout
	gitCommit.Stderr = os.Stderr
	if err := gitCommit.Run(); err != nil {
		return fmt.Errorf("git commit failed: %w", err)
	}

	if updated > 0 {
		fmt.Printf("Integrity: %d protected file(s) updated in manifest\n", updated)
	}
	if len(refreshed) > 0 {
		fmt.Printf("Integrity: %d protected file(s) signed without a content change\n", len(refreshed))
	}
	if len(prune) > 0 {
		fmt.Printf("Integrity: %d entr(ies) of files deleted by an earlier commit pruned\n", len(prune))
	}
	if pruned > 0 {
		fmt.Printf("Integrity: %d deleted file(s) removed from manifest\n", pruned)
	}

	// 8. Session checkpoint reminder
	checkSessionCheckpoint(cfg.RepoRoot)

	return nil
}

// integrityMessage appends one trailer line per re-signed and pruned path to
// the commit message, so a commit that changes only the manifest records
// which entries it rewrote.
func integrityMessage(msg string, refreshed, pruned []string) string {
	if len(refreshed) == 0 && len(pruned) == 0 {
		return msg
	}
	var b strings.Builder
	b.WriteString(strings.TrimRight(msg, "\n"))
	b.WriteString("\n\n")
	for _, p := range refreshed {
		b.WriteString("Integrity-refreshed: " + p + "\n")
	}
	for _, p := range pruned {
		b.WriteString("Integrity-pruned: " + p + "\n")
	}
	return b.String()
}

// repoRelative turns a command-line path into the repo-relative, slash-
// separated form the manifest uses. Relative paths are taken from the repo
// root, as `git -C <root> add` takes them.
func repoRelative(root, arg string) string {
	p := arg
	if filepath.IsAbs(p) {
		if rel, err := filepath.Rel(root, p); err == nil {
			p = rel
		}
	}
	return filepath.ToSlash(filepath.Clean(p))
}

// deletionStaged reports whether path is gone from disk and from the index
// but still in HEAD: `git rm` has run, and `git add <path>` would fail with
// "pathspec did not match".
func deletionStaged(root, path string) bool {
	if _, err := os.Lstat(filepath.Join(root, path)); err == nil {
		return false
	}
	if out, _ := gitx.Run(root, nil, "--literal-pathspecs", "ls-files", "-z", "--", path); out != "" {
		return false
	}
	_, code := gitx.Run(root, nil, "cat-file", "-e", "HEAD:"+path)
	return code == 0
}

func uniqueSorted(in []string) []string {
	set := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, s := range in {
		if !set[s] {
			set[s] = true
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out
}

func splitNul(s string) []string {
	var out []string
	for _, p := range strings.Split(s, "\x00") {
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// checkSessionCheckpoint emits a warning if it's been many commits since
// QUICKCONTEXT was last synced. This is a behavioral nudge, not enforcement.
func checkSessionCheckpoint(repoRoot string) {
	qcPath := filepath.Join(repoRoot, "QUICKCONTEXT.md")
	content, err := os.ReadFile(qcPath)
	if err != nil {
		return
	}

	lastSynced := extractQCDate(string(content))
	if lastSynced == "" {
		return
	}

	// Count commits since last sync
	countStr := commitsSince(repoRoot, lastSynced)
	if countStr == "" {
		return
	}

	var count int
	fmt.Sscanf(countStr, "%d", &count)

	if count >= 10 {
		fmt.Printf("\n⚠  Checkpoint trigger: %d commits since QUICKCONTEXT was last synced (%s)\n", count, lastSynced)
		fmt.Println("   Consider: update QUICKCONTEXT.md, run 'rebar context session-start'")
		fmt.Println("   See: practices/session-lifecycle.md")
	}
}

// commitsSince returns `git rev-list --count` of HEAD's commits since local
// midnight starting date (YYYY-MM-DD), or "" if git fails. A bare date means
// that day at the current time of day to git, which dropped commits made
// earlier on the day itself.
func commitsSince(repoRoot, date string) string {
	return strings.TrimSpace(string(mustGitOutput(repoRoot, "rev-list", "--count", "--since="+date+" 00:00", "HEAD")))
}

// extractQCDate finds the last-synced or freshness date in QUICKCONTEXT content.
func extractQCDate(content string) string {
	for _, line := range strings.Split(content, "\n") {
		for _, key := range []string{"last-synced:", "freshness:"} {
			if idx := strings.Index(line, key); idx >= 0 {
				rest := strings.TrimSpace(line[idx+len(key):])
				for i := 0; i <= len(rest)-10; i++ {
					candidate := rest[i : i+10]
					if len(candidate) == 10 && candidate[4] == '-' && candidate[7] == '-' {
						return candidate
					}
				}
			}
		}
	}
	return ""
}

func mustGitOutput(repoRoot string, args ...string) []byte {
	cmd := exec.Command("git", args...)
	cmd.Dir = repoRoot
	out, _ := cmd.Output()
	return out
}

// pruneStagedDeletions removes manifest entries for files whose deletion is
// staged, and returns how many it removed.
func pruneStagedDeletions(manifest *integrity.Manifest, repoRoot string) int {
	out, err := exec.Command("git", "-C", repoRoot, "diff", "--cached", "--name-only", "--no-renames", "--diff-filter=D").Output()
	if err != nil {
		return 0
	}
	pruned := 0
	for _, path := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if path == "" {
			continue
		}
		for _, files := range manifest.Checksums {
			if _, ok := files[path]; ok {
				delete(files, path)
				pruned++
			}
		}
	}
	return pruned
}
