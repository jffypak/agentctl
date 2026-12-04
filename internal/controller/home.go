package controller

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/jffypak/agentctl/internal/adapter/claude"
	"github.com/jffypak/agentctl/internal/paths"
	"github.com/jffypak/agentctl/internal/tmux"
)

// HomeSession is the tmux session `agentctl home` builds: the list pane, the
// home Claude pane under it, and the docked agent on the right. It does not
// use claude.SessionPrefix, so a task named "home" cannot clash with it.
const HomeSession = "agentctl-home"

// Home error kinds (errors.Is).
var (
	// ErrHomePane: the pane is part of the home session; it is not a task.
	ErrHomePane = errors.New("home pane")
	// ErrNotInTmux: the command needs $TMUX.
	ErrNotInTmux = errors.New("not in tmux")
	// ErrHomeSessionTaken: a session named HomeSession exists without home panes.
	ErrHomeSessionTaken = errors.New("home session name taken")
)

// isHomePane reports a pane that adopt must never register: one with a home
// role, or any pane of the home session. The session name closes the gap
// between the home Claude's start and the moment its role is set. Panes
// already registered (agents docked in the home window) are excluded before
// this check.
func isHomePane(p tmux.Pane) bool {
	return p.HomeRole != "" || p.SessionName == HomeSession
}

// HomeResult says what EnsureHome did.
type HomeResult struct {
	Created    bool     // the session was new
	Started    []string // roles started again in an existing session (tmux.HomeRoleList, tmux.HomeRoleClaude)
	ListPane   string
	ClaudePane string
}

// EnsureHome makes sure the home session exists with its two panes: the
// agentctl list (`agentctl tui --split`) on top and the home Claude under
// it, both in the agent archive directory. In an existing session it starts
// only the pane that is gone. Panes close when their program exits
// (remain-on-exit off), so a missing pane is simply absent.
func (c *Controller) EnsureHome(ctx context.Context) (HomeResult, error) {
	socket, err := c.homeSocket()
	if err != nil {
		return HomeResult{}, err
	}
	if err := c.requireTmux(); err != nil {
		return HomeResult{}, err
	}
	argv, err := c.agentCommand(claude.Name)
	if err != nil {
		return HomeResult{}, err
	}
	resolved, err := c.lookPath(argv[0])
	if err != nil {
		_, _, hint := agentCmdEnv(claude.Name)
		return HomeResult{}, userErr(ErrAgentMissing, err, "agent command %q not found on PATH (%s)", argv[0], hint)
	}
	archive := c.paths.ContextArchive
	if err := os.MkdirAll(archive, 0o700); err != nil {
		return HomeResult{}, fmt.Errorf("cannot create the agent archive %s: %w", archive, err)
	}
	adapter, ok := c.agents[claude.Name].(*claude.Adapter)
	if !ok {
		return HomeResult{}, errors.New("controller: the claude adapter is missing")
	}
	settings, err := adapter.EnsureHomeSettings(c.paths.Home, archive)
	if err != nil {
		return HomeResult{}, err
	}
	// tmux panes get the server's environment, not ours: pass the home and
	// the archive, as task launches do (claude/start.go)
	env := []string{paths.EnvHome + "=" + c.paths.Home, paths.EnvArchive + "=" + archive}
	listArgv := []string{c.agentctlPath, "tui", "--split"}
	claudeArgv := claude.HomeLaunchArgv(append([]string{resolved}, argv[1:]...), settings, claude.HomeBrief(c.agentctlPath))

	cl := c.tmuxClient(socket)
	exists, err := cl.HasSession(ctx, HomeSession)
	if err != nil {
		return HomeResult{}, err
	}
	var res HomeResult
	start := func(role string, spec tmux.SplitPaneSpec) (string, error) {
		pane, err := cl.SplitPane(ctx, spec)
		if err == nil {
			err = cl.SetPaneOption(ctx, pane, tmux.OptHome, role)
		}
		return pane, err
	}
	if !exists {
		created, err := cl.NewSession(ctx, tmux.NewSessionSpec{Name: HomeSession, Dir: archive, Env: env, Argv: listArgv})
		if err != nil {
			return HomeResult{}, err
		}
		res = HomeResult{Created: true, ListPane: created.PaneID}
		if err := cl.SetWindowOption(ctx, created.PaneID, "remain-on-exit", "off"); err != nil {
			return res, err
		}
		if err := cl.SetPaneOption(ctx, created.PaneID, tmux.OptHome, tmux.HomeRoleList); err != nil {
			return res, err
		}
		res.ClaudePane, err = start(tmux.HomeRoleClaude, tmux.SplitPaneSpec{Target: created.PaneID, Dir: archive, Env: env, Argv: claudeArgv})
		return res, err
	}

	snap, err := cl.Snapshot(ctx)
	if err != nil {
		return HomeResult{}, err
	}
	for _, p := range snap.Panes {
		if p.SessionName != HomeSession || p.Dead {
			continue
		}
		switch {
		case p.HomeRole == tmux.HomeRoleList && res.ListPane == "":
			res.ListPane = p.PaneID
		case p.HomeRole == tmux.HomeRoleClaude && res.ClaudePane == "":
			res.ClaudePane = p.PaneID
		}
	}
	switch {
	case res.ListPane == "" && res.ClaudePane == "":
		return HomeResult{}, userErr(ErrHomeSessionTaken, nil,
			"tmux session %s exists but has no agentctl home panes (rename or kill it, then retry)", HomeSession)
	case res.ClaudePane == "":
		res.ClaudePane, err = start(tmux.HomeRoleClaude, tmux.SplitPaneSpec{Target: res.ListPane, Dir: archive, Env: env, Argv: claudeArgv})
		res.Started = append(res.Started, tmux.HomeRoleClaude)
	case res.ListPane == "":
		res.ListPane, err = start(tmux.HomeRoleList, tmux.SplitPaneSpec{Target: res.ClaudePane, Dir: archive, Above: true, Env: env, Argv: listArgv})
		res.Started = append(res.Started, tmux.HomeRoleList)
	}
	return res, err
}

// SwitchHome moves the user's tmux client to the home session.
func (c *Controller) SwitchHome(ctx context.Context) error {
	socket, err := c.homeSocket()
	if err != nil {
		return err
	}
	return c.tmuxClient(socket).SwitchClient(ctx, "="+HomeSession+":")
}

func (c *Controller) homeSocket() (string, error) {
	if s := tmux.SocketFromTMUX(c.Getenv("TMUX")); s != "" {
		return s, nil
	}
	return "", userErr(ErrNotInTmux, nil, "agentctl home runs inside tmux (start tmux, then run agentctl home)")
}
