package bot

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/secondshift-labs/gadfly/internal/proc"
	"github.com/secondshift-labs/gadfly/internal/settings"
	"github.com/secondshift-labs/gadfly/internal/testutil/standin"
)

// The bot commands against a stand-in Orca. No test asks the real one, which holds the owner's own bot.

const binary = "/opt/gadfly/bin/gadfly"

// The two strings of each automation, as a gadfly at the path above writes them.
const (
	sweepPrompt = "Run `/opt/gadfly/bin/gadfly bot print sweep` and follow what it prints."
	dailyPrompt = "Run `/opt/gadfly/bin/gadfly bot print daily` and follow what it prints."
	sweepCheck  = "/opt/gadfly/bin/gadfly sweep --check"
	dailyCheck  = "/opt/gadfly/bin/gadfly update --check"
)

// machine is a home folder with no settings file, a stand-in folder that is first on PATH, and the output of
// the command under test.
type machine struct {
	t    *testing.T
	env  Env
	d    *standin.Dir
	out  *bytes.Buffer
	home string
}

func newMachine(t *testing.T) *machine {
	t.Helper()
	// No setting of the person who runs the test may reach the git that the setup starts, and the one commit
	// that it makes needs a name.
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_SYSTEM", "/dev/null")
	for _, name := range []string{"GIT_AUTHOR_NAME", "GIT_COMMITTER_NAME"} {
		t.Setenv(name, "Octo")
	}
	for _, name := range []string{"GIT_AUTHOR_EMAIL", "GIT_COMMITTER_EMAIL"} {
		t.Setenv(name, "octo@example.invalid")
	}
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m := &machine{t: t, d: standin.New(t), out: &bytes.Buffer{}, home: home}
	m.env = Env{
		Run:        proc.OS{},
		Settings:   settings.Env{Home: home, Lookup: func(string) (string, bool) { return "", false }},
		Out:        m.out,
		Executable: func() (string, error) { return binary, nil },
	}
	return m
}

// ok is an answer of Orca with a result.
func ok(result string) string { return `{"ok":true,"result":` + result + `}` + "\n" }

// The parts of Orca's answers.
const (
	theBot   = `{"id":"bot-1","name":"Gadfly Reviewer","paused":false}`
	otherBot = `{"id":"bot-2","name":"Somebody Else","paused":false}`
)

func automation(id, name, botID, prompt, precheck string, enabled bool) string {
	check := "null"
	if precheck != "" {
		check = `{"command":` + quote(precheck) + `,"timeoutSeconds":60}`
	}
	on := "false"
	if enabled {
		on = "true"
	}
	return `{"id":` + quote(id) + `,"name":` + quote(name) + `,"prompt":` + quote(prompt) + `,"precheck":` + check +
		`,"bot":{"botId":` + quote(botID) + `},"rrule":"0 9-17 * * 1-5","enabled":` + on + `}`
}

func quote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`).Replace(s) + `"`
}

// orca gives the stand-in Orca its answers: the bots, the projects, the automations, and an answer to each
// call that changes something.
func (m *machine) orca(bots, repos, automations string) {
	m.t.Helper()
	m.d.Add("orca",
		standin.Answer{When: []string{"bot", "list"}, Stdout: ok(`{"bots":[` + bots + `]}`)},
		standin.Answer{When: []string{"repo", "list"}, Stdout: ok(`{"repos":[` + repos + `]}`)},
		standin.Answer{When: []string{"repo", "add"}, Stdout: ok(`{"repo":{"id":"repo-9","displayName":"code-reviews","path":""}}`)},
		standin.Answer{When: []string{"automations", "list"}, Stdout: ok(`{"automations":[` + automations + `]}`)},
		standin.Answer{When: []string{"automations", "create", "--bot", "Gadfly Reviewer", "--name", "gadfly review sweep"}, Stdout: ok(`{"automation":{"id":"auto-sweep","name":"gadfly review sweep"}}`)},
		standin.Answer{When: []string{"automations", "create", "--bot", "Gadfly Reviewer", "--name", "gadfly daily update"}, Stdout: ok(`{"automation":{"id":"auto-daily","name":"gadfly daily update"}}`)},
		standin.Answer{When: []string{"automations", "edit"}, Stdout: ok(`{}`)},
	)
}

