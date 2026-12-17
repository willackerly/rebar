package integrity

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/willackerly/rebar/cli/internal/testutil"
)

// staleFixture is a repo whose manifest has an entry for a live contract, a
// contract deleted in the working tree only (still in HEAD), and two
// contracts deleted by an earlier commit that rebar commit did not make
// (neither on disk nor in HEAD), as a merge or rebase leaves them.
func staleFixture(t *testing.T) (string, *Manifest) {
	t.Helper()
	testutil.IsolateGitConfig(t)
	repo := testutil.InitRepo(t)
	for _, p := range []string{"live", "wip", "gone", "renamed"} {
		testutil.WriteFile(t, repo, "architecture/CONTRACT-"+strings.ToUpper(p)+".1.0.md", "# "+p+"\n")
	}
	testutil.Git(t, repo, "add", "-A")
	testutil.Git(t, repo, "commit", "-q", "-m", "contracts")
	testutil.Git(t, repo, "rm", "-q", "architecture/CONTRACT-GONE.1.0.md")
	testutil.Git(t, repo, "mv", "architecture/CONTRACT-RENAMED.1.0.md", "architecture/CONTRACT-RENAMED.1.1.md")
	testutil.Git(t, repo, "commit", "-q", "-m", "plain git delete and rename")
	if err := os.Remove(filepath.Join(repo, "architecture/CONTRACT-WIP.1.0.md")); err != nil {
		t.Fatal(err)
	}

	m := NewManifest("repo")
	for _, p := range []string{"LIVE", "WIP", "GONE", "RENAMED"} {
		m.Checksums[CategoryContracts]["architecture/CONTRACT-"+p+".1.0.md"] = FileEntry{SHA256: "x", Role: "architect"}
	}
	m.Checksums[CategoryTests]["tests/gone_test.go"] = FileEntry{SHA256: "x", AssertCount: intPtr(7)}
	return repo, m
}

func TestStalePathsAreGoneFromDiskAndHead(t *testing.T) {
	repo, m := staleFixture(t)
	st := FindStale(repo, m)
	if !st.HeadKnown {
		t.Fatal("HeadKnown = false in a repo with a commit")
	}
	want := map[string]bool{
		"architecture/CONTRACT-GONE.1.0.md":    true,
		"architecture/CONTRACT-RENAMED.1.0.md": true,
		"tests/gone_test.go":                   true,
	}
	if len(st.Paths) != len(want) {
		t.Fatalf("stale = %v, want %v", st.Paths, want)
	}
	for p := range want {
		if !st.Paths[p] {
			t.Errorf("%s not reported stale", p)
		}
	}
	// RENAMED.1.1 is on disk: the same contract ID, a new version.
	if len(st.Superseded) != 1 || !st.Superseded["architecture/CONTRACT-RENAMED.1.0.md"] {
		t.Errorf("superseded = %v, want only CONTRACT-RENAMED.1.0.md", st.Superseded)
	}
	if got := st.FloorHolding(); strings.Join(got, " ") != "architecture/CONTRACT-GONE.1.0.md tests/gone_test.go" {
		t.Errorf("FloorHolding = %v", got)
	}
}

// A test file moved or renamed outside rebar commit (identical content on
// disk under another name) is superseded; one deleted outright, or moved and
// edited, is not. A contract with identical content under another ID is too.
func TestStaleSupersededByIdenticalContent(t *testing.T) {
	testutil.IsolateGitConfig(t)
	repo := testutil.InitRepo(t)
	body := "def test_a():\n    assert 1\n"
	testutil.WriteFile(t, repo, "tests/test_a.py", body)
	testutil.WriteFile(t, repo, "tests/test_b.py", "def test_b():\n    assert 2\n")
	testutil.WriteFile(t, repo, "architecture/CONTRACT-FOO.1.0.md", "# foo\n")
	testutil.Git(t, repo, "add", "-A")
	testutil.Git(t, repo, "commit", "-q", "-m", "base")
	m := NewManifest("repo")
	for _, p := range []string{"tests/test_a.py", "tests/test_b.py"} {
		h, _ := HashFile(filepath.Join(repo, p))
		m.Checksums[CategoryTests][p] = FileEntry{SHA256: h, AssertCount: intPtr(1)}
	}
	h, _ := HashFile(filepath.Join(repo, "architecture/CONTRACT-FOO.1.0.md"))
	m.Checksums[CategoryContracts]["architecture/CONTRACT-FOO.1.0.md"] = FileEntry{SHA256: h}

	testutil.Git(t, repo, "mv", "tests/test_a.py", "tests/test_a_moved.py")
	testutil.Git(t, repo, "rm", "-q", "tests/test_b.py")
	testutil.Git(t, repo, "mv", "architecture/CONTRACT-FOO.1.0.md", "architecture/CONTRACT-BAR.1.0.md")
	testutil.Git(t, repo, "commit", "-q", "-m", "plain git move, delete, rename")

	st := FindStale(repo, m)
	if !st.Superseded["tests/test_a.py"] || !st.Superseded["architecture/CONTRACT-FOO.1.0.md"] {
		t.Errorf("moves not superseded: %v", st.Superseded)
	}
	if got := st.FloorHolding(); len(got) != 1 || got[0] != "tests/test_b.py" {
		t.Errorf("FloorHolding = %v, want [tests/test_b.py]", got)
	}
}

