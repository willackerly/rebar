package integrity

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/willackerly/rebar/cli/internal/config"
)

// Manifest is the central integrity tracking document at .rebar/integrity.json.
//
// On disk (schema 2.0, since rebar v4.1) it is one JSON object per line: a header
// line, then one line per protected file, sorted by path, with a blank line
// between lines:
//
//	{"schema_version":"2.0","repo_id":"…","generated_at":"…","generated_by":"rebar init"}
//
//	{"path":"architecture/CONTRACT-A.1.0.md","category":"contracts","sha256":"…","role":"architect","role_hmac":"…"}
//
//	{"path":"tests/test_a.py","category":"tests","sha256":"…","role":"tester","role_hmac":"…","assertion_count":3}
//
// The layout is what makes it merge with plain git, including forge merge
// buttons: an edit to one file's entry changes one line, and the blank line
// keeps edits to neighbouring entries from touching (git conflicts on
// changes that touch). Two branches that change the same file's entry
// conflict on that one line, a real overlap; `rebar sync` resolves it. The
// header is written once by `rebar init`, entries carry no timestamp, and the
// ratchet floors are derived from the entries (see DerivedFloors).
//
// LoadManifest also reads the schema 1.0 layout (one indented JSON
// document, rebar v4.0.x); Save always writes 2.0, so the first rebar command that
// saves the manifest converts it. The conversion is deterministic, so two
// branches converting the same manifest write the same lines.
//
// The file is a stream of JSON values, not one document: jq reads it
// (`jq -s . .rebar/integrity.json`), a strict single-document parser does not.
type Manifest struct {
	SchemaVersion string                          `json:"schema_version"`
	GeneratedAt   time.Time                       `json:"generated_at"`
	GeneratedBy   string                          `json:"generated_by"`
	RepoID        string                          `json:"repo_id"`
	Checksums     map[string]map[string]FileEntry `json:"checksums"` // category → path → entry
	// Ratchets holds legacy stored floors from manifests written before floors
	// were derived. They are kept as a frozen lower bound and never raised.
	Ratchets map[string]Ratchet `json:"ratchets,omitempty"`
}

// FileEntry tracks a single protected file's integrity state.
//
// Schema 1.0 also had modified_at, the time of signing; it is read and
// dropped (nothing checked it, and a timestamp made every re-sign of the same
// content a different line).
type FileEntry struct {
	SHA256      string      `json:"sha256"`
	Role        string      `json:"role"`
	RoleHMAC    string      `json:"role_hmac"`
	AssertCount *int        `json:"assertion_count,omitempty"`
	Signatures  []Signature `json:"signatures,omitempty"`
}

// Signature is an Ed25519 attestation (Phase 5).
type Signature struct {
	KeyID      string    `json:"key_id"`
	Identity   string    `json:"identity"`
	Role       string    `json:"role"`
	Timestamp  time.Time `json:"timestamp"`
	HashSigned string    `json:"hash_signed"`
	Sig        string    `json:"signature"`
}

// Ratchet is a legacy stored floor for a monotonically non-decreasing metric.
// Current is read from old manifests but no longer written.
type Ratchet struct {
	Min     int `json:"min"`
	Current int `json:"current,omitempty"`
}

// Categories of protected files.
const (
	CategoryEnforcement = "enforcement"
	CategoryContracts   = "contracts"
	CategoryTests       = "tests"
)

// SchemaVersion is the manifest layout Save writes.
const SchemaVersion = "2.0"

// NewManifest creates an empty manifest with defaults.
func NewManifest(repoID string) *Manifest {
	return &Manifest{
		SchemaVersion: SchemaVersion,
		GeneratedAt:   time.Now().UTC().Truncate(time.Second),
		GeneratedBy:   "rebar init",
		RepoID:        repoID,
		Checksums: map[string]map[string]FileEntry{
			CategoryEnforcement: {},
			CategoryContracts:   {},
			CategoryTests:       {},
		},
	}
}

// ManifestPath returns the path to integrity.json.
func ManifestPath(rebarDir string) string {
	return filepath.Join(rebarDir, "integrity.json")
}

