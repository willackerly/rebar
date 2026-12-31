package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// ReadOnlyToolNames is the strict allowlist of tools exposed in default
// collapsed MCP mode (CONTRACT:S3-MCP-SERVER.2.0).
//
// HARD SECURITY INVARIANT: ZERO write, commit, merge, deploy, file-edit,
// or human-approval (GO) tools are ever registered on the MCP server.
var ReadOnlyToolNames = []string{
	"ask",
	"rebar_practice_read",
	"rebar_gate_checklist",
	"rebar_audit",
	"rebar_check",
}

// DeterministicToolTimeout bounds deterministic rebar_audit / rebar_check calls.
var DeterministicToolTimeout = 60 * time.Second

var (
	collapsedAskSchema = json.RawMessage(`{"type": "object", "properties": {` +
		`"repo": {"type": "string", "description": "Repository name from the registry (case-insensitive)"}, ` +
		`"role": {"type": "string", "description": "Agent role in that repository (e.g. architect, product, englead, steward, tester, merger)"}, ` +
		`"question": {"type": "string", "description": "Question to ask the agent"}, ` +
		`"verbose": {"type": "boolean", "description": "Request verbose response with rationale", "default": false}}, ` +
		`"required": ["repo", "role", "question"]}`)

	practiceReadSchema = json.RawMessage(`{"type": "object", "properties": {` +
		`"name": {"type": "string", "description": "Practice document name without .md (e.g. 'ux-restraint', 'test-fidelity', 'airgap-verification', 'publication-red-team'), or 'list' to enumerate all available practices"}}, ` +
		`"required": ["name"]}`)

	gateChecklistSchema = json.RawMessage(`{"type": "object", "properties": {` +
		`"archetype": {"type": "string", "description": "Repository archetype: service | ui | crypto | document | research | embedded | visual3d | bundle | all"}}, ` +
		`"required": ["archetype"]}`)

	rebarAuditSchema = json.RawMessage(`{"type": "object", "properties": {` +
		`"repo": {"type": "string", "description": "Registered repository name to audit (read-only)"}}, ` +
		`"required": ["repo"]}`)

	rebarCheckSchema = json.RawMessage(`{"type": "object", "properties": {` +
		`"repo": {"type": "string", "description": "Registered repository name to check (read-only; runs with SKIP_STEWARD=1 so no report files are mutated)"}, ` +
		`"pre_commit": {"type": "boolean", "description": "Run fast pre-commit checks instead of the full suite", "default": false}}, ` +
		`"required": ["repo"]}`)
)

type collapsedAskInput struct {
	Repo     string `json:"repo"`
	Role     string `json:"role"`
	Question string `json:"question"`
	Verbose  bool   `json:"verbose"`
}

type practiceReadInput struct {
	Name string `json:"name"`
}

type gateChecklistInput struct {
	Archetype string `json:"archetype"`
}

type rebarAuditInput struct {
	Repo string `json:"repo"`
}

type rebarCheckInput struct {
	Repo      string `json:"repo"`
	PreCommit bool   `json:"pre_commit"`
}

func boolPtr(b bool) *bool { return &b }

func readOnlyAnnotations() *sdk.ToolAnnotations {
	return &sdk.ToolAnnotations{
		ReadOnlyHint:    true,
		DestructiveHint: boolPtr(false),
		IdempotentHint:  true,
		OpenWorldHint:   boolPtr(false),
	}
}

