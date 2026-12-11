package batch

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/secondshift-labs/gadfly/internal/jscompat"
	"github.com/secondshift-labs/gadfly/internal/lock"
	"github.com/secondshift-labs/gadfly/internal/settings"
)

// The files that the batch keeps between runs, at the script's paths, so that a machine that moves from the
// script to the binary keeps its state: the plan files under /tmp, and the sweep's state, its lock and the
// closer's log under the batch's state folder.

const (
	stateName    = "sweep-state.json"
	closeLogName = "close-session.log"
)

// stateDir is the folder of the sweep's state: gadfly-review-batch under XDG_STATE_HOME, or ~/.local/state.
func (r *run) stateDir() string { return settings.BatchStateDir(r.e.Settings) }

// statePath is the sweep's state file, lockPath its lock, and closeLog the log of the worker that closes a
// session's tab.
func (r *run) statePath() string { return filepath.Join(r.stateDir(), stateName) }
func (r *run) lockPath() string  { return filepath.Join(r.stateDir(), lock.Name) }
func (r *run) closeLog() string  { return filepath.Join(r.stateDir(), closeLogName) }

// planDir is the folder that holds the plan files. It is /tmp, unless a test names another.
func (r *run) planDir() string {
	if r.e.PlanDir != "" {
		return r.e.PlanDir
	}
	return dirname(planPathFor("x"))
}

// planPath names the plan file of a batch, in the folder of this run.
func (r *run) planPath(id string) string {
	return filepath.Join(r.planDir(), basename(planPathFor(id)))
}

// planDoc is a plan file that was read. A verb reads the fields. The whole document is kept beside them as
// JavaScript holds it after JSON.parse, each key in its place, because `launch` writes the plan back with one
// member changed, and the rest of the file has to come out as it went in.
type planDoc struct {
	// whole is the document. A plan that a person edited can hold members that no field here names.
	whole jscompat.Object

	BatchID  string `json:"batch_id"`
	PlanPath string `json:"plan_path"`
	Viewer   string `json:"viewer"`
	// ReviewCmd is the review command that the plan was made for.
	ReviewCmd string `json:"review_cmd"`
	// Loupe is loupe's version when the plan was made with a review command that writes loupe runs, and nil
	// when it was not.
	Loupe *string `json:"loupe"`
	// Launch holds the pull requests to launch, and Skipped the ones that the plan left out, each with why.
	Launch  []planEntry `json:"launch"`
	Skipped []planEntry `json:"skipped"`
	// Launched holds one record for each agent that a launch started.
	Launched []launchRecord `json:"launched"`
}

// readPlan reads a plan file into a planDoc. The error is the reader's own: a caller words the message.
func readPlan(text []byte) (*planDoc, error) {
	value, err := jscompat.Parse(text)
	if err != nil {
		return nil, err
	}
	whole, isObject := value.(jscompat.Object)
	if !isObject {
		return nil, errors.New("the file holds no JSON object")
	}
	doc := &planDoc{whole: whole}
	if err := json.Unmarshal(text, doc); err != nil {
		return nil, err
	}
	planTrust(doc.Launch, member(whole, "launch"))
	planTrust(doc.Skipped, member(whole, "skipped"))
	return doc, nil
}

// planTrust reads each entry's trust again, from the member that is named exactly `trusted` and that holds
// true. The decoding above matches a key without regard to its letters' case and takes the last match, so
// an entry with `"Trusted": true`, or with `"trusted": false` and `"TRUSTED": true` after it, would launch as
// trusted. The script read the one key, and so does this.
func planTrust(entries []planEntry, raw any) {
	list, _ := raw.([]any)
	for i := range entries {
		entries[i].Trusted = false
		if i < len(list) {
			if entry, isObject := list[i].(jscompat.Object); isObject {
				entries[i].Trusted = member(entry, "trusted") == true
			}
		}
	}
}