// IsDerived reports whether the repo-relative path p, in the repo at
// repoRoot, is a generated file that is no longer protected: the contract
// registry (<contracts_dir>/CONTRACT-REGISTRY.md), which `rebar run
// compute-registry` derives from the contracts and `compute-registry
// --check` checks instead. A file of that name anywhere else is not derived.
// Entries of derived files are dropped when a manifest is read.
func IsDerived(repoRoot, p string) bool {
	dir := filepath.ToSlash(config.ContractsDirFor(repoRoot))
	return filepath.ToSlash(p) == path.Join(dir, "CONTRACT-REGISTRY.md")
}

// LoadManifest reads .rebar/integrity.json (schema 1.0 or 2.0) of the repo
// whose .rebar directory is rebarDir.
func LoadManifest(rebarDir string) (*Manifest, error) {
	data, err := os.ReadFile(ManifestPath(rebarDir))
	if err != nil {
		return nil, fmt.Errorf("loading manifest: %w", err)
	}
	m, err := ParseManifest(filepath.Dir(rebarDir), data)
	if err != nil {
		return nil, fmt.Errorf("parsing manifest: %w", err)
	}
	return m, nil
}

// ErrConflictMarkers is returned for a manifest left with git conflict
// markers.
var ErrConflictMarkers = errors.New("the manifest has git conflict markers: resolve the merge with `rebar sync`, or take one side and re-sign (see `rebar verify`)")

// header is the first line of a schema 2.0 manifest.
type header struct {
	SchemaVersion string             `json:"schema_version"`
	RepoID        string             `json:"repo_id"`
	GeneratedAt   time.Time          `json:"generated_at"`
	GeneratedBy   string             `json:"generated_by"`
	Ratchets      map[string]Ratchet `json:"ratchets,omitempty"`
}

// line is one entry line of a schema 2.0 manifest. Field order is the order
// written: path first, so a diff reads.
type line struct {
	Path        string      `json:"path"`
	Category    string      `json:"category"`
	SHA256      string      `json:"sha256"`
	Role        string      `json:"role"`
	RoleHMAC    string      `json:"role_hmac"`
	AssertCount *int        `json:"assertion_count,omitempty"`
	Signatures  []Signature `json:"signatures,omitempty"`
}

