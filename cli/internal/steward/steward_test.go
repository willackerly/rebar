package steward

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/willackerly/rebar/cli/internal/checks"
	"github.com/willackerly/rebar/cli/internal/testutil"
)

func TestJQString(t *testing.T) {
	cases := map[string]string{
		"plain":            "plain",
		"ünïcode ✓":        "ünïcode ✓",
		"caf\xe9 x":        "caf� x", // a lead byte without its continuation: one U+FFFD
		"\x80\xbf":         "��",     // stray continuation bytes: one each
		"\xc0\xaf":         "��",     // C0 is never valid
		"\xe0\x80\x80":     "�",      // overlong: the whole sequence
		"\xed\xa0\x80":     "�",      // a surrogate
		"\xf4\x90\x80\x80": "�",      // beyond U+10FFFF
		"ab\xe2\x82":       "ab�",    // cut short at the end: the rest
		"\xff":             "�",
	}
	for in, want := range cases {
		if got := jqString(in); got != want {
			t.Errorf("jqString(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestJQPretty(t *testing.T) {
	v := object{
		{"s", "q\"b\\n\n\t\r\b\f\x01\x7f/<>& "},
		{"empty", []any{}},
		{"obj", object{}},
		{"list", []any{1, true, object{{"k", "v"}}}},
		{"null", nil},
	}
	want := `{
  "s": "q\"b\\n\n\t\r\b\f\u0001\u007f/<>&` + " " + `",
  "empty": [],
  "obj": {},
  "list": [
    1,
    true,
    {
      "k": "v"
    }
  ],
  "null": null
}
`
	if got := jqPretty(v); got != want {
		t.Errorf("jqPretty:\n%s\nwant:\n%s", got, want)
	}
}

func TestParseJSONStream(t *testing.T) {
	vals, err := parseJSONStream([]byte(`{"b":1,"a":[2.5,"x"]}` + "\n" + `{"c":{}}{"d":null}`))
	if err != nil {
		t.Fatal(err)
	}
	var got string
	for _, v := range vals {
		got += jqPretty(v)
	}
	want := "{\n  \"b\": 1,\n  \"a\": [\n    2.5,\n    \"x\"\n  ]\n}\n{\n  \"c\": {}\n}\n{\n  \"d\": null\n}\n"
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	if _, err := parseJSONStream([]byte(`{"a":`)); err == nil {
		t.Error("truncated JSON parsed")
	}
}

func TestParseContractFile(t *testing.T) {
	cases := []struct{ path, prefix, id, version string }{
		{"/x/CONTRACT-S1-FOO.2.1.md", "CONTRACT-", "S1-FOO", "2.1"},
		{"CONTRACT-S1-FOO.3.md", "CONTRACT-", "S1-FOO", "3.0"},
		{"CONTRACT-PLAIN.md", "CONTRACT-", "PLAIN", "1.0"},
		{"CONTRACT-A.B.1.2.3.md", "CONTRACT-", "A.B.1", "2.3"},
		{"CONTRACT-X.1.0.impl.md", "CONTRACT-", "X.1.0.impl", "1.0"},
		{"/x/PARTNER-TOPOLOGY.1.0.md", "", "PARTNER-TOPOLOGY", "1.0"},
		{"/x/SPEC-S1-API.2.1.md", "SPEC-", "S1-API", "2.1"},
	}
	for _, tc := range cases {
		if id, v := parseContractFile(tc.path, tc.prefix); id != tc.id || v != tc.version {
			t.Errorf("parseContractFile(%q, %q) = %q %q, want %q %q", tc.path, tc.prefix, id, v, tc.id, tc.version)
		}
	}
}

func TestActionItems(t *testing.T) {
	all := []*contract{
		{id: "D", lifecycle: "draft", sections: [5]bool{true, false, true, false, false}},
		{id: "T", lifecycle: "testing", discoveries: []discovery{{"dispute", "x"}, {"dispute", "y"}, {"discovery", "z"}}},
		{id: "A", lifecycle: "active"},
	}
	a := actionItems(all, 5, 7)
	want := actions{
		architect: []string{"D is DRAFT — missing sections: Behavioral,Tests,Implementing Files", "T has 2 DISPUTE discovery(ies) — needs resolution"},
		englead:   []string{"T is TESTING — needs test files for verification", "2 enforcement check(s) failing"},
		product:   []string{"T has 1 DISCOVERY item(s) — needs triage"},
		dev:       []string{"T is TESTING — needs test files", "A is ACTIVE — needs implementing files"},
	}
	eq := func(a, b []string) bool {
		if len(a) != len(b) {
			return false
		}
		for i := range a {
			if a[i] != b[i] {
				return false
			}
		}
		return true
	}
	if !eq(a.architect, want.architect) || !eq(a.englead, want.englead) || !eq(a.product, want.product) || !eq(a.dev, want.dev) {
		t.Errorf("actionItems = %+v\nwant %+v", a, want)
	}
}

func TestStewardContractPrefix(t *testing.T) {
	fullContract := "# Contract\n\n## Interfaces\nx\n## Behavioral\nx\n## Errors\nx\n## Tests\nx\n## Implementing Files\nx\n"
	hdr := func(id string) string { return testutil.Tags.Replace("// @contract:" + id + "\n") }

	t.Run("empty prefix scans semver contracts and excludes non-contracts", func(t *testing.T) {
		root := t.TempDir()
		testutil.WriteFile(t, root, ".rebarrc", "tier = 1\ncontract_prefix = \"\"\n")
		testutil.WriteFile(t, root, "architecture/PARTNER-TOPOLOGY.1.0.md", fullContract)
		testutil.WriteFile(t, root, "architecture/PARTNER-TOPOLOGY.1.0.impl.md", fullContract)
		testutil.WriteFile(t, root, "architecture/CONTRACT-TEMPLATE.md", fullContract)
		testutil.WriteFile(t, root, "architecture/CONTRACT-SEAM-TEMPLATE.md", fullContract)
		testutil.WriteFile(t, root, "architecture/CONTRACT-REGISTRY.md", fullContract)
		testutil.WriteFile(t, root, "architecture/README.md", fullContract)
		testutil.WriteFile(t, root, "architecture/DESIGN.md", fullContract)
		testutil.WriteFile(t, root, "src/topology.go", hdr("PARTNER-TOPOLOGY.1.0")+"package src\n")
		testutil.WriteFile(t, root, "src/topology_test.go", hdr("PARTNER-TOPOLOGY.1.0")+"package src\n")

		var out, errBuf bytes.Buffer
		ctx := &checks.Context{Root: root, Stdout: &out, Stderr: &errBuf}
		if code := Run(ctx, []string{"--summary"}); code != 0 {
			t.Fatalf("steward --summary exit %d: out=%q err=%q", code, out.String(), errBuf.String())
		}
		if !strings.Contains(out.String(), "Steward: 1 contracts (0d/0a/0t/1ip)") {
			t.Fatalf("unexpected summary: %q", out.String())
		}
		if _, err := os.Stat(filepath.Join(root, "architecture", ".state", "PARTNER-TOPOLOGY.1.0.json")); err != nil {
			t.Fatalf("state file missing: %v", err)
		}

		// --check PARTNER-TOPOLOGY succeeds
		out.Reset()
		errBuf.Reset()
		if code := Run(ctx, []string{"--check", "PARTNER-TOPOLOGY"}); code != 0 {
			t.Fatalf("steward --check exit %d: out=%q err=%q", code, out.String(), errBuf.String())
		}
		if !strings.Contains(out.String(), `"contract_id": "PARTNER-TOPOLOGY"`) {
			t.Fatalf("--check output missing contract_id: %q", out.String())
		}

		// --check MISSING lists PARTNER-TOPOLOGY as a valid ID and no templates/docs
		out.Reset()
		errBuf.Reset()
		if code := Run(ctx, []string{"--check", "MISSING"}); code != 1 {
			t.Fatalf("steward --check MISSING exit %d, want 1", code)
		}
		if !strings.Contains(errBuf.String(), "  PARTNER-TOPOLOGY\n") || strings.Contains(errBuf.String(), "README") {
			t.Fatalf("--check MISSING stderr = %q", errBuf.String())
		}
	})

	t.Run("custom prefix SPEC-", func(t *testing.T) {
		root := t.TempDir()
		testutil.WriteFile(t, root, ".rebarrc", "tier = 1\ncontract_prefix = SPEC-\n")
		testutil.WriteFile(t, root, "architecture/SPEC-S1-API.2.1.md", fullContract)
		testutil.WriteFile(t, root, "architecture/SPEC-TEMPLATE.md", fullContract)
		testutil.WriteFile(t, root, "architecture/CONTRACT-S9-OLD.1.0.md", fullContract)
		testutil.WriteFile(t, root, "src/api.go", hdr("S1-API.2.1")+"package src\n")

		var out, errBuf bytes.Buffer
		ctx := &checks.Context{Root: root, Stdout: &out, Stderr: &errBuf}
		if code := Run(ctx, []string{"--summary"}); code != 0 {
			t.Fatalf("steward --summary exit %d: out=%q err=%q", code, out.String(), errBuf.String())
		}
		if !strings.Contains(out.String(), "Steward: 1 contracts (0d/0a/1t/0ip)") {
			t.Fatalf("unexpected summary: %q", out.String())
		}
		if _, err := os.Stat(filepath.Join(root, "architecture", ".state", "S1-API.2.1.json")); err != nil {
			t.Fatalf("state file missing: %v", err)
		}
	})
}

func TestStewardStateDirOptIn(t *testing.T) {
	root := t.TempDir()
	testutil.WriteFile(t, root, ".rebarrc", "tier = 1\nsteward_state_dir = .rebar/state\n")
	testutil.WriteFile(t, root, "architecture/CONTRACT-S1-API.1.0.md", "# API\n## Interfaces\nx\n## Behavioral\nx\n## Errors\nx\n## Tests\nx\n## Implementing Files\nx\n")

	var out, errBuf bytes.Buffer
	ctx := &checks.Context{Root: root, Stdout: &out, Stderr: &errBuf}
	if code := Run(ctx, nil); code != 0 {
		t.Fatalf("steward exit %d: out=%q err=%q", code, out.String(), errBuf.String())
	}
	for _, want := range []string{
		filepath.Join(root, ".rebar", "state", "steward-report.json"),
		filepath.Join(root, ".rebar", "state", "STEWARD_REPORT.md"),
		filepath.Join(root, ".rebar", "state", "S1-API.1.0.json"),
	} {
		if _, err := os.Stat(want); err != nil {
			t.Errorf("expected opt-in steward artifact at %s: %v", want, err)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "STEWARD_REPORT.md")); err == nil {
		t.Errorf("root STEWARD_REPORT.md should not be written when steward_state_dir is set")
	}
	if _, err := os.Stat(filepath.Join(root, "architecture", ".state")); err == nil {
		t.Errorf("architecture/.state should not be created when steward_state_dir is set")
	}
}
