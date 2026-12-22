package checks

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/willackerly/rebar/cli/internal/config"
)

// check-hygiene: public-repository pre-commit, diff, file, and binary hygiene
// guard. Native Go port of scripts/check-public-hygiene.sh plus compiled-binary
// printable-string scanning (`--binary`) and strict mode (`--no-waivers`).
//
// Invariant (why this check blocks when enabled):
//   Committing private repository names, internal codenames, private LAN IPs,
//   workstation home paths, personal emails, or credentials into a public git
//   repository leaks them into immutable public history. The committer directly
//   controls every staged path and line, so fixing the flagged text unblocks
//   the commit immediately.
//
// Opt-in via `.rebarrc` (`checks_enable = check-hygiene`, or `rebar init --public`)
// so private internal repos are never blocked on internal RFC-1918 IPs or team
// emails, while public repos enforce it on every commit.
func init() {
	register(&Check{Name: "check-hygiene", Run: runHygiene})
}

var (
	hygieneHunkRE     = regexp.MustCompile(`\+(\d+)`)
	hygieneIPv4RE     = regexp.MustCompile(`\d+\.\d+\.\d+\.\d+`)
	hygieneIPv6ULARE  = regexp.MustCompile(`f[cd][0-9a-f]{2}:[0-9a-f:]+`)
	hygieneHomePathRE = regexp.MustCompile(`/(?:Users|home)/([A-Za-z0-9._-]+)/`)
	hygieneEmailRE    = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`)
	hygienePEMRE      = regexp.MustCompile(`-----BEGIN (?:(?:RSA|EC|DSA|OPENSSH|PGP) )?PRIVATE KEY-----`)
	hygieneGHPAT1RE   = regexp.MustCompile(`gh[po]_[A-Za-z0-9]{20,}`)
	hygieneGHPAT2RE   = regexp.MustCompile(`github_pat_[A-Za-z0-9_]{20,}`)
	hygieneAWSRE      = regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`)
	hygieneAPIPrefRE  = regexp.MustCompile(`sk-(?:ant|proj)-[A-Za-z0-9_-]{20,}`)
	hygieneSlackRE    = regexp.MustCompile(`xox[baprs]-[A-Za-z0-9-]{10,}`)
	hygieneAlnumRE    = regexp.MustCompile(`^[a-z0-9]+$`)
)

var hygieneAllowedUsers = map[string]bool{
	"user": true, "username": true, "alice": true, "bob": true, "charlie": true,
	"dev": true, "developer": true, "runner": true, "ubuntu": true, "vscode": true,
	"codespace": true, "you": true, "yourname": true, "me": true, "example": true,
	"test": true, "ci": true, "admin": true, "root": true, "app": true, "node": true,
	"go": true, "git": true, "foo": true, "bar": true, "myuser": true, "someone": true,
	"your-user": true, "your_user": true,
}

var hygieneNonTLD = map[string]bool{
	"go": true, "sh": true, "md": true, "ts": true, "tsx": true, "js": true,
	"jsx": true, "mjs": true, "cjs": true, "py": true, "rs": true, "json": true,
	"yaml": true, "yml": true, "txt": true, "svg": true, "png": true, "jpg": true,
	"jpeg": true, "gif": true, "css": true, "html": true, "toml": true, "lock": true,
	"mod": true, "sum": true, "env": true, "cfg": true, "ini": true, "sql": true,
	"proto": true, "pdf": true, "csv": true, "xml": true, "log": true, "embed": true,
	"bak": true, "tmp": true,
}

var hygieneAllowedEmails = map[string]bool{
	"noreply@anthropic.com":  true,
	"no-reply@anthropic.com": true,
	"noreply@github.com":     true,
	"no-reply@github.com":    true,
	"git@github.com":         true,
	"git@gitlab.com":         true,
	"git@bitbucket.org":      true,
}

type blocklistTerm struct {
	idx   int
	lower string
	alnum bool
}

type hygieneScanner struct {
	mode          string
	noWaivers     bool
	hasBlocklist  bool
	terms         []blocklistTerm
	filesChecked  int
	linesChecked  int
	violations    int
	out           strings.Builder
}

