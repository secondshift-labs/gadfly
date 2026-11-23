// Package doctor checks what a machine is missing for gadfly, prints the fix for each gap, and installs loupe on
// request.
package doctor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	shipped "github.com/secondshift-labs/gadfly"
	"github.com/secondshift-labs/gadfly/internal/extension"
	"github.com/secondshift-labs/gadfly/internal/flavor"
	"github.com/secondshift-labs/gadfly/internal/ghcli"
	"github.com/secondshift-labs/gadfly/internal/harness"
	"github.com/secondshift-labs/gadfly/internal/loupe"
	"github.com/secondshift-labs/gadfly/internal/orca"
	"github.com/secondshift-labs/gadfly/internal/proc"
	"github.com/secondshift-labs/gadfly/internal/settings"
)

// The names that --for takes: each skill, and the bot.
const (
	Local       = "gadfly-review-local"
	PR          = "gadfly-review-pr"
	Repo        = "gadfly-review-repo"
	Batch       = "gadfly-review-batch"
	Queue       = "gadfly-pr-queue"
	Feedback    = "gadfly-pr-feedback"
	Description = "gadfly-pr-description"
	CLI         = "gadfly-cli"
	Bot         = "bot"
)

// Skills lists the skills, in the order that the guide names them.
var Skills = []string{Local, PR, Repo, Batch, Queue, Feedback, Description, CLI}

// Targets lists every name that --for takes.
var Targets = append(append([]string{}, Skills...), Bot)

// Outcome is the word that a row prints.
type Outcome string

// The four outcomes of a row.
const (
	OK   Outcome = "ok"
	Gap  Outcome = "gap"
	Skip Outcome = "skip"
	Note Outcome = "note"
)

// Result is what a probe found.
type Result struct {
	Outcome Outcome
	// Detail is printed after the summary, such as a version.
	Detail string
	// Error and Fix are the two lines of a gap.
	Error string
	Fix   string
}

// Env is what a probe works with.
type Env struct {
	Run proc.Runner
	// Version is the binary's version, and PluginVersion is the plugin's version at build time.
	Version       string
	PluginVersion string
	// Settings is what the settings read from the process.
	Settings settings.Env
	// Target is the skill, or the bot, that the run is for. It is empty for a run of every row. A row whose
	// answer depends on who asks reads it.
	Target string
	// Builtins holds the names of gadfly's own commands. An extension of one of those names has no shortcut.
	Builtins []string
	// Now gives the present time. Nil means time.Now.
	Now func() time.Time
}

// Check is one row of the checks table.
type Check struct {
	ID      string
	Summary string
	// Needs names the skills that need the row, and the bot.
	Needs []string
	// After names the row that this one depends on. When that row has a gap, this one is skipped.
	After string
	// Probe looks at the machine. Its error is a fault: a program that is present failed in a way that the row
	// does not expect.
	Probe func(ctx context.Context, env Env) (Result, error)
}

// Fault is a probe's error, with the fix to print when there is one.
type Fault struct {
	Msg string
	Fix string
}

func (f *Fault) Error() string { return f.Msg }

var (
	ghSkills   = []string{PR, Batch, Queue, Feedback, Description}
	orcaSkills = []string{Batch, Bot}
)

