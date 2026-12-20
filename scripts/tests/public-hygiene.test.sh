#!/usr/bin/env bash
# Regression test: scripts/check-public-hygiene.sh blocks private-blocklist
# terms (from an optional local file), private LAN IPs, workstation home paths,
# personal emails, and secret prefixes in staged diffs, commits, ranges, and
# files — while allowing safe docs/examples and passing cleanly when no local
# blocklist file exists.
#
# Bash 3.2 compatible.

set -uo pipefail

. "$(dirname "$0")/lib.sh"

CHECK="$REBAR_SCRIPTS/check-public-hygiene.sh"
[ -x "$CHECK" ] || fail "check-public-hygiene.sh missing or not executable at $CHECK"

rebar_tmpdir public-hygiene
REPO="$TMP/repo"
mkdir -p "$REPO"
g -C "$REPO" init -q
g -C "$REPO" commit --allow-empty -q -m "init"

ABSENT_BL="$TMP/does-not-exist.txt"

# Construct synthetic test strings dynamically so scanning this test file itself
# never trips the generic detectors (Working Agreement 06 self-reference lens).
IP_RFC1918_10="10.""42.7.9"
IP_RFC1918_172="172.""20.1.5"
IP_RFC1918_192="192.168.""1.50"
IP_CGNAT="100.""88.4.12"
IP_LINKLOCAL="169.254.""10.20"
IP_ULA="fd""12:3456:789a::1"
EMAIL_REAL="jane.smith""@""privatecorp.com"
HOME_REAL="/Users/""janesmith""/dev/proj"
HOME_LINUX="/home/""janesmith""/src"
PEM_HDR="-----BEGIN ""RSA ""PRIVATE KEY-----"
GH_TOK="ghp_""1234567890abcdefghij1234"
AWS_TOK="AKIA""IOSFODNN7EXAMPLE"
ANT_TOK="sk-ant-""api03-1234567890abcdefghij"
SLK_TOK="xoxb-""1234567890-abcdef"

# T1 — n=0 and n=1 clean staged changes pass without a local blocklist.
out="$(REBAR_PROJECT_ROOT="$REPO" REBAR_PRIVATE_BLOCKLIST="$ABSENT_BL" "$CHECK" --staged 2>&1)" \
  || fail "T1a: empty staged diff failed: $out"
contains "$out" "OK — checked 0 file(s), 0 line(s)" || fail "T1a: missing honest denominator: $out"
contains "$out" "local blocklist: not present" || fail "T1a: missing absent-blocklist note: $out"

cat > "$REPO/README.md" <<'EOF'
# Sample public project
Loopback 127.0.0.1 and 0.0.0.0 and public 8.8.8.8 are fine.
RFC 5737 docs: 192.0.2.1, 198.51.100.5, 203.0.113.9, OID 1.2.10.0.0.1.
Safe emails: alice@example.com, bob@sub.example.org, 123+dev@users.noreply.github.com,
Co-Authored-By: Assistant <noreply@anthropic.com>
SSH clone: git@github.com:org/repo.git
Code ref: handler@service.go
Safe paths: /Users/alice/dev/app and /home/runner/work/repo/
EOF
g -C "$REPO" add README.md
out="$(REBAR_PROJECT_ROOT="$REPO" REBAR_PRIVATE_BLOCKLIST="$ABSENT_BL" "$CHECK" --staged 2>&1)" \
  || fail "T1b: clean staged file failed: $out"
contains "$out" "OK — checked 1 file(s), 8 line(s)" || fail "T1b: wrong counts: $out"
ok "T1: n=0 and n=1 clean staged diffs pass without local blocklist"

g -C "$REPO" commit -q -m "docs: add safe readme"

# T2 — Optional local blocklist (contents, filenames, boundaries, comments, redaction).
BL="$TMP/private-blocklist.txt"
cat > "$BL" <<'EOF'
# Comment line should be ignored

secret-internal-repo
vault.corp.invalid
QuasarCodename
EOF

