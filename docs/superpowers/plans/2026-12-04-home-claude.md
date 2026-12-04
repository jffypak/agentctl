# Home Claude Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `agentctl home` opens a tmux session with the agentctl list, a read-only "home" Claude Code session under it, and the `--split` dock on the right.

**Architecture:** Home panes carry a tmux pane option `@agentctl_home` (`list` or `claude`). The tmux layer reads it in pane snapshots and window listings. The controller uses it to make the dock full height, to keep the home Claude out of adopt, and to build or repair the session. The Claude adapter writes a separate settings file (permissions and status line, no hooks) and an embedded brief for `--append-system-prompt`.

**Tech Stack:** Go 1.27, tmux ≥ 3.3, Claude Code CLI. Tests use `internal/testenv` (isolated tmux server, temp home).

**Spec:** `docs/superpowers/specs/2026-12-03-home-claude-design.md`

## Global Constraints

- Work on branch `jpark/home-claude`, not on `main`.
- The home tmux session name is exactly `agentctl-home`. Do not use `claude.SessionPrefix`.
- The docked agent width stays `tmux.DockSplitPercent` (`60%`).
- `agentctl tui --split` must not change when the window has no `claude` home pane.
- The home Claude starts with no agentctl hooks and no `AGENTCTL_TASK_ID`.
- The home settings file has mode `0600` and is written atomically, like `EnsureSettings`.
- The home Claude's working directory is `Paths.ContextArchive`.
- Gate before each commit: `go test -race ./<changed packages>/...`. Gate before the last commit: `scripts/check.sh`.
- Commit messages: Conventional Commits prefix, then ASD-STE100 style (short sentences, active voice). End each with `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`.

**Plan call (not in the spec):** the spec says `@agentctl_home` = `1`. This plan uses two values, `list` and `claude`, so `agentctl home` can find and restart a missing pane (the spec leaves that case to the builder). Only `claude` counts for the adopt skip and the full-height dock.

## Review Focus

1. **Adopt race.** Another agentctl TUI can auto-adopt between the moment the Claude pane starts and the moment its `@agentctl_home` option is set. Expected: the pane is never adopted. Covered by the session-name rule and its test in Task 3.
2. **The user quits one home pane** (`q` in the list, `/exit` in Claude). Expected: `agentctl home` starts that pane again in its place and does not touch the other one. Test in Task 5.
3. **No archive directory yet** (new machine). Expected: `agentctl home` creates it with mode `0700` and starts Claude there. Test in Task 5.
4. **`agentctl` is not on the home Claude's `PATH`.** Expected: the allow and deny rules also match the absolute binary path. Test in Task 4.
5. **An archive path with a space.** Expected: rules hold the exact cleaned path, and the settings JSON stays valid. Test in Task 4.

---

### Task 1: tmux layer: home role, full-height split, pane helpers

**Files:**
- Create: `internal/tmux/home.go`
- Modify: `internal/tmux/panes.go` (`paneFormat`, `paneFields`, `Pane`, `parsePane`)
- Modify: `internal/tmux/dock.go` (`WindowPane`, `windowPaneFormat`, `WindowPanes`, `SplitPlaceholderCommand`, `SplitPlaceholder`)
- Test: `internal/tmux/home_test.go`, `internal/tmux/home_integration_test.go`

**Interfaces:**
- Produces:
  - `const OptHome = "@agentctl_home"`, `const HomeRoleList = "list"`, `const HomeRoleClaude = "claude"` (in `home.go`).
  - `func homeRole(s string) string`: returns `s` when it is `list` or `claude`, else `""`.
  - `Pane.HomeRole string` and `WindowPane.HomeRole string`.
  - `func SplitPlaceholderCommand(host, text string, fullHeight bool) []string`
  - `func (c Client) SplitPlaceholder(ctx context.Context, host, text string, fullHeight bool) (string, error)`
  - `type SplitPaneSpec struct { Target, Dir string; Above bool; Argv []string }`
  - `func SplitPaneCommand(spec SplitPaneSpec) ([]string, error)`
  - `func (c Client) SplitPane(ctx context.Context, spec SplitPaneSpec) (string, error)`: returns the new pane id.
  - `func (c Client) SetPaneOption(ctx context.Context, pane, name, value string) error`
  - `func (c Client) SetWindowOption(ctx context.Context, target, name, value string) error`

