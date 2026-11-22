package batch

import (
	"context"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/secondshift-labs/gadfly/internal/ghcli"
	"github.com/secondshift-labs/gadfly/internal/loupe"
	"github.com/secondshift-labs/gadfly/internal/orca"
	"github.com/secondshift-labs/gadfly/internal/proc"
	"github.com/secondshift-labs/gadfly/internal/settings"
)

// Env is what the batch commands read from the process that runs them. A test supplies its own.
type Env struct {
	// Run starts every child process.
	Run proc.Runner
	// Settings is what the settings read from the process. Its Lookup is also how a verb reads a variable that
	// is no setting, such as the ones that Orca sets in a terminal.
	Settings settings.Env
	// Stdout and Stderr are where a verb prints.
	Stdout io.Writer
	Stderr io.Writer
	// Dir is the working folder, which the script read as process.cwd().
	Dir string
	// Version is gadfly's version, for the first line of preflight.
	Version string
	// PluginVersion is the version of the plugin that the binary was built with. Each flavor has to support
	// its major version.
	PluginVersion string
	// Executable is the path of the binary that runs. close-session starts it again as its worker.
	Executable string
	// Environ returns the process's whole environment, as NAME=value entries. Nil means os.Environ. The worker
	// that close-session starts gets it, with a few variables added.
	Environ func() []string
	// Now gives the present time. Nil means time.Now.
	Now func() time.Time
	// Sleep waits between two polls. Nil means time.Sleep. A test supplies its own, so that it does not wait.
	Sleep func(time.Duration)
	// Queue returns the queue of the pull requests that wait on the viewer's review, as the JSON that
	// `gadfly queue requested --format json` prints. The script started that command. The binary holds the
	// queue, so the command line fills this in with a call, and a test with a text.
	Queue func(ctx context.Context) ([]byte, error)
	// QueueChanged reports whether any pull request in the scope of that queue was updated at or after a
	// time. The check of `gadfly sweep --check` asks it first when the setting sweep.checkChangedOnly is on.
	// Nil means that the question cannot be asked, and the check then reads the whole queue.
	QueueChanged func(ctx context.Context, since time.Time) (bool, error)
	// PlanDir is the folder that holds the plan files. Empty means /tmp, which is the script's.
	PlanDir string
}

func (e Env) now() time.Time {
	if e.Now != nil {
		return e.Now()
	}
	return time.Now()
}

// nowMs is the present time as the script's Date.now() gives it: milliseconds, as a number.
func (e Env) nowMs() float64 { return float64(e.now().UnixMilli()) }

func (e Env) sleep(d time.Duration) {
	if e.Sleep != nil {
		e.Sleep(d)
		return
	}
	time.Sleep(d)
}

func (e Env) environ() []string {
	if e.Environ != nil {
		return e.Environ()
	}
	return os.Environ()
}

// variable returns a variable of the process and whether it is set. A variable can be set and empty.
func (e Env) variable(name string) (string, bool) {
	if e.Settings.Lookup == nil {
		return "", false
	}
	return e.Settings.Lookup(name)
}

// Failure is what the script's die printed: one line on stderr after "review-batch: ", and exit status 1.
// Every error that a verb returns is one.
type Failure struct {
	Msg string
}

func (f *Failure) Error() string { return f.Msg }

// fail makes a Failure, as die did in the script.
func fail(format string, a ...any) error {
	return &Failure{Msg: fmt.Sprintf(format, a...)}
}

// failure makes a Failure from another package's error, with that error's text as the whole message.
func failure(err error) error {
	if err == nil {
		return nil
	}
	return &Failure{Msg: err.Error()}
}

// run is one call of a verb: the process, the settings, and what the script read once and kept for the run.
type run struct {
	ctx context.Context
	e   Env
	cfg config
	// settings is the settings of this run, which the clone folders and the ticket projects are read from.
	settings *settings.Settings

	// loupeProbed says that loupe's version was read, and loupeIs is what it was. No text means no loupe.
	loupeProbed bool
	loupeIs     string
	// clones holds the clone of each repository that was looked for, where no text means that none was found.
	// orcaClones holds the clones that Orca tracks, once orcaClonesRead says that they were read.
	clones         map[string]string
	orcaClones     []clone
	orcaClonesRead bool
}

