package batch

import (
	"math"
	"regexp"
	"strconv"
	"strings"
)

// What the sweep may close or remove once a review is finished. It is a port of the batch script's retire.js.
// A finished review's tab is closed while its pull request is open, so that a later round still finds the
// worktree. The worktree, its branch and its private ref go once the pull request is merged or closed.

var reviewName = regexp.MustCompile(`^review-[^-/]+-(\d+)$`)

// prOfReviewName returns the number of the pull request in the name of a review worktree, review-<label>-<n>,
// which worktreeNameFor builds. ok is false for any other name. Inside one repository the number is the pull
// request.
//
// A label made of a repository's initials can hold `.` or `_`. So this accepts every label that
// findReviewWorktree accepts. A label that one of the two refused would leave a review that is never swept or
// retired.
func prOfReviewName(name string) (number int, ok bool) {
	m := reviewName.FindStringSubmatch(name)
	if m == nil {
		return 0, false
	}
	number, err := strconv.Atoi(m[1])
	return number, err == nil
}

// The three answers of loupeState.
const (
	loupeNone        = "none"
	loupePublished   = "published"
	loupeUnpublished = "unpublished"
)

// loupeState says what loupe holds for a pull request: none when it holds no round, unpublished when any
// round is in a state other than published, and published otherwise. The ref of a pull request's round is
// owner/name#number@round.
func loupeState(runs []loupeRun, repo string, number int) string {
	prefix := strings.ToLower(repo) + "#" + strconv.Itoa(number) + "@"
	state := loupeNone
	for _, r := range runs {
		if !strings.HasPrefix(strings.ToLower(r.Ref), prefix) {
			continue
		}
		if r.State != "published" {
			return loupeUnpublished
		}
		state = loupePublished
	}
	return state
}

// tabKeepReason says why an agent's tab stays open, or returns no text when the tab can be closed. A tab is
// finished only when every round of its pull request is published and the agent has rested for minIdleMs. A
// pull request with no round keeps its tab.
func tabKeepReason(agent orcaAgent, loupe string, nowMs, minIdleMs float64) string {
	switch {
	case agent.Interrupted:
		return "the turn was interrupted"
	case is(agent.State, "working"):
		return "the agent is working"
	case is(agent.State, "waiting"):
		return "the agent is waiting on you"
	case is(agent.State, "blocked"):
		return "the agent is blocked on a prompt"
	case !is(agent.State, "done") && !is(agent.State, "idle"):
		return "the agent is in an unknown state '" + shown(agent.State, "undefined") + "'"
	case loupe == loupeUnpublished:
		return "an unpublished loupe round"
	case loupe != loupePublished:
		return "no loupe round for this PR"
	case agent.StateStartedAt == nil || math.IsNaN(*agent.StateStartedAt) || math.IsInf(*agent.StateStartedAt, 0):
		return "Orca gives no time the agent came to rest"
	}
	if rested := nowMs - *agent.StateStartedAt; rested < minIdleMs {
		return "at rest for " + minutes(rested)
	}
	return ""
}

// loupeRound is the run that `loupe review` takes for one round of a pull request: owner/name#number@round.
var loupeRound = regexp.MustCompile(`^[^/\s]+/[^#\s]+#\d+@\d+$`)

// loupeReviewsIn reads the listing of `ps xeww -o command=`, each process's arguments and then its environment,
// and maps the ORCA_TERMINAL_HANDLE of each `loupe review <run>` to its run.
func loupeReviewsIn(listing string) map[string]string {
	reviews := map[string]string{}
	for _, line := range strings.Split(listing, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 || basename(fields[0]) != "loupe" || fields[1] != "review" || !loupeRound.MatchString(fields[2]) {
			continue
		}
		for _, field := range fields[3:] {
			if handle, found := strings.CutPrefix(field, "ORCA_TERMINAL_HANDLE="); found && handle != "" {
				reviews[handle] = fields[2]
			}
		}
	}
	return reviews
}

// roundKeepReason says why the loupe tab of one round stays open, or returns no text once the round is
// published.
func roundKeepReason(runs []loupeRun, round string) string {
	for _, r := range runs {
		if strings.EqualFold(r.Ref, round) {
			if r.State == "published" {
				return ""
			}
			return "its loupe round is " + r.State
		}
	}
	return "loupe lists no such round"
}

// retireCheck is what the sweep knows about the review worktree of one pull request.
type retireCheck struct {
	// PRState is the pull request's state: OPEN, MERGED or CLOSED.
	PRState string
	// Loupe is what loupeState says for the pull request.
	Loupe string
	// Agents holds the agents that Orca lists in the worktree.
	Agents []orcaAgent
	// Facts are the worktree's own.
	Facts     keepFacts
	NowMs     float64
	MinIdleMs float64
}

// retireKeepReason says why the review worktree of a merged or closed pull request stays, or returns no text
// when it can be removed. The worktree's commits are judged by branchKeepReason before the branch goes, so
// a commit that is on no other ref is no reason here.
func retireKeepReason(c retireCheck) string {
	switch {
	case c.PRState == "OPEN":
		return "the PR is open"
	case c.PRState != "MERGED" && c.PRState != "CLOSED":
		return "the PR is in an unknown state"
	case c.Loupe == loupeUnpublished:
		return "an unpublished loupe round"
	}
	for _, a := range c.Agents {
		if a.Interrupted {
			return "an agent in it was interrupted"
		}
		if !is(a.State, "done") && !is(a.State, "idle") {
			return "an agent in it is " + shown(a.State, "undefined")
		}
	}
	facts := c.Facts
	facts.Reachable = true
	return keepReason(facts, c.NowMs, c.MinIdleMs, "")
}

// branchKeepReason says why the branch of a retired review stays, or returns no text when it can be deleted.
// onPrRef means that the branch's tip is the fetched head of the pull request or an ancestor of it, which
// GitHub keeps under refs/pull/N/head. onOtherRef means that another local ref contains the tip.
func branchKeepReason(onPrRef, onOtherRef bool) string {
	if onPrRef || onOtherRef {
		return ""
	}
	return "it holds commits found on no other ref, so deleting it would lose them"
}