// ParseManifest parses a manifest of the repo at repoRoot, in either schema.
// Entries of derived files (IsDerived) are dropped. A path listed twice, in
// one category or in two, and an entry whose category is not the one the
// path's location gives it (ClassifyPath), make the manifest unreadable: an
// entry moved to another category would be checked by that category's
// rules, not its own.
func ParseManifest(repoRoot string, data []byte) (*Manifest, error) {
	for _, l := range bytes.Split(data, []byte("\n")) {
		for _, mark := range []string{"<<<<<<<", "=======", ">>>>>>>", "|||||||"} {
			if bytes.HasPrefix(l, []byte(mark)) {
				return nil, ErrConflictMarkers
			}
		}
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	var first json.RawMessage
	if err := dec.Decode(&first); err != nil {
		return nil, err
	}
	var probe map[string]json.RawMessage
	if err := json.Unmarshal(first, &probe); err != nil {
		return nil, fmt.Errorf("first value is not an object: %w", err)
	}

	m := &Manifest{Checksums: map[string]map[string]FileEntry{}}
	if _, v1 := probe["checksums"]; v1 {
		if err := json.Unmarshal(first, m); err != nil {
			return nil, err
		}
		if dec.More() {
			return nil, errors.New("schema 1.0 manifest followed by more data")
		}
	} else {
		var h header
		if err := json.Unmarshal(first, &h); err != nil {
			return nil, err
		}
		if !strings.HasPrefix(h.SchemaVersion, "2.") {
			return nil, fmt.Errorf("unsupported schema_version %q (this rebar reads 1.0 and 2.x)", h.SchemaVersion)
		}
		m.SchemaVersion, m.RepoID, m.GeneratedAt, m.GeneratedBy, m.Ratchets = h.SchemaVersion, h.RepoID, h.GeneratedAt, h.GeneratedBy, h.Ratchets
		for {
			var l line
			err := dec.Decode(&l)
			if err == io.EOF {
				break
			}
			if err != nil {
				return nil, err
			}
			if l.Path == "" || l.Category == "" {
				return nil, fmt.Errorf("entry without path or category: %+v", l)
			}
			if m.Checksums[l.Category] == nil {
				m.Checksums[l.Category] = map[string]FileEntry{}
			}
			for _, files := range m.Checksums {
				if _, dup := files[l.Path]; dup {
					return nil, fmt.Errorf("two entries for %s", l.Path)
				}
			}
			m.Checksums[l.Category][l.Path] = FileEntry{
				SHA256: l.SHA256, Role: l.Role, RoleHMAC: l.RoleHMAC,
				AssertCount: l.AssertCount, Signatures: l.Signatures,
			}
		}
	}
	for _, c := range []string{CategoryEnforcement, CategoryContracts, CategoryTests} {
		if m.Checksums[c] == nil {
			m.Checksums[c] = map[string]FileEntry{}
		}
	}
	seen := map[string]string{}
	for cat, files := range m.Checksums {
		for p := range files {
			if IsDerived(repoRoot, p) {
				delete(files, p)
				continue
			}
			if other, dup := seen[p]; dup {
				return nil, fmt.Errorf("two entries for %s (categories %s and %s)", p, other, cat)
			}
			seen[p] = cat
		}
	}
	for cat, files := range m.Checksums {
		for p := range files {
			if want, ok := ClassifyPath(repoRoot, p); ok && want != cat {
				return nil, fmt.Errorf("the entry for %s is in category %q, but a file there is in %q", p, cat, want)
			}
		}
	}
	return m, nil
}

// Marshal renders the manifest in schema 2.0.
func (m *Manifest) Marshal() ([]byte, error) {
	var b bytes.Buffer
	h := header{SchemaVersion: SchemaVersion, RepoID: m.RepoID, GeneratedAt: m.GeneratedAt, GeneratedBy: m.GeneratedBy}
	if len(m.Ratchets) > 0 {
		h.Ratchets = map[string]Ratchet{}
		for name, r := range m.Ratchets {
			h.Ratchets[name] = Ratchet{Min: r.Min}
		}
	}
	if err := writeLine(&b, h); err != nil {
		return nil, err
	}
	var lines []line
	for cat, files := range m.Checksums {
		for p, e := range files {
			lines = append(lines, line{Path: p, Category: cat, SHA256: e.SHA256, Role: e.Role,
				RoleHMAC: e.RoleHMAC, AssertCount: e.AssertCount, Signatures: e.Signatures})
		}
	}
	sort.Slice(lines, func(i, j int) bool {
		if lines[i].Path != lines[j].Path {
			return lines[i].Path < lines[j].Path
		}
		return lines[i].Category < lines[j].Category
	})
	for _, l := range lines {
		b.WriteByte('\n')
		if err := writeLine(&b, l); err != nil {
			return nil, err
		}
	}
	return b.Bytes(), nil
}

// writeLine writes v as one line of JSON, without HTML escaping (paths with
// & < > stay readable).
func writeLine(b *bytes.Buffer, v any) error {
	enc := json.NewEncoder(b)
	enc.SetEscapeHTML(false)
	return enc.Encode(v) // Encode appends the newline
}

// Save writes the manifest atomically (write to temp, rename), in schema
// 2.0.
//
// Save does not restamp GeneratedAt: a per-save timestamp changes the same
// line on every branch, so every pair of PRs would conflict on it.
func (m *Manifest) Save(rebarDir string) error {
	return m.WriteFile(ManifestPath(rebarDir))
}

// WriteFile writes the manifest to path atomically, in the format Save uses.
func (m *Manifest) WriteFile(path string) error {
	data, err := m.Marshal()
	if err != nil {
		return fmt.Errorf("marshaling manifest: %w", err)
	}
	m.SchemaVersion = SchemaVersion
	for name, r := range m.Ratchets {
		r.Current = 0
		m.Ratchets[name] = r
	}

	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0644); err != nil {
		return fmt.Errorf("writing manifest: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("renaming manifest: %w", err)
	}
	return nil
}