// Outside a repository (or before the first commit) there is no HEAD: no
// entry is called stale, so nothing is offered for pruning.
func TestStaleWithoutHead(t *testing.T) {
	dir := t.TempDir()
	m := NewManifest("repo")
	m.Checksums[CategoryContracts]["architecture/CONTRACT-X.1.0.md"] = FileEntry{SHA256: "x"}
	st := FindStale(dir, m)
	if st.HeadKnown || len(st.Paths) != 0 {
		t.Fatalf("no HEAD: HeadKnown = %v, stale = %v", st.HeadKnown, st.Paths)
	}
	r, err := Verify(dir, m, nil)
	if err != nil {
		t.Fatal(err)
	}
	out := FormatResult(r)
	if !r.NoHead || strings.Contains(out, "deleted by an earlier commit") || strings.Contains(out, "--prune-missing") {
		t.Errorf("verify without HEAD labels or prunes stale entries:\n%s", out)
	}
	if !strings.Contains(out, "no git HEAD to compare against") {
		t.Errorf("verify without HEAD does not say so:\n%s", out)
	}
}

// Superseded stale entries are left out of the floors: they inflated the
// contract_count floor after a contract rename ("contract_count is 3,
// minimum is 4"). A contract or test deleted outright keeps counting, so
// the floors stay red until the deletion is recorded (--allow-floor-drop).
func TestDerivedFloorsSkipOnlySupersededEntries(t *testing.T) {
	repo, m := staleFixture(t)
	st := FindStale(repo, m)
	floors := DerivedFloors(m, st.Superseded)
	if floors["contract_count"] != 3 { // LIVE + WIP + GONE
		t.Errorf("contract_count floor = %d, want 3", floors["contract_count"])
	}
	if floors["test_file_count"] != 1 || floors["total_assertions"] != 7 {
		t.Errorf("floors dropped a test deleted outright: %v", floors)
	}
	if all := DerivedFloors(m, nil); all["contract_count"] != 4 {
		t.Errorf("contract_count floor without exclusions = %d, want 4", all["contract_count"])
	}

	// On disk: LIVE and RENAMED.1.1. The rename is neutral; the outright
	// deletions of GONE and gone_test.go are violations.
	computed, err := ComputeRatchets(repo)
	if err != nil {
		t.Fatal(err)
	}
	violated := map[string]bool{}
	for _, r := range CheckRatchets(m, computed, st.Superseded) {
		violated[r.Name] = r.Violated
	}
	if !violated["contract_count"] || !violated["test_file_count"] || !violated["total_assertions"] {
		t.Errorf("outright deletions do not violate the ratchets: %v", violated)
	}

	// Without the outright deletions only the rename is left: no violation.
	delete(m.Checksums[CategoryContracts], "architecture/CONTRACT-GONE.1.0.md")
	delete(m.Checksums[CategoryContracts], "architecture/CONTRACT-WIP.1.0.md")
	delete(m.Checksums[CategoryTests], "tests/gone_test.go")
	m.Checksums[CategoryContracts]["architecture/CONTRACT-RENAMED.1.1.md"] = FileEntry{SHA256: "y"}
	for _, r := range CheckRatchets(m, computed, FindStale(repo, m).Superseded) {
		if r.Violated {
			t.Errorf("after a rename, %s violated: %d < %d", r.Name, r.Current, r.Min)
		}
	}
}

