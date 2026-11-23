package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/secondshift-labs/gadfly/internal/bot"
	"github.com/secondshift-labs/gadfly/internal/testutil/standin"
)

// The bot commands, and what an update and a precheck do for the bot. internal/bot holds the tests of each
// operation against a stand-in Orca. No test asks the real Orca.

// botOrca gives a stand-in Orca the bot of the settings' name, with these automations.
func botOrca(d *standin.Dir, automations string) {
	d.Add("orca",
		standin.Answer{When: []string{"bot", "list"}, Stdout: `{"ok":true,"result":{"bots":[{"id":"bot-1","name":"Gadfly Reviewer","paused":false}]}}` + "\n"},
		standin.Answer{When: []string{"automations", "list"}, Stdout: `{"ok":true,"result":{"automations":[` + automations + `]}}` + "\n"},
		standin.Answer{When: []string{"automations", "edit"}, Stdout: `{"ok":true,"result":{}}` + "\n"},
	)
}

// botAutomation is the sweep's automation of that bot, with a prompt and a precheck.
func botAutomation(prompt, precheck string) string {
	return `{"id":"auto-1","name":"gadfly review sweep","prompt":"` + prompt + `","precheck":{"command":"` + precheck + `","timeoutSeconds":60},"bot":{"botId":"bot-1"},"rrule":"0 9-17 * * 1-5","enabled":true}`
}

func TestBotPrintGivesAnAutomationsSteps(t *testing.T) {
	d := standin.Only(t)
	deps := settingsMachine(t, `{"bot": {"project": "reviews"}}`, nil)
	deps.Executable = func() (string, error) { return "/opt/gadfly/bin/gadfly", nil }
	out, errOut, status := gadfly(t, deps, "bot", "print", "sweep")
	if status != 0 || errOut != "" || !strings.Contains(out, "the project `reviews`") || !strings.Contains(out, "orca orchestration worker-start") {
		t.Errorf("status %d, stderr %q\n%s", status, errOut, out)
	}
	if out, _, status = gadfly(t, deps, "bot", "print", "daily"); status != 0 || !strings.HasPrefix(out, "Run `/opt/gadfly/bin/gadfly update` for your owner") {
		t.Errorf("status %d\n%s", status, out)
	}
	// It starts no program: a bot reads it at every run.
	for _, program := range []string{"orca", "gh", "git"} {
		if calls := d.Calls(program); len(calls) != 0 {
			t.Errorf("bot print called %s: %q", program, calls)
		}
	}
	for _, args := range [][]string{{"bot", "print"}, {"bot", "print", "hourly"}, {"bot", "print", "sweep", "daily"}} {
		if out, errOut, status := gadfly(t, deps, args...); status != 2 || out != "" || errOut != "error: bot print takes the name of one text: sweep, daily, setup\n" {
			t.Errorf("gadfly %q: status %d, stdout %q, stderr %q", args, status, out, errOut)
		}
	}
	// The command alone shows its help, and a word that names none of its commands is a usage error.
	if out, _, status := gadfly(t, deps, "bot"); status != 0 || !strings.Contains(out, "Usage: gadfly bot <command> [options]\n") {
		t.Errorf("gadfly bot: status %d\n%s", status, out)
	}
	if _, _, status := gadfly(t, deps, "bot", "start"); status != 2 {
		t.Errorf("gadfly bot start: status %d, want 2", status)
	}
}

func TestBotImageWritesTheImageToAFileAndRefusesOneThatIsThere(t *testing.T) {
	// It asks nothing of Orca: with no program on PATH it still writes the file.
	standin.Only(t)
	deps := settingsMachine(t, "", nil)
	file := filepath.Join(t.TempDir(), "gadfly-reviewer.png")
	out, errOut, status := gadfly(t, deps, "bot", "image", file)
	if want := "wrote " + file + "\nchoose it as the bot's image in Orca\n"; status != 0 || errOut != "" || out != want {
		t.Errorf("status %d, stderr %q, stdout %q, want %q", status, errOut, out, want)
	}
	if b, err := os.ReadFile(file); err != nil || !strings.HasPrefix(string(b), "\x89PNG\r\n") {
		t.Errorf("the file is no PNG: %d bytes, %v", len(b), err)
	}
	// A second run leaves the file as it is, and says so.
	if out, errOut, status := gadfly(t, deps, "bot", "image", file); status != 1 || out != "" ||
		errOut != "error: "+file+" is already there, and is left as it is\nfix: give the name of a file that is not there yet\n" {
		t.Errorf("a file that is there: status %d, stdout %q, stderr %q", status, out, errOut)
	}
	for _, args := range [][]string{{"bot", "image"}, {"bot", "image", "a.png", "b.png"}} {
		if _, errOut, status := gadfly(t, deps, args...); status != 2 || errOut != "error: bot image takes the file to write, such as gadfly-reviewer.png\n" {
			t.Errorf("gadfly %q: status %d, stderr %q", args, status, errOut)
		}
	}
}

