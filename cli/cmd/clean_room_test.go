package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/willackerly/rebar/cli/internal/testutil"
)

func TestCleanRoomSmoke(t *testing.T) {
	t.Run("runs clean_room_cmd against exported HEAD with isolated HOME", func(t *testing.T) {
		root := testutil.InitRepo(t)
		// Committed clean_room_cmd verifies both git archive export and isolated HOME.
		testutil.WriteFile(t, root, ".rebarrc", "tier = 1\nclean_room_cmd = test -f tracked.txt && test ! -f untracked-secret.txt && test ! -d .git\n")
		testutil.WriteFile(t, root, "tracked.txt", "ok\n")
		testutil.Git(t, root, "add", ".rebarrc", "tracked.txt")
		testutil.Git(t, root, "commit", "-m", "init")
		// Untracked dev-host file must NOT appear in clean-room export.
		testutil.WriteFile(t, root, "untracked-secret.txt", "local-only\n")

		var out bytes.Buffer
		if code := runCleanRoom(root, &out, &out); code != 0 {
			t.Fatalf("runCleanRoom exit %d:\n%s", code, out.String())
		}
		if !strings.Contains(out.String(), "Clean-room smoke: PASS") {
			t.Errorf("expected PASS message:\n%s", out.String())
		}
	})

	t.Run("fails when clean_room_cmd relies on untracked local state", func(t *testing.T) {
		root := testutil.InitRepo(t)
		testutil.WriteFile(t, root, ".rebarrc", "tier = 1\nclean_room_cmd = test -f only-on-dev-host.env\n")
		testutil.Git(t, root, "add", ".rebarrc")
		testutil.Git(t, root, "commit", "-m", "init")
		testutil.WriteFile(t, root, "only-on-dev-host.env", "SECRET=1\n")

		var out bytes.Buffer
		if code := runCleanRoom(root, &out, &out); code == 0 {
			t.Fatalf("expected clean-room failure when relying on untracked file:\n%s", out.String())
		}
	})
}

func TestEnablePublicHygieneInRC(t *testing.T) {
	t.Run("creates .rebarrc when missing", func(t *testing.T) {
		root := t.TempDir()
		if err := enablePublicHygieneInRC(root); err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(filepath.Join(root, ".rebarrc"))
		if err != nil {
			t.Fatal(err)
		}
		got := string(raw)
		if !strings.Contains(got, "checks_enable = check-hygiene") {
			t.Errorf("unexpected .rebarrc:\n%s", got)
		}
	})

	t.Run("appends idempotently to existing checks_enable", func(t *testing.T) {
		root := t.TempDir()
		testutil.WriteFile(t, root, ".rebarrc", "tier = 2\nchecks_enable = check-ground-truth\n")
		if err := enablePublicHygieneInRC(root); err != nil {
			t.Fatal(err)
		}
		if err := enablePublicHygieneInRC(root); err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(filepath.Join(root, ".rebarrc"))
		if err != nil {
			t.Fatal(err)
		}
		got := string(raw)
		if strings.Count(got, "check-hygiene") != 1 {
			t.Errorf("expected exactly one check-hygiene entry:\n%s", got)
		}
		if !strings.Contains(got, "check-ground-truth check-hygiene") {
			t.Errorf("existing entry lost:\n%s", got)
		}
	})
}
