package taskctx

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/jffypak/agentctl/internal/paths"
)

// Entry status values.
const (
	StatusLive     = "live"     // the task exists; the file is under <home>/tasks
	StatusArchived = "archived" // the task was deleted; the file is in the archive
)

// Entry is one context file that holds notes, live or archived.
type Entry struct {
	Task     string    `json:"task"`
	Repo     string    `json:"repo,omitempty"`
	RepoRoot string    `json:"repo_root,omitempty"`
	Branch   string    `json:"branch,omitempty"`
	Goal     string    `json:"goal,omitempty"`
	Status   string    `json:"status"`
	Path     string    `json:"path"`
	Updated  time.Time `json:"updated"` // live: last change; archived: when it was archived
	Bytes    int64     `json:"bytes"`
}

// Live lists the context files under <home>/tasks that hold notes. describe
// returns a task's repo, branch and goal; it returns ok=false for a
// directory whose task agentctl no longer knows, which is then left out.
func Live(home string, describe func(taskID string) (Meta, bool)) ([]Entry, error) {
	dirs, err := os.ReadDir(paths.ForHome(home).Tasks)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Entry
	for _, d := range dirs {
		id := d.Name()
		if !d.IsDir() || checkID(id) != nil || !HasNotes(home, id) {
			continue
		}
		m, ok := describe(id)
		if !ok {
			continue
		}
		fi, err := os.Stat(Path(home, id))
		if err != nil {
			continue
		}
		out = append(out, Entry{Task: id, Repo: m.Repo, RepoRoot: m.RepoRoot, Branch: m.Branch, Goal: m.Goal,
			Status: StatusLive, Path: Path(home, id), Updated: fi.ModTime(), Bytes: fi.Size()})
	}
	return out, nil
}

// Archived lists the archived context files in each directory: the files
// <dir>/<repo>/*.md, and the older <dir>/*.md that have no repo folder.
// current_state.md, history/ and dot files are not context files. A missing
// directory is empty.
func Archived(dirs ...string) ([]Entry, error) {
	var out []Entry
	for _, dir := range dirs {
		top, err := os.ReadDir(dir)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, e := range top {
			name := e.Name()
			switch {
			case strings.HasPrefix(name, "."), e.IsDir() && name == paths.HistoryDir:
			case e.IsDir():
				sub, err := os.ReadDir(filepath.Join(dir, name))
				if err != nil {
					return nil, err
				}
				for _, f := range sub {
					if ent, ok := archivedEntry(filepath.Join(dir, name, f.Name()), name); ok {
						out = append(out, ent)
					}
				}
			case name != paths.CurrentStateFile:
				if ent, ok := archivedEntry(filepath.Join(dir, name), ""); ok {
					out = append(out, ent)
				}
			}
		}
	}
	return out, nil
}

// archivedEntry describes one archived file from its header, else from its
// name (<task>~<ms>.md) and the folder it is in.
func archivedEntry(path, folder string) (Entry, bool) {
	name := filepath.Base(path)
	if strings.HasPrefix(name, ".") || !strings.HasSuffix(name, ".md") {
		return Entry{}, false
	}
	fi, err := os.Lstat(path)
	if err != nil || !fi.Mode().IsRegular() {
		return Entry{}, false
	}
	stem := strings.TrimSuffix(name, ".md")
	task, ms, _ := strings.Cut(stem, "~")
	ent := Entry{Task: task, Status: StatusArchived, Path: path, Updated: fi.ModTime(), Bytes: fi.Size()}
	if folder != UnknownRepo {
		ent.Repo = folder
	}
	if n, err := strconv.ParseInt(ms, 10, 64); err == nil {
		ent.Updated = time.UnixMilli(n)
	}
	if h, ok := readHeader(path); ok {
		if h.Task != "" {
			ent.Task = h.Task
		}
		if h.Repo != "" {
			ent.Repo = h.Repo
		}
		ent.RepoRoot, ent.Branch, ent.Goal = h.RepoRoot, h.Branch, h.Goal
		if t, err := time.Parse(time.RFC3339, h.Archived); err == nil {
			ent.Updated = t
		}
	}
	return ent, true
}

// maxHeader bounds how much of a file readHeader reads.
const maxHeader = 16 << 10

// readHeader parses the YAML front matter Archive writes.
func readHeader(path string) (header, bool) {
	f, err := os.Open(path)
	if err != nil {
		return header{}, false
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxHeader))
	if err != nil || !bytes.HasPrefix(b, []byte("---\n")) {
		return header{}, false
	}
	front, _, ok := bytes.Cut(b[4:], []byte("\n---\n"))
	if !ok {
		return header{}, false
	}
	var h header
	if err := yaml.Unmarshal(front, &h); err != nil {
		return header{}, false
	}
	return h, true
}
