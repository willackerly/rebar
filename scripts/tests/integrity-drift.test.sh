#!/usr/bin/env bash
# Regression test: repairing an integrity manifest that drifted outside
# rebar commit (v4.0.2).
#
# A repo that rebases and squash-merges, resolving .rebar/integrity.json
# conflicts by taking the upstream side, ends up with entries that no longer
# match the committed content and entries for files that are gone. With
# v4.0.0 nothing could clear them. This builds that state in a throwaway repo
# with synthetic files: a branch edits CONTRACT-A and renames CONTRACT-OLD
# 1.0 -> 1.1 through rebar commit, and main squash-merges it but keeps its own
# integrity.json.
#
#   T1  verify reports A as MODIFIED and OLD.1.0 as deleted by an earlier
#       commit, and prints the command that fixes each
#   T2  a stale entry doesn't raise the contract_count floor: once OLD.1.1
#       gains an entry, the next commit passes (v4.0.0: "ratchet violation:
#       contract_count is 3, minimum is 4")
#   T3  rebar commit <unchanged files> re-signs them (v4.0.0: "nothing staged
#       to commit")
#   T4  naming the deleted file prunes its entry (v4.0.0: "pathspec ... did
#       not match any files"); --prune-missing prunes every stale entry
#   T5  after the repair, verify --strict is clean
#   T6  __pycache__/test_*.pyc is not an untracked test file
#   T7  a test deleted by a plain git commit keeps its floors: verify reports
#       the ratchet violation and doesn't offer a plain prune, --prune-missing
#       is refused, and --allow-floor-drop records Ratchet-lowered: lines
#   T8  an edit hidden by assume-unchanged is not re-signed
#
# Each check reports and the test goes on, so a run against an older binary
# lists every failure it reproduces:
#   REBAR_TEST_BIN=/path/to/rebar-v4.0.0 scripts/tests/run.sh integrity-drift
#
# Runs the rebar binary under test (lib.sh: REBAR_TEST_BIN).
set -uo pipefail

. "$(dirname "$0")/lib.sh"
rebar_tmpdir integrity-drift

failures=0
check() { # check NAME CMD... : run CMD, report NAME
  if "${@:2}"; then ok "$1"; else echo "FAIL: $1" >&2; failures=$((failures + 1)); fi
}
# rebar commit runs git itself: give it the same throwaway identity as g.
export GIT_AUTHOR_NAME=t GIT_AUTHOR_EMAIL=t@example.com \
  GIT_COMMITTER_NAME=t GIT_COMMITTER_EMAIL=t@example.com \
  GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1

# drifted_repo <dir>: main after squash-merging a branch whose integrity.json
# changes were dropped (the conflict resolved by taking main's side).
drifted_repo() {
  local dir="$1"
  mkdir -p "$dir/architecture" "$dir/tests" "$dir/scripts"
  (
    cd "$dir" || exit 1
    g init -q -b main
    # A project pre-commit.sh wins over rebar's built-in checks: none run here.
    printf '#!/bin/sh\nexit 0\n' > scripts/pre-commit.sh && chmod +x scripts/pre-commit.sh
    for c in A B OLD; do printf '# %s\n' "$c" > "architecture/CONTRACT-$c.1.0.md"; done
    printf 'def test_x():\n    assert True\n' > tests/test_example.py
    "$REBAR" init >/dev/null 2>&1 || exit 1
    rm -f scripts/ci-check.sh
    g add -A && g commit -q -m base || exit 1

    g checkout -q -b feature
    echo "more" >> architecture/CONTRACT-A.1.0.md
    g mv architecture/CONTRACT-OLD.1.0.md architecture/CONTRACT-OLD.1.1.md
    "$REBAR" commit -m "contract: edit A, OLD 1.1" architecture/CONTRACT-A.1.0.md >/dev/null 2>&1 || exit 1

    g checkout -q main
    g merge -q --squash feature >/dev/null 2>&1
    g checkout HEAD -- .rebar/integrity.json
    g commit -q -m "feature (squash merge)"
  ) || fail "building the drifted repo in $dir"
}

