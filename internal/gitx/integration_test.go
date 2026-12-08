package gitx_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jffypak/agentctl/internal/gitx"
	"github.com/jffypak/agentctl/internal/testenv"
)

func newGit(env testenv.Env) gitx.Git { return gitx.Git{Env: env.Strings()} }

func TestMainRepoFromRootSubdirAndLinkedWorktree(t *testing.T) {
	t.Parallel()
	env := testenv.NewEnv(t)
	repo := testenv.TempRepo(t, env)
	g, ctx := newGit(env), context.Background()

	sub := filepath.Join(repo.Root, "a", "b")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	wt := filepath.Join(repo.WorktreesDir(), "linked")
	if err := g.AddWorktree(ctx, repo.Root, wt, "jpark/linked", repo.HeadSHA(t)); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{repo.Root, sub, wt} {
		info, err := g.MainRepo(ctx, dir)
		if err != nil {
			t.Fatalf("MainRepo(%s): %v", dir, err)
		}
		if info.Root != repo.Root || info.Name != "repo" {
			t.Fatalf("MainRepo(%s) = %+v, want root %s", dir, info, repo.Root)
		}
	}

	notRepo := t.TempDir()
	if _, err := g.MainRepo(ctx, notRepo); !errors.Is(err, gitx.ErrNotARepo) {
		t.Fatalf("MainRepo(non-repo) = %v, want ErrNotARepo", err)
	}
}

func TestHead(t *testing.T) {
	t.Parallel()
	env := testenv.NewEnv(t)
	repo := testenv.TempRepo(t, env)
	g, ctx := newGit(env), context.Background()
	h, err := g.Head(ctx, repo.Root)
	if err != nil || h.Ref != "main" || h.SHA != repo.HeadSHA(t) {
		t.Fatalf("Head = %+v %v", h, err)
	}
	repo.Git(t, "checkout", "-q", "--detach")
	h, err = g.Head(ctx, repo.Root)
	if err != nil || h.Ref != "HEAD" || h.SHA != repo.HeadSHA(t) {
		t.Fatalf("detached Head = %+v %v", h, err)
	}

	empty := filepath.Join(t.TempDir(), "empty")
	if err := os.MkdirAll(empty, 0o755); err != nil {
		t.Fatal(err)
	}
	testenv.GitIn(t, env, empty, "init", "-q", "-b", "main")
	if _, err := g.Head(ctx, empty); !errors.Is(err, gitx.ErrNoCommits) {
		t.Fatalf("Head(empty repo) = %v, want ErrNoCommits", err)
	}
}

