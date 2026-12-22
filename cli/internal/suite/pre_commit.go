package suite

import (
	"bytes"
	"slices"

	"github.com/willackerly/rebar/cli/internal/checks"
	"github.com/willackerly/rebar/cli/internal/config"
)

func init() {
	checks.Register(&checks.Check{Name: "pre-commit", Run: runPreCommit})
}

// runPreCommit is scripts/pre-commit.sh: the fast checks (TODO tracking,
// contract references, ground truth), then the project's
// checks_extra_pre_commit; exit 1 when any failed. Arguments are ignored.
func runPreCommit(ctx *checks.Context, _ []string) int {
	warnOnce(ctx)
	out := ctx.Stdout
	failed := 0
	quietPass := config.Getenv("REBAR_CHECK_QUIET_PASS") == "1"
	runStep := func(heading string, leadBlank bool, scriptName string, args []string, requireFound bool) {
		if !quietPass {
			if requireFound {
				s := resolve(ctx, scriptName, false)
				if !s.found() {
					return
				}
				if leadBlank {
					echo(out, "")
				}
				echo(out, heading)
				if s.run(ctx, args, false) != 0 {
					failed++
				}
				return
			}
			if leadBlank {
				echo(out, "")
			}
			echo(out, heading)
			if s := resolve(ctx, scriptName, false); s.found() && s.run(ctx, args, false) != 0 {
				failed++
			}
			return
		}
		var buf bytes.Buffer
		sub := *ctx
		sub.Stdout, sub.Stderr = &buf, &buf
		s := resolve(&sub, scriptName, false)
		if !s.found() {
			return
		}
		if s.run(&sub, args, false) != 0 {
			if leadBlank {
				echo(out, "")
			}
			echo(out, heading)
			out.Write(buf.Bytes())
			failed++
		}
	}

	runStep("Pre-commit: checking TODO tracking...", false, "check-todos.sh", nil, false)
	runStep("Pre-commit: checking contract references...", true, "check-contract-refs.sh", nil, false)
	// Optional: verify numeric claims haven't drifted.
	runStep("Pre-commit: checking ground truth metrics...", true, "check-ground-truth.sh", nil, true)

	// Opt-in public-repo hygiene guard (enabled via .rebarrc `checks_enable = check-hygiene` or `rebar init --public`).
	if slices.Contains(config.ChecksEnableFor(ctx.Root), "check-hygiene") && config.Getenv("SKIP_HYGIENE") != "1" {
		runStep("Pre-commit: checking public hygiene...", true, "check-hygiene", []string{"--staged"}, true)
	}

	if !skipExtras() {
		for _, e := range Extras(ctx.Root, ExtraPreCommitKey) {
			if !e.Runnable(ctx.Root) {
				echo(out, "")
				echo(out, "Pre-commit: running extra check "+e.Name+"...")
				echo(out, "FAIL: "+e.Path+" not found or not executable (.rebarrc "+ExtraPreCommitKey+")")
				failed++
				continue
			}
			if !quietPass {
				echo(out, "")
				echo(out, "Pre-commit: running extra check "+e.Name+"...")
				if e.Run(ctx, nil) != 0 {
					failed++
				}
				continue
			}
			var buf bytes.Buffer
			sub := *ctx
			sub.Stdout, sub.Stderr = &buf, &buf
			if e.Run(&sub, nil) != 0 {
				echo(out, "")
				echo(out, "Pre-commit: running extra check "+e.Name+"...")
				out.Write(buf.Bytes())
				failed++
			}
		}
	}

	if failed > 0 {
		echo(out, "")
		echo(out, "Pre-commit checks failed. Fix the issues above before committing.")
		echo(out, "To skip (not recommended): git commit --no-verify")
		return 1
	}
	if !quietPass {
		echo(out, "")
	}
	echo(out, "Pre-commit checks passed.")
	return 0
}
