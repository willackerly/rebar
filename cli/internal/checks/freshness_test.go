package checks

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/willackerly/rebar/cli/internal/testutil"
)

func TestFreshnessSourceExcludeDirs(t *testing.T) {
	clearSettings(t)
	defer func() { now = time.Now }()
	at, _ := time.ParseInLocation("2006-01-02 15:04:05", "2026-12-07 12:00:00", time.Local)
	now = func() time.Time { return at }

	t.Run("default excludes vendor, dist, node_modules, .git, .claude", func(t *testing.T) {
		root := t.TempDir()
		testutil.WriteFile(t, root, "README.md", "freshness: 2026-12-07\n")
		testutil.WriteFile(t, root, "vendor/dapple/QUICKCONTEXT.md", "last-synced: 2020-01-01\n")
		testutil.WriteFile(t, root, "dist/BUILD.md", "freshness: 2020-01-01\n")
		testutil.WriteFile(t, root, "node_modules/pkg/README.md", "freshness: 2020-01-01\n")
		testutil.WriteFile(t, root, ".claude/worktrees/w1/QUICKCONTEXT.md", "last-synced: 2020-01-01\n")
		testutil.WriteFile(t, root, "sub/.git/INFO.md", "freshness: 2020-01-01\n")

		var out bytes.Buffer
		code := runFreshness(&Context{Root: root, Stdout: &out, Stderr: &out}, nil)
		if code != 0 {
			t.Fatalf("exit %d, want 0:\n%s", code, out.String())
		}
		if !strings.Contains(out.String(), "Checked 1 docs with currency markers (freshness:/last-synced:), 0 stale") {
			t.Errorf("unexpected output:\n%s", out.String())
		}
	})

	t.Run("configured path excludes skip submodules and worktrees without skipping siblings", func(t *testing.T) {
		root := t.TempDir()
		testutil.WriteFile(t, root, ".rebarrc", "tier = 2\nsource_exclude_dirs = node_modules vendor/dapple/ rig/pins/\n")
		testutil.WriteFile(t, root, "README.md", "freshness: 2026-12-07\n")
		testutil.WriteFile(t, root, "vendor/dapple/QUICKCONTEXT.md", "last-synced: 2020-01-01\n")
		testutil.WriteFile(t, root, "rig/pins/wt1/QUICKCONTEXT.md", "last-synced: 2020-01-01\n")
		testutil.WriteFile(t, root, "rig/README.md", "freshness: 2020-01-01\n")
		testutil.WriteFile(t, root, "vendor/local/README.md", "freshness: 2020-01-01\n")

		var out bytes.Buffer
		code := runFreshness(&Context{Root: root, Stdout: &out, Stderr: &out}, nil)
		if code != 1 {
			t.Fatalf("exit %d, want 1:\n%s", code, out.String())
		}
		got := out.String()
		if strings.Contains(got, "vendor/dapple") || strings.Contains(got, "rig/pins") {
			t.Errorf("excluded paths leaked into freshness output:\n%s", got)
		}
		if !strings.Contains(got, "./rig/README.md") || !strings.Contains(got, "./vendor/local/README.md") {
			t.Errorf("expected non-excluded siblings to be flagged:\n%s", got)
		}
		if !strings.Contains(got, "Checked 3 docs with currency markers (freshness:/last-synced:), 2 stale") {
			t.Errorf("unexpected summary:\n%s", got)
		}
	})

	t.Run("subdirectory workdir still honors repo-relative path excludes", func(t *testing.T) {
		root := t.TempDir()
		testutil.WriteFile(t, root, ".rebarrc", "tier = 2\nsource_exclude_dirs = rig/pins/\n")
		testutil.WriteFile(t, root, "rig/README.md", "freshness: 2026-12-07\n")
		testutil.WriteFile(t, root, "rig/pins/wt1/STALE.md", "freshness: 2020-01-01\n")

		var out bytes.Buffer
		code := runFreshness(&Context{Root: root, Dir: filepath.Join(root, "rig"), Stdout: &out, Stderr: &out}, nil)
		if code != 0 {
			t.Fatalf("exit %d, want 0:\n%s", code, out.String())
		}
		if !strings.Contains(out.String(), "Checked 1 docs with currency markers (freshness:/last-synced:), 0 stale") {
			t.Errorf("unexpected output:\n%s", out.String())
		}
	})
}