// calls returns each call that the stand-in Orca got, as one line, without the --json at its end.
func (m *machine) calls() []string {
	var lines []string
	for _, call := range m.d.Calls("orca") {
		lines = append(lines, strings.TrimSuffix(strings.Join(call, " "), " --json"))
	}
	return lines
}

func (m *machine) state() State {
	m.t.Helper()
	st, _, err := ReadState(m.env.Settings)
	if err != nil {
		m.t.Fatal(err)
	}
	return st
}

func refusalOf(t *testing.T, err error) *Refusal {
	t.Helper()
	var refusal *Refusal
	if !errors.As(err, &refusal) {
		t.Fatalf("err = %v, want a refusal", err)
	}
	return refusal
}

func TestSetupWithNoBotPrintsHowToMakeOneAndRefuses(t *testing.T) {
	m := newMachine(t)
	m.orca(otherBot, "", "")
	refusal := refusalOf(t, Setup(context.Background(), m.env))
	if refusal.Msg != `Orca has no bot named "Gadfly Reviewer"` || !strings.Contains(refusal.Fix, "gadfly bot setup") {
		t.Errorf("the refusal = %+v", refusal)
	}
	text := m.out.String()
	for _, want := range []string{"   Gadfly Reviewer\n", "I review nothing myself", "Run `" + binary + " bot setup`", "`" + sweepCheck + "`", "`" + dailyCheck + "`", "0 9-17 * * 1-5", "30 8 * * 1-5"} {
		if !strings.Contains(text, want) {
			t.Errorf("the steps lack %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "{{") {
		t.Errorf("a value was not filled in:\n%s", text)
	}
	// Nothing was made, and no state was written.
	if calls := m.calls(); !reflect.DeepEqual(calls, []string{"bot list"}) {
		t.Errorf("the calls to orca = %q", calls)
	}
	if _, found, _ := ReadState(m.env.Settings); found {
		t.Error("a state file was written")
	}
}

func TestSetupMakesTheProjectAndBothAutomationsTurnedOff(t *testing.T) {
	m := newMachine(t)
	m.orca(theBot+","+otherBot, `{"id":"repo-1","displayName":"widget","path":"/code/widget"}`, automation("auto-x", "gadfly review sweep", "bot-2", "another bot's", "", true))
	if err := Setup(context.Background(), m.env); err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(m.home, "orca", "projects", "code-reviews")
	want := "bot: Gadfly Reviewer\n" +
		"project: code-reviews at " + folder + " (created)\n" +
		"automation: gadfly review sweep (created, turned off, on the schedule 0 9-17 * * 1-5)\n" +
		"automation: gadfly daily update (created, turned off, on the schedule 30 8 * * 1-5)\n" +
		"Read each new automation in Orca, and turn it on there.\n"
	if got := m.out.String(); got != want {
		t.Errorf("stdout =\n%s\nwant\n%s", got, want)
	}
	// The calls, in their order. Each automation is made for the bot by its name, turned off, with the fixed
	// sentence as its prompt, the binary's full path in its precheck, and the time limit of the settings. An
	// automation of another bot with the same name is not this bot's.
	wantCalls := []string{
		"bot list",
		"automations list",
		"repo list",
		"repo add --path " + folder,
		"automations create --bot Gadfly Reviewer --name gadfly review sweep --prompt " + sweepPrompt + " --trigger 0 9-17 * * 1-5 --precheck " + sweepCheck + " --precheck-timeout 60 --disabled",
		"automations create --bot Gadfly Reviewer --name gadfly daily update --prompt " + dailyPrompt + " --trigger 30 8 * * 1-5 --precheck " + dailyCheck + " --precheck-timeout 60 --disabled",
	}
	if calls := m.calls(); !reflect.DeepEqual(calls, wantCalls) {
		t.Errorf("the calls to orca =\n%s\nwant\n%s", strings.Join(calls, "\n"), strings.Join(wantCalls, "\n"))
	}
	// The project is a git repository on main with one commit, which is what Orca makes a worktree from.
	branch, err := exec.Command("git", "-C", folder, "rev-parse", "--abbrev-ref", "HEAD").Output()
	if err != nil || strings.TrimSpace(string(branch)) != "main" {
		t.Errorf("the project's branch = %q, %v", branch, err)
	}
	count, err := exec.Command("git", "-C", folder, "rev-list", "--count", "HEAD").Output()
	if err != nil || strings.TrimSpace(string(count)) != "1" {
		t.Errorf("the project's commits = %q, %v", count, err)
	}
	// The state: the bot, both ids, and the folder of each program that was found. The stand-in folder holds
	// orca, and git is the machine's own.
	st := m.state()
	if st.Bot != "Gadfly Reviewer" || !reflect.DeepEqual(st.Automations, map[string]string{Sweep: "auto-sweep", Daily: "auto-daily"}) {
		t.Errorf("the state = %+v", st)
	}
	if st.Tools["orca"] != m.d.Path() || st.Tools["git"] == "" {
		t.Errorf("the recorded folders = %+v, want orca in %s and git in its own folder", st.Tools, m.d.Path())
	}
	if _, recorded := st.Tools["loupe"]; recorded && st.Tools["loupe"] == "" {
		t.Errorf("a program that was not found has an empty folder on record: %+v", st.Tools)
	}
}

func TestSetupAdoptsWhatIsThereAndMakesNoSecond(t *testing.T) {
	m := newMachine(t)
	project := `{"id":"repo-7","displayName":"code-reviews","path":"/work/code-reviews"}`
	// The sweep's automation is there under its name, with a prompt of the owner's own. The daily one is not.
	m.orca(theBot, project, automation("auto-1", "gadfly review sweep", "bot-1", "Hourly review sweep, by hand.", "", true)+","+
		automation("auto-2", "the owner's own", "bot-1", "something else", "", true))
	if err := Setup(context.Background(), m.env); err != nil {
		t.Fatal(err)
	}
	want := "bot: Gadfly Reviewer\n" +
		"project: code-reviews at /work/code-reviews (found)\n" +
		"automation: gadfly review sweep (found; `gadfly bot update` brings its prompt and its precheck up to date)\n" +
		"automation: gadfly daily update (created, turned off, on the schedule 30 8 * * 1-5)\n" +
		"Read each new automation in Orca, and turn it on there.\n"
	if got := m.out.String(); got != want {
		t.Errorf("stdout =\n%s\nwant\n%s", got, want)
	}
	// Nothing of the bot itself is written, the project is not added again, and the automation that is
	// there is neither made again nor edited.
	for _, call := range m.calls() {
		if strings.HasPrefix(call, "repo add") || strings.HasPrefix(call, "automations edit") || strings.Contains(call, "--name gadfly review sweep") || strings.HasPrefix(call, "bot ") && call != "bot list" {
			t.Errorf("setup called orca %s", call)
		}
	}
	if st := m.state(); !reflect.DeepEqual(st.Automations, map[string]string{Sweep: "auto-1", Daily: "auto-daily"}) {
		t.Errorf("the ids of the state = %+v", st.Automations)
	}

	// With the state file lost, a second setup finds both automations by their names and makes no third.
	if err := os.Remove(statePath(m.env.Settings)); err != nil {
		t.Fatal(err)
	}
	again := newMachine(t)
	again.env.Settings, again.home = m.env.Settings, m.home
	again.orca(theBot, project, automation("auto-1", "gadfly review sweep", "bot-1", sweepPrompt, sweepCheck, true)+","+
		automation("auto-daily", "gadfly daily update", "bot-1", dailyPrompt, dailyCheck, false))
	if err := Setup(context.Background(), again.env); err != nil {
		t.Fatal(err)
	}
	wantAgain := "bot: Gadfly Reviewer\nproject: code-reviews at /work/code-reviews (found)\nautomation: gadfly review sweep (found)\nautomation: gadfly daily update (found)\n"
	if got := again.out.String(); got != wantAgain {
		t.Errorf("stdout of the second setup =\n%s\nwant\n%s", got, wantAgain)
	}
	if calls := again.calls(); !reflect.DeepEqual(calls, []string{"bot list", "automations list", "repo list"}) {
		t.Errorf("the calls of the second setup = %q", calls)
	}
	if st := again.state(); !reflect.DeepEqual(st.Automations, map[string]string{Sweep: "auto-1", Daily: "auto-daily"}) {
		t.Errorf("the ids after the second setup = %+v", st.Automations)
	}
}

func TestSetupRefusesWhatItCannotTellApart(t *testing.T) {
	// Two projects with the name: the reviews would nest under one of them by chance.
	m := newMachine(t)
	m.orca(theBot, `{"id":"r1","displayName":"code-reviews","path":"/a/code-reviews"},{"id":"r2","displayName":"code-reviews","path":"/b/code-reviews"}`, "")
	refusal := refusalOf(t, Setup(context.Background(), m.env))
	if refusal.Msg != `Orca has 2 projects named "code-reviews": /a/code-reviews, /b/code-reviews` {
		t.Errorf("the refusal = %+v", refusal)
	}
	for _, call := range m.calls() {
		if strings.HasPrefix(call, "repo add") || strings.HasPrefix(call, "automations create") {
			t.Errorf("setup called orca %s", call)
		}
	}

	// Two bots with the name.
	m = newMachine(t)
	m.orca(theBot+`,{"id":"bot-3","name":"Gadfly Reviewer","paused":false}`, "", "")
	if refusal := refusalOf(t, Setup(context.Background(), m.env)); refusal.Msg != `Orca has 2 bots named "Gadfly Reviewer"` {
		t.Errorf("the refusal = %+v", refusal)
	}

	// The project's folder holds somebody's files, and is no git repository.
	m = newMachine(t)
	m.orca(theBot, "", "")
	folder := filepath.Join(m.home, "orca", "projects", "code-reviews")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "notes.txt"), []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if refusal := refusalOf(t, Setup(context.Background(), m.env)); refusal.Msg != folder+" exists, holds files and is not a git repository" {
		t.Errorf("the refusal = %+v", refusal)
	}
	if _, err := os.Stat(filepath.Join(folder, ".git")); err == nil {
		t.Error("the folder was made a git repository")
	}

	// An Orca that is not there is a refusal that says so, and no fault.
	m = newMachine(t)
	m.d = standin.Only(t, "git")
	if refusal := refusalOf(t, Setup(context.Background(), m.env)); !strings.HasPrefix(refusal.Msg, "Orca does not answer: ") {
		t.Errorf("the refusal = %+v", refusal)
	}
}

func TestUpdateRewritesTheStringsThatDifferAndNothingElse(t *testing.T) {
	m := newMachine(t)
	old := "Hourly review sweep for my owner.\n\n1. Find the workspace.\n2. Start one worker."
	m.orca(theBot, "", automation("auto-1", "gadfly review sweep", "bot-1", old, "", true)+","+
		automation("auto-2", "gadfly daily update", "bot-1", dailyPrompt, dailyCheck, false)+","+
		automation("auto-3", "the owner's own", "bot-1", "something else", "", true))
	edited, err := Update(context.Background(), m.env)
	if err != nil || edited != 1 {
		t.Fatalf("edited %d, err %v, want 1", edited, err)
	}
	// The old value of each string that was replaced is printed, the prompt on one line.
	want := "updated the automation gadfly review sweep\n  its prompt was: Hourly review sweep for my owner. (and 3 more lines)\n  its precheck was: none\n"
	if got := m.out.String(); got != want {
		t.Errorf("stdout =\n%s\nwant\n%s", got, want)
	}
	// The edit passes the id, both strings and the precheck's time limit, which an edit resets. It passes
	// no schedule, and nothing that turns the automation on or off.
	wantCalls := []string{"bot list", "automations list",
		"automations edit --id auto-1 --prompt " + sweepPrompt + " --precheck " + sweepCheck + " --precheck-timeout 60"}
	if calls := m.calls(); !reflect.DeepEqual(calls, wantCalls) {
		t.Errorf("the calls to orca =\n%s\nwant\n%s", strings.Join(calls, "\n"), strings.Join(wantCalls, "\n"))
	}
	if st := m.state(); st.Bot != "Gadfly Reviewer" || st.Automations[Sweep] != "auto-1" || st.Tools["orca"] != m.d.Path() {
		t.Errorf("the state = %+v", st)
	}
	if stale, err := Stale(context.Background(), m.env); err != nil || !stale {
		t.Errorf("stale = %v, %v, want true while Orca still answers with the old strings", stale, err)
	}

	// With both current there is nothing to edit, and nothing is printed.
	m = newMachine(t)
	m.orca(theBot, "", automation("auto-1", "gadfly review sweep", "bot-1", sweepPrompt, sweepCheck, true))
	if edited, err := Update(context.Background(), m.env); err != nil || edited != 0 || m.out.Len() != 0 {
		t.Errorf("edited %d, err %v, stdout %q, want nothing", edited, err, m.out)
	}
	if stale, err := Stale(context.Background(), m.env); err != nil || stale {
		t.Errorf("stale = %v, %v, want false", stale, err)
	}
	// A precheck that differs alone is rewritten too.
	m = newMachine(t)
	m.orca(theBot, "", automation("auto-1", "gadfly review sweep", "bot-1", sweepPrompt, "/old/place/gadfly sweep --check", true))
	if edited, err := Update(context.Background(), m.env); err != nil || edited != 1 || m.out.String() != "updated the automation gadfly review sweep\n  its precheck was: /old/place/gadfly sweep --check\n" {
		t.Errorf("edited %d, err %v, stdout %q", edited, err, m.out)
	}
}

func TestUpdateDoesNothingWhereThereIsNothingToUpdate(t *testing.T) {
	// No bot of the name, and a bot with no automation.
	for name, automations := range map[string][2]string{
		"no bot":        {otherBot, automation("auto-1", "gadfly review sweep", "bot-2", "another bot's", "", true)},
		"no automation": {theBot, ""},
	} {
		m := newMachine(t)
		m.orca(automations[0], "", automations[1])
		if edited, err := Update(context.Background(), m.env); err != nil || edited != 0 || m.out.Len() != 0 {
			t.Errorf("%s: edited %d, err %v, stdout %q", name, edited, err, m.out)
		}
		if _, found, _ := ReadState(m.env.Settings); found {
			t.Errorf("%s: a state file was written", name)
		}
		if stale, err := Stale(context.Background(), m.env); err != nil || stale {
			t.Errorf("%s: stale = %v, %v", name, stale, err)
		}
	}
	// No Orca on this machine.
	m := newMachine(t)
	m.d = standin.Only(t, "git")
	if edited, err := Update(context.Background(), m.env); err != nil || edited != 0 {
		t.Errorf("no Orca: edited %d, err %v", edited, err)
	}
	if stale, err := Stale(context.Background(), m.env); err != nil || stale {
		t.Errorf("no Orca: stale = %v, %v", stale, err)
	}
	// An Orca that answers, and refuses the edit, is a failure.
	m = newMachine(t)
	m.d.Add("orca", standin.Answer{When: []string{"automations", "edit"}, Stdout: `{"ok":false,"error":{"code":"invalid_argument","message":"the precheck is too long"}}` + "\n", Status: 1})
	m.orca(theBot, "", automation("auto-1", "gadfly review sweep", "bot-1", "old", "", true))
	if _, err := Update(context.Background(), m.env); err == nil || !strings.Contains(err.Error(), "the precheck is too long") {
		t.Errorf("a refused edit: err = %v", err)
	}
}

func TestStatusShowsTheBotItsAutomationsAndTheSkippedRuns(t *testing.T) {
	m := newMachine(t)
	m.orca(`{"id":"bot-1","name":"Gadfly Reviewer","paused":true}`, "",
		automation("auto-1", "gadfly review sweep", "bot-1", sweepPrompt, sweepCheck, true)+","+
			automation("auto-2", "gadfly daily update", "bot-1", "old words", dailyCheck, false)+","+
			automation("auto-3", "the owner's own", "bot-1", "something else", "", true))
	m.d.Add("orca",
		standin.Answer{When: []string{"automations", "runs", "--id", "auto-1"}, Stdout: ok(`{"runs":[{"status":"skipped_precheck"},{"status":"completed"},{"status":"skipped_precheck"},{"status":"failed","error":"x"}]}`)},
		standin.Answer{When: []string{"automations", "runs", "--id", "auto-2"}, Stdout: ok(`{"runs":[]}`)},
	)
	// The state records orca in a folder that no longer holds it, and git in one that does.
	gone := filepath.Join(m.home, "old-bin")
	if err := WriteState(m.env.Settings, State{Bot: "Gadfly Reviewer", Automations: map[string]string{}, Tools: map[string]string{"orca": gone, "gh": m.d.Path()}}); err != nil {
		t.Fatal(err)
	}
	m.d.Add("gh", standin.Answer{})
	if err := Status(context.Background(), m.env); err != nil {
		t.Fatal(err)
	}
	want := "bot: Gadfly Reviewer (paused)\n" +
		"automation: gadfly review sweep — on, on the schedule 0 9-17 * * 1-5; its prompt and its precheck are current\n" +
		"  its precheck skipped 2 of its last 4 runs\n" +
		"automation: gadfly daily update — off, on the schedule 0 9-17 * * 1-5; its prompt differs; `gadfly bot update` rewrites it\n" +
		"  its precheck skipped 0 of its last 0 runs\n" +
		"another automation of the bot: the owner's own (gadfly leaves it alone)\n" +
		"orca is no longer in " + gone + ", where a precheck looks for it; `gadfly bot update` records where it is now\n"
	if got := m.out.String(); got != want {
		t.Errorf("stdout =\n%s\nwant\n%s", got, want)
	}
	// It asked for as many runs as the setting gives, and changed nothing.
	for _, call := range m.calls() {
		if strings.HasPrefix(call, "automations runs") && !strings.HasSuffix(call, "--limit 50") {
			t.Errorf("status asked %s", call)
		}
		if strings.HasPrefix(call, "automations edit") || strings.HasPrefix(call, "automations create") || strings.HasPrefix(call, "repo add") {
			t.Errorf("status called orca %s", call)
		}
	}

	// With no bot it says how to make one. With an automation that is not there it names the command.
	m = newMachine(t)
	m.orca(otherBot, "", "")
	if refusal := refusalOf(t, Status(context.Background(), m.env)); !strings.Contains(refusal.Fix, "gadfly bot print setup") {
		t.Errorf("the refusal = %+v", refusal)
	}
	m = newMachine(t)
	m.orca(theBot, "", "")
	if err := Status(context.Background(), m.env); err != nil || !strings.Contains(m.out.String(), "automation: gadfly review sweep is not there; `gadfly bot setup` makes it\n") {
		t.Errorf("err %v, stdout %q", err, m.out)
	}
}

func TestPrintGivesEachTextWithTheSettingsValuesInPlace(t *testing.T) {
	m := newMachine(t)
	path := settings.FilePath(m.env.Settings)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"bot": {"name": "Review Bot", "project": "reviews", "sweepName": "the sweep", "dailyName": "the update"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, wants := range map[string][]string{
		Sweep: {"the project `reviews`", "there is no reviews project. Run `" + binary + " bot setup`.", "sweep --quiet-repeats",
			`orca orchestration worker-start --worktree "<workspace>" --agent claude --task-title "Review sweep" --spec "<spec>"`, "NO_REPLY"},
		Daily:      {"Run `" + binary + " update` for your owner"},
		SetupSteps: {"   Review Bot\n", "`the sweep`", "`the update`", "the Orca project `reviews`"},
	} {
		text, err := Print(m.env, name)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		for _, want := range wants {
			if !strings.Contains(text, want) {
				t.Errorf("the text %s lacks %q:\n%s", name, want, text)
			}
		}
		if strings.Contains(text, "{{") || strings.Contains(text, "Gadfly Reviewer") || strings.Contains(text, "code-reviews") {
			t.Errorf("the text %s holds a value that was not filled in, or a built-in one:\n%s", name, text)
		}
	}
	// It asks Orca nothing and writes nothing.
	if calls := m.calls(); len(calls) != 0 {
		t.Errorf("print called orca: %q", calls)
	}
	if _, found, _ := ReadState(m.env.Settings); found {
		t.Error("print wrote the state file")
	}
	if refusal := refusalOf(t, func() error { _, err := Print(m.env, "hourly"); return err }()); refusal.Fix != "the texts are sweep, daily, setup" {
		t.Errorf("the refusal = %+v", refusal)
	}
}

func TestABinaryInAFolderWithASpaceIsOneWordOfBothStrings(t *testing.T) {
	m := newMachine(t)
	m.env.Executable = func() (string, error) { return "/Users/octo/My Tools/it's/gadfly", nil }
	m.orca(theBot, "", automation("auto-1", "gadfly review sweep", "bot-1", "old", "", true))
	if _, err := Update(context.Background(), m.env); err != nil {
		t.Fatal(err)
	}
	quoted := `'/Users/octo/My Tools/it'\''s/gadfly'`
	want := "automations edit --id auto-1 --prompt Run `" + quoted + " bot print sweep` and follow what it prints. --precheck " + quoted + " sweep --check --precheck-timeout 60"
	if calls := m.calls(); calls[len(calls)-1] != want {
		t.Errorf("the edit =\n%s\nwant\n%s", calls[len(calls)-1], want)
	}
}

func TestThePrecheckPathIsTheSettingOrElseTheRecordedFolders(t *testing.T) {
	m := newMachine(t)
	// With no state there is nothing to add.
	if folders := PrecheckPath(m.env.Settings); len(folders) != 0 {
		t.Errorf("with no state: %q", folders)
	}
	// The recorded folders, each once, in the order of the programs.
	if err := WriteState(m.env.Settings, State{Tools: map[string]string{"loupe": "/opt/tools", "orca": "/Applications/Orca/bin", "gh": "/opt/tools", "git": "/usr/bin"}}); err != nil {
		t.Fatal(err)
	}
	if folders, want := PrecheckPath(m.env.Settings), []string{"/Applications/Orca/bin", "/opt/tools", "/usr/bin"}; !reflect.DeepEqual(folders, want) {
		t.Errorf("the recorded folders = %q, want %q", folders, want)
	}
	// The setting takes their place.
	own := t.TempDir()
	path := settings.FilePath(m.env.Settings)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"bot": {"precheckPath": [`+quote(own)+`]}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if folders := PrecheckPath(m.env.Settings); !reflect.DeepEqual(folders, []string{own}) {
		t.Errorf("with the setting: %q, want %q", folders, own)
	}
}