- [ ] **Step 1: Write the failing unit tests** in `internal/tmux/home_test.go` (package `tmux`):

```go
func TestSplitPlaceholderCommandFullHeight(t *testing.T) {
	got := SplitPlaceholderCommand("%1", "x", true)
	want := []string{"split-window", "-h", "-f", "-d", "-l", "60%", "-t", "%1", "-P", "-F", "#{pane_id}",
		"--", "sh", "-c", placeholderScript, "agentctl-placeholder", "x"}
	if !reflect.DeepEqual(got, want) { t.Fatalf("got %q", got) }
	if slices.Contains(SplitPlaceholderCommand("%1", "x", false), "-f") { t.Fatal("-f without fullHeight") }
}

func TestSplitPaneCommand(t *testing.T) {
	got, err := SplitPaneCommand(SplitPaneSpec{Target: "%3", Dir: "/a b", Argv: []string{"claude", "--settings", "/s"}})
	// want: split-window -v -d -l 50% -t %3 -c <EscapeFormat("/a b")> -P -F #{pane_id} -- claude --settings /s
	// Above: true adds "-b" right after "-v".
	// errors: Target not "%N"; Dir not absolute; len(Argv) < 2; NUL in any Argv element.
}

func TestParsePaneHomeRole(t *testing.T) {
	// a list-panes line with "claude" in the new field parses to HomeRole "claude";
	// "" and "bogus" parse to "".
}
```

- [ ] **Step 2: Run them and see them fail**

Run: `go test ./internal/tmux/ -run 'TestSplitPlaceholderCommandFullHeight|TestSplitPaneCommand|TestParsePaneHomeRole'`
Expected: FAIL (compile errors: wrong argument count, undefined `SplitPaneSpec`, no `HomeRole` field).

- [ ] **Step 3: Implement**

- `paneFormat`: insert `#{@agentctl_home}` right before `#{session_name}`. It is fixed-shape. The free-form fields stay last. `paneFields` becomes 12. Shift the indexes in `parsePane`, and set `HomeRole: homeRole(f[8])`.
- `windowPaneFormat`: append `\t#{@agentctl_home}`. `WindowPanes` expects 4 fields.
- `SplitPlaceholderCommand`: insert `-f` after `-h` when `fullHeight` is true. Update the existing callers (`controller.Dock`, `dock_integration_test.go`) to pass `false` for now.
- `SetPaneOption` runs `set-option -p -t <pane> <name> <value>`. `SetWindowOption` runs `set-option -w -t <target> <name> <value>`. Both check the pane id with `isTmuxID` and refuse a NUL byte.

- [ ] **Step 4: Write the integration test** in `internal/tmux/home_integration_test.go` (package `tmux_test`, same setup as `TestDockRoundTripIntegration`):

`TestHomeLayoutIntegration`:
- `new-session -d -s dash -- sleep 3600`. Take its pane id as `host`.
- `SplitPane(ctx, SplitPaneSpec{Target: host, Dir: t.TempDir() (realpath), Argv: {"sleep","3600"}})` returns `below`.
- `SetPaneOption(ctx, below, tmux.OptHome, tmux.HomeRoleClaude)`.
- `SplitPlaceholder(ctx, host, "p", true)` returns `slot`.
- Assert: `#{pane_height}` of `slot` equals `#{window_height}`. `#{pane_top}` of `below` is greater than that of `host`.
- Assert: `WindowPanes(ctx, host)` reports `HomeRole == "claude"` for `below` only.
- Assert: `Snapshot` reports `HomeRole == "claude"` for `below`.

- [ ] **Step 5: Run the package tests**

Run: `go test -race ./internal/tmux/`
Expected: PASS, including the existing dock and pane tests.

- [ ] **Step 6: Commit**

```bash
git add internal/tmux
git commit -m "feat(tmux): read the home pane role and split full height

Pane listings now read the @agentctl_home pane option.
SplitPlaceholder can make a full-height pane.
Add SplitPane, SetPaneOption and SetWindowOption for the home layout."
```

---

