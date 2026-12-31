# CONTRACT-S3-MCP-SERVER.2.0

SUPERSEDES: CONTRACT-S3-MCP-SERVER.1.0

**Version:** 2.0
**Status:** verified
**Owner:** rebar maintainer
**Type:** Service
**Cross-repo Promotability:** No — single instance per MCP host installation
**Source:** `docs/MCP-SETUP.md`, `docs/MCP-IMPLEMENTATION.md`, `cli/internal/mcp/`

## Why this exists

Exposing one MCP tool per `(repo, role)` pair (`ask_<repo>_<role>`) scales linearly with fleet size — 20 repositories × 5 roles injects 100+ redundant tool definitions into every coding-agent session context before a single user turn begins, while offering zero deterministic access to REBAR practices or read-only checks.

`CONTRACT:S3-MCP-SERVER.2.0` collapses the default MCP surface into **5 bounded, strictly read-only tools**: one unified `ask(repo, role, question)` interrogation tool plus four zero-LLM deterministic tools (`rebar_practice_read`, `rebar_gate_checklist`, `rebar_audit`, `rebar_check`). Existing clients that still invoke `ask_<repo>_<role>` continue working transparently via middleware aliasing, and `--expand-ask-tools` preserves the v1.0 expanded `tools/list` when explicitly requested.

## Who needs this

- **MCP-compatible coding-agent harnesses** (Claude Code, Antigravity, Codex, and similar clients) — compact 5-tool footprint instead of 100+ redundant tools
- **Developers and AI agents across adopted repositories** — instant, zero-LLM access to canonical practices, archetype gate checklists, and read-only audit/check status
- **Legacy v1.0 MCP clients** — uninterrupted compatibility via transparent `ask_<repo>_<role>` call rewriting and opt-in `--expand-ask-tools`

## Scenarios (illustrative)

### Scenario 1 — Fleet of 25 repositories stays at 5 MCP tools

A developer runs `rebar mcp serve --stdio --repos-dir ~/dev` across 25 adopted repositories (125 role agents). `tools/list` returns exactly 5 strictly read-only tools (`ask`, `rebar_practice_read`, `rebar_gate_checklist`, `rebar_audit`, `rebar_check`) instead of 125 tools. The agent calls `ask(repo="my-service", role="architect", question="...")` and `rebar_practice_read(name="ux-restraint")` with zero context bloat.

### Scenario 2 — Zero-LLM read-only verification on a registered repo

An agent invokes `rebar_check(repo="my-service", pre_commit=true)` and `rebar_audit(repo="my-service")`. Both execute locally against the registered repository path with `SKIP_STEWARD=1` so no generated report files are written to disk. Attempting to target an unregistered filesystem path (such as `/etc`) fails closed with an error.

### Scenario 3 — Backwards-compatible legacy tool call

An older prompt invokes `tools/call` for `ask_web_architect` with `{"question": "Why REST?"}` against a default v2.0 server. The receiving middleware transparently rewrites the call to `ask(repo="web", role="architect", question="Why REST?")` and returns the answer.

## Interfaces

CLI flags (extends v1.0):

```bash
ask-mcp-server [OPTIONS]

  --stdio              Use stdio transport (for MCP clients)
  --port PORT          Port for HTTP transport (default: 7232)
  --host HOST          Bind host for HTTP (default: 127.0.0.1)
  --repos-dir DIR      Directory to scan for repos (depth-2, subdirs with agents/)
  --repos PATHS        Comma-separated explicit repo paths
  --mcp-only           Only serve MCP, not classic ASK API
  --expand-ask-tools   Legacy v1.0 mode: expose per-agent ask_<repo>_<role> tools
  --api-key KEY        Bearer-auth key for HTTP transport
  --ask-bin PATH       Path to ask CLI (default: rebar ask)
  --max-asks N         HTTP concurrency cap (default 8)
  --insecure-no-auth   Allow non-loopback HTTP without --api-key
```

Default v2.0 `tools/list` (strictly read-only allowlist):

| Tool | Required Args | Optional Args | Behavior |
|---|---|---|---|
| `ask` | `repo`, `role`, `question` | `verbose` | Persistent role-agent interrogation (case-insensitive repo/role lookup against registry) |
| `rebar_practice_read` | `name` | — | Read canonical `practices/<name>.md` (or `"list"` to enumerate practices); rejects path traversal |
| `rebar_gate_checklist` | `archetype` | — | Return 3 mandatory Red-Team gates, skip list, and 4-rung receipt standard (`service\|ui\|crypto\|document\|research\|embedded\|visual3d\|bundle\|all`) |
| `rebar_audit` | `repo` | — | Read-only `rebar audit` scorecard on a registered repo |
| `rebar_check` | `repo` | `pre_commit` | Read-only `rebar check --quiet-pass` (or `--pre-commit`) with `SKIP_STEWARD=1` on a registered repo |

