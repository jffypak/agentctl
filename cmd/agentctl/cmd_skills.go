package main

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/jffypak/agentctl/internal/skills"
)

const skillsUsage = "usage: agentctl skills install [--dir <dir>]"

// cmdSkills: agentctl skills install [--dir <dir>]
//
// It writes the skills agentctl ships (internal/skills) to the Claude Code
// user skills directory: --dir, else $CLAUDE_CONFIG_DIR/skills, else
// ~/.claude/skills.
func cmdSkills(_ context.Context, sys *system, args []string) int {
	if len(args) == 0 || args[0] != "install" {
		return sys.usageError("skills", skillsUsage)
	}
	fs := newFlagSet(sys, "skills install")
	dir := fs.String("dir", "", "skills directory (default $CLAUDE_CONFIG_DIR/skills, else ~/.claude/skills)")
	pos, err := parseInterspersed(fs, args[1:])
	if err != nil {
		return flagExit(err)
	}
	if len(pos) != 0 {
		return sys.usageError("skills", skillsUsage)
	}
	target := *dir
	switch {
	case target != "":
		if !filepath.IsAbs(target) {
			target = filepath.Join(sys.cwd, target)
		}
	case filepath.IsAbs(sys.getenv("CLAUDE_CONFIG_DIR")):
		target = filepath.Join(sys.getenv("CLAUDE_CONFIG_DIR"), "skills")
	case filepath.IsAbs(sys.getenv("HOME")):
		target = filepath.Join(sys.getenv("HOME"), ".claude", "skills")
	default:
		return sys.usageError("skills", "cannot find the Claude Code skills directory: pass --dir\n%s", skillsUsage)
	}
	res, err := skills.Install(target)
	for _, r := range res {
		fmt.Fprintf(sys.stdout, "%-9s  %s\n", r.Action, clean(r.Path))
	}
	if err != nil {
		return sys.fail(err)
	}
	return exitOK
}