### Task 2: controller: full-height dock in the home window

**Files:**
- Modify: `internal/controller/dock.go` (`Dock`)
- Test: `internal/controller/dock_home_test.go`

**Interfaces:**
- Consumes: `WindowPane.HomeRole`, `tmux.HomeRoleClaude`, `Client.SplitPlaceholder(ctx, host, text, fullHeight)` (Task 1).
- Produces: no new names.

- [ ] **Step 1: Write the failing test** `TestDockFullHeightOnlyInHomeWindow`. Use `newFixture(t, sleepAgent)` and `piNewTask(t, f.ctl, f.repo, "demo")`. Then build two dashboard windows on `f.srv`, each with a host pane and a pane under it (`split-window -v`):
  - In window A, set `@agentctl_home` = `claude` on the lower pane. Open a controller with `TMUX=<f.srv.Socket>,1,0` and `TMUX_PANE=<host A>`, and call `Dock(ctx, "demo")`. Assert that the agent pane's `#{pane_height}` equals `#{window_height}`.
  - In window B, set no option. Do the same. Assert that the agent pane's height is less than the window height, which is the current behavior.

- [ ] **Step 2: Run it and see it fail**

Run: `go test ./internal/controller/ -run TestDockFullHeightOnlyInHomeWindow`
Expected: FAIL on the window A height assertion.

- [ ] **Step 3: Implement** In `Dock`, while it loops over `panes`, set `full := true` when any pane has `HomeRole == tmux.HomeRoleClaude`. Pass `full` to `SplitPlaceholder`.

- [ ] **Step 4: Run the package tests**

Run: `go test -race ./internal/controller/`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/controller/dock.go internal/controller/dock_home_test.go
git commit -m "feat(dock): use the full window height beside the home Claude

When the dashboard window has a home Claude pane, the docked agent
takes the full right side. Other windows do not change."
```

---

### Task 3: controller: adopt skips and refuses home panes

**Files:**
- Create: `internal/controller/home.go` (only `HomeSession`, `ErrHomePane` and `isHomePane` in this task)
- Modify: `internal/controller/adopt.go` (`ListAdoptCandidates`, `adoptablePane`)
- Test: `internal/controller/adopt_home_test.go`

**Interfaces:**
- Consumes: `tmux.Pane.HomeRole` (Task 1).
- Produces:
  - `const HomeSession = "agentctl-home"`
  - `var ErrHomePane = errors.New("home pane")`
  - `func isHomePane(p tmux.Pane) bool`: true when `p.HomeRole != ""` or `p.SessionName == HomeSession`. The session-name rule closes the adopt race (Review Focus 1). Panes already registered, such as docked agents, are excluded earlier and are not affected.

- [ ] **Step 1: Write the failing test** `TestAdoptSkipsAndRefusesHomePanes`. Use `newAdoptFixture(t)`. Create two `/bin/sleep 600` panes with `f.userPane`:
  - `tagged` in session `work`, then set `@agentctl_home` = `claude` on it;
  - `named` in session `agentctl-home`, with no option.

  Assert:
  - `ListAdoptCandidates(ctx, CandidateQuery{})` and `CandidateQuery{All: true}` list neither pane.
  - `Adopt(ctx, AdoptRequest{PaneID: tagged.PaneID, Name: "x"})` returns an error where `errors.Is(err, ErrHomePane)` is true, and the message contains `home Claude`. The same holds for `named`.
  - `AutoAdopt(ctx)` registers nothing (`count(t, f.ctl, "tasks")` does not change).

- [ ] **Step 2: Run it and see it fail**

Run: `go test ./internal/controller/ -run TestAdoptSkipsAndRefusesHomePanes`
Expected: FAIL (undefined `ErrHomePane`).

- [ ] **Step 3: Implement**
  - In `ListAdoptCandidates`, the `open` filter also drops `isHomePane(p)`.
  - In `adoptablePane`, after the `PaneOwner` check, return `userErr(ErrHomePane, nil, "pane %s is the agentctl home Claude; it is not a task", paneID)` when `isHomePane(pane)`.

- [ ] **Step 4: Run the package tests**

Run: `go test -race ./internal/controller/`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/controller
git commit -m "feat(adopt): do not adopt the home Claude

Adopt and auto-adopt skip panes that have the home role or that are in
the agentctl-home session. agentctl adopt %N refuses them with an error."
```

