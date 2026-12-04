package controller

import (
	"errors"

	"github.com/jffypak/agentctl/internal/tmux"
)

// HomeSession is the tmux session `agentctl home` builds: the list pane, the
// home Claude pane under it, and the docked agent on the right. It does not
// use claude.SessionPrefix, so a task named "home" cannot clash with it.
const HomeSession = "agentctl-home"

// ErrHomePane: the pane is part of the home session; it is not a task.
var ErrHomePane = errors.New("home pane")

// isHomePane reports a pane that adopt must never register: one with a home
// role, or any pane of the home session. The session name closes the gap
// between the home Claude's start and the moment its role is set. Panes
// already registered (agents docked in the home window) are excluded before
// this check.
func isHomePane(p tmux.Pane) bool {
	return p.HomeRole != "" || p.SessionName == HomeSession
}
