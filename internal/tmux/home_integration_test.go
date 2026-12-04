package tmux_test

import (
	"context"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/jffypak/agentctl/internal/testenv"
	"github.com/jffypak/agentctl/internal/tmux"
)

// TestHomeLayoutIntegration: a pane split under the host carries its home
// role in window listings and snapshots, and a full-height placeholder spans
// the whole window, not only the host's height.
func TestHomeLayoutIntegration(t *testing.T) {
	t.Parallel()
	env := testenv.NewEnv(t)
	srv := testenv.NewTmuxServer(t, env)
	ctx := context.Background()
	cl := srv.Client()
	srv.Run(t, "new-session", "-d", "-s", "dash", "-x", "200", "-y", "50", "--", "sleep", "3600")
	host := srv.Run(t, "display-message", "-p", "-t", "=dash:", "#{pane_id}")
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	num := func(pane, format string) int {
		n, err := strconv.Atoi(srv.Run(t, "display-message", "-p", "-t", pane, format))
		if err != nil {
			t.Fatal(err)
		}
		return n
	}

	below, err := cl.SplitPane(ctx, tmux.SplitPaneSpec{Target: host, Dir: dir, Argv: []string{"sleep", "3600"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := cl.SetPaneOption(ctx, below, tmux.OptHome, tmux.HomeRoleClaude); err != nil {
		t.Fatal(err)
	}
	slot, err := cl.SplitPlaceholder(ctx, host, "p", true)
	if err != nil {
		t.Fatal(err)
	}
	if h, wh := num(slot, "#{pane_height}"), num(slot, "#{window_height}"); h != wh {
		t.Fatalf("placeholder height %d, window height %d", h, wh)
	}
	if num(below, "#{pane_top}") <= num(host, "#{pane_top}") {
		t.Fatal("the split pane is not under the host")
	}
	if got := srv.Run(t, "display-message", "-p", "-t", below, "#{pane_current_path}"); got != dir {
		t.Fatalf("split pane dir = %q, want %q", got, dir)
	}

	panes, err := cl.WindowPanes(ctx, host)
	if err != nil || len(panes) != 3 {
		t.Fatalf("WindowPanes = %+v, %v", panes, err)
	}
	for _, p := range panes {
		if want := map[bool]string{true: tmux.HomeRoleClaude, false: ""}[p.PaneID == below]; p.HomeRole != want {
			t.Fatalf("WindowPanes = %+v", panes)
		}
	}
	snap, err := cl.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if p, ok := snap.Find(below); !ok || p.HomeRole != tmux.HomeRoleClaude || p.SessionName != "dash" || p.CurrentPath != dir {
		t.Fatalf("snapshot pane = %+v, %v", p, ok)
	}
	if p, _ := snap.Find(host); p.HomeRole != "" {
		t.Fatalf("host pane = %+v", p)
	}
}

// TestHasSessionOnEmptyServer: a running server with no sessions answers
// has-session with "no current target"; that means "no such session".
func TestHasSessionOnEmptyServer(t *testing.T) {
	t.Parallel()
	env := testenv.NewEnv(t)
	srv := testenv.NewTmuxServer(t, env)
	if _, err := srv.Client().Snapshot(context.Background()); err != nil {
		t.Fatal(err)
	}
	if ok, err := srv.Client().HasSession(context.Background(), "agentctl-home"); ok || err != nil {
		t.Fatalf("HasSession = %v, %v; want false, nil", ok, err)
	}
}
