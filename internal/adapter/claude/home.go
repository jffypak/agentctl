package claude

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/jffypak/agentctl/internal/paths"
)

// The home Claude (`agentctl home`) is a plain Claude Code session that
// answers questions about the user's tasks. It is not a task: it gets no
// agentctl hooks, only permissions that let it run the read commands without
// a prompt, deny the commands that change tasks, and allow /summarize-week
// to write current_state.md. The deny list guards against mistakes; it is
// not a security boundary.

//go:embed home_brief.md
var homeBrief string

// homeReadCommands are the agentctl subcommands the home Claude may run
// without a prompt; homeDeniedCommands change tasks and are denied.
var (
	homeReadCommands   = []string{"ls", "show", "diff", "context", "stats"}
	homeDeniedCommands = []string{"send", "close", "new", "adopt", "codex"}
	homeGHRules        = []string{"Bash(gh pr list:*)", "Bash(gh pr view:*)", "Bash(gh pr status:*)", "Bash(gh pr checks:*)", "Bash(gh search prs:*)"}
)

// homeSettingsFile has no hooks key: the home Claude never reports state.
type homeSettingsFile struct {
	Permissions permissions `json:"permissions"`
	StatusLine  statusLine  `json:"statusLine"`
}

// HomeSettingsPath is the home Claude's --settings file.
func HomeSettingsPath(home string) string {
	return filepath.Join(paths.ForHome(home).Hooks, "claude-home-settings.json")
}

// HomeSettingsJSON renders the home Claude's settings for the agentctl
// binary, the agentctl home and the archive directory (its working
// directory). It is deterministic.
func HomeSettingsJSON(agentctlPath, home, archive string) ([]byte, error) {
	if err := validateAgentctlPath(agentctlPath); err != nil {
		return nil, err
	}
	for name, p := range map[string]string{"agentctl home": home, "archive": archive} {
		if !filepath.IsAbs(p) || strings.ContainsAny(p, "\x00\n\r") {
			return nil, fmt.Errorf("claude: %s %q is not a clean absolute path", name, p)
		}
	}
	archive = filepath.Clean(archive)
	agentctl := func(sub string) []string {
		return []string{"Bash(agentctl " + sub + ":*)", "Bash(" + agentctlPath + " " + sub + ":*)"}
	}
	var allow, deny []string
	for _, s := range homeReadCommands {
		allow = append(allow, agentctl(s)...)
	}
	allow = append(allow, homeGHRules...)
	// "//" starts an absolute path in a Claude Code permission rule.
	state := "/" + filepath.Join(archive, paths.CurrentStateFile)
	// Only current_state.md is writable without a prompt. An Edit(path) rule
	// covers every file-editing tool (Claude Code ignores Write(path) rules).
	// /summarize-week's own allowed-tools cover its mkdir and cp; a broad cp
	// or mkdir rule here would let a session that reads untrusted PR text
	// create files anywhere.
	allow = append(allow,
		"Read(/"+archive+"/**)", "Read(/"+paths.ForHome(home).Tasks+"/**)",
		"Edit("+state+")",
	)
	for _, s := range homeDeniedCommands {
		deny = append(deny, agentctl(s)...)
	}
	doc := homeSettingsFile{
		Permissions: permissions{Allow: allow, Deny: deny},
		StatusLine:  statusLine{Type: "command", Command: StatusLineCommand(agentctlPath)},
	}
	b, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("claude: render home settings: %w", err)
	}
	return append(b, '\n'), nil
}

// EnsureHomeSettings makes sure the home settings file exists and is
// current, and returns its path. Same rules as EnsureSettings: mode 0600,
// written atomically, left alone when it already matches.
func (a *Adapter) EnsureHomeSettings(home, archive string) (string, error) {
	want, err := HomeSettingsJSON(a.cfg.AgentctlPath, home, archive)
	if err != nil {
		return "", err
	}
	path := HomeSettingsPath(home)
	if current(path, want) {
		return path, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", fmt.Errorf("claude: create %s: %w", filepath.Dir(path), err)
	}
	if err := writeAtomic(path, want); err != nil {
		return "", err
	}
	return path, nil
}

// HomeBrief is the text the home Claude gets with --append-system-prompt.
func HomeBrief(agentctlPath string) string {
	return strings.ReplaceAll(homeBrief, "{{agentctl}}", agentctlPath)
}

// HomeLaunchArgv is the home Claude's argv: prefix + --settings <file>
// --append-system-prompt <brief>. The brief is one element. The prefix is
// the task agent command (AGENTCTL_AGENT_CMD), which may skip or relax
// permission prompts; those flags are dropped, so the home Claude still asks
// before anything its settings do not allow.
func HomeLaunchArgv(prefix []string, settingsFile, brief string) []string {
	var kept []string
	for i := 0; i < len(prefix); i++ {
		switch a := prefix[i]; {
		case a == "--dangerously-skip-permissions", a == "--allow-dangerously-skip-permissions",
			strings.HasPrefix(a, "--permission-mode="):
		case a == "--permission-mode":
			i++ // and its value
		default:
			kept = append(kept, a)
		}
	}
	return append(LaunchArgv(kept, settingsFile, ""), "--append-system-prompt", brief)
}