func TestBotSetupWithNoBotExitsOneAndSaysHowToMakeOne(t *testing.T) {
	d := standin.Only(t)
	d.Add("orca", standin.Answer{When: []string{"bot", "list"}, Stdout: `{"ok":true,"result":{"bots":[]}}` + "\n"})
	deps := settingsMachine(t, "", nil)
	deps.Executable = func() (string, error) { return "/opt/gadfly/bin/gadfly", nil }
	out, errOut, status := gadfly(t, deps, "bot", "setup")
	if status != 1 || !strings.HasPrefix(out, "# Make the bot for gadfly's review sweep\n") ||
		errOut != "error: Orca has no bot named \"Gadfly Reviewer\"\nfix: make it as the steps above say, and run `gadfly bot setup` again\n" {
		t.Errorf("status %d, stderr %q\n%s", status, errOut, out)
	}
	// So does a status with no bot, and with no Orca at all both are a refusal that names Orca.
	if _, errOut, status := gadfly(t, deps, "bot", "status"); status != 1 || !strings.Contains(errOut, "fix: `gadfly bot print setup` says how to make it\n") {
		t.Errorf("bot status: status %d, stderr %q", status, errOut)
	}
	standin.Only(t)
	if _, errOut, status := gadfly(t, deps, "bot", "status"); status != 1 || !strings.HasPrefix(errOut, "error: Orca does not answer: ") {
		t.Errorf("bot status with no Orca: status %d, stderr %q", status, errOut)
	}
	// An update of a machine with no Orca has nothing to do, and reports no failure. It does not say that
	// the automations are current: it looked at none.
	if out, errOut, status := gadfly(t, deps, "bot", "update"); status != 0 || errOut != "" || !strings.HasPrefix(out, "nothing was updated: Orca does not answer (") || strings.Contains(out, "current") {
		t.Errorf("bot update with no Orca: status %d, stdout %q, stderr %q", status, out, errOut)
	}
}

func TestBotUpdateSaysWhatItFound(t *testing.T) {
	deps := settingsMachine(t, "", nil)
	deps.Version = "4.0.0"
	deps.Executable = func() (string, error) { return "/opt/gadfly/bin/gadfly", nil }
	prompt, check := "Run `/opt/gadfly/bin/gadfly bot print sweep` and follow what it prints.", "/opt/gadfly/bin/gadfly sweep --check"
	// The automation is there and both of its strings are this gadfly's: it is current, and that is said.
	d := standin.Only(t)
	botOrca(d, botAutomation(prompt, check))
	if out, errOut, status := gadfly(t, deps, "bot", "update"); status != 0 || errOut != "" || out != "the bot's automations are current\n" {
		t.Errorf("current: status %d, stdout %q, stderr %q", status, out, errOut)
	}
	// The bot has another name than the setting's. Nothing was compared, so nothing is called current.
	d = standin.Only(t)
	d.Add("orca", standin.Answer{When: []string{"bot", "list"}, Stdout: `{"ok":true,"result":{"bots":[{"id":"bot-1","name":"My Reviewer","paused":false}]}}` + "\n"})
	if out, errOut, status := gadfly(t, deps, "bot", "update"); status != 0 || errOut != "" ||
		out != "nothing was updated: Orca has no bot named \"Gadfly Reviewer\", which is the name of the setting bot.name\n" {
		t.Errorf("a bot of another name: status %d, stdout %q, stderr %q", status, out, errOut)
	}
	// The bot is there, and has no automation of either name.
	d = standin.Only(t)
	botOrca(d, "")
	if out, errOut, status := gadfly(t, deps, "bot", "update"); status != 0 || errOut != "" || !strings.HasPrefix(out, "nothing was updated: the bot \"Gadfly Reviewer\" has no automation named ") {
		t.Errorf("no automation: status %d, stdout %q, stderr %q", status, out, errOut)
	}
	// One that it rewrote gets its lines, and no line that says "current".
	d = standin.Only(t)
	botOrca(d, botAutomation("an older sentence", check))
	if out, errOut, status := gadfly(t, deps, "bot", "update"); status != 0 || errOut != "" || out != "updated the automation gadfly review sweep\n  its prompt was: an older sentence\n" {
		t.Errorf("rewritten: status %d, stdout %q, stderr %q", status, out, errOut)
	}
}

