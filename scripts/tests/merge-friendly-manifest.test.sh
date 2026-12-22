#!/usr/bin/env bash
# Regression test: the v4.1 manifest (schema 2.0) merges with plain git, and rebar sync
# settles what plain git cannot. See
# feedback/2026-12-22-merge-friendly-manifest-and-sync.md.
#
# No merge driver anywhere: `g` runs git with no hooks and no rebar config, as
# a forge merge button merges.
#
#   T1  rebar init writes schema 2.0 (one line per entry, blank line
#       between), and leaves the registry out of the manifest and out of git
#   T2  branches that edit neighbouring entries and add entries in different
#       gaps merge with plain git; verify --strict passes with no re-sign
#   T3  two branches that change the same protected file conflict on exactly
#       one manifest line; rebar sync merges, re-signs the cleanly merged
#       file (each side signed its own version), commits a merge commit, and
#       verify --strict passes
#   T4  rebar sync --rebase does the same with linear history
#   T5  NEGATIVE: a protected file changed with plain git on the target is not
#       signed by rebar sync: it is listed, nothing is committed, verify
#       --strict fails
#   T6  NEGATIVE: the same under --rebase leaves the branch unchanged
#   T7  NEGATIVE: an unsigned edit made during a merge fails verify --strict,
#       and rebar sync refuses a dirty work tree
#   T8  migration: a schema 1.0 manifest that tracks a committed registry is
#       moved by rebar migrate-manifest in one commit; verify --strict passes;
#       a migration whose commit fails is rolled back; NEGATIVE: with
#       anything staged (a protected file edited with plain git, say)
#       migrate-manifest refuses and changes nothing, so it never signs it
#   T9  the registry is checked, not signed: compute-registry --check (in
#       rebar verify) catches a missing or stale committed registry; a stale
#       uncommitted local copy is reported, not failed, and not rewritten;
#       rebar push refuses a stale committed registry even with
#       SKIP_REGISTRY=1
#
# Runs the rebar binary under test (lib.sh: REBAR_TEST_BIN).
set -uo pipefail

. "$(dirname "$0")/lib.sh"
rebar_tmpdir merge-friendly-manifest

failures=0
check() { # check NAME CMD... : run CMD, report NAME
  if "${@:2}"; then ok "$1"; else echo "FAIL: $1" >&2; failures=$((failures + 1)); fi
}
export GIT_AUTHOR_NAME=t GIT_AUTHOR_EMAIL=t@example.com \
  GIT_COMMITTER_NAME=t GIT_COMMITTER_EMAIL=t@example.com \
  GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1

contract() { # contract FILE ID: a contract with a purpose, a body, and room to edit
  printf '# CONTRACT:%s\n\n## Purpose\n\nThe %s contract.\n\n## Top\n\ntop\n\n## Middle\n\n1\n2\n3\n4\n\n## Bottom\n\nbottom\n' "$2" "$2" > "$1"
}

# repo DIR: main with contracts A B C D (A and B adjacent in the manifest), a
# test, committed with rebar.
repo() {
  local dir="$1"
  mkdir -p "$dir/architecture" "$dir/scripts" "$dir/tests"
  (
    cd "$dir" || exit 1
    g init -q -b main
    printf '#!/bin/sh\nexit 0\n' > scripts/pre-commit.sh && chmod +x scripts/pre-commit.sh
    for c in A B C D; do contract "architecture/CONTRACT-$c.1.0.md" "$c.1.0"; done
    printf 'def test_x():\n    assert True\n' > tests/test_x.py
    "$REBAR" init >/dev/null 2>&1 || exit 1
    "$REBAR" run compute-registry >/dev/null 2>&1
    g add -A && g commit -q -m base || exit 1
  ) || fail "building the repo in $dir"
}
rbin() { local d="$1"; shift; ( cd "$d" && "$REBAR" "$@" ) 2>&1; }
edit_top() { sed 's/^top$/top edited/' "$1" > "$1.new" && mv "$1.new" "$1"; }
edit_bottom() { sed 's/^bottom$/bottom edited/' "$1" > "$1.new" && mv "$1.new" "$1"; }

