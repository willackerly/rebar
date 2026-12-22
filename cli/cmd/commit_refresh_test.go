package cmd

import (
	"strings"
	"testing"

	"github.com/willackerly/rebar/cli/internal/integrity"
	"github.com/willackerly/rebar/cli/internal/testutil"
)

// refreshRepo is a committed repo whose manifest drifted the way a merge or
// rebase leaves it (reproduced on rebar v4.0.0): an entry whose
// recorded hash no longer matches the committed content, an entry for a
// contract a plain-git commit deleted, and a committed contract with no
// entry. Every contract on disk is otherwise tracked, so the contract_count
// ratchet has no slack.
func refreshRepo(t *testing.T) string {
	t.Helper()
	testutil.IsolateGitConfig(t)
	repo := testutil.InitRepo(t)
	// A project copy of pre-commit.sh wins over the install's, so the
	// commit runs no real checks against this bare repo.
	testutil.WriteExecutable(t, repo, "scripts/pre-commit.sh", "#!/bin/sh\nexit 0\n")
	testutil.WriteFile(t, repo, "architecture/CONTRACT-A.1.0.md", "# A\n")
	testutil.WriteFile(t, repo, "architecture/CONTRACT-B.1.0.md", "# B\n")
	testutil.WriteFile(t, repo, "architecture/CONTRACT-OLD.1.0.md", "# old\n")
	testutil.WriteFile(t, repo, ".rebar/repo-id", "repo\n")
	setupCfg(repo)
	testutil.Git(t, repo, "add", "-A")
	testutil.Git(t, repo, "commit", "-q", "-m", "base")

	m := integrity.NewManifest("repo")
	for _, p := range []string{"A", "B", "OLD"} {
		path := "architecture/CONTRACT-" + p + ".1.0.md"
		e := signedEntry(t, repo, path)
		m.Checksums[integrity.CategoryContracts][path] = e
	}
	m.Checksums[integrity.CategoryEnforcement]["scripts/pre-commit.sh"] = signedEntry(t, repo, "scripts/pre-commit.sh")
	// A's content changed in a commit rebar commit did not make.
	testutil.WriteFile(t, repo, "architecture/CONTRACT-A.1.0.md", "# A, edited on another branch\n")
	// OLD was renamed to a new version by plain git: its entry is stale and
	// the new file has none.
	testutil.Git(t, repo, "mv", "architecture/CONTRACT-OLD.1.0.md", "architecture/CONTRACT-OLD.1.1.md")
	if err := m.Save(cfg.RebarDir); err != nil {
		t.Fatal(err)
	}
	testutil.Git(t, repo, "add", "-A")
	testutil.Git(t, repo, "commit", "-q", "-m", "merge that bypassed rebar commit")
	return repo
}

func signedEntry(t *testing.T, repo, path string) integrity.FileEntry {
	t.Helper()
	h, err := integrity.HashFile(repo + "/" + path)
	if err != nil {
		t.Fatal(err)
	}
	return integrity.FileEntry{SHA256: h, Role: "architect"}
}

// entryJSON is the manifest's current entry for path, as Save writes it.
func entryJSON(t *testing.T, path string) string {
	t.Helper()
	m, err := integrity.LoadManifest(cfg.RebarDir)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := m.Checksums[integrity.CategoryContracts][path]; !ok {
		t.Fatalf("no entry for %s", path)
	}
	data, err := m.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.Contains(line, `"path":"`+path+`"`) {
			return line
		}
	}
	t.Fatalf("no manifest line for %s", path)
	return ""
}

func runCommitWith(t *testing.T, msg string, prune bool, args ...string) error {
	t.Helper()
	commitMessage, commitRole, commitPruneMissing, commitAllowFloorDrop = msg, "", prune, false
	t.Cleanup(func() { commitMessage, commitPruneMissing, commitAllowFloorDrop = "", false, false })
	return runCommit(commitCmd, args)
}

// runCommitFloorDrop is runCommitWith with --allow-floor-drop.
func runCommitFloorDrop(t *testing.T, msg string, prune bool, args ...string) error {
	t.Helper()
	commitMessage, commitRole, commitPruneMissing, commitAllowFloorDrop = msg, "", prune, true
	t.Cleanup(func() { commitMessage, commitPruneMissing, commitAllowFloorDrop = "", false, false })
	return runCommit(commitCmd, args)
}

