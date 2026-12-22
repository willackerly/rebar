package cmd

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	"github.com/willackerly/rebar/cli/internal/gitx"
	"github.com/willackerly/rebar/cli/internal/integrity"
)

var commitMessage string
var commitRole string
var commitPruneMissing bool
var commitAllowFloorDrop bool

// Set by rebar sync before it calls runCommit (not flags):
//   - commitSignOnly, when non-nil, is every protected path the commit may
//     sign or keep, with the sha256 sync approved for it; any other staged
//     or named protected file, or one whose bytes no longer hash to the
//     approved sha256 (a pre-commit hook rewrote it, say), makes the commit
//     fail instead of being signed (fail-closed);
//   - commitResigned are the files sync re-signs because git merged them
//     cleanly from two signed versions; each gets an Integrity-resigned:
//     trailer so the re-sign is visible in history.
var (
	commitSignOnly map[string]string
	commitResigned []string
)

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
  nothing to stage for it, provided the file on disk is exactly what HEAD
  records (its content is already committed, e.g. it arrived by a merge,
  rebase or squash merge that rebar commit did not make). A named file that
  is gone from disk and from git loses its manifest entry. --prune-missing
  drops every entry whose file is neither on disk nor in HEAD. Such a commit
  may change only .rebar/integrity.json; its message lists each entry it
  added, re-signed or pruned (Integrity-added: / Integrity-refreshed: /
  Integrity-pruned:). Entries of files the commit itself changes or deletes
  get no such line: the commit's diff shows them.