# --- T1: layout ------------------------------------------------------------------
R="$TMP/layout"
repo "$R"
M="$R/.rebar/integrity.json"
check "T1: the header line has schema_version 2.0" contains "$(head -1 "$M")" -F '"schema_version":"2.0"'
check "T1: one line per entry, blank line between" \
  eval '[ "$(grep -c "\"path\":" "$M")" = 7 ] && [ "$(sed -n 2p "$M")" = "" ] && [ "$(sed -n 4p "$M")" = "" ]'
check "T1: entries are sorted by path" \
  eval '[ "$(grep -o "\"path\":\"[^\"]*\"" "$M")" = "$(grep -o "\"path\":\"[^\"]*\"" "$M" | LC_ALL=C sort)" ]'
check "T1: no modified_at" eval '! contains "$(cat "$M")" -F modified_at'
check "T1: the registry has no entry" eval '! contains "$(cat "$M")" -F CONTRACT-REGISTRY'
check "T1: the registry is generated but not committed (gitignored)" \
  eval '[ -f "$R/architecture/CONTRACT-REGISTRY.md" ] && [ -z "$(cd "$R" && g ls-files architecture/CONTRACT-REGISTRY.md)" ]'
check "T1: verify --strict passes" contains "$(rbin "$R" verify --strict)" -F 'Integrity verified'

# --- T2: plain git merge of neighbouring entries and new entries ----------------
R2="$TMP/neighbours"
repo "$R2"
(
  cd "$R2" || exit 1
  g checkout -q -b fa
  edit_top architecture/CONTRACT-A.1.0.md
  contract architecture/CONTRACT-A2.1.0.md A2.1.0   # new, in the A|B gap
  "$REBAR" commit -m "A, A2" architecture/CONTRACT-A.1.0.md architecture/CONTRACT-A2.1.0.md >/dev/null 2>&1 || exit 1
  g checkout -q -b fb main
  edit_top architecture/CONTRACT-B.1.0.md            # A's neighbour
  contract architecture/CONTRACT-C2.1.0.md C2.1.0    # new, in the C|D gap
  "$REBAR" commit -m "B, C2" architecture/CONTRACT-B.1.0.md architecture/CONTRACT-C2.1.0.md >/dev/null 2>&1 || exit 1
) || fail "T2: building the branches"
out="$(cd "$R2" && g merge --no-edit fa 2>&1)"; code=$?
check "T2: plain git merges neighbouring and new entries without a conflict" eval '[ $code -eq 0 ]'
check "T2: verify --strict passes right after the merge (nothing to re-sign)" \
  contains "$(rbin "$R2" verify --strict)" -F 'Integrity verified'

# same_file_branches DIR: fa edits C's top, fb edits C's bottom (C merges
# cleanly), each signed; fb also edits A.
same_file_branches() {
  repo "$1"
  (
    cd "$1" || exit 1
    g checkout -q -b fa
    edit_top architecture/CONTRACT-C.1.0.md
    "$REBAR" commit -m "C top" architecture/CONTRACT-C.1.0.md >/dev/null 2>&1 || exit 1
    g checkout -q -b fb main
    edit_bottom architecture/CONTRACT-C.1.0.md
    edit_top architecture/CONTRACT-A.1.0.md
    "$REBAR" commit -m "C bottom, A" architecture/CONTRACT-C.1.0.md architecture/CONTRACT-A.1.0.md >/dev/null 2>&1 || exit 1
  ) || fail "building same-file branches in $1"
}

# --- T3: same file: one-line conflict; rebar sync settles it ----------------------
R3="$TMP/same-file"
same_file_branches "$R3"
out="$(cd "$R3" && g merge --no-edit fa 2>&1)"
check "T3: plain git conflicts on the manifest" contains "$out" -F 'CONFLICT (content): Merge conflict in .rebar/integrity.json'
check "T3: ... and merges the contract itself" eval '! contains "$out" -F "Merge conflict in architecture/CONTRACT-C"'
conflict="$(awk '/^<<<<<<<|^>>>>>>>/{inside=!inside; next} inside' "$R3/.rebar/integrity.json")"
check "T3: the conflict is one entry line per side, both for C" \
  eval '[ "$(count_matches "$conflict" -F "\"path\":")" = 2 ] && [ "$(count_matches "$conflict" -F CONTRACT-C.1.0.md)" = 2 ]'
