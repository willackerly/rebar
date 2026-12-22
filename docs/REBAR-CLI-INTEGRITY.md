# REBAR CLI & Integrity System

## Status: Implemented (Phases 1-5)

Design for the `rebar` CLI — a unified command surface that subsumes `ask`,
enforces structural invariants, and provides hash-based integrity verification
with optional digital signature authentication.

---

## Motivation

REBAR's enforcement today is advisory. Agents are *told* to follow rules via
prompt instructions and behavioral contracts. The enforcement scripts
(`steward.sh`, `ci-check.sh`, pre-commit hooks) run in the same environment
agents can modify. The result:

- Agents can `--no-verify` past pre-commit hooks
- Agents can weaken tests to make them pass
- Agents can modify contracts to match broken implementations
- Agents can edit the enforcement scripts themselves

None of these are malicious — they're mistakes of convenience. The agent takes
the path of least resistance to "task complete." The `rebar` CLI makes the
path of least resistance go through enforced checkpoints.

### Threat Model

We defend against **accidental bypass**, not sophisticated adversaries:

- An agent that modifies tests to make them pass (lazy, not malicious)
- An agent that edits a contract to match broken code (shortcut)
- An agent that skips enforcement (convenience)
- A human who forgets to run checks before pushing

We do NOT defend against an agent that reverse-engineers salts from disk,
exfiltrates signing keys, or deliberately subverts the CLI binary itself.
Those are supply-chain security problems, not methodology problems.

---

## 1. CLI Surface

`rebar` becomes the single entry point. `ask` becomes a subcommand.

### Command Map

```
rebar init                          # Bootstrap a REBAR repo (.rebar/, agents/, scripts/)
rebar status                        # Repo health at a glance
rebar verify                        # Hash integrity check (the core primitive)
rebar check                         # Run steward + CI checks
rebar commit [files]                # Enforced commit — no --no-verify, integrity updated
rebar push                          # Pre-push checks, then push
rebar diff                          # Show what changed since last verified state
rebar sync <branch> [--rebase]      # Merge/rebase, settle the manifest, re-sign only what both sides signed
rebar migrate-manifest              # One-time move to schema 2.0 + uncommitted registry

rebar ask <agent> "<question>"      # Query an agent (read-only)
rebar ask -w <agent> "<question>"   # Query with write access
rebar ask who                       # List agents
rebar ask status <agent>            # Agent health
rebar ask serve [--port N]          # Enterprise multi-repo server

rebar agent start <task>            # Launch agent in sealed worktree
rebar agent finish                  # Audit + collect agent work
rebar agent list                    # Show active agent worktrees

rebar contract create <id>          # Create new contract (hashed + signed)
rebar contract edit <id>            # Edit existing contract (re-hashed + re-signed)
rebar contract verify               # Check implementations match contracts

rebar key init                      # Generate signing keypair for this identity
rebar key list                      # List known public keys / trusted identities
rebar key trust <pubkey-file>       # Add a public key to the trust store
rebar key revoke <key-id>           # Revoke a trusted key
```

### Backwards Compatibility

`ask` continues to work as a standalone command via alias:
```bash
alias ask='rebar ask'
```

The `bin/rebar-install` script (`bin/install` before v3.1.2) sets this up. Existing `ask` usage is unaffected.

---

## 2. Integrity System (Hashes)

Every REBAR repo has `.rebar/integrity.json` — a manifest of cryptographic
hashes for all methodology-critical files. This is the **integrity layer**:
it answers "have these files been modified outside the expected workflow?"

### What Gets Hashed

Three categories of protected files:

| Category | Files | Who Should Modify |
|----------|-------|-------------------|
| **Enforcement** | `scripts/*.sh` | Humans only, via PR review |
| **Contracts** | `architecture/CONTRACT-*.md` | Architect role |
| **Tests** | `tests/**/*.test.*`, `tests/**/*.spec.*` | Tester role |

