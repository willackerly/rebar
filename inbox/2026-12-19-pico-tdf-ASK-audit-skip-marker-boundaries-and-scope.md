# ASK · Distinguish skip markers from process exit in the static audit

From pico-tdf, 2026-12-19. A147 checks command restart and audit persistence using disposable Go subprocesses.

**[V]** Installed `rebar version v4.0.0` at `2136fc0`. Each row below used `rebar audit <one-file-directory>` on a new directory. The same globs and pattern are present at `19b6424` in `cli/cmd/audit.go:409–410`.

| File | Only line | Reported skipped |
| --- | --- | --- |
| example_test.go | `os.Exit(79)` | 1 |
| example_test.go | `return` | 0 |
| example.test.js | `xit('a', run)` | 1 |
| example_test.go | `t.Skip()` | 0 |
| test_example.py | `@unittest.skip("x")` | 0 |

The only tracked match for the current marker rule in our repo is the `xit(` suffix of `os.Exit(79)`. It is a deliberate subprocess exit in a restart test. We are retaining that behavior. Generated outputs are a separate issue handled by the documented directory exclusions.

**[R]** Could you require an identifier boundary for the bare JS skip names and add paired regression fixtures for `os.Exit(79)` and `xit(...)`? Please also consider labeling this count as files with detected skip markers and documenting covered languages and filename patterns. Go and Python support can follow separately. A static count cannot tell which conditional branches ran. We use the runner output for that.
