package controller

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jffypak/agentctl/internal/tmux"
)

// TestAdoptSkipsAndRefusesHomePanes: a pane with a home role, and any pane
// in the agentctl-home session (its role may not be set yet), is never a
// candidate, is refused by a direct adopt, and is left alone by auto-adopt.
func TestAdoptSkipsAndRefusesHomePanes(t *testing.T) {
	t.Parallel()
	f := newAdoptFixture(t)
	ctx := context.Background()
	tagged := f.userPane(t, "work", f.repo.Root, "/bin/sleep", "600")
	f.srv.Run(t, "set-option", "-p", "-t", tagged.PaneID, tmux.OptHome, tmux.HomeRoleClaude)
	named := f.userPane(t, HomeSession, f.repo.Root, "/bin/sleep", "600")

	for _, q := range []CandidateQuery{{}, {All: true}} {
		list, err := f.ctl.ListAdoptCandidates(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range list.Panes {
			if p.PaneID == tagged.PaneID || p.PaneID == named.PaneID {
				t.Fatalf("query %+v lists home pane %s", q, p.PaneID)
			}
		}
	}
	for _, pane := range []string{tagged.PaneID, named.PaneID} {
		_, err := f.ctl.Adopt(ctx, AdoptRequest{PaneID: pane, Name: "x"})
		if !errors.Is(err, ErrHomePane) || !strings.Contains(err.Error(), "home Claude") {
			t.Fatalf("Adopt(%s) = %v, want ErrHomePane", pane, err)
		}
	}
	before := count(t, f.ctl, "tasks")
	if _, err := f.ctl.AutoAdopt(ctx); err != nil {
		t.Fatal(err)
	}
	if got := count(t, f.ctl, "tasks"); got != before {
		t.Fatalf("AutoAdopt registered %d tasks", got-before)
	}
}