// Checks is the table. The Requirements table of docs/install.md holds the same ids, and a test compares the
// two. A stage that changes a row here changes that table in the same commit.
var Checks = []Check{
	{ID: "git", Summary: "git runs", Needs: []string{Local, PR, Repo, Batch, Feedback, Description},
		Probe: runs("git", "install git", "--version")},
	{ID: "python3", Summary: "python3 runs", Needs: []string{Local, PR, Repo},
		Probe: runs("python3", "install Python 3", "--version")},
	{ID: "jq", Summary: "jq runs", Needs: []string{Local, PR, Repo},
		Probe: runs("jq", "install jq", "--version")},
	{ID: "bash", Summary: "bash runs", Needs: []string{Local, PR, Repo, Batch},
		Probe: probeBash},
	{ID: "gh", Summary: "the GitHub CLI runs", Needs: ghSkills,
		Probe: runs("gh", "install the GitHub CLI from https://cli.github.com", "--version")},
	{ID: "gh-login", Summary: "gh is logged in with the repo and read:org scopes", Needs: ghSkills, After: "gh",
		Probe: probeLogin},
	{ID: "loupe", Summary: "loupe is " + loupe.MinVersion + " or later", Needs: []string{PR, Batch},
		Probe: probeLoupe},
	{ID: "lsof", Summary: "lsof runs", Needs: []string{Batch},
		Probe: runs("lsof", "install lsof", "-v")},
	{ID: "mise", Summary: "mise, which marks an untrusted pull request's config", Needs: []string{Batch},
		Probe: probeMise},
	{ID: "claude", Summary: "Claude Code runs", Needs: []string{Batch},
		Probe: runs("claude", "install Claude Code", "--version")},
	{ID: "orca", Summary: "orca is on PATH", Needs: orcaSkills,
		Probe: probeOrca},
	{ID: "orca-runtime", Summary: "Orca's runtime is reachable", Needs: orcaSkills, After: "orca",
		Probe: probeOrcaRuntime},
	{ID: "orca-schema", Summary: "Orca has the commands and flags that gadfly uses", Needs: orcaSkills, After: "orca",
		Probe: probeOrcaSchema},
	{ID: "plugin-version", Summary: "the gadfly plugin in each harness is at this binary's version", Needs: Skills,
		Probe: probePluginVersion},
	{ID: "settings", Summary: "the settings can be read and every key is known", Needs: Targets,
		Probe: probeSettings},
	{ID: "flavor", Summary: "the flavor in effect can be used", Needs: Targets, After: "settings",
		Probe: probeFlavor},
	{ID: "orgs", Summary: "the queue has organizations to search", Needs: []string{Batch, Queue, Bot}, After: "flavor",
		Probe: probeOrgs},
	{ID: "clone-roots", Summary: "each folder of local clones is there", Needs: []string{Batch}, After: "flavor",
		Probe: probeCloneRoots},
	{ID: "sweep-lock", Summary: "the folder of the sweep's lock can be written", Needs: []string{Batch},
		Probe: probeSweepLock},
}

// runs makes the probe of a row that asks only that a program runs.
func runs(name, fix string, args ...string) func(context.Context, Env) (Result, error) {
	return func(ctx context.Context, env Env) (Result, error) {
		res, err := env.Run.Capture(ctx, proc.Cmd{Name: name, Args: args})
		if errors.Is(err, proc.ErrNotFound) {
			return Result{Outcome: Gap, Error: name + " is not on PATH", Fix: fix}, nil
		}
		call := name + " " + strings.Join(args, " ")
		if err != nil {
			return Result{}, &Fault{Msg: "`" + call + "` failed: " + err.Error()}
		}
		if res.Status != 0 {
			return Result{}, &Fault{Msg: fmt.Sprintf("`%s` exited with status %d", call, res.Status)}
		}
		return Result{Outcome: OK}, nil
	}
}

// probeBash asks that bash runs. The batch skill's terminal runs a repository's setup with it, so a missing
// bash is a gap there, and in a run of every row. For one of the three review skills it is a note: in Claude
// Code, the hook that keeps gadfly's agents from writing to GitHub is a bash script, and without bash the
// hook is off and no review stops.
func probeBash(ctx context.Context, env Env) (Result, error) {
	res, err := runs("bash", "install bash", "--version")(ctx, env)
	if err == nil && res.Outcome == Gap && slices.Contains([]string{Local, PR, Repo}, env.Target) {
		return Result{Outcome: Note, Detail: "not on PATH, so in Claude Code the hook that keeps gadfly's agents from writing to GitHub is off"}, nil
	}
	return res, err
}

func probeLogin(ctx context.Context, env Env) (Result, error) {
	auth, err := ghcli.Client{Run: env.Run}.AuthStatus(ctx)
	if err != nil {
		return Result{}, &Fault{Msg: err.Error(), Fix: "update the GitHub CLI, then run `gh auth status`"}
	}
	if !auth.LoggedIn {
		// gh can be logged in to one host and use another, so a host other than github.com is named.
		if auth.Host != "" && auth.Host != "github.com" {
			return Result{Outcome: Gap, Error: "gh has no working login on " + auth.Host, Fix: "gh auth login --hostname " + auth.Host}, nil
		}
		return Result{Outcome: Gap, Error: "gh has no working login", Fix: "gh auth login"}, nil
	}
	// A token that reports no scopes, such as a fine-grained one, cannot be judged here.
	if len(auth.Scopes) == 0 {
		return Result{Outcome: OK, Detail: auth.Login + ", with a token that reports no scopes"}, nil
	}
	var lacks []string
	for _, scope := range []string{"repo", "read:org"} {
		if !auth.HasScope(scope) {
			lacks = append(lacks, scope)
		}
	}
	if len(lacks) > 0 {
		return Result{Outcome: Gap,
			Error: "the gh login " + auth.Login + " lacks the scope " + strings.Join(lacks, " and "),
			Fix:   "gh auth refresh -s repo,read:org"}, nil
	}
	return Result{Outcome: OK, Detail: auth.Login}, nil
}

