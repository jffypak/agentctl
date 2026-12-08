package gitx

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

// Sentinel errors for RemoteDefaultBranch.
var (
	ErrNoRemote     = errors.New("no such remote")
	ErrNoRemoteHead = errors.New("remote HEAD is not set")
)

// RemoteURLArgs prints the remote's URL (exit 1 when the remote is absent).
func RemoteURLArgs(remote string) []string {
	return []string{"config", "--get", "remote." + remote + ".url"}
}

// RemoteHeadArgs prints <remote>/<default> from refs/remotes/<remote>/HEAD
// (exit 1 when it is not set). It reads the local ref only: no network.
func RemoteHeadArgs(remote string) []string {
	return []string{"symbolic-ref", "-q", "--short", "refs/remotes/" + remote + "/HEAD"}
}

// FetchBranchArgs fetches one branch into its remote-tracking ref. The
// explicit refspec updates refs/remotes/<remote>/<branch> even when the
// remote's configured refspec does not; "+" accepts a rewritten branch.
func FetchBranchArgs(remote, branch string) []string {
	return []string{"fetch", "--no-tags", "--quiet", remote,
		"+refs/heads/" + branch + ":refs/remotes/" + remote + "/" + branch}
}

// RemoteBranchSHAArgs prints the commit of refs/remotes/<remote>/<branch>.
func RemoteBranchSHAArgs(remote, branch string) []string {
	return []string{"rev-parse", "--verify", "-q", "refs/remotes/" + remote + "/" + branch + "^{commit}"}
}

// RemoteDefaultBranch returns the remote's default branch ("main") from the
// local refs/remotes/<remote>/HEAD. ErrNoRemote: the remote is not
// configured. ErrNoRemoteHead: it is, but <remote>/HEAD is not set (fix with
// `git remote set-head <remote> --auto`).
func (g Git) RemoteDefaultBranch(ctx context.Context, dir, remote string) (string, error) {
	if err := checkArg("remote", remote); err != nil {
		return "", err
	}
	if _, err := g.run(ctx, dir, RemoteURLArgs(remote)...); err != nil {
		if exitCode(err) == 1 {
			return "", fmt.Errorf("gitx: %s: remote %q: %w", dir, remote, ErrNoRemote)
		}
		return "", err
	}
	out, err := g.run(ctx, dir, RemoteHeadArgs(remote)...)
	if err != nil {
		if exitCode(err) == 1 {
			return "", fmt.Errorf("gitx: %s: %s/HEAD: %w", dir, remote, ErrNoRemoteHead)
		}
		return "", err
	}
	branch, ok := strings.CutPrefix(trim(out), remote+"/")
	if !ok || branch == "" {
		return "", fmt.Errorf("gitx: %s: %s/HEAD points at %q: %w", dir, remote, trim(out), ErrNoRemoteHead)
	}
	return branch, nil
}

// fetchWaitDelay bounds how long FetchBranch waits for its output pipes after
// the process group is killed.
const fetchWaitDelay = time.Second

// FetchBranch fetches <branch> from <remote> into refs/remotes/<remote>/<branch>
// and returns that ref's commit. It never touches local branches or tags.
//
// git runs with stdin from /dev/null, GIT_TERMINAL_PROMPT=0 and in its own
// session (no controlling terminal), so neither git nor ssh can prompt over
// the TUI: a fetch that needs a password fails instead. When ctx ends, the
// whole process group (git, ssh, remote helpers) is killed.
func (g Git) FetchBranch(ctx context.Context, dir, remote, branch string) (string, error) {
	if err := checkArg("remote", remote); err != nil {
		return "", err
	}
	if err := checkArg("branch", branch); err != nil {
		return "", err
	}
	_, err := g.runWith(ctx, dir, func(cmd *exec.Cmd) {
		cmd.Env = append(cmd.Env, "GIT_TERMINAL_PROMPT=0")
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
		cmd.WaitDelay = fetchWaitDelay
	}, FetchBranchArgs(remote, branch)...)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return "", fmt.Errorf("gitx: fetch %s %s (in %s): %w", remote, branch, dir, ctxErr)
		}
		return "", err
	}
	out, err := g.run(ctx, dir, RemoteBranchSHAArgs(remote, branch)...)
	if err != nil {
		return "", err
	}
	return trim(out), nil
}