( cd "$R3" && g merge --abort )
out="$(rbin "$R3" sync fa)"; code=$?
check "T3: rebar sync fa succeeds" eval '[ $code -eq 0 ]'
check "T3: rebar sync re-signs C, merged from two signed versions" contains "$out" -E '^  architecture/CONTRACT-C.1.0.md$'
check "T3: rebar sync made a merge commit" \
  eval '[ "$(cd "$R3" && g rev-list --parents -1 HEAD | wc -w | tr -d " ")" = 3 ]'
check "T3: verify --strict passes after rebar sync" contains "$(rbin "$R3" verify --strict)" -F 'Integrity verified'
check "T3: A's entry is fb's own line (kept, not rewritten)" \
  eval '[ "$(cd "$R3" && g show fb:.rebar/integrity.json | grep CONTRACT-A.1.0)" = "$(grep CONTRACT-A.1.0 "$R3/.rebar/integrity.json")" ]'

# --- T4: rebar sync --rebase ---------------------------------------------------------
R4="$TMP/rebase"
same_file_branches "$R4"
out="$(rbin "$R4" sync fa --rebase)"; code=$?
check "T4: rebar sync --rebase succeeds" eval '[ $code -eq 0 ]'
check "T4: history is linear on top of fa" \
  eval '[ -z "$(cd "$R4" && g rev-list --merges fa..HEAD)" ] && (cd "$R4" && g merge-base --is-ancestor fa HEAD)'
check "T4: verify --strict passes after rebar sync --rebase" contains "$(rbin "$R4" verify --strict)" -F 'Integrity verified'

# --- T5: NEGATIVE: an unsigned change on the target is not signed ------------------
R5="$TMP/unsigned"
same_file_branches "$R5"
( cd "$R5" && g checkout -q fa && echo "unsigned" >> architecture/CONTRACT-D.1.0.md \
  && g commit -q -am "plain git edit of D" && g checkout -q fb ) || fail "T5: building"
before="$(cd "$R5" && g rev-parse HEAD)"
out="$(rbin "$R5" sync fa)"; code=$?
check "T5: rebar sync fails" eval '[ $code -ne 0 ]'
check "T5: it names D as needing a human" contains "$out" -E '✗ architecture/CONTRACT-D.1.0.md — theirs \([^)]*\) changed it without signing'
check "T5: no commit was made" eval '[ "$(cd "$R5" && g rev-parse HEAD)" = "$before" ]'
check "T5: verify --strict fails on D" \
  eval '! (cd "$R5" && "$REBAR" verify --strict >/dev/null 2>&1) && contains "$(rbin "$R5" verify)" -E "✗ CONTRACT-D.1.0.md +MODIFIED"'
( cd "$R5" && g merge --abort )

# --- T6: NEGATIVE under --rebase ------------------------------------------------------
R6="$TMP/unsigned-rebase"
same_file_branches "$R6"
( cd "$R6" && g checkout -q fb && echo "unsigned" >> architecture/CONTRACT-D.1.0.md \
  && g commit -q -am "plain git edit of D on the branch" ) || fail "T6: building"
before="$(cd "$R6" && g rev-parse HEAD)"
out="$(rbin "$R6" sync fa --rebase)"; code=$?
check "T6: rebar sync --rebase fails on the unsigned change" eval '[ $code -ne 0 ] && contains "$out" -F "CONTRACT-D.1.0.md"'
check "T6: the branch is unchanged" eval '[ "$(cd "$R6" && g rev-parse HEAD)" = "$before" ] && [ -z "$(cd "$R6" && g status --porcelain --untracked-files=no)" ]'

# --- T7: NEGATIVE: an edit during a merge ------------------------------------------
R7="$TMP/during-merge"
repo "$R7"
(
  cd "$R7" || exit 1
  g checkout -q -b fa
  edit_top architecture/CONTRACT-A.1.0.md
  "$REBAR" commit -m "A" architecture/CONTRACT-A.1.0.md >/dev/null 2>&1 || exit 1
  g checkout -q main
  g merge -q --no-commit --no-ff fa >/dev/null 2>&1
) || fail "T7: building"
echo "sneaked in mid-merge" >> "$R7/architecture/CONTRACT-B.1.0.md"
out="$(rbin "$R7" verify --strict)"; code=$?
check "T7: verify --strict fails on an unsigned edit during a merge" \
  eval '[ $code -ne 0 ] && contains "$out" -E "✗ CONTRACT-B.1.0.md +MODIFIED"'
