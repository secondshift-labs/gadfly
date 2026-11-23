package extension

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/secondshift-labs/gadfly/internal/proc"
	"github.com/secondshift-labs/gadfly/internal/settings"
)

// The calls. gadfly starts an extension's program with its arguments and one more, the name of the call.
// For `describe`, `flavor` and `checks` the program prints one JSON object and exits 0. For `run` it does
// what its command does, with gadfly's own input and output.
//
// Each call gets two variables beside gadfly's own environment: GADFLY_EXTENSION_API, the version of this
// API, and GADFLY_VERSION, the version of the gadfly that calls. An extension reads them to answer with the
// flavor that fits, across a release of either. The `flavor` call gets a third, GADFLY_FLAVOR_IN_USE: the
// folder that gadfly has on record and reads now, which the extension has to leave as it is.

// API is the version of the extension API that this gadfly speaks.
const API = 1

// maxAnswer is the most that a call may print, on stdout and on stderr each. An answer is a few lines of
// JSON. A program that prints without end is stopped here, and not when gadfly's memory is full.
const maxAnswer = 1 << 20

// The three things that an extension can provide, as `describe` names them.
const (
	ProvidesFlavor   = "flavor"
	ProvidesChecks   = "checks"
	ProvidesCommands = "commands"
)

// Description is the answer of `describe`.
type Description struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	// API is the version of the API that the extension answers.
	API      int           `json:"api"`
	Provides []string      `json:"provides"`
	Commands []CommandInfo `json:"commands"`
}

// CommandInfo is one command of an extension: its name and a summary of one line.
type CommandInfo struct {
	Name    string `json:"name"`
	Summary string `json:"summary"`
}

// Gives reports whether the extension provides one of the three things.
func (d Description) Gives(what string) bool { return slices.Contains(d.Provides, what) }

// Check is one check of an extension, as `checks` gives it. Error and Fix are for one that did not pass.
type Check struct {
	ID      string `json:"id"`
	Summary string `json:"summary"`
	OK      bool   `json:"ok"`
	Error   string `json:"error"`
	Fix     string `json:"fix"`
}

// Failed is a call that gave no answer: the program is missing, it ran past its limit, it printed more
// than a call may, it exited with a status other than 0, or what it printed is not the answer of the call. It is never a reason to stop what
// gadfly was doing: the caller keeps what the last good call gave.
type Failed struct {
	Name   string
	Call   string
	Reason string
	// Gone says that the program is no longer at the path that the registry holds, as after a tool moved
	// with a new version of its runtime. No call can answer until the extension is registered again. Args
	// then holds the arguments that it was registered with, for the command that registers it again.
	Gone bool
	Args []string
}

func (f *Failed) Error() string {
	return "the extension " + f.Name + " did not answer " + f.Call + ": " + f.Reason
}

// Fix is what mends the failure, where gadfly can say: the command that registers the extension again, for
// a program that is gone. It has no text for a failure that only the extension's own output explains.
func (f *Failed) Fix() string {
	if !f.Gone {
		return ""
	}
	words := []string{"gadfly extension add", f.Name, "--", "<the program's path>"}
	for _, arg := range f.Args {
		words = append(words, shellWord(arg))
	}
	return "register it where it is now, with `" + strings.Join(words, " ") + "`"
}

// plainWord matches an argument that a shell reads as one word with no quoting.
var plainWord = regexp.MustCompile(`^[A-Za-z0-9_@%+=:,./-]+$`)

// shellWord writes an argument as one word of a command that a fix gives a person to run.
func shellWord(arg string) string {
	if plainWord.MatchString(arg) {
		return arg
	}
	return "'" + strings.ReplaceAll(arg, "'", `'\''`) + "'"
}

// Limits holds the time that each call may take. `run` has none.
type Limits struct {
	Describe, Checks, Flavor time.Duration
}

// LimitsFrom reads the three limits from the settings.
func LimitsFrom(s *settings.Settings) (Limits, error) {
	var out Limits
	for key, into := range map[string]*time.Duration{
		"extensions.describeSeconds": &out.Describe,
		"extensions.checksSeconds":   &out.Checks,
		"extensions.flavorSeconds":   &out.Flavor,
	} {
		seconds, err := s.Int(key)
		if err != nil {
			return Limits{}, err
		}
		*into = time.Duration(seconds) * time.Second
	}
	return out, nil
}