func verifyRepo(t *testing.T, repo string) *integrity.VerifyResult {
	t.Helper()
	m, err := integrity.LoadManifest(cfg.RebarDir)
	if err != nil {
		t.Fatal(err)
	}
	r, err := integrity.Verify(repo, m, nil)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// The repair: name the unchanged files to re-sign them, prune
// the stale entry, and verify comes back clean. Before the fix the first
// command failed with "nothing staged to commit" and naming the deleted file
// with "pathspec did not match".
func TestCommitRefreshesUnchangedFilesAndPrunesNamedDeletions(t *testing.T) {
	repo := refreshRepo(t)
	if r := verifyRepo(t, repo); r.Clean {
		t.Fatal("fixture verifies clean; it should have drifted")
	}
	head := testutil.Git(t, repo, "rev-parse", "HEAD")

	err := runCommitWith(t, "chore(rebar): refresh integrity entries", false,
		"architecture/CONTRACT-A.1.0.md", "architecture/CONTRACT-OLD.1.1.md",
		"architecture/CONTRACT-OLD.1.0.md", "architecture/CONTRACT-B.1.0.md")
	if err != nil {
		t.Fatalf("rebar commit: %v", err)
	}

	if r := verifyRepo(t, repo); !r.Clean || len(r.Untracked) != 0 {
		t.Fatalf("not clean after refresh: %s", integrity.FormatResult(r))
	}
	if files := testutil.Git(t, repo, "diff", "--name-only", head, "HEAD"); files != ".rebar/integrity.json" {
		t.Errorf("refresh commit changed %q, want only the manifest", files)
	}
	msg := testutil.Git(t, repo, "log", "-1", "--format=%B")
	for _, want := range []string{
		"chore(rebar): refresh integrity entries\n\n",
		"Integrity-refreshed: architecture/CONTRACT-A.1.0.md",
		"Integrity-added: architecture/CONTRACT-OLD.1.1.md",
		"Integrity-pruned: architecture/CONTRACT-OLD.1.0.md",
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("commit message lacks %q:\n%s", want, msg)
		}
	}
	// B was already current: not rewritten, not listed. The rename is
	// neutral: no floor was lowered.
	if strings.Contains(msg, "CONTRACT-B") || strings.Contains(msg, "Ratchet-lowered") {
		t.Errorf("an already-current entry or a floor drop is listed:\n%s", msg)
	}
	before := testutil.Git(t, repo, "show", head+":.rebar/integrity.json")
	if !strings.Contains(before, entryJSON(t, "architecture/CONTRACT-B.1.0.md")) {
		t.Error("the already-current entry of CONTRACT-B was rewritten")
	}
}

// --prune-missing drops the entries of files deleted by an earlier commit
// and leaves the others alone.
func TestCommitPruneMissing(t *testing.T) {
	repo := refreshRepo(t)
	if err := runCommitWith(t, "chore(rebar): prune", true); err != nil {
		t.Fatalf("rebar commit --prune-missing: %v", err)
	}
	m, _ := integrity.LoadManifest(cfg.RebarDir)
	c := m.Checksums[integrity.CategoryContracts]
	if _, ok := c["architecture/CONTRACT-OLD.1.0.md"]; ok {
		t.Error("stale entry survived --prune-missing")
	}
	for _, keep := range []string{"architecture/CONTRACT-A.1.0.md", "architecture/CONTRACT-B.1.0.md"} {
		if _, ok := c[keep]; !ok {
			t.Errorf("%s lost its entry", keep)
		}
	}
	if msg := testutil.Git(t, repo, "log", "-1", "--format=%B"); !strings.Contains(msg, "Integrity-pruned: architecture/CONTRACT-OLD.1.0.md") {
		t.Errorf("prune not listed in the message:\n%s", msg)
	}
}