func (s *Server) registerCollapsedTools(srv *sdk.Server) {
	askAnn := &sdk.ToolAnnotations{
		ReadOnlyHint:    true,
		DestructiveHint: boolPtr(false),
		OpenWorldHint:   boolPtr(false),
	}
	sdk.AddTool(srv, &sdk.Tool{
		Name:        "ask",
		Description: s.collapsedAskDescription(),
		InputSchema: collapsedAskSchema,
		Annotations: askAnn,
	}, s.collapsedAskTool())

	sdk.AddTool(srv, &sdk.Tool{
		Name:        "rebar_practice_read",
		Description: "Read a canonical REBAR practice document (read-only, zero LLM cost). Pass 'list' to list all available practice names, or a practice name such as 'ux-restraint', 'test-fidelity', 'airgap-verification', or 'publication-red-team'.",
		InputSchema: practiceReadSchema,
		Annotations: readOnlyAnnotations(),
	}, s.practiceReadTool())

	sdk.AddTool(srv, &sdk.Tool{
		Name:        "rebar_gate_checklist",
		Description: "Return the exact 3 mandatory high-ROI Red-Team gates, explicit low-ROI skip list, and 4-rung verification receipt standard for a repository archetype (service | ui | crypto | document | research | embedded | visual3d | bundle | all). Read-only, zero LLM cost.",
		InputSchema: gateChecklistSchema,
		Annotations: readOnlyAnnotations(),
	}, s.gateChecklistTool())

	sdk.AddTool(srv, &sdk.Tool{
		Name:        "rebar_audit",
		Description: "Run `rebar audit` (read-only compliance scorecard) against a repository registered on this MCP server. Zero LLM cost; never writes files.",
		InputSchema: rebarAuditSchema,
		Annotations: readOnlyAnnotations(),
	}, s.rebarAuditTool())

	sdk.AddTool(srv, &sdk.Tool{
		Name:        "rebar_check",
		Description: "Run `rebar check --quiet-pass` (or `--pre-commit`) in strictly read-only mode (SKIP_STEWARD=1 so no report files are modified) against a repository registered on this MCP server. Zero LLM cost.",
		InputSchema: rebarCheckSchema,
		Annotations: readOnlyAnnotations(),
	}, s.rebarCheckTool())
}

func (s *Server) collapsedAskDescription() string {
	agents := s.Registry.Agents()
	repoRoles := map[string][]string{}
	var repos []string
	for _, a := range agents {
		if _, ok := repoRoles[a.Repo]; !ok {
			repos = append(repos, a.Repo)
		}
		repoRoles[a.Repo] = append(repoRoles[a.Repo], a.Role)
	}
	slices.Sort(repos)
	const maxListed = 12
	var summary []string
	for i, r := range repos {
		if i >= maxListed {
			summary = append(summary, fmt.Sprintf("... (+%d more repos)", len(repos)-maxListed))
			break
		}
		roles := repoRoles[r]
		slices.Sort(roles)
		summary = append(summary, fmt.Sprintf("%s(%s)", r, strings.Join(roles, ",")))
	}
	return fmt.Sprintf("Query a persistent REBAR role agent (read-only interrogation; %d repos, %d agents). Replaces per-agent ask_<repo>_<role> tools. Available: %s.",
		len(repos), len(agents), strings.Join(summary, "; "))
}

func (s *Server) collapsedAskTool() sdk.ToolHandlerFor[collapsedAskInput, any] {
	return func(ctx context.Context, _ *sdk.CallToolRequest, in collapsedAskInput) (*sdk.CallToolResult, any, error) {
		if strings.TrimSpace(in.Repo) == "" {
			return nil, nil, errors.New("repo is required")
		}
		if strings.TrimSpace(in.Role) == "" {
			return nil, nil, errors.New("role is required")
		}
		if strings.TrimSpace(in.Question) == "" {
			return nil, nil, errors.New("Question required")
		}
		canonRepo := s.Registry.ResolveRepo(in.Repo)
		if canonRepo == "" {
			return nil, nil, fmt.Errorf("unknown repo %q (registered: %s)", in.Repo, strings.Join(s.registeredRepos(), ", "))
		}
		canonRole := s.Registry.ResolveRole(canonRepo, in.Role)
		if canonRole == "" {
			return nil, nil, fmt.Errorf("unknown role %q in repo %q (available: %s)", in.Role, canonRepo, strings.Join(s.registeredRoles(canonRepo), ", "))
		}
		release, ok := s.acquire()
		if !ok {
			return nil, nil, errors.New(busyMessage(s.MaxAsks))
		}
		defer release()
		answer, errText := s.ExecuteAsk(ctx, canonRepo, canonRole, in.Question, in.Verbose)
		if errText != "" {
			return nil, nil, errors.New(errText)
		}
		return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: answer}}}, nil, nil
	}
}

func (s *Server) registeredRepos() []string {
	seen := map[string]bool{}
	var out []string
	for _, a := range s.Registry.Agents() {
		if !seen[a.Repo] {
			seen[a.Repo] = true
			out = append(out, a.Repo)
		}
	}
	slices.Sort(out)
	return out
}

func (s *Server) registeredRoles(repo string) []string {
	var out []string
	for _, a := range s.Registry.Agents() {
		if a.Repo == repo {
			out = append(out, a.Role)
		}
	}
	slices.Sort(out)
	return out
}

