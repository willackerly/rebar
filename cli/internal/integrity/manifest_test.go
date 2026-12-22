package integrity

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/willackerly/rebar/cli/internal/testutil"
)

func intPtr(n int) *int { return &n }

func TestSaveKeepsHeaderStable(t *testing.T) {
	dir := t.TempDir()
	m := NewManifest("repo")
	created := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	m.GeneratedAt = created
	m.GeneratedBy = "rebar init"
	if err := m.Save(dir); err != nil {
		t.Fatal(err)
	}

	m.Checksums[CategoryTests]["a_test.go"] = FileEntry{SHA256: "aa", Role: "tester"}
	if err := m.Save(dir); err != nil {
		t.Fatal(err)
	}

	got, err := LoadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !got.GeneratedAt.Equal(created) || got.GeneratedBy != "rebar init" {
		t.Fatalf("header restamped on save: %v %q", got.GeneratedAt, got.GeneratedBy)
	}
}

func TestSaveDropsLegacyRatchetCurrent(t *testing.T) {
	dir := t.TempDir()
	legacy := `{
  "schema_version": "1.0",
  "generated_at": "2026-01-02T03:04:05Z",
  "generated_by": "rebar commit",
  "repo_id": "repo",
  "checksums": {"tests": {}},
  "ratchets": {"total_assertions": {"min": 7, "current": 9}}
}`
	if err := os.WriteFile(ManifestPath(dir), []byte(legacy), 0644); err != nil {
		t.Fatal(err)
	}
	m, err := LoadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Save(dir); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(ManifestPath(dir))
	if strings.Contains(string(data), `"current"`) {
		t.Fatalf("legacy ratchet current still written:\n%s", data)
	}
	if !strings.Contains(string(data), `"min":7`) {
		t.Fatalf("legacy ratchet floor lost:\n%s", data)
	}
}

func TestNewManifestOmitsRatchets(t *testing.T) {
	dir := t.TempDir()
	if err := NewManifest("repo").Save(dir); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(ManifestPath(dir))
	if strings.Contains(string(data), `"ratchets"`) {
		t.Fatalf("new manifest writes stored ratchets:\n%s", data)
	}
}

func TestCheckRatchetsUsesDerivedAndLegacyFloors(t *testing.T) {
	m := NewManifest("repo")
	m.Checksums[CategoryTests]["a_test.go"] = FileEntry{AssertCount: intPtr(5)}
	m.Checksums[CategoryTests]["b_test.go"] = FileEntry{AssertCount: intPtr(3)}
	m.Checksums[CategoryContracts]["architecture/CONTRACT-X.1.0.md"] = FileEntry{}
	m.Ratchets = map[string]Ratchet{"contract_count": {Min: 4}}

	floors := map[string]int{}
	for _, r := range CheckRatchets(m, map[string]int{}, nil) {
		floors[r.Name] = r.Min
	}
	want := map[string]int{"total_assertions": 8, "test_file_count": 2, "contract_count": 4}
	for name, min := range want {
		if floors[name] != min {
			t.Errorf("%s floor = %d, want %d", name, floors[name], min)
		}
	}

	ok := CheckRatchets(m, map[string]int{"total_assertions": 8, "test_file_count": 2, "contract_count": 4}, nil)
	for _, r := range ok {
		if r.Violated {
			t.Errorf("%s violated at its floor", r.Name)
		}
	}

	low := CheckRatchets(m, map[string]int{"total_assertions": 7, "test_file_count": 2, "contract_count": 4}, nil)
	violated := false
	for _, r := range low {
		if r.Name == "total_assertions" && r.Violated {
			violated = true
		}
	}
	if !violated {
		t.Error("assertion decrease not reported as a violation")
	}
}