func TestCommitPruneMissingKeepsUncommittedDeletions(t *testing.T) {
	repo := refreshRepo(t)
	if err := runCommitWith(t, "prune", true); err != nil {
		t.Fatal(err)
	}
	// B deleted in the working tree only: still in HEAD, so its deletion is
	// not committed yet and its entry is not stale.
	testutil.Run(t, repo, "rm", "architecture/CONTRACT-B.1.0.md")
	err := runCommitWith(t, "prune again", true)
	if err == nil || !strings.Contains(err.Error(), "nothing staged") {
		t.Fatalf("--prune-missing with only an uncommitted deletion: err = %v, want nothing staged", err)
	}
	m, _ := integrity.LoadManifest(cfg.RebarDir)
	if _, ok := m.Checksums[integrity.CategoryContracts]["architecture/CONTRACT-B.1.0.md"]; !ok {
		t.Error("--prune-missing dropped the entry of a file still in HEAD")
	}
}

// Naming a file whose deletion `git rm` already staged used to fail in
// `git add` with "pathspec did not match".
func TestCommitNamesAStagedDeletion(t *testing.T) {
	repo := refreshRepo(t)
	if err := runCommitWith(t, "prune", true); err != nil {
		t.Fatal(err)
	}
	// Give the contracts ratchet slack, so the deletion itself is allowed.
	testutil.WriteFile(t, repo, "architecture/CONTRACT-C.1.0.md", "# C\n")
	if err := runCommitWith(t, "add C", false, "architecture/CONTRACT-C.1.0.md"); err != nil {
		t.Fatal(err)
	}
	testutil.WriteFile(t, repo, "architecture/CONTRACT-D.1.0.md", "# D\n")
	testutil.Git(t, repo, "add", "architecture/CONTRACT-D.1.0.md")
	testutil.Git(t, repo, "commit", "-q", "-m", "D outside rebar")
	testutil.Git(t, repo, "rm", "-q", "architecture/CONTRACT-C.1.0.md")
	if err := runCommitWith(t, "remove C", false, "architecture/CONTRACT-C.1.0.md"); err != nil {
		t.Fatalf("rebar commit <staged deletion>: %v", err)
	}
	m, _ := integrity.LoadManifest(cfg.RebarDir)
	if _, ok := m.Checksums[integrity.CategoryContracts]["architecture/CONTRACT-C.1.0.md"]; ok {
		t.Error("deleted contract kept its entry")
	}
}

// Re-signing records what is committed; it cannot slip in an edit. A named
// file with an uncommitted edit is staged and committed like any change, so
// the edit is in the commit's diff, not hidden in a manifest-only commit.
func TestCommitRefreshDoesNotHideEdits(t *testing.T) {
	repo := refreshRepo(t)
	testutil.WriteFile(t, repo, "architecture/CONTRACT-B.1.0.md", "# B, edited\n")
	if err := runCommitWith(t, "edit B", false, "architecture/CONTRACT-B.1.0.md"); err != nil {
		t.Fatal(err)
	}
	files := testutil.Git(t, repo, "show", "--name-only", "--format=", "HEAD")
	if !strings.Contains(files, "architecture/CONTRACT-B.1.0.md") {
		t.Errorf("the edit is not in the commit: %q", files)
	}
	if msg := testutil.Git(t, repo, "log", "-1", "--format=%B"); strings.Contains(msg, "Integrity-refreshed") {
		t.Errorf("a content change was labeled a refresh:\n%s", msg)
	}
}

// Naming only files whose entries are current commits nothing.
func TestCommitRefreshAlreadyCurrentIsANoOp(t *testing.T) {
	repo := refreshRepo(t)
	head := testutil.Git(t, repo, "rev-parse", "HEAD")
	if err := runCommitWith(t, "nothing to do", false, "architecture/CONTRACT-B.1.0.md"); err != nil {
		t.Fatalf("rebar commit <current file>: %v", err)
	}
	if now := testutil.Git(t, repo, "rev-parse", "HEAD"); now != head {
		t.Error("a no-op refresh made a commit")
	}
}