---

### Task 4: Claude adapter: home settings, brief and argv

**Files:**
- Create: `internal/adapter/claude/home.go`, `internal/adapter/claude/home_brief.md`
- Modify: `internal/adapter/claude/settings.go` (add `Deny []string \`json:"deny,omitempty"\`` to `permissions`)
- Test: `internal/adapter/claude/home_test.go`

**Interfaces:**
- Produces:
  - `func HomeSettingsPath(home string) string`: returns `<home>/hooks/claude-home-settings.json`.
  - `func HomeSettingsJSON(agentctlPath, home, archive string) ([]byte, error)`: deterministic, two-space indent, trailing newline. Top-level keys are only `permissions` and `statusLine`.
  - `func (a *Adapter) EnsureHomeSettings(home, archive string) (string, error)`: same write rules as `EnsureSettings` (reuse `current` and `writeAtomic`).
  - `func HomeBrief(agentctlPath string) string`: the embedded brief with `{{agentctl}}` replaced by `agentctlPath`.
  - `func HomeLaunchArgv(prefix []string, settingsFile, brief string) []string`: `prefix + --settings <file> --append-system-prompt <brief>`. The brief is one element.

**Rules** (`A` = cleaned absolute archive, `T` = `paths.ForHome(home).Tasks`, `X` = the absolute `agentctlPath`; `//` starts an absolute path in a rule, as in `renderSettings`):
- allow, for each `s` in `ls show diff context stats`: `Bash(agentctl s:*)` and `Bash(X s:*)`
- allow: `Bash(gh pr list:*)`, `Bash(gh pr view:*)`, `Bash(gh pr status:*)`, `Bash(gh pr checks:*)`, `Bash(gh search prs:*)`
- allow: `Read(/A/**)`, `Read(/T/**)`, `Edit(/A/current_state.md)`, `Write(/A/current_state.md)`, `Bash(mkdir -p A/history)`, `Bash(cp -n:*)`
- deny, for each `s` in `send close new adopt codex`: `Bash(agentctl s:*)` and `Bash(X s:*)`
- no deny rule on `Edit` or `Write`
- `statusLine` = `StatusLineCommand(agentctlPath)`

**Brief:** cover the points in the spec's "Brief" list. Keep it under 60 lines. It must contain these exact strings: `agentctl ls --json`, `read-only`, `/summarize-week`, `↵`, `{{agentctl}}`.

- [ ] **Step 1: Write the failing tests** in `home_test.go`:
  - `TestHomeSettingsJSONRules`: use archive `/tmp/a b/arch` and agentctl path `/opt/agentctl/bin/agentctl`. Unmarshal the JSON. Assert that the top-level keys are exactly `permissions` and `statusLine`. Assert that allow contains `Bash(agentctl ls:*)`, `Bash(/opt/agentctl/bin/agentctl ls:*)`, `Write(//tmp/a b/arch/current_state.md)` and `Bash(mkdir -p /tmp/a b/arch/history)`. Assert that deny contains `Bash(agentctl send:*)` and `Bash(/opt/agentctl/bin/agentctl send:*)`. Assert that no deny entry starts with `Edit` or `Write`. Assert that two calls return equal bytes.
  - `TestHomeSettingsJSONRejectsBadPaths`: a relative archive, or an archive with `\n`, returns an error.
  - `TestEnsureHomeSettings`: the file has mode `0600`. A second call leaves the modification time unchanged.
  - `TestHomeBrief`: the result contains `/opt/x/agentctl ls`, `read-only`, `/summarize-week` and `↵`, and does not contain `{{agentctl}}`.
  - `TestHomeLaunchArgv`: `HomeLaunchArgv([]string{"claude"}, "/s.json", "b r")` equals `{"claude","--settings","/s.json","--append-system-prompt","b r"}`.
  - Add one line to the existing settings test that checks that `LaunchSettingsJSON` output still has no `deny` key.

- [ ] **Step 2: Run them and see them fail**

Run: `go test ./internal/adapter/claude/ -run 'Home|Launch'`
Expected: FAIL (undefined names).

