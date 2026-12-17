package cmd

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// installDocs are the repo-root files whose install, pin and checksum examples
// must name the current release. A release commit that bumps releaseVersion
// but not these docs fails here, before the tag is cut: setup-rebar.sh and the
// docs are fetched from the tag, so they can't be fixed after it.
var installDocs = []string{"README.md", "SETUP.md", "QUICKSTART.md"}

// semverMention matches a version of the form [v]MAJOR.MINOR.PATCH, and the
// character after it, so pre-release mentions (v4.1.0-rc.1) can be told apart.
var semverMention = regexp.MustCompile(`\bv?(\d+)\.(\d+)\.(\d+)(.?)`)

// Every stable version of the current major in the install docs must be the
// release version. Pre-release tags (a "-" suffix, as in the release-candidate
// history) and other majors (v3.1.2, still installable) are allowed.
func TestInstallDocsNameTheReleaseVersion(t *testing.T) {
	release := strings.TrimPrefix(releaseVersion, "v")
	major := strings.SplitN(release, ".", 2)[0]
	for _, name := range installDocs {
		body, err := os.ReadFile(filepath.Join("..", "..", name))
		if err != nil {
			t.Fatalf("reading %s: %v", name, err)
		}
		for i, line := range strings.Split(string(body), "\n") {
			for _, m := range semverMention.FindAllStringSubmatch(line, -1) {
				if m[1] != major || m[4] == "-" {
					continue
				}
				if got := m[1] + "." + m[2] + "." + m[3]; got != release {
					t.Errorf("%s:%d names %s, but the release is %s: update the install docs in the release commit\n  %s",
						name, i+1, got, releaseVersion, strings.TrimSpace(line))
				}
			}
		}
	}
}
