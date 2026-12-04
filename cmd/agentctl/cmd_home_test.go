package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// homeRun runs agentctl with a fake agentctl binary that sleeps, so the
// home session's list pane stays up.
func homeRun(t *testing.T, f *cliFixture, env []string, args ...string) result {
	t.Helper()
	exe := filepath.Join(t.TempDir(), "agentctl")
	if err := os.WriteFile(exe, []byte("#!/bin/sh\nexec sleep 600\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	var out, errb bytes.Buffer
	sys := &system{
		stdin: strings.NewReader(""), stdout: &out, stderr: &errb,
		environ: env, cwd: f.repo.Root, now: time.Now, executable: exe,
	}
	return result{run(context.Background(), args, sys), out.String(), errb.String()}
}

func TestHomeUsage(t *testing.T) {
	t.Parallel()
	f := newCLIFixture(t)
	r := homeRun(t, f, f.env.Strings(), "home", "extra")
	if r.code != exitUsage || !strings.Contains(r.stderr, "usage: agentctl home") {
		t.Fatalf("got %d, stderr %q", r.code, r.stderr)
	}
}

func TestHomeOutsideTmux(t *testing.T) {
	t.Parallel()
	f := newCLIFixture(t)
	r := homeRun(t, f, f.env.Without("TMUX").Strings(), "home")
	if r.code == exitOK || !strings.Contains(r.stderr, "runs inside tmux") {
		t.Fatalf("got %d, stderr %q", r.code, r.stderr)
	}
}

// TestHomeCreates: the test server has no client, so the switch fails; the
// session exists, so the command still succeeds and says how to open it.
func TestHomeCreates(t *testing.T) {
	t.Parallel()
	f := newCLIFixture(t)
	env := f.env.With("TMUX="+f.srv.Socket+",1,0", "AGENTCTL_ARCHIVE_DIR="+filepath.Join(t.TempDir(), "arch")).Strings()
	r := homeRun(t, f, env, "home")
	if r.code != exitOK || !strings.Contains(r.stdout, "created agentctl-home: list %") ||
		!strings.Contains(r.stdout, "tmux switch-client -t agentctl-home") {
		t.Fatalf("got %d, stdout %q, stderr %q", r.code, r.stdout, r.stderr)
	}
	again := homeRun(t, f, env, "home")
	if again.code != exitOK || strings.Contains(again.stdout, "created") {
		t.Fatalf("second run: %d, stdout %q, stderr %q", again.code, again.stdout, again.stderr)
	}
}

func TestHelpListsHome(t *testing.T) {
	t.Parallel()
	f := newCLIFixture(t)
	r := homeRun(t, f, f.env.Strings(), "help")
	if !strings.Contains(r.stdout, "  home ") {
		t.Fatalf("help output: %q", r.stdout)
	}
}
