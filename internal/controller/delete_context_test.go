package controller

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jffypak/agentctl/internal/taskctx"
)

// TestDeleteArchivesTaskContext: a delete moves the task's context file to
// <archive>/<repo>/<task>~<ms>.md with a header, so a new task of the same
// name starts with no notes and the summary skills know where it came from.
func TestDeleteArchivesTaskContext(t *testing.T) {
	t.Parallel()
	f := newFixture(t, sleepAgent)
	ctx := context.Background()
	piNewTask(t, f.ctl, f.repo, "demo")
	home := f.ctl.Paths().Home
	path := taskctx.Path(home, "demo")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("decided: use the v2 API\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	plan, err := f.ctl.PlanDelete(ctx, "demo")
	if err != nil {
		t.Fatal(err)
	}
	if lines := strings.Join(DeletePlanLines(plan), "\n"); !strings.Contains(lines, "archives context file") {
		t.Fatalf("plan lines lack the archive:\n%s", lines)
	}
	res, err := f.ctl.DeleteTask(ctx, "demo")
	if err != nil {
		t.Fatal(err)
	}
	archive := f.ctl.Paths().ContextArchive
	if strings.HasPrefix(archive, home) {
		t.Fatalf("archive %q is inside agentctl home %q", archive, home)
	}
	repoName := filepath.Base(f.repo.Root)
	if !strings.HasPrefix(res.ContextArchived, filepath.Join(archive, repoName, "demo~")) {
		t.Fatalf("ContextArchived = %q", res.ContextArchived)
	}
	b, err := os.ReadFile(res.ContextArchived)
	if err != nil || !strings.HasSuffix(string(b), "---\ndecided: use the v2 API\n") {
		t.Fatalf("archive = %q, %v", b, err)
	}
	for _, want := range []string{"task: demo\n", "repo: " + repoName + "\n", "branch: jpark/demo\n", "archived: "} {
		if !strings.Contains(string(b), want) {
			t.Errorf("archive header lacks %q:\n%s", want, b)
		}
	}
	if !strings.Contains(DeleteSummary(res), "archived context to") {
		t.Fatalf("summary = %q", DeleteSummary(res))
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("context file still there: %v", err)
	}
}

// TestDeleteWithoutNotesArchivesNothing: no plan line and no archive when
// the task never saved a note.
func TestDeleteWithoutNotesArchivesNothing(t *testing.T) {
	t.Parallel()
	f := newFixture(t, sleepAgent)
	ctx := context.Background()
	piNewTask(t, f.ctl, f.repo, "demo")
	plan, err := f.ctl.PlanDelete(ctx, "demo")
	if err != nil {
		t.Fatal(err)
	}
	if lines := strings.Join(DeletePlanLines(plan), "\n"); strings.Contains(lines, "context") {
		t.Fatalf("plan mentions a context file:\n%s", lines)
	}
	res, err := f.ctl.DeleteTask(ctx, "demo")
	if err != nil || res.ContextArchived != "" {
		t.Fatalf("ContextArchived = %q, %v", res.ContextArchived, err)
	}
}

// TestContextFilesListsLiveAndArchived: the summary skills see the notes of
// tasks that still exist and of deleted ones, filtered by repo and age.
func TestContextFilesListsLiveAndArchived(t *testing.T) {
	t.Parallel()
	f := newFixture(t, sleepAgent)
	ctx := context.Background()
	home := f.ctl.Paths().Home
	for _, id := range []string{"keep", "gone"} {
		piNewTask(t, f.ctl, f.repo, id)
		path := taskctx.Path(home, id)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("notes of "+id+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.ctl.DeleteTask(ctx, "gone"); err != nil {
		t.Fatal(err)
	}

	got, err := f.ctl.ContextFiles(ctx, ContextQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if got.CurrentState != filepath.Join(f.ctl.Paths().ContextArchive, "current_state.md") {
		t.Errorf("CurrentState = %q", got.CurrentState)
	}
	status := map[string]string{}
	for _, e := range got.Files {
		status[e.Task] = e.Status
		if e.Repo != filepath.Base(f.repo.Root) {
			t.Errorf("%s: repo = %q", e.Task, e.Repo)
		}
	}
	if status["keep"] != taskctx.StatusLive || status["gone"] != taskctx.StatusArchived || len(status) != 2 {
		t.Fatalf("files = %+v", got.Files)
	}

	if got, _ := f.ctl.ContextFiles(ctx, ContextQuery{Repo: "other-repo"}); len(got.Files) != 0 {
		t.Errorf("repo filter kept %+v", got.Files)
	}
	if got, _ := f.ctl.ContextFiles(ctx, ContextQuery{Repo: strings.ToUpper(filepath.Base(f.repo.Root))}); len(got.Files) != 2 {
		t.Errorf("repo filter (any case) = %+v", got.Files)
	}
	if got, _ := f.ctl.ContextFiles(ctx, ContextQuery{Since: time.Now().Add(time.Hour)}); len(got.Files) != 0 {
		t.Errorf("since filter kept %+v", got.Files)
	}
}