( cd "$R7" && g merge --abort; echo dirty >> architecture/CONTRACT-B.1.0.md )
out="$(rbin "$R7" sync fa)"; code=$?
check "T7: rebar sync refuses a dirty work tree" eval '[ $code -ne 0 ] && contains "$out" -F "uncommitted changes"'

# --- T8: migration from schema 1.0 with a committed registry -----------------------
R8="$TMP/migrate"
repo "$R8"
(
  cd "$R8" || exit 1
  # Rebuild the v4.0.x state: a schema 1.0 manifest with modified_at and an
  # entry for the registry, which is committed.
  sed '/CONTRACT-REGISTRY.md/d' .gitignore > .gitignore.new && mv .gitignore.new .gitignore
  python3 - "$PWD" <<'PY' || exit 1
import json, sys, hashlib, os
root = sys.argv[1]
lines = [json.loads(l) for l in open(os.path.join(root, ".rebar/integrity.json")) if l.strip()]
hdr, entries = lines[0], lines[1:]
cs = {"enforcement": {}, "contracts": {}, "tests": {}}
for e in entries:
    d = {k: e[k] for k in ("sha256", "role", "role_hmac")}
    d["modified_at"] = "2026-12-01T00:00:00Z"
    if "assertion_count" in e: d["assertion_count"] = e["assertion_count"]
    cs[e["category"]][e["path"]] = d
reg = "architecture/CONTRACT-REGISTRY.md"
cs["contracts"][reg] = {"sha256": hashlib.sha256(open(os.path.join(root, reg), "rb").read()).hexdigest(),
                        "role": "architect", "role_hmac": "", "modified_at": "2026-12-01T00:00:00Z"}
v1 = {"schema_version": "1.0", "generated_at": hdr["generated_at"], "generated_by": "rebar init",
      "repo_id": hdr["repo_id"], "checksums": cs}
open(os.path.join(root, ".rebar/integrity.json"), "w").write(json.dumps(v1, indent=2) + "\n")
PY
  g add -A && g add -f architecture/CONTRACT-REGISTRY.md && g commit -q -m "v4.0.x layout" || exit 1
) || fail "T8: building the schema 1.0 repo"
check "T8: fixture: the registry is committed and in the manifest" \
  eval '[ -n "$(cd "$R8" && g ls-files architecture/CONTRACT-REGISTRY.md)" ] && contains "$(cat "$R8/.rebar/integrity.json")" -F CONTRACT-REGISTRY'
check "T8: rebar verify reads the schema 1.0 manifest" contains "$(rbin "$R8" verify --strict)" -F 'Integrity verified'
# A failed commit (a commit-msg hook that refuses) rolls the migration back.
cp -R "$R8" "$R8-fail"
mkdir -p "$R8-fail/.hooks" && printf '#!/bin/sh\nexit 1\n' > "$R8-fail/.hooks/commit-msg" && chmod +x "$R8-fail/.hooks/commit-msg"
g -C "$R8-fail" config core.hooksPath .hooks
before_manifest="$(cat "$R8-fail/.rebar/integrity.json")"; before_ignore="$(cat "$R8-fail/.gitignore")"
out="$(rbin "$R8-fail" migrate-manifest)"; code=$?
check "T8: a failed migrate-manifest commit is reported as rolled back" eval '[ $code -ne 0 ] && contains "$out" -F "rolled back"'
check "T8: ... the manifest, the committed registry and .gitignore are as they were" \
  eval '[ "$(cat "$R8-fail/.rebar/integrity.json")" = "$before_manifest" ] && [ "$(cat "$R8-fail/.gitignore")" = "$before_ignore" ] && [ -n "$(g -C "$R8-fail" ls-files architecture/CONTRACT-REGISTRY.md)" ] && [ -z "$(g -C "$R8-fail" status --porcelain --untracked-files=no)" ]'
# NEGATIVE: something already staged is not swept into (and signed by) the
# migration commit.
cp -R "$R8" "$R8-staged"
echo "sneaky" >> "$R8-staged/architecture/CONTRACT-A.1.0.md" && g -C "$R8-staged" add architecture/CONTRACT-A.1.0.md
before_manifest="$(cat "$R8-staged/.rebar/integrity.json")"; before_head="$(g -C "$R8-staged" rev-parse HEAD)"
out="$(rbin "$R8-staged" migrate-manifest)"; code=$?
check "T8: migrate-manifest refuses when files are staged" eval '[ $code -ne 0 ] && contains "$out" -F "files are staged"'
check "T8: ... and changes nothing (no commit, manifest as it was)" \
  eval '[ "$(g -C "$R8-staged" rev-parse HEAD)" = "$before_head" ] && [ "$(cat "$R8-staged/.rebar/integrity.json")" = "$before_manifest" ]'
