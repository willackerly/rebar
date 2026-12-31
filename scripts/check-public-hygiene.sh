#!/usr/bin/env bash
# check-public-hygiene.sh — Pre-commit & diff hygiene guard for public repos.
#
# Invariant (why this check blocks):
#   Pushing private repository names, internal codenames, private LAN IPs,
#   workstation home paths, personal emails, or credentials into a public git
#   repository leaks them into immutable public history. The committer directly
#   controls every staged path and line, so fixing the flagged text unblocks
#   the commit immediately.
#
# What it checks (paths and added content lines):
#   1. Optional local private blocklist (zero private names in public source):
#      reads literal terms (one per line, # comments and blank lines ignored)
#      from ${REBAR_PRIVATE_BLOCKLIST:-~/.config/rebar/private-blocklist.txt}.
#      If the file does not exist (e.g. in CI or another clone), skips the
#      blocklist cleanly and still runs all generic checks below.
#   2. Private / non-public IP addresses:
#      RFC 1918 (10/8, 172.16/12, 192.168/16), RFC 6598 CGNAT/Tailscale
#      (100.64/10), RFC 3927 link-local (169.254/16), IPv6 ULA (fc00::/7).
#      Loopback (127/8), 0.0.0.0, and RFC 5737 doc ranges are allowed.
#   3. Personal workstation home paths (/Users/<name>/, /home/<name>/),
#      excluding generic documentation placeholders (user, alice, dev, ...).
#   4. Email addresses, excluding RFC 2606 reserved domains (example.*,
#      localhost, *.invalid, *.test), noreply@anthropic.com, GitHub noreply
#      addresses, and code file-extension false positives (e.g. foo@bar.go).
#   5. High-confidence secret/key prefixes (PEM private keys, GitHub/AWS/
#      Anthropic/OpenAI/Slack tokens).
#
# Usage:
#   ./scripts/check-public-hygiene.sh                       # staged changes (default)
#   ./scripts/check-public-hygiene.sh --staged              # staged changes
#   ./scripts/check-public-hygiene.sh --commit <rev>        # single commit additions
#   ./scripts/check-public-hygiene.sh --range <a..b>        # commit range additions
#   ./scripts/check-public-hygiene.sh --files <path...>     # scan full file contents
#   ./scripts/check-public-hygiene.sh --blocklist <path>    # override local blocklist
#
# Environment:
#   REBAR_PRIVATE_BLOCKLIST   Override path to optional local blocklist file
#                             (default: ~/.config/rebar/private-blocklist.txt)
#   REBAR_PROJECT_ROOT        Project root (default: parent of scripts/)
#
# Bash 3.2 compatible (macOS default); uses only git and POSIX awk.

set -uo pipefail

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
PROJECT_ROOT="${REBAR_PROJECT_ROOT:-$(cd "$SCRIPT_DIR/.." && pwd)}"

MODE="staged"
TARGET=""
BLOCKLIST="${REBAR_PRIVATE_BLOCKLIST:-${HOME:-}/.config/rebar/private-blocklist.txt}"
FILES=()

usage() {
  sed -n '2,/^$/p' "$0" | sed 's/^# \{0,1\}//'
}

