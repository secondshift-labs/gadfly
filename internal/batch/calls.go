package batch

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/secondshift-labs/gadfly/internal/jscompat"
	"github.com/secondshift-labs/gadfly/internal/loupe"
	"github.com/secondshift-labs/gadfly/internal/orca"
	"github.com/secondshift-labs/gadfly/internal/proc"
)

// The calls to loupe, Orca and git, with the script's rule for each kind of failure. The script's own
// functions had these names: loupeVersion, loupeMode, usesLoupe, loupeJson, orcaCall, orca, orcaOrDie, run and
// tryRun. A call to gh goes through r.gh(), whose errors carry the script's line already, so a verb returns
// failure(err) for one.

// gitNoHooks holds git's options that turn off, for one command, every program that a repository can have git
// start: its hooks, and the script that core.fsmonitor can name, which `status` runs. They go before the
// subcommand.
//
// A review's worktree, and a subagent's tree, can hold the files of a pull request from a fork or from an
// outside author. A repository's hooks can call tracked scripts, and a hooks folder that is set as a path
// inside the tree, as husky sets it, is the pull request's own. So each git call that writes the index of
// such a tree, moves it, or checks files out in it runs with these options: `status`, `update-index`,
// `checkout`, `reset`, and `worktree remove`, which runs a `status` of its own in the tree. A call that only
// reads is not safe by that alone: `ls-files` asks the fsmonitor script too. So every git call that works
// inside such a tree goes through inTree.
var gitNoHooks = []string{"-c", "core.hooksPath=/dev/null", "-c", "core.fsmonitor=false"}

// inTree returns the arguments of a git call that works inside a review's worktree or a subagent's tree: the
// folder, the options of gitNoHooks, and the call itself.
func inTree(tree string, args ...string) []string {
	return append(append([]string{"-C", tree}, gitNoHooks...), args...)
}

// gitNoHooksEnv is the same two settings as variables, for a process whose git calls are not this package's:
// the agent of an untrusted pull request, and every program that it starts. git reads them before any file.
var gitNoHooksEnv = []string{
	"GIT_CONFIG_COUNT=2",
	"GIT_CONFIG_KEY_0=core.hooksPath", "GIT_CONFIG_VALUE_0=/dev/null",
	"GIT_CONFIG_KEY_1=core.fsmonitor", "GIT_CONFIG_VALUE_1=false",
}

// gitLimit is the longest that one git call may take. The script set no limit. A fetch of a large repository
// over a slow line takes minutes, and a git that hangs for longer than this is one that never ends.
const gitLimit = 10 * time.Minute

// loupeVersion returns loupe's version, read once for the run. No text means that loupe is not on PATH, which
// is an answer: loupeMode decides whether the review command can run without it. A loupe that is there and
// broken, or too old, stops the verb, because a store that is half read would launch an agent onto a review
// that is live.
func (r *run) loupeVersion() (string, error) {
	if r.loupeProbed {
		return r.loupeIs, nil
	}
	version, err := r.loupe().Probe(r.ctx)
	if err != nil {
		return "", failure(err)
	}
	r.loupeProbed, r.loupeIs = true, version
	return version, nil
}

// usesLoupe reports whether the review command writes loupe runs: its first word is one of the commands that
// the setting batch.loupeCommands lists.
func (r *run) usesLoupe(reviewCommand string) bool {
	// The script's first word of an empty command is the empty text, which a list could hold.
	first := ""
	if words := strings.FieldsFunc(reviewCommand, jscompat.IsSpace); len(words) > 0 {
		first = words[0]
	}
	for _, c := range r.cfg.loupeCommands {
		if c == first {
			return true
		}
	}
	return false
}

// loupeMode returns loupe's version when the review command writes loupe runs, and no text when it does not.
// Such a command captures into loupe before it reads a line of the diff, so an agent that was launched with
// no loupe would stop at its own preflight, after the worktree and the tab were spent.
func (r *run) loupeMode(reviewCommand string) (string, error) {
	if !r.usesLoupe(reviewCommand) {
		return "", nil
	}
	version, err := r.loupeVersion()
	if err != nil {
		return "", err
	}
	if version == "" {
		return "", fail("%s", loupe.NeedsLoupe(reviewCommand))
	}
	return version, nil
}

