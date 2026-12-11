package batch

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/secondshift-labs/gadfly/internal/jscompat"
	"github.com/secondshift-labs/gadfly/internal/proc"
)

// The git and lsof calls that the sweep's housekeeping makes for worktrees: what a clone's worktrees are,
// what is known about one of them, and the removal of a worktree, a branch and a ref. The script's cwdListing
// and treeFacts are here under their own names. Each call goes through the run's runner, from a list of
// arguments.

// lsofLimit is the longest that the one lsof of a step may take. The script set no limit. lsof walks every
// process of the machine, which takes a second or two, and one that hangs would hold the sweep's lock.
const lsofLimit = 2 * time.Minute

// cwdList is the working folder of every process, as lsof printed it. Error says why there is none, and
// then every tree is kept.
type cwdList struct {
	Out   string
	Error string
}

// cwdListing asks lsof for the working folder of every process, once for a step of the sweep. lsof exits
// with a status other than 0 over the processes that it may not inspect, and still prints the rest. No
// output at all means that the check could not run, and keeps every tree.
//
// An lsof that was stopped at its limit, or that a signal ended, printed a list that is cut short. That is
// no list to trust, so it counts as no output.
func (r *run) cwdListing() cwdList {
	res, err := r.e.Run.Capture(r.ctx, proc.Cmd{Name: "lsof", Args: []string{"-a", "-d", "cwd", "-Fn"}, Limit: lsofLimit})
	switch {
	case err != nil:
		return cwdList{Error: "lsof failed: " + err.Error()}
	case res.Status == 0:
		return cwdList{Out: jscompat.TrimSpace(string(res.Stdout))}
	case len(res.Stdout) > 0:
		return cwdList{Out: string(res.Stdout)}
	}
	detail := jscompat.TrimSpace(string(res.Stderr))
	if detail == "" {
		detail = "lsof exited with status " + strconv.Itoa(res.Status)
	}
	return cwdList{Error: "lsof failed: " + detail}
}

// treeFacts gathers what keepReason decides on for one worktree of the clone at root. Any git call that
// fails keeps the tree: its message arrives as the facts' Error.
func (r *run) treeFacts(t gitTree, root string, lsof cwdList) keepFacts {
	if lsof.Error != "" {
		return keepFacts{Error: lsof.Error}
	}
	// Before `git status`, which refreshes the index, and would make every tree read as touched a moment
	// ago.
	gitDir, err := r.git(inTree(t.Path, "rev-parse", "--absolute-git-dir")...)
	if err != nil {
		return keepFacts{Error: err.Error()}
	}
	// The latest of the three times. A tree with none of the three was touched at no time that counts.
	mtime := math.Inf(-1)
	for _, path := range []string{t.Path, filepath.Join(gitDir, "index"), filepath.Join(gitDir, "HEAD")} {
		if info, err := os.Stat(path); err == nil {
			mtime = math.Max(mtime, float64(info.ModTime().UnixNano())/1e6)
		}
	}
	// The tree can hold an untrusted pull request's files, and `status` writes the index, so it runs with
	// hooks off. A person's `status.showUntrackedFiles=no` would hide an untracked file, which a remove then
	// deletes.
	status, err := r.git(inTree(t.Path, "status", "--porcelain", "--untracked-files=normal")...)
	if err != nil {
		return keepFacts{Error: err.Error()}
	}
	holders, err := r.git("-C", root, "for-each-ref", "--contains", t.Head, "--format=%(refname)")
	if err != nil {
		return keepFacts{Error: err.Error()}
	}
	// lsof names a folder with its links followed, and git may not.
	real := realpathOr(t.Path)
	pid, held := cwdHolder(lsof.Out, real)
	if !held && real != t.Path {
		pid, _ = cwdHolder(lsof.Out, t.Path)
	}
	return keepFacts{Locked: t.Locked, Dirty: status != "", Reachable: holders != "", InUse: pid, MtimeMs: mtime}
}

// gitTrees lists the worktrees of a clone, the main one first. The error is the line that the report prints.
func (r *run) gitTrees(root string) ([]gitTree, error) {
	out, err := r.git("-C", root, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, errors.New("git worktree list failed: " + err.Error())
	}
	return parsePorcelain(out), nil
}

// gitRemoveTree removes a worktree that Orca does not track. git refuses one with uncommitted work, which
// is a second guard behind the facts that were gathered. For that guard git runs a `status` of its own in
// the tree, which can hold an untrusted pull request's files, so the removal runs with hooks off.
func (r *run) gitRemoveTree(root, path string) error {
	_, err := r.git(append(append([]string{"-C", root}, gitNoHooks...), "worktree", "remove", path)...)
	return err
}

// gitPruneTrees drops the records of the worktrees whose folders are gone. The error is the line that the
// report prints.
func (r *run) gitPruneTrees(root string) error {
	if _, err := r.git("-C", root, "worktree", "prune"); err != nil {
		return errors.New("git worktree prune failed: " + err.Error())
	}
	return nil
}

// gitDeleteBranch deletes a branch of a clone, merged or not. A caller has judged its commits first.
func (r *run) gitDeleteBranch(root, branch string) error {
	_, err := r.git("-C", root, "branch", "-D", branch)
	return err
}

// gitDeleteRef deletes one ref of a clone.
func (r *run) gitDeleteRef(root, ref string) error {
	_, err := r.git("-C", root, "update-ref", "-d", ref)
	return err
}

// gitCommit returns the commit that a ref of a clone names, or no text for a ref that is not there.
func (r *run) gitCommit(root, ref string) string {
	commit, _ := r.tryGit("-C", root, "rev-parse", "-q", "--verify", ref+"^{commit}")
	return commit
}

// gitRefsWith returns the refs of a clone that contain a commit, and gitRefsUnder the refs below a prefix.
// A git that fails gives none.
func (r *run) gitRefsWith(root, commit string) []string {
	out, _ := r.tryGit("-C", root, "for-each-ref", "--contains", commit, "--format=%(refname)")
	return gitLines(out)
}

func (r *run) gitRefsUnder(root, prefix string) []string {
	out, _ := r.tryGit("-C", root, "for-each-ref", "--format=%(refname)", prefix)
	return gitLines(out)
}

// gitIsAncestor reports whether a commit of a clone is another commit or an ancestor of it.
func (r *run) gitIsAncestor(root, commit, of string) bool {
	_, ok := r.tryGit("-C", root, "merge-base", "--is-ancestor", commit, of)
	return ok
}

// gitLines splits what a program printed into its lines that hold text.
func gitLines(out string) []string {
	var lines []string
	for _, line := range strings.Split(out, "\n") {
		if line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}
