package integrity

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"

	"github.com/willackerly/rebar/cli/internal/testutil"
)

func shaOf(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

// fakeSide is a side whose committed files are files and whose manifest
// signs signed (path → content it signed).
func fakeSide(files, signed map[string]string) SyncSide {
	m := NewManifest("r")
	for p, c := range signed {
		m.Checksums[CategoryContracts][p] = FileEntry{SHA256: shaOf(c), Role: "architect"}
	}
	return SyncSide{Manifest: m, FileSHA: func(p string) (string, bool) {
		c, ok := files[p]
		return shaOf(c), ok
	}}
}

func TestResolveSyncClasses(t *testing.T) {
	root := t.TempDir()
	const (
		matched  = "architecture/CONTRACT-M.1.0.md" // theirs changed and signed it
		merged   = "architecture/CONTRACT-G.1.0.md" // both signed, git merged
		unsigned = "architecture/CONTRACT-U.1.0.md" // theirs changed it with plain git
		conflict = "architecture/CONTRACT-K.1.0.md"
	)
	disk := map[string]string{matched: "m2", merged: "g-merged", unsigned: "u2", conflict: "k<<<"}
	for p, c := range disk {
		testutil.WriteFile(t, root, p, c)
	}
	base := fakeSide(map[string]string{matched: "m1", merged: "g0", unsigned: "u1", conflict: "k0"},
		map[string]string{matched: "m1", merged: "g0", unsigned: "u1", conflict: "k0"})
	ours := fakeSide(map[string]string{matched: "m1", merged: "g-ours", unsigned: "u1", conflict: "k-ours"},
		map[string]string{matched: "m1", merged: "g-ours", unsigned: "u1", conflict: "k-ours"})
	theirs := fakeSide(map[string]string{matched: "m2", merged: "g-theirs", unsigned: "u2", conflict: "k-theirs"},
		map[string]string{matched: "m2", merged: "g-theirs", unsigned: "u1", conflict: "k-theirs"})

	res, err := ResolveSync(root, base, ours, theirs, map[string]bool{conflict: true})
	if err != nil {
		t.Fatal(err)
	}
	if got := res.Manifest.Checksums[CategoryContracts][matched].SHA256; got != shaOf("m2") {
		t.Errorf("matched: entry %s, want theirs' signed entry", got)
	}
	if len(res.Resign) != 1 || res.Resign[0] != merged {
		t.Errorf("Resign = %v, want [%s]", res.Resign, merged)
	}
	human := map[string]bool{}
	for _, p := range res.Human {
		human[p.Path] = true
	}
	if !human[unsigned] || !human[conflict] || len(human) != 2 {
		t.Errorf("Human = %+v, want %s and %s", res.Human, unsigned, conflict)
	}
	// Nothing sync resolves is signed by ResolveSync itself: every entry is a
	// side's entry, never the hash of the merged content.
	for p, e := range res.Manifest.Checksums[CategoryContracts] {
		if e.SHA256 == shaOf(disk[p]) && p != matched {
			t.Errorf("%s: ResolveSync wrote an entry for unsigned merged content", p)
		}
	}
}