## Behavioral Contracts

| Behavior | Specification |
|---|---|
| **Hard Read-Only Security Invariant** | ZERO write, file-edit, commit, merge, deploy, push, delete, or human-approval (`GO`) tools are ever registered on the MCP server. Every tool carries `ReadOnlyHint: true` and `DestructiveHint: false`. |
| **Collapsed default `tools/list`** | Default mode exposes exactly the 5 tools in `ReadOnlyToolNames`, regardless of how many repositories or agents exist in the registry. |
| **Transparent legacy alias** | In default collapsed mode, `tools/call` for `ask_<repo>_<role>` (case-insensitive) rewrites to `ask(repo, role, question)`. |
| **Opt-in legacy expansion** | `--expand-ask-tools` restores the v1.0 per-agent `ask_<repo>_<role>` `tools/list`. |
| **Registry-scoped paths** | `rebar_audit` and `rebar_check` accept only registered repo names from `Registry`, never arbitrary filesystem paths. |
| **Zero working-tree mutation** | `rebar_check` runs with `SKIP_STEWARD=1` so read-only MCP queries never write `STEWARD_REPORT.md` or `.state/*.json`. |
| **Path-traversal rejection** | `rebar_practice_read` rejects any `name` containing `/`, `\`, or `..`. |
| **Protocol & stdio hygiene** | Inherits all v1.0 invariants: silent notification handling, stdout JSON-RPC-only, Streamable HTTP, auth, and bounded shutdown. |

## Error Contracts

| Error | When | Behavior |
|---|---|---|
| Unknown `repo` or `role` | Not present in `Registry` | Tool result `isError: true` listing registered repos or roles |
| Path traversal in `rebar_practice_read` | `name` contains `/`, `\`, or `..` | Tool result `isError: true` rejecting invalid basename |
| Unknown archetype in `rebar_gate_checklist` | Not one of the 8 archetypes or `all` | Tool result `isError: true` listing valid archetypes |
| Subprocess failure or timeout | `ask` or `rebar` subprocess error | Tool result `isError: true` (or diagnostic output for failing checks) |

## Dependencies

- Depends on: `CONTRACT:S2-ASK-CLI.1.0`
- Depends on: `github.com/modelcontextprotocol/go-sdk`
- Supersedes: `CONTRACT:S3-MCP-SERVER.1.0`

## Implementing Files

- `cli/internal/mcp/rebar_tools.go` — collapsed `ask` and deterministic read-only `rebar_*` tools
- `cli/internal/mcp/server.go` — MCP server tool/resource registration (`CONTRACT:S3-MCP-SERVER.2.0`)
- `cli/internal/mcp/compat.go` — transparent `ask_<repo>_<role>` alias rewriting and protocol compat
- `cli/internal/mcp/main.go` — CLI flags (`--expand-ask-tools`) and server wiring
- `cli/internal/mcp/rebar_tools_test.go` — unit & security-invariant tests (125 agents → 5 tools, zero write/GO)
- `cli/cmd/native_mcp_v2_test.go` — end-to-end stdio verification of v2.0 collapsed + read-only tools

## Test Requirements

- [x] 125 registered agents collapse into exactly 5 read-only tools in default `tools/list`
- [x] Security invariant test proves zero write/merge/deploy/commit/GO tools and `ReadOnlyHint: true` on every tool
- [x] Legacy `ask_<repo>_<role>` calls transparently route via `compat.go` in collapsed mode
- [x] `--expand-ask-tools` preserves all v1.0 stdio/HTTP/Claude-Code golden transcripts
- [x] `rebar_practice_read` lists/reads practices and rejects `../` path traversal
- [x] `rebar_audit` and `rebar_check` reject unregistered paths and mutate zero files in the target repo

## Change History

| Version | Date | Change | Migration |
|---|---|---|---|
| 2.0 | 2026-12-28 | Collapsed default `tools/list` to 5 strictly read-only tools (`ask`, `rebar_practice_read`, `rebar_gate_checklist`, `rebar_audit`, `rebar_check`); transparent legacy `ask_<repo>_<role>` call rewriting; opt-in `--expand-ask-tools` for v1.0 `tools/list` | Zero break for existing `ask_<repo>_<role>` callers; pass `--expand-ask-tools` if a client requires expanded `tools/list` |
