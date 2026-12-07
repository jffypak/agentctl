package controller

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jffypak/agentctl/internal/domain"
	"github.com/jffypak/agentctl/internal/store"
)

const testConversation = "0f6d3c1e-8b2a-4c55-9e41-3a7d2b9c0e11"

// saveConversation records the Claude session_id a hook would report.
func saveConversation(t *testing.T, c *Controller, sess store.Session, id string) {
	t.Helper()
	if _, err := c.store.Sessions().RecordHook(context.Background(), store.HookInput{
		SessionID: sess.ID, Event: "SessionStart", AgentSessionID: id, State: domain.StateReady,
	}); err != nil {
		t.Fatal(err)
	}
}

// TestResumeTaskAfterServerRestart is the reboot case: the tmux server is
// gone, reconcile marks the task disconnected, and resume starts
// `claude --settings <hooks> --resume <id>` in a new jpark-<task> session in
// the worktree. The old session stays disconnected; the new one is newest.
func TestResumeTaskAfterServerRestart(t *testing.T) {
	t.Parallel()
	argvFile := filepath.Join(t.TempDir(), "argv")
	recorder := []string{"sh", "-c", `for a in "$@"; do printf '%s\0' "$a"; done > "$0.tmp" && mv "$0.tmp" "$0"; exec sleep 600`, argvFile}
	f := newFixture(t, recorder)
	ctx := context.Background()
	old := piNewTask(t, f.ctl, f.repo, "demo")
	saveConversation(t, f.ctl, old, testConversation)
	readNULArgs(t, argvFile) // the first agent wrote its argv
	f.srv.Restart(t)
	piReconcile(t, f.ctl)
	if s := piSession(t, f.ctl, "demo"); s.State != domain.StateDisconnected {
		t.Fatalf("after restart: %s", s.State)
	}
	if err := os.Remove(argvFile); err != nil {
		t.Fatal(err)
	}

	res, err := f.ctl.ResumeTask(ctx, "demo")
	if err != nil {
		t.Fatal(err)
	}
	if res.FromSessionID != old.ID || res.AgentSessionID != testConversation || res.SessionName != "jpark-demo" || res.SessionID == old.ID {
		t.Fatalf("result = %+v", res)
	}
	got := readNULArgs(t, argvFile)
	want := []string{"--settings", filepath.Join(f.ctl.paths.Home, "hooks", "claude-settings.json"), "--resume", testConversation}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("agent argv = %q, want %q", got, want)
	}

	sess := piSession(t, f.ctl, "demo")
	if sess.ID != res.SessionID || sess.State != domain.StateStarting || sess.Origin != domain.OriginLaunched ||
		sess.AgentType != "claude" || sess.LastDetail != resumeDetail || sess.Identity != res.Identity {
		t.Fatalf("new session = %+v", sess)
	}
	if l, _ := f.ctl.liveSession(ctx, sess); !l.IsAlive() {
		t.Fatalf("resumed pane liveness = %v", l)
	}
	pane, ok := f.srv.Snapshot(t).Find(sess.Identity.PaneID)
	if !ok || pane.CurrentPath != res.Worktree || pane.SessionName != "jpark-demo" {
		t.Fatalf("resumed pane = %+v (found %v), want cwd %s", pane, ok, res.Worktree)
	}
	if got := f.srv.Run(t, "show-environment", "-t", sess.Identity.SessionID, "AGENTCTL_TASK_ID"); got != "AGENTCTL_TASK_ID=demo" {
		t.Fatalf("task env = %q", got)
	}
	if prev, err := f.ctl.store.Sessions().Get(ctx, old.ID); err != nil || prev.State != domain.StateDisconnected {
		t.Fatalf("old session = %+v, %v; want it still disconnected", prev, err)
	}
	started := piEvents(t, f.ctl, "demo", domain.EventSessionStarted)
	if len(started) != 2 || started[1]["resumed_from"] != float64(old.ID) || started[1]["agent_session_id"] != testConversation {
		t.Fatalf("session.started events = %v", started)
	}

	// the resumed session is live now: a second resume is refused
	if _, err := f.ctl.ResumeTask(ctx, "demo"); !errors.Is(err, ErrResumeRefused) || !strings.Contains(err.Error(), "still starting") {
		t.Fatalf("second resume = %v", err)
	}
}