func (s *Server) resolvePracticesDir() string {
	candidates := []string{}
	if s.PracticesDir != "" {
		candidates = append(candidates, s.PracticesDir)
	}
	if envRoot := os.Getenv("REBAR_ROOT"); envRoot != "" {
		candidates = append(candidates, filepath.Join(envRoot, "practices"))
	}
	if s.Registry != nil {
		if p := s.Registry.Path(s.Registry.ResolveRepo("rebar")); p != "" {
			candidates = append(candidates, filepath.Join(p, "practices"))
		}
	}
	if s.SelfBin != "" {
		candidates = append(candidates, filepath.Join(filepath.Dir(s.SelfBin), "..", "practices"))
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		candidates = append(candidates,
			filepath.Join(home, "dev", "rebar", "practices"),
			filepath.Join(home, ".rebar", "current", "practices"),
		)
	}
	for _, c := range candidates {
		if info, err := os.Stat(c); err == nil && info.IsDir() {
			return c
		}
	}
	return ""
}

func (s *Server) practiceReadTool() sdk.ToolHandlerFor[practiceReadInput, any] {
	return func(_ context.Context, _ *sdk.CallToolRequest, in practiceReadInput) (*sdk.CallToolResult, any, error) {
		dir := s.resolvePracticesDir()
		if dir == "" {
			return nil, nil, errors.New("practices directory not found (set REBAR_ROOT or include rebar in --repos-dir)")
		}
		name := strings.TrimSpace(in.Name)
		name = strings.TrimPrefix(name, "rebar:practice/")
		name = strings.TrimPrefix(name, "practice/")
		name = strings.TrimSuffix(name, ".md")

		if name == "" || strings.EqualFold(name, "list") {
			entries, err := os.ReadDir(dir)
			if err != nil {
				return nil, nil, fmt.Errorf("reading practices directory: %w", err)
			}
			var names []string
			for _, e := range entries {
				if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") || strings.EqualFold(e.Name(), "README.md") {
					continue
				}
				names = append(names, strings.TrimSuffix(e.Name(), ".md"))
			}
			slices.Sort(names)
			return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{
				Text: "Available REBAR practices:\n- " + strings.Join(names, "\n- "),
			}}}, nil, nil
		}

		if strings.ContainsAny(name, `/\`) || strings.Contains(name, "..") {
			return nil, nil, fmt.Errorf("invalid practice name %q (must be a plain basename)", in.Name)
		}
		path := filepath.Join(dir, name+".md")
		data, err := readText(path)
		if err != nil {
			return nil, nil, fmt.Errorf("practice %q not found (call rebar_practice_read with name='list' to see valid practices)", name)
		}
		return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: data}}}, nil, nil
	}
}

var archetypeGateChecklists = map[string]string{
	"service": `Archetype: Policy / Auth / Enforcement / Distributed Service
Mandatory 3 High-ROI Gates:
  1. Compiled-Binary Black-Box Qualification (cmd/ binary, strict TLS/CA zero -k, RED negative controls, non-vacuous reason codes, 5x -race)
  2. Open-Box TOCTOU/Concurrency Audit + Scale/Churn Breaker (>1,000 entities) + Resource/Soak FD/Socket/RSS Delta
  3. Zero-Waiver Hygiene (check-hygiene --no-waivers --binary) + Binary Footprint Budget + Signed Audit Chain
Skip (Low/Zero ROI here): In-process-only mock approvals; 3-reviewer triad on 1-line doc edits; manual test-count bumps.`,

	"ui": `Archetype: Web App / Browser UI / Compliance Studio
Mandatory 3 High-ROI Gates:
  1. Dual Visual Review Gate (practices/ux-restraint.md: 1 JTBD <5s, Phase-0 wireframes, >=70% focal canvas, <=3 cues/node, zero duplicate card grids; Desktop 1440x900 + true CDP Mobile 390x844 + themes inspected directly as PNGs)
  2. Real-App, Non-Loopback Browser E2E (real production app, zero toy wrappers/?demo=1, real LAN/TLS origin, zero browser-security override flags P9, zero silent-skip live tests P10, zero hardcoded pass / assertion-free specs P11–P13)
  3. Prod Bundle Audit (zero test hooks in dist/) + Anti-Goodhart Skip/Deleted-Test Ledger
Skip (Low/Zero ROI here): Throwaway /tmp component wrappers; committing >1 MiB PNGs to git; CONTRACT: headers on trivial internal glue.`,

	"crypto": `Archetype: Crypto / Protocol / Wire-Format Spec or Library
Mandatory 3 High-ROI Gates:
  1. Cross-Language Deterministic KATs + 1-Byte Bit-Flip / Malformed-Input Fuzzing
  2. Blind Multi-Lens Cryptanalysis & Spec Audit (Blank-Context + Open-Box split)
  3. Expanded-Key Linear-Memory Scrubbing / Side-Channel & External Reference Oracle
Skip (Low/Zero ROI here): UI PNG capture; calendar-only doc freshness; manual file-count sync.`,

	"document": `Archetype: Document Engine / PDF-DOCX-PPTX Pipeline
Mandatory 3 High-ROI Gates:
  1. Golden Visual RMSE + Direct Corpus PNG Inspection + External App Open (MS Word / Preview / Acrobat)
  2. Adversarial Red-First Torture/Fuzzing (OOM bombs, cyclic trees, UTF-16 surrogates, signature /ByteRange tamper)
  3. External Reference Validator Oracle (c2patool, qpdf, pdfsig) + Anti-Goodhart Skip/Deleted-Test Ledger
Skip (Low/Zero ROI here): Happy-path ASCII-only unit expansions; manual fixture-count sync.`,

	"research": `Archetype: ML / Systems Research & Whitepapers
Mandatory 3 High-ROI Gates:
  1. Pre-Registration + Binary KILL Criteria + Confounder/Causal-Ablation Lock + $0 Real-Data/Tokenizer Dry Run
  2. Dual-Implementation Unsealing + Raw-JSON Table Recomputation + Host Swap/RSS Preflight
  3. Five-Pass Publication Red-Team (RT-1..RT-5, Blank-Context + Open-Box, Gaps & Known Limits default) + As-Rendered Figure Audit + rebar paper-lint
Skip (Low/Zero ROI here): Software UI/test-count checklists on Phase-0 research; synthetic-only validation.`,

	"embedded": `Archetype: Embedded / Edge / Hardware Firmware
Mandatory 3 High-ROI Gates:
  1. Constrained-RAM QEMU + Physical Hardware Sustained Soak (watchdog, clock skew, rollback, FD/RSS stability)
  2. Cross-Language Differential Parity + 1-Byte Tamper Matrix
  3. Binary ELF/Footprint Budget Gate + Clean-Room Archive Rebuild (rebar check --clean-room)
Skip (Low/Zero ROI here): Workstation-only unit passes; unstripped size claims; unattributed summary tables.`,

	"visual3d": `Archetype: 3D / Visual / Generative Asset Pipeline
Mandatory 3 High-ROI Gates:
  1. Bare-Clay / Grazing-Light / Oblique-Angle Direct Multimodal PNG Inspection
  2. Blind Unlabelled Multi-Model A/B with Reference/Placebo Controls
  3. Continuous Subdivided Pose/Mesh Sweep + Ground-Truth Geometry Benchmark
Skip (Low/Zero ROI here): Discrete-pose-only checks; scalar metric-only PASS; premature glossy lighting.`,

	"bundle": `Archetype: Air-Gapped Enterprise Bundle & Operator CLI
Mandatory 3 High-ROI Gates:
  1. Provable Topological Air-Gap & VM DDIL Chaos (practices/airgap-verification.md: isolated KVM/Hyper-V/vz VMs, tc netem + virtual NIC link cuts e.g. virsh domif-setlink, zero host-NIC mutations, zero shared folders, escape-probe negative control, packet capture, cold boot, skewed clock) + Clean-Room Archive Smoke
  2. Zero-Waiver Hygiene (check-hygiene --no-waivers --binary) + Fresh-Install Isolated $HOME Smoke
  3. Fresh-Eyes Flag/Permission Audit + Operator UI/Deck Dual Visual Review Gate (practices/ux-restraint.md)
Skip (Low/Zero ROI here): App-checkbox air-gap theater; simulator-only approvals; duplicate manual allowlists.`,
}

const receiptRungFooter = `

Universal Receipt Standard (practices/test-fidelity.md & practices/red-team-protocol.md):
- Report worst-first: longest run duration, failures, and next blocker BEFORE pass counts.
- Declare achieved verification rung: Built | Works on real parts | A person did it | Survived a day.
- Run periodic independent cross-family adversarial audits + rebar run check-decay-patterns --all (P1–P13).`

func (s *Server) gateChecklistTool() sdk.ToolHandlerFor[gateChecklistInput, any] {
	return func(_ context.Context, _ *sdk.CallToolRequest, in gateChecklistInput) (*sdk.CallToolResult, any, error) {
		key := strings.ToLower(strings.TrimSpace(in.Archetype))
		if key == "" || key == "all" {
			keys := make([]string, 0, len(archetypeGateChecklists))
			for k := range archetypeGateChecklists {
				keys = append(keys, k)
			}
			slices.Sort(keys)
			var b strings.Builder
			for i, k := range keys {
				if i > 0 {
					b.WriteString("\n---\n")
				}
				b.WriteString(archetypeGateChecklists[k])
			}
			b.WriteString(receiptRungFooter)
			return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: b.String()}}}, nil, nil
		}
		text, ok := archetypeGateChecklists[key]
		if !ok {
			keys := make([]string, 0, len(archetypeGateChecklists))
			for k := range archetypeGateChecklists {
				keys = append(keys, k)
			}
			slices.Sort(keys)
			return nil, nil, fmt.Errorf("unknown archetype %q (valid: %s, all)", in.Archetype, strings.Join(keys, ", "))
		}
		return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: text + receiptRungFooter}}}, nil, nil
	}
}

func (s *Server) selfBinary() (string, error) {
	if s.SelfBin != "" {
		return s.SelfBin, nil
	}
	return os.Executable()
}

func (s *Server) runReadOnlyRebar(ctx context.Context, repo string, args []string, extraEnv ...string) (string, error) {
	if strings.TrimSpace(repo) == "" {
		return "", errors.New("repo is required")
	}
	canonRepo := s.Registry.ResolveRepo(repo)
	if canonRepo == "" {
		return "", fmt.Errorf("unknown repo %q (registered: %s)", repo, strings.Join(s.registeredRepos(), ", "))
	}
	repoPath := s.Registry.Path(canonRepo)
	bin, err := s.selfBinary()
	if err != nil {
		return "", fmt.Errorf("locating rebar binary: %w", err)
	}
	runCtx, cancel := context.WithTimeout(ctx, DeterministicToolTimeout)
	defer cancel()
	cmd := exec.CommandContext(runCtx, bin, args...)
	cmd.Dir = repoPath
	var env []string
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "ASK_SERVER=") {
			continue
		}
		env = append(env, kv)
	}
	cmd.Env = append(env, extraEnv...)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	err = cmd.Run()
	text := strings.TrimSpace(out.String())
	if err != nil {
		if text == "" {
			return "", err
		}
		return text, nil // return check/audit output directly so callers see diagnostics
	}
	return text, nil
}

func (s *Server) rebarAuditTool() sdk.ToolHandlerFor[rebarAuditInput, any] {
	return func(ctx context.Context, _ *sdk.CallToolRequest, in rebarAuditInput) (*sdk.CallToolResult, any, error) {
		canonRepo := s.Registry.ResolveRepo(in.Repo)
		if canonRepo == "" {
			return nil, nil, fmt.Errorf("unknown repo %q (registered: %s)", in.Repo, strings.Join(s.registeredRepos(), ", "))
		}
		repoPath := s.Registry.Path(canonRepo)
		text, err := s.runReadOnlyRebar(ctx, canonRepo, []string{"audit", repoPath})
		if err != nil {
			return nil, nil, err
		}
		return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: text}}}, nil, nil
	}
}

func (s *Server) rebarCheckTool() sdk.ToolHandlerFor[rebarCheckInput, any] {
	return func(ctx context.Context, _ *sdk.CallToolRequest, in rebarCheckInput) (*sdk.CallToolResult, any, error) {
		canonRepo := s.Registry.ResolveRepo(in.Repo)
		if canonRepo == "" {
			return nil, nil, fmt.Errorf("unknown repo %q (registered: %s)", in.Repo, strings.Join(s.registeredRepos(), ", "))
		}
		repoPath := s.Registry.Path(canonRepo)
		args := []string{"--repo-root", repoPath, "check", "--quiet-pass"}
		if in.PreCommit {
			args = append(args, "--pre-commit")
		}
		// SKIP_STEWARD=1 enforces strict read-only execution: never writes
		// STEWARD_REPORT.md or architecture/.state/*.json into the repo.
		text, err := s.runReadOnlyRebar(ctx, canonRepo, args, "SKIP_STEWARD=1")
		if err != nil {
			return nil, nil, err
		}
		return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: text}}}, nil, nil
	}
}