Lowering a ratchet floor:
  An entry of a contract or test deleted outside rebar commit, with no
  successor on disk (no file of the same contract ID, no file with the same
  content), still counts toward the floors. Pruning it, or committing a
  change the ratchets refuse, takes --allow-floor-drop; the message then
  gets one "Ratchet-lowered: <metric> <old> -> <new>" line per lowered floor.`,
	RunE: runCommit,
}

func init() {
	commitCmd.Flags().StringVarP(&commitMessage, "message", "m", "", "commit message")
	commitCmd.Flags().StringVar(&commitRole, "role", "", "override role for HMAC signing")
	commitCmd.Flags().BoolVar(&commitPruneMissing, "prune-missing", false,
		"drop manifest entries of files that are neither on disk nor in HEAD (deleted by an earlier commit)")
	commitCmd.Flags().BoolVar(&commitAllowFloorDrop, "allow-floor-drop", false,
		"let this commit lower a ratchet floor (record a deletion the ratchets refuse); adds Ratchet-lowered: lines to the message")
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
	if err != nil && !manifestMissing(err) {
		return manifestError(err)
	}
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
	// HEAD), computed before anything is staged. Superseded ones (a
	// successor is on disk) never count toward the ratchet floors; the
	// others still do, and pruning them takes --allow-floor-drop.
	st := integrity.FindStale(cfg.RepoRoot, manifest)
	stale := st.Paths

	// 3. Work out the prunes, then stage the files passed as args. A named
	// path that is gone from disk and from the index cannot be staged
	// ("pathspec did not match"); if its manifest entry is stale it is a
	// prune request, else an error.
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
	if commitPruneMissing {
		for path := range stale {
			prune = append(prune, path)
		}
	}
	prune = uniqueSorted(prune)
	if !commitAllowFloorDrop {
		var holding []string
		for _, p := range prune {
			if !st.Superseded[p] {
				holding = append(holding, p)
			}
		}
		if len(holding) > 0 {
			return fmt.Errorf("refusing to prune the entries of %s: deleted outside rebar commit with no successor on disk, so they still count toward the ratchet floors, and pruning them lowers contract_count, test_file_count or total_assertions.\n"+
				"Restore the files; or, if the deletion is intended, rerun with --allow-floor-drop to record it (the message gets a Ratchet-lowered: line per lowered floor)",
				strings.Join(holding, ", "))
		}
	}

	if len(toAdd) > 0 {
		addCmd := exec.Command("git", append([]string{"-C", cfg.RepoRoot, "add", "--"}, toAdd...)...)
		if out, err := addCmd.CombinedOutput(); err != nil {
			return fmt.Errorf("staging files: %s", string(out))
		}
	}

	stagedOut, err := exec.Command("git", "-C", cfg.RepoRoot, "diff", "--cached", "--name-only", "-z").Output()
	if err != nil {
		return fmt.Errorf("getting staged files: %w", err)
	}
	staged := splitNul(string(stagedOut))
	stagedSet := map[string]bool{}
	for _, f := range staged {
		stagedSet[f] = true
	}

	protectedFiles, _ := integrity.ScanProtectedFiles(cfg.RepoRoot)
	protectedSet := map[string]string{} // path → category
	for cat, paths := range protectedFiles {
		for _, p := range paths {
			protectedSet[p] = cat
		}
	}

	// The named protected files git had nothing to stage for are re-signed
	// below. That is safe only if the file on disk is what HEAD records:
	// git add stages nothing for an edit hidden by assume-unchanged or
	// skip-worktree either, and re-signing would bless it.
	var toSign, differs []string
	for _, file := range uniqueSorted(named) {
		if stagedSet[file] || stale[file] {
			continue
		}
		if _, isProtected := protectedSet[file]; !isProtected {
			continue
		}
		if !integrity.MatchesHead(cfg.RepoRoot, file) {
			differs = append(differs, file)
			continue
		}
		toSign = append(toSign, file)
	}
	if len(differs) > 0 {
		return fmt.Errorf("refusing to sign %s: the file on disk differs from HEAD, but git staged nothing for it (is it marked assume-unchanged or skip-worktree? see git ls-files -v).\n"+
			"Clear the flag (git update-index --no-assume-unchanged / --no-skip-worktree <path>) and commit the change as a normal change, or restore the committed content (git checkout HEAD -- <path>)",
			strings.Join(differs, ", "))
	}

	// 4. Check ratchets against the floors recorded before this commit,
	// leaving out the superseded stale entries: they count files the
	// project still has under another name, and inflated contract_count
	// after renames.
	floorsBefore := integrity.Floors(manifest, st.Superseded)
	computed, err := integrity.ComputeRatchets(cfg.RepoRoot)
	if err == nil {
		results := integrity.CheckRatchets(manifest, computed, st.Superseded)
		for _, r := range results {
			if r.Violated && !commitAllowFloorDrop {
				return fmt.Errorf("ratchet violation: %s is %d, minimum is %d — cannot decrease\n"+
					"(if the drop is intended, rerun with --allow-floor-drop; the message records it)", r.Name, r.Current, r.Min)
			}
		}
	}

	// 5. Update hashes for staged protected files, and re-sign the named
	// protected files git had nothing to stage for. The latter match HEAD
	// (checked above), so re-signing them records the committed state; it
	// cannot bless an uncommitted edit.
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
			SHA256: hash,
			Role:   role,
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

	if commitSignOnly != nil {
		var refused, rewritten []string
		for _, file := range append(append([]string{}, staged...), toSign...) {
			if _, isProtected := protectedSet[file]; !isProtected {
				continue
			}
			approved, ok := commitSignOnly[file]
			if !ok {
				refused = append(refused, file)
				continue
			}
			if sha, err := integrity.HashFile(filepath.Join(cfg.RepoRoot, file)); err != nil || sha != approved {
				rewritten = append(rewritten, file)
			}
		}
		if len(refused) > 0 {
			return fmt.Errorf("refusing to sign %s: rebar sync did not approve it (no side signed this content)", strings.Join(uniqueSorted(refused), ", "))
		}
		if len(rewritten) > 0 {
			return fmt.Errorf("refusing to sign %s: the file no longer has the content rebar sync approved (changed after the merge, e.g. by a pre-commit hook)", strings.Join(uniqueSorted(rewritten), ", "))
		}
	}

	updated := 0
	changedEntry := map[string]bool{}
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
		if old, ok := manifest.Checksums[cat][file]; ok && sameSignature(old, entry, false) {
			// The entry already records this content (e.g. a merge took it
			// from the side that changed the file): keep it, so committing
			// a merge rewrites no line it need not. The role HMAC is not
			// compared: it is keyed by each clone's own salt, so another
			// clone's entry never matches ours, and rewriting it would
			// change the line on every clone that commits the merge.
			continue
		}
		put(cat, file, entry)
		changedEntry[file] = true
		updated++
	}

	var added, refreshed, current []string
	for _, file := range toSign {
		cat := protectedSet[file]
		entry, err := sign(file, cat)
		if err != nil {
			fmt.Fprintf(os.Stderr, "warning: could not hash %s: %v\n", file, err)
			continue
		}
		old, ok := manifest.Checksums[cat][file]
		if ok && sameSignature(old, entry, salt != nil) {
			// Already current: leave the entry (and its modified_at) alone,
			// so a refresh never rewrites lines other branches also touch.
			current = append(current, file)
			continue
		}
		put(cat, file, entry)
		changedEntry[file] = true
		if ok {
			refreshed = append(refreshed, file)
		} else {
			added = append(added, file)
		}
	}

	for _, path := range prune {
		for _, files := range manifest.Checksums {
			delete(files, path)
		}
	}

	if len(staged) == 0 && len(added) == 0 && len(refreshed) == 0 && len(prune) == 0 {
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

	// A deliberate floor drop: lower any legacy stored minimum the commit
	// goes below, and name every floor that ends up lower than it was.
	var lowered []string
	if commitAllowFloorDrop {
		for name, r := range manifest.Ratchets {
			if cur, ok := computed[name]; ok && r.Min > cur {
				r.Min = cur
				manifest.Ratchets[name] = r
			}
		}
		lowered = loweredFloors(floorsBefore, integrity.Floors(manifest, st.Superseded))
	}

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
	gitCommit := exec.Command("git", "-C", cfg.RepoRoot, "commit", "-m", integrityMessage(commitMessage, added, refreshed, prune, lowered, resignedHere(changedEntry)...))
	gitCommit.Stdout = os.Stdout
	gitCommit.Stderr = os.Stderr
	if err := gitCommit.Run(); err != nil {
		return fmt.Errorf("git commit failed: %w", err)
	}

	if updated > 0 {
		fmt.Printf("Integrity: %d protected file(s) updated in manifest\n", updated)
	}
	if n := len(added) + len(refreshed); n > 0 {
		fmt.Printf("Integrity: %d committed protected file(s) signed without a content change\n", n)
	}
	if len(prune) > 0 {
		fmt.Printf("Integrity: pruned %d manifest %s of files deleted by an earlier commit\n", len(prune), plural(len(prune), "entry", "entries"))
	}
	for _, l := range lowered {
		fmt.Printf("Integrity: ratchet floor lowered: %s\n", l)
	}
	if pruned > 0 {
		fmt.Printf("Integrity: %d deleted file(s) removed from manifest\n", pruned)
	}

	// 8. Session checkpoint reminder
	checkSessionCheckpoint(cfg.RepoRoot)

	return nil
}

// integrityMessage appends trailer lines to the commit message: one per
// entry the commit added, re-signed or pruned without the file changing in
// the commit (Integrity-added: / Integrity-refreshed: / Integrity-pruned:),
// and one per ratchet floor it lowered (Ratchet-lowered: <metric> <old> ->
// <new>). Entries of files the commit stages, deletions included, get no
// line: the commit's diff shows them. A path with a control character is
// written as a quoted Go string, so a newline in a file name cannot forge a
// trailer.
func integrityMessage(msg string, added, refreshed, pruned, lowered []string, resigned ...string) string {
	if len(added)+len(refreshed)+len(pruned)+len(lowered)+len(resigned) == 0 {
		return msg
	}
	if len(resigned) > 0 {
		isResigned := map[string]bool{}
		for _, p := range resigned {
			isResigned[p] = true
		}
		var rest []string
		for _, p := range refreshed {
			if !isResigned[p] {
				rest = append(rest, p)
			}
		}
		refreshed = rest
	}
	var b strings.Builder
	b.WriteString(strings.TrimRight(msg, "\n"))
	b.WriteString("\n\n")
	for _, group := range []struct {
		key   string
		paths []string
	}{{"Integrity-added", added}, {"Integrity-refreshed", refreshed}, {"Integrity-resigned", resigned}, {"Integrity-pruned", pruned}} {
		for _, p := range group.paths {
			b.WriteString(group.key + ": " + trailerPath(p) + "\n")
		}
	}
	for _, l := range lowered {
		b.WriteString("Ratchet-lowered: " + l + "\n")
	}
	return b.String()
}

// trailerPath renders a path for a trailer line: as is, or quoted when it
// holds a control character (a newline would start a new trailer).
func trailerPath(p string) string {
	if strings.IndexFunc(p, func(r rune) bool { return r < 0x20 || r == 0x7f }) >= 0 {
		return strconv.Quote(p)
	}
	return p
}

// loweredFloors lists, sorted by metric, each floor lower after the commit
// than before it, as "<metric> <old> -> <new>".
func loweredFloors(before, after map[string]int) []string {
	var out []string
	for name, old := range before {
		if now := after[name]; now < old {
			out = append(out, fmt.Sprintf("%s %d -> %d", name, old, now))
		}
	}
	sort.Strings(out)
	return out
}

// sameSignature reports whether old already records what fresh does: the
// same content, role and assertion count, and (when this clone has a salt)
// the same role HMAC.
func sameSignature(old, fresh integrity.FileEntry, checkHMAC bool) bool {
	if old.SHA256 != fresh.SHA256 || old.Role != fresh.Role || (checkHMAC && old.RoleHMAC != fresh.RoleHMAC) {
		return false
	}
	if (old.AssertCount == nil) != (fresh.AssertCount == nil) {
		return false
	}
	return old.AssertCount == nil || *old.AssertCount == *fresh.AssertCount
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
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
	out, err := exec.Command("git", "-C", repoRoot, "diff", "--cached", "--name-only", "-z", "--no-renames", "--diff-filter=D").Output()
	if err != nil {
		return 0
	}
	pruned := 0
	for _, path := range splitNul(string(out)) {
		for _, files := range manifest.Checksums {
			if _, ok := files[path]; ok {
				delete(files, path)
				pruned++
			}
		}
	}
	return pruned
}

// resignedHere returns the files sync asked to name as re-signed whose entry
// this commit actually changed: a trailer never names a file the commit did
// not re-sign.
func resignedHere(changedEntry map[string]bool) []string {
	var out []string
	for _, p := range commitResigned {
		if changedEntry[p] {
			out = append(out, p)
		}
	}
	return out
}