// TestResumeTaskRefusals: every case that must not start an agent leaves the
// registry unchanged and says why on one line.
func TestResumeTaskRefusals(t *testing.T) {
	t.Parallel()
	f := newFixture(t, sleepAgent)
	ctx := context.Background()
	repo, err := f.ctl.store.Repos().Upsert(ctx, f.repo.Root, "main")
	if err != nil {
		t.Fatal(err)
	}
	wt := t.TempDir()
	mk := func(name, agentType, convo string, state domain.AgentState, worktree string) {
		t.Helper()
		if _, err := f.ctl.store.Tasks().Reserve(ctx, store.Task{ID: name, RepoID: repo.ID, Name: name, WorktreePath: worktree, Branch: "jpark/" + name}); err != nil {
			t.Fatal(err)
		}
		sess, err := f.ctl.store.Sessions().Create(ctx, store.NewSession{
			TaskID: name, AgentType: agentType, Origin: domain.OriginLaunched, SessionName: "jpark-" + name,
			State: domain.StateStarting, Confidence: domain.ConfidenceNone,
		})
		if err != nil {
			t.Fatal(err)
		}
		if convo != "" {
			saveConversation(t, f.ctl, sess, convo)
		}
		if state != domain.StateReady {
			if _, err := f.ctl.store.Sessions().Transition(ctx, sess.ID, state, domain.ConfidencePane, "", domain.SourcePane); err != nil {
				t.Fatal(err)
			}
		}
	}
	mk("live", "claude", testConversation, domain.StateReady, wt)
	mk("noid", "claude", "", domain.StateDisconnected, wt)
	mk("badid", "claude", "--dangerously-skip-permissions", domain.StateDisconnected, wt)
	mk("gone", "claude", testConversation, domain.StateDisconnected, filepath.Join(wt, "missing"))
	mk("cdx", "codex", testConversation, domain.StateDisconnected, wt)
	mk("taken", "claude", testConversation, domain.StateDisconnected, wt)
	if out := f.srv.Run(t, "new-session", "-d", "-s", "jpark-taken", "sleep 600"); out != "" {
		t.Fatalf("new-session: %q", out)
	}

	cases := map[string]string{
		"live":  "still ready",
		"noid":  "no Claude conversation id was saved",
		"badid": "not a valid Claude session id",
		"gone":  "is gone",
		"cdx":   "only Claude tasks",
		"taken": "tmux session jpark-taken still exists",
	}
	before := count(t, f.ctl, "sessions")
	for name, want := range cases {
		_, err := f.ctl.ResumeTask(ctx, name)
		if !errors.Is(err, ErrResumeRefused) || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "\n") {
			t.Errorf("%s: err = %v, want ErrResumeRefused containing %q", name, err, want)
		}
	}
	if _, err := f.ctl.ResumeTask(ctx, "nope"); !errors.Is(err, ErrTaskNotFound) {
		t.Errorf("unknown task: %v", err)
	}
	if after := count(t, f.ctl, "sessions"); after != before {
		t.Fatalf("refusals wrote sessions: %d -> %d", before, after)
	}
}

// TestResumeAllResumesOnlyDisconnected: after a reboot every task is
// disconnected. ResumeAll starts each one it can, lists the rest as skipped,
// and leaves a task whose agent stopped on its own alone.
func TestResumeAllResumesOnlyDisconnected(t *testing.T) {
	t.Parallel()
	f := newFixture(t, sleepAgent)
	ctx := context.Background()
	a := piNewTask(t, f.ctl, f.repo, "alpha")
	saveConversation(t, f.ctl, a, testConversation)
	piNewTask(t, f.ctl, f.repo, "bravo") // never reported a conversation id
	c := piNewTask(t, f.ctl, f.repo, "charlie")
	saveConversation(t, f.ctl, c, testConversation)
	if _, err := f.ctl.store.Sessions().Transition(ctx, c.ID, domain.StateStopped, domain.ConfidenceHook, "", domain.SourceHook); err != nil {
		t.Fatal(err)
	}
	f.srv.Restart(t)
	piReconcile(t, f.ctl)

	out, err := f.ctl.ResumeAll(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Resumed) != 1 || out.Resumed[0].TaskID != "alpha" {
		t.Fatalf("resumed = %+v", out.Resumed)
	}
	if len(out.Skipped) != 1 || !strings.HasPrefix(out.Skipped[0], "bravo: ") {
		t.Fatalf("skipped = %v", out.Skipped)
	}
	if s := piSession(t, f.ctl, "charlie"); s.ID != c.ID || s.State != domain.StateStopped {
		t.Fatalf("stopped task touched: %+v", s)
	}
	if s := piSession(t, f.ctl, "alpha"); s.State != domain.StateStarting || s.ID == a.ID {
		t.Fatalf("alpha = %+v", s)
	}
}