cat > "$REPO/notes.md" <<'EOF'
Discussed secret-internal-repo integration.
Reachable at https://VAULT.CORP.INVALID/api
CamelCase QuasarCodenameClient should match.
Embedded superquasarcodenameness should NOT match.
EOF
g -C "$REPO" add notes.md
out="$(REBAR_PROJECT_ROOT="$REPO" REBAR_PRIVATE_BLOCKLIST="$BL" "$CHECK" --staged 2>&1)" && \
  fail "T2a: blocklist terms were not caught: $out"
contains "$out" "notes.md:1: \[private-blocklist\]" || fail "T2a: missed hyphenated term: $out"
contains "$out" "notes.md:2: \[private-blocklist\]" || fail "T2a: missed dotted term: $out"
contains "$out" "notes.md:3: \[private-blocklist\]" || fail "T2a: missed CamelCase alnum term: $out"
contains "$out" "notes.md:4:" && fail "T2a: false-positived embedded lowercase word: $out"
contains "$out" -i "secret-internal-repo" && fail "T2a: leaked blocklist term into output: $out"
contains "$out" "local blocklist: 3 term(s) loaded" || fail "T2a: wrong blocklist count: $out"
g -C "$REPO" reset -q HEAD notes.md && rm -f "$REPO/notes.md"

# Filename match even with empty/clean body
printf 'Clean content only.\n' > "$REPO/2026-secret-internal-repo-memo.md"
g -C "$REPO" add "2026-secret-internal-repo-memo.md"
out="$(REBAR_PROJECT_ROOT="$REPO" "$CHECK" --staged --blocklist "$BL" 2>&1)" && \
  fail "T2b: blocklisted filename was not caught: $out"
contains "$out" "2026-secret-internal-repo-memo.md (path): \[private-blocklist\]" \
  || fail "T2b: expected path violation: $out"
g -C "$REPO" reset -q HEAD "2026-secret-internal-repo-memo.md" && rm -f "$REPO/2026-secret-internal-repo-memo.md"
ok "T2: optional local blocklist catches content + filenames, honors boundaries, redacts terms"

# T3 — Private LAN IPs (RFC 1918, CGNAT, link-local, IPv6 ULA).
cat > "$REPO/net.txt" <<EOF
a=$IP_RFC1918_10
b=$IP_RFC1918_172
c=$IP_RFC1918_192
d=$IP_CGNAT
e=$IP_LINKLOCAL
f=$IP_ULA
EOF
g -C "$REPO" add net.txt
out="$(REBAR_PROJECT_ROOT="$REPO" REBAR_PRIVATE_BLOCKLIST="$ABSENT_BL" "$CHECK" --staged 2>&1)" && \
  fail "T3: private IPs were not caught: $out"
for ln in 1 2 3 4 5 6; do
  contains "$out" "net.txt:${ln}: \[lan-ip\]" || fail "T3: missed lan-ip on line $ln: $out"
done
g -C "$REPO" reset -q HEAD net.txt && rm -f "$REPO/net.txt"
ok "T3: private IPv4 (RFC1918/CGNAT/link-local) and IPv6 ULA caught"

# T4 — Personal emails & workstation home paths.
cat > "$REPO/pii.txt" <<EOF
contact: $EMAIL_REAL
mac: $HOME_REAL
linux: $HOME_LINUX
EOF
g -C "$REPO" add pii.txt
out="$(REBAR_PROJECT_ROOT="$REPO" REBAR_PRIVATE_BLOCKLIST="$ABSENT_BL" "$CHECK" --staged 2>&1)" && \
  fail "T4: email/home-path were not caught: $out"
contains "$out" "pii.txt:1: \[email\]" || fail "T4: missed email: $out"
contains "$out" "pii.txt:2: \[home-path\]" || fail "T4: missed macOS home path: $out"
contains "$out" "pii.txt:3: \[home-path\]" || fail "T4: missed Linux home path: $out"
g -C "$REPO" reset -q HEAD pii.txt && rm -f "$REPO/pii.txt"
ok "T4: personal emails and workstation home paths caught"

# T5 — High-confidence secret prefixes.
cat > "$REPO/secrets.txt" <<EOF
$PEM_HDR
$GH_TOK
$AWS_TOK
$ANT_TOK
$SLK_TOK
EOF
g -C "$REPO" add secrets.txt
out="$(REBAR_PROJECT_ROOT="$REPO" REBAR_PRIVATE_BLOCKLIST="$ABSENT_BL" "$CHECK" --staged 2>&1)" && \
  fail "T5: secrets were not caught: $out"
