package checks

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/willackerly/rebar/cli/internal/config"
	"github.com/willackerly/rebar/cli/internal/contracts"
	"github.com/willackerly/rebar/cli/internal/sourcescan"
)

// check-jtbd-presence: the latest version of every contract has non-empty
// "Why this exists", "Who needs this" and "Scenarios" sections, and when
// product/personas/, product/features/*.feature, or contract BDD references
// exist, verifies end-to-end Persona -> JTBD -> BDD .feature -> Contract ->
// Code traceability. Tier 2 warns, tier 3 blocks. Native port of
// scripts/check-jtbd-presence.sh.
func init() {
	register(&Check{Name: "check-jtbd-presence", Run: runJTBDPresence})
}

// jtbdSections are the required headings, in the order the script reports
// them missing.
var jtbdSections = []string{"Why this exists", "Who needs this", "Scenarios"}

var (
	bddFeatureRefRE    = regexp.MustCompile(`(?:product/features|features)/[A-Za-z0-9._/-]+\.feature`)
	personaRefRE       = regexp.MustCompile(`product/personas/[A-Za-z0-9._/-]+\.md`)
	featureContractRE  = regexp.MustCompile(`CONTRACT:([A-Za-z0-9][A-Za-z0-9_./:-]*)`)
	contractStatusRE   = regexp.MustCompile(`(?m)^\*{0,2}Status:\*{0,2}[[:space:]]*([A-Za-z-]+)`)
)