// TestBranchesTouchingDifferentFilesMergeCleanly is the regression test for
// busy repos: two branches that each update the entry of a different
// protected file, including adjacent entries, and add an entry, must merge
// with plain `git merge` and keep every change.
func TestBranchesTouchingDifferentFilesMergeCleanly(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	repo := t.TempDir()
	rebarDir := filepath.Join(repo, ".rebar")
	if err := os.MkdirAll(rebarDir, 0755); err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) error {
		out, err := testutil.TryGit(repo, args...)
		if err != nil {
			t.Logf("git %v: %s", args, out)
		}
		return err
	}
	update := func(path string, sha string, asserts int) {
		m, err := LoadManifest(rebarDir)
		if err != nil {
			t.Fatal(err)
		}
		m.Checksums[CategoryTests][path] = FileEntry{
			SHA256: sha, Role: "tester", RoleHMAC: sha + "-hmac",
			AssertCount: intPtr(asserts),
		}
		if err := m.Save(rebarDir); err != nil {
			t.Fatal(err)
		}
	}

	if err := git("init", "-q", "-b", "main"); err != nil {
		t.Fatal(err)
	}
	base := NewManifest("repo")
	base.GeneratedBy = "rebar init"
	for _, p := range []string{"a_test.go", "b_test.go", "c_test.go"} {
		base.Checksums[CategoryTests][p] = FileEntry{SHA256: p, Role: "tester", RoleHMAC: p, AssertCount: intPtr(1)}
	}
	if err := base.Save(rebarDir); err != nil {
		t.Fatal(err)
	}
	if git("add", ".") != nil || git("commit", "-q", "-m", "base") != nil {
		t.Fatal("base commit failed")
	}

	if git("checkout", "-q", "-b", "feature-a") != nil {
		t.Fatal("branch a")
	}
	update("a_test.go", "a2", 4)
	if git("commit", "-q", "-am", "a") != nil {
		t.Fatal("commit a")
	}

	if git("checkout", "-q", "-b", "feature-b", "main") != nil {
		t.Fatal("branch b")
	}
	update("b_test.go", "b2", 6)
	update("bb_test.go", "bb1", 2)
	if git("add", ".") != nil || git("commit", "-q", "-m", "b") != nil {
		t.Fatal("commit b")
	}

	if git("checkout", "-q", "main") != nil || git("merge", "-q", "--no-edit", "feature-a") != nil {
		t.Fatal("merge a")
	}
	if err := git("merge", "-q", "--no-edit", "feature-b"); err != nil {
		t.Fatalf("branches touching different files conflicted: %v", err)
	}

	merged, err := LoadManifest(rebarDir)
	if err != nil {
		t.Fatalf("merged manifest is not valid JSON: %v", err)
	}
	tests := merged.Checksums[CategoryTests]
	if tests["a_test.go"].SHA256 != "a2" || tests["b_test.go"].SHA256 != "b2" || tests["bb_test.go"].SHA256 != "bb1" {
		t.Fatalf("merge lost an update: %+v", tests)
	}
	if got := DerivedFloors(merged, nil)["total_assertions"]; got != 4+6+2+1 {
		t.Fatalf("merged total_assertions floor = %d, want 13", got)
	}
}

const v1Manifest = `{
  "schema_version": "1.0",
  "generated_at": "2026-01-02T03:04:05Z",
  "generated_by": "rebar init",
  "repo_id": "repo",
  "checksums": {
    "contracts": {
      "architecture/CONTRACT-A.1.0.md": {"sha256": "aa", "role": "architect", "role_hmac": "ha", "modified_at": "2026-02-03T04:05:06Z"},
      "architecture/CONTRACT-REGISTRY.md": {"sha256": "rr", "role": "architect", "role_hmac": "hr", "modified_at": "2026-02-03T04:05:06Z"}
    },
    "tests": {
      "tests/test_a.py": {"sha256": "tt", "role": "tester", "role_hmac": "ht", "modified_at": "2026-02-03T04:05:06Z", "assertion_count": 3}
    },
    "enforcement": {}
  }
}
`

func TestV1ManifestConvertsToOneLinePerEntry(t *testing.T) {
	m, err := ParseManifest(t.TempDir(), []byte(v1Manifest))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := m.Checksums[CategoryContracts]["architecture/CONTRACT-REGISTRY.md"]; ok {
		t.Fatal("the registry's entry survived the read: it is derived, not protected")
	}
	data, err := m.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	want := `{"schema_version":"2.0","repo_id":"repo","generated_at":"2026-01-02T03:04:05Z","generated_by":"rebar init"}

{"path":"architecture/CONTRACT-A.1.0.md","category":"contracts","sha256":"aa","role":"architect","role_hmac":"ha"}

{"path":"tests/test_a.py","category":"tests","sha256":"tt","role":"tester","role_hmac":"ht","assertion_count":3}
`
	if string(data) != want {
		t.Fatalf("schema 2.0 layout:\n%s\nwant:\n%s", data, want)
	}
	again, err := ParseManifest(t.TempDir(), data)
	if err != nil {
		t.Fatal(err)
	}
	data2, _ := again.Marshal()
	if string(data2) != string(data) {
		t.Fatalf("round trip changed the bytes:\n%s", data2)
	}
}

