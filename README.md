# agentctl

One popup that tells you which of your coding agents needs you, and lets you
answer it without hunting through tmux.

agentctl runs Claude Code agents in their own git worktrees and tmux sessions,
tracks each agent's state through Claude Code's lifecycle hooks, and shows them
in a tmux popup sorted by attention: **NEEDS YOU** (permission prompts,
crashes, lost panes, unconfirmed messages), **IDLE** (turn finished),
**RUNNING**, **UNKNOWN**. Prompts you send are delivered only when the agent is
ready, and queued otherwise. They are never pasted into a running turn or a
permission dialog.

Phase 1 (session manager). Requirements: macOS or Linux, tmux ≥ 3.3, git ≥ 2.40,
Go 1.27 to build, and [Claude Code](https://code.claude.com) on `PATH`.

## Quickstart

**1. Install**

```sh
go install github.com/jffypak/agentctl/cmd/agentctl@latest   # or: make build  ->  bin/agentctl
```

**2. Add the tmux binding.** It opens agentctl in a popup with `prefix a`:

```sh
agentctl tmux-binding >> ~/.tmux.conf    # bind-key a display-popup -E … '/abs/path/agentctl'
tmux source-file ~/.tmux.conf
```

**3. Start an agent** from inside the repository, in tmux:

```sh
cd ~/src/myrepo
agentctl new auth-tests --goal "Write integration tests for the OAuth login flow"
```

This creates the worktree `../myrepo-worktrees/auth-tests` on the branch
`jpark/auth-tests`. The branch starts from the latest commit of `origin`'s
default branch, not from your local checkout. Before it creates the branch,
agentctl fetches that one branch (the one `origin/HEAD` names, for example
`main`). `agentctl show` then gives the base as `origin/main @ <sha>`. The new
branch does not track `origin/main`, so a plain `git push` cannot update
`main`. To branch from your current `HEAD` instead (for stacked work), add
`--from-head`. It starts `claude --settings <agentctl hooks> "<goal>"` in
the tmux session `jpark-auth-tests`, and the agent shows as `starting`. You
can also press `n` in the popup to do this. The form has a `base` field, and
`←/→` switches it between the origin default branch and the current HEAD.

agentctl uses your local `HEAD` and prints a one-line warning when:

- the fetch fails, for example because you are offline or need to log in;
- the fetch takes more than 10 seconds;
- `origin/HEAD` is not set. Run `git remote set-head origin --auto` once to set it.

A repository with no `origin` remote uses `HEAD`, with no warning. The fetch
never prompts for a password or passphrase. If it needs one, it fails and you
get the warning.

The first time Claude Code opens a
new worktree it asks whether you trust the folder, and no hooks fire until you
answer. agentctl spots the dialog within one poll and lists the agent under
NEEDS YOU as `folder trust: attach to answer`, but it never answers for you:
attach, accept it if you trust the folder, and detach.

**4. Open the popup** with `prefix a`, or run `agentctl` for the full-screen TUI:

```
 agents / myrepo · 1 running · 1 need you
 NEEDS YOU
 > auth-tests   awaiting input · permission prompt: Bash(npm test)   4m
 RUNNING
   docs-site    working · Bash: go test ./...                      45s
```

| Key | Action |
|---|---|
| `↑↓` / `j k` | Move between agents |
| `tab` / `⇧tab` | Switch tabs: All · Needs you · Unread · Running · Idle. Each tab shows its count. |
| `↵` | Open the detail view (state, worktree, last reply, prompt, diff summary, recent output). `↵` again attaches: the popup closes and you land on the agent's pane. Detach to come back. |
| `l` | Recent output. `f` shows the full scrollback in your pager. |
| `/` | Filter. Type `closed` to list closed tasks. |
| `x` | Close the selected task. In the dialog, `R` deletes it instead (see step 7). |
| `A` | Adopt every Claude pane agentctl doesn't track yet (see "Other commands"). |
| `r` | Resume the selected task's saved Claude conversation, after a reboot or when its agent stopped (see "After a reboot"). |
| `s` | Switch between every repo (the default) and only the repo you opened agentctl in. `agentctl tui --this-repo` starts with only that repo. |
| `q` / `esc` | Back, or quit. Quitting never stops an agent. |

A `●` before a name means **unread**: the agent finished a turn and you
have not looked at it since. The mark goes away when you open the detail
or the logs, send a prompt, or attach. An agent open beside the list
(`--split`) counts as seen.

When the screen is 120 columns or wider, the screen splits in half: the
list on the left, and the selected agent's details on the right: its state, agent and model, branch,
worktree, its last reply, and the last prompt it got. agentctl keeps only
the newest reply and the newest prompt for each session (4 KB each, with
terminal control codes removed) in its local registry.

**5. Send a prompt.** Select the agent, press `p`, type, and press `ctrl+s`. The message
shows `sent · awaiting ack` when it was pasted, or `queued · agent working`
(or `awaiting input`) when it was not. It goes in after the agent's turn ends.
Once Claude Code confirms the prompt, it shows `acknowledged`. From a shell:

```sh
agentctl send auth-tests "Also cover the expired-token path"
agentctl send --cancel 7           # cancel a message that is still queued
```

**6. Review the diff.** Press `d` in the popup to list changed files, then `↵`
to page the full diff. From a shell:

```sh
agentctl diff auth-tests --stat    # committed / staged / unstaged / untracked / conflicts vs the base
agentctl diff auth-tests           # full diff (pager on a terminal)
agentctl show auth-tests           # state block + last 40 lines of output
```

**7. Close or delete the task.** Press `x` then `y` in the popup, or run:

```sh
agentctl close auth-tests          # hides the task; the agent keeps running
agentctl close auth-tests --stop   # also stops the agent's tmux session (asks y/N)
agentctl close auth-tests --delete # deletes the task, its worktree and its branch (asks y/N)
```

A plain close deletes nothing. The worktree and the branch stay, and the
closed task keeps its name, so you cannot use that name again yet.

To delete a task, press `x` then `R` (or `x` on a closed task), or use
`close --delete`. agentctl shows what it will do and waits for `y`:

- It stops the agent, if agentctl started it and it still runs.
- It removes the worktree. It warns you first if the worktree has
  uncommitted or untracked files.
- It deletes the branch. It warns you first if the branch has commits that
  are not on the base branch.
- It moves the task's context file to the agent archive (see "Task
  context"), if the file has notes.
- It frees the name, so you can start a new task with that name.

agentctl removes the worktree and the branch only for a task it created with
`agentctl new`. For an adopted task it deletes only its own records, and it
refuses while that agent still runs.

**How long does triage take?** `agentctl stats` prints the median time from
opening the popup to your first action (the target is under 60 s), and attaches
per prompt sent.

### Dashboard pane

To keep agentctl on screen all the time, run it in its own pane with `--stay`:

```sh
tmux split-window -h -l 35% 'agentctl tui --stay'
```

With `--stay`, `↵` on an agent still moves you to the agent's pane, but
agentctl does not exit. Press the tmux key for `switch-client -l` (last
session) to come back to the dashboard. The tmux default is `prefix L`.
agentctl reads your key from tmux and shows it in the hint after each switch.
Press `q` in the list to quit.

To open agents next to the dashboard instead, in the same window, use
`--split` (it includes `--stay`):

```sh
agentctl tui --split
```

`↵` on an agent moves the agent's pane into the dashboard's window, to the
right of the list, and puts a placeholder pane in the agent's own session.
When you open a different agent, the first one goes back to its session.
When you quit with `q`, every agent goes back and the placeholder closes.
The agent keeps its pane id, so prompts and `close --stop` still work while
it sits next to the dashboard. Do not close the dashboard's whole window
while an agent is open in it: tmux closes every pane in that window,
including the agent's.

### Home Claude

`agentctl home` opens one tmux session, `agentctl-home`, for all your work.
The agentctl list is at the top left. A Claude Code session, the **home
Claude**, is under it. The agent you open with `↵` docks on the right, at
the full window height.

```
┌──────────────┬────────────────────────┐
│ agentctl list│                        │
│ NEEDS YOU …  │   agent you opened     │
├──────────────┤   (--split dock)       │
│ home Claude  │                        │
│ > which one… │                        │
└──────────────┴────────────────────────┘
```

Ask the home Claude about your work: "which session needs me?", "what did
auth-tests change?", "what are my open PRs?". It runs `agentctl ls --json`,
`show`, `diff`, `context ls` and `gh pr …` again for each question, with no
permission prompt. It answers with the task name, and you select that task
and press `↵`.

- It is read-only. agentctl starts it with settings that deny
  `agentctl send`, `close`, `new`, `adopt` and `codex`. Other edits and
  commands ask you first. The deny rules guard against mistakes. They are not
  a security boundary.
- It starts in the agent archive, so you can run `/summarize-week` and
  `/current-state` there. `/summarize-week` can write `current_state.md`
  with no prompt.
- It is not a task. agentctl gives it no hooks, and never adopts it.
- Run `agentctl home` again to come back to the session. If you quit the list
  (`q`) or the home Claude, the command starts that pane again. If both are
  gone and an agent is still docked there, it first sends the agent back to
  its own session.
- Do not kill the `agentctl-home` session or window while an agent is open on
  the right: tmux closes every pane in it, and the agent stops. Press `q` in
  the list first, which sends docked agents back. If an agent does stop, its
  conversation is saved: press `r` on it, or run `agentctl resume <name>`.

### Quota

When there is space under the list, agentctl shows how much of your 5-hour
and weekly quota is left for Claude and Codex, and when each one resets:

```
 QUOTA   5h left           week left
 claude  58%  in 2h10m     82%  in 3d4h
 codex   15%  in 45m       84%  in 5d0h  as of 12m ago
```

Codex quota comes from Codex's newest session file
(`$CODEX_HOME/sessions`, default `~/.codex/sessions`). Claude Code sends
its quota only to a status line command, so every Claude session that
agentctl starts uses `agentctl statusline` as its status line. That command
saves the quota and then runs the status line in your own Claude settings,
if you have one. Claude Code sends quota only on Pro, Max and Ultra plans,
and only after the session's first reply. `as of …` shows when the numbers
are more than 2 minutes old.

### Task context

Each task has one notes file, `<home>/tasks/<name>/context.md`. It lives
as long as the task does, so notes saved there carry over from one Claude
session to the next: a restart, `/resume`, `/clear` or a compaction.

- Each time a Claude session of the task starts, agentctl's `SessionStart`
  hook gives the agent the file's path and contents. The first session
  creates the file.
- The agent saves notes there when it learns something a later session
  needs. You can edit the file too.
- The sessions that `agentctl new` starts can read and edit everything under
  `<home>/tasks/` with no permission prompt. An adopted pane asks first.
- A file larger than 8 KB, or not valid UTF-8, is named but not shown. The
  agent reads it with the Read tool.
- The agent also notes what it read or reviewed for you (PRs, docs,
  incidents), so the weekly summary can include it.
- A plain close keeps the file. A delete moves it to the agent archive, so a
  new task with the same name starts with no notes.

An adopted pane gets the file only in sessions that start after you adopt
it. Codex agents do not get it yet.

### Agent archive and weekly summary

The agent archive is `$AGENTCTL_ARCHIVE_DIR`, else `~/Code/agent-archives`:

```
~/Code/agent-archives/
├── current_state.md              # what you work on, read and review (written by /summarize-week)
├── history/<YYYY-MM-DD>.md       # earlier versions of current_state.md, one for each date
└── <repo>/<task>~<ms>.md         # context files of deleted tasks
```

Each archived file starts with a YAML header: `task`, `repo`, `repo_root`,
`branch`, `goal`, `created` and `archived`. Files that older versions
archived to `<home>/context-archive/` have no header. agentctl still lists
them, with no repo.

`agentctl context ls [--since 7d] [--repo <name>] [--json]` lists every
context file with notes: those of tasks that still exist (closed ones too)
and the archived ones. `--since` takes days (`7d`), a duration (`36h`) or a
date (`2026-11-25`).

`agentctl skills install` adds two Claude Code skills to `~/.claude/skills/`
(or `$CLAUDE_CONFIG_DIR/skills/`, or `--dir`). Run it again after you update
agentctl. It replaces the two skill files if they changed.

| Skill | What it does |
|---|---|
| `/summarize-week [days]` | Reads the context files of the last 7 days (or `days`) and rewrites `current_state.md`: one section for each repo (working on, decided, open, read / reviewed, tasks) and a week log. It first copies the old file to `history/<date>.md`, where `<date>` is the file's `updated:` date. A copy that exists is never replaced. |
| `/current-state [project]` | Reads `current_state.md` and any newer notes, and gives an overview of one project, or of all of them to plan the week. It changes no file. |

Agents do not get `current_state.md` at session start. Run `/current-state`
when you want it.

### After a reboot

A reboot stops the tmux server, so every task shows `disconnected`. The
worktree, the branch and the saved Claude conversation are still there. To
continue a task, select it and press `r`, or run:

```sh
agentctl resume auth-tests   # one task
agentctl resume --all        # every disconnected task
```

agentctl starts `claude --settings <agentctl hooks> --resume <session id>` in
a new tmux session `jpark-<task>` in the task's worktree. Claude continues
the same conversation, and the task shows `starting`, then `ready`.

- The old session stays `disconnected`. The task gets a new session, so
  agentctl never ties a new pane to the old one.
- Prompts that were queued for the old session stay with it. Send them again.
- `r` also resumes a task whose agent stopped or failed. `--all` resumes only
  disconnected tasks.
- agentctl resumes only Claude tasks. It refuses, and says why, when the task
  has no saved conversation id (its hooks never reported one), when its
  worktree is gone, or when the tmux session `jpark-<task>` still exists.
- An adopted task comes back as a task that agentctl started, with
  agentctl's hook settings. Flags you gave the original `claude` are not
  kept.

### Other commands

`agentctl ls [--json] [--closed]` lists tasks by attention section.
`agentctl adopt` lists running claude panes that agentctl doesn't track yet, and
`agentctl adopt %7 --name x` registers one. `agentctl adopt --auto` registers
all of them, from every repository, and names each one after its directory
(`-2`, `-3`, … when the name is taken). The TUI does the same when it starts,
and again when you press `A`. `agentctl tui --no-auto-adopt` turns off the
pass at startup. An adopted pane shows `unknown`
until its hooks report. To enable them, merge `agentctl hooks-snippet` into that
agent's Claude settings. `agentctl help` lists everything.

### Codex

agentctl also tracks [Codex CLI](https://learn.chatgpt.com/docs) agents, with
the same sections, prompt queue and delivery rules as Claude.

- `agentctl new <name> --agent codex --goal "<goal>"` starts Codex in a new
  worktree and tmux session, like Claude. In the popup, `n` has an agent field
  (`←/→` switches claude ⇄ codex).
- `agentctl codex [--name <name>] [codex args…]` runs Codex in the pane you are
  in and tracks it. It registers the pane, runs Codex with agentctl's hooks,
  and records when Codex exits. The pane, your shell, stays open. Run it again
  in the same pane to start a new session on the same task.

Codex asks you to trust new hooks once. The first time, Codex shows a "Review
hooks" screen and the agent is listed under NEEDS YOU as `hook trust: attach to
answer`. Attach and pick "Trust all and continue". agentctl never answers it.

A Codex you start with plain `codex` can't be tracked: Codex then runs its
hooks in a shared background server, which reports the wrong tmux pane.
`agentctl adopt` says so for such a pane. Start it with `agentctl codex`
instead. agentctl's hooks are passed with `-c`, which can replace your own
Codex hooks for the same events in that session. `AGENTCTL_CODEX_CMD`
overrides the Codex command (a JSON array, default `["codex"]`).

A Codex started without a prompt sends no event until you type the first one.
Until then it is listed under INITIALSTATE as `waiting for first prompt ·
attach to start`.

### Where state lives

`$AGENTCTL_HOME`, else `$XDG_STATE_HOME/agentctl`, else
`~/.local/state/agentctl`. This holds `agentctl.db` (SQLite registry and events),
`logs/` (`hook-errors.log`, `deliver.log`, full captures),
`hooks/claude-settings.json` and `tasks/<name>/context.md` (see "Task
context"). The agent archive is outside it (see "Agent archive and weekly
summary"). Key bindings can be overridden in
`$XDG_CONFIG_HOME/agentctl/config.yaml` (`keys: {diff: D}`).

## Troubleshooting

| You see | Do this |
|---|---|
| `tmux not found on PATH` | Install tmux 3.3 or newer (`brew install tmux` / your package manager). |
| `git not found on PATH` | Install git 2.40 or newer. |
| `… is not inside a git repository` | `cd` into the repository (or one of its worktrees) and run the command again. agentctl registers tasks against the main checkout. |
| `… has no commits yet` | Make an initial commit. |
| `warning: git fetch origin main failed …; branched from local main @ <sha>` | The task started from your local `main`. Check your network or your git login, then start new tasks as usual. The task that started keeps its base. |
| `warning: origin/HEAD is not set …` | Run `git remote set-head origin --auto` in the repository. |
| `agent command "claude" not found on PATH` | Install Claude Code, or make `claude` reachable from the shell tmux starts. `AGENTCTL_AGENT_CMD='["/path/to/claude"]'` overrides the command. For Codex: install Codex CLI, or set `AGENTCTL_CODEX_CMD`. |
| `branch jpark/<name> already exists` | Pick another task name, or delete the old branch yourself if you are done with it. |
| `worktree path … already exists` | Pick another task name, or move that directory out of `../<repo>-worktrees/`. |
| `tmux session jpark-<name> already exists` | Pick another name, or close that session. |
| `task "<name>" already exists` | Names are unique per registry. `agentctl ls --closed` lists every task. |
| `task "<name>" is closed but still holds its name` | Run `agentctl close --delete <name>`, or press `x` on the closed task in the TUI (`/closed` lists it). Then use the name again. |
| `refusing to delete …: its agent still runs` | agentctl did not start that agent, so it will not stop it. Exit the agent, then delete again. |
| `cannot open registry …` | The banner names the path. Check its permissions, or point `AGENTCTL_HOME` at a writable directory. |
| `silent since launch · attach to check` with `folder trust: attach to answer` | Claude is showing its folder-trust dialog (each new worktree is a new path). agentctl never answers it: attach (`↵ ↵`), pick "Yes, I trust this folder" if you do, then detach. Prompts sent meanwhile stay queued. |
| Agent stays `starting`, then `silent since launch · attach to check` | No hook arrived within 30 s and no folder-trust dialog was seen. Attach (`↵ ↵`): Claude is usually waiting on its login dialog. |
| INITIALSTATE · `no events yet` | The agent has not sent its first hook event. For an adopted pane, no hooks are installed: merge `agentctl hooks-snippet` into its Claude settings, or attach and type the prompt yourself. A Codex agent sends nothing until its first prompt. |
| `hook trust: attach to answer` | Codex is showing its hook-trust screen. agentctl never answers it: attach, pick "Trust all and continue" if you trust agentctl's hooks, then detach. You trust them once. |
| `codex not running in pane · attach to check` | The pane of an `agentctl codex` task no longer runs Codex, so nothing is pasted. Run `agentctl codex` in that pane again. |
| `agentctl codex is not running inside pane …` / `AGENTCTL_TMUX_SOCKET names a different tmux server` | `agentctl codex` only tracks the pane it runs in, on that pane's own tmux server. Run it directly in the tmux pane you want tracked, and unset `AGENTCTL_TMUX_SOCKET` if it points elsewhere. |
| `agentctl codex runs the interactive Codex TUI` | `agentctl codex` only wraps the TUI (`codex`, `codex resume`, `codex fork`). Run other subcommands such as `codex exec` directly; they are not tracked. |
| `unknown` on an adopted agent; prompts say `queued · attach to deliver` | Its hooks reported before, but the state was lost. The next hook fixes it. Until then attach and type the prompt yourself. |
| `disconnected · pane_missing` / `identity_mismatch` / `server_gone` | The pane was killed, or the tmux server restarted and reused its id. agentctl never re-attributes it to another pane. Press `r` or run `agentctl resume <name>` to continue the saved Claude conversation in a new session (see "After a reboot"). You can still inspect it with `d`, or close it with `x`. |
| `cannot resume "<name>": …` | The message says why. `its agent is still …`: the agent runs, so attach to it. `no Claude conversation id was saved`: its hooks never reported one, so start a new task. `its worktree … is gone`, `tmux session jpark-<name> still exists`: restore the worktree, or kill that session, then resume again. |
| `message unconfirmed · attach to check` | A prompt was pasted but Claude Code never confirmed it within 15 s. Attach and look. It is never pasted again automatically. |
| `queued · state stale — attach to deliver` | A hook could not be recorded, so the state may be wrong. The next recorded hook clears this. Until then nothing is pasted. |
| `attach refused: …` | The pane is gone or reused. agentctl will not focus a pane it cannot verify. |
| `refusing to stop …` | `--stop` only kills a session agentctl launched and can still verify. Plain `close` always works. |
| Hook errors | `agentctl hook` never blocks Claude: it always exits 0 and logs to `<home>/logs/hook-errors.log`. |

## Development

```sh
scripts/doctor.sh                           # the gate: gofmt, go vet, go test -race ./..., go mod tidy -diff
go test -race -count=10 ./internal/e2e      # Phase-1 acceptance tests (real TUI, tmux, git, fakeagent)
DEMO_AGENT=fakeagent scripts/demo.sh        # the two-agent demo, hermetic (also run by go test)
DEMO_AGENT=claude scripts/demo.sh           # the same with real Claude Code (by hand; uses your login)
```

Tests never touch your tmux server, `~/.claude` or `$HOME`. Every test gets an
isolated `tmux -L agentctl-test-<rand>` server, a temp repo and a temp
`AGENTCTL_HOME`. The demo uses `tmux -L agentctl-demo`, so you can watch it
with `tmux -L agentctl-demo attach`. Design, invariants and open questions are in
[docs/ARCHITECTURE.md](docs/ARCHITECTURE.md). The map from acceptance criteria
and invariants to tests is in
[docs/notes/m3-acceptance-e2e.md](docs/notes/m3-acceptance-e2e.md).
