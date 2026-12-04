package tmux

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

// The agentctl home session (`agentctl home`) holds the list pane and the
// home Claude pane. Each carries OptHome with its role, so agentctl can keep
// the home Claude out of adopt, dock agents full height beside it, and start
// a missing pane again.
const (
	OptHome        = "@agentctl_home"
	HomeRoleList   = "list"
	HomeRoleClaude = "claude"
)

// homeRole keeps only the known role values.
func homeRole(s string) string {
	if s == HomeRoleList || s == HomeRoleClaude {
		return s
	}
	return ""
}

// SplitPaneSpec describes a new pane under (or, with Above, over) Target,
// running Argv in Dir.
type SplitPaneSpec struct {
	Target string // "%N"
	Dir    string // absolute start directory (format-escaped)
	Above  bool
	Env    []string // KEY=VALUE pairs passed with -e (panes get the server's environment, not the client's)
	Argv   []string // >= 2 elements so tmux execs it directly (never sh -c)
}

// SplitPaneCommand builds the split-window that adds the pane and prints its
// id. -d keeps Target active.
func SplitPaneCommand(spec SplitPaneSpec) ([]string, error) {
	if !isTmuxID(spec.Target, '%') {
		return nil, fmt.Errorf("tmux: invalid pane id %q", spec.Target)
	}
	if spec.Dir == "" || !filepath.IsAbs(spec.Dir) {
		return nil, fmt.Errorf("tmux: start directory %q is not absolute", spec.Dir)
	}
	if len(spec.Argv) < 2 {
		return nil, errors.New("tmux: command needs at least 2 argv elements (a single element would run through sh -c)")
	}
	for _, a := range spec.Argv {
		if strings.IndexByte(a, 0) >= 0 {
			return nil, errors.New("tmux: argv element contains NUL")
		}
	}
	cmd := []string{"split-window", "-v"}
	if spec.Above {
		cmd = append(cmd, "-b")
	}
	cmd = append(cmd, "-d", "-l", "50%", "-t", spec.Target, "-c", EscapeFormat(spec.Dir), "-P", "-F", "#{pane_id}")
	for _, kv := range spec.Env {
		if k, _, ok := strings.Cut(kv, "="); !ok || k == "" || strings.IndexByte(kv, 0) >= 0 {
			return nil, fmt.Errorf("tmux: invalid environment entry %q", kv)
		}
		cmd = append(cmd, "-e", kv)
	}
	cmd = append(cmd, "--")
	return append(cmd, spec.Argv...), nil
}

// SplitPane adds the pane and returns its id.
func (c Client) SplitPane(ctx context.Context, spec SplitPaneSpec) (string, error) {
	cmd, err := SplitPaneCommand(spec)
	if err != nil {
		return "", err
	}
	res, err := c.run(ctx, nil, cmd)
	if err != nil {
		return "", err
	}
	pane := strings.TrimSpace(string(res.Stdout))
	if !isTmuxID(pane, '%') {
		return "", fmt.Errorf("tmux: unexpected split-window output %q", pane)
	}
	return pane, nil
}

// SetPaneOption sets a pane option on pane.
func (c Client) SetPaneOption(ctx context.Context, pane, name, value string) error {
	return c.setOption(ctx, "-p", pane, name, value)
}

// SetWindowOption sets a window option on target's window.
func (c Client) SetWindowOption(ctx context.Context, target, name, value string) error {
	return c.setOption(ctx, "-w", target, name, value)
}

func (c Client) setOption(ctx context.Context, scope, target, name, value string) error {
	if !isTmuxID(target, '%') {
		return fmt.Errorf("tmux: invalid pane id %q", target)
	}
	if name == "" || strings.IndexByte(name+value, 0) >= 0 {
		return errors.New("tmux: invalid option name or value")
	}
	_, err := c.run(ctx, nil, []string{"set-option", scope, "-t", target, name, value})
	return err
}
