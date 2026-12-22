package cmd

import (
	"errors"
	"fmt"
	"io/fs"
)

// manifestMissing reports whether err (from integrity.LoadManifest) means
// there is no manifest file at all. Any other error means the file exists but
// cannot be read: it must never be treated as "no manifest yet", which made
// rebar commit and rebar init re-sign whatever was on disk.
func manifestMissing(err error) bool { return errors.Is(err, fs.ErrNotExist) }

// manifestError explains a LoadManifest error. Only a missing file suggests
// rebar init; an unreadable one (conflict markers, a duplicate or
// half-merged line, an unknown schema) says how to resolve it, and never to
// run rebar init, which would re-sign files without review.
func manifestError(err error) error {
	if manifestMissing(err) {
		return fmt.Errorf("no integrity manifest (.rebar/integrity.json) — run 'rebar init' first")
	}
	return fmt.Errorf("the integrity manifest .rebar/integrity.json is unreadable: %w\n"+
		"It may hold git conflict markers or a half-merged line (or be written by a newer rebar).\n"+
		"If a merge or rebase is in progress: abort it and merge with `rebar sync <branch>`, or take one side\n"+
		"(git checkout --ours/--theirs .rebar/integrity.json), finish, and re-sign what `rebar verify` reports.\n"+
		"Do not run `rebar init` to fix it: it does not repair the manifest", err)
}
