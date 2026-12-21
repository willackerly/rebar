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
	runOne := func(heading string, leadBlank bool, fn func(*checks.Context) int) {
		if !quietPass {
			if leadBlank {
				echo(out, "")
			}
			echo(out, heading)
			if fn(ctx) != 0 {
				failed++
			}
			return
		}
		var buf bytes.Buffer
		sub := *ctx
		sub.Stdout, sub.Stderr = &buf, &buf
		if fn(&sub) != 0 {
			if leadBlank {
				echo(out, "")
			}
			echo(out, heading)
			out.Write(buf.Bytes())
			failed++
		}
	}

	if s := resolve(ctx, "check-todos.sh", false); s.found() {
		sc := s
		runOne("Pre-commit: checking TODO tracking...", false, func(c *checks.Context) int { return sc.run(c, nil, false) })
	} else if !quietPass {
		echo(out, "Pre-commit: checking TODO tracking...")
	}

	if s := resolve(ctx, "check-contract-refs.sh", false); s.found() {
		sc := s
		runOne("Pre-commit: checking contract references...", true, func(c *checks.Context) int { return sc.run(c, nil, false) })
	} else if !quietPass {
		echo(out, "")
		echo(out, "Pre-commit: checking contract references...")
	}

	// Optional: verify numeric claims haven't drifted.
	if s := resolve(ctx, "check-ground-truth.sh", false); s.found() {
		sc := s
		runOne("Pre-commit: checking ground truth metrics...", true, func(c *checks.Context) int { return sc.run(c, nil, false) })
	}

	// Opt-in public-repo hygiene guard (enabled via .rebarrc `checks_enable = check-hygiene` or `rebar init --public`).
	if slices.Contains(config.ChecksEnableFor(ctx.Root), "check-hygiene") && config.Getenv("SKIP_HYGIENE") != "1" {
		if s := resolve(ctx, "check-hygiene", false); s.found() {
			sc := s
			runOne("Pre-commit: checking public hygiene...", true, func(c *checks.Context) int { return sc.run(c, []string{"--staged"}, false) })
		}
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
			ex := e
			runOne("Pre-commit: running extra check "+ex.Name+"...", true, func(c *checks.Context) int { return ex.Run(c, nil) })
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
