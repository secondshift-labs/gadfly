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
)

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
func (e Env) find(ctx context.Context, client orca.Client, c config) (found, error) {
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
	for _, a := range autos {
		if a.BotID != out.bot.ID {
			continue
		}
		kind := ""
		for _, k := range kinds {
			if a.Name == c.names[k] {
				kind = k
			}
		}
		// Of two automations with one name, the first is gadfly's, and the second is named with the others.
		if _, taken := out.autos[kind]; kind == "" || taken {
			out.others = append(out.others, a)
			continue
		}
		out.autos[kind] = a
	}
	return out, nil
}

// current reports whether an automation's two strings are the ones that this binary writes.
func (c config) current(kind string, a orca.Automation) (prompt, precheck bool) {
	wantPrompt, wantPrecheck := c.wanted(kind)
	return a.Prompt == wantPrompt, a.Precheck == wantPrecheck
}

// unreachable words the failure of a call to an Orca that is not there to ask.
func unreachable(err error) error {
	if orca.IsMissing(err) {
		return &Refusal{Msg: "Orca does not answer: " + err.Error(), Fix: "start Orca, and run `gadfly doctor --for bot`"}
	}
	return err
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
	have, err := env.find(ctx, client, c)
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

	st, _, err := ReadState(env.Settings)
	if err != nil {
		return err
	}
	st.Bot = have.bot.Name
	created := 0
	for _, kind := range kinds {
		name := c.names[kind]
		if a, there := have.autos[kind]; there {
			st.Automations[kind] = a.ID
			note := "found"
			if prompt, precheck := c.current(kind, a); !prompt || !precheck {
				note = "found; `gadfly bot update` brings its prompt and its precheck up to date"
			}
			env.say("automation: %s (%s)\n", name, note)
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
	isRepo := err == nil && e.git(ctx, folder, "rev-parse", "--git-dir") == nil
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
	return repo, true, nil
}

// git runs one git command in a folder, and returns git's own words when it fails.
func (e Env) git(ctx context.Context, folder string, args ...string) error {
	res, err := e.Run.Capture(ctx, proc.Cmd{Name: "git", Args: append([]string{"-C", folder}, args...), Limit: gitLimit})
	if err != nil {
		return fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	if res.Status != 0 {
		detail := strings.TrimSpace(string(res.Stderr))
		if detail == "" {
			detail = "exit status " + strconv.Itoa(res.Status)
		}
		return fmt.Errorf("git %s failed in %s: %s", strings.Join(args, " "), folder, detail)
	}
	return nil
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

// Stale reports whether an automation's prompt or precheck differs from what this binary writes. With no
// Orca, no bot of the settings' name or no automation, nothing is stale.
func Stale(ctx context.Context, env Env) (bool, error) {
	c, err := env.load()
	if err != nil {
		return false, err
	}
	have, err := env.find(ctx, orca.Client{Run: env.Run}, c)
	if err != nil {
		if orca.IsMissing(err) {
			return false, nil
		}
		return false, err
	}
	for kind, a := range have.autos {
		if prompt, precheck := c.current(kind, a); !prompt || !precheck {
			return true, nil
		}
	}
	return false, nil
}

// Update brings the prompt and the precheck of each automation to what this binary writes, and returns how
// many it edited. It prints the old value of each string that it replaces. It passes Orca the precheck's
// time limit with them, because an edit resets that limit, and nothing else. With no Orca, no bot of the
// settings' name or no automation, it does nothing and reports no failure.
func Update(ctx context.Context, env Env) (edited int, err error) {
	c, err := env.load()
	if err != nil {
		return 0, err
	}
	client := orca.Client{Run: env.Run}
	have, err := env.find(ctx, client, c)
	if err != nil {
		if orca.IsMissing(err) {
			return 0, nil
		}
		return 0, err
	}
	if have.bot == nil || len(have.autos) == 0 {
		return 0, nil
	}
	st, _, err := ReadState(env.Settings)
	if err != nil {
		return 0, err
	}
	st.Bot = have.bot.Name
	for _, kind := range kinds {
		a, there := have.autos[kind]
		if !there {
			continue
		}
		st.Automations[kind] = a.ID
		promptOK, precheckOK := c.current(kind, a)
		if promptOK && precheckOK {
			continue
		}
		prompt, precheck := c.wanted(kind)
		if err := client.EditAutomation(ctx, orcaLimit, a.ID, prompt, precheck, c.precheckSeconds); err != nil {
			return edited, err
		}
		edited++
		env.say("updated the automation %s\n", a.Name)
		if !promptOK {
			env.say("  its prompt was: %s\n", oneLine(a.Prompt))
		}
		if !precheckOK {
			env.say("  its precheck was: %s\n", shown(a.Precheck))
		}
	}
	env.recordTools(&st)
	return edited, WriteState(env.Settings, st)
}

// oneLine writes a text of several lines as its first line and how many follow, so that the old prompt of
// an automation, which can be a page long, takes one line of the report.
func oneLine(text string) string {
	first, rest, more := strings.Cut(strings.TrimSpace(text), "\n")
	if !more {
		return shown(first)
	}
	return first + " (and " + strconv.Itoa(strings.Count(rest, "\n")+1) + " more lines)"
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
	have, err := env.find(ctx, client, c)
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
		promptOK, precheckOK := c.current(kind, a)
		written := "its prompt and its precheck are current"
		switch {
		case !promptOK && !precheckOK:
			written = "its prompt and its precheck differ; `gadfly bot update` rewrites them"
		case !promptOK:
			written = "its prompt differs; `gadfly bot update` rewrites it"
		case !precheckOK:
			written = "its precheck differs; `gadfly bot update` rewrites it"
		}
		env.say("automation: %s — %s, on the schedule %s; %s\n", a.Name, state, shown(a.Schedule), written)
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
	st, _, err := ReadState(env.Settings)
	if err != nil {
		return err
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
// setting bot.precheckPath, or else the ones that the state records. A missing state gives none.
func PrecheckPath(env settings.Env) []string {
	if s, err := settings.Load(env); err == nil {
		if folders, has, err := s.List("bot.precheckPath"); err == nil && has && len(folders) > 0 {
			return folders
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