Source code (`src/`) is intentionally NOT hashed — it's expected to change
freely. The integrity system protects the *methodology*, not the product.

### Manifest Structure

Schema 2.0 (since rebar v4.1): one JSON object per line. A header line, then one line
per protected file, sorted by path, with a blank line between lines:

```
{"schema_version":"2.0","repo_id":"a1b2c3d4-...","generated_at":"2026-03-27T14:00:00Z","generated_by":"rebar init"}

{"path":"architecture/CONTRACT-S1-AUTH.2.1.md","category":"contracts","sha256":"abcdef...","role":"architect","role_hmac":"789abc..."}

{"path":"scripts/pre-commit.sh","category":"enforcement","sha256":"abcdef...","role":"steward","role_hmac":"123456..."}

{"path":"tests/auth.test.ts","category":"tests","sha256":"abcdef...","role":"tester","role_hmac":"def012...","assertion_count":47}
```

The layout is what lets plain git merge it, forge merge buttons included. A
commit changes only the lines of the files it signs, and the blank line
between entries keeps most neighbouring edits apart. Measured with plain
`git merge` (no driver; scripts/tests/merge-friendly-manifest.test.sh and the
review probes):

| Branch A | Branch B | Plain git |
|---|---|---|
| changes file X | changes file Y (any other entry, adjacent included) | merges |
| adds an entry in one gap | adds one in another gap | merges |
| changes X | adds an entry right **after** X | merges |
| adds a test or contract | changes a contract | merges |
| changes X | changes X | **conflicts** (one line) |
| adds an entry | adds one in the **same** gap (both appending at the end, say) | **conflicts** |
| changes X | adds an entry right **before** X | **conflicts** |
| deletes X | changes the entry next to X | **conflicts** in some cases (it depends on which neighbour; plan for it) |

`rebar sync <branch>` settles each conflicting case (see `rebar sync --help`).
The header is written once by `rebar init`. Entries carry no timestamp, and
the ratchet floors are derived from the entries. The file is a stream of JSON
values, so read it with `jq -s . .rebar/integrity.json`, not a
single-document parser.

Schema 1.0 (rebar v4.0.x) was one indented document with a `modified_at` per
entry. v4.1 reads it, and writes 2.0 whenever it saves the manifest. v4.0.x
CLIs cannot read 2.0.
`rebar migrate-manifest` does the move in one commit. See
`practices/busy-repos.md` and `feedback/2026-12-22-merge-friendly-manifest-and-sync.md`.

The contract registry (`CONTRACT-REGISTRY.md`) has no entry. It is derived
from the contracts, and `compute-registry --check` (run by `rebar verify` and
`rebar check`) checks it instead.

### Role Salts

Each role gets a deterministic salt derived from the repo salt:

```
repo_salt      = random 256-bit value, created at `rebar init`
steward_salt   = HMAC-SHA256(repo_salt, "role:steward")
tester_salt    = HMAC-SHA256(repo_salt, "role:tester")
architect_salt = HMAC-SHA256(repo_salt, "role:architect")
developer_salt = HMAC-SHA256(repo_salt, "role:developer")
ci_salt        = HMAC-SHA256(repo_salt, "role:ci")
```

When a file is modified through `rebar` with a specific role:

```
file_hash = SHA256(file_contents)
role_hmac = HMAC-SHA256(role_salt, file_hash)
```

**What `role_hmac` does not do.** It does not detect edits, and it proves
nothing to anyone but the clone that wrote it. `repo_salt` lives in
`.rebar/salt`, which is gitignored: every clone, CI runner and machine has its
own salt (`rebar init` creates one). So an entry written in one clone has a
`role_hmac` no other clone can check, and an edit made anywhere with plain git
is caught by the sha256, not the HMAC. `rebar verify` never fails on an HMAC
mismatch alone; with a salt, it only words a hash mismatch as "MODIFIED
outside rebar CLI" instead of "MODIFIED (hash mismatch)". Treat `role_hmac`
as decorative.

