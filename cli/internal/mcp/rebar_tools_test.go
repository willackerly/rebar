package mcp

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestCollapsedMCPToolsReadOnlyAndSecurityInvariant(t *testing.T) {
	// Create 25 repos x 5 roles = 125 agents to prove 100+ ask_* tools collapse
	// cleanly into 5 strictly read-only tools.
	root := t.TempDir()
	practicesDir := filepath.Join(root, "practices")
	if err := os.MkdirAll(practicesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(practicesDir, "ux-restraint.md"), []byte("# UX Restraint\n1 JTBD <5s.\n"), 0o644)
	os.WriteFile(filepath.Join(practicesDir, "airgap-verification.md"), []byte("# Air-Gap\nTopological isolation.\n"), 0o644)

	reg := NewRegistry("t", io.Discard, io.Discard, true)
	roles := []string{"architect", "product", "englead", "steward", "tester"}
	for i := 0; i < 25; i++ {
		repoName := "repo-" + string(rune('a'+i))
		repoPath := filepath.Join(root, "repos", repoName)
		for _, role := range roles {
			p := filepath.Join(repoPath, "agents", role, "AGENT.md")
			os.MkdirAll(filepath.Dir(p), 0o755)
			os.WriteFile(p, []byte("# "+role+"\n"), 0o644)
		}
		reg.AddRepo(repoName, repoPath)
	}
	if got := len(reg.Agents()); got != 125 {
		t.Fatalf("expected 125 agents, got %d", got)
	}

	s := &Server{Registry: reg, PracticesDir: practicesDir}
	srv, err := s.NewMCPServer()
	if err != nil {
		t.Fatalf("NewMCPServer: %v", err)
	}

	// Connect an in-memory MCP client to inspect tools/list and invoke tools.
	ct, st := sdk.NewInMemoryTransports()
	ctx := context.Background()
	ss, err := srv.Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	client := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "1"}, nil)
	cs, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()

	listRes, err := cs.ListTools(ctx, &sdk.ListToolsParams{})
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	var gotNames []string
	forbiddenSubstrings := []string{"write", "edit", "merge", "deploy", "commit", "push", "approve", "go_", "delete"}
	for _, tool := range listRes.Tools {
		gotNames = append(gotNames, tool.Name)
		// HARD SECURITY INVARIANT: every tool must be in strict ReadOnlyToolNames,
		// have ReadOnlyHint=true and DestructiveHint=false, and zero write/GO names.
		if !slices.Contains(ReadOnlyToolNames, tool.Name) {
			t.Errorf("unexpected tool outside ReadOnlyToolNames: %q", tool.Name)
		}
		if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint || tool.Annotations.DestructiveHint == nil || *tool.Annotations.DestructiveHint {
			t.Errorf("tool %q lacks strict ReadOnlyHint=true / DestructiveHint=false annotations", tool.Name)
		}
		low := strings.ToLower(tool.Name)
		for _, bad := range forbiddenSubstrings {
			if strings.Contains(low, bad) {
				t.Errorf("tool %q violates zero-write/GO invariant (matched %q)", tool.Name, bad)
			}
		}
	}
	slices.Sort(gotNames)
	wantNames := append([]string{}, ReadOnlyToolNames...)
	slices.Sort(wantNames)
	if !slices.Equal(gotNames, wantNames) {
		t.Fatalf("tools/list = %v, want exact collapsed 5 tools %v", gotNames, wantNames)
	}

	// Test rebar_practice_read list, valid read, and path-traversal rejection.
	res, err := cs.CallTool(ctx, &sdk.CallToolParams{Name: "rebar_practice_read", Arguments: map[string]any{"name": "list"}})
	if err != nil || res.IsError {
		t.Fatalf("practice list failed: err=%v res=%+v", err, res)
	}
	listText := res.Content[0].(*sdk.TextContent).Text
	if !strings.Contains(listText, "ux-restraint") || !strings.Contains(listText, "airgap-verification") {
		t.Errorf("practice list missing docs:\n%s", listText)
	}

	res, err = cs.CallTool(ctx, &sdk.CallToolParams{Name: "rebar_practice_read", Arguments: map[string]any{"name": "ux-restraint"}})
	if err != nil || res.IsError || !strings.Contains(res.Content[0].(*sdk.TextContent).Text, "1 JTBD <5s") {
		t.Fatalf("practice read failed: err=%v res=%+v", err, res)
	}

	res, err = cs.CallTool(ctx, &sdk.CallToolParams{Name: "rebar_practice_read", Arguments: map[string]any{"name": "../etc/passwd"}})
	if err == nil && !res.IsError {
		t.Fatalf("path traversal must fail closed: %+v", res)
	}

	// Test rebar_gate_checklist for ui, all, and invalid archetype.
	res, err = cs.CallTool(ctx, &sdk.CallToolParams{Name: "rebar_gate_checklist", Arguments: map[string]any{"archetype": "ui"}})
	if err != nil || res.IsError {
		t.Fatalf("gate checklist ui failed: err=%v res=%+v", err, res)
	}
	uiText := res.Content[0].(*sdk.TextContent).Text
	if !strings.Contains(uiText, "Dual Visual Review Gate") || !strings.Contains(uiText, "Survived a day") {
		t.Errorf("gate checklist ui missing expected guidance:\n%s", uiText)
	}

	res, err = cs.CallTool(ctx, &sdk.CallToolParams{Name: "rebar_gate_checklist", Arguments: map[string]any{"archetype": "bogus"}})
	if err == nil && !res.IsError {
		t.Fatalf("invalid archetype must fail: %+v", res)
	}

	// Test unregistered repo rejected by rebar_audit and rebar_check.
	for _, toolName := range []string{"rebar_audit", "rebar_check"} {
		res, err = cs.CallTool(ctx, &sdk.CallToolParams{Name: toolName, Arguments: map[string]any{"repo": "/etc"}})
		if err == nil && !res.IsError {
			t.Errorf("%s must reject unregistered path: %+v", toolName, res)
		}
	}

	// Test rewriteCollapsedCall transparently maps legacy ask_<repo>_<role> calls.
	rawArgs, _ := json.Marshal(map[string]any{"question": "Why?", "verbose": true})
	p := &sdk.CallToolParamsRaw{Name: "ask_REPO-A_ARCHITECT", Arguments: rawArgs}
	s.rewriteCollapsedCall(p)
	if p.Name != "ask" {
		t.Fatalf("rewriteCollapsedCall Name = %q, want ask", p.Name)
	}
	var gotMap map[string]any
	if err := json.Unmarshal(p.Arguments, &gotMap); err != nil {
		t.Fatal(err)
	}
	if gotMap["repo"] != "repo-a" || gotMap["role"] != "architect" || gotMap["question"] != "Why?" {
		t.Fatalf("rewriteCollapsedCall args = %v", gotMap)
	}
}
