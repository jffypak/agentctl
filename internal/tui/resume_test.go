package tui

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/jffypak/agentctl/internal/domain"
	"github.com/jffypak/agentctl/internal/store"
)

// TestResumeKeyResumesAnEndedTask: r on a disconnected Claude task starts
// its saved conversation in a new session, flashes where, records
// ui.action{resume}, and shows the hint only while it applies.
func TestResumeKeyResumesAnEndedTask(t *testing.T) {
	t.Parallel()
	f := newManageFixture(t)
	ctx := context.Background()
	task := f.newTask(t, "auth-tests", "goal")
	if _, err := f.st.Sessions().RecordHook(ctx, store.HookInput{
		SessionID: task.SessionID, Event: "SessionStart", AgentSessionID: "0f6d3c1e-8b2a-4c55-9e41-3a7d2b9c0e11", State: domain.StateReady,
	}); err != nil {
		t.Fatal(err)
	}
	m := f.managed(t, 120, 40, Options{})
	live := pressRun(t, m, "r")
	if txt := screenText(live); !strings.Contains(txt, "! resume: only a Claude task whose agent ended") || strings.Contains(txt, "r resume") {
		t.Fatalf("r on a live task:\n%s", txt)
	}

	if _, err := f.st.Sessions().Transition(ctx, task.SessionID, domain.StateDisconnected, domain.ConfidencePane, "disconnected: server_gone", domain.SourcePane); err != nil {
		t.Fatal(err)
	}
	m = f.managed(t, 120, 40, Options{})
	if txt := screenText(m); !strings.Contains(txt, "r resume") {
		t.Fatalf("no resume hint on a disconnected task:\n%s", txt)
	}
	m = pressRun(t, m, "r")
	if txt := screenText(m); !strings.Contains(txt, "resumed auth-tests in jpark-auth-tests") {
		t.Fatalf("after r:\n%s", txt)
	}
	sess, err := f.st.Sessions().LatestForTask(ctx, "auth-tests")
	if err != nil || sess.ID == task.SessionID || sess.State != domain.StateStarting {
		t.Fatalf("newest session = %+v, %v", sess, err)
	}
	if got := uiActions(t, f.ctl); !slices.Contains(got, "resume:auth-tests") {
		t.Fatalf("ui actions = %v", got)
	}
}