**The defence is the sha256 plus review.** An entry records the hash of the
committed content. Any change to a protected file outside `rebar commit`
leaves the entry stale, and `rebar verify --strict` (in CI and `rebar push`)
fails until someone signs it. Whoever signs it changes a line of
`.rebar/integrity.json` in the same commit, so the protection is a reviewer
reading the manifest diff (and the `Integrity-*:` lines of the commit
message) next to the file diff. Anyone with write access can still run
`rebar commit` on a bad edit: the manifest makes that visible, it does not
prevent it. For "who approved this", use signatures (section 5).

### Ratchets

Certain metrics can only increase:

- **total_assertions**: sum of all assertion counts across test files
- **contract_count**: number of contracts in the registry
- **test_file_count**: number of test files

The floors are derived from the manifest itself: the sum of the per-file
`assertion_count` values and the number of tracked contract and test entries.
Nothing stores a raised minimum, so no commit rewrites a shared aggregate line.
Manifests written by older versions may carry a `ratchets` block. Its `min`
values stay as a frozen lower bound, and `current` is no longer written.

Entries whose file is neither on disk nor in HEAD are **stale**: a merge,
rebase, squash merge or plain `git commit` deleted the file without
`rebar commit` seeing the deletion. A stale entry is **superseded** when a
successor is on disk: a contract file with the same contract ID (the name
without its version, as after `X.1.0` → `X.1.1`), or a contract or test file
with identical content (a move or rename). Superseded entries are left out of
the floors (v4.0.2): counting them raised the `contract_count` floor above the
number of contracts the repo has, and the next commit after a contract rename
failed. Every other stale contract or test entry still counts, so a contract
or test deleted outright outside `rebar commit` keeps the floors where they
were, and `rebar verify` reports the ratchet violation, exactly as a deletion
through `rebar commit` is judged. Outside a git repository or before the first
commit there is no HEAD to compare with, and no entry is called stale.

If a commit would decrease a ratcheted value below the floor recorded before
the commit, `rebar commit` blocks it. The one way to lower a floor is
`rebar commit --allow-floor-drop`: it lets the commit through and appends one
`Ratchet-lowered: <metric> <old> -> <new>` line per lowered floor to the
message, so every drop is named in `git log` (`git log --grep
'^Ratchet-lowered:'`). It also lowers a legacy stored minimum the commit goes
below.

### Verification

```bash
$ rebar verify

Integrity Check — 2026-03-27T14:32:00Z
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━

Enforcement scripts:
  ✓ rebar run steward        hash OK, role: steward
  ✓ scripts/ci-check.sh       hash OK, role: ci
  ✓ scripts/pre-commit.sh     hash OK, role: ci

Contracts:
  ✓ CONTRACT-S1-AUTH.2.1.md   hash OK, role: architect
  ✗ CONTRACT-C1-BLOBSTORE.1.0.md  MODIFIED outside rebar CLI
    Last valid role: architect
    Current hash does not match any known role signature

Tests:
  ✓ tests/auth.test.ts        hash OK, assertions: 47 (was 47)
  ✗ tests/storage.test.ts     MODIFIED outside rebar CLI
    Assertions: 18 (was 23) — RATCHET VIOLATION: assertions decreased

Ratchets:
  ✗ total_assertions: 65 < min 70  VIOLATION

RESULT: 2 integrity violations detected
```

---

## 3. Agent Execution (Sealed Envelope)

`rebar agent` wraps agent execution with structural enforcement:

### Start

```bash
rebar agent start --role developer "implement S5-PAYMENTS"
```

1. **Creates worktree** — non-optional, always isolated
2. **Snapshots integrity** — copies `.rebar/integrity.json` as baseline
3. **Sets file permissions** — based on role:

