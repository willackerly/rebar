# Troubleshooting Guide

**Common issues and solutions for rebar adoption**

This guide covers the most frequent problems teams encounter when adopting rebar, with specific solutions and workarounds.

---

## 🚨 Setup & Getting Started

### "I'm overwhelmed by all the documentation"
**Symptoms:** Too many files, don't know where to start, analysis paralysis

**Solution:**
1. **Ignore everything except README.md and QUICKSTART.md**
2. Follow only the 5-minute solo setup
3. Write one simple contract and link it to code
4. Stop there until it feels natural
5. Then gradually explore [FEATURE-DEVELOPMENT.md](FEATURE-DEVELOPMENT.md)

**Remember:** You don't need to understand the whole system to get value from it.

### "Setup doesn't work for my mature project"
**Symptoms:** Templates don't fit, existing docs better than templates, wholesale replacement feels wrong

**Solution:**
- **Don't replace existing docs** — merge rebar's gaps in
- Focus on highest-value additions: contract headers, enforcement scripts, agent roles
- See [blindpipe case study](feedback/processed/blindpipe-adoption-2026-03-19.md) for selective adoption patterns
- Consider tier 1 (partial) adoption first

### "Scripts fail with permission errors"
**Symptoms:** `./scripts/ci-check.sh` or the pre-commit hook fails with "Permission denied"

**Solution:**
```bash
chmod +x scripts/*.sh
```

### "ci-check.sh not found in the project or a rebar install" / "pre-commit.sh not found … skipping"
**Symptoms:** `rebar check` fails with `rebar: ci-check.sh not found in the
project or a rebar install`, `rebar run <check>` with `no script "<check>" in
the project or a rebar install`, and `rebar check --pre-commit` prints
`pre-commit.sh not found … skipping` and exits 0.

**Cause:** the CLI found no rebar install to run the checks from. Since 3.1
the checks live in the install, not in the project, and the CLI looks in
`$REBAR_ROOT`, then beside its own binary, then `~/.rebar/current`. A `rebar`
binary built on its own (for example by a CI wrapper) has no `scripts/` beside
it.

