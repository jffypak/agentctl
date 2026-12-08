package tui

import (
	"errors"
	"strings"
	"unicode/utf8"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/jffypak/agentctl/internal/controller"
	"github.com/jffypak/agentctl/internal/domain"
)

// newTaskView is key n: a name + goal + agent + base form. The name is
// checked as it is typed (domain.ValidateSlug). Submitting runs
// controller.NewTask in a tea.Cmd with Cwd sh.cwd, or the selected task's
// repo when sh.cwd is not in a repo (the agentctl-home list runs in the agent
// archive) (worktree ../<repo>-worktrees/<name>, branch jpark/<name>, agent
// in tmux session jpark-<name>); keys are ignored until it answers. The base
// is origin's default branch, fetched by NewTask (busy line "fetching origin,
// then creating …"), or the current HEAD (FromHead); a fallback warning goes
// in the started flash. Every refusal (branch exists, not a repo, agent
// missing, …) is shown inline with both fields kept. On success the form
// closes and the new row is selected (starting), and ui.action{new} is
// recorded.
//
// Text fields see keys before the keymap: q, n, j… are text. Besides the
// open/back bindings, enter and esc always submit/cancel here, and tab,
// shift+tab, ↑ and ↓ move between the fields. ←/→ (or space) switch the
// agent and base fields.
type newTaskView struct {
	id         int64
	sh         *shared
	name, goal lineInput
	codex      bool // agent field: false = claude (default), true = codex
	fromHead   bool // base field: false = origin's default branch (default), true = current HEAD
	focus      int  // focusName, focusGoal, focusAgent or focusBase
	busy       bool
	err        string // the controller's refusal
	// dir is NewTask's Cwd. repo is set when dir is the selected task's
	// repo, not sh.cwd; noRepo when neither is a repo.
	dir, repo string
	noRepo    bool
}

const (
	focusName = iota
	focusGoal
	focusAgent
	focusBase
	numFocus
)

// newTaskDoneMsg is NewTask's answer.
type newTaskDoneMsg struct {
	id  int64
	res controller.NewTaskResult
	err error
}

// formLabelWidth is the form's label column ("name   ", "goal   ").
const formLabelWidth = 7

func newNewTaskView(sh *shared, sel controller.TaskView, hasSel bool) (view, tea.Cmd) {
	v := newTaskView{
		id: nextViewID(), sh: sh, dir: sh.cwd,
		name: lineInput{limit: domain.MaxSlugLen},
		goal: lineInput{limit: controller.MaxGoalLen / utf8.UTFMax},
	}
	switch {
	case sh.cwdInRepo:
	case hasSel && sel.RepoRoot != "":
		v.dir, v.repo = sel.RepoRoot, sel.Repo
	default:
		v.noRepo = true
	}
	return v, nil
}

func (v newTaskView) Update(msg tea.Msg) (view, tea.Cmd) {
	switch msg := msg.(type) {
	case newTaskDoneMsg:
		if msg.id != v.id {
			return v, nil
		}
		return v.done(msg)
	case tea.PasteMsg:
		if !v.busy {
			v = v.edit(msg)
		}
	case tea.KeyPressMsg:
		if v.busy {
			return v, nil // ctrl+c still quits (the shell handles it)
		}
		return v.key(msg)
	}
	return v, nil
}

func (v newTaskView) key(k tea.KeyPressMsg) (view, tea.Cmd) {
	keys := v.sh.keys
	s := k.String()
	switch {
	case s == "esc" || (k.Text == "" && key.Matches(k, keys.Back)):
		return nil, nil
	case s == "tab":
		v.focus = (v.focus + 1) % numFocus
		return v, nil
	case s == "shift+tab":
		v.focus = (v.focus + numFocus - 1) % numFocus
		return v, nil
	case s == "up":
		v.focus = max(v.focus-1, focusName)
		return v, nil
	case s == "down":
		v.focus = min(v.focus+1, numFocus-1)
		return v, nil
	case v.focus == focusAgent && (s == "left" || s == "right" || s == "space" || s == " "):
		v.codex, v.err = !v.codex, ""
		return v, nil
	case v.focus == focusBase && (s == "left" || s == "right" || s == "space" || s == " "):
		v.fromHead, v.err = !v.fromHead, ""
		return v, nil
	case s == "enter" || (k.Text == "" && key.Matches(k, keys.Open)):
		if v.focus == focusName {
			if slugProblem(v.name.Value()) == "" {
				v.focus = focusGoal
			}
			return v, nil
		}
		return v.submit()
	}
	return v.edit(k), nil
}