// loadPlan reads the plan at a path for a launch or a wait. A plan that is read back has to be the plan that
// the wave belongs to: the path is an argument, so nothing else sees it when wave 2 of one batch is launched
// against the file of another.
//
// The script did not catch a file that is missing or is no JSON, and stopped with Node's trace. This stops
// with one line.
func (r *run) loadPlan(planPath string) (*planDoc, error) {
	text, err := os.ReadFile(planPath)
	if err != nil {
		return nil, fail("cannot read the plan at %s — %s", planPath, err.Error())
	}
	doc, err := readPlan(text)
	if err != nil {
		return nil, fail("the plan at %s is not a plan that can be read (%s)", planPath, err.Error())
	}
	if mismatch := planPathMismatch(planPath, doc.PlanPath); mismatch != "" {
		return nil, fail("%s", mismatch)
	}
	return doc, nil
}

// existingLaunched returns the `launched` list of the plan that is already at a path, as it was read, so that
// a second plan of one batch carries it over. Only a missing file is a first plan: to read a broken one as
// empty would drop the guard against a second tab on a pull request that is already under review.
//
// The value is what JavaScript read: a list where the plan holds one, and whatever else a person wrote there.
// A plan with no such member, or with null there, gives an empty list.
func existingLaunched(planPath string) (any, error) {
	text, err := os.ReadFile(planPath)
	if errors.Is(err, fs.ErrNotExist) {
		return []any{}, nil
	}
	if err != nil {
		return nil, fail("cannot read the existing plan at %s — %s", planPath, err.Error())
	}
	value, err := jscompat.Parse(text)
	if err == nil && value == nil {
		// The script read a member of null there, which JavaScript refuses.
		err = errors.New("the file holds null")
	}
	if err != nil {
		return nil, fail("the existing plan at %s is not valid JSON (%s) — check its launched panes by hand, then delete it to re-plan", planPath, err.Error())
	}
	if whole, isObject := value.(jscompat.Object); isObject {
		for _, m := range whole {
			if m.Key == "launched" && m.Value != nil {
				return m.Value, nil
			}
		}
	}
	return []any{}, nil
}

// writePlanFile writes a plan. The plans are in /tmp, which every user shares, and a fixed temporary name
// there lets another user plant a link that the write follows. A random name that is created exclusively
// cannot be planted first, and the rename replaces the plan's path without following it.
func writePlanFile(planPath string, text []byte) error {
	var suffix [6]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		return fail("cannot write the plan at %s — %s", planPath, err.Error())
	}
	tmp := planPath + "." + hex.EncodeToString(suffix[:]) + ".tmp"
	err := func() error {
		f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return err
		}
		_, err = f.Write(text)
		if closeErr := f.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			return err
		}
		return os.Rename(tmp, planPath)
	}()
	if err != nil {
		_ = os.Remove(tmp)
		return fail("cannot write the plan at %s — %s", planPath, err.Error())
	}
	return nil
}

// record puts the record of one launch into the plan, in the place of any earlier record of the same pull
// request, and writes the plan to its path. The record that it replaces is from an earlier head or command,
// and to leave it would have `wait` watch a terminal that was superseded.
//
// It is written after every launch, and not once at the end: a failure on the next pull request must still
// leave `wait` able to see this one. It goes through a temporary file and a rename, because a crash in the
// middle of a write would cut the plan short and lose the terminal handles of agents that are already
// spending.
func (p *planDoc) record(planPath string, rec launchRecord) error {
	kept := []any{}
	if old, isList := member(p.whole, "launched").([]any); isList {
		for _, item := range old {
			if o, isObject := item.(jscompat.Object); isObject && member(o, "ref") == rec.Ref {
				continue
			}
			kept = append(kept, item)
		}
	}
	p.whole = withMember(p.whole, "launched", append(kept, rec.object()))

	launched := make([]launchRecord, 0, len(p.Launched)+1)
	for _, l := range p.Launched {
		if l.Ref != rec.Ref {
			launched = append(launched, l)
		}
	}
	p.Launched = append(launched, rec)
	return writePlanFile(planPath, append(jscompat.Marshal(p.whole), '\n'))
}

