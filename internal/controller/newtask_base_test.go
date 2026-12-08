package controller

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jffypak/agentctl/internal/domain"
	"github.com/jffypak/agentctl/internal/testenv"
)

// originFixture is a fixture whose repo is a clone of origin, with origin
// one commit ahead of the clone's main (the stale-checkout case).
type originFixture struct {
	*fixture
	origin *testenv.Repo
	local  string // the clone's main sha
	remote string // origin's main sha
}

func newOriginFixture(t *testing.T, tun Tunables) *originFixture {
	t.Helper()
	base := testenv.NewEnv(t)
	srv := testenv.NewTmuxServer(t, base)
	env := agentEnv(srv.Env, sleepAgent)
	clone, origin := testenv.TempRepoWithOrigin(t, env)
	origin.Commit(t, "new.txt", "n", "origin moves")
	f := &originFixture{
		fixture: &fixture{env: env, srv: srv, repo: clone, ctl: piOpen(t, env, tun, nil)},
		origin:  origin, local: clone.HeadSHA(t), remote: origin.HeadSHA(t),
	}
	return f
}

// TestNewTaskBranchesFromFetchedDefaultBranch: the task starts at origin's
// main, not the stale local main, and its branch tracks nothing.
func TestNewTaskBranchesFromFetchedDefaultBranch(t *testing.T) {
	t.Parallel()
	f := newOriginFixture(t, Tunables{})
	ctx := context.Background()
	res, err := f.ctl.NewTask(ctx, NewTaskRequest{Name: "demo", Goal: "g", Cwd: f.repo.Root})
	if err != nil {
		t.Fatal(err)
	}
	if res.BaseRef != "origin/main" || res.BaseSHA != f.remote || res.Warning != "" {
		t.Fatalf("result = %+v, want base origin/main @ %s and no warning", res, f.remote)
	}
	wt := filepath.Join(f.repo.WorktreesDir(), "demo")
	if got := testenv.GitIn(t, f.env, wt, "rev-parse", "HEAD"); got != f.remote {
		t.Fatalf("worktree HEAD = %q, want origin's %q", got, f.remote)
	}
	if got := f.repo.HeadSHA(t); got != f.local {
		t.Fatalf("local main moved to %q", got)
	}
	if got := f.repo.Git(t, "for-each-ref", "--format=%(upstream)", "refs/heads/jpark/demo"); got != "" {
		t.Fatalf("jpark/demo tracks %q", got)
	}
	task, err := f.ctl.store.Tasks().Get(ctx, "demo")
	if err != nil || task.BaseRef != "origin/main" || task.BaseSHA != f.remote {
		t.Fatalf("task row = %+v %v", task, err)
	}
	if ev := piEvents(t, f.ctl, "demo", domain.EventTaskCreated); len(ev) != 1 || ev[0]["base_ref"] != "origin/main" || ev[0]["base_sha"] != f.remote {
		t.Fatalf("task.created = %v", ev)
	}
}

func TestNewTaskFromHeadSkipsTheFetch(t *testing.T) {
	t.Parallel()
	f := newOriginFixture(t, Tunables{})
	before := f.repo.Git(t, "rev-parse", "refs/remotes/origin/main")
	res, err := f.ctl.NewTask(context.Background(), NewTaskRequest{Name: "demo", Goal: "g", Cwd: f.repo.Root, FromHead: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.BaseRef != "main" || res.BaseSHA != f.local || res.Warning != "" {
		t.Fatalf("result = %+v, want base main @ %s", res, f.local)
	}
	if got := f.repo.Git(t, "rev-parse", "refs/remotes/origin/main"); got != before {
		t.Fatal("FromHead fetched origin")
	}
}

func TestNewTaskFetchFailureFallsBackToHeadWithWarning(t *testing.T) {
	t.Parallel()
	f := newOriginFixture(t, Tunables{})
	f.repo.Git(t, "remote", "set-url", "origin", filepath.Join(t.TempDir(), "missing"))
	res, err := f.ctl.NewTask(context.Background(), NewTaskRequest{Name: "demo", Goal: "g", Cwd: f.repo.Root})
	if err != nil {
		t.Fatal(err)
	}
	want := "git fetch origin main failed"
	if res.BaseRef != "main" || res.BaseSHA != f.local || !strings.Contains(res.Warning, want) ||
		!strings.Contains(res.Warning, "branched from local main @ "+f.local[:7]) || strings.Contains(res.Warning, "\n") {
		t.Fatalf("result = %+v, want local base and a one-line warning with %q", res, want)
	}
}

func TestNewTaskFetchTimeoutFallsBackToHead(t *testing.T) {
	t.Parallel()
	f := newOriginFixture(t, Tunables{FetchTimeout: 300 * time.Millisecond})
	f.repo.Git(t, "config", "protocol.ext.allow", "always")
	f.repo.Git(t, "remote", "set-url", "origin", "ext::sleep 30")
	start := time.Now()
	res, err := f.ctl.NewTask(context.Background(), NewTaskRequest{Name: "demo", Goal: "g", Cwd: f.repo.Root})
	if err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 10*time.Second {
		t.Fatalf("NewTask took %v with a 300ms fetch timeout", d)
	}
	if res.BaseSHA != f.local || !strings.Contains(res.Warning, "git fetch origin main timed out after 300ms") {
		t.Fatalf("result = %+v", res)
	}
}

func TestNewTaskWithoutOriginHeadWarns(t *testing.T) {
	t.Parallel()
	f := newOriginFixture(t, Tunables{})
	f.repo.UnsetRemoteHead(t, "origin")
	res, err := f.ctl.NewTask(context.Background(), NewTaskRequest{Name: "demo", Goal: "g", Cwd: f.repo.Root})
	if err != nil {
		t.Fatal(err)
	}
	if res.BaseRef != "main" || res.BaseSHA != f.local || !strings.Contains(res.Warning, "git remote set-head origin --auto") {
		t.Fatalf("result = %+v", res)
	}
}

func TestNewTaskCodexUsesTheFetchedBase(t *testing.T) {
	t.Parallel()
	f := newOriginFixture(t, Tunables{})
	env := codexEnv(f.env, sleepAgent)
	ctl := openController(t, env)
	res, err := ctl.NewTask(context.Background(), NewTaskRequest{Name: "cx", Goal: "g", Cwd: f.repo.Root, Agent: "codex"})
	if err != nil {
		t.Fatal(err)
	}
	if res.BaseRef != "origin/main" || res.BaseSHA != f.remote {
		t.Fatalf("codex result = %+v, want base origin/main @ %s", res, f.remote)
	}
}

// TestNewTaskFetchTimeoutDefault pins the 10s default.
func TestNewTaskFetchTimeoutDefault(t *testing.T) {
	if d := DefaultTunables().FetchTimeout; d != 10*time.Second {
		t.Fatalf("FetchTimeout default = %v", d)
	}
	if got := (Tunables{}).withDefaults().FetchTimeout; got != 10*time.Second {
		t.Fatalf("withDefaults FetchTimeout = %v", got)
	}
}