func TestFreshnessImmutableTTLAndOnRefChange(t *testing.T) {
	clearSettings(t)
	defer func() { now = time.Now }()
	at, _ := time.ParseInLocation("2006-01-02 15:04:05", "2026-12-20 12:00:00", time.Local)
	now = func() time.Time { return at }

	t.Run("immutable and per-doc freshness-ttl honored", func(t *testing.T) {
		root := t.TempDir()
		testutil.WriteFile(t, root, ".rebarrc", "tier = 2\n")
		testutil.WriteFile(t, root, "ADR.md", "<!-- freshness: immutable -->\nlast-synced: 2020-01-01\n")
		testutil.WriteFile(t, root, "POSTMORTEM.md", "<!-- freshness-ttl: immutable -->\nfreshness: 2020-01-01\n")
		testutil.WriteFile(t, root, "LONGTTL.md", "<!-- freshness-ttl: 90d -->\nfreshness: 2026-10-15\n")
		testutil.WriteFile(t, root, "EXPIRED.md", "<!-- freshness-ttl: 30d -->\nfreshness: 2026-10-15\n")

		var out bytes.Buffer
		code := runFreshness(&Context{Root: root, Stdout: &out, Stderr: &out}, nil)
		if code != 1 {
			t.Fatalf("exit %d, want 1:\n%s", code, out.String())
		}
		got := out.String()
		if strings.Contains(got, "ADR.md") || strings.Contains(got, "POSTMORTEM.md") || strings.Contains(got, "LONGTTL.md") {
			t.Errorf("immutable/90d docs should not be stale:\n%s", got)
		}
		if !strings.Contains(got, "STALE") || !strings.Contains(got, "./EXPIRED.md") {
			t.Errorf("expected EXPIRED.md to be stale:\n%s", got)
		}
	})

	t.Run("on-ref-change passes on resting repo and inbox-only churn, fails after code commit", func(t *testing.T) {
		root := testutil.InitRepo(t)
		testutil.WriteFile(t, root, ".rebarrc", "tier = 2\nfreshness_mode = on-ref-change\n")
		testutil.WriteFile(t, root, "QUICKCONTEXT.md", "last-synced: 2026-01-01\n")
		testutil.Git(t, root, "add", ".")
		testutil.Git(t, root, "commit", "-m", "init")

		// Resting repo: 0 commits after doc -> not stale.
		var out bytes.Buffer
		if code := runFreshness(&Context{Root: root, Stdout: &out, Stderr: &out}, nil); code != 0 {
			t.Fatalf("resting repo should pass under on-ref-change (exit %d):\n%s", code, out.String())
		}

		// Inbox-only churn: still not stale.
		testutil.WriteFile(t, root, "inbox/2026-12-20-peer-FYI-hello.md", "# memo\n")
		testutil.Git(t, root, "add", "inbox/")
		testutil.Git(t, root, "commit", "-m", "inbox memo")
		out.Reset()
		if code := runFreshness(&Context{Root: root, Stdout: &out, Stderr: &out}, nil); code != 0 {
			t.Fatalf("inbox-only commit should not trigger staleness (exit %d):\n%s", code, out.String())
		}

		// Real code commit: now stale because calendar age > 14d AND non-inbox files changed.
		testutil.WriteFile(t, root, "src/app.go", "package src\n")
		testutil.Git(t, root, "add", "src/")
		testutil.Git(t, root, "commit", "-m", "feat: code change")
		out.Reset()
		if code := runFreshness(&Context{Root: root, Stdout: &out, Stderr: &out}, nil); code != 1 {
			t.Fatalf("code commit after stale doc should fail (exit %d):\n%s", code, out.String())
		}
		if !strings.Contains(out.String(), "./QUICKCONTEXT.md") {
			t.Errorf("expected QUICKCONTEXT.md to be flagged stale:\n%s", out.String())
		}
	})
}
