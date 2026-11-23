// Package bot manages the Orca bot that runs gadfly's review sweep for its owner: the bot's two automations,
// the Orca project that the reviews nest under, and the steps that each automation follows.
//
// Orca keeps two short strings for each automation, its prompt and its precheck. The prompt is one fixed
// sentence, which tells the bot to run `gadfly bot print <name>` and to follow what that prints. So the steps
// are text inside the binary, and change with an update of gadfly. The schedule, whether an automation is
// on, and where its results go are the owner's, and nothing here changes them.
package bot

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/secondshift-labs/gadfly/internal/orca"
	"github.com/secondshift-labs/gadfly/internal/proc"
	"github.com/secondshift-labs/gadfly/internal/settings"
	"github.com/secondshift-labs/gadfly/internal/update"
)

// The shipped texts. describe.md is what the owner gives the bot as its description. The three others are
// what Print gives.
var (
	//go:embed describe.md
	describeText string
	//go:embed steps_sweep.md
	sweepText string
	//go:embed steps_daily.md
	dailyText string
	//go:embed steps_setup.md
	setupText string
	// The image of gadfly's own bot: the mascot, as a PNG of 512 by 512 pixels.
	//go:embed avatar.png
	imageBytes []byte
)

// ImageName is the file name that the texts suggest for the bot's image.
const ImageName = "gadfly-reviewer.png"

// WriteImage writes the image of gadfly's own bot to a new file, for a person to give their bot in Orca. Orca
// makes a bot only from its own app, and takes the bot's image there too, so gadfly hands over the file and
// sets nothing. A file that is already there is left as it is, and is a refusal.
func WriteImage(path string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, fs.ErrExist) {
		return &Refusal{Msg: path + " is already there, and is left as it is", Fix: "give the name of a file that is not there yet"}
	}
	if err != nil {
		return fmt.Errorf("write the bot's image: %w", err)
	}
	_, werr := f.Write(imageBytes)
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		_ = os.Remove(path)
		return fmt.Errorf("write the bot's image to %s: %w", path, werr)
	}
	return nil
}

// The names of the texts that Print gives. Sweep and Daily also name the two automations.
const (
	Sweep      = "sweep"
	Daily      = "daily"
	SetupSteps = "setup"
)

// Texts lists the names that Print takes.
var Texts = []string{Sweep, Daily, SetupSteps}

// kinds are the two automations, in the order that they are made and shown.
var kinds = []string{Sweep, Daily}

// tools are the programs whose folders the state records for the prechecks.
var tools = []string{"orca", "gh", "git", "loupe"}

// The longest that one call to Orca and one call to git may take.
const (
	orcaLimit = time.Minute
	gitLimit  = time.Minute
)

// Env is what the bot commands read from the process.
type Env struct {
	Run      proc.Runner
	Settings settings.Env
	// Out receives what a command prints.
	Out io.Writer
	// Executable gives the path of the binary that runs. It is os.Executable when it is nil.
	Executable func() (string, error)
	// Version is the version of the binary that runs. Setup and Update say so when it is no release: the
	// automations then name a file that no update of gadfly replaces.
	Version string
}

func (e Env) say(format string, args ...any) {
	if e.Out != nil {
		_, _ = fmt.Fprintf(e.Out, format, args...)
	}
}

// Refusal is a step that a command will not do, with what to do in its place.
type Refusal struct {
	Msg string
	Fix string
}

func (r *Refusal) Error() string { return r.Msg }

// config is what the commands read of the settings, with the path of the binary that runs.
type config struct {
	name, project, projectFolder string
	names, schedules             map[string]string
	precheckSeconds, statusRuns  int
	binary                       string
}