- [ ] **Step 3: Implement** `home.go` and `home_brief.md` (`//go:embed home_brief.md`). Validate `archive` and `home` like `renderSettings` validates `home`.

- [ ] **Step 4: Run the package tests**

Run: `go test -race ./internal/adapter/claude/`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/adapter/claude
git commit -m "feat(claude): add the home Claude settings and brief

The home settings allow the read commands and /summarize-week.
They deny agentctl send, close, new, adopt and codex.
They have no hooks."
```

---

### Task 5: controller: build, repair and switch to the home session

**Files:**
- Modify: `internal/controller/home.go`
- Test: `internal/controller/home_test.go`

**Interfaces:**
- Consumes: Task 1 (`SplitPane`, `SetPaneOption`, `SetWindowOption`, `HomeRole*`, `OptHome`), Task 3 (`HomeSession`), Task 4 (`EnsureHomeSettings`, `HomeBrief`, `HomeLaunchArgv`), and the existing `agentCommand(claude.Name)`, `lookPath`, `tmux.NewSession`, `HasSession`, `Snapshot`, `SwitchClient`.
- Produces:
  - `var ErrNotInTmux = errors.New("not in tmux")`, `var ErrHomeSessionTaken = errors.New("home session name taken")`
  - `type HomeResult struct { Created bool; Started []string /* roles started: "list", "claude" */; ListPane, ClaudePane string }`
  - `func (c *Controller) EnsureHome(ctx context.Context) (HomeResult, error)`
  - `func (c *Controller) SwitchHome(ctx context.Context) error`: runs `SwitchClient(ctx, "="+HomeSession+":")`.

**Behavior of `EnsureHome`:**
1. Socket from `TMUX`. If it is empty, return `userErr(ErrNotInTmux, nil, "agentctl home runs inside tmux (start tmux, then run agentctl home)")`.
2. Resolve the Claude argv: `agentCommand(claude.Name)`, then `lookPath(argv[0])` (use `ErrAgentMissing` as in `requireTools`). Create `Paths.ContextArchive` with mode `0700`. Call `EnsureHomeSettings(c.paths.Home, c.paths.ContextArchive)`.
3. List pane argv: `{c.agentctlPath, "tui", "--split"}`. Claude pane argv: `claude.HomeLaunchArgv(resolvedArgv, settings, claude.HomeBrief(c.agentctlPath))`. Both panes start in `Paths.ContextArchive`.
4. **No session:** `NewSession` with the list argv, then `SetWindowOption(remain-on-exit, off)`. This overrides `NewSessionCommands`, so a pane closes when its program exits. Set the role `list`. `SplitPane` below the list with the Claude argv, then set the role `claude`. `Created = true`.
5. **The session exists:** take a `Snapshot`. Find the panes in session `agentctl-home` by `HomeRole`.
   - If neither role is found, return `userErr(ErrHomeSessionTaken, nil, "tmux session agentctl-home exists but has no agentctl home panes (rename or kill it, then retry)")`.
   - If `claude` is missing, `SplitPane` below the list pane.
   - If `list` is missing, `SplitPane` with `Above: true` over the Claude pane.
   - Set the role on each new pane, and record it in `Started`.
6. Fill `ListPane` and `ClaudePane`.

- [ ] **Step 1: Write the failing tests** (real `testenv` server, `TMUX=<socket>,1,0`). Set `AGENTCTL_AGENT_CMD` to `["sh","-c","printf '%s\\n' \"$@\" > <dir>/argv; exec sleep 600","agent"]`. Open the controller with `AgentctlPath` set to a temp script `#!/bin/sh` + `exec sleep 600`.
  - `TestEnsureHomeCreatesLayout`: `Created` is true. The session `agentctl-home` has 2 panes, with roles `list` (on top) and `claude`. The Claude pane's `#{pane_current_path}` equals the archive dir. The archive dir has mode `0700`. The `argv` file holds `--settings`, the home settings path, `--append-system-prompt`, and a brief line that contains `read-only`. Window option `remain-on-exit` is `off`.
  - `TestEnsureHomeIsIdempotent`: the second call returns `Created == false`, an empty `Started` and the same pane ids.
  - `TestEnsureHomeRestartsMissingPane`: kill the Claude pane. `EnsureHome` returns `Started == ["claude"]`, and the list pane id does not change. Then kill the list pane. It returns `Started == ["list"]`, and the new list pane is above the Claude pane.
  - `TestEnsureHomeRefusesForeignSession`: create session `agentctl-home` by hand. `errors.Is(err, ErrHomeSessionTaken)` is true.
  - `TestEnsureHomeOutsideTmux`: `TMUX` is unset. `errors.Is(err, ErrNotInTmux)` is true, and the call writes nothing (the home settings file does not exist).