func runJTBDPresence(ctx *Context, args []string) int {
	w := ctx.Stdout
	if config.Getenv("SKIP_JTBD") == "1" {
		fmt.Fprintln(w, "SKIP: check-jtbd-presence (SKIP_JTBD=1)")
		return 0
	}
	if Skip(ctx, MinTier("check-jtbd-presence"), "check-jtbd-presence") {
		return 0
	}
	tier := CheckTier(ctx.Root, "check-jtbd-presence")
	dir := contracts.Dir(ctx.Root)
	contractPrefix := config.ContractPrefixFor(ctx.Root)
	archDir := ctx.Root + "/" + dir
	if info, err := os.Stat(archDir); err != nil || !info.IsDir() {
		fmt.Fprintf(w, "SKIP: no %s/ directory found.\n", dir)
		return 0
	}

	latest := latestContracts(archDir, contractPrefix)
	if latest == nil {
		fmt.Fprintf(w, "OK: no contracts found in %s/ — nothing to check.\n", dir)
		return 0
	}

	checked, superseded, failed := 0, 0, 0
	traceIssues := 0
	contractIDs := map[string]bool{}
	contractBodies := map[string]string{}
	citedFeatures := map[string]bool{}
	citedPersonas := map[string]bool{}

	for _, name := range latest {
		file := archDir + "/" + name
		if !isRegular(file) {
			continue
		}
		data, _ := os.ReadFile(file)
		if bytes.Contains(data, []byte("SUPERSEDED BY:")) {
			superseded++
			continue
		}
		checked++
		id, _, _ := contracts.ParseNameWithPrefix(name, contractPrefix)
		contractIDs[id] = true
		body := stripCommentsAndFences(string(data))
		contractBodies[name] = body

		missing := ""
		for _, s := range jtbdSections {
			if !sectionPresent(data, "## "+s) {
				missing += " '" + s + "'"
			}
		}
		if missing != "" {
			fmt.Fprintf(w, "MISSING: %s/%s —%s\n", dir, name, missing)
			failed++
		}

		// Verify any referenced BDD .feature or Persona files actually exist.
		var linkedFeatures []string
		for _, ref := range uniqueMatches(bddFeatureRefRE, body) {
			if strings.Contains(ref, "<") || strings.Contains(ref, "{") {
				continue
			}
			citedFeatures[ref] = true
			citedFeatures[filepath.Base(ref)] = true
			linkedFeatures = append(linkedFeatures, ref)
			if !isRegular(filepath.Join(ctx.Root, filepath.FromSlash(ref))) {
				fmt.Fprintf(w, "BROKEN-BDD-REF: %s/%s — missing referenced feature %s\n", dir, name, ref)
				traceIssues++
			}
		}
		for _, ref := range uniqueMatches(personaRefRE, body) {
			if strings.Contains(ref, "<") || strings.Contains(ref, "{") {
				continue
			}
			citedPersonas[ref] = true
			citedPersonas[filepath.Base(ref)] = true
			if !isRegular(filepath.Join(ctx.Root, filepath.FromSlash(ref))) {
				fmt.Fprintf(w, "BROKEN-PERSONA-REF: %s/%s — missing referenced persona %s\n", dir, name, ref)
				traceIssues++
			}
		}

		// If this contract links a BDD feature and declares active/verified,
		// verify at least one source or test file references CONTRACT:<id>.
		if len(linkedFeatures) > 0 {
			if st := declaredContractStatus(data); st == "active" || st == "verified" {
				if !contractHasCodeRef(ctx.Root, id, dir) {
					fmt.Fprintf(w, "UNIMPLEMENTED-BDD-CONTRACT: %s/%s — links %s and declares Status: %s, but 0 code/test files reference %s%s\n",
						dir, name, linkedFeatures[0], st, contracts.Marker, id)
					traceIssues++
				}
			}
		}
	}

	// Also recognize feature links listed in TRACEABILITY.md / JTBD.md indexes.
	for _, relIdx := range []string{"TRACEABILITY.md", "product/TRACEABILITY.md", "docs/TRACEABILITY.md", "JTBD.md", "product/JTBD.md"} {
		if idxData, err := os.ReadFile(filepath.Join(ctx.Root, filepath.FromSlash(relIdx))); err == nil {
			idxBody := stripCommentsAndFences(string(idxData))
			for _, ref := range uniqueMatches(bddFeatureRefRE, idxBody) {
				citedFeatures[ref] = true
				citedFeatures[filepath.Base(ref)] = true
			}
			for _, ref := range uniqueMatches(personaRefRE, idxBody) {
				citedPersonas[ref] = true
				citedPersonas[filepath.Base(ref)] = true
			}
		}
	}

	// Reverse traceability: product/features/*.feature (or features/*.feature) -> Contract.
	featureFiles := findMatchingRelFiles(ctx.Root, []string{"product/features", "features"}, ".feature")
	var allFeatureBodies strings.Builder
	for _, rel := range featureFiles {
		data, err := os.ReadFile(filepath.Join(ctx.Root, filepath.FromSlash(rel)))
		if err != nil {
			continue
		}
		text := string(data)
		allFeatureBodies.WriteString(text)
		allFeatureBodies.WriteByte('\n')

		// Track personas cited by .feature files too.
		for _, ref := range uniqueMatches(personaRefRE, text) {
			citedPersonas[ref] = true
			citedPersonas[filepath.Base(ref)] = true
		}

		linked := citedFeatures[rel] || citedFeatures[filepath.Base(rel)]
		for _, m := range featureContractRE.FindAllStringSubmatch(text, -1) {
			rawID := stripContractNamespace(m[1])
			cid := trimContractVersion(rawID)
			if contractIDs[cid] || contractIDs[rawID] || contractIDs[m[1]] {
				linked = true
			} else {
				fmt.Fprintf(w, "BROKEN-FEATURE-CONTRACT: %s — references missing contract %s\n", rel, m[1])
				traceIssues++
			}
		}
		if !linked {
			fmt.Fprintf(w, "WARN: UNLINKED-FEATURE: %s — no contract or TRACEABILITY/JTBD index links this BDD feature (cite it in a contract's **Source:** or tag # %s<ID>)\n", rel, contracts.Marker)
		}
	}

	// Persona -> BDD / Contract tie-through when product/personas/ exists.
	personaFiles := findMatchingRelFiles(ctx.Root, []string{"product/personas"}, ".md")
	if len(personaFiles) > 0 {
		var combined strings.Builder
		combined.WriteString(allFeatureBodies.String())
		for _, b := range contractBodies {
			combined.WriteString(b)
			combined.WriteByte('\n')
		}
		corpusLower := strings.ToLower(combined.String())
		for _, rel := range personaFiles {
			base := filepath.Base(rel)
			upper := strings.ToUpper(base)
			if upper == "README.MD" || strings.HasPrefix(upper, "TEMPLATE") {
				continue
			}
			stem := strings.TrimSuffix(base, ".md")
			stemRE := regexp.MustCompile(`(?i)\b` + regexp.QuoteMeta(stem) + `\b`)
			if citedPersonas[rel] || citedPersonas[base] ||
				strings.Contains(corpusLower, strings.ToLower(rel)) ||
				stemRE.MatchString(corpusLower) {
				continue
			}
			fmt.Fprintf(w, "UNLINKED-PERSONA: %s — persona not referenced by any BDD feature or contract\n", rel)
			traceIssues++
		}
	}

	fmt.Fprintln(w)
	fmt.Fprintf(w, "Checked %d latest-version contract(s), %d superseded skipped, %d with missing JTBD sections.\n", checked, superseded, failed)
	if traceIssues > 0 {
		fmt.Fprintf(w, "Traceability (Persona -> JTBD -> BDD .feature -> Contract -> Code): %d broken or unlinked reference(s).\n", traceIssues)
	}
	if failed > 0 || traceIssues > 0 {
		fmt.Fprintln(w)
		if failed > 0 {
			fmt.Fprintln(w, "Every contract needs non-empty 'Why this exists', 'Who needs this', and")
			fmt.Fprintln(w, "'Scenarios' sections. An interface description is not a Job To Be Done —")
			fmt.Fprintf(w, "see %s/CONTRACT-TEMPLATE.md for the required framing.\n", dir)
		}
		if traceIssues > 0 {
			fmt.Fprintln(w, "Fix broken Persona/BDD/Contract traceability links so product intent ties cleanly through to code.")
		}
		if n, ok := TestInt(tier); ok && n >= 3 {
			return 1
		}
		fmt.Fprintln(w)
		fmt.Fprintf(w, "WARN: advisory at Tier %s; blocking at Tier 3.\n", tier)
		return 0
	}
	fmt.Fprintln(w, "OK: all checked contracts carry the JTBD sections.")
	return 0
}