func probeLoupe(ctx context.Context, env Env) (Result, error) {
	version, err := loupe.Client{Run: env.Run}.Version(ctx)
	if errors.Is(err, proc.ErrNotFound) {
		return Result{Outcome: Gap, Error: "loupe is not on PATH", Fix: "gadfly doctor --fix"}, nil
	}
	stale := "run `which -a loupe` and remove the stale entry ahead of loupe " + loupe.MinVersion + " or later on PATH"
	if err != nil {
		return Result{}, &Fault{Msg: err.Error(), Fix: stale}
	}
	ok, err := loupe.AtLeast(version, loupe.MinVersion)
	if err != nil {
		return Result{}, &Fault{Msg: err.Error(), Fix: stale}
	}
	if !ok {
		return Result{Outcome: Gap, Error: "loupe " + version + " is older than " + loupe.MinVersion, Fix: "loupe update"}, nil
	}
	return Result{Outcome: OK, Detail: version}, nil
}

func probeMise(_ context.Context, env Env) (Result, error) {
	if _, err := env.Run.LookPath("mise"); err != nil {
		return Result{Outcome: Note, Detail: "absent"}, nil
	}
	return Result{Outcome: Note, Detail: "present"}, nil
}

func probeOrca(_ context.Context, env Env) (Result, error) {
	if _, err := env.Run.LookPath("orca"); err != nil {
		return Result{Outcome: Gap, Error: "orca is not on PATH", Fix: "install Orca and put its CLI on PATH"}, nil
	}
	return Result{Outcome: OK}, nil
}

func probeOrcaRuntime(ctx context.Context, env Env) (Result, error) {
	status, err := orca.Client{Run: env.Run}.Status(ctx)
	// Orca refuses the call while its runtime is not ready, which is the gap that this row exists to show.
	var refusal *orca.Refusal
	if errors.As(err, &refusal) {
		return Result{Outcome: Gap, Error: "Orca's runtime did not answer: " + refusal.Message, Fix: "orca open"}, nil
	}
	if err != nil {
		return Result{}, &Fault{Msg: err.Error()}
	}
	if !status.Reachable {
		state := status.State
		if state == "" {
			state = "not reachable"
		}
		return Result{Outcome: Gap, Error: "Orca's runtime is " + state, Fix: "orca open"}, nil
	}
	return Result{Outcome: OK}, nil
}

func probeOrcaSchema(ctx context.Context, env Env) (Result, error) {
	schema, err := orca.Client{Run: env.Run}.AgentContext(ctx)
	if err != nil {
		return Result{}, &Fault{Msg: err.Error()}
	}
	// What a batch uses, and what only the bot uses. The bot runs a batch, so it needs both.
	batch, bot := orca.Compare(schema, false), orca.Compare(schema, true)
	switch {
	case len(batch) > 0 && env.Target == Batch:
		return Result{Outcome: Gap, Error: "this Orca no longer has " + strings.Join(batch, ", "), Fix: "update gadfly"}, nil
	case len(batch) > 0:
		return Result{Outcome: Gap, Error: "this Orca no longer has " + strings.Join(append(batch, bot...), ", "), Fix: "update gadfly"}, nil
	case len(bot) > 0 && env.Target == Bot:
		return Result{Outcome: Gap, Error: "this Orca does not have " + strings.Join(bot, ", ") + ", which the bot uses",
			Fix: "update Orca, and update gadfly where Orca is current"}, nil
	case len(bot) > 0 && env.Target == "":
		// A run of every row is no question about the bot. A machine with no bot loses nothing here.
		return Result{Outcome: Note, Detail: "this Orca does not have " + strings.Join(bot, ", ") + ": only `gadfly bot` uses them"}, nil
	}
	return Result{Outcome: OK}, nil
}

