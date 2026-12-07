package controller

import (
	"context"
	"errors"
	"os"

	"github.com/jffypak/agentctl/internal/adapter"
	"github.com/jffypak/agentctl/internal/adapter/claude"
	"github.com/jffypak/agentctl/internal/domain"
	"github.com/jffypak/agentctl/internal/store"
	"github.com/jffypak/agentctl/internal/tmux"
)

// ErrResumeRefused: the task cannot be resumed now (errors.Is).
var ErrResumeRefused = errors.New("resume refused")

// resumeDetail is a resumed session's first detail, until its SessionStart.
const resumeDetail = "resuming conversation"

// ResumeResult describes a resumed task.
type ResumeResult struct {
	TaskID         string
	Worktree       string
	SessionID      int64  // the new session row
	FromSessionID  int64  // the session whose conversation id was resumed
	SessionName    string // sanitize before display
	AgentSessionID string // the Claude conversation that continues
	Identity       domain.Identity
}

// ResumeAllResult reports a ResumeAll pass.
type ResumeAllResult struct {
	Resumed []ResumeResult
	Skipped []string // "<task>: <reason>", one per disconnected task not resumed
}

// ResumeTask starts the task's saved Claude conversation again:
// `claude --settings <hooks> --resume <id>` in a new tmux session
// jpark-<task> in the task's worktree. It is how a task comes back after the
// tmux server is gone (a reboot), or after its agent stopped or failed.
//
// The old session is never revived (stopped, failed and disconnected stay
// sticky). The task gets a new launched session, which the overview shows
// because it is the newest. Queued messages stay with the old session.
//
// It refuses, with one-line *Errors of kind ErrResumeRefused, a task whose
// newest session is still live, a Codex task, a task with no saved
// conversation id, a missing worktree, and a tmux session name that is still
// taken. tmux refuses a second session of the same name, so two concurrent
// resumes of one task start one agent.
func (c *Controller) ResumeTask(ctx context.Context, name string) (ResumeResult, error) {
	task, err := c.store.Tasks().Get(ctx, name)
	if errors.Is(err, store.ErrNotFound) {
		return ResumeResult{}, userErr(ErrTaskNotFound, err, "no task named %q (`agentctl ls --closed` lists every task)", name)
	}
	if err != nil {
		return ResumeResult{}, err
	}
	res := ResumeResult{TaskID: task.ID, Worktree: task.WorktreePath, SessionName: claude.SessionName(task.ID)}
	if task.State == domain.TaskClosed {
		return res, taskClosed(task.ID)
	}
	sess, err := c.store.Sessions().LatestForTask(ctx, task.ID)
	switch {
	case errors.Is(err, store.ErrNotFound):
		return res, refuseResume(task.ID, "it has no agent session yet")
	case err != nil:
		return res, err
	case !sess.State.IsTerminal():
		return res, refuseResume(task.ID, "its agent is still "+string(sess.State)+" (attach to it instead)")
	case sess.AgentType != claude.Name:
		return res, refuseResume(task.ID, "agentctl resumes only Claude tasks (run `agentctl codex resume` in a tmux pane yourself)")
	}
	agentSessionID, fromID, err := c.store.Sessions().LatestAgentSessionID(ctx, task.ID, claude.Name)
	switch {
	case errors.Is(err, store.ErrNotFound):
		return res, refuseResume(task.ID, "no Claude conversation id was saved (its hooks never reported one); start a new task")
	case err != nil:
		return res, err
	case !claude.ValidSessionID(agentSessionID):
		return res, refuseResume(task.ID, "its saved conversation id is not a valid Claude session id")
	}
	res.AgentSessionID, res.FromSessionID = agentSessionID, fromID
	if fi, err := os.Stat(task.WorktreePath); err != nil || !fi.IsDir() {
		return res, refuseResume(task.ID, "its worktree "+task.WorktreePath+" is gone")
	}
	tl, err := c.requireTools(claude.Name)
	if err != nil {
		return res, err
	}
	agent, err := c.agentFor(claude.Name)
	if err != nil {
		return res, err
	}
	socket, err := tmux.ResolveSocket(c.Getenv, c.uid)
	if err != nil {
		return res, userErr(ErrLaunchFailed, err, "%v", err)
	}
	if has, _ := c.tmuxClient(socket).HasSession(ctx, res.SessionName); has {
		return res, refuseResume(task.ID, "tmux session "+res.SessionName+" still exists (attach to it, or kill it first)")
	}
	h, err := agent.Start(ctx, adapter.LaunchSpec{
		TaskID: task.ID, Worktree: task.WorktreePath, Home: c.paths.Home, Socket: socket,
		AgentCmd: tl.agentCmd, Resume: agentSessionID,
	})
	if err != nil {
		return res, userErr(ErrLaunchFailed, err, "resuming %s failed: %v (nothing was recorded)", task.ID, err)
	}
	created, err := c.store.Sessions().Create(ctx, store.NewSession{
		TaskID: task.ID, AgentType: claude.Name, Origin: domain.OriginLaunched,
		Identity: h.Identity, SessionName: h.SessionName,
		State: domain.StateStarting, Confidence: domain.ConfidenceNone, Detail: resumeDetail,
		Events: []store.EventInput{{Type: domain.EventSessionStarted, Payload: map[string]any{
			"socket": h.Identity.Socket, "server_pid": h.Identity.ServerPID, "session_id": h.Identity.SessionID,
			"session_name": h.SessionName, "pane_id": h.Identity.PaneID, "pane_pid": h.Identity.PanePID,
			"agent_type": claude.Name, "argv0": h.Argv[0],
			"resumed_from": fromID, "agent_session_id": agentSessionID,
		}}},
	})
	if err != nil {
		return res, userErr(ErrLaunchFailed, err, "agent resumed in tmux session %s (%s) but recording it failed: %v", h.SessionName, h.Identity.PaneID, err)
	}
	res.SessionID, res.SessionName, res.Identity = created.ID, h.SessionName, h.Identity
	return res, nil
}

// ResumeAll resumes every open task whose newest session is disconnected
// (the state every task is in after a reboot). Stopped and failed tasks are
// left alone: their agent ended on its own, so only an explicit ResumeTask
// starts them. A task that cannot be resumed is listed in Skipped; it does
// not stop the pass.
func (c *Controller) ResumeAll(ctx context.Context) (ResumeAllResult, error) {
	rows, err := c.store.Overview(ctx, store.OverviewFilter{})
	if err != nil {
		return ResumeAllResult{}, err
	}
	var out ResumeAllResult
	for _, r := range rows {
		if r.Session == nil || r.Session.State != domain.StateDisconnected {
			continue
		}
		res, err := c.ResumeTask(ctx, r.Task.ID)
		if err != nil {
			out.Skipped = append(out.Skipped, r.Task.ID+": "+OneLine(err.Error()))
			continue
		}
		out.Resumed = append(out.Resumed, res)
	}
	return out, nil
}

func refuseResume(taskID, why string) error {
	return userErr(ErrResumeRefused, nil, "cannot resume %q: %s", taskID, why)
}