func (r *run) gh() ghcli.Client        { return ghcli.Client{Run: r.e.Run} }
func (r *run) loupe() loupe.Client     { return loupe.Client{Run: r.e.Run} }
func (r *run) orcaClient() orca.Client { return orca.Client{Run: r.e.Run} }

// say prints to stdout, as process.stdout.write did. A verb's report is not worth a failure when the reader
// of stdout has gone, so the error is dropped.
func (r *run) say(format string, a ...any) {
	_, _ = fmt.Fprintf(r.e.Stdout, format, a...)
}

// warn prints one line to stderr after "review-batch: ", for what the script printed there and went on.
func (r *run) warn(format string, a ...any) {
	_, _ = fmt.Fprintf(r.e.Stderr, "review-batch: "+format+"\n", a...)
}

// config holds the values that the script read from the environment when it loaded. Each one is a setting
// now, and the variable that the script read still feeds it.
type config struct {
	max           int
	reviewCommand string
	loupeCommands []string
	// The times. Each is a number of seconds in the settings, which can be a fraction.
	confirm       time.Duration
	orcaLimit     time.Duration
	closeGrace    time.Duration
	closeDeadline time.Duration
	startGrace    time.Duration
	deadline      time.Duration
	cleanupIdle   time.Duration
	limitHold     time.Duration
	// The four of the precheck, which the script did not have.
	checkLimit       time.Duration
	checkParallel    int
	checkChangedOnly bool
	checkLightQuery  bool
}

// loadConfig reads every setting of the batch and of the sweep. A value that fails its check stops the verb
// with the settings' message, as a bad variable stopped the script when it loaded. For a variable that the
// script read, that message is the script's own.
func loadConfig(env settings.Env) (*settings.Settings, config, error) {
	s, err := settings.Load(env)
	if err != nil {
		return nil, config{}, failure(err)
	}
	var c config
	whole := func(path string, into *int) {
		if err == nil {
			*into, err = s.Int(path)
		}
	}
	seconds := func(path string, into *time.Duration) {
		if err != nil {
			return
		}
		var v settings.Value
		if v, err = s.Resolve(path); err != nil {
			return
		}
		n, isNumber := v.V.(float64)
		if !isNumber {
			err = fmt.Errorf("the setting %s is not a number of seconds", path)
			return
		}
		*into = time.Duration(n * float64(time.Second))
	}
	flag := func(path string, into *bool) {
		if err == nil {
			*into, err = s.Bool(path)
		}
	}
	whole("batch.max", &c.max)
	seconds("batch.confirmSeconds", &c.confirm)
	seconds("batch.orcaSeconds", &c.orcaLimit)
	seconds("batch.closeGraceSeconds", &c.closeGrace)
	seconds("batch.closeDeadlineSeconds", &c.closeDeadline)
	seconds("batch.startGraceSeconds", &c.startGrace)
	seconds("batch.deadlineSeconds", &c.deadline)
	seconds("batch.cleanupIdleSeconds", &c.cleanupIdle)
	seconds("batch.limitHoldSeconds", &c.limitHold)
	whole("sweep.checkParallel", &c.checkParallel)
	flag("sweep.checkChangedOnly", &c.checkChangedOnly)
	flag("sweep.checkLightQuery", &c.checkLightQuery)
	var checkSeconds int
	whole("sweep.checkSeconds", &checkSeconds)
	c.checkLimit = time.Duration(checkSeconds) * time.Second
	if err == nil {
		c.reviewCommand, err = s.Text("batch.reviewCommand")
	}
	if err == nil {
		c.loupeCommands, err = loupeReviewCmds(s)
	}
	if err != nil {
		return nil, config{}, failure(err)
	}
	return s, c, nil
}
