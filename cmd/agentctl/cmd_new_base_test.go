package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/jffypak/agentctl/internal/testenv"
)

// TestNewBranchesFromOriginAndFromHead: by default `new` bases the task on
// the fetched origin/main; --from-head keeps the local HEAD; a failed fetch
// falls back to HEAD with one warning line on stderr.
func TestNewBranchesFromOriginAndFromHead(t *testing.T) {
	t.Parallel()
	f := newCLIFixture(t)
	clone, origin := testenv.TempRepoWithOrigin(t, f.env)
	origin.Commit(t, "new.txt", "n", "origin moves")
	local, remote := clone.HeadSHA(t), origin.HeadSHA(t)

	if r := runCmd(t, f.env, clone.Root, "new", "fresh", "--goal", "g"); r.code != 0 || r.stderr != "" {
		t.Fatalf("new = %+v", r)
	}
	if r := runCmd(t, f.env, clone.Root, "new", "stacked", "--from-head", "--goal", "g"); r.code != 0 || r.stderr != "" {
		t.Fatalf("new --from-head = %+v", r)
	}
	clone.Git(t, "remote", "set-url", "origin", filepath.Join(t.TempDir(), "missing"))
	r := runCmd(t, f.env, clone.Root, "new", "offline", "--goal", "g")
	if r.code != 0 || strings.Count(r.stderr, "\n") != 1 ||
		!strings.HasPrefix(r.stderr, "agentctl: warning: git fetch origin main failed") || !strings.HasPrefix(r.stdout, "started offline · ") {
		t.Fatalf("new with a failed fetch = %+v", r)
	}

	tasks := lsTasks(t, f.env, clone.Root)
	for name, want := range map[string][2]string{
		"fresh": {"origin/main", remote}, "stacked": {"main", local}, "offline": {"main", local},
	} {
		if got := [2]string{tasks[name]["base_ref"].(string), tasks[name]["base_sha"].(string)}; got != want {
			t.Errorf("%s base = %v, want %v", name, got, want)
		}
	}
}