var releasePattern = regexp.MustCompile(`^\d+\.\d+\.\d+$`)

// IsRelease reports whether a version is three numbers and nothing else. The build task stamps what git describe
// prints, which starts with v, so a build from a clone is never taken for a release.
func IsRelease(version string) bool { return releasePattern.MatchString(version) }

func probePluginVersion(ctx context.Context, env Env) (Result, error) {
	if !IsRelease(env.Version) {
		return Result{Outcome: Skip, Detail: "this build is not a release"}, nil
	}
	const fix = "gadfly update --plugins"
	var at, differ []string
	for _, h := range harness.All {
		if _, err := env.Run.LookPath(h.Name); err != nil {
			continue
		}
		version, err := h.PluginVersion(ctx, env.Run)
		if err != nil {
			return Result{}, &Fault{Msg: err.Error()}
		}
		switch version {
		case "":
			// The harness does not have the plugin, so it is passed over.
		case env.Version:
			at = append(at, h.Name)
		default:
			differ = append(differ, h.Name+" has "+version)
		}
	}
	if len(differ) > 0 {
		return Result{Outcome: Gap, Error: "the gadfly plugin is not at " + env.Version + ": " + strings.Join(differ, ", "), Fix: fix}, nil
	}
	if len(at) == 0 {
		return Result{Outcome: Gap, Error: "no harness on PATH has the gadfly plugin", Fix: fix}, nil
	}
	return Result{Outcome: OK, Detail: strings.Join(at, ", ")}, nil
}

// probeOrgs looks for the organizations that the queue searches. The list is the boundary of the search and
// has no default, so the queue skill and the bot cannot work without it. The batch skill needs it only for a
// sweep, which reads the queue, so for that skill a missing list is a note.
//
// One program reads the list: `gadfly queue`, which the queue skill calls and which the sweep starts. It reads
// the setting from any source, so a list that only the settings file gives is a list for every reader.
func probeOrgs(_ context.Context, env Env) (Result, error) {
	s, err := settings.Load(env.Settings)
	if err != nil {
		return Result{}, &Fault{Msg: err.Error()}
	}
	orgs, _, err := s.List("orgs")
	if err != nil {
		return Result{}, &Fault{Msg: err.Error()}
	}
	if len(orgs) == 0 {
		if env.Target == Batch {
			return Result{Outcome: Note, Detail: "none set, and a sweep needs them to read the queue"}, nil
		}
		return Result{Outcome: Gap, Error: "the setting orgs has no value, so the queue has no organization to search",
			Fix: "gadfly settings set orgs <org>..."}, nil
	}
	// The queue skill and the sweep both read the queue from gadfly queue, which takes the list from the
	// variable or from the settings file. So a list from either is a list for every reader.
	return Result{Outcome: OK, Detail: strings.Join(orgs, ", ")}, nil
}

// probeCloneRoots looks at each folder that the setting cloneRoots names. A batch looks there for the clone of a
// pull request's repository, after Orca's own list. No folder at all is no gap: a batch then looks under the
// folder that it is started in. A folder that is named and is not there is one: the setting has a typing
// mistake, or the disk is not mounted, and a batch would say only that it found no clone.
func probeCloneRoots(_ context.Context, env Env) (Result, error) {
	s, err := settings.Load(env.Settings)
	if err != nil {
		return Result{}, &Fault{Msg: err.Error()}
	}
	roots, _, err := s.List("cloneRoots")
	if err != nil {
		return Result{}, &Fault{Msg: err.Error()}
	}
	if len(roots) == 0 {
		return Result{Outcome: Note, Detail: "none set, so a batch looks among Orca's repositories and under the folder that it starts in"}, nil
	}
	for _, root := range roots {
		dir := settings.ExpandHome(root, env.Settings.Home)
		// A relative entry is taken from the folder that a batch starts in, which is not known here.
		if !filepath.IsAbs(dir) {
			continue
		}
		if info, err := os.Stat(dir); err != nil || !info.IsDir() {
			return Result{Outcome: Gap, Error: "the clone folder " + dir + ", which the setting cloneRoots names, is not there",
				Fix: "gadfly settings set cloneRoots <folder>..."}, nil
		}
	}
	return Result{Outcome: OK, Detail: strings.Join(roots, ", ")}, nil
}