func stripCommentsAndFences(s string) string {
	var out strings.Builder
	inFence, inComment := false, false
	for _, line := range strings.Split(s, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		if inComment {
			if !commentEndRE.MatchString(line) {
				continue
			}
			line = commentEndRE.ReplaceAllString(line, "")
			inComment = false
		}
		line = commentRE.ReplaceAllString(line, "")
		if strings.Contains(line, "<!--") {
			line = commentOpen.ReplaceAllString(line, "")
			inComment = true
		}
		out.WriteString(line)
		out.WriteByte('\n')
	}
	return out.String()
}

func uniqueMatches(re *regexp.Regexp, s string) []string {
	seen := map[string]bool{}
	var out []string
	for _, m := range re.FindAllString(s, -1) {
		if !seen[m] {
			seen[m] = true
			out = append(out, m)
		}
	}
	return out
}

func findMatchingRelFiles(root string, dirs []string, suffix string) []string {
	var out []string
	for _, d := range dirs {
		base := filepath.Join(root, filepath.FromSlash(d))
		info, err := os.Stat(base)
		if err != nil || !info.IsDir() {
			continue
		}
		_ = filepath.WalkDir(base, func(p string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() {
				return nil
			}
			if strings.HasSuffix(entry.Name(), suffix) {
				if rel, err := filepath.Rel(root, p); err == nil {
					out = append(out, filepath.ToSlash(rel))
				}
			}
			return nil
		})
	}
	slices.Sort(out)
	return out
}

// stripContractNamespace removes optional leading "<repo>/" or "<namespace>:"
// qualifiers from a CONTRACT: reference (e.g. "myrepo/SYNC.1.0" -> "SYNC.1.0").
func stripContractNamespace(raw string) string {
	s := raw
	if i := strings.LastIndexAny(s, "/:"); i >= 0 {
		s = s[i+1:]
	}
	return s
}

func trimContractVersion(id string) string {
	// Strip trailing .MAJOR.MINOR (e.g. BLOBSTORE.1.0 -> BLOBSTORE).
	parts := strings.Split(id, ".")
	if len(parts) >= 3 {
		last := parts[len(parts)-1]
		prev := parts[len(parts)-2]
		if _, e1 := TestInt(last); e1 {
			if _, e2 := TestInt(prev); e2 {
				return strings.Join(parts[:len(parts)-2], ".")
			}
		}
	}
	return id
}

func declaredContractStatus(data []byte) string {
	m := contractStatusRE.FindSubmatch(data)
	if m == nil {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(string(m[1])))
}

