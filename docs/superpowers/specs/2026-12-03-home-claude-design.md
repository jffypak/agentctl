# Home Claude: design

Status: draft for review · 2026-12-03

## Intent

The user runs many agents across repos. The agentctl list shows each agent's
state, but the user still has to work out which session to look at, and why.
They also want to ask general questions about their work, such as "what are
my open PRs?".

Goal: one Claude Code session, the **home Claude**, lives on the main agentctl
screen. It knows about every agentctl session. The user asks it questions in
plain words, and it answers and says which session to look at.

It is an **advisor only**. It reads. It does not act on agents.

## Goals

- `agentctl home` opens one screen with three panes: the agentctl list, the
  home Claude, and the docked agent (`--split`).
- The home Claude can answer:
  - which session needs the user, and why (permission prompt, crash, idle
    with a question, failing tests, and so on);
  - what a task is about, what it did, and what is left (from `ls`, `show`,
    `diff --stat`, context files);
  - the user's open PRs and their review and CI state (from `gh`);
  - what the user worked on recently (from `current_state.md` and
    `context ls`).
- Each answer names the task, so the user selects it in the list and presses
  `↵` to open it on the right.
- Its view is current at each question, because it runs the commands when
  asked.

## Non-goals

- The home Claude does not send prompts, start, close, delete or adopt tasks.
  The one write it may make without a prompt is `/summarize-week` in the
  archive dir (`current_state.md` and `history/`).
- The home Claude does not move the user's screen (no `switch-client`, no
  dock). The user opens the session.
- No chat box inside the Go TUI. No `claude -p` calls from Go.
- No push of state changes into the home Claude. It pulls when asked.
- No Codex as the home agent. (It still sees Codex tasks through `ls --json`.)

## Anti-goals (a failure even if it works)

- The home Claude shows up as a task in the list, or gets auto-adopted.
- The home Claude changes any agent's state or worktree.
- `agentctl tui --split` changes for users who do not use `agentctl home`.
- Every question costs permission prompts for the read commands.

## Constraints (confirmed in code)

- **Auto-adopt.** The TUI adopts every pane that runs Claude, at start and on
  `A` (`internal/controller/adopt_auto.go`, `adopt.go`
  `ListAdoptCandidates`). The home pane must be skipped there, or it becomes
  a task.
- **Dock split.** `SplitPlaceholderCommand` in `internal/tmux/dock.go` runs
  `split-window -h -l 60% -t <list pane>`. That splits only the list pane. With
  the home Claude under the list, the docked agent would get only the top
  right. tmux's `-f` flag makes the new pane span the full window height.
  When the list is the only pane in the window, `-f` gives the same result as
  today.
- **Undock** (`controller.Undock`) touches only panes with
  `@agentctl_dock_slot` or `@agentctl_placeholder`. It leaves the home pane
  alone.
- **Session names** use `claude.SessionPrefix` (`jpark-`).
- **Claude launch** goes through `claude.LaunchArgv` with a `--settings` file.

## Approaches

1. **Home Claude pane next to the list (picked).** A new `agentctl home`
   command builds a tmux layout with the list and a normal Claude Code
   session. The Claude gets a brief and a settings file that allows the read
   commands. Reuses the CLI and `--split`. Mostly launch config.
2. **Chat box in the Go TUI.** Each question goes to `claude -p`. Much more
   work, and it is not a real Claude Code session: no follow-up turns, no
   skills, no MCP.
3. **A skill only** (`/sessions`). Smallest, but nothing new on the main
   screen, which is what the user asked for.

The user picked 1, because it is a real Claude Code session and reuses what
exists.

### Layout (user picked option 1 of 3)

```
┌──────────────┬────────────────────────┐
│ agentctl list│                        │
│ NEEDS YOU …  │   agent you opened     │
├──────────────┤   (--split dock)       │
│ home Claude  │                        │
│ > which one… │                        │
└──────────────┴────────────────────────┘
```

Rejected: list left with home Claude right (you leave the window to look at
an agent), and home Claude large with a thin list (too few list rows).

## Design

### `agentctl home`

- Must run inside tmux. Outside tmux it prints how to start tmux and exits
  non-zero.
- Uses one tmux session, `agentctl-home`, on the user's current tmux server.
  *(Builder call.)* It does not use `claude.SessionPrefix`, because
  `claude.SessionName("home")` is `jpark-home`, so a task named `home` would
  clash with it.
- A session counts as the home session only if one of its panes has
  `@agentctl_home` = `1`. If `agentctl-home` exists with no such pane,
  `agentctl home` prints an error and does not switch.
- If the session does not exist, it creates it with one window:
  - pane 1: `agentctl tui --split`;
  - pane 2, under pane 1: the home Claude, started in the agent archive dir
    (`$AGENTCTL_ARCHIVE_DIR`, else `~/Code/agent-archives`), so
    `current_state.md` is at hand.
