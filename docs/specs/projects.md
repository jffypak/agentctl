# Projects: design

Status: draft for review · 2026-12-10 · updated 2026-12-18 (home brief,
rules view, board screen, talking to agents)

## Intent

Today the unit of work in agentctl is a **task**: one agent, one worktree, one
branch. The user starts each task, steers each one, and carries the context
between them. With many tasks for one goal, the user becomes the go-between
for their own agents.

Goal: add a **project** layer on top of tasks. A project is one goal in one
repo. It has a **lead agent** that plans the work, asks the user before it
starts **child** agents, steers them, and reviews their results. A shared
**board** records each major decision with a timestamp. The home Claude and
the weekly skills read the boards to give one overview of all projects.

The user stays in control. The lead asks before it starts a child. Each
child asks before it pushes. Only the user answers permission prompts, merges
PRs and closes projects.

## Goals

- `agentctl project new <name> --goal "..."` (TUI `N`) creates a project, its
  board and its lead, and starts the lead with the goal.
- The lead sends a plan first and writes it to the board, before it starts
  any child.
- The lead starts a child with `agentctl new --project <p> <name> --goal "..."
  [--model M]`. The user approves each start in one Claude Code permission
  prompt.
- The lead sends prompts to its own children without a prompt.
- The lead gets a message when a child finishes a turn or waits for the user.
- The lead reviews a child's diff, writes the result to the board, and tells
  the child to push. The user approves each push in one permission prompt.
- The TUI groups tasks by project. The lead is the header row.
- The home Claude, `/summarize-week` and `/current-state` read the boards.
- `agentctl project close` closes the project and moves the board to the
  agent archive.
- The user talks to the manager (the home Claude or a lead), and the manager
  passes the message to an agent. The user can still talk to any agent
  directly.
- When the user opens `agentctl home`, the home Claude gives a short brief:
  what needs the user, what is ready to review, and what changed.
- `agentctl rules` shows, in plain words, what each kind of session may do
  without a prompt, what asks first, and what is denied.
- The TUI has a board screen for each project.

## Non-goals

- Tasks do not go away. A task with no project works as it does today.
- A project does not span repos.
- A project does not live forever. It ends when its goal ships. A standing
  area of work gets a new project for each goal.
- The lead does not write code, commit or push.
- The lead does not answer permission prompts, for itself or for a child.
- The lead does not close tasks or projects, or merge PRs.
- No Codex leads or children in v1. Codex tasks stay standalone.
- No cap on the number of children in v1. The approval for each child is the
  cap.
- No push alerts: no OS notifications, phone alerts or tmux status-bar
  counts. The user opens agentctl to see what needs them.
- `agentctl rules` does not change rules. It only shows them.

## Anti-goals (a failure even if it works)

- An agent approves another agent's permission prompt.
- A child pushes a branch without a prompt to the user, through the normal
  push commands.
- The lead changes files in any worktree.
- Two writers to the board lose an entry.
- A standalone task behaves differently than it does today.
- The user must go through the lead to talk to a child.
- `agentctl rules` shows a rule that differs from the settings file a
  session really gets.
- The NEEDS YOU sort gets harder to read because of the project groups.

## Constraints (confirmed in code)

- **`new` always makes a worktree and a branch.** `NewTaskRequest` has only
  Name, Goal, Cwd, Agent and FromHead (`internal/controller/newtask.go`). It
  has no model flag. The only way to pass extra `claude` arguments is
  `AGENTCTL_AGENT_CMD`, for every launch (`internal/controller/preflight.go`).
- **One settings file for all tasks.** `<home>/hooks/claude-settings.json`
  (`internal/adapter/claude/settings.go`). Its `permissions` struct has
  `Allow` and `Deny`, but no `Ask`. It allows only Read and Edit of
  `<home>/tasks/**`.
- **The home Claude already has its own settings file and brief.**
  `claude-home-settings.json` and `home_brief.md`
  (`internal/adapter/claude/home.go`). It denies `send/close/new/adopt/codex`.
  The lead follows this pattern.
- **Hook ingest reacts to state changes.** `triggerFollowup`
  (`internal/hookingest/trigger.go`) spawns `agentctl deliver` when a session
  moves to ready and has queued messages. `Stop` and `Notification
  idle_prompt` give `StateReady`. Permission prompts, `AskUserQuestion` and
  `StopFailure` give `StateAwaitingInput` (`internal/adapter/claude/hook.go`).
- **Task context at SessionStart.** `taskctx.SessionText`
  (`internal/taskctx/taskctx.go`) prints `context.md` as plain text from the
  SessionStart hook.