// The contract_count floor ignores stale entries, so a contract rename after
// a stale entry no longer trips the ratchet (v4.0.0: "contract_count is
// 3, minimum is 4") — but deleting a tracked contract through rebar commit
// is still judged by it.
func TestCommitContractRatchetWithStaleEntries(t *testing.T) {
	repo := refreshRepo(t)
	// Track OLD.1.1 so every contract on disk has an entry (no slack), but
	// leave the stale OLD.1.0 entry: 4 entries, 3 files.
	m, _ := integrity.LoadManifest(cfg.RebarDir)
	m.Checksums[integrity.CategoryContracts]["architecture/CONTRACT-OLD.1.1.md"] = signedEntry(t, repo, "architecture/CONTRACT-OLD.1.1.md")
	if err := m.Save(cfg.RebarDir); err != nil {
		t.Fatal(err)
	}
	testutil.Git(t, repo, "commit", "-q", "-am", "track OLD.1.1")

	// A rename: delete one version, add the next.
	testutil.Git(t, repo, "mv", "architecture/CONTRACT-B.1.0.md", "architecture/CONTRACT-B.1.1.md")
	if err := runCommitWith(t, "contract(B): 1.1", false); err != nil {
		t.Fatalf("rename tripped the ratchet: %v", err)
	}
	testutil.WriteFile(t, repo, "notes.txt", "later\n")
	if err := runCommitWith(t, "a later commit", false, "notes.txt"); err != nil {
		t.Fatalf("commit after the rename: %v", err)
	}

	// Deleting a tracked contract outright still decreases contract_count.
	testutil.Git(t, repo, "rm", "-q", "architecture/CONTRACT-A.1.0.md")
	err := runCommitWith(t, "drop A", false)
	if err == nil || !strings.Contains(err.Error(), "ratchet violation: contract_count is 2, minimum is 3") {
		t.Fatalf("deleting a tracked contract: err = %v, want a contract_count violation", err)
	}
}

// testsRepo is a committed repo with two tracked test files and a contract,
// every one of them with a current entry.
func testsRepo(t *testing.T) string {
	t.Helper()
	testutil.IsolateGitConfig(t)
	repo := testutil.InitRepo(t)
	testutil.WriteExecutable(t, repo, "scripts/pre-commit.sh", "#!/bin/sh\nexit 0\n")
	testutil.WriteFile(t, repo, "tests/test_a.py", "def test_a():\n    assert 1\n    assert 2\n")
	testutil.WriteFile(t, repo, "tests/test_b.py", "def test_b():\n    assert 3\n")
	testutil.WriteFile(t, repo, "architecture/CONTRACT-A.1.0.md", "# A\n")
	testutil.WriteFile(t, repo, ".rebar/repo-id", "repo\n")
	setupCfg(repo)
	testutil.Git(t, repo, "add", "-A")
	testutil.Git(t, repo, "commit", "-q", "-m", "base")
	if err := runCommitWith(t, "track", false, "tests/test_a.py", "tests/test_b.py", "architecture/CONTRACT-A.1.0.md", "scripts/pre-commit.sh"); err != nil {
		t.Fatal(err)
	}
	if r := verifyRepo(t, repo); !r.Clean {
		t.Fatalf("fixture not clean: %s", integrity.FormatResult(r))
	}
	return repo
}

// A test deleted by a plain git commit keeps its floors: --prune-missing
// refuses to drop its entry (v4.0.2's first cut pruned it and verify went
// green with test_file_count and total_assertions lowered). Only
// --allow-floor-drop records the drop, with a Ratchet-lowered: line per floor.
func TestCommitPruneOfDeletedTestNeedsAllowFloorDrop(t *testing.T) {
	repo := testsRepo(t)
	testutil.Git(t, repo, "rm", "-q", "tests/test_a.py")
	testutil.Git(t, repo, "commit", "-q", "-m", "plain")

	r := verifyRepo(t, repo)
	if len(r.FloorHolding) != 1 || r.FloorHolding[0] != "tests/test_a.py" {
		t.Fatalf("FloorHolding = %v, want [tests/test_a.py]", r.FloorHolding)
	}
	violated := 0
	for _, rr := range r.Ratchets {
		if rr.Violated {
			violated++
		}
	}
	if violated != 2 { // test_file_count, total_assertions
		t.Errorf("verify: %d ratchet violations, want 2:\n%s", violated, integrity.FormatResult(r))
	}
	out := integrity.FormatResult(r)
	if strings.Contains(out, "--prune-missing -m") || !strings.Contains(out, "--allow-floor-drop") {
		t.Errorf("verify presents a plain prune as the fix:\n%s", out)
	}

	head := testutil.Git(t, repo, "rev-parse", "HEAD")
	err := runCommitWith(t, "prune", true)
	if err == nil || !strings.Contains(err.Error(), "refusing to prune the entries of tests/test_a.py") {
		t.Fatalf("--prune-missing: err = %v, want a refusal", err)
	}
	err = runCommitWith(t, "prune", false, "tests/test_a.py")
	if err == nil || !strings.Contains(err.Error(), "refusing to prune") {
		t.Fatalf("naming the deleted test: err = %v, want a refusal", err)
	}
	if now := testutil.Git(t, repo, "rev-parse", "HEAD"); now != head {
		t.Fatal("a refused prune made a commit")
	}

	if err := runCommitFloorDrop(t, "test: retire test_a", true); err != nil {
		t.Fatalf("--prune-missing --allow-floor-drop: %v", err)
	}
	msg := testutil.Git(t, repo, "log", "-1", "--format=%B")
	for _, want := range []string{
		"Integrity-pruned: tests/test_a.py",
		"Ratchet-lowered: test_file_count 2 -> 1",
		"Ratchet-lowered: total_assertions 3 -> 1",
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("message lacks %q:\n%s", want, msg)
		}
	}
	if r := verifyRepo(t, repo); !r.Clean {
		t.Errorf("not clean after the recorded drop: %s", integrity.FormatResult(r))
	}
}