| Role | Can Write | Read-Only |
|------|-----------|-----------|
| developer | `src/` | `tests/`, `scripts/`, `architecture/` |
| tester | `tests/` | `src/`, `scripts/`, `architecture/` |
| architect | `architecture/` | `src/`, `tests/`, `scripts/` |
| steward | (read-only) | everything |

4. **Launches agent** in the worktree with appropriate context

### Finish

```bash
rebar agent finish
```

1. **Diffs against snapshot** — which protected files changed?
2. **Checks permissions** — did the agent modify files outside its role?
3. **Computes new hashes** — signs modified files with the agent's role salt
4. **Runs ratchet check** — did assertion counts decrease?
5. **Runs steward** — full quality scan in the worktree
6. **Reports** — clean summary of what changed and any violations
7. **Cherry-picks or flags** — clean work gets picked to main; violations
   require human review

### Violation Handling

If `rebar agent finish` detects violations:

```
Agent Audit — developer task: "implement S5-PAYMENTS"
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━

VIOLATIONS:
  ✗ tests/payments.test.ts was MODIFIED (role: developer, expected: tester)
  ✗ Assertion count decreased: 23 → 19

ALLOWED CHANGES:
  ✓ src/payments/handler.ts — new file, role: developer
  ✓ src/payments/types.ts — new file, role: developer

ACTION: Agent work quarantined. Run `rebar agent review <id>` to inspect.
```

The work isn't lost — it's in the worktree branch. But it won't be
auto-merged. A human (or a properly-roled agent) reviews it.

---

## 4. Enforced Git Operations

```bash
rebar commit [files...]     # Replaces `git commit`
rebar push                  # Replaces `git push`
```

### `rebar commit`

1. Runs pre-commit checks (same as `scripts/pre-commit.sh`)
2. Computes hashes for all modified protected files
3. Updates `.rebar/integrity.json` with new hashes + role signatures
4. Checks ratchets — blocks if any decrease (unless `--allow-floor-drop`,
   which records each lowered floor as a `Ratchet-lowered:` line)
5. Commits (including the updated integrity manifest)

There is no `--no-verify` flag. The only bypass is `git commit` directly,
which `rebar verify` detects: the committed file no longer matches its
entry's sha256.

