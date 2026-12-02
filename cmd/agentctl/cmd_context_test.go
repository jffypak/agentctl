package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jffypak/agentctl/internal/testenv"
)

func TestContextLsListsArchivedFilesAsJSON(t *testing.T) {
	t.Parallel()
	env := testenv.NewEnv(t)
	archive := filepath.Join(env.Get("HOME"), "Code", "agent-archives")
	if err := os.MkdirAll(filepath.Join(archive, "myrepo"), 0o700); err != nil {
		t.Fatal(err)
	}
	recent := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	files := map[string]string{
		"myrepo/new~1.md":  "---\ntask: new\nrepo: myrepo\nbranch: jpark/new\narchived: \"" + recent + "\"\n---\nnotes\n",
		"myrepo/old~1.md":  "---\ntask: old\nrepo: myrepo\narchived: \"2020-01-01T00:00:00Z\"\n---\nnotes\n",
		"current_state.md": "# Current state\n",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(archive, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	r := runCmd(t, env, t.TempDir(), "context", "ls", "--since", "7d", "--json")
	if r.code != 0 {
		t.Fatalf("context ls = %+v", r)
	}
	var doc struct {
		SchemaVersion int    `json:"schema_version"`
		ArchiveDir    string `json:"archive_dir"`
		CurrentState  string `json:"current_state"`
		Since         string `json:"since"`
		Files         []struct {
			Task, Repo, Branch, Status, Path string
		} `json:"files"`
	}
	if err := json.Unmarshal([]byte(r.stdout), &doc); err != nil {
		t.Fatalf("%v\n%s", err, r.stdout)
	}
	if doc.SchemaVersion != 1 || doc.ArchiveDir != archive || doc.CurrentState != filepath.Join(archive, "current_state.md") || doc.Since == "" {
		t.Fatalf("doc = %+v", doc)
	}
	if len(doc.Files) != 1 || doc.Files[0].Task != "new" || doc.Files[0].Repo != "myrepo" ||
		doc.Files[0].Branch != "jpark/new" || doc.Files[0].Status != "archived" {
		t.Fatalf("files = %+v", doc.Files)
	}

	r = runCmd(t, env, t.TempDir(), "context", "ls")
	if r.code != 0 || !strings.Contains(r.stdout, "archive:       "+archive) || !strings.Contains(r.stdout, "old") {
		t.Fatalf("context ls text = %+v", r)
	}
	r = runCmd(t, env, t.TempDir(), "context", "ls", "--json", "--repo", "nope")
	if r.code != 0 || !strings.Contains(r.stdout, `"files": []`) {
		t.Fatalf("context ls --repo nope = %+v", r)
	}
}

func TestContextLsRejectsBadInput(t *testing.T) {
	t.Parallel()
	env := testenv.NewEnv(t)
	for _, args := range [][]string{{"context"}, {"context", "rm"}, {"context", "ls", "extra"}, {"context", "ls", "--since", "soon"}} {
		if r := runCmd(t, env, t.TempDir(), args...); r.code == 0 || r.stdout != "" {
			t.Errorf("%v = %+v", args, r)
		}
	}
}

func TestParseSince(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	cases := map[string]time.Time{
		"7d":         now.AddDate(0, 0, -7),
		"0d":         now,
		"36h":        now.Add(-36 * time.Hour),
		"2026-11-25": time.Date(2026, 11, 25, 0, 0, 0, 0, time.UTC),
	}
	for in, want := range cases {
		if got, err := parseSince(in, now); err != nil || !got.Equal(want) {
			t.Errorf("parseSince(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "-1d", "-2h", "d", "next week"} {
		if _, err := parseSince(bad, now); err == nil {
			t.Errorf("parseSince(%q) accepted", bad)
		}
	}
}

func TestSkillsInstallWritesToTheClaudeSkillsDir(t *testing.T) {
	t.Parallel()
	env := testenv.NewEnv(t)
	dir := filepath.Join(env.Get("HOME"), ".claude", "skills")
	r := runCmd(t, env, t.TempDir(), "skills", "install")
	if r.code != 0 || strings.Count(r.stdout, "installed") != 2 {
		t.Fatalf("skills install = %+v", r)
	}
	for _, name := range []string{"summarize-week", "current-state"} {
		b, err := os.ReadFile(filepath.Join(dir, name, "SKILL.md"))
		if err != nil || !strings.Contains(string(b), "name: "+name+"\n") {
			t.Fatalf("%s: %v\n%s", name, err, b)
		}
	}
	if r := runCmd(t, env, t.TempDir(), "skills", "install"); r.code != 0 || strings.Count(r.stdout, "unchanged") != 2 {
		t.Fatalf("second install = %+v", r)
	}
	if err := os.WriteFile(filepath.Join(dir, "current-state", "SKILL.md"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if r := runCmd(t, env, t.TempDir(), "skills", "install"); r.code != 0 || !strings.Contains(r.stdout, "updated") {
		t.Fatalf("install over an old file = %+v", r)
	}

	other := t.TempDir()
	if r := runCmd(t, env.With("CLAUDE_CONFIG_DIR="+other), t.TempDir(), "skills", "install"); r.code != 0 ||
		!strings.Contains(r.stdout, filepath.Join(other, "skills", "summarize-week", "SKILL.md")) {
		t.Fatalf("install with CLAUDE_CONFIG_DIR = %+v", r)
	}
}