R="$TMP/repo"
drifted_repo "$R"
rb() { ( cd "$R" && "$REBAR" "$@" ) 2>&1; }

# --- T1: verify names the fix -------------------------------------------------
out="$(rb verify)"
contains "$out" 'CONTRACT-A.1.0.md.*MODIFIED' || fail "T1: fixture did not drift (A not MODIFIED): $out"
contains "$out" 'architecture/CONTRACT-OLD.1.0.md' || fail "T1: fixture did not drift (OLD.1.0 not Missing): $out"
check "T1: verify prints rebar commit <paths> for MODIFIED files" \
  contains "$out" -F 'rebar commit -m'
check "T1: verify says OLD.1.0 was deleted by an earlier commit and prints --prune-missing" \
  contains "$out" -F -- '--prune-missing'

# --- T2: a stale entry doesn't raise the contract_count floor -----------------
R2="$TMP/ratchet"
cp -R "$R" "$R2"
echo "edit" >> "$R2/architecture/CONTRACT-OLD.1.1.md"
out="$( cd "$R2" && "$REBAR" commit -m "edit OLD 1.1" architecture/CONTRACT-OLD.1.1.md 2>&1 )" \
  || fail "T2: committing an edit to OLD.1.1: $out"
echo "edit" >> "$R2/architecture/CONTRACT-B.1.0.md"
out="$( cd "$R2" && "$REBAR" commit -m "edit B" architecture/CONTRACT-B.1.0.md 2>&1 )"
check "T2: the commit after tracking OLD.1.1 passes the contract_count ratchet" \
  eval '! contains "$out" "ratchet violation"'

# --- T3: re-sign named unchanged files ----------------------------------------
before="$(cd "$R" && g rev-parse HEAD)"
out="$(rb commit -m "chore(rebar): refresh integrity entries" \
  architecture/CONTRACT-A.1.0.md architecture/CONTRACT-OLD.1.1.md)"
check "T3: rebar commit re-signs named unchanged files (was: nothing staged)" \
  eval '[ "$(cd "$R" && g rev-parse HEAD)" != "$before" ]'
msg="$(cd "$R" && g log -1 --format=%B)"
check "T3: the commit message lists Integrity-refreshed: paths" \
  contains "$msg" -F 'Integrity-refreshed: architecture/CONTRACT-A.1.0.md'
check "T3: a committed file with no entry is listed as Integrity-added:" \
  contains "$msg" -F 'Integrity-added: architecture/CONTRACT-OLD.1.1.md'
check "T3: the refresh changed only the manifest" \
  eval '[ "$(cd "$R" && g show --name-only --format= HEAD)" = ".rebar/integrity.json" ]'

# --- T4: prune entries of deleted files ---------------------------------------
R4="$TMP/prune-named"
cp -R "$R" "$R4"
out="$( cd "$R4" && "$REBAR" commit -m "chore(rebar): prune" architecture/CONTRACT-OLD.1.0.md 2>&1 )"
check "T4: naming a deleted file prunes its entry (was: pathspec did not match)" \
  contains "$(cd "$R4" && g log -1 --format=%B)" -F 'Integrity-pruned: architecture/CONTRACT-OLD.1.0.md'
out="$(rb commit --prune-missing -m "chore(rebar): prune integrity entries of deleted files")"
check "T4: --prune-missing prunes every stale entry" \
  contains "$(cd "$R" && g log -1 --format=%B)" -F 'Integrity-pruned: architecture/CONTRACT-OLD.1.0.md'
check "T4: pruning the entry of a renamed contract lowers no floor" \
  eval '! contains "$(cd "$R" && g log -1 --format=%B)" -F "Ratchet-lowered"'

