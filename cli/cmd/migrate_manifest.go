package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"github.com/willackerly/rebar/cli/internal/config"
	"github.com/willackerly/rebar/cli/internal/gitx"
	"github.com/willackerly/rebar/cli/internal/integrity"
)

var migrateManifestMessage string

var migrateManifestCmd = &cobra.Command{
	Use:   "migrate-manifest",
	Short: "Move to the v4.1 manifest: one line per entry, registry not committed",
	Long: `One commit, through rebar commit, that:

  - rewrites .rebar/integrity.json in schema 2.0 (one line per entry, sorted
    by path, no modified_at), the layout plain git merges;
  - drops the entry of the contract registry (CONTRACT-REGISTRY.md is derived
    from the contracts: compute-registry --check checks it, nothing signs it);
  - unless .rebarrc sets registry_committed = true: removes the registry from
    git (git rm --cached; the file stays on disk) and gitignores it.

Any rebar command that saves the manifest writes schema 2.0 anyway; run this
once, in its own PR, merged while few branches are open. Branches still on
the old layout conflict with it once: bring them up to date with
rebar sync <main>, which reads either layout.`,
	Args: cobra.NoArgs,
	RunE: runMigrateManifest,
}

func init() {
	migrateManifestCmd.Flags().StringVarP(&migrateManifestMessage, "message", "m",
		"chore(rebar): manifest schema 2.0, registry generated not committed", "commit message")
	migrateManifestCmd.GroupID = "quality"
	rootCmd.AddCommand(migrateManifestCmd)
}

func runMigrateManifest(cmd *cobra.Command, args []string) error {
	root := cfg.RepoRoot
	// The migration commit goes through rebar commit, which signs whatever
	// is staged: anything already staged would be signed in a commit whose
	// message says only "migration".
	for _, f := range []string{"MERGE_HEAD", "CHERRY_PICK_HEAD", "REBASE_HEAD", "rebase-merge", "rebase-apply"} {
		if gitPathExists(root, f) {
			return fmt.Errorf("a merge, rebase or cherry-pick is in progress (%s): finish or abort it, then migrate in a commit of its own", f)
		}
	}
	if out, _ := gitx.Run(root, nil, "diff", "--cached", "--name-only"); strings.TrimSpace(out) != "" {
		return fmt.Errorf("files are staged; migrate-manifest makes a commit of its own and would commit (and sign) them too. Commit or unstage them first:\n%s", out)
	}
	data, err := os.ReadFile(integrity.ManifestPath(cfg.RebarDir))
	if err != nil {
		return fmt.Errorf("no manifest to migrate: %w", err)
	}
	m, err := integrity.ParseManifest(root, data)
	if err != nil {
		return fmt.Errorf("parsing the manifest: %w", err)
	}
	newData, err := m.Marshal()
	if err != nil {
		return err
	}
	changed := string(newData) != string(data)

	gitignorePath := filepath.Join(root, ".gitignore")
	oldGitignore, gitignoreErr := os.ReadFile(gitignorePath)
	registryRemoved := false

	var named []string
	registry := filepath.ToSlash(filepath.Join(config.ContractsDirFor(root), "CONTRACT-REGISTRY.md"))
	if !config.RegistryCommitted(root) {
		if out, _ := gitx.Run(root, nil, "ls-files", "--", registry); strings.TrimSpace(out) != "" {
			if out, code := git(root, "rm", "-q", "--cached", "--", registry); code != 0 {
				return fmt.Errorf("git rm --cached %s: %s", registry, out)
			}
			fmt.Printf("  %s: no longer committed (kept on disk, gitignored)\n", registry)
			registryRemoved, changed = true, true
		}
		ensureGitignore(root)
		if out, _ := gitx.Run(root, nil, "status", "--porcelain", "--", ".gitignore"); strings.TrimSpace(out) != "" {
			named = append(named, ".gitignore")
			changed = true
		}
	}
	if !changed {
		fmt.Println("Already migrated: schema 2.0" + map[bool]string{true: ", registry committed (registry_committed = true)", false: ", registry not committed"}[config.RegistryCommitted(root)] + ".")
		return nil
	}
	if string(newData) != string(data) {
		fmt.Println("  .rebar/integrity.json: schema 2.0 (one line per entry; modified_at and the registry entry dropped)")
	}
	// If anything below fails, put back what this command changed: the
	// manifest, the registry in the index, .gitignore.
	rollback := func(cause error) error {
		os.WriteFile(integrity.ManifestPath(cfg.RebarDir), data, 0o644)
		git(root, "add", "--", manifestRel)
		if registryRemoved {
			git(root, "add", "-f", "--", registry)
		}
		if gitignoreErr == nil {
			os.WriteFile(gitignorePath, oldGitignore, 0o644)
			if out, _ := gitx.Run(root, nil, "ls-files", "--", ".gitignore"); strings.TrimSpace(out) != "" {
				git(root, "add", "--", ".gitignore")
			}
		} else if os.IsNotExist(gitignoreErr) {
			git(root, "rm", "-q", "--cached", "--ignore-unmatch", "--", ".gitignore")
			os.Remove(gitignorePath)
		}
		return fmt.Errorf("%w\nmigrate-manifest rolled back: the manifest, the registry and .gitignore are as they were", cause)
	}
	if err := m.Save(cfg.RebarDir); err != nil {
		return rollback(err)
	}
	if out, code := git(root, "add", "--", manifestRel); code != 0 {
		return rollback(fmt.Errorf("staging the manifest: %s", out))
	}
	commitMessage = migrateManifestMessage
	if err := runCommit(nil, named); err != nil {
		return rollback(err)
	}
	return nil
}
