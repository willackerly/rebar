package integrity

import (
	"os"
	"path/filepath"
	"sort"
)

// Manifest resolution for `rebar sync`: after git has merged (or, in a
// rebase, cherry-picked) a commit into the working tree, decide each
// protected file's entry from the merged content on disk and the manifests
// of the base, ours and theirs.
//
// For a protected file P with merged content M on disk:
//
//  1. Matched: some side's entry for P has sha256 = hash(M). That entry is
//     kept as is (ours first, then theirs, then the base). Nothing is signed.
//  2. Re-sign: no entry matches, and M is git's clean merge of two signed
//     versions: P exists on both sides, each side's entry matches that side's
//     committed content, and git merged P without a conflict. M is made only
//     of changes signed on one side or the other, so `rebar sync` re-signs it
//     through the commit path, and names it.
//  3. Needs a human: anything else whose entry does not match M. Typically a
//     side changed P without signing it (its entry does not match its
//     content), P has a content conflict, or theirs adds a protected file with
//     no entry. Nothing is signed; sync reports P and stops before
//     committing, and `rebar verify --strict` keeps failing on P until a
//     person reviews and signs it.
//
// A file the merge deleted loses its entry when the deleting side's manifest
// dropped it too (a deletion made through rebar commit); otherwise the entry
// stays and P needs a human. A protected file on disk with no entry anywhere
// that ours already had is left to `rebar verify` (Untracked), not reported.
//
// Sync requires a clean work tree, so no edit of the person running it can
// be in M: every byte of M comes from a commit.

// SyncSide is one side of a merge: its manifest (nil if it has none) and the
// committed content hash of a path (ok=false when the path is absent).
type SyncSide struct {
	Manifest *Manifest
	FileSHA  func(path string) (sha string, ok bool)
}

// Problem is a protected file sync will not sign.
type Problem struct {
	Path   string
	Reason string
}

// SyncResolution is the outcome of ResolveSync.
type SyncResolution struct {
	Manifest *Manifest
	Resign   []string  // class 2, sorted
	Human    []Problem // class 3, sorted by path
}

func (s SyncSide) entry(p string) (FileEntry, string, bool) {
	if s.Manifest == nil {
		return FileEntry{}, "", false
	}
	for cat, files := range s.Manifest.Checksums {
		if e, ok := files[p]; ok {
			return e, cat, true
		}
	}
	return FileEntry{}, "", false
}

// signed reports whether the side's entry for p matches its committed
// content.
func (s SyncSide) signed(p string) bool {
	e, _, ok := s.entry(p)
	if !ok {
		return false
	}
	sha, present := s.FileSHA(p)
	return present && sha == e.SHA256
}

// ResolveSync resolves the manifest for the merged tree at repoRoot.
// conflicted holds the paths git left with content conflicts.
func ResolveSync(repoRoot string, base, ours, theirs SyncSide, conflicted map[string]bool) (*SyncResolution, error) {
	out := &Manifest{Checksums: map[string]map[string]FileEntry{
		CategoryEnforcement: {}, CategoryContracts: {}, CategoryTests: {},
	}}
	hdr := ours.Manifest
	if hdr == nil {
		hdr = theirs.Manifest
	}
	if hdr != nil {
		out.SchemaVersion, out.RepoID, out.GeneratedAt, out.GeneratedBy = hdr.SchemaVersion, hdr.RepoID, hdr.GeneratedAt, hdr.GeneratedBy
	}
	for _, s := range []SyncSide{ours, theirs} {
		if s.Manifest == nil {
			continue
		}
		for name, r := range s.Manifest.Ratchets {
			if out.Ratchets == nil {
				out.Ratchets = map[string]Ratchet{}
			}
			if cur, ok := out.Ratchets[name]; !ok || r.Min > cur.Min {
				out.Ratchets[name] = Ratchet{Min: r.Min}
			}
		}
	}

	onDisk, err := ScanProtectedFiles(repoRoot)
	if err != nil {
		return nil, err
	}
	scanCat := map[string]string{}
	for cat, paths := range onDisk {
		for _, p := range paths {
			scanCat[filepath.ToSlash(p)] = cat
		}
	}
	paths := map[string]bool{}
	for p := range scanCat {
		paths[p] = true
	}
	for _, s := range []SyncSide{base, ours, theirs} {
		if s.Manifest == nil {
			continue
		}
		for _, files := range s.Manifest.Checksums {
			for p := range files {
				paths[p] = true
			}
		}
	}

	res := &SyncResolution{Manifest: out}
	put := func(cat, p string, e FileEntry) {
		if out.Checksums[cat] == nil {
			out.Checksums[cat] = map[string]FileEntry{}
		}
		out.Checksums[cat][p] = e
	}
	human := func(p, reason string) { res.Human = append(res.Human, Problem{p, reason}) }

	for p := range paths {
		eA, catA, inManA := ours.entry(p)
		eB, catB, inManB := theirs.entry(p)
		eO, catO, inManO := base.entry(p)
		_, inA := ours.FileSHA(p)
		_, inB := theirs.FileSHA(p)

		full := filepath.Join(repoRoot, filepath.FromSlash(p))
		if _, err := os.Lstat(full); err != nil {
			// Deleted by the merge.
			switch {
			case !inManA && !inManB:
			case !inA && !inManA && inManB:
				// ours deleted it through rebar commit: drop
			case !inB && !inManB && inManA:
				// theirs deleted it through rebar commit: drop
			case !inA && !inB:
				// gone on both sides; keep whichever entry remains for
				// verify's stale/ratchet handling
				if inManA {
					put(catA, p, eA)
				} else {
					put(catB, p, eB)
				}
			default:
				if inManA {
					put(catA, p, eA)
				} else {
					put(catB, p, eB)
				}
				human(p, "deleted by the merge, but the deleting side's manifest still lists it (a deletion made without rebar commit)")
			}
			continue
		}
		if conflicted[p] {
			if inManA {
				put(catA, p, eA)
			} else if inManB {
				put(catB, p, eB)
			}
			human(p, "content conflict: resolve it, review, then sign it with rebar commit")
			continue
		}
		m, err := HashFile(full)
		if err != nil {
			return nil, err
		}
		switch {
		case inManA && eA.SHA256 == m:
			put(catA, p, eA)
			continue
		case inManB && eB.SHA256 == m:
			put(catB, p, eB)
			continue
		case inManO && eO.SHA256 == m:
			put(catO, p, eO)
			continue
		}

		// No entry matches the merged content.
		cat := scanCat[p]
		if cat == "" {
			cat = firstNonEmpty(catA, catB, catO)
		}
		if inManA {
			put(catA, p, eA) // provisional: replaced by the re-sign, or left to fail verify
		} else if inManB {
			put(catB, p, eB)
		}
		switch {
		case !inManA && !inManB && !inManO:
			if inA {
				continue // untracked already on our side: verify reports it
			}
			human(p, "new protected file with no entry on either side (added without rebar commit)")
		case inA && inB && ours.signed(p) && theirs.signed(p):
			res.Resign = append(res.Resign, p)
			if !inManA && !inManB {
				put(cat, p, eO)
			}
		case inB && !theirs.signed(p):
			human(p, "theirs changed it without signing it (its entry does not match its content)")
		case inA && !ours.signed(p):
			human(p, "ours has a change that was never signed (its entry does not match HEAD); see rebar verify")
		default:
			human(p, "the merged content matches no signed version")
		}
	}
	sort.Strings(res.Resign)
	sort.Slice(res.Human, func(i, j int) bool { return res.Human[i].Path < res.Human[j].Path })
	return res, nil
}

func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}