# --- T5: clean after the repair -----------------------------------------------
out="$(rb verify --strict)"
check "T5: verify --strict is clean after the repair" contains "$out" -F 'Integrity verified'

# --- T6: Python bytecode is not a test file -----------------------------------
mkdir -p "$R/tests/__pycache__"
printf '\0' > "$R/tests/__pycache__/test_example.cpython-311-pytest-9.2.0.pyc"
out="$(rb verify)"
check "T6: verify doesn't list __pycache__/test_*.pyc as untracked" \
  eval '! contains "$out" -F ".pyc"'
check "T6: test_file_count counts only test_example.py" \
  contains "$out" -E 'test_file_count: 1 '

# --- T7: a plain-git test deletion keeps its floors ---------------------------
R7="$TMP/deleted-test"
cp -R "$R" "$R7"
rm -rf "$R7/tests/__pycache__"
rb7() { ( cd "$R7" && "$REBAR" "$@" ) 2>&1; }
printf 'def test_y():\n    assert 1\n    assert 2\n' > "$R7/tests/test_other.py"
out="$(rb7 commit -m "test: add test_other" tests/test_other.py)" || fail "T7: adding test_other.py: $out"
( cd "$R7" && g rm -q tests/test_example.py && g commit -q -m "plain git: drop a test" ) || fail "T7: plain git deletion"
out="$(rb7 verify)"
check "T7: verify reports the test_file_count ratchet violation" \
  contains "$out" -E 'test_file_count: 1 \(min 2\)  VIOLATION'
check "T7: verify says the entry still counts toward the floors" \
  contains "$out" -F 'tests/test_example.py (deleted by an earlier commit; still counts toward the ratchet floors)'
check "T7: verify doesn't offer a plain --prune-missing" \
  eval '! contains "$out" -F -- "--prune-missing -m"'
before="$(cd "$R7" && g rev-parse HEAD)"
out="$(rb7 commit --prune-missing -m "chore(rebar): prune")"
check "T7: --prune-missing is refused" contains "$out" -F 'refusing to prune the entries of tests/test_example.py'
check "T7: the refused prune made no commit" eval '[ "$(cd "$R7" && g rev-parse HEAD)" = "$before" ]'
out="$(rb7 commit --prune-missing --allow-floor-drop -m "test: retire test_example")"
check "T7: --prune-missing --allow-floor-drop commits the recorded drop" \
  eval '[ "$(cd "$R7" && g rev-parse HEAD)" != "$before" ]'
msg="$(cd "$R7" && g log -1 --format=%B)"
check "T7: --allow-floor-drop records Ratchet-lowered: test_file_count 2 -> 1" \
  contains "$msg" -F 'Ratchet-lowered: test_file_count 2 -> 1'
check "T7: --allow-floor-drop records Ratchet-lowered: total_assertions" \
  contains "$msg" -F 'Ratchet-lowered: total_assertions 3 -> 2'
check "T7: verify --strict is clean after the recorded drop" \
  contains "$(rb7 verify --strict)" -F 'Integrity verified'

# --- T8: assume-unchanged edits are not re-signed -----------------------------
R8="$TMP/assume-unchanged"
cp -R "$R7" "$R8"
( cd "$R8" && g update-index --assume-unchanged architecture/CONTRACT-B.1.0.md )
echo "tampered" >> "$R8/architecture/CONTRACT-B.1.0.md"
before="$(cd "$R8" && g rev-parse HEAD)"
out="$( cd "$R8" && "$REBAR" commit -m "refresh" architecture/CONTRACT-B.1.0.md 2>&1 )"
check "T8: a refresh of an assume-unchanged edit is refused" \
  contains "$out" -F 'refusing to sign architecture/CONTRACT-B.1.0.md'
check "T8: no commit was made" eval '[ "$(cd "$R8" && g rev-parse HEAD)" = "$before" ]'

[ "$failures" -eq 0 ] || fail "$failures check(s) failed"