for ln in 1 2 3 4 5; do
  contains "$out" "secrets.txt:${ln}: \[secret\]" || fail "T5: missed secret on line $ln: $out"
done
g -C "$REPO" reset -q HEAD secrets.txt && rm -f "$REPO/secrets.txt"
ok "T5: secret/token/PEM prefixes caught"

# T6 — Removing a pre-existing sensitive line passes (only additions are flagged).
printf 'legacy=%s\nkeep=clean\n' "$IP_RFC1918_192" > "$REPO/legacy.txt"
g -C "$REPO" add legacy.txt
g -C "$REPO" commit -q -m "seed legacy line"
printf 'keep=clean\n' > "$REPO/legacy.txt"
g -C "$REPO" add legacy.txt
out="$(REBAR_PROJECT_ROOT="$REPO" REBAR_PRIVATE_BLOCKLIST="$ABSENT_BL" "$CHECK" --staged 2>&1)" \
  || fail "T6: deleting sensitive line should pass: $out"
g -C "$REPO" commit -q -m "scrub legacy line"
ok "T6: scrubbing (deleting) a sensitive line passes"

# T7 — --commit, --range, and --files modes.
out="$(REBAR_PROJECT_ROOT="$REPO" REBAR_PRIVATE_BLOCKLIST="$ABSENT_BL" "$CHECK" --commit HEAD~1 2>&1)" && \
  fail "T7a: --commit did not catch seeded violation: $out"
contains "$out" "legacy.txt:1: \[lan-ip\]" || fail "T7a: wrong violation for --commit: $out"

out="$(REBAR_PROJECT_ROOT="$REPO" REBAR_PRIVATE_BLOCKLIST="$ABSENT_BL" "$CHECK" --range HEAD~2..HEAD~1 2>&1)" && \
  fail "T7b: --range did not catch seeded violation: $out"
contains "$out" "legacy.txt:1: \[lan-ip\]" || fail "T7b: wrong violation for --range: $out"

out="$(REBAR_PROJECT_ROOT="$REPO" REBAR_PRIVATE_BLOCKLIST="$ABSENT_BL" "$CHECK" --files "$REPO/README.md" 2>&1)" \
  || fail "T7c: --files failed on clean README: $out"
ok "T7: --commit, --range, and --files modes work"

# T8 — Self-reference lens: scanning the checker and this test file itself passes.
out="$(REBAR_PRIVATE_BLOCKLIST="$ABSENT_BL" "$CHECK" --files "$CHECK" "$0" 2>&1)" \
  || fail "T8: self-reference scan failed: $out"
contains "$out" "OK — checked 2 file(s)" || fail "T8: unexpected self-scan output: $out"
ok "T8: self-reference scan of checker and test passes"

# T9 — End-to-end via `rebar check --pre-commit` with .rebarrc checks_extra_pre_commit.
mkdir -p "$REPO/architecture"
printf 'tier = 1\nchecks_extra_pre_commit = %s\n' "$CHECK" > "$REPO/.rebarrc"
printf 'leak=%s\n' "$EMAIL_REAL" > "$REPO/staged.txt"
g -C "$REPO" add staged.txt
out="$(cd "$REPO" && REBAR_PRIVATE_BLOCKLIST="$ABSENT_BL" "$REBAR" check --pre-commit 2>&1)" && \
  fail "T9: rebar check --pre-commit did not fail on staged email leak: $out"
contains "$out" "Pre-commit: running extra check check-public-hygiene" \
  || fail "T9: rebar did not run extra check: $out"
contains "$out" "staged.txt:1: \[email\]" || fail "T9: missing violation from rebar suite: $out"
g -C "$REPO" reset -q HEAD staged.txt && rm -f "$REPO/staged.txt"
out="$(cd "$REPO" && REBAR_PRIVATE_BLOCKLIST="$ABSENT_BL" "$REBAR" check --pre-commit 2>&1)" \
  || fail "T9b: rebar check --pre-commit failed on clean staged state: $out"
ok "T9: rebar check --pre-commit enforces check-public-hygiene via .rebarrc"

echo "PASS: check-public-hygiene"