// rebar verify names the fix for each kind of finding.
func TestVerifyNamesTheFix(t *testing.T) {
	repo, m := staleFixture(t)
	m.Checksums[CategoryContracts]["architecture/CONTRACT-LIVE.1.0.md"] = FileEntry{SHA256: "stale-hash", Role: "architect"}
	r, err := Verify(repo, m, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Missing) != 4 || len(r.Stale) != 3 || len(r.FloorHolding) != 2 {
		t.Fatalf("Missing = %v, Stale = %v, FloorHolding = %v; want 4 missing, 3 stale, 2 holding a floor",
			r.Missing, r.Stale, r.FloorHolding)
	}
	out := FormatResult(r)
	for _, want := range []string{
		"architecture/CONTRACT-GONE.1.0.md (deleted by an earlier commit; still counts toward the ratchet floors)",
		"architecture/CONTRACT-RENAMED.1.0.md (deleted by an earlier commit)",
		"architecture/CONTRACT-WIP.1.0.md (deleted, not committed)",
		// GONE holds a floor, so the harmless prune names RENAMED alone
		// instead of --prune-missing.
		`rebar commit -m "chore(rebar): prune integrity entries of deleted files" 'architecture/CONTRACT-RENAMED.1.0.md'`,
		"rebar commit --prune-missing --allow-floor-drop",
		`rebar commit -m "chore(rebar): refresh integrity entries" 'architecture/CONTRACT-LIVE.1.0.md'`,
		`rebar commit -m "chore(rebar): track protected files" 'architecture/CONTRACT-RENAMED.1.1.md'`,
		"git restore <path>",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("verify output lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, `--prune-missing -m`) {
		t.Errorf("verify offers a plain --prune-missing while an entry holds a floor:\n%s", out)
	}
}

// The MODIFIED hint offers re-signing only for files that match HEAD and
// keep their assertions; an uncommitted edit is to be reviewed and committed.
func TestVerifyModifiedHints(t *testing.T) {
	testutil.IsolateGitConfig(t)
	repo := testutil.InitRepo(t)
	testutil.WriteFile(t, repo, "architecture/CONTRACT-A.1.0.md", "# A\n")
	testutil.WriteFile(t, repo, "architecture/CONTRACT-B.1.0.md", "# B\n")
	testutil.WriteFile(t, repo, "tests/test_t.py", "assert 1\nassert 2\n")
	testutil.Git(t, repo, "add", "-A")
	testutil.Git(t, repo, "commit", "-q", "-m", "base")
	m := NewManifest("repo")
	m.Checksums[CategoryContracts]["architecture/CONTRACT-A.1.0.md"] = FileEntry{SHA256: "old"}
	m.Checksums[CategoryContracts]["architecture/CONTRACT-B.1.0.md"] = FileEntry{SHA256: "old"}
	m.Checksums[CategoryTests]["tests/test_t.py"] = FileEntry{SHA256: "old", AssertCount: intPtr(5)}
	testutil.WriteFile(t, repo, "architecture/CONTRACT-B.1.0.md", "# B, not committed\n")

	r, err := Verify(repo, m, nil)
	if err != nil {
		t.Fatal(err)
	}
	out := FormatResult(r)
	refresh := `rebar commit -m "chore(rebar): refresh integrity entries" 'architecture/CONTRACT-A.1.0.md'` + "\n"
	if !strings.Contains(out, refresh) {
		t.Errorf("no refresh line for the committed change to A:\n%s", out)
	}
	if !strings.Contains(out, "have changes that are not committed:\n    architecture/CONTRACT-B.1.0.md") {
		t.Errorf("B's uncommitted edit is not reported as such:\n%s", out)
	}
	if !strings.Contains(out, "fewer assertions than their entries record:\n    tests/test_t.py") {
		t.Errorf("the assertion drop is not reported:\n%s", out)
	}
	if strings.Count(out, "rebar commit -m \"chore(rebar): refresh") != 1 {
		t.Errorf("refresh offered for more than A:\n%s", out)
	}
}

func TestPathArgsQuotesAndCaps(t *testing.T) {
	if got := pathArgs([]string{"a b.md", "c.md", "it's.md"}); got != `'a b.md' 'c.md' 'it'\''s.md'` {
		t.Errorf("pathArgs = %s", got)
	}
	if got := pathArgs([]string{"ok.md", "evil\n.md"}); got != "<paths listed above>" {
		t.Errorf("pathArgs(path with a newline) = %s", got)
	}
	many := make([]string, 21)
	for i := range many {
		many[i] = "f"
	}
	if got := pathArgs(many); got != "<paths listed above>" {
		t.Errorf("pathArgs(21 paths) = %s", got)
	}
}