// probeSweepLock looks at the folder that holds the sweep's lock, which a sweep and an update each take. A
// folder that is not there yet is made by the first of them, so the nearest folder that exists is the one
// that has to be writable.
func probeSweepLock(_ context.Context, env Env) (Result, error) {
	dir := settings.BatchStateDir(env.Settings)
	fix := "make " + dir + " a folder that you can write"
	at := dir
	for {
		info, err := os.Stat(at)
		if err == nil {
			// A file where a folder has to be stops the folder from being made, and can itself be written.
			if !info.IsDir() {
				return Result{Outcome: Gap, Error: at + " is not a folder, so a sweep and an update cannot take their lock in " + dir, Fix: fix}, nil
			}
			break
		}
		// A link that leads nowhere is in the way too: nothing can be made at its name.
		if _, lerr := os.Lstat(at); lerr == nil {
			return Result{Outcome: Gap, Error: at + " is a link that leads nowhere, so a sweep and an update cannot take their lock in " + dir, Fix: fix}, nil
		}
		parent := filepath.Dir(at)
		if parent == at {
			break
		}
		at = parent
	}
	if err := unix.Access(at, unix.W_OK|unix.X_OK); err != nil {
		return Result{Outcome: Gap, Error: "the folder " + at + " cannot be written, so a sweep and an update cannot take their lock in " + dir, Fix: fix}, nil
	}
	return Result{Outcome: OK}, nil
}

// probeSettings reads the settings file and resolves every key, so that a file that cannot be read, a key that
// the table lacks and a value that fails its check each show here before a command meets them.
// probeFlavor runs the check of the flavor in effect. A flavor that cannot be used is a gap that names its
// file: every command that reads a setting stops on it, and so does every review. An override that is
// behind is a note and no gap, because a review still runs with it, and only the flavor's maintainer can
// clear it.
func probeFlavor(ctx context.Context, env Env) (Result, error) {
	// A variable wins over the settings file, so where one chose the flavor, the file's key turns nothing off.
	fix := "mend that file, or turn the flavor off with `gadfly settings unset flavor`"
	if s, err := settings.Load(env.Settings.Lenient(nil)); err == nil {
		if variable, set := s.Variable("flavor"); set {
			fix = "mend that file, or change the variable " + variable + ", which chose the flavor: set and empty, it turns the flavor off"
		}
	}
	chosen, err := flavor.Chosen(env.Settings)
	if err != nil {
		return Result{Outcome: Gap, Error: err.Error(), Fix: fix}, nil
	}
	// No older file is fetched here: `gadfly flavor check` shows how a file changed.
	report, err := flavor.Check(ctx, chosen, env.PluginVersion, env.Settings, shipped.Core, nil)
	var bad *flavor.Fault
	var registry *extension.Fault
	switch {
	case errors.As(err, &bad):
		return Result{Outcome: Gap, Error: bad.Error(), Fix: orElse(bad.Fix, fix)}, nil
	case errors.As(err, &registry):
		// The flavor names an extension, and the registry or that extension's record cannot be used. The
		// rows of the extensions say the same below, and the rows between still run.
		return Result{Outcome: Gap, Error: registry.Msg, Fix: orElse(registry.Fix, fix)}, nil
	case err != nil:
		return Result{}, &Fault{Msg: err.Error()}
	}
	// A word of a default that this gadfly does not know is a note: it is left out of the setting's value,
	// and it is a word of a later gadfly or a typing mistake, which `gadfly flavor check` tells the flavor's
	// maintainer.
	notes := slices.Clone(report.Unknown)
	// A default that fails its check on this machine stops the commands that read that setting. It is a gap
	// for the target that reads it, and a note for every other: a machine that only reviews has no gap for
	// the folder of the bot's project.
	for _, refused := range refusedDefaults(env.Settings) {
		invalid := refused.invalid
		own := "gadfly settings set " + invalid.Key + " <value>"
		if invalid.Key == "lensModels" {
			own = "gadfly settings set lensModels.<harness>.<tier> <model>"
		}
		if slices.ContainsFunc(refused.reads, func(key string) bool { return readBy(key, env.Target) }) {
			return Result{Outcome: Gap, Error: invalid.Error(), Fix: own + ", which gives this machine a value of its own, or mend the flavor's defaults.json"}, nil
		}
		notes = append(notes, invalid.Error()+", and `"+own+"` gives this machine a value of its own")
	}
	if report.Behind > 0 {
		behind := "1 override is"
		if report.Behind > 1 {
			behind = strconv.Itoa(report.Behind) + " overrides are"
		}
		notes = append([]string{behind + " behind, and `gadfly flavor check` shows each"}, notes...)
	}
	if len(notes) > 0 {
		return Result{Outcome: Note, Detail: report.Chain.String() + "; " + strings.Join(notes, "; ")}, nil
	}
	return Result{Outcome: OK, Detail: report.Chain.String()}, nil
}