// edit sends a key or paste to the focused field.
func (v newTaskView) edit(msg tea.Msg) newTaskView {
	var handled bool
	switch v.focus {
	case focusName:
		v.name, handled = v.name.Update(msg)
	case focusGoal:
		v.goal, handled = v.goal.Update(msg)
	}
	if handled {
		v.err = "" // the refusal was about what was there before
	}
	return v
}

func (v newTaskView) submit() (view, tea.Cmd) {
	if slugProblem(v.name.Value()) != "" {
		v.focus = focusName
		return v, nil
	}
	v.busy, v.err = true, ""
	sh, id := v.sh, v.id
	req := controller.NewTaskRequest{Name: v.name.Value(), Goal: v.goal.Value(), Cwd: v.dir, Agent: v.agent(), FromHead: v.fromHead}
	return v, func() tea.Msg {
		res, err := sh.ctl.NewTask(sh.ctx, req)
		return newTaskDoneMsg{id: id, res: res, err: err}
	}
}

func (v newTaskView) done(msg newTaskDoneMsg) (view, tea.Cmd) {
	v.busy = false
	id := msg.res.TaskID
	switch {
	case msg.err == nil && msg.res.Warning != "":
		return nil, tea.Batch(v.sh.actionCmd(controller.UIActionNew, id), selectTask(id),
			func() tea.Msg {
				return flashMsg{text: safeLine("started " + id + " · warning: " + msg.res.Warning), isErr: true}
			})
	case msg.err == nil:
		return nil, tea.Batch(v.sh.actionCmd(controller.UIActionNew, id), selectTask(id),
			flashInfo(safeLine("started "+id+" · branch "+msg.res.Branch+" · "+msg.res.Worktree)))
	case id != "": // created, but the agent failed to start: the row shows it as failed
		return nil, tea.Batch(v.sh.actionCmd(controller.UIActionNew, id), selectTask(id), flashErr(msg.err))
	}
	v.err = controller.OneLine(msg.err.Error())
	switch {
	case errors.Is(msg.err, controller.ErrInvalidGoal):
		v.focus = focusGoal
	case errors.Is(msg.err, controller.ErrInvalidName), errors.Is(msg.err, controller.ErrTaskExists),
		errors.Is(msg.err, controller.ErrBranchExists), errors.Is(msg.err, controller.ErrWorktreeExists),
		errors.Is(msg.err, controller.ErrSessionExists):
		v.focus = focusName
	}
	return v, nil
}

// slugProblem is the inline name check ("" when valid or still empty is
// reported as its own hint by the view).
func slugProblem(name string) string {
	err := domain.ValidateSlug(name)
	if err == nil {
		return ""
	}
	return strings.TrimPrefix(err.Error(), domain.ErrInvalidSlug.Error()+": ")
}

func (v newTaskView) Body(f frame) string {
	st := f.st
	lines := []string{
		st.scope.Render("new task"),
		st.muted.Render(truncate("a worktree and branch, with the agent started in tmux", f.width)),
		"",
	}
	switch {
	case v.repo != "":
		lines = append(lines, st.muted.Render(padRight("repo", formLabelWidth))+
			truncate(safeLine(v.repo)+" (the selected task's repo)", max(f.width-formLabelWidth, 1)))
	case v.noRepo:
		lines = append(lines, errorLines(f, "not in a git repository: select a task in the repo you want, then press n")...)
	}
	lines = append(lines,
		formField(f, "name", v.name, v.focus == focusName && !v.busy),
		v.nameHint(f),
		formField(f, "goal", v.goal, v.focus == focusGoal && !v.busy),
		formHint(f, "the agent's first prompt (optional)", st.muted),
		v.agentField(f),
		formHint(f, "←/→ to switch: claude or codex", st.muted),
		v.baseField(f),
		formHint(f, "←/→ to switch; origin is fetched first, and HEAD is used if that fails", st.muted),
		"",
	)
	switch {
	case v.busy && !v.fromHead:
		lines = append(lines, st.muted.Render(truncate("fetching origin, then creating "+v.name.Value()+"…", f.width)))
	case v.busy:
		lines = append(lines, st.muted.Render(truncate("creating "+v.name.Value()+"…", f.width)))
	case v.err != "":
		lines = append(lines, errorLines(f, v.err)...)
	}
	return strings.Join(lines, "\n")
}

