package tmux

import (
	"reflect"
	"slices"
	"testing"
)

func TestSplitPlaceholderCommandFullHeight(t *testing.T) {
	got := SplitPlaceholderCommand("%1", "x", true)
	want := []string{"split-window", "-h", "-f", "-d", "-l", "60%", "-t", "%1", "-P", "-F", "#{pane_id}",
		"--", "sh", "-c", placeholderScript, "agentctl-placeholder", "x"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q", got)
	}
	if slices.Contains(SplitPlaceholderCommand("%1", "x", false), "-f") {
		t.Fatal("-f without fullHeight")
	}
}

func TestSplitPaneCommand(t *testing.T) {
	got, err := SplitPaneCommand(SplitPaneSpec{Target: "%3", Dir: "/a b#c", Argv: []string{"claude", "--settings", "/s"}})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"split-window", "-v", "-d", "-l", "50%", "-t", "%3", "-c", "/a b##c", "-P", "-F", "#{pane_id}",
		"--", "claude", "--settings", "/s"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q", got)
	}
	withEnv, err := SplitPaneCommand(SplitPaneSpec{Target: "%3", Dir: "/a", Env: []string{"K=v w"}, Argv: []string{"a", "b"}})
	if err != nil || !slices.Equal(withEnv[len(withEnv)-5:], []string{"-e", "K=v w", "--", "a", "b"}) {
		t.Fatalf("Env: %q %v", withEnv, err)
	}
	above, err := SplitPaneCommand(SplitPaneSpec{Target: "%3", Dir: "/a", Above: true, Argv: []string{"a", "b"}})
	if err != nil || above[1] != "-v" || above[2] != "-b" {
		t.Fatalf("Above: %q %v", above, err)
	}
	for name, bad := range map[string]SplitPaneSpec{
		"target":   {Target: "3", Dir: "/a", Argv: []string{"a", "b"}},
		"relative": {Target: "%3", Dir: "a", Argv: []string{"a", "b"}},
		"one argv": {Target: "%3", Dir: "/a", Argv: []string{"a"}},
		"nul":      {Target: "%3", Dir: "/a", Argv: []string{"a", "b\x00"}},
		"bad env":  {Target: "%3", Dir: "/a", Env: []string{"NOEQUALS"}, Argv: []string{"a", "b"}},
	} {
		if _, err := SplitPaneCommand(bad); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}

func TestParsePaneHomeRole(t *testing.T) {
	for role, want := range map[string]string{"claude": "claude", "list": "list", "": "", "bogus": ""} {
		line := "4242\t$1\t0\t%3\t5151\t0\t\t\t" + role + "\tagentctl-home\tclaude\t/tmp/wt"
		p, err := parsePane(line)
		if err != nil {
			t.Fatalf("parsePane(%q): %v", line, err)
		}
		if p.HomeRole != want || p.SessionName != "agentctl-home" || p.CurrentCommand != "claude" || p.CurrentPath != "/tmp/wt" {
			t.Fatalf("role %q: got %+v", role, p)
		}
	}
}
