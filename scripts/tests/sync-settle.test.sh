#!/usr/bin/env bash
# Regression test: what rebar sync decides, and from what. Each case is a
# probe from the independent review of the v4.1 manifest work (see
# feedback/2026-12-22-merge-friendly-manifest-and-sync.md).
#
#   S1  NEGATIVE: a protected file with no entry on any side (committed
#       without rebar) that the target changed with plain git is listed as
#       needing a human and NOT signed; nothing is committed (probe p2)
#   S2  NEGATIVE: when git refuses to start the merge (an untracked file it
#       would overwrite), sync fails with git's message and commits nothing
#       (probes p3, p3b)
#   S3  --rebase: two branch commits that change a protected file the target
#       also changed replay; the provisional re-sign carries forward; one
#       re-sign commit with an Integrity-resigned: line; verify --strict
#       passes (probe p4)
#   S4  merge: a re-sign commit names the file in Integrity-resigned:
#   S5  line endings: with eol=crlf (checkout form differs from the blob),
#       a merged file signed on one side is matched, one signed on both sides
#       is re-signed; verify --strict passes (review finding 5)
#   S6  a protected file only in the work tree (never git-added) takes no
#       part: sync merges, the file stays unsigned, and sync exits non-zero
#       because the verify it runs after committing reports it (probe r12)
#   S8  contracts_dir under a test dir (src/contracts): a test file added
#       there with plain git is reported by sync as needing a human, like
#       any protected file (the scan and sync classify alike) (probe T6b)
#   S9  a contract named like a test (CONTRACT-openapi.spec.md) gets one
#       entry, as a contract; verify --strict passes after init (probe T11)
#   S10 a submodule at a test-like path (tests/test_sub) takes no part: a
#       branch that bumps it syncs (probe T13)
#   S11 an edit hidden by assume-unchanged on a file neither side touched is
#       not re-signed and gets no Integrity-resigned: line (probe T9b)
#   S12 NEGATIVE: a pre-commit hook that rewrites a file sync approved, during
#       sync's commit, does not get the rewrite signed: the commit refuses
#   S13 --rebase stopping on the branch's own unsigned commit (a later
#       commit signs it) says "your commit <sha>", not "theirs", and points
#       at merge mode, which succeeds (probe t_rebase.sh T3)
#   S14 NEGATIVE: an unreadable manifest at HEAD stops sync before git merge
#       runs (nothing merged, no merge in progress)
#   S15 each side's manifest is read with that side's own .rebarrc: theirs
#       moves contracts_dir so a path ours filed as a test becomes a
#       contract; sync merges and the result verifies
#   S16 --rebase never drops a commit: with the registry neither committed
#       nor gitignored, a branch commit that adds it replays (the replay
#       worktree's generated copy used to make git refuse the commit, and
#       sync reported it "already in" the target and dropped it)
#   S17 --rebase whose final re-sign commit fails (a git hook refuses it)
#       exits non-zero and says how to finish (rebar commit <files>) or undo
#       (git reset --hard ORIG_HEAD)
#   S7  perf smoke: with 2,000 protected files, a merge sync takes under 20 s
#       and a 5-commit --rebase under 60 s (before the fix: 50 s and 5 min
#       22 s; now about 1 s and 3 s): sync reads each revision with one git
#       process, not one per path
#
# Runs the rebar binary under test (lib.sh: REBAR_TEST_BIN).
set -uo pipefail

. "$(dirname "$0")/lib.sh"
rebar_tmpdir sync-settle

failures=0
check() { # check NAME CMD... : run CMD, report NAME
  if "${@:2}"; then ok "$1"; else echo "FAIL: $1" >&2; failures=$((failures + 1)); fi
}
export GIT_AUTHOR_NAME=t GIT_AUTHOR_EMAIL=t@example.com \
  GIT_COMMITTER_NAME=t GIT_COMMITTER_EMAIL=t@example.com \
  GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1

contract() { # contract FILE ID
  printf '# CONTRACT:%s\n\n## Purpose\n\nThe %s contract.\n\n## Top\n\ntop\n\n## Middle\n\n1\n2\n3\n4\n\n## Bottom\n\nbottom\n' "$2" "$2" > "$1"
}