func (e Env) load() (config, error) {
	s, err := settings.Load(e.Settings)
	if err != nil {
		return config{}, err
	}
	c := config{names: map[string]string{}, schedules: map[string]string{}}
	text := func(path string, into *string) {
		if err == nil {
			*into, err = s.Text(path)
		}
	}
	whole := func(path string, into *int) {
		if err == nil {
			*into, err = s.Int(path)
		}
	}
	var sweepName, dailyName, sweepSchedule, dailySchedule string
	text("bot.name", &c.name)
	text("bot.project", &c.project)
	text("bot.projectFolder", &c.projectFolder)
	text("bot.sweepName", &sweepName)
	text("bot.dailyName", &dailyName)
	text("bot.sweepSchedule", &sweepSchedule)
	text("bot.dailySchedule", &dailySchedule)
	whole("bot.precheckSeconds", &c.precheckSeconds)
	whole("bot.statusRuns", &c.statusRuns)
	if err != nil {
		return config{}, err
	}
	c.projectFolder = settings.ExpandHome(c.projectFolder, e.Settings.Home)
	c.names[Sweep], c.names[Daily] = sweepName, dailyName
	c.schedules[Sweep], c.schedules[Daily] = sweepSchedule, dailySchedule
	executable := e.Executable
	if executable == nil {
		executable = os.Executable
	}
	if c.binary, err = executable(); err != nil {
		return config{}, fmt.Errorf("find the path of the gadfly that runs: %w", err)
	}
	return c, nil
}

// plain matches a path that a shell reads as one word with no quoting.
var plain = regexp.MustCompile(`^[A-Za-z0-9_@%+=:,./-]+$`)

// shellWord writes a path as one word of a command line. Orca runs a precheck as a command line, and a bot
// types the command of a prompt into a shell.
func shellWord(path string) string {
	if plain.MatchString(path) {
		return path
	}
	return "'" + strings.ReplaceAll(path, "'", `'\''`) + "'"
}

// wanted is what this binary writes into an automation: its prompt, which is one fixed sentence, and the
// command of its precheck. Both hold the binary's full path, because the PATH of an automation is Orca's.
func (c config) wanted(kind string) (prompt, precheck string) {
	gadfly := shellWord(c.binary)
	check := "sweep --check"
	if kind == Daily {
		check = "update --check"
	}
	return "Run `" + gadfly + " bot print " + kind + "` and follow what it prints.", gadfly + " " + check
}

// fill puts the settings' values and the binary's path into a shipped text.
func (c config) fill(text string) string {
	_, sweepCheck := c.wanted(Sweep)
	_, dailyCheck := c.wanted(Daily)
	return strings.NewReplacer(
		"{{gadfly}}", shellWord(c.binary),
		"{{botName}}", c.name,
		"{{project}}", c.project,
		"{{sweepName}}", c.names[Sweep],
		"{{dailyName}}", c.names[Daily],
		"{{sweepSchedule}}", c.schedules[Sweep],
		"{{dailySchedule}}", c.schedules[Daily],
		"{{sweepCheck}}", sweepCheck,
		"{{dailyCheck}}", dailyCheck,
		"{{describe}}", strings.TrimSpace(describeText),
		"{{image}}", ImageName,
	).Replace(text)
}

// Print returns one of the shipped texts, with the settings' values and the binary's full path in place. It
// writes nothing and asks Orca nothing.
func Print(env Env, name string) (string, error) {
	texts := map[string]string{Sweep: sweepText, Daily: dailyText, SetupSteps: setupText}
	text, known := texts[name]
	if !known {
		return "", &Refusal{Msg: "there is no text named " + strconv.Quote(name), Fix: "the texts are " + strings.Join(Texts, ", ")}
	}
	c, err := env.load()
	if err != nil {
		return "", err
	}
	return c.fill(text), nil
}

// found is what Orca holds of the bot: the bot itself, its two automations by their kind, and its other
// automations, which gadfly leaves alone.
type found struct {
	bot    *orca.Bot
	autos  map[string]orca.Automation
	others []orca.Automation
}