// Slack (an untracked new test on disk) hides the drop from the ratchet
// check, but the prune is still refused: the entry stands for a test the
// project lost.
func TestCommitPruneOfDeletedTestRefusedDespiteSlack(t *testing.T) {
	repo := testsRepo(t)
	testutil.Git(t, repo, "rm", "-q", "tests/test_a.py")
	testutil.WriteFile(t, repo, "tests/test_c.py", "def test_c():\n    assert 1\n    assert 2\n    assert 3\n")
	testutil.Git(t, repo, "add", "tests/test_c.py")
	testutil.Git(t, repo, "commit", "-q", "-m", "plain: swap a for c")
	err := runCommitWith(t, "prune", true)
	if err == nil || !strings.Contains(err.Error(), "refusing to prune") {
		t.Fatalf("--prune-missing with slack: err = %v, want a refusal", err)
	}
}

// A test moved by plain git (identical content under a new name) is
// superseded: its entry leaves the floors and prunes without the flag.
func TestCommitPruneOfMovedTestIsNeutral(t *testing.T) {
	repo := testsRepo(t)
	testutil.Git(t, repo, "mv", "tests/test_a.py", "tests/test_a2.py")
	testutil.Git(t, repo, "commit", "-q", "-m", "plain move")
	if err := runCommitWith(t, "prune and track", true, "tests/test_a2.py"); err != nil {
		t.Fatalf("prune of a moved test: %v", err)
	}
	msg := testutil.Git(t, repo, "log", "-1", "--format=%B")
	if !strings.Contains(msg, "Integrity-added: tests/test_a2.py") || !strings.Contains(msg, "Integrity-pruned: tests/test_a.py") ||
		strings.Contains(msg, "Ratchet-lowered") {
		t.Errorf("message:\n%s", msg)
	}
	if r := verifyRepo(t, repo); !r.Clean {
		t.Errorf("not clean: %s", integrity.FormatResult(r))
	}
}

// A deletion committed through rebar commit is refused by the ratchet unless
// --allow-floor-drop records it; a legacy stored minimum is lowered with it.
func TestCommitAllowFloorDropLowersLegacyMinimum(t *testing.T) {
	repo := testsRepo(t)
	m, _ := integrity.LoadManifest(cfg.RebarDir)
	m.Ratchets = map[string]integrity.Ratchet{"test_file_count": {Min: 2}}
	if err := m.Save(cfg.RebarDir); err != nil {
		t.Fatal(err)
	}
	testutil.Git(t, repo, "commit", "-q", "-am", "legacy floor")

	testutil.Git(t, repo, "rm", "-q", "tests/test_b.py")
	err := runCommitWith(t, "drop b", false)
	if err == nil || !strings.Contains(err.Error(), "ratchet violation: test_file_count is 1, minimum is 2") {
		t.Fatalf("err = %v, want a test_file_count violation", err)
	}
	if err := runCommitFloorDrop(t, "test: drop b", false); err != nil {
		t.Fatalf("--allow-floor-drop: %v", err)
	}
	msg := testutil.Git(t, repo, "log", "-1", "--format=%B")
	if !strings.Contains(msg, "Ratchet-lowered: test_file_count 2 -> 1") || strings.Contains(msg, "Integrity-pruned") {
		t.Errorf("message:\n%s", msg)
	}
	m, _ = integrity.LoadManifest(cfg.RebarDir)
	if m.Ratchets["test_file_count"].Min != 1 {
		t.Errorf("legacy minimum = %d, want 1", m.Ratchets["test_file_count"].Min)
	}
	if r := verifyRepo(t, repo); !r.Clean {
		t.Errorf("not clean: %s", integrity.FormatResult(r))
	}
}