func (v newTaskView) nameHint(f frame) string {
	name := v.name.Value()
	switch {
	case name == "":
		return formHint(f, "1-40 lowercase letters, digits or '-'", f.st.muted)
	case slugProblem(name) != "":
		return slugHint(f, name)
	}
	return formHint(f, "creates branch "+controller.BranchPrefix+name, f.st.muted)
}

func (v newTaskView) Hints() []key.Binding {
	k := v.sh.keys
	if v.busy {
		return []key.Binding{k.ForceQuit}
	}
	next := help(k.Open, "next")
	if v.focus != focusName {
		next = help(k.Open, "create")
	}
	return []key.Binding{next, textHint("tab", "switch field"), help(k.Back, "cancel")}
}

// formField renders `label  <input>` (focused label bold, cursor shown).
func formField(f frame, label string, in lineInput, focused bool) string {
	style := f.st.muted
	if focused {
		style = f.st.hintKey
	}
	return style.Render(padRight(label, formLabelWidth)) + in.View(f.st, max(f.width-formLabelWidth, 1), focused)
}

// slugHint is the inline name error, wrapped to two lines under the field.
func slugHint(f frame, name string) string {
	w := max(f.width-formLabelWidth, 1)
	ls := wrapWords("! "+slugProblem(name), w)
	if len(ls) > 2 {
		ls = append(ls[:1:1], truncate(strings.Join(ls[1:], " "), w))
	}
	for i, l := range ls {
		ls[i] = strings.Repeat(" ", formLabelWidth) + f.st.errText.Render(l)
	}
	return strings.Join(ls, "\n")
}

// formHint renders a muted (or error) line under a field, in its column.
func formHint(f frame, text string, style lipgloss.Style) string {
	return strings.Repeat(" ", formLabelWidth) + style.Render(truncate(text, f.width-formLabelWidth))
}

// maxErrorLines bounds a wrapped inline error: actionable refusals (a path,
// the fix) are long, and cutting them at the width would drop the fix.
const maxErrorLines = 3

// errorLines renders "! msg" wrapped to the width, at most maxErrorLines.
func errorLines(f frame, msg string) []string {
	ls := wrapWords("! "+safeLine(msg), max(f.width, 1))
	if len(ls) > maxErrorLines {
		tail := truncate(strings.Join(ls[maxErrorLines-1:], " "), f.width)
		ls = append(ls[:maxErrorLines-1:maxErrorLines-1], tail)
	}
	for i, l := range ls {
		ls[i] = f.st.errText.Render(l)
	}
	return ls
}

// safeLine is text from outside the TUI (errors with paths, tmux names,
// config snippets) made safe for one terminal line: escape sequences and
// control characters stripped, whitespace collapsed.
func safeLine(s string) string { return controller.OneLine(domain.SanitizeTerminalText(s)) }

// flashErr is flashError with the text sanitized.
func flashErr(err error) tea.Cmd {
	return func() tea.Msg { return flashMsg{text: safeLine(err.Error()), isErr: true} }
}

// agent is the chosen agent type.
func (v newTaskView) agent() string {
	if v.codex {
		return "codex"
	}
	return "claude"
}

// agentField renders `agent  <claude|codex>` (bold label when focused).
func (v newTaskView) agentField(f frame) string {
	style := f.st.muted
	if v.focus == focusAgent && !v.busy {
		style = f.st.hintKey
	}
	return style.Render(padRight("agent", formLabelWidth)) + f.st.text.Render(v.agent())
}

// baseField renders `base   <origin default branch|current HEAD>`.
func (v newTaskView) baseField(f frame) string {
	style := f.st.muted
	if v.focus == focusBase && !v.busy {
		style = f.st.hintKey
	}
	base := "origin default branch"
	if v.fromHead {
		base = "current HEAD"
	}
	return style.Render(padRight("base", formLabelWidth)) + f.st.text.Render(base)
}
