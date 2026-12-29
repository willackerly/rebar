package cmd

import (
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"github.com/willackerly/rebar/cli/internal/assets"
	"github.com/willackerly/rebar/cli/internal/config"
)

var (
	syncSkillsDir    string
	syncSkillsUser   bool
	syncSkillsCheck  bool
	syncSkillsDryRun bool
)

var syncSkillsCmd = &cobra.Command{
	Use:   "sync-skills",
	Short: "Install or update REBAR-managed thin pointer skills from the rebar binary",
	Long: `Idempotently install or refresh REBAR-managed thin pointer skills (rebar-*)
from the embedded rebar binary into a project's .claude/skills/ directory
(default), the user-level ~/.claude/skills/ directory (--user), or an explicit
directory (--dir, e.g. ~/.gemini/config/skills).

Only REBAR-managed rebar-* skill directories are touched; custom user or
project skills are never modified or deleted. Pass --check in CI to verify
managed skills are up to date without writing files.`,
	PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
		return nil // handles its own target directory
	},
	RunE: func(cmd *cobra.Command, args []string) error {
		target, err := resolveSkillsTarget(syncSkillsDir, syncSkillsUser)
		if err != nil {
			return err
		}
		code, err := runSyncSkills(target, syncSkillsCheck, syncSkillsDryRun, os.Stdout)
		if err != nil {
			return err
		}
		if code != 0 {
			os.Exit(code)
		}
		return nil
	},
}

func init() {
	syncSkillsCmd.Flags().StringVar(&syncSkillsDir, "dir", "", "target skills directory (default: <repo-root>/.claude/skills)")
	syncSkillsCmd.Flags().BoolVar(&syncSkillsUser, "user", false, "sync into user-level ~/.claude/skills")
	syncSkillsCmd.Flags().BoolVar(&syncSkillsCheck, "check", false, "check for missing or outdated REBAR skills without writing (exits 1 on drift)")
	syncSkillsCmd.Flags().BoolVar(&syncSkillsDryRun, "dry-run", false, "show planned changes without writing files")
	syncSkillsCmd.MarkFlagsMutuallyExclusive("dir", "user")
	rootCmd.AddCommand(syncSkillsCmd)
}

func resolveSkillsTarget(explicitDir string, userLevel bool) (string, error) {
	if explicitDir != "" {
		return explicitDir, nil
	}
	if userLevel {
		home, err := os.UserHomeDir()
		if err != nil || home == "" {
			return "", fmt.Errorf("cannot determine home directory: %w", err)
		}
		return filepath.Join(home, ".claude", "skills"), nil
	}
	root := repoRoot
	if root == "" {
		root = os.Getenv("REBAR_PROJECT_ROOT")
	}
	if root == "" {
		cwd, _ := os.Getwd()
		var err error
		root, err = config.FindRepoRoot(cwd)
		if err != nil {
			return "", fmt.Errorf("not inside a git/rebar repository (pass --dir or --user): %w", err)
		}
	}
	return filepath.Join(root, ".claude", "skills"), nil
}

// runSyncSkills syncs embedded .claude/skills/rebar-* files into targetDir.
// Returns exit code (0 clean/synced, 1 drift in --check mode).
func runSyncSkills(targetDir string, checkOnly, dryRun bool, out io.Writer) (int, error) {
	boot := assets.Bootstrap()
	const skillsPrefix = ".claude/skills"

	var relFiles []string
	err := fs.WalkDir(boot, skillsPrefix, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel := strings.TrimPrefix(p, skillsPrefix+"/")
		top, _, _ := strings.Cut(rel, "/")
		if !strings.HasPrefix(top, "rebar-") {
			return nil
		}
		relFiles = append(relFiles, rel)
		return nil
	})
	if err != nil {
		return 1, fmt.Errorf("reading embedded skills: %w", err)
	}
	slices.Sort(relFiles)

	created, updated, unchanged := 0, 0, 0
	for _, rel := range relFiles {
		want, err := fs.ReadFile(boot, skillsPrefix+"/"+rel)
		if err != nil {
			return 1, err
		}
		dst := filepath.Join(targetDir, filepath.FromSlash(rel))
		existing, readErr := os.ReadFile(dst)
		switch {
		case readErr != nil && os.IsNotExist(readErr):
			created++
			if checkOnly {
				fmt.Fprintf(out, "MISSING  %s\n", rel)
			} else if dryRun {
				fmt.Fprintf(out, "WOULD CREATE  %s\n", rel)
			} else {
				if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
					return 1, err
				}
				if err := os.WriteFile(dst, want, 0o644); err != nil {
					return 1, err
				}
				fmt.Fprintf(out, "CREATED  %s\n", rel)
			}
		case readErr != nil:
			return 1, readErr
		case !bytes.Equal(existing, want):
			updated++
			if checkOnly {
				fmt.Fprintf(out, "DRIFT    %s\n", rel)
			} else if dryRun {
				fmt.Fprintf(out, "WOULD UPDATE  %s\n", rel)
			} else {
				if err := os.WriteFile(dst, want, 0o644); err != nil {
					return 1, err
				}
				fmt.Fprintf(out, "UPDATED  %s\n", rel)
			}
		default:
			unchanged++
		}
	}

	if checkOnly {
		if created+updated > 0 {
			fmt.Fprintf(out, "sync-skills: DRIFT — %d missing, %d outdated, %d current in %s (run `rebar sync-skills` to update)\n",
				created, updated, unchanged, targetDir)
			return 1, nil
		}
		fmt.Fprintf(out, "sync-skills: OK — %d REBAR-managed skill file(s) current in %s\n", unchanged, targetDir)
		return 0, nil
	}
	if dryRun {
		fmt.Fprintf(out, "sync-skills (dry-run): %d to create, %d to update, %d current in %s\n",
			created, updated, unchanged, targetDir)
		return 0, nil
	}
	fmt.Fprintf(out, "sync-skills: OK — %d created, %d updated, %d current in %s\n",
		created, updated, unchanged, targetDir)
	return 0, nil
}