// loupeList and loupeShow read loupe's runs into a value. Every failure stops the verb, because a store that
// is half read would launch an agent onto a review that is live. A caller MUST have read loupeVersion first.
func (r *run) loupeList(into any) error { return failure(r.loupe().List(r.ctx, into)) }

func (r *run) loupeShow(ref string, into any) error { return failure(r.loupe().Show(r.ctx, ref, into)) }

// orcaCall asks Orca and returns the result, or Orca's own words for why there is none. A call that outlives
// the limit stops the verb, because an Orca that hangs answers no later call either. With soft, the timeout
// is returned as the reason: that is for a caller whose failure MUST NOT stop the sweep, such as the cleanup.
//
// The result is nil when there is none. A result that is the JSON null counts as none, as it did in the
// script, where both were tested with one `!result`.
func (r *run) orcaCall(soft bool, command string, flags ...orca.Flag) (result json.RawMessage, reason string, err error) {
	answer := r.orcaClient().Call(r.ctx, r.cfg.orcaLimit, command, flags...)
	if answer.TimedOut {
		msg := "orca " + orcaText(command, flags) + " did not answer within " + seconds(r.cfg.orcaLimit) + "s — check `orca status`, restart Orca if it is wedged, or raise REVIEW_BATCH_ORCA_TIMEOUT_S"
		if soft {
			return nil, msg, nil
		}
		return nil, "", fail("%s", msg)
	}
	if answer.Error != "" {
		return nil, answer.Error, nil
	}
	if len(answer.Result) == 0 || string(answer.Result) == "null" {
		return nil, "", nil
	}
	return answer.Result, "", nil
}

// orca is a probe: no result on any failure, so that the caller decides whether a missing answer matters.
// `wait` counts one as a miss, and `plan` stops on it. The error is the timeout alone.
func (r *run) orca(command string, flags ...orca.Flag) (json.RawMessage, error) {
	result, _, err := r.orcaCall(false, command, flags...)
	return result, err
}

// orcaOrDie stops the verb when Orca gives no result. A plan reads Orca for its collision check, and an empty
// answer from a runtime that is down would read as "nothing is running", and launch onto a review that is
// live.
func (r *run) orcaOrDie(command string, flags ...orca.Flag) (json.RawMessage, error) {
	result, reason, err := r.orcaCall(false, command, flags...)
	if err != nil {
		return nil, err
	}
	if result == nil {
		detail := ""
		if reason != "" {
			detail = " (" + reason + ")"
		}
		return nil, fail("orca %s failed%s — check `orca status`, and start Orca with `orca open`", orcaText(command, flags), detail)
	}
	return result, nil
}

// orcaText writes a call as the script's messages name it: the command and its flags, with no --json.
func orcaText(command string, flags []orca.Flag) string {
	return strings.Join(orca.Args(command, flags...), " ")
}

// decoded reads a result of Orca into a value, and reports whether it could. The script read a result member
// by member, so a result of another shape gave it no value and no error. A caller treats false as a member
// that is not there.
func decoded(result json.RawMessage, into any) bool {
	return result != nil && json.Unmarshal(result, into) == nil
}

// git runs git and returns what it printed, without the space around it. A status other than 0 is an error
// that holds what git printed on stderr, which is what the script's messages quote.
func (r *run) git(args ...string) (string, error) {
	res, err := r.e.Run.Capture(r.ctx, proc.Cmd{Name: "git", Args: args, Limit: gitLimit})
	if err != nil {
		return "", err
	}
	if res.Status != 0 {
		detail := jscompat.TrimSpace(string(res.Stderr))
		if detail == "" {
			detail = "git " + strings.Join(args, " ") + " exited with status " + itoa(res.Status)
		}
		return "", errors.New(detail)
	}
	return jscompat.TrimSpace(string(res.Stdout)), nil
}

// tryGit is git for a question whose failure is an answer: "is this a clone", "does this ref exist". It
// reports false when git fails, and what git printed on stderr is dropped.
func (r *run) tryGit(args ...string) (out string, ok bool) {
	out, err := r.git(args...)
	return out, err == nil
}