// An edit hidden from git by assume-unchanged (git add stages nothing) must
// not be re-signed: the file on disk is not what HEAD records.
func TestCommitRefreshRefusesAssumeUnchangedEdit(t *testing.T) {
	for _, bit := range []string{"--assume-unchanged", "--skip-worktree"} {
		t.Run(bit, func(t *testing.T) {
			repo := testsRepo(t)
			path := "architecture/CONTRACT-A.1.0.md"
			before := entryJSON(t, path)
			head := testutil.Git(t, repo, "rev-parse", "HEAD")
			testutil.Git(t, repo, "update-index", bit, path)
			testutil.WriteFile(t, repo, path, "# A, tampered\n")
			err := runCommitWith(t, "refresh", false, path)
			if err == nil {
				t.Fatal("a hidden edit was signed")
			}
			t.Logf("%s: %v", bit, err)
			if bit == "--assume-unchanged" && !strings.Contains(err.Error(), "refusing to sign "+path) {
				t.Errorf("err = %v, want a refusal naming %s", err, path)
			}
			if now := testutil.Git(t, repo, "rev-parse", "HEAD"); now != head {
				t.Error("a commit was made")
			}
			if after := entryJSON(t, path); after != before {
				t.Error("the entry was rewritten")
			}
		})
	}
}

// "Already current" also compares the role and, with a salt, the role HMAC:
// an entry written without a salt is repaired by naming its file.
func TestCommitRefreshRepairsRoleHMAC(t *testing.T) {
	repo := testsRepo(t) // no salt yet: entries have no role_hmac
	salt, err := integrity.GenerateSalt()
	if err != nil {
		t.Fatal(err)
	}
	if err := integrity.SaveSalt(cfg.RebarDir, salt); err != nil {
		t.Fatal(err)
	}
	path := "architecture/CONTRACT-A.1.0.md"
	m, _ := integrity.LoadManifest(cfg.RebarDir)
	r, _ := integrity.Verify(repo, m, salt)
	for _, f := range r.Files {
		if f.Path == path && f.HMACMatch {
			t.Fatal("fixture: role_hmac already valid")
		}
	}
	if err := runCommitWith(t, "repair hmac", false, path); err != nil {
		t.Fatalf("rebar commit: %v", err)
	}
	if msg := testutil.Git(t, repo, "log", "-1", "--format=%B"); !strings.Contains(msg, "Integrity-refreshed: "+path) {
		t.Errorf("message:\n%s", msg)
	}
	m, _ = integrity.LoadManifest(cfg.RebarDir)
	r, _ = integrity.Verify(repo, m, salt)
	for _, f := range r.Files {
		if f.Path == path && !f.HMACMatch {
			t.Error("role_hmac not repaired")
		}
	}
	// Now current: naming it again commits nothing.
	head := testutil.Git(t, repo, "rev-parse", "HEAD")
	if err := runCommitWith(t, "again", false, path); err != nil {
		t.Fatal(err)
	}
	if now := testutil.Git(t, repo, "rev-parse", "HEAD"); now != head {
		t.Error("a current entry was rewritten")
	}
}

// A newline in a path cannot forge a trailer.
func TestIntegrityMessageEscapesPaths(t *testing.T) {
	msg := integrityMessage("m", nil, nil, []string{"a\nRatchet-lowered: contract_count 9 -> 0"}, nil)
	if strings.Contains(msg, "\nRatchet-lowered") {
		t.Errorf("forged trailer:\n%s", msg)
	}
	if !strings.Contains(msg, `Integrity-pruned: "a\nRatchet-lowered: contract_count 9 -> 0"`) {
		t.Errorf("path not quoted:\n%s", msg)
	}
}