// find asks Orca for the bot and its automations. A bot that is not there gives a found with no bot.
//
// An automation is the bot's sweep or its daily update when it has the name that the settings give that
// kind. Where no automation has that name, the one with the id that the state records for the kind is it:
// an automation that its owner renamed in Orca is still gadfly's, and a second one beside it would run the
// sweep twice.
func (e Env) find(ctx context.Context, client orca.Client, c config, st State) (found, error) {
	out := found{autos: map[string]orca.Automation{}}
	bots, err := client.Bots(ctx, orcaLimit)
	if err != nil {
		return out, err
	}
	var same []orca.Bot
	for _, b := range bots {
		if b.Name == c.name {
			same = append(same, b)
		}
	}
	switch len(same) {
	case 0:
		return out, nil
	case 1:
		out.bot = &same[0]
	default:
		return out, &Refusal{Msg: "Orca has " + strconv.Itoa(len(same)) + " bots named " + strconv.Quote(c.name),
			Fix: "rename all but one of them in Orca, or set bot.name to a name that one bot has"}
	}
	autos, err := client.Automations(ctx, orcaLimit)
	if err != nil {
		return out, err
	}
	var own []orca.Automation
	for _, a := range autos {
		if a.BotID == out.bot.ID {
			own = append(own, a)
		}
	}
	taken := map[string]bool{}
	for _, a := range own {
		for _, kind := range kinds {
			// Of two automations with one name, the first is gadfly's, and the second is named with the
			// others.
			if _, has := out.autos[kind]; a.Name == c.names[kind] && !has && !taken[a.ID] {
				out.autos[kind], taken[a.ID] = a, true
			}
		}
	}
	for _, kind := range kinds {
		if _, has := out.autos[kind]; has || st.Automations[kind] == "" {
			continue
		}
		for _, a := range own {
			// An automation under another name is gadfly's only while its prompt is still gadfly's
			// sentence. With a prompt of its owner's own it was taken back, and gadfly leaves it alone.
			if a.ID == st.Automations[kind] && !taken[a.ID] && ours(kind, a.Prompt) {
				out.autos[kind], taken[a.ID] = a, true
			}
		}
	}
	for _, a := range own {
		if !taken[a.ID] {
			out.others = append(out.others, a)
		}
	}
	return out, nil
}

// ours reports whether a prompt is the one sentence that a gadfly writes for a kind of automation, with the
// path of whichever binary wrote it.
func ours(kind, prompt string) bool {
	rest, found := strings.CutPrefix(strings.TrimSpace(prompt), "Run `")
	if !found {
		return false
	}
	path, found := strings.CutSuffix(rest, " bot print "+kind+"` and follow what it prints.")
	return found && path != "" && !strings.Contains(path, "\n")
}

// drift says which values of an automation differ from the ones that this binary writes: its prompt, the
// command of its precheck, and the time that Orca gives that precheck.
type drift struct{ prompt, precheck, limit bool }

func (d drift) any() bool { return d.prompt || d.precheck || d.limit }

// sentence says what differs and what rewrites it: "its prompt differs; `gadfly bot update` rewrites it".
func (d drift) sentence() string {
	var parts []string
	if d.prompt {
		parts = append(parts, "its prompt")
	}
	if d.precheck {
		parts = append(parts, "its precheck")
	}
	if d.limit && !d.precheck {
		// A precheck that differs is rewritten with its time limit, so the limit needs no word of its own.
		parts = append(parts, "its precheck's time limit")
	}
	if len(parts) == 1 {
		return parts[0] + " differs; `gadfly bot update` rewrites it"
	}
	return strings.Join(parts, " and ") + " differ; `gadfly bot update` rewrites them"
}

// driftOf compares an automation with what this binary writes. The time limit counts too: the settings
// allow a precheck more time only when Orca gives it more, so a limit that stayed behind would have Orca
// stop a precheck that the settings let run.
func (c config) driftOf(kind string, a orca.Automation) drift {
	wantPrompt, wantPrecheck := c.wanted(kind)
	return drift{prompt: a.Prompt != wantPrompt, precheck: a.Precheck != wantPrecheck, limit: a.PrecheckSeconds != c.precheckSeconds}
}

// unreachable words the failure of a call to an Orca that cannot be asked about a bot: one that is not
// there, and one from before bots.
func unreachable(err error) error {
	switch {
	case orca.IsMissing(err):
		return &Refusal{Msg: "Orca does not answer: " + err.Error(), Fix: "start Orca, and run `gadfly doctor --for bot`"}
	case orca.IsUnknown(err):
		return &Refusal{Msg: "this Orca lacks a command that the bot needs: " + err.Error(), Fix: "update Orca, and run `gadfly doctor --for bot`"}
	}
	return err
}

// ownBuild is the line that Setup and Update print after they wrote this binary's path into an automation,
// when the binary is no release. `gadfly update` replaces a release and refuses any other build, so nothing
// would bring such an automation back to a release by itself.
func (e Env) ownBuild(c config) {
	if update.IsRelease(e.Version) {
		return
	}
	e.say("This gadfly is no release (%s), and the automations now run it at %s. `gadfly update` does not replace such a build: run `gadfly bot update` with a released gadfly to point them at that one.\n", shown(e.Version), c.binary)
}

