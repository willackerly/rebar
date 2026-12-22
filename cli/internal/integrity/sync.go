package integrity

import (
	"sort"
)

// Manifest resolution for `rebar sync`: after git has merged (or, in a
// rebase, cherry-picked) a commit into the index and work tree, decide each
// protected file's entry from the merged tree and the manifests of the base,
// ours and theirs.
//
// Which files take part is decided from git, not the disk: the protected
// paths (ClassifyPath) of the merged index, plus every path any side's
// manifest lists. A file only present in the work tree (never added) is left
// to `rebar verify`. The merged content of a path is hashed from its merged
// index blob in checkout form (line endings, smudge filters; git cat-file
// --filters), the form `rebar commit` hashes from the work tree; each side's
// content is hashed the same way.
//
// For a protected file P with merged content M:
//
//  1. Matched: some side's entry for P has sha256 = hash(M). That entry is
//     kept as is (ours first, then theirs, then the base). Nothing is signed.
//  2. Re-sign: no entry matches, and M is git's clean merge of two signed
//     versions: P exists on both sides, each side's entry matches that side's
//     committed content, and git merged P without a conflict. M is made only
//     of changes signed on one side or the other, so `rebar sync` re-signs it
//     through the commit path, names it, and lists it in an
//     Integrity-resigned: trailer.
//  3. Needs a human: anything else whose entry does not match M, including a
//     file no side has an entry for that the merge changed (an untracked
//     protected file edited with plain git on a branch). Nothing is signed;
//     sync reports P and stops before committing, and `rebar verify --strict`
//     keeps failing on P until a person reviews and signs it.
//
// A file the merge deleted loses its entry when the deleting side's manifest
// dropped it too (a deletion made through rebar commit); otherwise the entry
// stays and P needs a human. A protected file no side has an entry for, and
// that the merge leaves as ours had it, is left to `rebar verify`
// (Untracked).
//
// Sync requires a clean work tree, so every byte of M comes from a commit.

// SyncSide is one side of a merge: its manifest (nil if it has none), the
// blob of each path in its tree, and a function hashing a blob of a path in
// checkout form.
type SyncSide struct {
	Manifest *Manifest
	Blobs    map[string]string // path → blob id
	// Hash returns the sha256 of the blob of path in checkout form.
	Hash func(path, blob string) (string, bool)
	// Assumed marks paths whose current content this side is taken to have
	// signed: `rebar sync --rebase` re-signs a file merged from two signed
	// versions only once, after the replay, so a later replayed commit sees
	// the provisional content as signed (path → its sha256).
	Assumed map[string]string
	// Label names the side in messages ("theirs (main)", "your commit
	// 1a2b3c4"); empty means "ours" or "theirs".
	Label string
}

func (s SyncSide) label(def string) string {
	if s.Label != "" {
		return s.Label
	}
	return def
}

// Problem is a protected file sync will not sign.
type Problem struct {
	Path   string
	Reason string
}