- **No grouping beyond repo.** The `tasks` table
  (`internal/store/migrations/0001_init.sql`) has `repo_id` only. Task ids are
  slugs of 40 characters at most. `worktree_path` and `branch` are NOT NULL.
- **The home Claude starts with no first prompt.** `HomeLaunchArgv` calls
  `LaunchArgv` with an empty goal (`internal/adapter/claude/home.go`,
  `claude.go`).
- **Read state is stored.** `tasks.viewed_at` records when the user last
  looked at a task (`internal/store/migrations/1001_session_text.sql`).
  `agentctl ls --json` gives `state_since` and `unread` for each task
  (`cmd/agentctl/cmd_ls.go`).
- **Launch command.** `AGENTCTL_AGENT_CMD` is not set on the user's machine,
  so agents start with plain `claude`. The user's default mode is `auto`.

## Constraints (confirmed in the Claude Code docs)

From `code.claude.com/docs/en/permissions.md` and `permission-modes.md`:

- Rules evaluate in the order deny, ask, allow. An `ask` rule prompts even
  when an `allow` rule from another settings source matches.
- Rules from all settings sources and `--settings` merge.
- An explicit `ask` rule prompts in `auto` mode and in `bypassPermissions`
  mode.
- Deny and ask rules match a compound command when any subcommand matches
  (`&&`, `||`, `;`, `|`, newlines).
- A `Bash(git push *)` rule does not match `git -C . push` or
  `git -c k=v push`. It does not see a push inside a script or another tool.
  Text matching guards normal use. It is not a hard wall.

## Data model

New migration:

```sql
CREATE TABLE projects (
    id          TEXT    PRIMARY KEY,   -- slug, same rules as task ids
    repo_id     INTEGER NOT NULL REFERENCES repos(id),
    name        TEXT    NOT NULL,
    goal        TEXT    NOT NULL DEFAULT '',
    state       TEXT    NOT NULL CHECK (state IN ('running', 'closed')),
    created_at  INTEGER NOT NULL,
    updated_at  INTEGER NOT NULL,
    closed_at   INTEGER
);

ALTER TABLE tasks ADD COLUMN project_id TEXT REFERENCES projects(id);
ALTER TABLE tasks ADD COLUMN role TEXT NOT NULL DEFAULT ''
    CHECK (role IN ('', 'lead', 'child'));
```

- A standalone task has `project_id = NULL` and `role = ''`.
- Each project has exactly one task with `role = 'lead'`.
- The lead is a normal task. Sessions, hooks, `send`, `resume`, attach and
  the popup work for it with no new code.

## The lead

### Worktree

- The lead gets its own worktree at `<repo>-worktrees/<project>-lead`,
  detached at `origin/<default>`. It has no branch, so nothing can push from
  it. The `branch` column is `''`.
- agentctl fetches and moves the checkout forward:
  - when a lead session starts;
  - on `agentctl project sync <project>`.
- agentctl never moves the checkout while the lead is in a turn.

### Settings

The lead gets its own settings file, `claude-lead-settings.json`, with the
same hooks as tasks.

- **allow:** Read in its worktree; `agentctl ls/show/diff` for any task;
  `agentctl board add/state/show`; `agentctl send` (to its own children
  only, see "Scope"); read-only `gh pr` commands.
- **ask:** `agentctl new --project <its project> *`.
- **deny:** `Edit`, `Write`, `NotebookEdit`;
  `agentctl close/delete/adopt/codex`; `agentctl project close`;
  `git commit/push/checkout/reset`.

The lead may use Claude Code subagents (the Agent tool) for reviews and
research.

### Environment

agentctl starts the lead with `AGENTCTL_PROJECT=<project>` and
`AGENTCTL_ROLE=lead`. Children get `AGENTCTL_PROJECT=<project>` and
`AGENTCTL_ROLE=child`.

### Brief

A lead brief (like `home_brief.md`) is added with `--append-system-prompt`.
It says:

- You coordinate. You do not edit code or run git commands that change the
  checkout.
- First, write a plan, send it to the user, and add it to the board. Then
  wait for the user's answer.
- Start a child only for work that needs its own worktree. Use a subagent
  for short reviews and research.
- When a child is idle, review its diff, write the result to the board, and
  then tell the child to push.
- Keep the "Current state" section of the board current.
- When the goal is done, tell the user that the project is ready to close.

### Model

`agentctl new` gets a `--model` flag that passes `--model` to `claude`. The
lead starts with Fable by default. The lead picks the model for each child.
The user sees it in the approval prompt. With no `--model`, the user's normal
default applies.