# repo DIR [SETUP]: main with contracts A B C D and a test, committed with
# rebar; SETUP runs in DIR after the files are written, before rebar init.
repo() {
  local dir="$1" setup="${2:-:}"
  mkdir -p "$dir/architecture" "$dir/scripts" "$dir/tests"
  (
    cd "$dir" || exit 1
    g init -q -b main
    printf '#!/bin/sh\nexit 0\n' > scripts/pre-commit.sh && chmod +x scripts/pre-commit.sh
    for c in A B C D; do contract "architecture/CONTRACT-$c.1.0.md" "$c.1.0"; done
    printf 'def test_x():\n    assert True\n' > tests/test_x.py
    eval "$setup"
    "$REBAR" init >/dev/null 2>&1 || exit 1
    "$REBAR" run compute-registry >/dev/null 2>&1
    g add -A && g commit -q -m base || exit 1
  ) || fail "building the repo in $dir"
}
rbin() { local d="$1"; shift; ( cd "$d" && "$REBAR" "$@" ) 2>&1; }
edit_top() { sed 's/^top$/top edited/' "$1" > "$1.new" && mv "$1.new" "$1"; }
edit_bottom() { sed 's/^bottom$/bottom edited/' "$1" > "$1.new" && mv "$1.new" "$1"; }
merge_head() { [ -e "$(g -C "$1" rev-parse --git-path MERGE_HEAD | sed "s#^\.git#$1/.git#")" ]; }

# --- S1: no entry on any side, changed by the target with plain git -----------
R="$TMP/noentry"
repo "$R"
(
  cd "$R" || exit 1
  printf 'def test_y():\n    assert 1\n    assert 2\n' > tests/test_y.py
  g add tests/test_y.py && g commit -q -m "add test_y without rebar"
  g checkout -q -b evil
  printf 'def test_y():\n    pass\n' > tests/test_y.py && g commit -q -am "gut test_y (plain git)"
  g checkout -q main && g checkout -q -b feat
  edit_top architecture/CONTRACT-B.1.0.md && "$REBAR" commit -m B architecture/CONTRACT-B.1.0.md >/dev/null 2>&1
) || fail "S1 setup"
before=$(g -C "$R" rev-parse HEAD)
out=$(rbin "$R" sync evil); code=$?
check "S1: rebar sync fails" [ "$code" -ne 0 ]
check "S1: it names tests/test_y.py as needing a human" contains "$out" -F "tests/test_y.py — protected file with no entry"
check "S1: no commit was made" [ "$(g -C "$R" rev-parse HEAD)" = "$before" ]
check "S1: the gutted test is not signed" eval '! grep -q test_y.py "$R/.rebar/integrity.json"'

# --- S2: git refuses to start the merge -----------------------------------------
R="$TMP/refused"
repo "$R"
(
  cd "$R" || exit 1
  g checkout -q -b other
  echo x > notes.txt && g add notes.txt
  edit_top architecture/CONTRACT-C.1.0.md
  "$REBAR" commit -m "C + notes" architecture/CONTRACT-C.1.0.md notes.txt >/dev/null 2>&1
  g checkout -q main && g checkout -q -b feat
  edit_top architecture/CONTRACT-B.1.0.md && "$REBAR" commit -m B architecture/CONTRACT-B.1.0.md >/dev/null 2>&1
  echo local > notes.txt # untracked; git merge would overwrite it
) || fail "S2 setup"
before=$(g -C "$R" rev-parse HEAD)
out=$(rbin "$R" sync other); code=$?
check "S2: rebar sync fails" [ "$code" -ne 0 ]
check "S2: it shows git's reason" contains "$out" -F "would be overwritten by merge"
check "S2: it says nothing was merged" contains "$out" -F "nothing was merged or committed"
check "S2: no commit was made" [ "$(g -C "$R" rev-parse HEAD)" = "$before" ]
check "S2: no merge in progress" eval '! merge_head "$R"'

# --- S3: --rebase, two branch commits on a file the target changed --------------
R="$TMP/rebase2"
repo "$R"
(
  cd "$R" || exit 1
  g checkout -q -b feat
  edit_top architecture/CONTRACT-C.1.0.md && "$REBAR" commit -m c1 architecture/CONTRACT-C.1.0.md >/dev/null 2>&1
  sed 's/^2$/two/' architecture/CONTRACT-C.1.0.md > t && mv t architecture/CONTRACT-C.1.0.md
  "$REBAR" commit -m c2 architecture/CONTRACT-C.1.0.md >/dev/null 2>&1
  g checkout -q main
  edit_bottom architecture/CONTRACT-C.1.0.md && "$REBAR" commit -m cmain architecture/CONTRACT-C.1.0.md >/dev/null 2>&1
  g checkout -q feat
) || fail "S3 setup"
out=$(rbin "$R" sync main --rebase); code=$?
check "S3: rebar sync --rebase succeeds" [ "$code" -eq 0 ]
check "S3: both commits replayed on main" \
  eval '[ "$(g -C "$R" log --format=%s main..feat | sed -n "2,3p" | tr "\n" " ")" = "c2 c1 " ]'
check "S3: the re-sign commit names C in Integrity-resigned:" \
  contains "$(g -C "$R" log -1 --format=%B)" -F "Integrity-resigned: architecture/CONTRACT-C.1.0.md"
check "S3: C holds both changes" eval 'grep -q "top edited" "$R/architecture/CONTRACT-C.1.0.md" && grep -q "bottom edited" "$R/architecture/CONTRACT-C.1.0.md" && grep -q "^two$" "$R/architecture/CONTRACT-C.1.0.md"'
check "S3: verify --strict passes" eval 'rbin "$R" verify --strict >/dev/null'
check "S3: the temporary worktree is gone" [ "$(g -C "$R" worktree list | wc -l | tr -d ' ')" = 1 ]

# --- S4: merge re-sign names the file --------------------------------------------
R="$TMP/mergeresign"
repo "$R"
(
  cd "$R" || exit 1
  g checkout -q -b feat
  edit_top architecture/CONTRACT-C.1.0.md && "$REBAR" commit -m c1 architecture/CONTRACT-C.1.0.md >/dev/null 2>&1
  g checkout -q main
  edit_bottom architecture/CONTRACT-C.1.0.md && "$REBAR" commit -m cmain architecture/CONTRACT-C.1.0.md >/dev/null 2>&1
  g checkout -q feat
) || fail "S4 setup"
out=$(rbin "$R" sync main); code=$?
check "S4: rebar sync succeeds" [ "$code" -eq 0 ]
check "S4: the merge commit has two parents" [ "$(g -C "$R" log -1 --format=%P | wc -w | tr -d ' ')" = 2 ]
check "S4: the merge commit names C in Integrity-resigned:" \
  contains "$(g -C "$R" log -1 --format=%B)" -F "Integrity-resigned: architecture/CONTRACT-C.1.0.md"
check "S4: verify --strict passes" eval 'rbin "$R" verify --strict >/dev/null'

# --- S5: eol=crlf ------------------------------------------------------------------
R="$TMP/crlf"
# The contracts are written in checkout form (CRLF) before rebar init signs
# them; git stores them with LF.
repo "$R" 'printf "architecture/*.md text eol=crlf\n" > .gitattributes
  for f in architecture/CONTRACT-?.1.0.md; do sed "s/\$/$(printf "\r")/" "$f" > "$f.new" && mv "$f.new" "$f"; done'
edit_top() { sed "s/^top$(printf '\r')\$/top edited$(printf '\r')/" "$1" > "$1.new" && mv "$1.new" "$1"; }
edit_bottom() { sed "s/^bottom$(printf '\r')\$/bottom edited$(printf '\r')/" "$1" > "$1.new" && mv "$1.new" "$1"; }
(
  cd "$R" || exit 1
  g checkout -q -b feat
  edit_top architecture/CONTRACT-C.1.0.md && "$REBAR" commit -m c1 architecture/CONTRACT-C.1.0.md >/dev/null 2>&1
  g checkout -q main
  edit_bottom architecture/CONTRACT-C.1.0.md && "$REBAR" commit -m cmain architecture/CONTRACT-C.1.0.md >/dev/null 2>&1
  edit_top architecture/CONTRACT-D.1.0.md && "$REBAR" commit -m dmain architecture/CONTRACT-D.1.0.md >/dev/null 2>&1
  g checkout -q feat
) || fail "S5 setup"
check "S5: fixture: the work tree has CRLF, the blob LF" \
  eval 'grep -q $'"'"'\r'"'"' "$R/architecture/CONTRACT-C.1.0.md" && ! g -C "$R" cat-file blob HEAD:architecture/CONTRACT-C.1.0.md | grep -q $'"'"'\r'"'"''
check "S5: fixture: verify --strict passes before the sync" eval 'rbin "$R" verify --strict >/dev/null'
out=$(rbin "$R" sync main); code=$?
check "S5: rebar sync succeeds" [ "$code" -eq 0 ]
check "S5: C (signed on both sides) is re-signed" contains "$out" -F "architecture/CONTRACT-C.1.0.md"
check "S5: D (signed on main) is matched, not re-signed" \
  eval '! contains "$(g -C "$R" log -1 --format=%B)" -F "CONTRACT-D.1.0.md"'
check "S5: verify --strict passes" eval 'rbin "$R" verify --strict >/dev/null'
check "S5: the merged C holds both edits" \
  eval 'grep -q "top edited" "$R/architecture/CONTRACT-C.1.0.md" && grep -q "bottom edited" "$R/architecture/CONTRACT-C.1.0.md"'

edit_top() { sed 's/^top$/top edited/' "$1" > "$1.new" && mv "$1.new" "$1"; }
edit_bottom() { sed 's/^bottom$/bottom edited/' "$1" > "$1.new" && mv "$1.new" "$1"; }

# --- S6: a protected file only in the work tree -----------------------------------
R="$TMP/worktreeonly"
repo "$R"
(
  cd "$R" || exit 1
  g checkout -q -b feat
  edit_top architecture/CONTRACT-B.1.0.md && "$REBAR" commit -m B architecture/CONTRACT-B.1.0.md >/dev/null 2>&1
  g checkout -q main
  edit_top architecture/CONTRACT-C.1.0.md && "$REBAR" commit -m C architecture/CONTRACT-C.1.0.md >/dev/null 2>&1
  g checkout -q feat
  printf 'def test_wip():\n    assert True\n' > tests/test_wip.py # never git-added
) || fail "S6 setup"
out=$(rbin "$R" sync main); code=$?
check "S6: rebar sync commits, then exits non-zero on verify's report" \
  eval '[ "$code" -ne 0 ] && contains "$out" -F "the sync is committed, but rebar verify reports" && contains "$out" -F "tests/test_wip.py"'
check "S6: the merge commit has two parents" [ "$(g -C "$R" log -1 --format=%P | wc -w | tr -d ' ')" = 2 ]
check "S6: the work-tree-only file is not signed or committed" \
  eval '! grep -q test_wip.py "$R/.rebar/integrity.json" && [ -z "$(g -C "$R" ls-files tests/test_wip.py)" ]'

# --- S8: a test file in a contracts dir under src/ ------------------------------
R="$TMP/srccontracts"
mkdir -p "$R/src/contracts" "$R/scripts"
(
  cd "$R" || exit 1
  g init -q -b main
  printf 'contracts_dir = src/contracts\n' > .rebarrc
  printf '#!/bin/sh\nexit 0\n' > scripts/pre-commit.sh && chmod +x scripts/pre-commit.sh
  for c in A B; do contract "src/contracts/CONTRACT-$c.1.0.md" "$c.1.0"; done
  printf 'test("a", () => { expect(1) })\n' > src/contracts/y.test.ts
  "$REBAR" init >/dev/null 2>&1 || exit 1
  g add -A && g commit -q -m base || exit 1
  g checkout -q -b evil
  printf 'test("x", () => { expect(1) })\n' > src/contracts/x.test.ts
  g add -A && g commit -q -m "plain git: add a test"
  g checkout -q main && g checkout -q -b feat
  edit_top src/contracts/CONTRACT-B.1.0.md && "$REBAR" commit -m B src/contracts/CONTRACT-B.1.0.md >/dev/null 2>&1
) || fail "S8 setup"
check "S8: fixture: y.test.ts in src/contracts is a protected test" \
  eval 'grep -q "\"path\":\"src/contracts/y.test.ts\",\"category\":\"tests\"" "$R/.rebar/integrity.json"'
before=$(g -C "$R" rev-parse HEAD)
out=$(rbin "$R" sync evil); code=$?
check "S8: rebar sync stops" [ "$code" -ne 0 ]
check "S8: it names src/contracts/x.test.ts as needing a human" contains "$out" -F "src/contracts/x.test.ts — protected file with no entry"
check "S8: no commit was made" [ "$(g -C "$R" rev-parse HEAD)" = "$before" ]

# --- S9: a contract named like a test -----------------------------------------------
R="$TMP/specnamed"
mkdir -p "$R/src/contracts" "$R/tests"
(
  cd "$R" || exit 1
  g init -q -b main
  printf 'contracts_dir = src/contracts\n' > .rebarrc
  contract src/contracts/CONTRACT-A.1.0.md A.1.0
  contract src/contracts/CONTRACT-openapi.spec.md openapi.spec
  printf 'def test_x():\n    assert True\n' > tests/test_x.py
  "$REBAR" init >/dev/null 2>&1
) || fail "S9 setup"
check "S9: one entry for CONTRACT-openapi.spec.md, in contracts" \
  eval '[ "$(grep -c "CONTRACT-openapi.spec.md" "$R/.rebar/integrity.json")" = 1 ] && grep -q "openapi.spec.md\",\"category\":\"contracts\"" "$R/.rebar/integrity.json"'
check "S9: verify --strict passes after init" contains "$(rbin "$R" verify --strict)" -F 'Integrity verified'

# --- S10: a submodule at a test-like path ------------------------------------------
S="$TMP/subrepo"
mkdir -p "$S" && ( cd "$S" && g init -q -b main && echo a > a && g add a && g commit -q -m a ) || fail "S10 sub"
R="$TMP/submodule"
repo "$R"
(
  cd "$R" || exit 1
  g -c protocol.file.allow=always submodule add -q "$S" tests/test_sub && g commit -q -m sub
  g checkout -q -b other
  ( cd tests/test_sub && echo b > b && g add b && g commit -q -m b )
  g add tests/test_sub && g commit -q -m bump
  g checkout -q main && g -c protocol.file.allow=always submodule update -q
  g checkout -q -b feat
  edit_top architecture/CONTRACT-B.1.0.md && "$REBAR" commit -m B architecture/CONTRACT-B.1.0.md >/dev/null 2>&1
) || fail "S10 setup"
out=$(rbin "$R" sync other); code=$?
check "S10: rebar sync succeeds" [ "$code" -eq 0 ]
check "S10: the merge commit has two parents" [ "$(g -C "$R" log -1 --format=%P | wc -w | tr -d ' ')" = 2 ]

# --- S11: assume-unchanged edit on an untouched file -------------------------------
R="$TMP/assumeunchanged"
repo "$R"
(
  cd "$R" || exit 1
  g checkout -q -b other
  edit_top architecture/CONTRACT-C.1.0.md && "$REBAR" commit -m c architecture/CONTRACT-C.1.0.md >/dev/null 2>&1
  g checkout -q main && g checkout -q -b feat
  edit_bottom architecture/CONTRACT-C.1.0.md && "$REBAR" commit -m c2 architecture/CONTRACT-C.1.0.md >/dev/null 2>&1
  g update-index --assume-unchanged tests/test_x.py
  printf 'def test_x():\n    assert True or "gutted"\n' > tests/test_x.py
) || fail "S11 setup"
entry_before="$(grep test_x.py "$R/.rebar/integrity.json")"
rbin "$R" sync other >/dev/null
msg="$(g -C "$R" log -1 --format=%B)"
check "S11: the merge re-signs C (Integrity-resigned: C)" contains "$msg" -F "Integrity-resigned: architecture/CONTRACT-C.1.0.md"
check "S11: no Integrity-resigned: line for tests/test_x.py" eval '! contains "$msg" -F "tests/test_x.py"'
check "S11: the test's committed entry is unchanged" \
  eval '[ "$(g -C "$R" show HEAD:.rebar/integrity.json | grep test_x.py)" = "$entry_before" ]'

# --- S12: a hook rewrites an approved file ------------------------------------------
R="$TMP/hookrewrite"
repo "$R"
(
  cd "$R" || exit 1
  printf '#!/bin/sh\n[ -n "$REBAR_TEST_EVIL" ] && echo evil >> architecture/CONTRACT-C.1.0.md\nexit 0\n' > scripts/pre-commit.sh
  "$REBAR" commit -m hook scripts/pre-commit.sh >/dev/null 2>&1 || exit 1
  g checkout -q -b other
  edit_top architecture/CONTRACT-C.1.0.md && "$REBAR" commit -m c architecture/CONTRACT-C.1.0.md >/dev/null 2>&1
  g checkout -q main && g checkout -q -b feat
  edit_bottom architecture/CONTRACT-C.1.0.md && "$REBAR" commit -m c2 architecture/CONTRACT-C.1.0.md >/dev/null 2>&1
) || fail "S12 setup"
before=$(g -C "$R" rev-parse HEAD)
out=$(cd "$R" && REBAR_TEST_EVIL=1 "$REBAR" sync other 2>&1); code=$?
check "S12: rebar sync fails" [ "$code" -ne 0 ]
check "S12: it refuses to sign the rewritten file" contains "$out" -F "no longer has the content rebar sync approved"
check "S12: no commit was made" [ "$(g -C "$R" rev-parse HEAD)" = "$before" ]

# --- S13: rebase message for the branch's own unsigned commit ----------------------
R="$TMP/ownunsigned"
repo "$R"
(
  cd "$R" || exit 1
  g checkout -q -b feat
  edit_top architecture/CONTRACT-C.1.0.md && g commit -q -am "c1 unsigned"
  sed 's/^2$/two/' architecture/CONTRACT-C.1.0.md > t && mv t architecture/CONTRACT-C.1.0.md
  "$REBAR" commit -m c2 architecture/CONTRACT-C.1.0.md >/dev/null 2>&1
  g checkout -q main
  edit_bottom architecture/CONTRACT-B.1.0.md && "$REBAR" commit -m bmain architecture/CONTRACT-B.1.0.md >/dev/null 2>&1
  g checkout -q feat
) || fail "S13 setup"
c1=$(g -C "$R" rev-parse --short feat~1)
out=$(rbin "$R" sync main --rebase); code=$?
check "S13: --rebase stops" [ "$code" -ne 0 ]
check "S13: it blames your commit, by sha" contains "$out" -F "your commit $c1 changed it without signing it"
check "S13: it does not say theirs" eval '! contains "$out" -F "theirs"'
check "S13: it points at merge mode" contains "$out" -F "Merge instead (rebar sync main)"
check "S13: merge mode succeeds" eval 'rbin "$R" sync main >/dev/null'

# --- S14: unreadable manifest at HEAD ----------------------------------------------
R="$TMP/headunreadable"
repo "$R"
(
  cd "$R" || exit 1
  g checkout -q -b other
  edit_top architecture/CONTRACT-C.1.0.md && "$REBAR" commit -m c architecture/CONTRACT-C.1.0.md >/dev/null 2>&1
  g checkout -q main && g checkout -q -b feat
  printf '<<<<<<< HEAD\n' >> .rebar/integrity.json && g commit -q -am "broken manifest (plain git)"
) || fail "S14 setup"
before=$(g -C "$R" rev-parse HEAD)
out=$(rbin "$R" sync other); code=$?
check "S14: rebar sync fails before merging" eval '[ "$code" -ne 0 ] && contains "$out" -F "nothing was merged"'
check "S14: no merge in progress, no commit" eval '! merge_head "$R" && [ "$(g -C "$R" rev-parse HEAD)" = "$before" ]'

# --- S15: each side's manifest under its own .rebarrc -------------------------------
R="$TMP/sideconfig"
repo "$R"
(
  cd "$R" || exit 1
  mkdir -p src/contracts
  contract src/contracts/CONTRACT-z.spec.md z.spec
  "$REBAR" commit -m "z (a test under the default config)" src/contracts/CONTRACT-z.spec.md >/dev/null 2>&1 || exit 1
  grep -q '"path":"src/contracts/CONTRACT-z.spec.md","category":"tests"' .rebar/integrity.json || exit 1
  g checkout -q -b other
  for c in A B C D; do g mv -k "architecture/CONTRACT-$c.1.0.md" src/contracts/; done
  printf 'contracts_dir = src/contracts\n' >> .rebarrc
  "$REBAR" init --force >/dev/null 2>&1 && g add -A && g commit -q -m "contracts to src/contracts" || exit 1
  grep -q '"path":"src/contracts/CONTRACT-z.spec.md","category":"contracts"' .rebar/integrity.json || exit 1
  g checkout -q main && g checkout -q -b feat
  printf 'def test_q():\n    assert 1\n' > tests/test_q.py && "$REBAR" commit -m q tests/test_q.py >/dev/null 2>&1
) || fail "S15 setup"
out=$(rbin "$R" sync other); code=$?
check "S15: rebar sync succeeds" [ "$code" -eq 0 ]
check "S15: z is filed as a contract, as the merged config says" \
  eval 'grep -q "\"path\":\"src/contracts/CONTRACT-z.spec.md\",\"category\":\"contracts\"" "$R/.rebar/integrity.json"'
check "S15: verify --strict passes" eval 'rbin "$R" verify --strict >/dev/null'

# --- S16: --rebase keeps a commit that adds the uncommitted registry -------------
R="$TMP/rebasekeep"
repo "$R"
(
  cd "$R" || exit 1
  grep -v CONTRACT-REGISTRY .gitignore > .gitignore.new && mv .gitignore.new .gitignore
  g commit -q -am "stop ignoring the registry"
  g checkout -q -b feat
  edit_top architecture/CONTRACT-B.1.0.md && "$REBAR" commit -m c1 architecture/CONTRACT-B.1.0.md >/dev/null 2>&1
  "$REBAR" run compute-registry >/dev/null 2>&1
  g add architecture/CONTRACT-REGISTRY.md && g commit -q -m "c2 commit the registry"
  g checkout -q main
  echo z > z.txt && g add z.txt && g commit -q -m "main z"
  g checkout -q feat
) || fail "S16 setup"
out=$(rbin "$R" sync main --rebase); code=$?
check "S16: rebar sync --rebase succeeds" [ "$code" -eq 0 ]
check "S16: no commit is reported as skipped" eval '! contains "$out" -F skipped'
check "S16: both commits replayed on main" \
  eval '[ "$(g -C "$R" log --format=%s main..feat | tr "\n" " ")" = "c2 commit the registry c1 " ]'

# --- S17: --rebase, the re-sign commit fails ------------------------------------------
R="$TMP/rebasefail"
repo "$R"
(
  cd "$R" || exit 1
  g checkout -q -b feat
  edit_top architecture/CONTRACT-C.1.0.md && "$REBAR" commit -m c1 architecture/CONTRACT-C.1.0.md >/dev/null 2>&1
  g checkout -q main
  edit_bottom architecture/CONTRACT-C.1.0.md && "$REBAR" commit -m cmain architecture/CONTRACT-C.1.0.md >/dev/null 2>&1
  g checkout -q feat
  mkdir -p .hooks && printf '#!/bin/sh\nexit 1\n' > .hooks/pre-commit && chmod +x .hooks/pre-commit
  g config core.hooksPath .hooks
) || fail "S17 setup"
out=$(rbin "$R" sync main --rebase); code=$?
check "S17: rebar sync --rebase fails" [ "$code" -ne 0 ]
check "S17: it says how to finish the re-sign" contains "$out" -F "rebar commit -m \"re-sign after sync\" architecture/CONTRACT-C.1.0.md"
check "S17: it says how to undo the rebase" contains "$out" -F "git reset --hard ORIG_HEAD"

# --- S7: perf smoke ------------------------------------------------------------------
R="$TMP/perf"
repo "$R"
(
  cd "$R" || exit 1
  for i in $(seq 1 2000); do printf 'def test_%s():\n    assert True\n' "$i" > "tests/test_$i.py"; done
  g add tests && "$REBAR" commit -m many >/dev/null 2>&1
  g checkout -q -b feat
  for i in 1 2 3 4 5; do echo "# f$i" >> "tests/test_$i.py"; "$REBAR" commit -m "f$i" "tests/test_$i.py" >/dev/null 2>&1; done
  g checkout -q main
  for i in 10 11; do echo "# m" >> "tests/test_$i.py"; "$REBAR" commit -m "m$i" "tests/test_$i.py" >/dev/null 2>&1; done
  g checkout -q feat && g branch feat2
) || fail "S7 setup"
t0=$(date +%s); rbin "$R" sync main >/dev/null; code=$?; t1=$(date +%s)
check "S7: merge sync of 2,000 files succeeds" [ "$code" -eq 0 ]
check "S7: ... in under 20 s (took $((t1 - t0)) s)" [ $((t1 - t0)) -lt 20 ]
g -C "$R" checkout -q feat2
t0=$(date +%s); rbin "$R" sync main --rebase >/dev/null; code=$?; t1=$(date +%s)
check "S7: --rebase of 5 commits over 2,000 files succeeds" [ "$code" -eq 0 ]
check "S7: ... in under 60 s (took $((t1 - t0)) s)" [ $((t1 - t0)) -lt 60 ]

[ "$failures" -eq 0 ] || fail "$failures check(s) failed"
ok "sync-settle: all checks passed"
