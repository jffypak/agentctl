package controller

import (
	"context"
	"strconv"
	"testing"

	"github.com/jffypak/agentctl/internal/tmux"
)

// TestDockFullHeightOnlyInHomeWindow: beside a home Claude pane the docked
// agent spans the whole window height; in any other dashboard window it
// keeps the old split, next to the list pane only.
func TestDockFullHeightOnlyInHomeWindow(t *testing.T) {
	t.Parallel()
	f := newFixture(t, sleepAgent)
	piNewTask(t, f.ctl, f.repo, "demo")
	ctx := context.Background()
	num := func(pane, format string) int {
		n, err := strconv.Atoi(f.srv.Run(t, "display-message", "-p", "-t", pane, format))
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	agent := piSession(t, f.ctl, "demo").Identity.PaneID

	for _, tc := range []struct {
		name string
		home bool
	}{{"home", true}, {"plain", false}} {
		f.srv.Run(t, "new-session", "-d", "-s", "dash-"+tc.name, "-x", "200", "-y", "50", "--", "sleep", "3600")
		host := f.srv.Run(t, "display-message", "-p", "-t", "=dash-"+tc.name+":", "#{pane_id}")
		lower := f.srv.Run(t, "split-window", "-v", "-d", "-t", host, "-P", "-F", "#{pane_id}", "--", "sleep", "3600")
		if tc.home {
			f.srv.Run(t, "set-option", "-p", "-t", lower, tmux.OptHome, tmux.HomeRoleClaude)
		}
		ctl := openController(t, f.env.With("TMUX="+f.srv.Socket+",1,0", "TMUX_PANE="+host))
		if _, err := ctl.Dock(ctx, "demo"); err != nil {
			t.Fatalf("%s: Dock: %v", tc.name, err)
		}
		h, wh := num(agent, "#{pane_height}"), num(agent, "#{window_height}")
		if tc.home && h != wh {
			t.Fatalf("home window: agent height %d, window height %d", h, wh)
		}
		if !tc.home && h >= wh {
			t.Fatalf("plain window: agent height %d, want less than the window height %d", h, wh)
		}
		if err := ctl.Undock(ctx); err != nil {
			t.Fatal(err)
		}
	}
}
