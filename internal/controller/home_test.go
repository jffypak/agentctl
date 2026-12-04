package controller

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jffypak/agentctl/internal/adapter/claude"
	"github.com/jffypak/agentctl/internal/testenv"
	"github.com/jffypak/agentctl/internal/tmux"
)

// homeFixture: an isolated tmux server, a fake claude that records its argv
// and sleeps, a fake agentctl (the list pane) that sleeps, and an archive
// directory that does not exist yet.
type homeFixture struct {
	srv     *testenv.TmuxServer
	env     testenv.Env
	archive string
	argv    string // file the fake claude writes its argv to
	envFile string // file the fake claude writes $AGENTCTL_HOME and $AGENTCTL_ARCHIVE_DIR to
	home    string // the controller's AGENTCTL_HOME (not the tmux server's)
	ctl     *Controller
}

func newHomeFixture(t *testing.T) *homeFixture {
	t.Helper()
	base := testenv.NewEnv(t)
	srv := testenv.NewTmuxServer(t, base)
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := &homeFixture{srv: srv, archive: filepath.Join(dir, "arch"), argv: filepath.Join(dir, "argv")}
	fakeAgentctl := filepath.Join(dir, "agentctl")
	if err := os.WriteFile(fakeAgentctl, []byte("#!/bin/sh\nexec sleep 600\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	f.envFile = filepath.Join(dir, "env")
	// the controller's AGENTCTL_HOME differs from the tmux server's, as when
	// the shell sets it and the server was started without it
	f.home = filepath.Join(dir, "home")
	f.env = agentEnv(srv.Env, []string{"sh", "-c", `printf '%s\n' "$AGENTCTL_HOME" "$AGENTCTL_ARCHIVE_DIR" > ` + f.envFile +
		`; printf '%s\n' "$@" > ` + f.argv + `; exec sleep 600`, "agent"}).
		With("TMUX="+srv.Socket+",1,0", "AGENTCTL_ARCHIVE_DIR="+f.archive, "AGENTCTL_HOME="+f.home)
	f.ctl = f.open(t, f.env, fakeAgentctl)
	return f
}

func (f *homeFixture) open(t *testing.T, env testenv.Env, agentctlPath string) *Controller {
	t.Helper()
	c, err := Open(context.Background(), Config{Environ: env.Strings(), AgentctlPath: agentctlPath})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func (f *homeFixture) top(t *testing.T, pane string) int {
	t.Helper()
	n, err := strconv.Atoi(f.srv.Run(t, "display-message", "-p", "-t", pane, "#{pane_top}"))
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// quit ends the pane's program, as when the user quits it, and waits until
// tmux closes the pane (the home window has remain-on-exit off).
func (f *homeFixture) quit(t *testing.T, pane string) {
	t.Helper()
	pid, err := strconv.Atoi(f.srv.Run(t, "display-message", "-p", "-t", pane, "#{pane_pid}"))
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Kill(pid, syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if !testenv.Eventually(10*time.Second, func() (bool, string) {
		out := f.srv.Run(t, "list-panes", "-s", "-t", "="+HomeSession, "-F", "#{pane_id}")
		return !strings.Contains(out+"\n", pane+"\n"), out
	}) {
		t.Fatalf("pane %s did not close", pane)
	}
}

// homePanes maps role to pane id for the live panes of the home session.
func (f *homeFixture) homePanes(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, line := range strings.Split(f.srv.Run(t, "list-panes", "-s", "-t", "="+HomeSession, "-F", "#{pane_id} #{@agentctl_home}"), "\n") {
		id, role, _ := strings.Cut(line, " ")
		out[role] = id
	}
	return out
}

func TestEnsureHomeCreatesLayout(t *testing.T) {
	t.Parallel()
	f := newHomeFixture(t)
	res, err := f.ctl.EnsureHome(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	panes := f.homePanes(t)
	if !res.Created || len(panes) != 2 || panes[tmux.HomeRoleList] != res.ListPane || panes[tmux.HomeRoleClaude] != res.ClaudePane {
		t.Fatalf("res = %+v, panes = %v", res, panes)
	}
	if f.top(t, res.ListPane) >= f.top(t, res.ClaudePane) {
		t.Fatal("the list pane is not above the home Claude")
	}
	if got := f.srv.Run(t, "display-message", "-p", "-t", res.ClaudePane, "#{pane_current_path}"); got != f.archive {
		t.Fatalf("home Claude dir = %q, want %q", got, f.archive)
	}
	if fi, err := os.Stat(f.archive); err != nil || fi.Mode().Perm() != 0o700 {
		t.Fatalf("archive = %v, %v", fi, err)
	}
	if got := f.srv.Run(t, "show-options", "-w", "-v", "-t", res.ListPane, "remain-on-exit"); got != "off" {
		t.Fatalf("remain-on-exit = %q", got)
	}
	settings := claude.HomeSettingsPath(f.ctl.Paths().Home)
	var argv string
	if !testenv.Eventually(10*time.Second, func() (bool, string) {
		b, err := os.ReadFile(f.argv)
		argv = string(b)
		return err == nil && strings.Contains(argv, "read-only"), argv
	}) {
		t.Fatalf("the fake claude did not record its argv: %q", argv)
	}
	if env, _ := os.ReadFile(f.envFile); string(env) != f.home+"\n"+f.archive+"\n" {
		t.Fatalf("home Claude env = %q, want AGENTCTL_HOME %s and AGENTCTL_ARCHIVE_DIR %s", env, f.home, f.archive)
	}
	lines := strings.Split(argv, "\n")
	if lines[0] != "--settings" || lines[1] != settings || lines[2] != "--append-system-prompt" {
		t.Fatalf("argv = %q", lines[:3])
	}
}

func TestEnsureHomeIsIdempotent(t *testing.T) {
	t.Parallel()
	f := newHomeFixture(t)
	first, err := f.ctl.EnsureHome(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	again, err := f.ctl.EnsureHome(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if again.Created || len(again.Started) != 0 || again.ListPane != first.ListPane || again.ClaudePane != first.ClaudePane {
		t.Fatalf("second call = %+v, first = %+v", again, first)
	}
	if n := len(f.homePanes(t)); n != 2 {
		t.Fatalf("%d panes after the second call", n)
	}
}

func TestEnsureHomeRestartsMissingPane(t *testing.T) {
	t.Parallel()
	f := newHomeFixture(t)
	ctx := context.Background()
	first, err := f.ctl.EnsureHome(ctx)
	if err != nil {
		t.Fatal(err)
	}
	f.quit(t, first.ClaudePane)
	res, err := f.ctl.EnsureHome(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(res.Started, []string{tmux.HomeRoleClaude}) || res.ListPane != first.ListPane || res.ClaudePane == first.ClaudePane {
		t.Fatalf("after the Claude pane closed: %+v", res)
	}
	f.quit(t, res.ListPane)
	res2, err := f.ctl.EnsureHome(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(res2.Started, []string{tmux.HomeRoleList}) || res2.ClaudePane != res.ClaudePane {
		t.Fatalf("after the list pane closed: %+v", res2)
	}
	if f.top(t, res2.ListPane) >= f.top(t, res2.ClaudePane) {
		t.Fatal("the restarted list pane is not above the home Claude")
	}
	if n := len(f.homePanes(t)); n != 2 {
		t.Fatalf("%d panes, want 2", n)
	}
}

func TestEnsureHomeRefusesForeignSession(t *testing.T) {
	t.Parallel()
	f := newHomeFixture(t)
	f.srv.Run(t, "new-session", "-d", "-s", HomeSession, "--", "sleep", "600")
	if _, err := f.ctl.EnsureHome(context.Background()); !errors.Is(err, ErrHomeSessionTaken) {
		t.Fatalf("err = %v, want ErrHomeSessionTaken", err)
	}
}

func TestEnsureHomeOutsideTmux(t *testing.T) {
	t.Parallel()
	f := newHomeFixture(t)
	ctl := f.open(t, f.env.Without("TMUX"), "/opt/agentctl/bin/agentctl")
	_, err := ctl.EnsureHome(context.Background())
	if !errors.Is(err, ErrNotInTmux) || !strings.Contains(err.Error(), "runs inside tmux") {
		t.Fatalf("err = %v, want ErrNotInTmux", err)
	}
	if _, err := os.Stat(claude.HomeSettingsPath(ctl.Paths().Home)); !os.IsNotExist(err) {
		t.Fatalf("settings file: %v, want none", err)
	}
	if err := ctl.SwitchHome(context.Background()); !errors.Is(err, ErrNotInTmux) {
		t.Fatalf("SwitchHome = %v, want ErrNotInTmux", err)
	}
}

// TestEnsureHomeSendsDockedAgentsHome: when both home panes are gone but an
// agent is still docked in the home window (the list died without its
// undock), agentctl home sends the agent back to its own session, removes
// the placeholder, and builds the home session again. It never leaves the
// user with "kill the session" while an agent lives there.
func TestEnsureHomeSendsDockedAgentsHome(t *testing.T) {
	t.Parallel()
	fx := newFixture(t, sleepAgent)
	piNewTask(t, fx.ctl, fx.repo, "demo")
	agent := piSession(t, fx.ctl, "demo").Identity.PaneID
	ctx := context.Background()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	fake := filepath.Join(dir, "agentctl")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\nexec sleep 600\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	f := &homeFixture{srv: fx.srv, archive: filepath.Join(dir, "arch"),
		env: fx.env.With("TMUX="+fx.srv.Socket+",1,0", "AGENTCTL_ARCHIVE_DIR="+filepath.Join(dir, "arch"))}
	f.ctl = f.open(t, f.env, fake)
	first, err := f.ctl.EnsureHome(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.open(t, f.env.With("TMUX_PANE="+first.ListPane), fake).Dock(ctx, "demo"); err != nil {
		t.Fatal(err)
	}
	sessionOf := func(pane string) string {
		return fx.srv.Run(t, "display-message", "-p", "-t", pane, "#{session_name}")
	}
	if sessionOf(agent) != HomeSession {
		t.Fatalf("agent is in %s after the dock", sessionOf(agent))
	}
	f.quit(t, first.ListPane)
	f.quit(t, first.ClaudePane)

	res, err := f.ctl.EnsureHome(ctx)
	if err != nil {
		t.Fatalf("EnsureHome with a docked agent left: %v", err)
	}
	if !res.Created || sessionOf(agent) != "jpark-demo" {
		t.Fatalf("res = %+v, agent in %s", res, sessionOf(agent))
	}
	for _, line := range strings.Split(fx.srv.Run(t, "list-panes", "-a", "-F", "#{pane_id} #{@agentctl_placeholder}"), "\n") {
		if strings.HasSuffix(line, " 1") {
			t.Fatalf("placeholder left: %s", line)
		}
	}
	if n := len(f.homePanes(t)); n != 2 {
		t.Fatalf("%d home panes, want 2", n)
	}
}