// Setup makes what the bot needs and that is not there yet: the Orca project that the reviews nest under,
// and the bot's two automations, both turned off. It can run again: what it finds, it leaves as it is. It
// cannot make the bot, because Orca makes one only from its own app. With no bot it prints how to make one,
// and refuses.
func Setup(ctx context.Context, env Env) error {
	c, err := env.load()
	if err != nil {
		return err
	}
	client := orca.Client{Run: env.Run}
	st, _, err := ReadState(env.Settings)
	if err != nil {
		return err
	}
	have, err := env.find(ctx, client, c, st)
	if err != nil {
		return unreachable(err)
	}
	if have.bot == nil {
		env.say("%s\n", strings.TrimRight(c.fill(setupText), "\n"))
		return &Refusal{Msg: "Orca has no bot named " + strconv.Quote(c.name), Fix: "make it as the steps above say, and run `gadfly bot setup` again"}
	}
	env.say("bot: %s\n", have.bot.Name)

	repo, made, err := env.project(ctx, client, c)
	if err != nil {
		return err
	}
	how := "found"
	if made {
		how = "created"
	}
	env.say("project: %s at %s (%s)\n", c.project, repo.Path, how)

	st.Bot = have.bot.Name
	created := 0
	for _, kind := range kinds {
		name := c.names[kind]
		if a, there := have.autos[kind]; there {
			st.Automations[kind] = a.ID
			note := "found"
			if a.Name != name {
				note = "found by its id; the setting bot." + kind + "Name says " + strconv.Quote(name)
			}
			if d := c.driftOf(kind, a); d.any() {
				note += "; " + d.sentence()
			}
			env.say("automation: %s (%s)\n", a.Name, note)
			continue
		}
		prompt, precheck := c.wanted(kind)
		a, err := client.CreateAutomation(ctx, orcaLimit, orca.NewAutomation{
			Bot: have.bot.Name, Name: name, Prompt: prompt, Schedule: c.schedules[kind],
			Precheck: precheck, PrecheckSeconds: c.precheckSeconds,
		})
		if err != nil {
			return err
		}
		st.Automations[kind] = a.ID
		created++
		env.say("automation: %s (created, turned off, on the schedule %s)\n", name, c.schedules[kind])
	}
	env.recordTools(&st)
	if err := WriteState(env.Settings, st); err != nil {
		return err
	}
	if created > 0 {
		env.say("Read each new automation in Orca, and turn it on there.\n")
		env.ownBuild(c)
	}
	return nil
}

// project finds the Orca project that the reviews nest under, by its name, or makes it: a folder of that
// name in the folder of the setting bot.projectFolder, as a git repository with one empty commit, which is
// then added to Orca.
func (e Env) project(ctx context.Context, client orca.Client, c config) (repo orca.Repo, made bool, err error) {
	repos, err := client.Repos(ctx, orcaLimit)
	if err != nil {
		return orca.Repo{}, false, unreachable(err)
	}
	var same []orca.Repo
	for _, r := range repos {
		if r.DisplayName == c.project {
			same = append(same, r)
		}
	}
	switch {
	case len(same) == 1:
		return same[0], false, nil
	case len(same) > 1:
		paths := make([]string, len(same))
		for i, r := range same {
			paths[i] = r.Path
		}
		return orca.Repo{}, false, &Refusal{
			Msg: "Orca has " + strconv.Itoa(len(same)) + " projects named " + strconv.Quote(c.project) + ": " + strings.Join(paths, ", "),
			Fix: "remove all but one of them from Orca, or set bot.project to a name that one project has",
		}
	}

	folder := filepath.Join(c.projectFolder, c.project)
	entries, err := os.ReadDir(folder)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return orca.Repo{}, false, fmt.Errorf("read %s: %w", folder, err)
	}
	// The folder has to be a repository of its own. One that only lies inside a repository, such as a home
	// folder that is one, is none: Orca would add the repository around it.
	isRepo := err == nil && e.ownRepo(ctx, folder)
	// A folder that holds something and is no git repository is somebody's own.
	if len(entries) > 0 && !isRepo {
		return orca.Repo{}, false, &Refusal{
			Msg: folder + " exists, holds files and is not a git repository",
			Fix: "move it away, or set bot.projectFolder to another folder",
		}
	}
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return orca.Repo{}, false, fmt.Errorf("make %s: %w", folder, err)
	}
	if !isRepo {
		if err := e.git(ctx, folder, "init", "-q", "-b", "main"); err != nil {
			return orca.Repo{}, false, err
		}
	}
	// Orca makes a worktree from a commit, so the project needs one.
	if e.git(ctx, folder, "rev-parse", "--verify", "-q", "HEAD") != nil {
		if err := e.git(ctx, folder, "-c", "commit.gpgsign=false", "commit", "-q", "--allow-empty", "-m", "Initial commit"); err != nil {
			return orca.Repo{}, false, err
		}
	}
	repo, err = client.AddRepo(ctx, orcaLimit, folder)
	if err != nil {
		return orca.Repo{}, false, err
	}
	if repo.Path == "" {
		repo.Path = folder
	}
	// Orca gives back the project that it already tracks at a folder, under the name that it has there. The
	// bot's steps look the project up by the name of the setting, so another name is a project that no
	// sweep finds.
	if repo.DisplayName != "" && repo.DisplayName != c.project {
		return orca.Repo{}, false, &Refusal{
			Msg: "Orca tracks " + folder + " as the project " + strconv.Quote(repo.DisplayName) + ", and the setting bot.project names " + strconv.Quote(c.project),
			Fix: "rename the project in Orca, or run `gadfly settings set bot.project " + shellWord(repo.DisplayName) + "`",
		}
	}
	return repo, true, nil
}