func TestBranchExistsAndAddWorktree(t *testing.T) {
	t.Parallel()
	env := testenv.NewEnv(t)
	repo := testenv.TempRepo(t, env)
	g, ctx := newGit(env), context.Background()
	base := repo.HeadSHA(t)

	ok, err := g.BranchExists(ctx, repo.Root, "jpark/demo")
	if err != nil || ok {
		t.Fatalf("BranchExists before = %v %v", ok, err)
	}
	wt := filepath.Join(repo.WorktreesDir(), "demo")
	if err := g.AddWorktree(ctx, repo.Root, wt, "jpark/demo", base); err != nil {
		t.Fatal(err)
	}
	ok, err = g.BranchExists(ctx, repo.Root, "jpark/demo")
	if err != nil || !ok {
		t.Fatalf("BranchExists after = %v %v", ok, err)
	}
	if got := testenv.GitIn(t, env, wt, "rev-parse", "--abbrev-ref", "HEAD"); got != "jpark/demo" {
		t.Fatalf("worktree branch = %q", got)
	}
	if got := testenv.GitIn(t, env, wt, "rev-parse", "HEAD"); got != base {
		t.Fatalf("worktree HEAD = %q, want %q", got, base)
	}

	wts, err := g.ListWorktrees(ctx, repo.Root)
	if err != nil || len(wts) != 2 || wts[0].Path != repo.Root || wts[1].Path != wt || wts[1].Branch != "jpark/demo" {
		t.Fatalf("ListWorktrees = %+v %v", wts, err)
	}

	err = g.AddWorktree(ctx, repo.Root, filepath.Join(repo.WorktreesDir(), "other"), "jpark/demo", base)
	if !errors.Is(err, gitx.ErrBranchExists) {
		t.Fatalf("AddWorktree existing branch = %v, want ErrBranchExists", err)
	}
	occupied := filepath.Join(repo.WorktreesDir(), "occupied")
	if err := os.MkdirAll(occupied, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(occupied, "f"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	err = g.AddWorktree(ctx, repo.Root, occupied, "jpark/occupied", base)
	if !errors.Is(err, gitx.ErrWorktreePathExists) {
		t.Fatalf("AddWorktree existing path = %v, want ErrWorktreePathExists", err)
	}
}

func TestToplevelAndMergeBase(t *testing.T) {
	t.Parallel()
	env := testenv.NewEnv(t)
	repo := testenv.TempRepo(t, env)
	g, ctx := newGit(env), context.Background()
	base := repo.HeadSHA(t)
	wt := filepath.Join(repo.WorktreesDir(), "adopted")
	if err := g.AddWorktree(ctx, repo.Root, wt, "jpark/adopted", base); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(wt, "pkg")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if top, err := g.Toplevel(ctx, sub); err != nil || top != wt {
		t.Fatalf("Toplevel(%s) = %q %v, want %q", sub, top, err, wt)
	}
	if _, err := g.Toplevel(ctx, t.TempDir()); !errors.Is(err, gitx.ErrNotARepo) {
		t.Fatalf("Toplevel(non-repo) = %v", err)
	}
	// diverge: one commit on main, one on the worktree branch
	repo.WriteFile(t, "main.txt", "m")
	repo.Git(t, "add", "main.txt")
	repo.Git(t, "commit", "-q", "-m", "main moves")
	if err := os.WriteFile(filepath.Join(wt, "wt.txt"), []byte("w"), 0o644); err != nil {
		t.Fatal(err)
	}
	testenv.GitIn(t, env, wt, "add", "wt.txt")
	testenv.GitIn(t, env, wt, "commit", "-q", "-m", "branch moves")
	mb, err := g.MergeBase(ctx, wt, "HEAD", repo.HeadSHA(t))
	if err != nil || mb != base {
		t.Fatalf("MergeBase = %q %v, want %q", mb, err, base)
	}
	if _, err := g.MergeBase(ctx, wt, "HEAD", "-evil"); err == nil {
		t.Fatal("flag-like rev accepted")
	}
}

func TestRemoteDefaultBranch(t *testing.T) {
	t.Parallel()
	env := testenv.NewEnv(t)
	clone, _ := testenv.TempRepoWithOrigin(t, env)
	g, ctx := newGit(env), context.Background()
	if b, err := g.RemoteDefaultBranch(ctx, clone.Root, "origin"); err != nil || b != "main" {
		t.Fatalf("RemoteDefaultBranch = %q %v, want main", b, err)
	}
	if _, err := g.RemoteDefaultBranch(ctx, clone.Root, "upstream"); !errors.Is(err, gitx.ErrNoRemote) {
		t.Fatalf("RemoteDefaultBranch(no such remote) = %v, want ErrNoRemote", err)
	}
	if _, err := g.RemoteDefaultBranch(ctx, clone.Root, "-evil"); err == nil || errors.Is(err, gitx.ErrNoRemote) {
		t.Fatalf("flag-like remote = %v, want a validation error", err)
	}
	clone.UnsetRemoteHead(t, "origin")
	if _, err := g.RemoteDefaultBranch(ctx, clone.Root, "origin"); !errors.Is(err, gitx.ErrNoRemoteHead) {
		t.Fatalf("RemoteDefaultBranch(no origin/HEAD) = %v, want ErrNoRemoteHead", err)
	}

	plain := testenv.TempRepo(t, env)
	if _, err := g.RemoteDefaultBranch(ctx, plain.Root, "origin"); !errors.Is(err, gitx.ErrNoRemote) {
		t.Fatalf("RemoteDefaultBranch(no origin) = %v, want ErrNoRemote", err)
	}
}

func TestFetchBranchUpdatesOnlyTheRemoteTrackingRef(t *testing.T) {
	t.Parallel()
	env := testenv.NewEnv(t)
	clone, origin := testenv.TempRepoWithOrigin(t, env)
	g, ctx := newGit(env), context.Background()
	local := clone.HeadSHA(t)
	origin.Commit(t, "new.txt", "n", "origin moves")
	want := origin.HeadSHA(t)

	sha, err := g.FetchBranch(ctx, clone.Root, "origin", "main")
	if err != nil || sha != want {
		t.Fatalf("FetchBranch = %q %v, want %q", sha, err, want)
	}
	if got := clone.Git(t, "rev-parse", "refs/remotes/origin/main"); got != want {
		t.Fatalf("origin/main = %q, want %q", got, want)
	}
	if got := clone.HeadSHA(t); got != local {
		t.Fatalf("local main moved to %q, want %q", got, local)
	}
	if got := clone.Git(t, "tag", "-l"); got != "" {
		t.Fatalf("tags fetched: %q", got)
	}

	clone.Git(t, "remote", "set-url", "origin", filepath.Join(t.TempDir(), "missing"))
	if _, err := g.FetchBranch(ctx, clone.Root, "origin", "main"); err == nil {
		t.Fatal("FetchBranch from a missing origin succeeded")
	}
}

// TestFetchBranchStopsAtTheDeadline: the ext:: transport runs `sleep 30`,
// which holds git's stderr pipe. Cancelling must kill the whole process
// group and not wait for the pipe to close.
func TestFetchBranchStopsAtTheDeadline(t *testing.T) {
	t.Parallel()
	env := testenv.NewEnv(t)
	clone, _ := testenv.TempRepoWithOrigin(t, env)
	g := newGit(env)
	clone.Git(t, "config", "protocol.ext.allow", "always")
	clone.Git(t, "remote", "set-url", "origin", "ext::sleep 30")
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := g.FetchBranch(ctx, clone.Root, "origin", "main")
	if err == nil {
		t.Fatal("FetchBranch from a hung remote succeeded")
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("FetchBranch returned after %v, want about 300ms", d)
	}
}

// TestAddWorktreeFromRemoteBranchDoesNotTrack: with branch.autoSetupMerge
// (git's default) a branch made from origin/main tracks it, and with
// push.default=upstream a plain push would then update main.
func TestAddWorktreeFromRemoteBranchDoesNotTrack(t *testing.T) {
	t.Parallel()
	env := testenv.NewEnv(t)
	clone, _ := testenv.TempRepoWithOrigin(t, env)
	g, ctx := newGit(env), context.Background()
	clone.Git(t, "config", "branch.autoSetupMerge", "true")
	wt := filepath.Join(clone.WorktreesDir(), "demo")
	if err := g.AddWorktree(ctx, clone.Root, wt, "jpark/demo", "origin/main"); err != nil {
		t.Fatal(err)
	}
	if got := clone.Git(t, "for-each-ref", "--format=%(upstream)", "refs/heads/jpark/demo"); got != "" {
		t.Fatalf("jpark/demo tracks %q, want no upstream", got)
	}
}