before="$(cd "$R8" && g rev-parse HEAD)"
out="$(rbin "$R8" migrate-manifest)"; code=$?
check "T8: rebar migrate-manifest succeeds in one commit" \
  eval '[ $code -eq 0 ] && [ "$(cd "$R8" && g rev-list --count "$before"..HEAD)" = 1 ]'
check "T8: the committed manifest is schema 2.0 without modified_at or the registry" \
  eval 'm="$(cd "$R8" && g show HEAD:.rebar/integrity.json)"; contains "$m" -F "\"schema_version\":\"2.0\"" && ! contains "$m" -F modified_at && ! contains "$m" -F CONTRACT-REGISTRY'
check "T8: the registry left git but stays on disk, gitignored" \
  eval '[ -z "$(cd "$R8" && g ls-files architecture/CONTRACT-REGISTRY.md)" ] && [ -f "$R8/architecture/CONTRACT-REGISTRY.md" ] && (cd "$R8" && g check-ignore -q architecture/CONTRACT-REGISTRY.md)'
check "T8: verify --strict passes after the migration" contains "$(rbin "$R8" verify --strict)" -F 'Integrity verified'
check "T8: migrate-manifest is idempotent" contains "$(rbin "$R8" migrate-manifest)" -F 'Already migrated'

# --- T9: the registry is checked, not signed ---------------------------------------
R9="$TMP/registry"
repo "$R9"
check "T9: uncommitted, no local copy: verify passes" \
  eval 'rm -f "$R9/architecture/CONTRACT-REGISTRY.md"; contains "$(rbin "$R9" verify --strict)" -F "Integrity verified"'
rbin "$R9" run compute-registry >/dev/null
sed 's/The A.1.0 contract./A new purpose./' "$R9/architecture/CONTRACT-A.1.0.md" > "$R9/a.new" && mv "$R9/a.new" "$R9/architecture/CONTRACT-A.1.0.md"
rbin "$R9" commit -m "A purpose" architecture/CONTRACT-A.1.0.md >/dev/null
out="$(rbin "$R9" verify --strict)"; code=$?
check "T9: uncommitted, stale local copy: verify reports it and passes" \
  eval '[ $code -eq 0 ] && contains "$out" -F "local copy is out of date"'
check "T9: ... without writing it (verify has no side effect)" \
  eval '! contains "$(cat "$R9/architecture/CONTRACT-REGISTRY.md")" -F "A new purpose"'
printf 'registry_committed = true\n' >> "$R9/.rebarrc"
rm -f "$R9/architecture/CONTRACT-REGISTRY.md"
out="$(rbin "$R9" verify --strict)"; code=$?
check "T9: committed, missing: verify fails" eval '[ $code -ne 0 ] && contains "$out" -F "CONTRACT-REGISTRY.md does not exist"'
rbin "$R9" run compute-registry >/dev/null
check "T9: committed, current: verify passes" contains "$(rbin "$R9" verify --strict)" -F 'Integrity verified'
contract "$R9/architecture/CONTRACT-E.1.0.md" E.1.0
rbin "$R9" commit -m "E" architecture/CONTRACT-E.1.0.md >/dev/null
out="$(rbin "$R9" verify --strict)"; code=$?
check "T9: committed, stale (a contract added without regenerating): verify fails" \
  eval '[ $code -ne 0 ] && contains "$out" -F "STALE: Registry needs regeneration"'
g init -q --bare "$TMP/registry-origin.git"
g -C "$R9" remote add origin "$TMP/registry-origin.git"
out="$(cd "$R9" && SKIP_REGISTRY=1 "$REBAR" push -q origin main 2>&1)"; code=$?
check "T9: committed, stale: rebar push refuses, even with SKIP_REGISTRY=1" \
  eval '[ $code -ne 0 ] && contains "$out" -F "registry is missing or stale" && [ -z "$(g -C "$TMP/registry-origin.git" for-each-ref)" ]'

[ "$failures" -eq 0 ] || fail "$failures check(s) failed"