**Solution:** install with `setup-rebar.sh`, or point `REBAR_ROOT` at a full
rebar tree of the same version. See
[SETUP.md § Run rebar in CI](SETUP.md#run-rebar-in-ci).

### "check-contract-refs.sh fails"
**Symptoms:** Script reports "CONTRACT: ref doesn't match any contract file"

**Common causes:**
- **Filename mismatch:** `CONTRACT:C1-BLOBSTORE.1.0` but file is `CONTRACT-C1-BLOBSTORE.1.1.md`
- **Version mismatch:** Contract updated but code references old version
- **Typo in header:** `CONTRAACT:` or `CONTRACT C1` (missing colon)

**Solution:**
```bash
# Find all contract references
grep -rn "CONTRACT:" src/

# Find all contract files
ls architecture/CONTRACT-*.md

# Make sure they match exactly
```

---

## 🤝 Agent Coordination

### "Agents aren't giving helpful answers"
**Symptoms:** Generic responses, agents claim not to know things they should know, responses don't match your codebase

**Solutions:**
1. **Update the Cold Start Quad:**
   - Make sure `QUICKCONTEXT.md` reflects current project state
   - Keep `TODO.md` current with active work
   - Verify `AGENTS.md` matches your actual workflow

2. **Reset agent sessions:**
   ```bash
   ask reset architect  # Clear stale context
   ask reset product    # Start fresh
   ```

3. **Check file structure:**
   ```bash
   ask who  # Should list: architect, englead, merger, product, steward, tester
   ```

### "Don't understand role agents vs subagent templates"
**Symptoms:** Confusion about when to use `ask architect` vs `claude --prompt agents/subagent-prompts/code-review.md`

**Solution:**
- **Questions & guidance** → Role agents (`ask architect "should I..."`)
- **Focused work tasks** → Subagent templates (`claude --prompt ...`)
- See [agents/README.md](agents/README.md) for the decision tree and the 6 core roles

### "Multi-agent coordination creates conflicts"
**Symptoms:** Merge conflicts, agents stepping on each other's work, lost changes

**Solutions:**
1. **Use worktree isolation** — each agent gets its own working copy
2. **Follow practices/worktree-collaboration.md** for coordination patterns
3. **See [OpenDocKit case study](feedback/processed/2026-03-18-opendockit-fidelity-session.md)** for 9-agent coordination patterns
4. **Consider [Human-based Digital Signer approach](feedback/processed/digital-signer-feedback.md)** — 18 agents, 0 conflicts

---

## 📋 Contracts & Documentation

### "Contract system seems too complex"
**Symptoms:** Don't understand behavioral contracts vs interfaces, versioning seems heavyweight

**Start simple approach:**
1. **Use [architecture/CONTRACT-TEMPLATE.md](architecture/CONTRACT-TEMPLATE.md)** — annotated template, all sections explained inline
2. **Start with obvious behaviors:** What happens on missing key? Empty input? Error cases?
3. **Don't worry about versioning initially** — use 1.0 for everything
4. **See [FEATURE-DEVELOPMENT.md](FEATURE-DEVELOPMENT.md)** auth example for concrete pattern

### "Numbers in docs drift from reality"
**Symptoms:** Docs say "126 tests" but you have 586, test counts wrong, metrics stale

**Solution:**
- Implement **ground truth enforcement** from [Human-based Digital Signer case](feedback/processed/digital-signer-feedback.md)
- Use `METRICS.template` file with computed values
- Declare how each METRICS key is computed (`metric.<key>.*` in `.rebarrc`) and verify with `rebar run check-ground-truth`
- Consider tier 2 or 3 for automated enforcement

### "Documentation freshness is hard to maintain"
**Symptoms:** Stale dates, outdated examples, docs lag behind code changes

**Solutions:**
1. **Use freshness enforcement:**
   ```bash
   rebar run check-freshness  # Catches stale dates
   ```

2. **Touch files when you modify them:**
   ```bash
   # Update freshness date in file header
   <!-- freshness: YYYY-MM-DD -->
   ```

3. **Consider agent-driven updates** — agents can update docs as they work

---

## ⚡ Quality & Testing

### "Quality enforcement too strict/too loose"
**Symptoms:** CI failing on minor issues OR quality problems slipping through

**Solution — Adjust your tier:**
```bash
# Edit .rebarrc
REBAR_TIER=1  # Partial: just contract refs + TODOs
REBAR_TIER=2  # Adopted: + headers, freshness, registry
REBAR_TIER=3  # Enforced: + ground truth, strict steward
```

**Guidance:**
- **Solo dev, new to rebar:** Start with tier 1
- **Small team, established workflow:** Use tier 2
- **Department, mission-critical:** Use tier 3
- See [scalability assessment](feedback/processed/scalability-assessment-2026-03-20.md) for progression

### "Testing cascade seems overwhelming"
**Symptoms:** T0-T5 feels like too many testing levels, unclear which tests to write

**Practical approach:**
1. **Start with T0-T1:** Unit tests + basic integration
2. **Add T2 for security-critical code:** Auth, crypto, input validation
3. **T3+ for production systems:** See [zero-tolerance testing](feedback/processed/zero-tolerance-testing-feedback.md)
4. **Follow [FEATURE-DEVELOPMENT.md](FEATURE-DEVELOPMENT.md)** example for progression

### "CI takes too long with all the checks"
**Symptoms:** Pre-commit hooks slow, CI pipeline times out, too many quality gates

**Solutions:**
1. **Tier down temporarily** during active development
2. **Run expensive checks nightly,** fast checks on PR
3. **Parallel execution** of independent checks
4. **See [practices/multi-agent-orchestration.md](practices/multi-agent-orchestration.md)** for parallelization

---

## 🔧 Technical Issues

### "ASK CLI not working"
**Symptoms:** `ask who` shows no agents, commands fail, can't find agents

**Solutions:**
1. **Check directory structure:**
   ```bash
   ls agents/        # Should have: architect/, englead/, etc.
   ask where architect  # Shows path resolution
   ```

2. **Verify agent files:**
   ```bash
   ls agents/architect/AGENT.md  # Should exist
   ```

3. **Check environment:**
   ```bash
   echo $ASK_AGENTS_DIR  # Should be ./agents or custom path
   ```

### "Cross-project queries not working"
**Symptoms:** `ask project:agent "question"` fails, multi-repo coordination broken

**Solutions:**
1. **Check ASK_SERVER setup:**
   ```bash
   echo $ASK_SERVER  # Should be host:port
   ```

2. **Register projects:**
   ```bash
   ask register myproject  # From project directory
   ask projects            # List all registered
   ```

3. **Test connectivity:**
   ```bash
   ask myproject:architect "test question"
   ```

### "Version compatibility issues"
**Symptoms:** Templates don't work, scripts fail, features missing

**Solutions:**
1. **Check rebar version:**
   ```bash
   rebar version       # the CLI (and the scripts it runs)
   cat .rebar-version  # what the project declares; must match its README badge
   ```

2. **Upgrade the project:** follow [UPGRADING.md](UPGRADING.md) (install the new
   version side by side, `rebar migrate`, verify). Background:
   [versioning-and-upgrade-path](feedback/processed/versioning-and-upgrade-path-2026-03-20.md)

---

## 🔐 Integrity Manifest (`.rebar/integrity.json`)

### "`rebar verify` reports MODIFIED and Missing files after a merge or rebase"
**Symptoms:** `rebar verify` lists protected files as `MODIFIED (hash
mismatch)` that you never touched, and `Missing (in manifest but not on
disk)` entries for contracts or tests that were renamed or deleted. Typical
after resolving an `integrity.json` conflict by taking one side, a squash
merge on the forge, or any commit made with plain `git commit`.

**Cause:** `rebar commit` updates the entries of the files it commits. Content
that reaches the branch another way keeps the old entry.

**Fix (rebar v4.0.2 or later):** `rebar verify` prints the commands; they are:

```bash
# 1. Review what changed, then re-sign the files whose new content is intended.
git log -p -- architecture/CONTRACT-FOO.1.2.md
rebar commit -m "chore(rebar): refresh integrity entries" \
  architecture/CONTRACT-FOO.1.2.md tests/test_foo.py

# 2. Drop the entries of files renamed, moved or superseded by an earlier
#    commit (neither on disk nor in HEAD, with a successor on disk).
rebar commit --prune-missing -m "chore(rebar): prune integrity entries of deleted files"

rebar verify --strict      # RESULT: Integrity verified ✓
```

Both run the pre-commit checks and the ratchets, change only
`.rebar/integrity.json` when the named files are unchanged, and list every
added, re-signed and pruned entry in the commit message (`Integrity-added:` /
`Integrity-refreshed:` / `Integrity-pruned:`). Verify offers the re-sign
command only for files whose working copy matches HEAD. A named file with
uncommitted edits is committed like any other change, so the edit shows in the
commit; one whose edit git does not stage (`assume-unchanged`,
`skip-worktree`) is refused. Don't hand-edit `integrity.json`, and don't use
`rebar init --force` for this: it generates a new salt and re-signs every
file.

**A contract or test deleted outright** (no other version of the contract,
no file with the same content on disk) is listed as `deleted by an earlier
commit; still counts toward the ratchet floors`, with the ratchet violation it
causes. `--prune-missing` refuses it. Restore the file, or, if the deletion
is intended, record it:

```bash
rebar commit --prune-missing --allow-floor-drop -m "test: retire test_foo"
# message gains: Ratchet-lowered: test_file_count 12 -> 11
```

### "ratchet violation: contract_count is 3, minimum is 4 — cannot decrease"
**Symptoms:** `rebar commit` fails on a ratchet although you added or renamed
a contract and deleted none.

**Cause:** before v4.0.2 the floor counted every manifest entry, including the
stale entries of files already renamed (see above). Each one raised the floor
above the number of contracts the repo has. From v4.0.2 a stale entry with a
successor on disk (the same contract ID, or identical content) doesn't count;
upgrade, then prune them as above.

Deleting a tracked contract or test file is still judged by the ratchet,
whether the deletion goes through `rebar commit` or arrives by plain git: the
only way past it is `--allow-floor-drop`, which names each lowered floor in
the commit message. [contract-supersession.md](practices/contract-supersession.md)
keeps old versions on disk, marked `SUPERSEDED BY:`, rather than deleting
them.

### "`.rebar/integrity.json` conflicts during a merge or rebase"
**Rebar v4.1 (schema 2.0):** only real overlaps conflict. Either both branches
changed the same protected file, or both added entries in the same gap. Abort
(`git merge --abort` / `git rebase --abort`) and let rebar settle it:

```bash
rebar sync main            # merge; or: rebar sync main --rebase
```

`rebar sync` keeps the entry whose hash matches each merged file. It re-signs
a file only when git merged two versions that each side had signed. It lists
anything else (an edit made without `rebar commit`, a content conflict) and
signs none of it. Review those files, then `rebar commit` them.

**v4.0.x manifest (schema 1.0), or without sync:** take either side
(`git checkout --theirs .rebar/integrity.json` or `--ours`), `git add` it and
continue. When you're done, run `rebar verify` and apply the fixes it prints
(above): re-sign MODIFIED files, and track files it lists as Untracked
(taking one side drops entries the other side added). Don't merge hashes by
hand. See [busy-repos.md](practices/busy-repos.md#what-merges-what-still-conflicts).

### "no integrity manifest found — run 'rebar init' first" / "parsing manifest: invalid character '{' after top-level value"
Don't run `rebar init`: the manifest exists, and v4.0.x `rebar init` re-signs
every protected file. A v4.0.x CLI is reading a schema 2.0 manifest (one JSON object per line).
Upgrade that machine or CI image to v4.1 (v4.1 writes schema 2.0, which v4.0.x cannot read: every clone and pinned CI image must upgrade together).

If a v4.0.x `rebar commit` already ran there, it did not fail: it replaced
the manifest with entries for only the files it staged, and v4.1 `rebar
verify --strict` lists every other protected file as Untracked. Restore the
manifest from before that commit (`git checkout <commit>~ --
.rebar/integrity.json`), then sign that commit's protected files with v4.1
`rebar commit -m "re-sign" <files>`.

---

## 🎯 Scaling & Adoption

### "Team members resist adoption"
**Symptoms:** "This is too complex", "We don't need this", "Our current docs work fine"

**Solutions:**
1. **Start with value demonstration:**
   - Show agent coordination benefits immediately
   - Use [QUICKSTART.md](QUICKSTART.md) 5-minute demo
   - Focus on "this prevents bugs" not "this is documentation"

2. **Gradual adoption:**
   - Begin with contract headers only
   - Add quality scripts once headers are natural
   - Introduce agents after team sees value

3. **Show real results:**
   - [Human-based Digital Signer](feedback/processed/digital-signer-feedback.md): 0 merge conflicts
   - [blindpipe](feedback/processed/blindpipe-adoption-2026-03-19.md): 10x context efficiency
   - [OpenDocKit](feedback/processed/2026-03-18-opendockit-fidelity-session.md): 100% work recovery

### "Scaling beyond small team"
**Symptoms:** Single-repo patterns don't work for multiple teams, cross-repo dependencies unclear

**Solutions:**
1. **Follow tier progression:**
   - [profiles/solo-dev.md](profiles/solo-dev.md) → [profiles/small-team.md](profiles/small-team.md) → [profiles/department.md](profiles/department.md)

2. **Implement cross-repo patterns:**
   - Contract namespacing: `CONTRACT:project/C1-BLOBSTORE.2.1`
   - Shared contract catalogs
   - Breaking change detection across repos

3. **Study enterprise patterns:**
   - [Scalability Assessment](feedback/processed/scalability-assessment-2026-03-20.md) for 1000-dev organization

---

## 📞 Getting Help

### Quick Self-Help
1. **Check [README.md](README.md)** for the navigation gateway
2. **Search [CASE-STUDIES.md](CASE-STUDIES.md)** for similar problems
3. **Ask your agents:** `ask steward "what issues exist?"` or `ask architect "review my setup"`

### Escalation Path
1. **File-specific issues:** Check template comments and examples
2. **Workflow questions:** Review [practices/](practices/) guides
3. **Complex coordination:** Study [feedback/](feedback/) case studies
4. **Agent behavior:** Try `ask reset <agent>` and update Cold Start Quad

**Remember:** Most issues are configuration, not fundamental problems. The patterns in this guide have been proven across 100+ agent launches in production systems.