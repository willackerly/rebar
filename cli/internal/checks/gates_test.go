package checks

import "testing"

func TestContractPathVersion(t *testing.T) {
	for _, tc := range []struct{ path, prefix, id, version string }{
		{"architecture/CONTRACT-S1-FOO.1.0.md", "CONTRACT-", "S1-FOO", "1.0"},
		{"architecture/CONTRACT-C1-AGENTS.2.10.3.md", "CONTRACT-", "C1-AGENTS", "2.10.3"},
		{"a/CONTRACT-S1.FOO.1.0.md", "CONTRACT-", "S1.FOO", "1.0"},
		{"a/CONTRACT-A..1.0.md", "CONTRACT-", "A.", "1.0"},
		{"a/CONTRACT-.x.1.0.md", "CONTRACT-", "x", "1.0"}, // awk joins no dot after an empty first field
		{"a/CONTRACT-1.0.md", "CONTRACT-", "", "1.0"},
		{"a/CONTRACT-1.2.3.md", "CONTRACT-", "", "1.2.3"},
		{"a/CONTRACT-S1-FOO.md", "CONTRACT-", "", ""},
		{"a/CONTRACT-S1-FOO.v2.md", "CONTRACT-", "", ""},
		{"a/CONTRACT-.md", "CONTRACT-", "", ""},
		{"architecture/PARTNER-TOPOLOGY.1.0.md", "", "PARTNER-TOPOLOGY", "1.0"},
		{"architecture/PARTNER-TOPOLOGY.2.1.3.md", "", "PARTNER-TOPOLOGY", "2.1.3"},
		{"architecture/README.md", "", "", ""},
		{"architecture/SPEC-S1-FOO.2.0.md", "SPEC-", "S1-FOO", "2.0"},
	} {
		id, v := contractPathVersion(tc.path, tc.prefix)
		if id != tc.id || v != tc.version {
			t.Errorf("contractPathVersion(%q, %q) = %q, %q; want %q, %q", tc.path, tc.prefix, id, v, tc.id, tc.version)
		}
	}
}

func TestEchoLinesAndGrepQ(t *testing.T) {
	if !grepQ(fixSatisfied, "fix: x\n\nReproduced on: y") || grepQ(fixSatisfied, "fix: x\n\nReproduced on: \v") {
		t.Error("Reproduced on: needs a character that is not [[:space:]] (\\v included)")
	}
	if !grepQ(bypassMention, "a\nran --force") || grepQ(bypassMention, "--force-with-lease") {
		t.Error("--force must end the line or precede a space")
	}
}