// ownRepo reports whether a folder is the top folder of a git repository.
func (e Env) ownRepo(ctx context.Context, folder string) bool {
	top, err := e.gitOut(ctx, folder, "rev-parse", "--show-toplevel")
	if err != nil || top == "" {
		return false
	}
	return samePath(top, folder)
}

// samePath reports whether two paths name one folder, through any links.
func samePath(a, b string) bool {
	if real, err := filepath.EvalSymlinks(a); err == nil {
		a = real
	}
	if real, err := filepath.EvalSymlinks(b); err == nil {
		b = real
	}
	return filepath.Clean(a) == filepath.Clean(b)
}

// git runs one git command in a folder, and returns git's own words when it fails.
func (e Env) git(ctx context.Context, folder string, args ...string) error {
	_, err := e.gitOut(ctx, folder, args...)
	return err
}

// gitOut is git, with what the command printed.
func (e Env) gitOut(ctx context.Context, folder string, args ...string) (string, error) {
	res, err := e.Run.Capture(ctx, proc.Cmd{Name: "git", Args: append([]string{"-C", folder}, args...), Limit: gitLimit})
	if err != nil {
		return "", fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	if res.Status != 0 {
		detail := strings.TrimSpace(string(res.Stderr))
		if detail == "" {
			detail = "exit status " + strconv.Itoa(res.Status)
		}
		return "", fmt.Errorf("git %s failed in %s: %s", strings.Join(args, " "), folder, detail)
	}
	return strings.TrimSpace(string(res.Stdout)), nil
}

// recordTools records the folder of each program that is on PATH. A program that is not found keeps the
// folder that an earlier run recorded.
func (e Env) recordTools(st *State) {
	for _, tool := range tools {
		if path, err := e.Run.LookPath(tool); err == nil {
			st.Tools[tool] = filepath.Dir(path)
		}
	}
}

// Stale reports whether an automation's prompt, its precheck or the precheck's time limit differs from what
// this binary writes. With no Orca, an Orca from before bots, no bot of the settings' name or no
// automation, nothing is stale.
func Stale(ctx context.Context, env Env) (bool, error) {
	c, err := env.load()
	if err != nil {
		return false, err
	}
	st, _, err := ReadState(env.Settings)
	if err != nil {
		return false, err
	}
	have, err := env.find(ctx, orca.Client{Run: env.Run}, c, st)
	if err != nil {
		if orca.IsMissing(err) || orca.IsUnknown(err) {
			return false, nil
		}
		return false, err
	}
	for kind, a := range have.autos {
		if c.driftOf(kind, a).any() {
			return true, nil
		}
	}
	return false, nil
}

// Outcome is what Update did.
type Outcome struct {
	// Edited is how many automations it rewrote.
	Edited int
	// Nothing says, in one line, why no automation was looked at: Orca does not answer, the bot is not
	// there, or the bot has neither automation. It has no text when at least one was compared.
	Nothing string
}

// Update brings the prompt, the precheck and the precheck's time limit of each automation to what this
// binary writes, and says what it did. It prints the old value of each one that it replaces. An old prompt
// of several lines is one that its owner wrote, and Orca holds the only copy: Update writes it whole into a
// file of the state folder before it asks Orca for the edit, and names that file. It passes Orca the
// precheck's time limit with every edit, because an edit resets that limit, and nothing else. With no Orca,
// an Orca from before bots, no bot of the settings' name or no automation, it does nothing, reports no
// failure, and says in its outcome why nothing was looked at.
func Update(ctx context.Context, env Env) (Outcome, error) {
	c, err := env.load()
	if err != nil {
		return Outcome{}, err
	}
	client := orca.Client{Run: env.Run}
	st, _, err := ReadState(env.Settings)
	if err != nil {
		return Outcome{}, err
	}
	have, err := env.find(ctx, client, c, st)
	switch {
	case orca.IsMissing(err):
		return Outcome{Nothing: "Orca does not answer (" + err.Error() + ")"}, nil
	case orca.IsUnknown(err):
		return Outcome{Nothing: "this Orca has no bots (" + err.Error() + ")"}, nil
	case err != nil:
		return Outcome{}, err
	case have.bot == nil:
		return Outcome{Nothing: "Orca has no bot named " + strconv.Quote(c.name) + ", which is the name of the setting bot.name"}, nil
	case len(have.autos) == 0:
		return Outcome{Nothing: "the bot " + strconv.Quote(c.name) + " has no automation named " + strconv.Quote(c.names[Sweep]) + " or " + strconv.Quote(c.names[Daily]) +
			", which are the names of the settings bot.sweepName and bot.dailyName; `gadfly bot setup` makes them"}, nil
	}
	st.Bot = have.bot.Name
	out := Outcome{}
	for _, kind := range kinds {
		a, there := have.autos[kind]
		if !there {
			continue
		}
		st.Automations[kind] = a.ID
		d := c.driftOf(kind, a)
		if !d.any() {
			continue
		}
		was, kept := "", ""
		if d.prompt {
			if was, kept, err = env.oldPrompt(kind, a.Prompt); err != nil {
				return out, err
			}
		}
		prompt, precheck := c.wanted(kind)
		if err := client.EditAutomation(ctx, orcaLimit, a.ID, prompt, precheck, c.precheckSeconds); err != nil {
			// Orca still holds the prompt, so the copy says nothing that Orca does not, and a copy for
			// each run that fails would pile up with no line that names it.
			if kept != "" {
				_ = os.Remove(kept)
			}
			return out, err
		}
		out.Edited++
		env.say("updated the automation %s\n", a.Name)
		if d.prompt {
			env.say("  its prompt was: %s\n", was)
		}
		if d.precheck {
			env.say("  its precheck was: %s\n", shown(a.Precheck))
		}
		if d.limit && a.Precheck != "" {
			env.say("  its precheck's time limit was: %ds, and is now %ds\n", a.PrecheckSeconds, c.precheckSeconds)
		}
	}
	env.recordTools(&st)
	if out.Edited > 0 {
		env.ownBuild(c)
	}
	return out, WriteState(env.Settings, st)
}

// replacedDir is the folder of the state folder that keeps each prompt of several lines that Update replaced.
const replacedDir = "bot-replaced"

// oldPrompt returns the words that name an automation's old prompt in Update's report. A prompt of one line
// is written out. One of several lines is its owner's own text: it is written whole into a new file of the
// state folder, and the words give its first line, how many lines follow, and the file. The file is written
// before Orca is asked to replace the prompt, so that a file that cannot be written loses nothing. kept is
// that file, or no text where none was written.
func (e Env) oldPrompt(kind, prompt string) (words, kept string, err error) {
	text := strings.TrimSpace(prompt)
	first, rest, more := strings.Cut(text, "\n")
	if !more {
		return shown(first), "", nil
	}
	dir := filepath.Join(settings.StateDir(e.Settings), replacedDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", "", fmt.Errorf("keep the old prompt of the %s automation: %w", kind, err)
	}
	file, err := os.CreateTemp(dir, kind+"-prompt-*.md")
	if err != nil {
		return "", "", fmt.Errorf("keep the old prompt of the %s automation: %w", kind, err)
	}
	_, err = file.WriteString(text + "\n")
	if cerr := file.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(file.Name())
		return "", "", fmt.Errorf("keep the old prompt of the %s automation in %s: %w", kind, file.Name(), err)
	}
	return first + " (and " + strconv.Itoa(strings.Count(rest, "\n")+1) + " more lines; the whole prompt is in " + file.Name() + ")", file.Name(), nil
}

