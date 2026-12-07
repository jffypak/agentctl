package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/jffypak/agentctl/internal/controller"
	"github.com/jffypak/agentctl/internal/domain"
)

// resumeMsg is one controller.ResumeTask run (keys.Resume).
type resumeMsg struct {
	res controller.ResumeResult
	err error
}

// canResume reports whether keys.Resume applies to task: its newest session
// ended (disconnected, stopped or failed) and it is a Claude task. The
// controller makes the final call; this only decides the hint and the key.
func canResume(task controller.TaskView) bool {
	return task.TaskState == domain.TaskRunning && task.HasSession && task.AgentState.IsTerminal() && task.AgentType == "claude"
}

// resumeCmd runs controller.ResumeTask in a tea.Cmd (invariant 1: all state
// changes go through the controller).
func resumeCmd(sh *shared, taskID string) tea.Cmd {
	return func() tea.Msg {
		res, err := sh.ctl.ResumeTask(sh.ctx, taskID)
		return resumeMsg{res: res, err: err}
	}
}

// applyResume flashes the result, records ui.action{resume} and reloads the
// list so the new session shows.
func (m Model) applyResume(msg resumeMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		m.flash = flashMsg{text: controller.OneLine(msg.err.Error()), isErr: true}
		return m, nil
	}
	m.flash = flashMsg{text: safeLine("resumed " + msg.res.TaskID + " in " + msg.res.SessionName)}
	return m, tea.Batch(m.sh.actionCmd(controller.UIActionResume, msg.res.TaskID), func() tea.Msg { return reloadMsg{} })
}
