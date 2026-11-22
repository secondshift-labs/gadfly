package batch

import (
	"math"
	"regexp"
	"strings"

	"github.com/secondshift-labs/gadfly/internal/jscompat"
)

// Which leftover worktrees of subagents may go. It is a port of the batch script's cleanup.js. The sweep
// hands it the text of `git worktree list --porcelain` and the facts that it gathered for each tree.

// gitTree is one worktree, as `git worktree list --porcelain` lists it. Head and Branch have no text when
// the list gives none.
type gitTree struct {
	Path     string
	Head     string
	Branch   string
	Detached bool
	Locked   bool
	Prunable bool
}

// parsePorcelain reads the text of `git worktree list --porcelain`: one tree for each `worktree` line, with
// the lines that follow it.
func parsePorcelain(text string) []gitTree {
	trees := []gitTree{}
	for _, line := range strings.Split(text, "\n") {
		if path, ok := strings.CutPrefix(line, "worktree "); ok {
			trees = append(trees, gitTree{Path: path})
			continue
		}
		if len(trees) == 0 {
			continue
		}
		cur := &trees[len(trees)-1]
		switch {
		case strings.HasPrefix(line, "HEAD "):
			cur.Head = line[len("HEAD "):]
		case strings.HasPrefix(line, "branch "):
			cur.Branch = line[len("branch "):]
		case line == "detached":
			cur.Detached = true
		case line == "locked" || strings.HasPrefix(line, "locked "):
			cur.Locked = true
		case line == "prunable" || strings.HasPrefix(line, "prunable "):
			cur.Prunable = true
		}
	}
	return trees
}

// basename is the last name of a path, as Node's path.basename gives it: slashes at the end do not count, and
// a path with no name has none. Go's filepath.Base answers `.` and `/` for those two.
func basename(path string) string {
	path = strings.TrimRight(path, "/")
	return path[strings.LastIndexByte(path, '/')+1:]
}

var subagentName = regexp.MustCompile(`^agent-[0-9a-f]+$`)

// isSubagentTree reports whether a path is named as a subagent's worktree is. The reviewers and the verifiers
// of a review run in a worktree of their own, which is named `agent-<hex>` under the clone, or
// `<repo>-agent-<hex>` beside it.
func isSubagentTree(path, repoName string) bool {
	name := strings.ToLower(basename(path))
	return subagentName.MatchString(strings.TrimPrefix(name, strings.ToLower(repoName)+"-"))
}

// subagentTrees returns the leftover subagent trees of one clone. The first tree of the list is the main
// worktree, which is never one. A locked tree is kept in the list: its lock names the pid that still holds
// it, and `--force` does not override a lock, so keepReason keeps it and says so.
func subagentTrees(trees []gitTree, repoName string) []gitTree {
	left := []gitTree{}
	for i, t := range trees {
		if i > 0 && t.Detached && t.Branch == "" && !t.Prunable && !strings.HasPrefix(basename(t.Path), "review-") && isSubagentTree(t.Path, repoName) {
			left = append(left, t)
		}
	}
	return left
}

// mathRound is JavaScript's Math.round: the nearest whole number, and of two that are equally near, the one
// toward plus infinity. Go's math.Round takes the one away from zero, which is another number below zero.
func mathRound(x float64) float64 {
	floor := math.Floor(x)
	if x-floor >= 0.5 {
		return floor + 1
	}
	return floor
}

// minutes prints a time in milliseconds as whole minutes, as the script's messages do.
func minutes(ms float64) string {
	return jscompat.Number(mathRound(ms/60000)) + "m"
}

// keepReason says why a candidate tree stays, or returns no text when every guard passed. A check that could
// not run MUST refuse and not pass, so Error is tested first. reviewWorking names a review agent that is
// working in the same repository, or has no text.
func keepReason(f keepFacts, nowMs, minIdleMs float64, reviewWorking string) string {
	switch {
	case f.Error != "":
		return "could not check it: " + f.Error
	case f.Locked:
		return "locked"
	case f.Dirty:
		return "uncommitted changes"
	case !f.Reachable:
		return "HEAD is on no other ref, so removing it would lose a commit"
	case f.InUse != "":
		return "a process has its cwd inside it (pid " + f.InUse + ")"
	case reviewWorking != "":
		return "a review agent is working in this repo (" + reviewWorking + ")"
	case nowMs-f.MtimeMs < minIdleMs:
		return "modified " + minutes(nowMs-f.MtimeMs) + " ago"
	}
	return ""
}

// cwdHolder returns the pid of a process whose working folder is dir or below it, from the output of
// `lsof -a -d cwd -Fn`: a `p<pid>` line, and then that process's `n<path>` line. A sibling folder that
// starts with the same letters is no match.
//
// held is false when no process is found. It is false too for a path that matches before any pid was read,
// which is the script's null: a caller tries the folder's other spelling only then.
func cwdHolder(lsofOut, dir string) (pid string, held bool) {
	for _, line := range strings.Split(lsofOut, "\n") {
		if rest, ok := strings.CutPrefix(line, "p"); ok {
			pid, held = rest, true
		} else if path, ok := strings.CutPrefix(line, "n"); ok && (path == dir || strings.HasPrefix(path, dir+"/")) {
			return pid, held
		}
	}
	return "", false
}