func TestUpdateCheckIsDueWhenAnAutomationIsStale(t *testing.T) {
	sweepPrompt := func(target string) string { return "Run `" + target + " bot print sweep` and follow what it prints." }
	// Nothing newer, and the automation's two strings are the ones that this gadfly writes: nothing to do.
	deps, d, target := updateMachine(t, "3.5.0", "3.5.0")
	botOrca(d, botAutomation(sweepPrompt(target), target+" sweep --check"))
	if out, errOut, status := gadfly(t, deps, "update", "--check"); status != 1 || out != "" || errOut != "" {
		t.Errorf("current: out %q, stderr %q, status %d, want 1", out, errOut, status)
	}
	// Nothing newer, and the prompt is another release's: the run goes ahead, and ends with the bot's update.
	deps, d, target = updateMachine(t, "3.5.0", "3.5.0")
	botOrca(d, botAutomation("an older sentence", target+" sweep --check"))
	if out, errOut, status := gadfly(t, deps, "update", "--check"); status != 0 || out != "" || errOut != "" {
		t.Errorf("stale: out %q, stderr %q, status %d, want 0", out, errOut, status)
	}
	// An Orca that answers with a fault never skips the run.
	deps, d, _ = updateMachine(t, "3.5.0", "3.5.0")
	d.Add("orca", standin.Answer{Stdout: `{"ok":false,"error":{"code":"internal","message":"the bots cannot be read"}}` + "\n", Status: 1})
	if _, errOut, status := gadfly(t, deps, "update", "--check"); status != 0 || !strings.Contains(errOut, "the bots cannot be read") {
		t.Errorf("a fault of Orca: stderr %q, status %d, want 0", errOut, status)
	}
	// A build from a clone is left out: gadfly update refuses it before it reaches the bot's update.
	deps, d, _ = updateMachine(t, "v3.4.0-3-gabc1234", "3.5.0")
	botOrca(d, botAutomation("an older sentence", "old"))
	if _, _, status := gadfly(t, deps, "update", "--check"); status != 1 || len(d.Calls("orca")) != 0 {
		t.Errorf("a build from a clone: status %d, and orca was asked %q", status, d.Calls("orca"))
	}
}

func TestUpdateEndsWithTheBotsUpdate(t *testing.T) {
	edits := func(d *standin.Dir) (n int) {
		for _, call := range d.Calls("orca") {
			if len(call) > 1 && call[0] == "automations" && call[1] == "edit" {
				n++
			}
		}
		return n
	}
	// With nothing newer, the update does the steps that follow itself: the plugin, and then the bot.
	deps, d, target := updateMachine(t, "3.5.0", "3.5.0")
	botOrca(d, botAutomation("an older sentence", target+" sweep --check"))
	out, errOut, status := gadfly(t, deps, "update")
	want := "updated the automation gadfly review sweep\n  its prompt was: an older sentence\ngadfly 3.5.0 is the release for this machine; no binary was installed\n"
	if status != 0 || errOut != "" || !strings.HasSuffix(out, want) || edits(d) != 1 {
		t.Errorf("status %d, stderr %q, %d edits\n%s", status, errOut, edits(d), out)
	}
	// The new binary is started with --finish after an install, and does the same.
	deps, d, target = updateMachine(t, "3.5.0", "3.5.0")
	botOrca(d, botAutomation("an older sentence", target+" sweep --check"))
	if out, errOut, status := gadfly(t, deps, "update", "--finish"); status != 0 || errOut != "" || !strings.Contains(out, "updated the automation gadfly review sweep\n") || edits(d) != 1 {
		t.Errorf("--finish: status %d, stderr %q, %d edits\n%s", status, errOut, edits(d), out)
	}
	// --plugins is the plugin alone.
	deps, d, target = updateMachine(t, "3.5.0", "3.5.0")
	botOrca(d, botAutomation("an older sentence", target+" sweep --check"))
	if _, _, status := gadfly(t, deps, "update", "--plugins"); status != 0 || len(d.Calls("orca")) != 0 {
		t.Errorf("--plugins: status %d, and orca was asked %q", status, d.Calls("orca"))
	}
	// An edit that Orca refuses is said, with the command that tries it again, and the status is 1.
	deps, d, target = updateMachine(t, "3.5.0", "3.5.0")
	d.Add("orca", standin.Answer{When: []string{"automations", "edit"}, Stdout: `{"ok":false,"error":{"code":"invalid_argument","message":"no such automation"}}` + "\n", Status: 1})
	botOrca(d, botAutomation("an older sentence", target+" sweep --check"))
	if _, errOut, status := gadfly(t, deps, "update"); status != 1 || !strings.Contains(errOut, "no such automation") || !strings.Contains(errOut, "fix: run `gadfly bot update`\n") {
		t.Errorf("a refused edit: status %d, stderr %q", status, errOut)
	}
	// A harness whose plugin failed does not hide that the bot's update failed too. Both are said.
	deps, d, target = updateMachine(t, "3.5.0", "3.5.0")
	d.Add("pi",
		standin.Answer{When: []string{"list"}, Stdout: "  npm:pi-subagents\n"},
		standin.Answer{When: []string{"install"}, Stderr: "could not clone\n", Status: 1},
	)
	d.Add("orca", standin.Answer{When: []string{"automations", "edit"}, Stdout: `{"ok":false,"error":{"code":"invalid_argument","message":"no such automation"}}` + "\n", Status: 1})
	botOrca(d, botAutomation("an older sentence", target+" sweep --check"))
	out, errOut, status = gadfly(t, deps, "update", "--finish")
	if status != 1 || !strings.Contains(out, "pi: the plugin was not installed") || !strings.Contains(errOut, "no such automation") || !strings.Contains(errOut, "fix: run `gadfly bot update`\n") {
		t.Errorf("a harness and the bot both failed: status %d, stdout %q, stderr %q", status, out, errOut)
	}
}