func contractHasCodeRef(root, id, archDir string) bool {
	excludeDirs := sourcescan.ScopeFor(root).ExcludeDirs
	files := sourcescan.Filter{Include: registrySourceGlobs, ExcludeDirs: excludeDirs}.Files(root, []string{"."})
	skipPrefix := "./" + contracts.NormDir(archDir) + "/"
	// Match both bare CONTRACT:<id> and namespaced CONTRACT:<repo>/<id> or CONTRACT:<ns>:<id>.
	refRE := regexp.MustCompile(regexp.QuoteMeta(contracts.Marker) + `(?:[A-Za-z0-9_./-]+[:/])?` + regexp.QuoteMeta(id) + `\b`)
	for _, f := range files {
		if strings.HasPrefix(f.Display, skipPrefix) {
			continue
		}
		data, err := os.ReadFile(f.Path)
		if err != nil {
			continue
		}
		if refRE.Match(data) {
			return true
		}
	}
	return false
}

// latestContracts returns the file name of the latest version of each
// contract in dir, sorted (nil when there are no contracts): templates,
// registry files, the gap tracker and companions aside, the file whose
// (major, minor) is highest per ID. Ties, as in the script's sort, go to
// the file whose index line (ID, major, minor and name, tab-separated)
// sorts last.
func latestContracts(dir, prefix string) []string {
	type entry struct{ id, major, minor, name string }
	var entries []entry
	for _, name := range contracts.ListWithPrefix(dir, prefix) {
		if !isRegular(dir+"/"+name) || contracts.IsCompanion(name) ||
			contracts.IsIndexWithPrefix(name, prefix) || strings.HasPrefix(name, "CONTRACT-REGISTRY") ||
			(prefix != "" && strings.HasPrefix(name, prefix+"REGISTRY")) {
			continue
		}
		id, major, minor := contracts.ParseNameWithPrefix(name, prefix)
		entries = append(entries, entry{id, major, minor, name})
	}
	if len(entries) == 0 {
		return nil
	}
	latest := map[string]entry{}
	for _, e := range entries {
		cur, ok := latest[e.id]
		if !ok {
			latest[e.id] = e
			continue
		}
		c := compareNumeric(e.major, cur.major)
		if c == 0 {
			c = compareNumeric(e.minor, cur.minor)
		}
		if c == 0 {
			c = strings.Compare(e.id+"\t"+e.major+"\t"+e.minor+"\t"+e.name, cur.id+"\t"+cur.major+"\t"+cur.minor+"\t"+cur.name)
		}
		if c > 0 {
			latest[e.id] = e
		}
	}
	names := make([]string, 0, len(latest))
	for _, e := range latest {
		names = append(names, e.name)
	}
	slices.Sort(names)
	return names
}

// compareNumeric compares two digit strings by value, as sort -n does.
func compareNumeric(a, b string) int {
	a, b = strings.TrimLeft(a, "0"), strings.TrimLeft(b, "0")
	if len(a) != len(b) {
		return len(a) - len(b)
	}
	return strings.Compare(a, b)
}

var (
	headingRE    = regexp.MustCompile(`^##?[[:space:]]`)
	commentEndRE = regexp.MustCompile(`^.*-->`)
	commentRE    = regexp.MustCompile(`<!--.*-->`)
	commentOpen  = regexp.MustCompile(`<!--.*$`)
	spaceRE      = regexp.MustCompile(`[[:space:]]`)
)

// sectionPresent reports whether data has a line starting with heading
// whose section (up to the next "# " or "## " heading) holds something
// other than whitespace and HTML comments. Subsections count as content.
// Mirrors the script's section_present awk program, which only reads the
// first such heading's section.
func sectionPresent(data []byte, heading string) bool {
	text := string(data)
	if text == "" {
		return false
	}
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	in, inComment := false, false
	for _, line := range lines {
		if !in {
			in = strings.HasPrefix(line, heading)
			continue
		}
		if headingRE.MatchString(line) {
			break
		}
		if inComment {
			if !commentEndRE.MatchString(line) {
				continue
			}
			line = commentEndRE.ReplaceAllString(line, "")
			inComment = false
		}
		line = commentRE.ReplaceAllString(line, "")
		if strings.Contains(line, "<!--") {
			line = commentOpen.ReplaceAllString(line, "")
			inComment = true
		}
		if spaceRE.ReplaceAllString(line, "") != "" {
			return true
		}
	}
	return false
}