func defaultBlocklistPath() string {
	if p := config.Getenv("REBAR_PRIVATE_BLOCKLIST"); p != "" {
		return p
	}
	home := config.Getenv("HOME")
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	if home == "" {
		return ""
	}
	return filepath.Join(home, ".config", "rebar", "private-blocklist.txt")
}

func loadBlocklist(path string) ([]blocklistTerm, bool) {
	if path == "" {
		return nil, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	var terms []blocklistTerm
	idx := 0
	for _, raw := range strings.Split(string(data), "\n") {
		s := strings.TrimSpace(strings.TrimSuffix(raw, "\r"))
		if s == "" || strings.HasPrefix(s, "#") {
			continue
		}
		idx++
		low := strings.ToLower(s)
		terms = append(terms, blocklistTerm{
			idx:   idx,
			lower: low,
			alnum: hygieneAlnumRE.MatchString(low),
		})
	}
	return terms, true
}

func (s *hygieneScanner) report(path string, lineno int, cat, msg string) {
	s.violations++
	if lineno == 0 {
		fmt.Fprintf(&s.out, "  %s (path): [%s] %s\n", path, cat, msg)
	} else {
		fmt.Fprintf(&s.out, "  %s:%d: [%s] %s\n", path, lineno, cat, msg)
	}
}

func isASCIIAlnum(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
}

func isASCIILower(b byte) bool { return b >= 'a' && b <= 'z' }
func isASCIIUpper(b byte) bool { return b >= 'A' && b <= 'Z' }

func (s *hygieneScanner) checkBlocklist(path string, lineno int, text string) {
	if len(s.terms) == 0 {
		return
	}
	low := strings.ToLower(text)
	for _, t := range s.terms {
		tlen := len(t.lower)
		start := 0
		for start <= len(low)-tlen {
			rel := strings.Index(low[start:], t.lower)
			if rel < 0 {
				break
			}
			pos := start + rel
			if !t.alnum {
				s.report(path, lineno, "private-blocklist", fmt.Sprintf("matches local blocklist entry #%d (redacted)", t.idx))
				break
			}
			okLeft := pos == 0 || !isASCIIAlnum(text[pos-1]) || (isASCIILower(text[pos-1]) && isASCIIUpper(text[pos]))
			end := pos + tlen
			okRight := end >= len(text) || !isASCIIAlnum(text[end]) || (isASCIILower(text[end-1]) && isASCIIUpper(text[end]))
			if okLeft && okRight {
				s.report(path, lineno, "private-blocklist", fmt.Sprintf("matches local blocklist entry #%d (redacted)", t.idx))
				break
			}
			start = pos + 1
		}
	}
}

func isPrivateIPv4(a, b, c, d int) bool {
	if a < 0 || a > 255 || b < 0 || b > 255 || c < 0 || c > 255 || d < 0 || d > 255 {
		return false
	}
	// RFC 1918: 10/8, 172.16/12, 192.168/16
	if a == 10 {
		return true
	}
	if a == 172 && b >= 16 && b <= 31 {
		return true
	}
	if a == 192 && b == 168 {
		return true
	}
	// RFC 6598 CGNAT / Tailscale: 100.64/10
	if a == 100 && b >= 64 && b <= 127 {
		return true
	}
	// RFC 3927 link-local: 169.254/16
	if a == 169 && b == 254 {
		return true
	}
	return false
}

func (s *hygieneScanner) checkLANIPs(path string, lineno int, text string) {
	for _, loc := range hygieneIPv4RE.FindAllStringIndex(text, -1) {
		tok := text[loc[0]:loc[1]]
		if loc[0] > 0 && (text[loc[0]-1] == '.' || (text[loc[0]-1] >= '0' && text[loc[0]-1] <= '9')) {
			continue
		}
		if loc[1] < len(text) && (text[loc[1]] == '.' || (text[loc[1]] >= '0' && text[loc[1]] <= '9')) {
			continue
		}
		parts := strings.Split(tok, ".")
		if len(parts) != 4 {
			continue
		}
		a, e1 := strconv.Atoi(parts[0])
		b, e2 := strconv.Atoi(parts[1])
		c, e3 := strconv.Atoi(parts[2])
		d, e4 := strconv.Atoi(parts[3])
		if e1 == nil && e2 == nil && e3 == nil && e4 == nil && isPrivateIPv4(a, b, c, d) {
			s.report(path, lineno, "lan-ip", "private/non-public IPv4 address: "+tok)
		}
	}

	low := strings.ToLower(text)
	for _, loc := range hygieneIPv6ULARE.FindAllStringIndex(low, -1) {
		tok := low[loc[0]:loc[1]]
		if loc[0] > 0 && isHexOrColon(low[loc[0]-1]) {
			continue
		}
		nextCh := byte(0)
		if loc[1] < len(low) {
			nextCh = low[loc[1]]
			if isHexDigit(nextCh) {
				continue
			}
		}
		if strings.Count(tok, ":") < 2 {
			continue
		}
		// Skip bare RFC 4193 CIDR range notations (fc00::/7, fd00::/8).
		if (tok == "fc00"+"::" || tok == "fd00"+"::") && nextCh == '/' {
			continue
		}
		s.report(path, lineno, "lan-ip", "private IPv6 ULA address: "+tok)
	}
}

func isHexDigit(b byte) bool {
	return (b >= '0' && b <= '9') || (b >= 'a' && b <= 'f')
}

func isHexOrColon(b byte) bool {
	return isHexDigit(b) || b == ':'
}

func (s *hygieneScanner) checkHomePaths(path string, lineno int, text string) {
	for _, m := range hygieneHomePathRE.FindAllStringSubmatch(text, -1) {
		user := strings.ToLower(m[1])
		if !hygieneAllowedUsers[user] {
			s.report(path, lineno, "home-path", "workstation home path: "+m[0])
		}
	}
}

func isAllowedEmail(addr string) bool {
	addr = strings.ToLower(addr)
	if hygieneAllowedEmails[addr] {
		return true
	}
	_, dom, ok := strings.Cut(addr, "@")
	if !ok {
		return true
	}
	switch dom {
	case "example.com", "example.org", "example.net", "example.edu", "localhost", "invalid", "test", "users.noreply.github.com":
		return true
	}
	for _, suf := range []string{".example.com", ".example.org", ".example.net", ".example.edu", ".example", ".invalid", ".localhost", ".test", ".users.noreply.github.com"} {
		if strings.HasSuffix(dom, suf) {
			return true
		}
	}
	parts := strings.Split(dom, ".")
	if len(parts) > 0 && hygieneNonTLD[parts[len(parts)-1]] {
		return true
	}
	return false
}

func (s *hygieneScanner) checkEmails(path string, lineno int, text string) {
	for _, loc := range hygieneEmailRE.FindAllStringIndex(text, -1) {
		if loc[0] > 0 && text[loc[0]-1] == '/' {
			continue
		}
		tok := strings.TrimRight(text[loc[0]:loc[1]], ".")
		if !isAllowedEmail(tok) {
			s.report(path, lineno, "email", "non-allowlisted email address: "+tok)
		}
	}
}

func (s *hygieneScanner) checkSecrets(path string, lineno int, text string) {
	if hygienePEMRE.MatchString(text) {
		s.report(path, lineno, "secret", "private key PEM header detected")
	}
	if hygieneGHPAT1RE.MatchString(text) || hygieneGHPAT2RE.MatchString(text) {
		s.report(path, lineno, "secret", "GitHub personal access token pattern detected")
	}
	if hygieneAWSRE.MatchString(text) {
		s.report(path, lineno, "secret", "AWS access key ID pattern detected")
	}
	if hygieneAPIPrefRE.MatchString(text) {
		s.report(path, lineno, "secret", "API key prefix pattern detected")
	}
	if hygieneSlackRE.MatchString(text) {
		s.report(path, lineno, "secret", "Slack token pattern detected")
	}
}

func (s *hygieneScanner) scanPath(path string) {
	s.filesChecked++
	s.checkBlocklist(path, 0, path)
	if s.mode != "files" && s.mode != "binary" {
		s.checkHomePaths(path, 0, path)
	}
	s.checkEmails(path, 0, path)
}

func (s *hygieneScanner) scanLine(path string, lineno int, text string) {
	s.linesChecked++
	if !s.noWaivers && strings.Contains(text, "hygiene-allow") {
		return
	}
	s.checkBlocklist(path, lineno, text)
	s.checkHomePaths(path, lineno, text)
	s.checkSecrets(path, lineno, text)
	// Compiled binaries pack adjacent string constants without NUL separators
	// (e.g. Go .rodata) and include stdlib RFC base addresses, so skip generic
	// IP/email heuristics in --binary mode while enforcing blocklist, home-path,
	// and secret checks at zero false positives.
	if s.mode != "binary" {
		s.checkLANIPs(path, lineno, text)
		s.checkEmails(path, lineno, text)
	}
}

func (s *hygieneScanner) scanUnifiedDiff(diffBytes []byte) {
	var file string
	lineno := 0
	sc := bufio.NewScanner(bytes.NewReader(diffBytes))
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "+++ b/"):
			file = line[6:]
		case strings.HasPrefix(line, "+++ "):
			file = ""
		case strings.HasPrefix(line, "@@ "):
			if m := hygieneHunkRE.FindStringSubmatch(line); m != nil {
				lineno, _ = strconv.Atoi(m[1])
			}
		case strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "+++"):
			if file != "" {
				s.scanLine(file, lineno, line[1:])
				lineno++
			}
		}
	}
}

