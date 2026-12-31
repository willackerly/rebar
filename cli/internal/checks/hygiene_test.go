package checks

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/willackerly/rebar/cli/internal/testutil"
)

func TestCheckHygiene(t *testing.T) {
	clearSettings(t)

	// Construct synthetic test triggers dynamically so this test file itself
	// passes a self-reference scan.
	ip10 := "10." + "42.7.9"
	ip172 := "172." + "20.1.5"
	ip192 := "192.168." + "1.50"
	ipCGNAT := "100." + "88.4.12"
	ipLL := "169.254." + "10.20"
	ipULA := "fd" + "12:3456:789a::1"
	realEmail := "jane.smith" + "@" + "privatecorp.com"
	realHome := "/Users/" + "janesmith" + "/dev/proj"
	pemHdr := "-----BEGIN " + "RSA " + "PRIVATE KEY-----"
	ghTok := "ghp_" + "1234567890abcdefghij1234"
	awsTok := "AKIA" + "IOSFODNN7EXAMPLE"

	absentBL := filepath.Join(t.TempDir(), "does-not-exist.txt")

	t.Run("n=0 and n=1 clean staged diffs pass without blocklist", func(t *testing.T) {
		root := testutil.InitRepo(t)
		var out bytes.Buffer
		ctx := &Context{Root: root, Stdout: &out, Stderr: &out}
		if code := runHygiene(ctx, []string{"--staged", "--blocklist", absentBL}); code != 0 {
			t.Fatalf("empty staged exit %d:\n%s", code, out.String())
		}
		if !strings.Contains(out.String(), "OK — checked 0 file(s), 0 line(s)") {
			t.Errorf("missing honest denominator:\n%s", out.String())
		}

		testutil.WriteFile(t, root, "README.md", strings.Join([]string{
			"Loopback 127.0.0.1 and 0.0.0.0 and 8.8.8.8",
			"RFC 5737: 192.0.2.1, 198.51.100.5, 203.0.113.9, OID 1.2.10.0.0.1",
			"RFC 4193 CIDR doc: fc00::/7 and fd00::/8",
			"Safe emails: alice@example.com, noreply@anthropic.com, 1+u@users.noreply.github.com, git@github.com:org/repo.git, fn@file.go",
			"Safe paths: /Users/alice/dev/ and /home/runner/work/",
		}, "\n")+"\n")
		testutil.Git(t, root, "add", "README.md")
		out.Reset()
		if code := runHygiene(ctx, []string{"--staged", "--blocklist", absentBL}); code != 0 {
			t.Fatalf("clean staged exit %d:\n%s", code, out.String())
		}
	})

	t.Run("optional blocklist catches content, CamelCase, filenames and redacts terms", func(t *testing.T) {
		root := testutil.InitRepo(t)
		bl := filepath.Join(t.TempDir(), "private-blocklist.txt")
		testutil.WriteFile(t, filepath.Dir(bl), filepath.Base(bl), "# comment\n\nsecret-internal-repo\nvault.corp.invalid\nQuasarCodename\n")

		testutil.WriteFile(t, root, "2026-secret-internal-repo-note.md", strings.Join([]string{
			"uses secret-internal-repo",
			"url https://VAULT.CORP.INVALID/x",
			"symbol QuasarCodenameClient",
			"benign superquasarcodenameness",
		}, "\n")+"\n")
		testutil.Git(t, root, "add", "2026-secret-internal-repo-note.md")

		var out bytes.Buffer
		ctx := &Context{Root: root, Stdout: &out, Stderr: &out}
		if code := runHygiene(ctx, []string{"--staged", "--blocklist", bl}); code != 1 {
			t.Fatalf("expected failure exit 1, got %d:\n%s", code, out.String())
		}
		got := out.String()
		if !strings.Contains(got, "(path): [private-blocklist]") ||
			!strings.Contains(got, ":1: [private-blocklist]") ||
			!strings.Contains(got, ":2: [private-blocklist]") ||
			!strings.Contains(got, ":3: [private-blocklist]") {
			t.Errorf("missing expected blocklist hits:\n%s", got)
		}
		if strings.Contains(got, ":4:") {
			t.Errorf("embedded lowercase word should not match:\n%s", got)
		}
		if strings.Contains(strings.ToLower(got), "vault.corp.invalid") || strings.Contains(strings.ToLower(got), "quasarcodename") {
			t.Errorf("blocklist term leaked into output:\n%s", got)
		}
	})

	t.Run("generic detectors catch LAN IPs, emails, home paths, secrets, and --no-waivers", func(t *testing.T) {
		root := testutil.InitRepo(t)
		waiverMarker := "hygiene" + "-allow"
		testutil.WriteFile(t, root, "leak.txt", strings.Join([]string{
			ip10, ip172, ip192, ipCGNAT, ipLL, ipULA,
			realEmail, realHome, pemHdr, ghTok, awsTok,
			ip192 + " # " + waiverMarker,
		}, "\n")+"\n")
		testutil.Git(t, root, "add", "leak.txt")

		var out bytes.Buffer
		ctx := &Context{Root: root, Stdout: &out, Stderr: &out}
		if code := runHygiene(ctx, []string{"--staged", "--blocklist", absentBL}); code != 1 {
			t.Fatalf("expected failure exit 1, got %d:\n%s", code, out.String())
		}
		if strings.Contains(out.String(), "leak.txt:12:") {
			t.Errorf("waiver line should be skipped without --no-waivers:\n%s", out.String())
		}

		out.Reset()
		if code := runHygiene(ctx, []string{"--staged", "--blocklist", absentBL, "--no-waivers"}); code != 1 {
			t.Fatalf("expected failure with --no-waivers, got %d:\n%s", code, out.String())
		}
		if !strings.Contains(out.String(), "leak.txt:12: [lan-ip]") {
			t.Errorf("--no-waivers must catch waived line:\n%s", out.String())
		}
	})

	t.Run("--binary scans compiled binary printable strings", func(t *testing.T) {
		dir := t.TempDir()
		binPath := filepath.Join(dir, "fake.bin")
		bl := filepath.Join(dir, "bl.txt")
		testutil.WriteFile(t, dir, "bl.txt", "secret-internal-repo\n")
		payload := append([]byte{0x7f, 'E', 'L', 'F', 0x00, 0x01}, []byte("build-path="+realHome+"\x00pkg=secret-internal-repo\x00"+ghTok+"\x00")...)
		testutil.WriteFile(t, dir, "fake.bin", string(payload))

		var out bytes.Buffer
		ctx := &Context{Root: dir, Stdout: &out, Stderr: &out}
		if code := runHygiene(ctx, []string{"--binary", binPath, "--blocklist", bl, "--no-waivers"}); code != 1 {
			t.Fatalf("--binary expected exit 1, got %d:\n%s", code, out.String())
		}
		got := out.String()
		for _, want := range []string{"[home-path]", "[private-blocklist]", "[secret]", "no-waivers"} {
			if !strings.Contains(got, want) {
				t.Errorf("--binary output missing %s:\n%s", want, got)
			}
		}
	})

	t.Run("self-reference scan of hygiene.go and hygiene_test.go passes", func(t *testing.T) {
		root, _ := filepath.Abs(filepath.Join("..", "..", ".."))
		var out bytes.Buffer
		ctx := &Context{Root: root, Stdout: &out, Stderr: &out}
		if code := runHygiene(ctx, []string{"--files", "cli/internal/checks/hygiene.go", "cli/internal/checks/hygiene_test.go", "--blocklist", absentBL, "--no-waivers"}); code != 0 {
			t.Fatalf("self-reference scan failed (exit %d):\n%s", code, out.String())
		}
	})
}
