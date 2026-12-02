package taskctx_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jffypak/agentctl/internal/taskctx"
	"github.com/jffypak/agentctl/internal/testenv"
)

func TestLiveListsOnlyKnownTasksWithNotes(t *testing.T) {
	home := testenv.TempHome(t)
	write(t, home, "notes", "decided: v2\n")
	write(t, home, "gone", "orphan notes\n")
	if _, err := taskctx.SessionText(home, "empty"); err != nil { // template only
		t.Fatal(err)
	}
	got, err := taskctx.Live(home, func(id string) (taskctx.Meta, bool) {
		return taskctx.Meta{Repo: "r", Branch: "jpark/" + id}, id != "gone"
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Task != "notes" || got[0].Status != taskctx.StatusLive ||
		got[0].Repo != "r" || got[0].Branch != "jpark/notes" || got[0].Path != taskctx.Path(home, "notes") {
		t.Fatalf("Live = %+v", got)
	}
}

func TestLiveWithoutATasksDirIsEmpty(t *testing.T) {
	got, err := taskctx.Live(testenv.TempHome(t), func(string) (taskctx.Meta, bool) { return taskctx.Meta{}, true })
	if err != nil || len(got) != 0 {
		t.Fatalf("Live = %+v, %v", got, err)
	}
}

func TestArchivedReadsHeadersAndOlderFiles(t *testing.T) {
	home := testenv.TempHome(t)
	write(t, home, "demo", "notes\n")
	at := time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)
	if _, err := taskctx.Archive(home, arch(home), "demo", taskctx.Meta{Repo: "myrepo", Branch: "jpark/demo", Goal: "g"}, at); err != nil {
		t.Fatal(err)
	}
	// An older archive: no header and no repo folder.
	legacy := filepath.Join(home, "context-archive")
	if err := os.MkdirAll(legacy, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "old~1700000000000.md"), []byte("# Task context: old\nx\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Not context files.
	if err := os.MkdirAll(filepath.Join(arch(home), "history"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{filepath.Join(arch(home), "current_state.md"), filepath.Join(arch(home), "myrepo", ".tmp.md"),
		filepath.Join(arch(home), "history", "2026-11-25.md")} {
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	got, err := taskctx.Archived(arch(home), legacy, filepath.Join(home, "missing"))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("Archived = %+v", got)
	}
	a, b := got[0], got[1]
	if a.Task != "demo" || a.Repo != "myrepo" || a.Branch != "jpark/demo" || a.Goal != "g" ||
		a.Status != taskctx.StatusArchived || !a.Updated.Equal(at) {
		t.Errorf("new archive = %+v", a)
	}
	if b.Task != "old" || b.Repo != "" || !b.Updated.Equal(time.UnixMilli(1700000000000)) {
		t.Errorf("old archive = %+v", b)
	}
}