## Children

- `agentctl new --project <p> <name>` makes the task `<p>-<name>` on the
  branch `jpark/<p>-<name>`, from `origin/<default>` as today. The lead gives
  only `<name>`. The full id must fit the 40-character slug limit, and `new`
  refuses a name that is too long.
- `agentctl project add <p> <task>` moves a running standalone task into a
  project, with `role = child`. The task keeps its name. The lead gets a
  message that names the new child.
- Children get their own settings file, `claude-child-settings.json`. It is
  the shared task settings plus:
  - **ask:** `git push *`, `git -C * push *`, `git -c * push *`,
    `gh pr create *`.
- Force pushes are pushes, so they ask too.
- The child brief tells the child to push only with plain `git push`, so the
  prompt is easy to read.
- Children keep their own `context.md`. At SessionStart they also get the
  board's "Current state" section.

### Scope of `send`

When `AGENTCTL_ROLE=lead`, `agentctl send` refuses a target task whose
`project_id` is not `AGENTCTL_PROJECT`. When `AGENTCTL_ROLE=child`, `send`
refuses all targets. Standalone tasks and the user's shell do not change.

## Messages to the lead

A new hook followup, next to `triggerFollowup`:

- When a child's session moves to `StateReady` or `StateAwaitingInput`, it
  queues a message to the lead's session.
- The message names the child and the new state, and it has the first lines
  of the child's last reply. For `StateAwaitingInput` it also gives the
  prompt summary, for example `permission prompt: Bash(git push)`.
- The existing queue delivers it when the lead is idle. Nothing is pasted
  into a running turn.

The lead can explain a waiting child to the user. It cannot answer the
prompt.

## Talking to agents

The user can reach any agent in two ways.

- **Directly.** `p` in the TUI and `agentctl send <task>` work for every
  task, as they do today. This includes the lead and each child. Nothing new
  asks first.