while [ $# -gt 0 ]; do
  case "$1" in
    --staged)
      MODE="staged"
      shift
      ;;
    --commit)
      [ $# -ge 2 ] || { echo "check-public-hygiene: --commit requires a revision" >&2; exit 2; }
      MODE="commit"
      TARGET="$2"
      shift 2
      ;;
    --range)
      [ $# -ge 2 ] || { echo "check-public-hygiene: --range requires a revision range" >&2; exit 2; }
      MODE="range"
      TARGET="$2"
      shift 2
      ;;
    --files)
      MODE="files"
      shift
      while [ $# -gt 0 ]; do
        case "$1" in
          --blocklist)
            [ $# -ge 2 ] || { echo "check-public-hygiene: --blocklist requires a path" >&2; exit 2; }
            BLOCKLIST="$2"
            shift 2
            ;;
          --)
            shift
            while [ $# -gt 0 ]; do
              FILES+=("$1")
              shift
            done
            ;;
          *)
            FILES+=("$1")
            shift
            ;;
        esac
      done
      ;;
    --blocklist)
      [ $# -ge 2 ] || { echo "check-public-hygiene: --blocklist requires a path" >&2; exit 2; }
      BLOCKLIST="$2"
      shift 2
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      echo "check-public-hygiene: unknown argument '$1' (try --help)" >&2
      exit 2
      ;;
  esac
done

if [ "$MODE" = "files" ] && [ "${#FILES[@]}" -eq 0 ]; then
  echo "check-public-hygiene: --files requires at least one path" >&2
  exit 2
fi

if [ "$MODE" != "files" ]; then
  if ! git -C "$PROJECT_ROOT" rev-parse --git-dir >/dev/null 2>&1; then
    echo "check-public-hygiene: SKIP — not a git repository ($PROJECT_ROOT)"
    exit 0
  fi
fi

parse_unified_diff() {
  awk '
    /^\+\+\+ b\// { file = substr($0, 7); next }
    /^\+\+\+ /    { file = ""; next }
    /^@@ / {
      if (match($0, /\+[0-9]+/)) {
        lineno = substr($0, RSTART + 1, RLENGTH - 1) + 0
      }
      next
    }
    /^\+/ && !/^\+\+\+/ {
      if (file != "") {
        printf "L\t%s\t%d\t%s\n", file, lineno, substr($0, 2)
        lineno++
      }
      next
    }
  '
}

# Emit normalized TSV stream into awk:
#   F\t<path>              file path being checked
#   L\t<path>\t<lineno>\t<text>   content line to scan
emit_records() {
  case "$MODE" in
    staged)
      git -C "$PROJECT_ROOT" diff --cached --diff-filter=ACMR --name-only | while IFS= read -r p; do
        [ -n "$p" ] && printf 'F\t%s\n' "$p"
      done
      git -C "$PROJECT_ROOT" diff --cached --diff-filter=ACMR --no-color -U0 -- | parse_unified_diff
      ;;
    commit)
      git -C "$PROJECT_ROOT" show --format= --diff-filter=ACMR --name-only "$TARGET" -- | while IFS= read -r p; do
        [ -n "$p" ] && printf 'F\t%s\n' "$p"
      done
      git -C "$PROJECT_ROOT" show --format= --diff-filter=ACMR --no-color -U0 "$TARGET" -- | parse_unified_diff
      ;;
    range)
      git -C "$PROJECT_ROOT" diff --diff-filter=ACMR --name-only "$TARGET" -- | while IFS= read -r p; do
        [ -n "$p" ] && printf 'F\t%s\n' "$p"
      done
      git -C "$PROJECT_ROOT" diff --diff-filter=ACMR --no-color -U0 "$TARGET" -- | parse_unified_diff
      ;;
    files)
      local f rel
      for f in "${FILES[@]}"; do
        if [ ! -f "$f" ]; then
          echo "check-public-hygiene: file not found: $f" >&2
          return 2
        fi
        rel="$f"
        case "$rel" in
          "$PROJECT_ROOT"/*) rel="${rel#"$PROJECT_ROOT"/}" ;;
        esac
        printf 'F\t%s\n' "$rel"
        awk -v file="$rel" '{ printf "L\t%s\t%d\t%s\n", file, NR, $0 }' "$f"
      done
      ;;
  esac
}

HAS_BLOCKLIST=0
if [ -n "$BLOCKLIST" ] && [ -f "$BLOCKLIST" ] && [ -r "$BLOCKLIST" ]; then
  HAS_BLOCKLIST=1
fi

# Verify --files targets exist before entering pipeline
if [ "$MODE" = "files" ]; then
  for _f in "${FILES[@]}"; do
    if [ ! -f "$_f" ]; then
      echo "check-public-hygiene: file not found: $_f" >&2
      exit 2
    fi
  done
fi

emit_records | awk -v blocklist_file="$BLOCKLIST" -v has_blocklist="$HAS_BLOCKLIST" -v mode="$MODE" '
BEGIN {
  FS = "\t"
  term_count = 0
  files_checked = 0
  lines_checked = 0
  violations = 0

  # Generic placeholder usernames allowed in /Users/<name>/ and /home/<name>/
  split("user username alice bob charlie dev developer runner ubuntu vscode codespace you yourname me example test ci admin root app node go git foo bar myuser someone your-user your_user", _u, " ")
  for (i in _u) allow_user[_u[i]] = 1

  # Code / asset extensions that are not email TLDs (avoids foo@bar.go)
  split("go sh md ts tsx js jsx mjs cjs py rs json yaml yml txt svg png jpg jpeg gif css html toml lock mod sum env cfg ini sql proto pdf csv xml log embed bak tmp", _e, " ")
  for (i in _e) non_tld[_e[i]] = 1

  # Exact allowlisted email / SSH-remote addresses (case-insensitive)
  allow_email["noreply@anthropic.com"] = 1
  allow_email["no-reply@anthropic.com"] = 1
  allow_email["noreply@github.com"] = 1
  allow_email["no-reply@github.com"] = 1
  allow_email["git@github.com"] = 1
  allow_email["git@gitlab.com"] = 1
  allow_email["git@bitbucket.org"] = 1

  # Load optional local private blocklist
  if (has_blocklist == 1) {
    while ((getline raw < blocklist_file) > 0) {
      sub(/\r$/, "", raw)
      sub(/^[ \t]+/, "", raw)
      sub(/[ \t]+$/, "", raw)
      if (raw == "" || substr(raw, 1, 1) == "#") continue
      term_count++
      terms[term_count] = tolower(raw)
      # Purely alphanumeric terms require token/CamelCase boundaries to avoid
      # accidental substring hits inside unrelated English words.
      term_alnum[term_count] = (terms[term_count] ~ /^[a-z0-9]+$/) ? 1 : 0
    }
    close(blocklist_file)
  }
}

function report(path, lineno, cat, msg) {
  violations++
  if (lineno == 0) {
    printf "  %s (path): [%s] %s\n", path, cat, msg
  } else {
    printf "  %s:%d: [%s] %s\n", path, lineno, cat, msg
  }
}

function is_alnum(ch) {
  return (ch != "" && ch ~ /^[A-Za-z0-9]$/)
}

function is_lower(ch) {
  return (ch != "" && ch ~ /^[a-z]$/)
}

function is_upper(ch) {
  return (ch != "" && ch ~ /^[A-Z]$/)
}

function check_blocklist(path, lineno, text,   low, i, t, tlen, start, pos, rel, prev_c, next_c, first_c, last_c, ok_left, ok_right) {
  if (term_count == 0) return
  low = tolower(text)
  for (i = 1; i <= term_count; i++) {
    t = terms[i]
    tlen = length(t)
    start = 1
    while (start <= length(low)) {
      rel = index(substr(low, start), t)
      if (rel == 0) break
      pos = start + rel - 1
      if (!term_alnum[i]) {
        report(path, lineno, "private-blocklist", "matches local blocklist entry #" i " (redacted)")
        break
      }
      prev_c = (pos > 1) ? substr(text, pos - 1, 1) : ""
      next_c = (pos + tlen <= length(text)) ? substr(text, pos + tlen, 1) : ""
      first_c = substr(text, pos, 1)
      last_c = substr(text, pos + tlen - 1, 1)
      ok_left = (!is_alnum(prev_c)) || (is_lower(prev_c) && is_upper(first_c))
      ok_right = (!is_alnum(next_c)) || (is_lower(last_c) && is_upper(next_c))
      if (ok_left && ok_right) {
        report(path, lineno, "private-blocklist", "matches local blocklist entry #" i " (redacted)")
        break
      }
      start = pos + 1
    }
  }
}

function is_private_ipv4(a, b, c, d) {
  if (a < 0 || a > 255 || b < 0 || b > 255 || c < 0 || c > 255 || d < 0 || d > 255) return 0
  # RFC 1918: 10/8, 172.16/12, 192.168/16
  if (a == 10) return 1
  if (a == 172 && b >= 16 && b <= 31) return 1
  if (a == 192 && b == 168) return 1
  # RFC 6598 CGNAT / Tailscale: 100.64/10
  if (a == 100 && b >= 64 && b <= 127) return 1
  # RFC 3927 link-local: 169.254/16
  if (a == 169 && b == 254) return 1
  return 0
}

function check_lan_ips(path, lineno, text,   rem, pos, tok, prev_c, next_c, p, n, low_tok) {
  # IPv4 scan
  rem = text
  while (match(rem, /[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+/)) {
    pos = RSTART
    tok = substr(rem, RSTART, RLENGTH)
    prev_c = (pos > 1) ? substr(rem, pos - 1, 1) : ""
    next_c = (pos + RLENGTH <= length(rem)) ? substr(rem, pos + RLENGTH, 1) : ""
    # Skip 5-part OIDs / dotted version chains like 1.2.10.0.0.1
    if (prev_c != "." && next_c != "." && prev_c !~ /[0-9]/ && next_c !~ /[0-9]/) {
      n = split(tok, p, ".")
      if (n == 4 && is_private_ipv4(p[1] + 0, p[2] + 0, p[3] + 0, p[4] + 0)) {
        report(path, lineno, "lan-ip", "private/non-public IPv4 address: " tok)
      }
    }
    rem = substr(rem, RSTART + RLENGTH)
  }

  # IPv6 ULA scan (RFC 4193 fc00::/7 => fcXX:... or fdXX:... with >=2 colons;
  # skip bare RFC 4193 CIDR range notations fc00::/7 and fd00::/8)
  rem = tolower(text)
  while (match(rem, /f[cd][0-9a-f][0-9a-f]:[0-9a-f:]+/)) {
    pos = RSTART
    tok = substr(rem, RSTART, RLENGTH)
    prev_c = (pos > 1) ? substr(rem, pos - 1, 1) : ""
    next_c = (pos + RLENGTH <= length(rem)) ? substr(rem, pos + RLENGTH, 1) : ""
    if (prev_c !~ /[0-9a-f:]/ && next_c !~ /[0-9a-f]/ && split(tok, p, ":") >= 3) {
      if (!((tok == ("fc00" "::") || tok == ("fd00" "::")) && next_c == "/")) {
        report(path, lineno, "lan-ip", "private IPv6 ULA address: " tok)
      }
    }
    rem = substr(rem, RSTART + RLENGTH)
  }
}

function check_home_paths(path, lineno, text,   rem, tok, user, low_user, parts) {
  rem = text
  while (match(rem, /\/(Users|home)\/[A-Za-z0-9._-]+\//)) {
    tok = substr(rem, RSTART, RLENGTH)
    split(tok, parts, "/")
    user = parts[3]
    low_user = tolower(user)
    if (!(low_user in allow_user)) {
      report(path, lineno, "home-path", "workstation home path: " tok)
    }
    rem = substr(rem, RSTART + RLENGTH)
  }
}

function is_allowed_email(addr,   at, dom, n, parts, tld) {
  addr = tolower(addr)
  if (addr in allow_email) return 1
  at = index(addr, "@")
  dom = substr(addr, at + 1)
  if (dom == "example.com" || dom == "example.org" || dom == "example.net" || dom == "example.edu") return 1
  if (dom == "localhost" || dom == "invalid" || dom == "test") return 1
  if (dom ~ /\.example\.(com|org|net|edu)$/) return 1
  if (dom ~ /\.(example|invalid|localhost|test)$/) return 1
  if (dom == "users.noreply.github.com" || dom ~ /\.users\.noreply\.github\.com$/) return 1
  n = split(dom, parts, ".")
  tld = parts[n]
  if (tld in non_tld) return 1
  return 0
}

function check_emails(path, lineno, text,   rem, tok, pos, prev_c) {
  rem = text
  while (match(rem, /[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z][A-Za-z]+/)) {
    pos = RSTART
    tok = substr(rem, RSTART, RLENGTH)
    prev_c = (pos > 1) ? substr(rem, pos - 1, 1) : ""
    # Trim trailing dots/punctuation if any slipped in
    sub(/\.+$/, "", tok)
    if (prev_c != "/" && !is_allowed_email(tok)) {
      report(path, lineno, "email", "non-allowlisted email address: " tok)
    }
    rem = substr(rem, RSTART + RLENGTH)
  }
}

function check_secrets(path, lineno, text,   rem) {
  if (text ~ /-----BEGIN ((RSA|EC|DSA|OPENSSH|PGP) )?PRIVATE KEY-----/) {
    report(path, lineno, "secret", "private key PEM header detected")
  }
  rem = text
  if ((match(rem, /gh[po]_[A-Za-z0-9]+/) && RLENGTH >= 24) ||
      (match(rem, /github_pat_[A-Za-z0-9_]+/) && RLENGTH >= 31)) {
    report(path, lineno, "secret", "GitHub personal access token pattern detected")
  }
  if (match(rem, /AKIA[0-9A-Z]+/) && RLENGTH == 20) {
    report(path, lineno, "secret", "AWS access key ID pattern detected")
  }
  if ((match(rem, /sk-ant-[A-Za-z0-9_-]+/) && RLENGTH >= 27) ||
      (match(rem, /sk-proj-[A-Za-z0-9_-]+/) && RLENGTH >= 28)) {
    report(path, lineno, "secret", "API key prefix pattern detected")
  }
  if (match(rem, /xox[baprs]-[A-Za-z0-9-]+/) && RLENGTH >= 15) {
    report(path, lineno, "secret", "Slack token pattern detected")
  }
}

$1 == "F" {
  files_checked++
  check_blocklist($2, 0, $2)
  if (mode != "files") {
    check_home_paths($2, 0, $2)
  }
  check_emails($2, 0, $2)
  next
}

$1 == "L" {
  lines_checked++
  path = $2
  lineno = $3 + 0
  # Reconstruct content in case the line itself contains tabs
  text = $4
  for (fi = 5; fi <= NF; fi++) text = text "\t" $fi
  check_blocklist(path, lineno, text)
  check_lan_ips(path, lineno, text)
  check_home_paths(path, lineno, text)
  check_emails(path, lineno, text)
  check_secrets(path, lineno, text)
  next
}

END {
  if (has_blocklist == 1) {
    bl_status = sprintf("local blocklist: %d term(s) loaded", term_count)
  } else {
    bl_status = "local blocklist: not present — generic checks only"
  }
  if (violations > 0) {
    printf "check-public-hygiene: FAIL — %d violation(s) across %d file(s), %d line(s) [%s] (%s)\n", violations, files_checked, lines_checked, mode, bl_status
    print "Scrub or remove the flagged references before committing to a public repository."
    exit 1
  }
  printf "check-public-hygiene: OK — checked %d file(s), %d line(s) [%s] (%s)\n", files_checked, lines_checked, mode, bl_status
  exit 0
}
'
