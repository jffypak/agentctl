package controller

import (
	"context"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/jffypak/agentctl/internal/paths"
	"github.com/jffypak/agentctl/internal/store"
	"github.com/jffypak/agentctl/internal/taskctx"
)

// ContextQuery filters ContextFiles.
type ContextQuery struct {
	Since time.Time // zero: every file
	Repo  string    // "": every repo; else a repo name or the base name of its root, any case
}

// ContextFiles is the input of the summary skills (internal/skills).
type ContextFiles struct {
	ArchiveDir   string          // the archive directory (internal/paths)
	CurrentState string          // <archive>/current_state.md; it may not exist yet
	Files        []taskctx.Entry // newest first
}

// ContextFiles lists the context files that hold notes: those of tasks that
// still exist (closed ones too) and the archived ones of deleted tasks,
// including archives from before the archive moved out of home.
func (c *Controller) ContextFiles(ctx context.Context, q ContextQuery) (ContextFiles, error) {
	out := ContextFiles{ArchiveDir: c.paths.ContextArchive,
		CurrentState: filepath.Join(c.paths.ContextArchive, paths.CurrentStateFile)}
	live, err := taskctx.Live(c.paths.Home, func(id string) (taskctx.Meta, bool) {
		task, err := c.store.Tasks().Get(ctx, id)
		if err != nil {
			return taskctx.Meta{}, false
		}
		repo, _ := c.store.Repos().Get(ctx, task.RepoID)
		return contextMeta(task, repo), true
	})
	if err != nil {
		return out, err
	}
	dirs := []string{c.paths.ContextArchive}
	if legacy := paths.LegacyContextArchive(c.paths.Home); !samePath(legacy, c.paths.ContextArchive) {
		dirs = append(dirs, legacy)
	}
	archived, err := taskctx.Archived(dirs...)
	if err != nil {
		return out, err
	}
	for _, e := range append(live, archived...) {
		if !q.Since.IsZero() && e.Updated.Before(q.Since) {
			continue
		}
		if q.Repo != "" && !strings.EqualFold(e.Repo, q.Repo) && !strings.EqualFold(filepath.Base(e.RepoRoot), q.Repo) {
			continue
		}
		out.Files = append(out.Files, e)
	}
	sort.SliceStable(out.Files, func(i, j int) bool { return out.Files[i].Updated.After(out.Files[j].Updated) })
	return out, nil
}

// contextMeta is what an archived context file's header records.
func contextMeta(task store.Task, repo store.Repo) taskctx.Meta {
	name := repo.Name
	if name == "" && repo.RootPath != "" {
		name = filepath.Base(repo.RootPath)
	}
	return taskctx.Meta{Repo: name, RepoRoot: repo.RootPath, Branch: task.Branch, Goal: task.Goal, Created: task.CreatedAt}
}