- **Through a manager.** The user tells the home Claude or a lead what to
  say, and that session runs `agentctl send`.
  - Home Claude: `agentctl send` moves from deny to ask in the home settings.
    The Claude Code permission prompt is the user's one yes. The message has
    no mark that says it came from the home Claude.
  - Lead: it sends to its own children with no prompt (see "Scope of
    `send`").

When the user sends to a child directly, the lead does not know about it.
See "Open questions".

## Home brief on open

When the user opens `agentctl home`, the home Claude gives a short brief.

- Each run of `agentctl home` records the time in the agentctl home. The
  brief covers the time since the run before. With no earlier run, it covers
  the last 24 hours.
- When `agentctl home` starts the home Claude, it passes a first prompt that
  asks for the brief and gives the start time. When the home Claude is
  already running, `agentctl home` sends nothing. The home Claude has no
  hooks, so agentctl cannot tell if it is in a turn. The user can type
  "brief" at any time.
- The brief has at most 5 lines. Each line names the task, so the user can
  select it and press `↵`:
  1. **Needs you:** tasks under NEEDS YOU, with the reason.
  2. **Ready to review:** idle tasks that are unread (`unread` in
     `agentctl ls --json`).
  3. **Changed:** tasks whose state changed in the window (`state_since`),
     and PRs that opened, merged or have failed checks (`gh`).
  4. **Projects** (after build step 6): board entries in the window with
     `--kind decision` or `--kind question`.
- The home brief (`home_brief.md`) says what the brief has and how to make
  it. The home Claude makes the brief only with commands it may already run
  without a prompt.

## Rules view

`agentctl rules` shows what each kind of session may do, in plain words.

- `agentctl rules [home|task|lead|child]` prints three lists for each kind
  of session: "Runs without asking", "Asks you first" and "Denied". With no
  argument it prints all kinds.
- Each rule shows in plain words. For example, `Bash(agentctl send:*)` shows
  as `agentctl send`, and `Edit(//<path>/**)` shows as `edit files in
  <path>`. A rule with no plain form shows as written.
- The lists come from the same functions that write the settings files, for
  example `HomeSettingsJSON`. agentctl does not keep a second copy of the
  rules, so the view cannot drift from the files.
- The last lines say:
  - These are only the rules agentctl adds. Your own Claude Code settings
    merge with them. A deny or ask rule from any source wins over an allow
    rule.
  - The rules guard against mistakes. They are not a security boundary.
- Before build steps 2 and 4, only `home` and `task` exist.
- In the TUI, `P` opens the same text in a view. `esc` goes back.

## The push flow

1. The child finishes a turn. The lead gets the message.
2. The lead runs `agentctl diff <child>` and reviews it, itself or with a
   review subagent.
3. The lead writes the result to the board, with `--kind status`.
4. The lead tells the child to push.
5. The child runs `git push`. Claude Code shows the user a permission
   prompt, and the child shows under NEEDS YOU.
6. The lead's message about the waiting child links the review, so the user
   approves with the review in front of them.

The child opens the PR. The user merges it.

## The board

- File: `<home>/projects/<project>/board.md`.
- Top section: `## Current state`. Only the lead writes it, with
  `agentctl board state` (the new text comes from stdin).
- Below it: `## Log`, append-only. Each entry is one call of
  `agentctl board add [--kind decision|question|status] "<text>"`.
  agentctl adds the time and the author:
  - `lead`;
  - `child:<name>`;
  - `you` (the user's shell, when no `AGENTCTL_ROLE` is set).
- agentctl holds a file lock for each write, so two writers never lose an
  entry. No agent edits the file directly.
- `agentctl board show [<project>] [--all]` prints the current state and the
  last 30 entries, or all of them.
- The board is the lead's memory. At SessionStart the lead gets the current
  state and the last 30 entries instead of a `context.md`.
- On `project close`, the board moves to the agent archive as
  `<archive>/<repo>/<project>~<ms>.board.md`, with a YAML header like the one
  on archived context files (`project`, `repo`, `goal`, `created`,
  `archived`).

## Closing a project

- Only the user closes a project: `agentctl project close <p>`, or `x` on the
  header row.
- Close refuses when a child has unmerged commits or uncommitted changes. It
  names the children. `--force` closes anyway.
- Close closes every child and the lead, removes the lead's worktree, and
  archives the board.

## TUI

- The list groups tasks by project. The lead is the header row, and its
  children are below it.
- Tasks with no project go in their own group at the bottom.
- The NEEDS YOU sort applies inside each group. A project with a task that
  needs the user moves to the top.
- `N` opens the new-project form (name, goal).
- `x` on a header row closes the project (same dialog rules as above).
- `P` opens the rules view (see "Rules view").

### Board screen

- `b` on a project's header row, or on any of its tasks, opens the board
  screen. On a standalone task, `b` does nothing, and the footer does not
  show it.
- The screen shows "Current state" at the top, then the log, newest first.
  Each entry shows its time, author and kind.
- The screen is read-only. Entries come only from `agentctl board add` and
  `agentctl board state`.
- The screen reloads while it is open, at the same rate as the list.
- `esc` goes back to the list.

## Home Claude and skills

- The home brief adds `agentctl project ls` and `agentctl board show`, both
  allowed.
- The home Claude stays read-only, with one exception: `agentctl send`,
  which asks first (see "Talking to agents"). It cannot write to boards or
  start children.
- `/summarize-week` and `/current-state` read the boards (live and archived)
  as well as the task context files. Board entries with `--kind decision`
  feed the "decided" lines.
- `agentctl context ls` lists the boards too, so the skills find them in one
  place.

## Build order

Each step ships alone.

1. **Ask plumbing.** Add `Ask` to the settings `permissions` struct. Finish
   home-send: the home Claude may run `agentctl send` after an `ask` prompt
   (see "Talking to agents").
2. **Projects.** Migration, `project new/ls/add/close/sync`, the lead
   worktree, settings, environment and brief. The TUI groups by project.
3. **Board.** `board add/state/show`, the lead's SessionStart, archive on
   close, and the board screen.
4. **Children.** `new --project`, `new --model`, the child settings file, and
   `send` scope.
5. **Messages to the lead.** The child-state followup.
6. **Overview.** Boards in the home brief, `context ls`, `/summarize-week`
   and `/current-state`.

Two parts do not need projects, and can ship at any time:

- **Home brief on open.** The projects line comes with step 6.
- **Rules view.** It needs step 1 to show the "Asks you first" list. The
  `lead` and `child` kinds come with steps 2 and 4.

After step 3, the user can run projects by hand: start a lead, start children
from a shell, and use the board.

## Open questions

- Does `gh pr create` push a branch by itself in a non-interactive shell?
  This is unconfirmed. It does not change the design, because
  `gh pr create *` asks. The answer decides what the child brief says about
  PRs.
- The exact text of the lead and child briefs.
- The format of a board entry line (time zone, how a multi-line entry
  shows).
- When the user sends to a child directly, does the lead get a note (for
  example, "you sent <child>: <first line>")? Without one, the lead can
  give the child an order that conflicts with the user's message.
- Does the brief window need a cap? After a long break, "since the run
  before" can cover weeks.