func TestParseManifestRejectsConflictsAndDuplicates(t *testing.T) {
	conflicted := "{\"schema_version\":\"2.0\",\"repo_id\":\"r\",\"generated_at\":\"2026-01-02T03:04:05Z\",\"generated_by\":\"rebar init\"}\n\n" +
		"<<<<<<< ours\n{\"path\":\"a\",\"category\":\"tests\",\"sha256\":\"1\",\"role\":\"t\",\"role_hmac\":\"\"}\n=======\n" +
		"{\"path\":\"a\",\"category\":\"tests\",\"sha256\":\"2\",\"role\":\"t\",\"role_hmac\":\"\"}\n>>>>>>> theirs\n"
	if _, err := ParseManifest(t.TempDir(), []byte(conflicted)); err != ErrConflictMarkers {
		t.Fatalf("conflict markers: err = %v", err)
	}
	dup := "{\"schema_version\":\"2.0\",\"repo_id\":\"r\",\"generated_at\":\"2026-01-02T03:04:05Z\",\"generated_by\":\"rebar init\"}\n\n" +
		"{\"path\":\"a\",\"category\":\"tests\",\"sha256\":\"1\",\"role\":\"t\",\"role_hmac\":\"\"}\n\n" +
		"{\"path\":\"a\",\"category\":\"tests\",\"sha256\":\"2\",\"role\":\"t\",\"role_hmac\":\"\"}\n"
	if _, err := ParseManifest(t.TempDir(), []byte(dup)); err == nil || !strings.Contains(err.Error(), "two entries") {
		t.Fatalf("duplicate entries: err = %v", err)
	}
	if _, err := ParseManifest(t.TempDir(), []byte(`{"schema_version":"3.0"}`)); err == nil {
		t.Fatal("unknown schema accepted")
	}
}

// The same path in two categories, and an entry in a category its location
// does not give it, make a manifest unreadable; only the registry in the
// contracts dir is derived (dropped).
func TestParseManifestCategories(t *testing.T) {
	hdr := "{\"schema_version\":\"2.0\",\"repo_id\":\"r\",\"generated_at\":\"2026-01-02T03:04:05Z\",\"generated_by\":\"rebar init\"}\n"
	entry := func(p, cat string) string {
		return "\n{\"path\":\"" + p + "\",\"category\":\"" + cat + "\",\"sha256\":\"1\",\"role\":\"t\",\"role_hmac\":\"\"}\n"
	}
	root := t.TempDir()

	twoCats := hdr + entry("tests/test_a.py", "contracts") + entry("tests/test_a.py", "tests")
	if _, err := ParseManifest(root, []byte(twoCats)); err == nil || !strings.Contains(err.Error(), "two entries") {
		t.Errorf("same path in two categories: err = %v", err)
	}
	v1 := `{"schema_version":"1.0","repo_id":"r","generated_at":"2026-01-02T03:04:05Z","generated_by":"x","checksums":{` +
		`"tests":{"tests/test_a.py":{"sha256":"1","role":"t","role_hmac":""}},` +
		`"contracts":{"tests/test_a.py":{"sha256":"1","role":"t","role_hmac":""}}}}`
	if _, err := ParseManifest(root, []byte(v1)); err == nil || !strings.Contains(err.Error(), "two entries") {
		t.Errorf("schema 1.0, same path in two categories: err = %v", err)
	}
	moved := hdr + entry("architecture/CONTRACT-A.1.0.md", "tests")
	if _, err := ParseManifest(root, []byte(moved)); err == nil || !strings.Contains(err.Error(), "category") {
		t.Errorf("a contract's entry in tests: err = %v", err)
	}
	// A path no rule classifies (config changed, say) is left to verify.
	if _, err := ParseManifest(root, []byte(hdr+entry("docs/notes.md", "contracts"))); err != nil {
		t.Errorf("unclassified path: err = %v", err)
	}

	m, err := ParseManifest(root, []byte(hdr+entry("architecture/CONTRACT-REGISTRY.md", "contracts")+entry("scripts/CONTRACT-REGISTRY.md", "enforcement")))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := m.Checksums[CategoryContracts]["architecture/CONTRACT-REGISTRY.md"]; ok {
		t.Error("the registry in the contracts dir was not dropped")
	}
	if _, ok := m.Checksums[CategoryEnforcement]["scripts/CONTRACT-REGISTRY.md"]; !ok {
		t.Error("a file named CONTRACT-REGISTRY.md outside the contracts dir was dropped")
	}
	if IsDerived(root, "docs/CONTRACT-REGISTRY.md") || !IsDerived(root, "architecture/CONTRACT-REGISTRY.md") {
		t.Error("IsDerived: only <contracts_dir>/CONTRACT-REGISTRY.md is derived")
	}
}