// extractPrintableRuns yields contiguous printable ASCII runs (>=4 bytes) from
// a compiled binary for `--binary` zero-waiver scanning.
func extractPrintableRuns(data []byte) []string {
	var runs []string
	start := -1
	for i, b := range data {
		if b >= 0x20 && b <= 0x7e {
			if start < 0 {
				start = i
			}
		} else {
			if start >= 0 && i-start >= 4 {
				runs = append(runs, string(data[start:i]))
			}
			start = -1
		}
	}
	if start >= 0 && len(data)-start >= 4 {
		runs = append(runs, string(data[start:]))
	}
	return runs
}

func runHygiene(ctx *Context, args []string) int {
	mode := "staged"
	target := ""
	blocklist := defaultBlocklistPath()
	noWaivers := false
	var files []string

	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--staged":
			mode = "staged"
		case "--commit":
			if i+1 >= len(args) {
				fmt.Fprintln(ctx.Stderr, "check-hygiene: --commit requires a revision")
				return 2
			}
			mode = "commit"
			i++
			target = args[i]
		case "--range":
			if i+1 >= len(args) {
				fmt.Fprintln(ctx.Stderr, "check-hygiene: --range requires a revision range")
				return 2
			}
			mode = "range"
			i++
			target = args[i]
		case "--files":
			mode = "files"
			for i+1 < len(args) {
				next := args[i+1]
				if next == "--blocklist" || next == "--no-waivers" {
					break
				}
				i++
				if next == "--" {
					files = append(files, args[i+1:]...)
					i = len(args)
					break
				}
				files = append(files, next)
			}
		case "--binary":
			mode = "binary"
			for i+1 < len(args) {
				next := args[i+1]
				if next == "--blocklist" || next == "--no-waivers" {
					break
				}
				i++
				if next == "--" {
					files = append(files, args[i+1:]...)
					i = len(args)
					break
				}
				files = append(files, next)
			}
		case "--blocklist":
			if i+1 >= len(args) {
				fmt.Fprintln(ctx.Stderr, "check-hygiene: --blocklist requires a path")
				return 2
			}
			i++
			blocklist = args[i]
		case "--no-waivers":
			noWaivers = true
		case "-h", "--help":
			fmt.Fprintln(ctx.Stdout, "Usage: rebar run check-hygiene [--staged|--commit <rev>|--range <a..b>|--files <paths...>|--binary <paths...>] [--blocklist <path>] [--no-waivers]")
			return 0
		default:
			fmt.Fprintf(ctx.Stderr, "check-hygiene: unknown argument %q (try --help)\n", args[i])
			return 2
		}
	}

	if (mode == "files" || mode == "binary") && len(files) == 0 {
		fmt.Fprintf(ctx.Stderr, "check-hygiene: --%s requires at least one path\n", mode)
		return 2
	}

	terms, hasBL := loadBlocklist(blocklist)
	sc := &hygieneScanner{
		mode:         mode,
		noWaivers:    noWaivers,
		hasBlocklist: hasBL,
		terms:        terms,
	}

	switch mode {
	case "staged", "commit", "range":
		if err := exec.Command("git", "-C", ctx.Root, "rev-parse", "--git-dir").Run(); err != nil {
			fmt.Fprintf(ctx.Stdout, "check-hygiene: SKIP — not a git repository (%s)\n", ctx.Root)
			return 0
		}
		var nameArgs, diffArgs []string
		switch mode {
		case "staged":
			nameArgs = []string{"-C", ctx.Root, "diff", "--cached", "--diff-filter=ACMR", "--name-only"}
			diffArgs = []string{"-C", ctx.Root, "diff", "--cached", "--diff-filter=ACMR", "--no-color", "-U0", "--"}
		case "commit":
			nameArgs = []string{"-C", ctx.Root, "show", "--format=", "--diff-filter=ACMR", "--name-only", target, "--"}
			diffArgs = []string{"-C", ctx.Root, "show", "--format=", "--diff-filter=ACMR", "--no-color", "-U0", target, "--"}
		case "range":
			nameArgs = []string{"-C", ctx.Root, "diff", "--diff-filter=ACMR", "--name-only", target, "--"}
			diffArgs = []string{"-C", ctx.Root, "diff", "--diff-filter=ACMR", "--no-color", "-U0", target, "--"}
		}
		namesOut, err := exec.Command("git", nameArgs...).Output()
		if err != nil {
			fmt.Fprintf(ctx.Stderr, "check-hygiene: git failed: %v\n", err)
			return 2
		}
		for _, p := range strings.Split(strings.TrimSpace(string(namesOut)), "\n") {
			if p != "" {
				sc.scanPath(p)
			}
		}
		diffOut, err := exec.Command("git", diffArgs...).Output()
		if err != nil {
			fmt.Fprintf(ctx.Stderr, "check-hygiene: git diff failed: %v\n", err)
			return 2
		}
		sc.scanUnifiedDiff(diffOut)

	case "files":
		for _, f := range files {
			full := f
			if !filepath.IsAbs(full) {
				full = filepath.Join(ctx.WorkDir(), full)
			}
			data, err := os.ReadFile(full)
			if err != nil {
				fmt.Fprintf(ctx.Stderr, "check-hygiene: file not found: %s\n", f)
				return 2
			}
			display := f
			if rel, err := filepath.Rel(ctx.Root, full); err == nil && !strings.HasPrefix(rel, "..") {
				display = filepath.ToSlash(rel)
			}
			sc.scanPath(display)
			for i, line := range strings.Split(string(data), "\n") {
				sc.scanLine(display, i+1, strings.TrimSuffix(line, "\r"))
			}
		}

	case "binary":
		for _, f := range files {
			full := f
			if !filepath.IsAbs(full) {
				full = filepath.Join(ctx.WorkDir(), full)
			}
			data, err := os.ReadFile(full)
			if err != nil {
				fmt.Fprintf(ctx.Stderr, "check-hygiene: binary not found: %s\n", f)
				return 2
			}
			display := f
			if rel, err := filepath.Rel(ctx.Root, full); err == nil && !strings.HasPrefix(rel, "..") {
				display = filepath.ToSlash(rel)
			}
			sc.scanPath(display)
			for i, run := range extractPrintableRuns(data) {
				sc.scanLine(display, i+1, run)
			}
		}
	}

	blStatus := "local blocklist: not present — generic checks only"
	if sc.hasBlocklist {
		blStatus = fmt.Sprintf("local blocklist: %d term(s) loaded", len(sc.terms))
	}
	if noWaivers {
		blStatus += ", no-waivers"
	}
	if sc.violations > 0 {
		fmt.Fprint(ctx.Stdout, sc.out.String())
		fmt.Fprintf(ctx.Stdout, "check-hygiene: FAIL — %d violation(s) across %d file(s), %d line(s) [%s] (%s)\n",
			sc.violations, sc.filesChecked, sc.linesChecked, sc.mode, blStatus)
		fmt.Fprintln(ctx.Stdout, "Scrub or remove the flagged references before committing to a public repository.")
		return 1
	}
	fmt.Fprintf(ctx.Stdout, "check-hygiene: OK — checked %d file(s), %d line(s) [%s] (%s)\n",
		sc.filesChecked, sc.linesChecked, sc.mode, blStatus)
	return 0
}
