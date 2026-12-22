#!/usr/bin/env bash
# Regression test (v4.1 follow-ups, feedback/2026-12-22-merge-friendly-manifest-and-sync.md):
#
#   T1  an untracked protected file (on disk, no entry) fails
#       rebar verify --strict, and rebar push refuses
#   T2  tracking it with the command verify prints makes verify pass
#   T3  rebar init on an initialized repo does not re-sign an edited
#       protected file (it used to bless any uncommitted edit); it adds an
#       entry for a file that has none; --force still re-signs everything
#   T4  a fresh rebar init signs the scripts it creates (scripts/ci-check.sh,
#       scripts/pre-commit.sh): verify --strict passes right after init
#
# Runs the rebar binary under test (lib.sh: REBAR_TEST_BIN).
set -uo pipefail

. "$(dirname "$0")/lib.sh"
rebar_tmpdir integrity-untracked-reinit

failures=0
check() { # check NAME CMD... : run CMD, report NAME
  if "${@:2}"; then ok "$1"; else echo "FAIL: $1" >&2; failures=$((failures + 1)); fi
}
export GIT_AUTHOR_NAME=t GIT_AUTHOR_EMAIL=t@example.com \
  GIT_COMMITTER_NAME=t GIT_COMMITTER_EMAIL=t@example.com \
  GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1

R="$TMP/repo"
mkdir -p "$R/architecture" "$R/scripts"
(
  cd "$R" || exit 1
  g init -q -b main
  printf '#!/bin/sh\nexit 0\n' > scripts/pre-commit.sh && chmod +x scripts/pre-commit.sh
  printf '# CONTRACT:A.1.0\n\n## Purpose\n\nA.\n' > architecture/CONTRACT-A.1.0.md
  "$REBAR" init >/dev/null 2>&1 || exit 1
  g add -A && g commit -q -m base || exit 1
  g init -q --bare "$TMP/remote.git" && g remote add origin "$TMP/remote.git"
) || fail "building the repo"
rb() { ( cd "$R" && "$REBAR" "$@" ) 2>&1; }

# --- T1: untracked fails ---------------------------------------------------------
printf '# CONTRACT:B.1.0\n\n## Purpose\n\nB.\n' > "$R/architecture/CONTRACT-B.1.0.md"
( cd "$R" && g add -A && g commit -q -m "plain git: add B" )
out="$(rb verify --strict)"; code=$?
check "T1: verify --strict fails on an untracked protected file" \
  eval '[ $code -ne 0 ] && contains "$out" -F "? architecture/CONTRACT-B.1.0.md"'
out="$(rb push -q origin main)"; code=$?
check "T1: rebar push refuses" eval '[ $code -ne 0 ] && contains "$out" -F "integrity violations found"'

# --- T2: tracking it fixes it ------------------------------------------------------
check "T2: verify prints the tracking command" contains "$(rb verify)" -F "rebar commit -m \"chore(rebar): track protected files\" 'architecture/CONTRACT-B.1.0.md'"
rb commit -m "chore(rebar): track protected files" architecture/CONTRACT-B.1.0.md >/dev/null
check "T2: verify --strict passes once it is tracked" contains "$(rb verify --strict)" -F 'Integrity verified'

# --- T3: re-init does not bless edits ----------------------------------------------
echo "uncommitted edit" >> "$R/architecture/CONTRACT-A.1.0.md"
printf '# CONTRACT:C.1.0\n\n## Purpose\n\nC.\n' > "$R/architecture/CONTRACT-C.1.0.md"
out="$(rb init)"
check "T3: rebar init says it kept the existing entries" contains "$out" -F 'existing entries kept as signed'
out="$(rb verify --strict)"; code=$?
check "T3: the edited file still fails verify after rebar init" \
  eval '[ $code -ne 0 ] && contains "$out" -E "✗ CONTRACT-A.1.0.md +MODIFIED"'
check "T3: rebar init added an entry for the file that had none" eval '! contains "$out" -F "? architecture/CONTRACT-C.1.0.md"'
rb init --force >/dev/null
check "T3: rebar init --force still re-signs everything" contains "$(rb verify --strict)" -F 'Integrity verified'

# --- T4: fresh init signs what it creates -------------------------------------------
F="$TMP/fresh"
mkdir -p "$F/architecture"
printf '# CONTRACT:A.1.0\n\n## Purpose\n\nA.\n' > "$F/architecture/CONTRACT-A.1.0.md"
( cd "$F" && g init -q -b main && "$REBAR" init >/dev/null 2>&1 ) || fail "T4: init"
check "T4: init created scripts/ci-check.sh and scripts/pre-commit.sh" \
  eval '[ -f "$F/scripts/ci-check.sh" ] && [ -f "$F/scripts/pre-commit.sh" ]'
check "T4: both have entries" \
  eval 'grep -q "\"path\":\"scripts/ci-check.sh\"" "$F/.rebar/integrity.json" && grep -q "\"path\":\"scripts/pre-commit.sh\"" "$F/.rebar/integrity.json"'
check "T4: verify --strict passes right after init" contains "$( cd "$F" && "$REBAR" verify --strict 2>&1)" -F 'Integrity verified'

[ "$failures" -eq 0 ] || fail "$failures check(s) failed"
