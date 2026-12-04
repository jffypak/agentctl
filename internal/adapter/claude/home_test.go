package claude_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jffypak/agentctl/internal/adapter/claude"
)

const homeAgentctl = "/opt/agentctl/bin/agentctl"

func homeRules(t *testing.T, b []byte) (keys []string, allow, deny []string, status string) {
	t.Helper()
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, b)
	}
	for k := range doc {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	var perms struct{ Allow, Deny []string }
	var sl struct{ Type, Command string }
	if err := json.Unmarshal(doc["permissions"], &perms); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(doc["statusLine"], &sl); err != nil {
		t.Fatal(err)
	}
	return keys, perms.Allow, perms.Deny, sl.Command
}

func TestHomeSettingsJSONRules(t *testing.T) {
	home := t.TempDir()
	b, err := claude.HomeSettingsJSON(homeAgentctl, home, "/tmp/a b/arch/")
	if err != nil {
		t.Fatal(err)
	}
	keys, allow, deny, status := homeRules(t, b)
	if !reflect.DeepEqual(keys, []string{"permissions", "statusLine"}) {
		t.Fatalf("top-level keys = %v (the home Claude gets no hooks)", keys)
	}
	tasks := "Read(/" + filepath.Join(home, "tasks") + "/**)"
	for _, want := range []string{
		"Bash(agentctl ls:*)", "Bash(" + homeAgentctl + " ls:*)", "Bash(agentctl context:*)", "Bash(gh pr list:*)",
		"Bash(gh search prs:*)", "Read(//tmp/a b/arch/**)", tasks, "Edit(//tmp/a b/arch/current_state.md)",
	} {
		if !slices.Contains(allow, want) {
			t.Errorf("allow is missing %q: %q", want, allow)
		}
	}
	// /summarize-week's own allowed-tools cover its mkdir and cp; an unpinned
	// cp or mkdir rule would let the session create files anywhere.
	for _, a := range allow {
		// Claude Code ignores Write(path) rules and warns at start: Edit(path)
		// rules cover every file-editing tool.
		if strings.HasPrefix(a, "Bash(cp") || strings.HasPrefix(a, "Bash(mkdir") || strings.HasPrefix(a, "Write(") {
			t.Errorf("allow has the file command rule %q", a)
		}
	}
	for _, want := range []string{"Bash(agentctl send:*)", "Bash(" + homeAgentctl + " send:*)", "Bash(agentctl close:*)",
		"Bash(agentctl new:*)", "Bash(agentctl adopt:*)", "Bash(agentctl codex:*)"} {
		if !slices.Contains(deny, want) {
			t.Errorf("deny is missing %q: %q", want, deny)
		}
	}
	for _, d := range deny {
		if strings.HasPrefix(d, "Edit") || strings.HasPrefix(d, "Write") {
			t.Errorf("deny %q would block /summarize-week", d)
		}
	}
	if status != claude.StatusLineCommand(homeAgentctl) {
		t.Errorf("statusLine = %q", status)
	}
	again, _ := claude.HomeSettingsJSON(homeAgentctl, home, "/tmp/a b/arch/")
	if string(again) != string(b) || !strings.HasSuffix(string(b), "}\n") {
		t.Fatal("output is not deterministic or has no trailing newline")
	}
	launch, err := claude.LaunchSettingsJSON(homeAgentctl, home)
	if err != nil || strings.Contains(string(launch), `"deny"`) {
		t.Fatalf("task launch settings gained a deny key (%v):\n%s", err, launch)
	}
}

func TestHomeSettingsJSONRejectsBadPaths(t *testing.T) {
	home := t.TempDir()
	for _, archive := range []string{"", "rel/arch", "/tmp/a\nb"} {
		if _, err := claude.HomeSettingsJSON(homeAgentctl, home, archive); err == nil {
			t.Errorf("archive %q: want an error", archive)
		}
	}
	if _, err := claude.HomeSettingsJSON(homeAgentctl, "rel", "/tmp/arch"); err == nil {
		t.Error("relative home: want an error")
	}
	if _, err := claude.HomeSettingsJSON("agentctl", home, "/tmp/arch"); err == nil {
		t.Error("relative agentctl path: want an error")
	}
}

func TestEnsureHomeSettings(t *testing.T) {
	home := t.TempDir()
	a := claude.New(claude.Config{AgentctlPath: homeAgentctl})
	p, err := a.EnsureHomeSettings(home, "/tmp/arch")
	if err != nil {
		t.Fatal(err)
	}
	if p != claude.HomeSettingsPath(home) || p != filepath.Join(home, "hooks", "claude-home-settings.json") {
		t.Fatalf("path = %s", p)
	}
	fi, err := os.Stat(p)
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("stat = %v, %v", fi, err)
	}
	want, _ := claude.HomeSettingsJSON(homeAgentctl, home, "/tmp/arch")
	if got, _ := os.ReadFile(p); string(got) != string(want) {
		t.Fatalf("file content differs:\n%s", got)
	}
	if _, err := a.EnsureHomeSettings(home, "/tmp/arch"); err != nil {
		t.Fatal(err)
	}
	if fi2, _ := os.Stat(p); !fi2.ModTime().Equal(fi.ModTime()) {
		t.Fatal("a current file was rewritten")
	}
}

func TestHomeBrief(t *testing.T) {
	b := claude.HomeBrief("/opt/x/agentctl")
	for _, want := range []string{"/opt/x/agentctl ls", "agentctl ls --json", "read-only", "/summarize-week", "↵"} {
		if !strings.Contains(b, want) {
			t.Errorf("brief is missing %q", want)
		}
	}
	if strings.Contains(b, "{{agentctl}}") {
		t.Error("brief still has the {{agentctl}} placeholder")
	}
	if n := strings.Count(b, "\n"); n > 60 {
		t.Errorf("brief has %d lines, want at most 60", n)
	}
}

func TestHomeLaunchArgv(t *testing.T) {
	got := claude.HomeLaunchArgv([]string{"claude"}, "/s.json", "b r")
	if !reflect.DeepEqual(got, []string{"claude", "--settings", "/s.json", "--append-system-prompt", "b r"}) {
		t.Fatalf("argv = %q", got)
	}
}

// TestHomeLaunchArgvDropsPermissionFlags: a task agent command may skip or
// relax permission prompts; the read-only home Claude never inherits that.
func TestHomeLaunchArgvDropsPermissionFlags(t *testing.T) {
	prefix := []string{"/bin/claude", "--dangerously-skip-permissions", "--model", "opus",
		"--permission-mode", "acceptEdits", "--permission-mode=bypassPermissions", "--allow-dangerously-skip-permissions"}
	got := claude.HomeLaunchArgv(prefix, "/s.json", "b")
	want := []string{"/bin/claude", "--model", "opus", "--settings", "/s.json", "--append-system-prompt", "b"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("argv = %q, want %q", got, want)
	}
	if prefix[1] != "--dangerously-skip-permissions" {
		t.Fatal("the caller's prefix was changed")
	}
}