// Caller makes the calls.
type Caller struct {
	Run    proc.Runner
	Limits Limits
	// Dir is the folder that `describe`, `flavor` and `checks` run in: gadfly's configuration folder, which
	// holds the registry. They never run in the working folder of whoever started gadfly, which at a review
	// is the repository under review, where a tool that looks for a project's own configuration would find
	// the pull request's. A command of `run` is the person's own, and runs where they ran it.
	Dir string
	// Version is the version of this gadfly's plugin, which each call gets as GADFLY_VERSION. Its major
	// version is the one that a flavor has to support.
	Version string
	// Usable, when it is not nil, judges the folder that the `flavor` call of an extension gave: it returns
	// why no review could use it as a flavor, or nil. The flavor code supplies it, because that code reads
	// this package.
	Usable func(name, folder string) error

	// Shared says that another sync's answer will do for this caller. A sync that waited for another one
	// then takes the answer that the other one recorded, where this caller's Usable takes it, and asks the
	// extension nothing. A review's refresh and the syncs at the times of extensions.syncOn are shared. A
	// command that a person ran to ask the extension is not: it asks, once the other sync has ended.
	Shared bool

	// Waiting, when it is not nil, is called once with the extension's name when a sync finds the
	// extension's lock held and begins to wait. The command line prints a line then.
	Waiting func(name string)

	// grace, silence and alive are a test's: how long a sync waits for another one beyond the limits of
	// its two calls, how long a lock has to stay untouched before it counts as left behind, and whether a
	// process is running. With no value they are five seconds, ten seconds and the real answer.
	grace   time.Duration
	silence time.Duration
	alive   func(pid int) bool
}

// NewCaller returns the caller of a machine, with the built-in time limits. A command that has read the
// settings puts their limits in their place.
func NewCaller(run proc.Runner, env settings.Env, version string) Caller {
	return Caller{Run: run, Dir: settings.ConfigDir(env), Version: version,
		Limits: Limits{Describe: 5 * time.Second, Checks: 30 * time.Second, Flavor: 120 * time.Second}}
}

// environment holds the variables that each call gets beside gadfly's own.
func (c Caller) environment() []string {
	env := []string{"GADFLY_EXTENSION_API=" + strconv.Itoa(API)}
	if c.Version != "" {
		env = append(env, "GADFLY_VERSION="+c.Version)
	}
	return env
}

// answer runs one call and reads its one JSON object into a value. more holds variables that this call gets
// beside the ones of every call.
func (c Caller) answer(ctx context.Context, e Entry, limit time.Duration, into any, call string, more ...string) error {
	failed := func(reason string) error { return &Failed{Name: e.Name, Call: call, Reason: reason} }
	args := append(slices.Clone(e.Args), call)
	// The time that the call has is its own limit, or what is left of the caller's, when that is less: the
	// daily precheck gives every sync one share of its own time.
	had := limit
	if end, set := ctx.Deadline(); set && time.Until(end) < had {
		had = time.Until(end)
	}
	res, err := c.Run.Capture(ctx, proc.Cmd{Name: e.Program, Args: args, Dir: c.Dir, Env: append(c.environment(), more...), Limit: limit, MaxOutput: maxAnswer})
	switch {
	case errors.Is(err, proc.ErrNotFound):
		return &Failed{Name: e.Name, Call: call, Reason: "its program " + e.Program + " is not there, or is no program that you can run", Gone: true, Args: e.Args}
	case errors.Is(err, proc.ErrOutput):
		return failed("it printed more than a call may, which is 1 MB")
	case errors.Is(err, proc.ErrTimeout):
		if had < limit {
			// The caller's own time ended the call, and not the call's limit. The reason says so: a
			// person who reads it would else raise a limit that was never reached.
			return failed("it ran past the " + span(had) + " that the command which asked had left for it, with its own limit at " + span(limit))
		}
		return failed("it ran past the " + span(had) + " that it had")
	case err != nil:
		return failed(err.Error())
	case res.Status != 0:
		reason := fmt.Sprintf("`%s %s` exited with status %d", e.Program, strings.Join(args, " "), res.Status)
		if line := lastLine(res.Stderr); line != "" {
			reason += ": " + line
		}
		return failed(reason)
	}
	dec := json.NewDecoder(bytes.NewReader(res.Stdout))
	if err := dec.Decode(into); err != nil {
		return failed("what it printed is not one JSON object: " + err.Error())
	}
	if dec.More() {
		return failed("it printed more than one JSON object")
	}
	return nil
}

// span writes a length of time for a person: in whole seconds, or in milliseconds below one second.
func span(d time.Duration) string {
	if d < time.Second {
		return max(d, 0).Round(time.Millisecond).String()
	}
	return d.Round(time.Second).String()
}

// lastLine returns the last line of what a call printed on stderr that has text. A program prints what it
// is doing first and why it stopped last, so the last line is the reason.
func lastLine(b []byte) string {
	text := strings.TrimSpace(string(b))
	if at := strings.LastIndexAny(text, "\r\n"); at >= 0 {
		text = strings.TrimSpace(text[at+1:])
	}
	return text
}

