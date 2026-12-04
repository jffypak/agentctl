package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/jffypak/agentctl/internal/controller"
)

// cmdHome: `agentctl home` makes sure the agentctl-home tmux session exists
// (the list on top, the read-only home Claude under it, agents docked on
// the right) and moves the user's client there. A missing pane is started
// again. When the switch fails (no tmux client) the session still exists,
// so the command says how to open it and succeeds.
func cmdHome(ctx context.Context, sys *system, args []string) int {
	fs := newFlagSet(sys, "home")
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return flagExit(err)
	}
	if len(pos) != 0 {
		return sys.usageError("home", "usage: agentctl home")
	}
	ctl, err := sys.openController(ctx)
	if err != nil {
		return sys.fail(err)
	}
	defer ctl.Close()
	res, err := ctl.EnsureHome(ctx)
	if err != nil {
		return sys.fail(err)
	}
	switch {
	case res.Created:
		fmt.Fprintf(sys.stdout, "created %s: list %s, home Claude %s\n", controller.HomeSession, res.ListPane, res.ClaudePane)
	case len(res.Started) > 0:
		fmt.Fprintf(sys.stdout, "started again in %s: %s\n", controller.HomeSession, strings.Join(res.Started, ", "))
	}
	if err := ctl.SwitchHome(ctx); err != nil {
		fmt.Fprintf(sys.stdout, "open it with: tmux switch-client -t %s\n", controller.HomeSession)
	}
	return exitOK
}
