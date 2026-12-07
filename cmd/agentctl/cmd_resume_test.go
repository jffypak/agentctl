package main

import (
	"strings"
	"testing"
)

func TestResumeUsageAndRefusals(t *testing.T) {
	t.Parallel()
	f := newCLIFixture(t)
	for _, args := range [][]string{{"resume"}, {"resume", "a", "b"}, {"resume", "a", "--all"}} {
		if r := runCmd(t, f.env, f.repo.Root, args...); r.code != exitUsage || !strings.Contains(r.stderr, resumeUsage) {
			t.Errorf("%v = %+v", args, r)
		}
	}
	if r := runCmd(t, f.env, f.repo.Root, "resume", "--all"); r.code != 0 || r.stdout != "no disconnected tasks to resume\n" {
		t.Fatalf("resume --all with no tasks = %+v", r)
	}
	if r := runCmd(t, f.env, f.repo.Root, "resume", "nope"); r.code != exitError || !strings.Contains(r.stderr, `no task named "nope"`) {
		t.Fatalf("resume nope = %+v", r)
	}
	if r := runCmd(t, f.env, f.repo.Root, "new", "demo", "--goal", "g"); r.code != 0 {
		t.Fatalf("new = %+v", r)
	}
	if r := runCmd(t, f.env, f.repo.Root, "resume", "demo"); r.code != exitError || !strings.Contains(r.stderr, `cannot resume "demo": its agent is still starting`) {
		t.Fatalf("resume of a live task = %+v", r)
	}
	f.srv.Restart(t)
	if r := runCmd(t, f.env, f.repo.Root, "ls"); r.code != 0 {
		t.Fatalf("ls = %+v", r) // reconcile marks demo disconnected
	}
	r := runCmd(t, f.env, f.repo.Root, "resume", "--all")
	if r.code != exitError || r.stdout != "" || !strings.Contains(r.stderr, "agentctl: skipped demo: cannot resume \"demo\": no Claude conversation id was saved") {
		t.Fatalf("resume --all with a task that never reported = %+v", r)
	}
}