- [ ] **Step 2: Run them and see them fail**

Run: `go test ./internal/controller/ -run TestEnsureHome`
Expected: FAIL (undefined `EnsureHome`).

- [ ] **Step 3: Implement** `EnsureHome` and `SwitchHome` in `home.go`.

- [ ] **Step 4: Run the package tests**

Run: `go test -race ./internal/controller/`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/controller/home.go internal/controller/home_test.go
git commit -m "feat(home): build and repair the agentctl-home session

EnsureHome creates the list pane and the home Claude pane under it.
If one pane is gone, it starts that pane again.
It refuses an agentctl-home session that has no home panes."
```

---

### Task 6: `agentctl home` command and README

**Files:**
- Create: `cmd/agentctl/cmd_home.go`
- Modify: `cmd/agentctl/commands.go` (add the table row after `tui`, and change the "complete from day one" comment so it no longer says the table never changes)
- Modify: `README.md` (add a "Home Claude" section after "Dashboard pane")
- Test: `cmd/agentctl/cmd_home_test.go`

**Interfaces:**
- Consumes: `EnsureHome`, `SwitchHome`, `HomeResult`, `ErrNotInTmux` (Task 5).
- Produces: `func cmdHome(ctx context.Context, sys *system, args []string) int`. Table row: `{"home", "home: open the agentctl-home tmux session (list, home Claude, docked agent)", cmdHome}`.

**Output** (stdout, one line each):
- created: `created agentctl-home: list <pane>, home Claude <pane>`
- restarted: `started again in agentctl-home: <roles, comma-separated>`
- then, if `SwitchHome` fails: print `open it with: tmux switch-client -t agentctl-home` and exit 0. The session exists, so the main work is done.

- [ ] **Step 1: Write the failing tests** with `piRun` and a `cliFixture` (same pattern as `cmd_adopt_test.go`):
  - `TestHomeUsage`: `agentctl home extra` exits with `exitUsage`, and stderr contains `usage: agentctl home`.
  - `TestHomeOutsideTmux`: `TMUX` is unset. The command exits non-zero, and stderr contains `runs inside tmux`.
  - `TestHomeCreates`: the test server has no client, so the switch fails. The command exits 0, and stdout contains `created agentctl-home` and `tmux switch-client -t agentctl-home`.
  - `TestHelpListsHome`: `agentctl help` lists `home`.

- [ ] **Step 2: Run them and see them fail**

Run: `go test ./cmd/agentctl/ -run 'Home'`
Expected: FAIL (unknown command `home`).

- [ ] **Step 3: Implement** `cmd_home.go`, the table row, and the README section. The README section covers: what `agentctl home` does, the three-pane layout sketch from the spec, what the home Claude can and cannot run, that it is not a task, `/summarize-week` from the home Claude, and how to get a missing pane back (run `agentctl home` again).

- [ ] **Step 4: Run the full gate**

Run: `scripts/check.sh`
Expected: exits 0.

- [ ] **Step 5: Manual check with real Claude** (report the result; do not skip it):
  - `make build && bin/agentctl home` inside tmux. Confirm the three panes.
  - Ask the home Claude "which session needs me?". Confirm that `agentctl ls --json` runs with no prompt.
  - Ask it to send a prompt to a task. Confirm that the deny rule blocks `agentctl send`.
  - Press `↵` on a task. Confirm that the agent docks full height on the right.

- [ ] **Step 6: Commit**

```bash
git add cmd/agentctl README.md
git commit -m "feat(cli): add agentctl home

agentctl home opens the agentctl-home tmux session. It holds the list,
the home Claude and the docked agent."
```
