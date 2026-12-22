#!/usr/bin/env bash
# Regression test: an unreadable manifest is never treated as "no manifest"
# (review of feat/merge-friendly-manifest, finding 2; probes p6, r14).
#
# Before: rebar commit treated any load error as "no manifest yet" and wrote
# a manifest holding only the staged files (signing an unsigned edit and
# dropping every other entry); rebar init re-signed everything; verify and
# push told the user to run rebar init.
#
#   T1  conflict markers: commit, init and push refuse; verify explains and
#       does not suggest rebar init; nothing is signed
#   T2  a duplicate entry line: the same
#   T3  rebar init --force still rebuilds, with a warning
set -uo pipefail

. "$(dirname "$0")/lib.sh"
rebar_tmpdir integrity-unreadable

failures=0
check() { if "${@:2}"; then ok "$1"; else echo "FAIL: $1" >&2; failures=$((failures + 1)); fi; }
export GIT_AUTHOR_NAME=t GIT_AUTHOR_EMAIL=t@example.com \
  GIT_COMMITTER_NAME=t GIT_COMMITTER_EMAIL=t@example.com \
  GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1

repo() {
  mkdir -p "$1/architecture" "$1/scripts"
  ( cd "$1" || exit 1
    g init -q -b main
    printf '#!/bin/sh\nexit 0\n' > scripts/pre-commit.sh && chmod +x scripts/pre-commit.sh
    for c in A B; do printf '# CONTRACT:%s.1.0\n\n## Purpose\n\n%s.\n' "$c" "$c" > "architecture/CONTRACT-$c.1.0.md"; done
    "$REBAR" init >/dev/null 2>&1 || exit 1
    g add -A && g commit -q -m base || exit 1
  ) || fail "building $1"
}
rb() { local d="$1"; shift; ( cd "$d" && "$REBAR" "$@" ) 2>&1; }

for variant in markers duplicate; do
  R="$TMP/$variant"; repo "$R"
  echo "unsigned edit" >> "$R/architecture/CONTRACT-A.1.0.md"
  if [ "$variant" = markers ]; then
    printf '<<<<<<< HEAD\n' >> "$R/.rebar/integrity.json"; T=T1
  else
    # Read the line first: GNU grep refuses to append to its own input.
    dup="$(grep CONTRACT-B "$R/.rebar/integrity.json")" || fail "T2: no CONTRACT-B entry to duplicate"
    printf '%s\n' "$dup" >> "$R/.rebar/integrity.json"; T=T2
  fi
  before="$(cat "$R/.rebar/integrity.json")"
  out="$(rb "$R" commit -m "sneak" architecture/CONTRACT-A.1.0.md)"; code=$?
  check "$T ($variant): rebar commit refuses an unreadable manifest" eval '[ $code -ne 0 ] && contains "$out" -F "is unreadable"'
  check "$T ($variant): rebar commit wrote nothing" eval '[ "$(cat "$R/.rebar/integrity.json")" = "$before" ] && [ "$(cd "$R" && g rev-list --count HEAD)" = 1 ]'
  out="$(rb "$R" init)"; code=$?
  check "$T ($variant): rebar init refuses (did re-sign everything)" eval '[ $code -ne 0 ] && [ "$(cat "$R/.rebar/integrity.json")" = "$before" ]'
  out="$(rb "$R" verify --strict)"; code=$?
  check "$T ($variant): verify fails, says unreadable, does not suggest rebar init" \
    eval '[ $code -ne 0 ] && contains "$out" -F "is unreadable" && ! contains "$out" -F "run '"'"'rebar init'"'"' first"'
  out="$(rb "$R" push origin main)"; code=$?
  check "$T ($variant): push refuses with the same explanation" eval '[ $code -ne 0 ] && contains "$out" -F "is unreadable"'
done

out="$(rb "$TMP/markers" init --force)"; code=$?
check "T3: rebar init --force rebuilds with a warning" \
  eval '[ $code -eq 0 ] && contains "$out" -F "the existing manifest is unreadable"'

[ "$failures" -eq 0 ] || fail "$failures check(s) failed"
