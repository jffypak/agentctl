package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/jffypak/agentctl/internal/controller"
)

// contextSchemaVersion is bumped on any incompatible change to the
// `context ls --json` output. The skills in internal/skills read it.
const contextSchemaVersion = 1

const contextUsage = "usage: agentctl context ls [--since 7d|36h|2026-11-25] [--repo <name>] [--json]"

// cmdContext: agentctl context ls [--since …] [--repo …] [--json]
//
// It lists the task context files that hold notes, live and archived, for
// the summary skills (agentctl skills install).
func cmdContext(ctx context.Context, sys *system, args []string) int {
	if len(args) == 0 || args[0] != "ls" {
		return sys.usageError("context", contextUsage)
	}
	fs := newFlagSet(sys, "context ls")
	asJSON := fs.Bool("json", false, "print JSON for scripts and skills")
	since := fs.String("since", "", "only files changed or archived since then: 7d, 36h or a date (YYYY-MM-DD)")
	repo := fs.String("repo", "", "only this repo (its name, any case)")
	pos, err := parseInterspersed(fs, args[1:])
	if err != nil {
		return flagExit(err)
	}
	if len(pos) != 0 {
		return sys.usageError("context", contextUsage)
	}
	q := controller.ContextQuery{Repo: strings.TrimSpace(*repo)}
	if *since != "" {
		if q.Since, err = parseSince(*since, sys.now()); err != nil {
			return sys.usageError("context", "%v\n%s", err, contextUsage)
		}
	}
	ctl, err := sys.openController(ctx)
	if err != nil {
		return sys.fail(err)
	}
	defer ctl.Close()
	files, err := ctl.ContextFiles(ctx, q)
	if err != nil {
		return sys.fail(err)
	}
	if *asJSON {
		enc := json.NewEncoder(sys.stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(contextDocument(files, q)); err != nil {
			return sys.fail(err)
		}
		return exitOK
	}
	printContext(sys.stdout, files, sys.now())
	return exitOK
}

func contextDocument(f controller.ContextFiles, q controller.ContextQuery) map[string]any {
	doc := map[string]any{
		"schema_version": contextSchemaVersion,
		"archive_dir":    f.ArchiveDir,
		"current_state":  f.CurrentState,
		"files":          f.Files,
	}
	if f.Files == nil {
		doc["files"] = []any{}
	}
	if !q.Since.IsZero() {
		doc["since"] = q.Since.UTC().Format(time.RFC3339)
	}
	if q.Repo != "" {
		doc["repo"] = q.Repo
	}
	return doc
}

func printContext(w io.Writer, f controller.ContextFiles, now time.Time) {
	fmt.Fprintln(w, "archive:       "+clean(f.ArchiveDir))
	fmt.Fprintln(w, "current state: "+clean(f.CurrentState))
	if len(f.Files) == 0 {
		fmt.Fprintln(w, "\nNo context files with notes.")
		return
	}
	fmt.Fprintln(w)
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "TASK\tREPO\tSTATUS\tUPDATED\tPATH")
	for _, e := range f.Files {
		repo := e.Repo
		if repo == "" {
			repo = "-"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s ago\t%s\n", clean(e.Task), clean(repo), e.Status, formatAge(now.Sub(e.Updated)), clean(e.Path))
	}
	_ = tw.Flush()
}

// parseSince reads "7d", a Go duration such as "36h", or a date
// (YYYY-MM-DD, local time) and returns the time it names.
func parseSince(s string, now time.Time) (time.Time, error) {
	if n, ok := strings.CutSuffix(s, "d"); ok {
		if days, err := strconv.Atoi(n); err == nil && days >= 0 {
			return now.AddDate(0, 0, -days), nil
		}
	}
	if d, err := time.ParseDuration(s); err == nil && d >= 0 {
		return now.Add(-d), nil
	}
	if t, err := time.ParseInLocation(time.DateOnly, s, now.Location()); err == nil {
		return t, nil
	}
	return time.Time{}, fmt.Errorf("--since %q: want a number of days (7d), a duration (36h) or a date (2026-11-25)", s)
}
