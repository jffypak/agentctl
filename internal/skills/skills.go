// Package skills holds the Claude Code skills that agentctl ships and
// installs with `agentctl skills install`: summarize-week, which rewrites
// <archive>/current_state.md from recent task context files, and
// current-state, which reads it back. Both get their input from
// `agentctl context ls --json` (internal/taskctx, internal/controller).
package skills

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
)

//go:embed files
var files embed.FS

// Result values.
const (
	Installed = "installed"
	Updated   = "updated"
	Unchanged = "unchanged"
)

// Result is what Install did with one file.
type Result struct {
	Path   string
	Action string
}

// Names lists the shipped skills.
func Names() []string {
	entries, _ := fs.ReadDir(files, "files")
	var out []string
	for _, e := range entries {
		if e.IsDir() {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out
}

// Install writes every shipped skill to <dir>/<name>/. It replaces a file
// whose content differs, and leaves other files in those folders alone.
func Install(dir string) ([]Result, error) {
	if !filepath.IsAbs(dir) {
		return nil, fmt.Errorf("skills directory %q is not absolute", dir)
	}
	var out []Result
	err := fs.WalkDir(files, "files", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		want, err := files.ReadFile(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel("files", filepath.FromSlash(p))
		dest := filepath.Join(dir, rel)
		action := Installed
		switch have, err := os.ReadFile(dest); {
		case err == nil && bytes.Equal(have, want):
			out = append(out, Result{dest, Unchanged})
			return nil
		case err == nil:
			action = Updated
		case !errors.Is(err, os.ErrNotExist):
			return err
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(dest, want, 0o644); err != nil {
			return err
		}
		out = append(out, Result{dest, action})
		return nil
	})
	return out, err
}
