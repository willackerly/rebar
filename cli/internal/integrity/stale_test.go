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
	got := StalePaths(repo, m)
	want := map[string]bool{
		"architecture/CONTRACT-GONE.1.0.md":    true,
		"architecture/CONTRACT-RENAMED.1.0.md": true,
		"tests/gone_test.go":                   true,
	}
	if len(got) != len(want) {
		t.Fatalf("StalePaths = %v, want %v", got, want)
	}
	for p := range want {
		if !got[p] {
			t.Errorf("%s not reported stale", p)
		}
	}
}

// Stale entries inflated the contract_count floor: after a contract rename
// the next rebar commit failed with "contract_count is 3, minimum is 4".
// A deletion still in progress (in HEAD) keeps counting.
func TestDerivedFloorsSkipStaleEntries(t *testing.T) {
	repo, m := staleFixture(t)
	floors := DerivedFloors(m, StalePaths(repo, m))
	if floors["contract_count"] != 2 { // LIVE + WIP
		t.Errorf("contract_count floor = %d, want 2", floors["contract_count"])
	}
	if floors["test_file_count"] != 0 || floors["total_assertions"] != 0 {
		t.Errorf("floors count a deleted test file: %v", floors)
	}
	if all := DerivedFloors(m, nil); all["contract_count"] != 4 {
		t.Errorf("contract_count floor without exclusions = %d, want 4", all["contract_count"])
	}

	// On disk: LIVE and RENAMED.1.1 (the rename target is not in the
	// manifest yet). 2 >= 2: the rename and the stale entries trip nothing.
	computed, err := ComputeRatchets(repo)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range CheckRatchets(m, computed, StalePaths(repo, m)) {
		if r.Violated {
			t.Errorf("%s violated: %d < %d", r.Name, r.Current, r.Min)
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
	if len(r.Missing) != 4 || len(r.Stale) != 3 {
		t.Fatalf("Missing = %v, Stale = %v; want 4 missing, 3 of them stale", r.Missing, r.Stale)
	}
	out := FormatResult(r)
	for _, want := range []string{
		"architecture/CONTRACT-GONE.1.0.md (deleted by an earlier commit)",
		"architecture/CONTRACT-WIP.1.0.md (deleted, not committed)",
		"rebar commit --prune-missing -m",
		`rebar commit -m "chore(rebar): refresh integrity entries" architecture/CONTRACT-LIVE.1.0.md`,
		`rebar commit -m "chore(rebar): track protected files" architecture/CONTRACT-RENAMED.1.1.md`,
		"git restore <path>",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("verify output lacks %q:\n%s", want, out)
		}
	}
}

func TestPathArgsQuotesAndCaps(t *testing.T) {
	if got := pathArgs([]string{"a b.md", "c.md", "it's.md"}); got != `'a b.md' c.md 'it'\''s.md'` {
		t.Errorf("pathArgs = %s", got)
	}
	many := make([]string, 21)
	for i := range many {
		many[i] = "f"
	}
	if got := pathArgs(many); got != "<paths listed above>" {
		t.Errorf("pathArgs(21 paths) = %s", got)
	}
}
