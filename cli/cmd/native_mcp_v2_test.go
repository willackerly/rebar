package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/willackerly/rebar/cli/internal/testutil"
)

// TestMCPv2CollapsedAndReadOnlyTools exercises the default CONTRACT:S3-MCP-SERVER.2.0
// stdio surface end-to-end: collapsed 5-tool tools/list, collapsed ask(),
// transparent legacy ask_<repo>_<role> alias, rebar_practice_read,
// rebar_gate_checklist, rebar_audit, and read-only rebar_check (verifying zero
// files are written into the target repo).
func TestMCPv2CollapsedAndReadOnlyTools(t *testing.T) {
	repos, stub := mcpFixture(t)
	// Make web a minimal valid rebar repo so rebar_audit and rebar_check run cleanly.
	webDir := filepath.Join(repos, "web")
	testutil.WriteFile(t, webDir, ".rebarrc", "tier = 1\n")
	testutil.WriteFile(t, webDir, ".rebar-version", releaseVersion+"\n")
	testutil.WriteFile(t, webDir, "README.md", "# web\n> **rebar "+releaseVersion+"** | **Tier 1: PARTIAL**\n")
	testutil.WriteFile(t, webDir, "architecture/CONTRACT-API.1.0.md", "# API\n\n## Why this exists\nx\n## Who needs this\nx\n## Scenarios\nx\n")

	steps := []mcpStep{
		{`{"jsonrpc":"2.0","method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"t","version":"1"}},"id":1}`, true},
		{`{"jsonrpc":"2.0","method":"notifications/initialized"}`, false},
		{`{"jsonrpc":"2.0","method":"tools/list","id":2}`, true},
		{`{"jsonrpc":"2.0","method":"tools/call","params":{"name":"ask","arguments":{"repo":"web","role":"architect","question":"Why?"}},"id":3}`, true},
		{`{"jsonrpc":"2.0","method":"tools/call","params":{"name":"ask_web_architect","arguments":{"question":"Legacy?"}},"id":4}`, true},
		{`{"jsonrpc":"2.0","method":"tools/call","params":{"name":"rebar_practice_read","arguments":{"name":"ux-restraint"}},"id":5}`, true},
		{`{"jsonrpc":"2.0","method":"tools/call","params":{"name":"rebar_gate_checklist","arguments":{"archetype":"bundle"}},"id":6}`, true},
		{`{"jsonrpc":"2.0","method":"tools/call","params":{"name":"rebar_audit","arguments":{"repo":"web"}},"id":7}`, true},
		{`{"jsonrpc":"2.0","method":"tools/call","params":{"name":"rebar_check","arguments":{"repo":"web","pre_commit":true}},"id":8}`, true},
	}

	env := mcpEnv(t, "REBAR_ROOT="+testutil.RebarSource(t))
	transcript, stderr, code := mcpConverse(t, []string{testBinary(t), "mcp", "serve", "--stdio", "--repos-dir", repos, "--ask-bin", stub}, env, steps)
	if code != 0 {
		t.Fatalf("mcp serve v2 exit %d:\n%s\nstderr:\n%s", code, transcript, stderr)
	}

	replies := map[int]map[string]any{}
	for _, line := range strings.Split(transcript, "\n") {
		raw, ok := strings.CutPrefix(line, "< ")
		if !ok {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(raw), &m); err != nil {
			t.Fatalf("decode %q: %v", raw, err)
		}
		if idf, ok := m["id"].(float64); ok {
			replies[int(idf)] = m
		}
	}

	// id 2: tools/list must have exactly 5 collapsed read-only tools.
	tools, _ := jsonPath(replies[2], "result", "tools").([]any)
	if len(tools) != 5 {
		t.Fatalf("default tools/list count = %d, want 5:\n%s", len(tools), transcript)
	}

	toolText := func(reply map[string]any) string {
		items, _ := jsonPath(reply, "result", "content").([]any)
		if len(items) == 0 {
			return ""
		}
		s, _ := jsonPath(items[0], "text").(string)
		return s
	}

	// id 3: collapsed ask() routed cleanly.
	if text := toolText(replies[3]); !strings.Contains(text, "answer from web") {
		t.Errorf("id 3 ask() unexpected: %v", replies[3])
	}

	// id 4: legacy ask_web_architect alias still works transparently in collapsed mode.
	if text := toolText(replies[4]); !strings.Contains(text, "answer from web") {
		t.Errorf("id 4 legacy alias unexpected: %v", replies[4])
	}

	// id 5: rebar_practice_read returned ux-restraint.
	if text := toolText(replies[5]); !strings.Contains(text, "UX Restraint") {
		t.Errorf("id 5 practice_read unexpected: %v", replies[5])
	}

	// id 6: rebar_gate_checklist returned bundle air-gap gates.
	if text := toolText(replies[6]); !strings.Contains(text, "Topological Air-Gap") {
		t.Errorf("id 6 gate_checklist unexpected: %v", replies[6])
	}

	// id 7: rebar_audit returned compliance score.
	if text := toolText(replies[7]); !strings.Contains(text, "REBAR Compliance") {
		t.Errorf("id 7 rebar_audit unexpected: %v", replies[7])
	}

	// id 8: rebar_check ran read-only and did NOT write STEWARD_REPORT.md.
	if text := toolText(replies[8]); !strings.Contains(text, "Pre-commit checks") {
		t.Errorf("id 8 rebar_check unexpected: %v", replies[8])
	}
	if _, err := os.Stat(filepath.Join(webDir, "STEWARD_REPORT.md")); err == nil {
		t.Errorf("rebar_check must be read-only: STEWARD_REPORT.md was created in %s", webDir)
	}
}