- Then it switches the client to `agentctl-home`. If the session exists, it
  only switches.
- Pane 2 gets the pane option `@agentctl_home` = `1`.

### Dock change

- `SplitPlaceholderCommand` adds `-f` **only when the dashboard's window has a
  pane with `@agentctl_home` = `1`**, so the docked agent takes the full right
  side, 60% of the window width. *(Builder call.)* Without a home pane, the
  split stays as today. This keeps the anti-goal: `--split` does not change
  when the dashboard shares its window with other panes.
- So `WindowPanes` / `windowPaneFormat` read `@agentctl_home` too, and
  `SplitPlaceholderCommand` takes a "full height" parameter. Tests cover both
  layouts.
- Before any dock exists, the left column is the full window width. After the
  first dock, the list and the home Claude share the left 40%.

### Auto-adopt skip

- `ListAdoptCandidates` skips any pane with `@agentctl_home` = `1`. This
  covers the `agentctl adopt` listing, `adopt --auto` and the TUI's `A`.
- `Adopt` (through `adoptablePane`) also refuses that pane with a clear error.
  `agentctl adopt %N --name x` does not use `ListAdoptCandidates`, so without
  this check it would still register the home pane. *(Builder call.)*
- The home Claude starts without agentctl's hooks, so it never reports
  state and never gets a task record.

### The home Claude's launch

`claude --settings <home settings> --append-system-prompt <brief>`

This does not use the task `Start` path (`internal/adapter/claude/start.go`).
`Start` uses `EnsureSettings`, whose file holds agentctl's hooks, and it
exports `AGENTCTL_TASK_ID`. The home Claude needs its own settings file, no
hooks and no task id. `claude.LaunchArgv` can be reused with the brief flag
in its `prefix`, or the home launch can build its own argv. *(Builder call.)*

Adding `home` means editing the command table in
`cmd/agentctl/commands.go`, even though its comment says the table never
changes.

**Home settings** (written by agentctl, like the task hook settings):

- Allow without a prompt:
  - `Bash(agentctl ls:*)`, `Bash(agentctl show:*)`, `Bash(agentctl diff:*)`,
    `Bash(agentctl context:*)`, `Bash(agentctl stats:*)`;
  - `Bash(gh pr list:*)`, `Bash(gh pr view:*)`, `Bash(gh pr status:*)`,
    `Bash(gh pr checks:*)`, `Bash(gh search prs:*)`;
  - `Read` under the archive dir and under `<home>/tasks/`;
  - for `/summarize-week` (user decision, 2026-12-04): `Edit` of
    `<archive>/current_state.md`. agentctl writes `<archive>` as the resolved
    absolute path. An `Edit(path)` rule covers every file-editing tool;
    Claude Code ignores `Write(path)` rules (confirmed: it warns at start).
    No `cp` or `mkdir` rule: the skill's own `allowed-tools` cover them, and
    an unpinned `Bash(cp -n:*)` would let the session create files anywhere
    (found by the security review during the build).
- Deny:
  - `Bash(agentctl send:*)`, `Bash(agentctl close:*)`, `Bash(agentctl new:*)`,
    `Bash(agentctl adopt:*)`, `Bash(agentctl codex:*)`.
- No blanket deny on `Edit` or `Write`. In Claude Code a deny rule wins over
  an allow rule, so a blanket deny would block `/summarize-week`. Other edits
  are not allowed, so they ask the user first.
- The status line is `agentctl statusline`, as for tasks, so quota still
  updates.

The deny list guards against mistakes. It is not a security boundary: other
Bash commands still run after a permission prompt.

**Brief** (embedded in the binary, like the skill files in
`internal/skills/files/`). It says:

- what agentctl is, and what the sections mean (NEEDS YOU, IDLE, RUNNING,
  UNKNOWN, unread `●`);
- which commands to run for which question, and to run them fresh for each
  question;
- that it is read-only: it must not send prompts, change tasks or edit
  files, except when the user runs `/summarize-week`. If the user wants an
  agent changed, it tells the user what to do;
- to name the task in each answer, and to tell the user to select it and
  press `↵`;
- to keep answers short.

## Left to the builder

- What `agentctl home` does when `jpark-home` exists but a pane is gone
  (the user quit the list with `q`, or exited the home Claude). Keep it
  simple. Restarting the missing pane in place is fine, and so is a clear
  message.
- The exact text of the brief.
- Where the home settings file is written (next to the task hook settings is
  fine).
- Tests: follow the existing patterns for tmux command builders
  (`internal/tmux/*_test.go`), adopt candidates
  (`internal/controller/adopt_*_test.go`) and CLI commands
  (`cmd/agentctl/*_test.go`).
- README: add a "Home Claude" section under "Dashboard pane".