// Describe asks an extension what it is. An answer of another API version than this gadfly's is a fault:
// gadfly cannot tell what such an extension expects of it.
func (c Caller) Describe(ctx context.Context, e Entry) (Description, error) {
	var d Description
	if err := c.answer(ctx, e, c.Limits.Describe, &d, "describe"); err != nil {
		return Description{}, err
	}
	if d.API != API {
		return Description{}, &Fault{Msg: fmt.Sprintf("the extension %s answers version %d of the extension API, and this gadfly speaks version %d", e.Name, d.API, API),
			Fix: "update gadfly, or the tool that the extension belongs to"}
	}
	for _, what := range d.Provides {
		if !slices.Contains([]string{ProvidesFlavor, ProvidesChecks, ProvidesCommands}, what) {
			return Description{}, &Failed{Name: e.Name, Call: "describe", Reason: fmt.Sprintf("it says that it provides %q, which is none of flavor, checks and commands", what)}
		}
	}
	return d, nil
}

// Flavor asks an extension for the folder of its flavor, which the extension brings up to date first. It
// makes describe before it. The answer has to be the absolute path of a folder that is there.
func (c Caller) Flavor(ctx context.Context, e Entry) (folder string, d Description, err error) {
	if d, err = c.Describe(ctx, e); err != nil {
		return "", d, err
	}
	if !d.Gives(ProvidesFlavor) {
		return "", d, &Failed{Name: e.Name, Call: "flavor", Reason: "it says that it provides no flavor"}
	}
	folder, err = c.flavorCall(ctx, e, "")
	return folder, d, err
}

// flavorCall is the `flavor` call alone, for a caller that has made describe. inUse is the folder that gadfly
// has on record, or no text. The extension is told it, because it is the one folder that the extension has
// to leave as it is: gadfly reads it until another answer is recorded, and an answer can be refused, or its
// record not written, with no word to the extension.
func (c Caller) flavorCall(ctx context.Context, e Entry, inUse string) (string, error) {
	failed := func(reason string) error { return &Failed{Name: e.Name, Call: "flavor", Reason: reason} }
	var answer struct {
		Path string `json:"path"`
	}
	if err := c.answer(ctx, e, c.Limits.Flavor, &answer, "flavor", "GADFLY_FLAVOR_IN_USE="+inUse); err != nil {
		return "", err
	}
	switch info, statErr := os.Stat(answer.Path); {
	case answer.Path == "":
		return "", failed("its answer has no path")
	case !filepath.IsAbs(answer.Path):
		return "", failed("the path " + answer.Path + " that it gave does not start at the root")
	case statErr != nil || !info.IsDir():
		return "", failed("the path " + answer.Path + " that it gave is no folder")
	}
	folder := filepath.Clean(answer.Path)
	if c.Usable != nil {
		// A flavor of another major version, or one with no top file, would stop every review. It is a call
		// that failed, so the folder of the last answer stays in use.
		if err := c.Usable(e.Name, folder); err != nil {
			return "", failed("the folder that it gave cannot be used as a flavor: " + err.Error())
		}
	}
	return folder, nil
}

// Checks asks an extension for its checks, after describe. An extension that provides none gives none.
func (c Caller) Checks(ctx context.Context, e Entry) ([]Check, Description, error) {
	d, err := c.Describe(ctx, e)
	if err != nil || !d.Gives(ProvidesChecks) {
		return nil, d, err
	}
	var answer struct {
		Checks []Check `json:"checks"`
	}
	if err := c.answer(ctx, e, c.Limits.Checks, &answer, "checks"); err != nil {
		return nil, d, err
	}
	for _, check := range answer.Checks {
		if check.ID == "" || check.Summary == "" {
			return nil, d, &Failed{Name: e.Name, Call: "checks", Reason: "a check of its answer has no id or no summary"}
		}
	}
	return answer.Checks, d, nil
}

// Pass runs one command of an extension with gadfly's own input and output, and returns the command's
// exit status. It makes describe before it, and refuses a command that the extension does not name. The
// command itself has no time limit.
func (c Caller) Pass(ctx context.Context, e Entry, command string, args []string) (int, error) {
	d, err := c.Describe(ctx, e)
	if err != nil {
		return 0, err
	}
	names := make([]string, len(d.Commands))
	for i, info := range d.Commands {
		names[i] = info.Name
	}
	if !slices.Contains(names, command) {
		fix := "the extension " + e.Name + " has no command"
		if len(names) > 0 {
			fix = "its commands are " + strings.Join(names, ", ")
		}
		return 0, &Refusal{Msg: "the extension " + e.Name + " has no command named " + command, Fix: fix}
	}
	status, err := c.Run.Pass(ctx, proc.Cmd{Name: e.Program, Args: append(append(slices.Clone(e.Args), "run", command), args...), Env: c.environment()})
	if err != nil {
		return 0, &Failed{Name: e.Name, Call: "run " + command, Reason: err.Error()}
	}
	return status, nil
}
