package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/willackerly/rebar/cli/internal/testutil"
)

func TestSyncSkills(t *testing.T) {
	dir := t.TempDir()
	// Custom non-rebar skill must never be modified or removed.
	testutil.WriteFile(t, dir, "custom-team-skill/SKILL.md", "# custom\n")

	var out bytes.Buffer
	// --check reports drift before syncing.
	code, err := runSyncSkills(dir, true, false, &out)
	if err != nil {
		t.Fatal(err)
	}
	if code != 1 || !strings.Contains(out.String(), "rebar-prove-real-use/SKILL.md") || !strings.Contains(out.String(), "rebar-ux-restraint/SKILL.md") {
		t.Fatalf("expected drift including new skills, got code=%d:\n%s", code, out.String())
	}

	// Sync installs all REBAR-managed skills.
	out.Reset()
	code, err = runSyncSkills(dir, false, false, &out)
	if err != nil || code != 0 {
		t.Fatalf("sync failed code=%d err=%v:\n%s", code, err, out.String())
	}

	// Second --check passes cleanly.
	out.Reset()
	code, err = runSyncSkills(dir, true, false, &out)
	if err != nil || code != 0 {
		t.Fatalf("post-sync --check failed code=%d err=%v:\n%s", code, err, out.String())
	}

	// Custom skill preserved intact.
	gotCustom, err := os.ReadFile(filepath.Join(dir, "custom-team-skill", "SKILL.md"))
	if err != nil || string(gotCustom) != "# custom\n" {
		t.Fatalf("custom skill altered: %q err=%v", gotCustom, err)
	}

	// Modify one managed skill -> --check catches drift, re-sync repairs it.
	testutil.WriteFile(t, dir, "rebar-prove-real-use/SKILL.md", "stale\n")
	out.Reset()
	code, err = runSyncSkills(dir, true, false, &out)
	if err != nil || code != 1 || !strings.Contains(out.String(), "DRIFT    rebar-prove-real-use/SKILL.md") {
		t.Fatalf("expected DRIFT on stale managed skill, got code=%d:\n%s", code, out.String())
	}
	out.Reset()
	code, err = runSyncSkills(dir, false, false, &out)
	if err != nil || code != 0 || !strings.Contains(out.String(), "UPDATED  rebar-prove-real-use/SKILL.md") {
		t.Fatalf("re-sync failed code=%d err=%v:\n%s", code, err, out.String())
	}
}