// SyncResolution is the outcome of ResolveSync.
type SyncResolution struct {
	Manifest *Manifest
	Resign   []string          // class 2, sorted
	ResignTo map[string]string // class 2: path → sha256 of the merged content
	Human    []Problem         // class 3, sorted by path
	// Allowed are the protected paths the commit that follows may sign or
	// keep, those matched (class 1) and those re-signed (class 2), each
	// with the sha256 of the content approved (path → sha256).
	Allowed map[string]string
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
// content (or the side is assumed to have signed it).
func (s SyncSide) signed(p string) bool {
	blob, present := s.Blobs[p]
	if !present {
		return false
	}
	sha, ok := s.Hash(p, blob)
	if !ok {
		return false
	}
	if want, assumed := s.Assumed[p]; assumed && want == sha {
		return true
	}
	e, _, ok := s.entry(p)
	return ok && sha == e.SHA256
}

// ResolveSync resolves the manifest for the merge in repoRoot. merged maps
// the paths of the merged index (stage 0) to their blob; conflicted holds
// the paths git left unmerged.
//
// hashMerged hashes a merged path's blob in checkout form; nil means
// ours.Hash. (rebar sync hashes the work-tree file where git wrote the
// merged blob, and the blob itself where the work tree may hide an edit.)
func ResolveSync(repoRoot string, base, ours, theirs SyncSide, merged map[string]string, conflicted map[string]bool, hashMerged func(path, blob string) (string, bool)) (*SyncResolution, error) {
	if hashMerged == nil {
		hashMerged = ours.Hash
	}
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

	paths := map[string]bool{}
	classified := map[string]string{}
	for _, set := range []map[string]string{merged, ours.Blobs, theirs.Blobs} {
		for p := range set {
			if cat, ok := ClassifyPath(repoRoot, p); ok {
				classified[p] = cat
				if _, inMerged := merged[p]; inMerged || conflicted[p] {
					paths[p] = true
				}
			}
		}
	}
	for p := range conflicted {
		if cat, ok := ClassifyPath(repoRoot, p); ok {
			classified[p] = cat
			paths[p] = true
		}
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

	res := &SyncResolution{Manifest: out, ResignTo: map[string]string{}, Allowed: map[string]string{}}
	put := func(cat, p string, e FileEntry) {
		if out.Checksums[cat] == nil {
			out.Checksums[cat] = map[string]FileEntry{}
		}
		out.Checksums[cat][p] = e
	}
	human := func(p, reason string) { res.Human = append(res.Human, Problem{p, reason}) }
	provisional := func(p string, eA FileEntry, catA string, inManA bool, eB FileEntry, catB string, inManB bool) {
		if inManA {
			put(catA, p, eA)
		} else if inManB {
			put(catB, p, eB)
		}
	}

	for p := range paths {
		eA, catA, inManA := ours.entry(p)
		eB, catB, inManB := theirs.entry(p)
		eO, catO, inManO := base.entry(p)
		blobA, inA := ours.Blobs[p]
		_, inB := theirs.Blobs[p]

		if conflicted[p] {
			provisional(p, eA, catA, inManA, eB, catB, inManB)
			human(p, "content conflict: resolve it, review, then sign it with rebar commit")
			continue
		}
		blobM, inM := merged[p]
		if !inM {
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
				provisional(p, eA, catA, inManA, eB, catB, inManB)
			default:
				provisional(p, eA, catA, inManA, eB, catB, inManB)
				human(p, "deleted by the merge, but the deleting side's manifest still lists it (a deletion made without rebar commit)")
			}
			continue
		}
		// The merged content, in checkout form, from the merged index (not
		// the work tree: an edit hidden by assume-unchanged must not count).
		m, ok := hashMerged(p, blobM)
		if !ok {
			human(p, "its merged content could not be read from git")
			continue
		}
		// A kept entry goes in the category the merged tree's config gives
		// the path (a side may have filed it under its own config).
		in := func(cat string) string {
			if c := classified[p]; c != "" {
				return c
			}
			return cat
		}
		switch {
		case inManA && eA.SHA256 == m:
			put(in(catA), p, eA)
			res.Allowed[p] = m
			continue
		case inManB && eB.SHA256 == m:
			put(in(catB), p, eB)
			res.Allowed[p] = m
			continue
		case inManO && eO.SHA256 == m:
			put(in(catO), p, eO)
			res.Allowed[p] = m
			continue
		}

		// No entry matches the merged content.
		provisional(p, eA, catA, inManA, eB, catB, inManB)
		cat := classified[p]
		if cat == "" {
			cat = firstNonEmpty(catA, catB, catO)
		}
		switch {
		case !inManA && !inManB && !inManO:
			if inA && blobM == blobA {
				continue // untracked on our side and unchanged by the merge: verify reports it
			}
			human(p, "protected file with no entry on any side, changed by the merge (never signed)")
		case inA && inB && (base.Blobs[p] != blobA || base.Blobs[p] != theirs.Blobs[p]) && ours.signed(p) && theirs.signed(p):
			// (a side must have changed P: if neither did, M is the base's
			// content and a mismatch is not something this merge made)
			res.Resign = append(res.Resign, p)
			res.ResignTo[p] = m
			res.Allowed[p] = m
			if !inManA && !inManB {
				put(cat, p, eO)
			}
		case inB && !theirs.signed(p):
			human(p, theirs.label("theirs")+" changed it without signing it (its entry does not match its content)")
		case inA && !ours.signed(p):
			human(p, ours.label("ours")+" has a change that was never signed (its entry does not match its content); see rebar verify")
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