// object is a launch's record as the plan holds it: the eight members of the line that the launch code
// prints, in that line's order, and then the three that `launch` adds.
func (l launchRecord) object() jscompat.Object {
	o := l.line()
	if l.HeadSHA != nil {
		o = append(o, jscompat.Member{Key: "head_sha", Value: *l.HeadSHA})
	}
	if l.ReviewCmd != nil {
		o = append(o, jscompat.Member{Key: "review_cmd", Value: *l.ReviewCmd})
	}
	o = append(o, jscompat.Member{Key: "untrusted", Value: l.Untrusted})
	// Only a launch that follows another at the same head says which one it is, so that the record of a
	// first launch is the script's.
	if l.Attempt > 1 {
		o = append(o, jscompat.Member{Key: "attempt", Value: float64(l.Attempt)})
	}
	if l.Failed != "" {
		o = append(o, jscompat.Member{Key: "failed", Value: l.Failed})
	}
	return o
}

// line is the record of a launch as the launch code prints it, on one line of JSON, before `launch` adds the
// head, the review command and the trust.
func (l launchRecord) line() jscompat.Object {
	return jscompat.Object{
		{Key: "ref", Value: l.Ref},
		{Key: "wave", Value: float64(l.Wave)},
		{Key: "terminal_handle", Value: l.TerminalHandle},
		{Key: "pane_key", Value: l.PaneKey},
		{Key: "launched_at", Value: l.LaunchedAt},
		{Key: "worktree_id", Value: l.WorktreeID},
		{Key: "worktree", Value: l.Worktree},
		{Key: "tab_label", Value: l.TabLabel},
	}
}

// member returns the value of an object's member, or nil for a member that is not there.
func member(o jscompat.Object, key string) any {
	for _, m := range o {
		if m.Key == key {
			return m.Value
		}
	}
	return nil
}

// withMember sets a member as a JavaScript assignment does: a member that is there keeps its place, and a
// new one goes last.
func withMember(o jscompat.Object, key string, value any) jscompat.Object {
	for i := range o {
		if o[i].Key == key {
			o[i].Value = value
			return o
		}
	}
	return append(o, jscompat.Member{Key: key, Value: value})
}

// launchRequest is what the launch code is given for one pull request. The script took each as a flag, and
// the fields have the flags' names. Each is a text, as a flag's value was, so that a value that is missing or
// malformed is refused with the script's message.
type launchRequest struct {
	// RepoRoot is the local clone, and RepoID is Orca's id for it.
	RepoRoot string
	RepoID   string
	// WorktreeName is the name of the review worktree, review-<label>-<number>.
	WorktreeName string
	// PR is the pull request's number, Base its base branch, and Ref its owner/name#number.
	PR   string
	Base string
	Ref  string
	// Wave is the wave that the launch belongs to, as a whole number.
	Wave string
	// PromptFile is the file that holds the agent's first message, and TabLabel the title of its terminal.
	PromptFile string
	TabLabel   string
	// StackPRs holds the number of each pull request that is stacked above this one, and StackBase the base
	// branch at the bottom of the stack. An empty StackBase is no stack base.
	StackPRs  []string
	StackBase string
	// Untrusted marks a pull request from a fork or from an outside author. Its setup does not run, and its
	// agent starts with the user's settings alone.
	Untrusted bool
	// DryRun prints what a launch would do, and changes nothing.
	DryRun bool
}

// launchResult is what the launch code returns: the record of the agent that it started, or for a dry run
// the two lines that say what it would do.
type launchResult struct {
	Record launchRecord
	DryRun string
	// Head is the commit that the launch fetched for the review. A launch that failed after the fetch still
	// names it.
	Head string
}