func TestAPrecheckLooksForItsProgramsInTheRecordedFolders(t *testing.T) {
	// The PATH that Orca gives a precheck holds no orca. The folder that the bot's setup recorded does.
	elsewhere := standin.New(t)
	elsewhere.Add("orca", standin.Answer{Stdout: `{"ok":false,"error":{"code":"runtime_unavailable","message":"the runtime is down"}}` + "\n", Status: 1})
	short := t.TempDir()
	t.Setenv("PATH", short)
	deps := settingsMachine(t, "", nil)
	if _, errOut, status := gadfly(t, deps, "sweep", "--check"); status != 0 || !strings.Contains(errOut, "program not found") {
		t.Fatalf("with no record: status %d, stderr %q, want the line of an orca that is not found", status, errOut)
	}
	if err := bot.WriteState(deps.settingsEnv(), bot.State{Tools: map[string]string{"orca": elsewhere.Path()}}); err != nil {
		t.Fatal(err)
	}
	if _, errOut, status := gadfly(t, deps, "sweep", "--check"); status != 0 || !strings.Contains(errOut, "the runtime is down") {
		t.Errorf("with the folder on record: status %d, stderr %q, want Orca's own answer", status, errOut)
	}
	// The folders come after the ones that PATH held, and the process's PATH is the longer list, so that
	// each program that the check starts has it too.
	if got, want := os.Getenv("PATH"), short+string(os.PathListSeparator)+elsewhere.Path(); got != want {
		t.Errorf("PATH = %q, want %q", got, want)
	}
	// A second check adds nothing twice.
	if _, _, status := gadfly(t, deps, "batch", "sweep", "--check"); status != 0 || os.Getenv("PATH") != short+string(os.PathListSeparator)+elsewhere.Path() {
		t.Errorf("a second check: status %d, PATH %q", status, os.Getenv("PATH"))
	}

	// The setting bot.precheckPath takes the place of the recorded folders, and the daily precheck reads
	// the same list.
	t.Setenv("PATH", short)
	own := t.TempDir()
	withSetting := settingsMachine(t, `{"bot": {"precheckPath": ["`+own+`"]}}`, nil)
	if err := bot.WriteState(withSetting.settingsEnv(), bot.State{Tools: map[string]string{"orca": elsewhere.Path()}}); err != nil {
		t.Fatal(err)
	}
	withSetting.Version = "3.5.0"
	if _, _, status := gadfly(t, withSetting, "update", "--check"); status != 0 {
		t.Errorf("update --check: status %d, want 0 for a gh that is not found", status)
	}
	if got, want := os.Getenv("PATH"), short+string(os.PathListSeparator)+own; got != want {
		t.Errorf("PATH with the setting = %q, want %q", got, want)
	}
	// A sweep that is no check leaves PATH as it is.
	t.Setenv("PATH", short)
	if _, _, status := gadfly(t, deps, "sweep", "--dry-run"); status != 1 || os.Getenv("PATH") != short {
		t.Errorf("a sweep that is no check: status %d, PATH %q", status, os.Getenv("PATH"))
	}
}
