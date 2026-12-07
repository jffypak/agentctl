package main

import (
	"context"
	"fmt"

	"github.com/jffypak/agentctl/internal/controller"
)

const resumeUsage = "usage: agentctl resume <name> | --all"

// cmdResume: `agentctl resume <name>` starts the task's saved Claude
// conversation again (`claude --resume <id>`) in a new tmux session in its
// worktree. `--all` does that for every open task that is disconnected, as
// all of them are after a reboot. It exits non-zero if a named task cannot
// be resumed, or if --all skipped any task.
func cmdResume(ctx context.Context, sys *system, args []string) int {
	fs := newFlagSet(sys, "resume")
	all := fs.Bool("all", false, "resume every open task that is disconnected")
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return flagExit(err)
	}
	if (*all && len(pos) != 0) || (!*all && len(pos) != 1) {
		return sys.usageError("resume", "%s", resumeUsage)
	}
	ctl, err := sys.openController(ctx)
	if err != nil {
		return sys.fail(err)
	}
	defer ctl.Close()
	if !*all {
		res, err := ctl.ResumeTask(ctx, pos[0])
		if err != nil {
			return sys.fail(err)
		}
		fmt.Fprintln(sys.stdout, resumeSummary(res))
		return exitOK
	}
	out, err := ctl.ResumeAll(ctx)
	if err != nil {
		return sys.fail(err)
	}
	for _, r := range out.Resumed {
		fmt.Fprintln(sys.stdout, resumeSummary(r))
	}
	for _, s := range out.Skipped {
		fmt.Fprintf(sys.stderr, "agentctl: skipped %s\n", clean(s))
	}
	if len(out.Resumed) == 0 && len(out.Skipped) == 0 {
		fmt.Fprintln(sys.stdout, "no disconnected tasks to resume")
	}
	if len(out.Skipped) > 0 {
		return exitError
	}
	return exitOK
}

func resumeSummary(r controller.ResumeResult) string {
	return "resumed " + r.TaskID + " in tmux session " + clean(r.SessionName) + " (" + r.Identity.PaneID + ") · conversation " + clean(r.AgentSessionID)
}
