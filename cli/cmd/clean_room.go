package cmd

import (
	"archive/tar"
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/willackerly/rebar/cli/internal/checks"
	"github.com/willackerly/rebar/cli/internal/config"
)

// runCleanRoom exports HEAD via `git archive` into a fresh temporary directory,
// sets an isolated HOME (zero dev-host dotfiles, blocklists, or ambient state),
// and runs either `.rebarrc clean_room_cmd` (when configured) or the built-in
// enforcement suite against the clean archive.
func runCleanRoom(root string, stdout, stderr io.Writer) int {
	if err := exec.Command("git", "-C", root, "rev-parse", "--verify", "HEAD").Run(); err != nil {
		fmt.Fprintf(stderr, "rebar: --clean-room requires a git repository with at least one commit (%v)\n", err)
		return 1
	}

	tmpBase, err := os.MkdirTemp("", "rebar-clean-room-*")
	if err != nil {
		fmt.Fprintf(stderr, "rebar: --clean-room tempdir: %v\n", err)
		return 1
	}
	defer os.RemoveAll(tmpBase)

	exportDir := filepath.Join(tmpBase, "export")
	isolatedHome := filepath.Join(tmpBase, "home")
	if err := os.MkdirAll(exportDir, 0o755); err != nil {
		fmt.Fprintf(stderr, "rebar: --clean-room mkdir: %v\n", err)
		return 1
	}
	if err := os.MkdirAll(isolatedHome, 0o755); err != nil {
		fmt.Fprintf(stderr, "rebar: --clean-room mkdir home: %v\n", err)
		return 1
	}

	archiveOut, err := exec.Command("git", "-C", root, "archive", "--format=tar", "HEAD").Output()
	if err != nil {
		fmt.Fprintf(stderr, "rebar: --clean-room git archive failed: %v\n", err)
		return 1
	}
	if err := untarArchive(archiveOut, exportDir); err != nil {
		fmt.Fprintf(stderr, "rebar: --clean-room extract failed: %v\n", err)
		return 1
	}

	fmt.Fprintf(stdout, "Clean-room smoke: exported HEAD into %s (isolated HOME)\n", exportDir)

	cleanCmd := strings.TrimSpace(config.RCValueOr(exportDir, "clean_room_cmd", "REBAR_CLEAN_ROOM_CMD", ""))
	if cleanCmd != "" {
		cmd := exec.Command("sh", "-c", cleanCmd)
		cmd.Dir = exportDir
		cmd.Env = isolatedEnv(isolatedHome, exportDir)
		cmd.Stdout = stdout
		cmd.Stderr = stderr
		if err := cmd.Run(); err != nil {
			if ee, ok := err.(*exec.ExitError); ok {
				return ee.ExitCode()
			}
			fmt.Fprintf(stderr, "rebar: --clean-room command failed: %v\n", err)
			return 1
		}
		fmt.Fprintln(stdout, "Clean-room smoke: PASS (clean_room_cmd)")
		return 0
	}

	// Default clean-room check: run built-in ci-check against the exported
	// archive under an isolated HOME (skipping repo-source-only script tests
	// that expect a git clone).
	env := isolatedEnv(isolatedHome, exportDir)
	env = append(env, "SKIP_SCRIPT_TESTS=1")
	c, ok := checks.Lookup("ci-check")
	if !ok {
		fmt.Fprintln(stderr, "rebar: built-in ci-check not registered")
		return 1
	}
	var code int
	config.WithEnv(&config.Env{Vars: env}, func() {
		code = c.Run(&checks.Context{Root: exportDir, Dir: exportDir, Stdout: stdout, Stderr: stderr}, []string{"--strict"})
	})
	if code == 0 {
		fmt.Fprintln(stdout, "Clean-room smoke: PASS (exported HEAD + isolated HOME)")
	} else {
		fmt.Fprintln(stdout, "Clean-room smoke: FAIL (exported HEAD + isolated HOME)")
	}
	return code
}

func isolatedEnv(home, projectRoot string) []string {
	var out []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		switch k {
		case "HOME", "XDG_CONFIG_HOME", "REBAR_PROJECT_ROOT", "REBAR_PRIVATE_BLOCKLIST", "REBAR_RCFILE", "_REBAR_CHECKS_VALIDATED", "_REBAR_NAMESPACE_VALIDATED":
			continue
		default:
			out = append(out, kv)
		}
	}
	out = append(out,
		"HOME="+home,
		"XDG_CONFIG_HOME="+filepath.Join(home, ".config"),
		"REBAR_PROJECT_ROOT="+projectRoot,
	)
	return out
}

func untarArchive(data []byte, dst string) error {
	tr := tar.NewReader(bytes.NewReader(data))
	cleanDst := filepath.Clean(dst) + string(filepath.Separator)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if hdr.Name == "" || hdr.Name == "pax_global_header" || hdr.Typeflag == tar.TypeXGlobalHeader || hdr.Typeflag == tar.TypeXHeader {
			continue
		}
		target := filepath.Join(dst, filepath.Clean(hdr.Name))
		if !strings.HasPrefix(target+string(filepath.Separator), cleanDst) && target != filepath.Clean(dst) {
			return fmt.Errorf("archive path escapes target: %s", hdr.Name)
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg, tar.TypeRegA:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			mode := os.FileMode(hdr.Mode) & 0o777
			if mode == 0 {
				mode = 0o644
			}
			f, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
			if err != nil {
				return err
			}
			if _, err := io.Copy(f, tr); err != nil {
				f.Close()
				return err
			}
			if err := f.Close(); err != nil {
				return err
			}
		case tar.TypeSymlink:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			if err := os.Symlink(hdr.Linkname, target); err != nil {
				return err
			}
		}
	}
}