**Refreshing entries.** Named files git has nothing to stage for are
re-signed: their content is already committed (it arrived by a merge, rebase
or plain `git commit`), so the entry records the committed state. Before
signing, `rebar commit` checks that the file on disk hashes to HEAD's blob
(`git hash-object` against `git rev-parse HEAD:<path>`), and refuses
otherwise: an edit hidden from `git add` by `assume-unchanged` or
`skip-worktree` cannot be signed this way. An entry whose hash, role
(`--role`, else the category's default) and (with a salt) role HMAC already
match is left alone; naming a file whose entry lacks a valid role HMAC
repairs it. A named file that is neither on disk nor in HEAD
loses its entry, and `--prune-missing` drops every such stale entry; pruning
an entry that still counts toward a floor (see Ratchets) takes
`--allow-floor-drop`. The commit message lists each entry the commit changed
without the file changing in it (`Integrity-added: <path>`,
`Integrity-refreshed: <path>`, `Integrity-pruned: <path>`; a file `rebar
sync` re-signs because git merged it cleanly from two signed versions gets
`Integrity-resigned: <path>`), so a commit that
changes only the manifest says which entries it rewrote; entries of files the
commit stages, deletions included, get no line, as the diff shows them. A
path with a control character is written as a quoted string, so a file name
cannot forge a trailer. This adds no power over `rebar commit` itself: anyone
who can commit a protected file can also re-sign it by committing it again
through `rebar commit`. What it removes is the need to touch the file to do so.

### `rebar push`

1. Runs `rebar verify` — blocks if integrity violations exist
2. Runs `rebar check` — full steward + CI suite
3. Pushes if clean

---

## 5. Digital Signatures (Authenticity Layer)

> This section is independent of the hash integrity system above. Hashes
> verify **integrity** — "were these files modified outside the expected
> workflow?" Signatures verify **authenticity** — "which entity attests
> that they produced or approved this state?"
>
> Organizations can adopt hashes without signatures. Signatures build on
> top of hashes but never replace them. The two layers compose cleanly:
>
> ```
> Layer 0: File contents          "what is the data?"
> Layer 1: SHA-256 hashes         "has it changed?"        ← integrity
> Layer 2: Role HMACs             per-clone, decorative    (detects nothing; see Role Salts)
> Layer 3: Digital signatures     "who attests to this?"   ← authenticity
> ```

### 5.1 Purpose

The hash system answers: "this file is what the last signed commit
recorded, and that commit's manifest diff shows who changed the entry." It
does NOT answer: "who was sitting at the keyboard" or "which CI system ran
this check." Digital signatures close that gap.

Use cases that require signatures:

- **Audit compliance**: regulated industries need to know *which human*
  approved a contract change, not just that it went through the right CLI path
- **Multi-team trust**: Team A merges code that Team B depends on — Team B
  wants to verify that Team A's steward actually passed, signed by Team A's
  CI identity
- **Supply chain**: an open-source REBAR repo can include signatures so
  consumers can verify that releases were built from verified-integrity sources
- **Post-checkout verification**: after cloning or pulling, the CLI checks
  that every protected file has a valid signature chain — not just that
  hashes match, but that a trusted identity produced them

### 5.2 Key Management

Each identity (human, CI system, service account) has an Ed25519 keypair.

```bash
# Generate a keypair for this identity
rebar key init
  → Creates ~/.rebar/keys/private.ed25519  (never leaves this machine)
  → Creates ~/.rebar/keys/public.ed25519
  → Prints key ID (fingerprint of public key)

# Or init with a label
rebar key init --identity "alice@acme.com"
rebar key init --identity "ci-github-actions"

# Trust another identity's public key
rebar key trust ./alice-public.ed25519
rebar key trust --identity "alice@acme.com" --role architect,tester

# List trusted keys
rebar key list
  KEY_ID      IDENTITY              ROLES           TRUSTED_AT
  a1b2c3      alice@acme.com        architect       2026-03-20
  d4e5f6      ci-github-actions     ci,steward      2026-03-22
  g7h8i9      bob@acme.com          developer       2026-03-25

# Revoke
rebar key revoke a1b2c3
```

**Trust store location:** `.rebar/trusted-keys/` (committed to the repo).
This is the list of public keys the repo recognizes. Private keys never
enter the repo.

**Key-role binding:** When trusting a key, you specify which roles that
identity is authorized for. `alice@acme.com` can sign as `architect` but
not as `ci`. This is enforced at verification time, not signing time —
anyone can produce a signature, but `rebar verify --signatures` will
reject a signature from an identity not authorized for that role.

### 5.3 Signature Format

Signatures live alongside hashes in the integrity manifest. Each file
entry gains an optional `signatures` array:

```json
{
  "checksums": {
    "contracts": {
      "architecture/CONTRACT-S1-AUTH.2.1.md": {
        "sha256": "abcdef...",
        "role": "architect",
        "role_hmac": "789abc...",
        "modified_at": "2026-03-27T13:00:00Z",
        "signatures": [
          {
            "key_id": "a1b2c3",
            "identity": "alice@acme.com",
            "role": "architect",
            "timestamp": "2026-03-27T13:05:00Z",
            "hash_signed": "abcdef...",
            "signature": "base64-encoded-ed25519-signature..."
          }
        ]
      }
    }
  }
}
```

**What is signed:** The signature covers `SHA256(file_hash || role || timestamp || repo_id)`.
Including `repo_id` prevents replay attacks across repos. Including `role`
binds the signature to the role claim. The timestamp provides ordering.

**Countersignatures:** A file can have multiple signatures. This enables
workflows like:

```
1. alice@acme.com signs CONTRACT-S1-AUTH as architect (authored it)
2. bob@acme.com countersigns as architect (reviewed it)
3. ci-github-actions signs as steward (automated checks passed)
```

### 5.4 Signing Workflows

Signatures are produced at natural checkpoints — not on every file save.

**Manual signing (human attests):**

```bash
# Sign all files you modified in the current role
rebar sign --role architect

# Sign a specific file
rebar sign architecture/CONTRACT-S1-AUTH.2.1.md --role architect

# Countersign (review approval)
rebar sign --role architect --countersign
```

**Automatic signing (CLI attests):**

When using `rebar commit` or `rebar agent finish`, the CLI automatically
signs modified files with the current identity's key, IF a private key is
configured. This is opt-in — repos without keys configured skip signing
silently.

```bash
rebar commit
  → Computes hashes (Layer 1)
  → Computes role HMACs (Layer 2)
  → Signs with current identity's Ed25519 key (Layer 3, if available)
  → Commits
```

**CI signing:**

CI systems get their own keypair. The CI identity signs after checks pass:

```yaml
# .github/workflows/rebar-ci.yml
- name: Verify integrity
  run: rebar verify --strict

- name: Run checks
  run: rebar check --strict

- name: Sign verified state
  run: rebar sign --role ci --all-verified
  env:
    REBAR_PRIVATE_KEY: ${{ secrets.REBAR_CI_SIGNING_KEY }}
```

### 5.5 Verification with Signatures

```bash
# Integrity only (hashes + role HMACs)
rebar verify

# Integrity + authenticity (hashes + signatures)
rebar verify --signatures

# Strict: require signatures from specific roles
rebar verify --signatures --require-roles architect,ci

# Verify a specific file's full chain
rebar verify --signatures architecture/CONTRACT-S1-AUTH.2.1.md
```

Example output:

```
Integrity + Authenticity Check — 2026-03-27T14:32:00Z
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━

Enforcement scripts:
  ✓ rebar run steward        hash OK, role: steward
    ✓ sig: ci-github-actions (ci) — 2026-03-26T10:00:00Z

Contracts:
  ✓ CONTRACT-S1-AUTH.2.1.md   hash OK, role: architect
    ✓ sig: alice@acme.com (architect) — 2026-03-27T13:05:00Z
    ✓ sig: bob@acme.com (architect) — 2026-03-27T13:20:00Z [countersign]
    ✓ sig: ci-github-actions (ci) — 2026-03-27T13:30:00Z
  ✗ CONTRACT-C1-BLOBSTORE.1.0.md   hash OK, role: architect
    ✗ NO SIGNATURE — unsigned by any trusted identity

Tests:
  ✓ tests/auth.test.ts        hash OK, assertions: 47
    ✓ sig: charlie@acme.com (tester) — 2026-03-27T12:00:00Z
    ✓ sig: ci-github-actions (ci) — 2026-03-27T12:05:00Z
  ✓ tests/storage.test.ts     hash OK, assertions: 23
    ✗ sig: dave@acme.com — ROLE MISMATCH (signed as developer, file requires tester)

Required roles: architect ✓, ci ✗ (CONTRACT-C1-BLOBSTORE unsigned)

RESULT: Integrity OK, 2 authenticity issues
```

### 5.6 Signature Policies

Organizations configure signature requirements in `.rebar/policy.json`:

```json
{
  "signature_policy": {
    "enabled": true,
    "require_on_commit": false,
    "require_on_push": true,
    "require_on_merge_to_main": true,

    "rules": [
      {
        "category": "contracts",
        "require_signatures_from_roles": ["architect"],
        "min_signatures": 1,
        "require_ci_signature": true
      },
      {
        "category": "enforcement",
        "require_signatures_from_roles": ["ci"],
        "min_signatures": 1,
        "require_ci_signature": true
      },
      {
        "category": "tests",
        "require_signatures_from_roles": ["tester"],
        "min_signatures": 1,
        "require_ci_signature": false
      }
    ],

    "post_checkout": {
      "auto_verify": true,
      "block_on_failure": false,
      "warn_on_unsigned": true
    }
  }
}
```

### 5.7 Post-Checkout Verification

When an organization enables `post_checkout.auto_verify`, cloning or
pulling a REBAR repo triggers automatic verification:

```bash
git clone git@github.com:acme/payments-service.git
cd payments-service

# Triggered automatically by rebar's git hook, or manually:
rebar verify --signatures

Verifying repository integrity and authenticity...

  Checking 3 enforcement scripts...  ✓ all signed by ci
  Checking 12 contracts...           ✓ all signed by architect + ci
  Checking 47 test files...          ✓ all signed by tester
  Checking ratchets...               ✓ all satisfied

  Trust chain: 3 identities, 2 roles, 62 signatures
  Last CI verification: 2026-03-27T10:00:00Z (ci-github-actions)

RESULT: Repository integrity and authenticity verified ✓
```

This is the "future iteration" the user described — an organization can
enforce that after checkout, all protected files must have valid signatures
from authorized identities. If someone pushed a commit that bypassed the
CLI, the signatures will be missing or invalid, and the next developer to
pull will see the warning.

### 5.8 Trust Model Summary

```
┌─────────────────────────────────────────────────────────────┐
│                    WHAT EACH LAYER PROVES                    │
├───────────────┬─────────────────────────────────────────────┤
│ SHA-256 hash  │ File has not been modified since last check │
│ Role HMAC     │ Nothing outside the clone that wrote it     │
│ Ed25519 sig   │ A specific identity attests to this state   │
│ Policy check  │ Required identities have all signed         │
├───────────────┼─────────────────────────────────────────────┤
│               │           WHAT EACH LAYER COSTS             │
├───────────────┼─────────────────────────────────────────────┤
│ SHA-256 hash  │ Nothing — computed automatically            │
│ Role HMAC     │ repo_salt in .rebar/ (gitignored)           │
│ Ed25519 sig   │ Keypair per identity, trust store in repo   │
│ Policy check  │ Policy file authored + maintained by humans │
└───────────────┴─────────────────────────────────────────────┘
```

**Adoption is incremental:**

1. `rebar verify` — hashes only (zero setup beyond `rebar init`)
2. Review of `.rebar/integrity.json` diffs in every PR (what makes the
   hashes a defence: see Role Salts)
3. `rebar verify --signatures` — requires `rebar key init` per identity
4. `rebar verify --signatures --require-roles` — requires policy file

Each layer adds assurance without invalidating the layers below.
Organizations start at layer 1 and move up as their compliance
requirements demand it.

---

## 6. Implementation Roadmap

**Target: Go binary** (aligns with ASK v2 roadmap in IMPLEMENTATION.md)

### Phase 1: Foundation (days)

- `rebar` CLI skeleton (cobra or similar)
- `rebar init` — create `.rebar/`, generate repo_id + salt
- `rebar verify` — compute hashes, compare against manifest
- `.rebar/integrity.json` read/write

### Phase 2: Enforcement (days)

- `rebar commit` — hash computation + ratchet checking + commit
- `rebar agent start/finish` — worktree creation, role-based permissions,
  sealed envelope pattern
- Role HMAC computation

### Phase 3: ASK Migration (week)

- `rebar ask` — port current bash `ask` as subcommand
- Backwards-compatible `ask` alias
- `rebar ask serve` — enterprise server mode

### Phase 4: Digital Signatures (week)

- `rebar key init/trust/list/revoke` — Ed25519 key management
- `rebar sign` — produce signatures
- `rebar verify --signatures` — validate signature chains
- `.rebar/policy.json` — configurable signature requirements
- CI integration examples (GitHub Actions, GitLab CI)

### Phase 5: Ecosystem (ongoing)

- `rebar verify --signatures` as GitHub Action
- VS Code extension showing integrity status
- Dashboard for multi-repo signature coverage
- Key rotation workflows
