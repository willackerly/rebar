package cmd

import (
	"os"

	"github.com/spf13/cobra"
	"github.com/willackerly/rebar/cli/internal/ask"
	"github.com/willackerly/rebar/cli/internal/mcp"
)

var mcpCmd = &cobra.Command{
	Use:   "mcp",
	Short: "ASK & REBAR read-only MCP server (collapsed 5-tool surface)",
	Long: `ASK & REBAR Model Context Protocol server, built in (CONTRACT:S3-MCP-SERVER.2.0).

  rebar mcp serve --stdio --repos-dir ~/dev     # what .mcp.json runs
  rebar mcp serve --port 7232 --repos-dir /srv  # Streamable HTTP /mcp + classic API

Exposes 5 bounded, strictly read-only tools by default:
  ask(repo, role, question), rebar_practice_read(name),
  rebar_gate_checklist(archetype), rebar_audit(repo), rebar_check(repo).
Legacy ask_<repo>_<role> tool calls still work transparently via middleware
aliasing; pass --expand-ask-tools for the v1.0 per-agent tools/list.
bin/ask-mcp-server runs 'rebar mcp serve', so existing .mcp.json files keep
working; 'rebar migrate' proposes pointing them at rebar directly.`,
}

var mcpServeCmd = &cobra.Command{
	Use:                "serve [--stdio] [--port N] [--host H] [--repos-dir DIR] [--repos PATHS] [--mcp-only] [--expand-ask-tools] [--api-key KEY] [--ask-bin PATH]",
	Short:              "Run the MCP server (bin/ask-mcp-server)",
	DisableFlagParsing: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		os.Exit(mcp.ServeMain(args, selfExe(), os.Stdin, os.Stdout, os.Stderr))
		return nil
	},
}

var mcpClientCmd = &cobra.Command{
	Use:                "client <server-url>",
	Short:              "Exercise an HTTP MCP server",
	Hidden:             true,
	DisableFlagParsing: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		os.Exit(mcp.ClientMain(args, os.Stdout, os.Stderr))
		return nil
	},
}

func init() {
	mcp.Version = Version
	mcpCmd.GroupID = "agents"
	mcpCmd.AddCommand(mcpServeCmd, mcpClientCmd)
	rootCmd.AddCommand(mcpCmd)
	// `rebar ask serve` (ask-server) is native too.
	ask.Serve = func(args []string) int {
		return mcp.AskServerMain(args, selfExe(), os.Stdout, os.Stderr)
	}
}

// selfExe is this rebar binary, the default ask of the servers.
func selfExe() string {
	exe, err := os.Executable()
	if err != nil {
		return "rebar"
	}
	return exe
}