// shown writes a text, or the word none for no text.
func shown(text string) string {
	if text == "" {
		return "none"
	}
	return text
}

// Status prints the bot and each of its automations: its schedule, whether it is on, whether its prompt and
// its precheck are the ones that this binary writes, and how many of its last runs the precheck skipped. It
// names a program that is no longer in the folder that the state records, and any other automation of the
// bot. It only reads.
func Status(ctx context.Context, env Env) error {
	c, err := env.load()
	if err != nil {
		return err
	}
	client := orca.Client{Run: env.Run}
	st, _, err := ReadState(env.Settings)
	if err != nil {
		return err
	}
	have, err := env.find(ctx, client, c, st)
	if err != nil {
		return unreachable(err)
	}
	if have.bot == nil {
		return &Refusal{Msg: "Orca has no bot named " + strconv.Quote(c.name), Fix: "`gadfly bot print setup` says how to make it"}
	}
	paused := ""
	if have.bot.Paused {
		paused = " (paused)"
	}
	env.say("bot: %s%s\n", have.bot.Name, paused)
	for _, kind := range kinds {
		a, there := have.autos[kind]
		if !there {
			env.say("automation: %s is not there; `gadfly bot setup` makes it\n", c.names[kind])
			continue
		}
		state := "off"
		if a.Enabled {
			state = "on"
		}
		written := "its prompt and its precheck are current"
		if d := c.driftOf(kind, a); d.any() {
			written = d.sentence()
		}
		env.say("automation: %s — %s, on the schedule %s; %s\n", a.Name, state, shown(a.Schedule), written)
		if a.Name != c.names[kind] {
			env.say("  found by its id: the setting bot.%sName says %s\n", kind, strconv.Quote(c.names[kind]))
		}
		runs, err := client.Runs(ctx, orcaLimit, a.ID, c.statusRuns)
		if err != nil {
			return err
		}
		skipped := 0
		for _, r := range runs {
			if r.Status == orca.SkippedPrecheck {
				skipped++
			}
		}
		env.say("  its precheck skipped %d of its last %d runs\n", skipped, len(runs))
	}
	for _, a := range have.others {
		env.say("another automation of the bot: %s (gadfly leaves it alone)\n", a.Name)
	}
	for _, tool := range tools {
		folder, recorded := st.Tools[tool]
		if !recorded {
			continue
		}
		if info, err := os.Stat(filepath.Join(folder, tool)); err != nil || info.IsDir() {
			env.say("%s is no longer in %s, where a precheck looks for it; `gadfly bot update` records where it is now\n", tool, folder)
		}
	}
	return nil
}

// PrecheckPath returns the folders that a precheck adds after the folders of its own PATH. Orca gives a
// precheck a short PATH, which a trial showed to hold gh and git and not orca. The folders are those of the
// setting bot.precheckPath, with a leading ~ as the home folder, or else the ones that the state records. A
// missing state gives none.
func PrecheckPath(env settings.Env) []string {
	if s, err := settings.Load(env); err == nil {
		if folders, has, err := s.List("bot.precheckPath"); err == nil && has && len(folders) > 0 {
			// PATH takes no ~: a program is looked for in the folder as it is written.
			expanded := make([]string, len(folders))
			for i, folder := range folders {
				expanded[i] = settings.ExpandHome(folder, env.Home)
			}
			return expanded
		}
	}
	st, found, err := ReadState(env)
	if err != nil || !found {
		return nil
	}
	var folders []string
	for _, tool := range tools {
		if folder := st.Tools[tool]; folder != "" && !slices.Contains(folders, folder) {
			folders = append(folders, folder)
		}
	}
	return folders
}