// Branches that change neighbouring entries merge with plain git (no merge
// driver, as a forge merge button merges); branches that change the same
// entry conflict on that one line.
func TestNeighbouringEntriesMergeSameEntryConflictsOnOneLine(t *testing.T) {
	repo := testutil.InitRepo(t)
	rebarDir := filepath.Join(repo, ".rebar")
	if err := os.MkdirAll(rebarDir, 0755); err != nil {
		t.Fatal(err)
	}
	set := func(path, sha string) {
		m, err := LoadManifest(rebarDir)
		if err != nil {
			t.Fatal(err)
		}
		m.Checksums[CategoryContracts][path] = FileEntry{SHA256: sha, Role: "architect", RoleHMAC: sha + "-hmac"}
		if err := m.Save(rebarDir); err != nil {
			t.Fatal(err)
		}
	}
	base := NewManifest("repo")
	for _, p := range []string{"c/A.md", "c/B.md", "c/C.md"} {
		base.Checksums[CategoryContracts][p] = FileEntry{SHA256: p, Role: "architect"}
	}
	if err := base.Save(rebarDir); err != nil {
		t.Fatal(err)
	}
	testutil.Git(t, repo, "add", ".")
	testutil.Git(t, repo, "commit", "-q", "-m", "base")

	testutil.Git(t, repo, "checkout", "-q", "-b", "x")
	set("c/A.md", "a2")
	set("c/AA.md", "aa1") // a new entry right after A, in the A|B gap
	testutil.Git(t, repo, "add", ".")
	testutil.Git(t, repo, "commit", "-q", "-m", "x")

	testutil.Git(t, repo, "checkout", "-q", "-b", "y", "main")
	set("c/B.md", "b2") // the neighbour of A and of AA
	set("c/BB.md", "bb1")
	testutil.Git(t, repo, "add", ".")
	testutil.Git(t, repo, "commit", "-q", "-m", "y")

	if out, err := testutil.TryGit(repo, "merge", "--no-edit", "x"); err != nil {
		t.Fatalf("neighbouring entries conflicted under plain git: %s", out)
	}
	m, err := LoadManifest(rebarDir)
	if err != nil {
		t.Fatalf("merged manifest does not parse: %v", err)
	}
	got := m.Checksums[CategoryContracts]
	if got["c/A.md"].SHA256 != "a2" || got["c/B.md"].SHA256 != "b2" || got["c/AA.md"].SHA256 != "aa1" || got["c/BB.md"].SHA256 != "bb1" {
		t.Fatalf("merge lost an update: %+v", got)
	}

	testutil.Git(t, repo, "checkout", "-q", "-b", "w", "main")
	set("c/A.md", "a4")
	testutil.Git(t, repo, "commit", "-q", "-am", "w")
	testutil.Git(t, repo, "checkout", "-q", "-b", "z", "main")
	set("c/A.md", "a3")
	testutil.Git(t, repo, "commit", "-q", "-am", "z")
	out, err := testutil.TryGit(repo, "merge", "--no-edit", "w")
	if err == nil {
		t.Fatal("two edits of the same entry merged")
	}
	if !strings.Contains(out, "CONFLICT (content): Merge conflict in .rebar/integrity.json") {
		t.Fatalf("merge output: %s", out)
	}
	data, _ := os.ReadFile(ManifestPath(rebarDir))
	conflict := strings.SplitN(strings.SplitN(string(data), "<<<<<<<", 2)[1], ">>>>>>>", 2)[0]
	if n := strings.Count(conflict, `"path":`); n != 2 {
		t.Fatalf("the conflict holds %d entry lines, want 2 (one per side):\n%s", n, data)
	}
}