// refusedDefault is a setting to mend, with each setting whose read fails until it is mended.
type refusedDefault struct {
	invalid *settings.Invalid
	reads   []string
}

// refusedDefaults returns each value that the flavor's defaults give and that fails its check on this
// machine, once for each setting to mend: a folder that the machine lacks, and a pair of settings that the
// flavor's value puts in the wrong order. A value of the machine's own goes before the flavor's, and then
// nothing is returned for that key. A value that is not valid without the flavor either is the settings
// row's to report.
//
// Each holds every setting whose read fails. The error of a pair in the wrong order names the setting to
// mend, which can be another than the one that a command reads: a flavor's bot.precheckSeconds stops the
// batch's read of sweep.checkSeconds. So a target is judged by the reads, and not by the name in the error.
func refusedDefaults(env settings.Env) []refusedDefault {
	with, err := settings.Load(env)
	if err != nil {
		return nil
	}
	plain := env
	plain.Flavor = nil
	without, err := settings.Load(plain)
	if err != nil {
		return nil
	}
	var out []refusedDefault
	at := map[string]int{}
	for _, key := range settings.Keys {
		_, err := with.Resolve(key.Path)
		var invalid *settings.Invalid
		if !errors.As(err, &invalid) {
			continue
		}
		if _, plainErr := without.Resolve(key.Path); plainErr != nil {
			continue
		}
		// Each key of a pair in the wrong order gives an error that names the key to mend, and one key
		// can be in more than one pair. One value of the machine's own mends them all, so it is said once.
		i, said := at[invalid.Key]
		if !said {
			i = len(out)
			at[invalid.Key] = i
			out = append(out, refusedDefault{invalid: invalid})
		}
		out[i].reads = append(out[i].reads, key.Path)
	}
	return out
}

// readBy reports whether a target's commands read a setting, by the setting's group. A run of every row
// reads each one. The bot runs the sweep and the daily update, so it reads their settings too.
func readBy(key, target string) bool {
	group, _, _ := strings.Cut(key, ".")
	switch {
	case target == "":
		return true
	case group == "bot" || group == "update":
		return target == Bot
	case group == "sweep" || group == "batch":
		return target == Batch || target == Bot
	case group == "queue" || group == "orgs":
		return target == Queue || target == Batch || target == Bot
	}
	return true
}

// The settings row judges the file and the variables. What a flavor gives is the flavor row's to report, so
// the settings are read here with no flavor: a flavor's folder that this machine lacks is no gap of the
// machine's own settings, and `gadfly settings set` and `unset` could not mend it.
func probeSettings(_ context.Context, env Env) (Result, error) {
	plain := env.Settings
	plain.Flavor = nil
	s, err := settings.Load(plain)
	if err != nil {
		return Result{Outcome: Gap, Error: err.Error(),
			Fix: "mend " + settings.FilePath(env.Settings) + ", or move it away and run `gadfly settings init`"}, nil
	}
	if len(s.Unknown) > 0 {
		return Result{Outcome: Gap,
			Error: "the settings file " + s.Path + " holds a key that this gadfly does not know: " + strings.Join(s.Unknown, ", "),
			Fix:   "gadfly settings unset " + s.Unknown[0]}, nil
	}
	for _, key := range settings.Keys {
		if _, err := s.Resolve(key.Path); err != nil {
			var invalid *settings.Invalid
			if !errors.As(err, &invalid) {
				return Result{}, &Fault{Msg: err.Error()}
			}
			fix := "gadfly settings set " + invalid.Key + " <value>, or gadfly settings unset " + invalid.Key
			if strings.HasPrefix(invalid.From, "the variable ") {
				fix = "give " + invalid.From + " a valid value, or unset it"
			}
			return Result{Outcome: Gap, Error: err.Error(), Fix: fix}, nil
		}
	}
	if !s.Exists {
		return Result{Outcome: OK, Detail: "no file"}, nil
	}
	return Result{Outcome: OK}, nil
}
