package cli

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/secondshift-labs/gadfly/internal/settings"
	"github.com/secondshift-labs/gadfly/internal/skills"
	"github.com/secondshift-labs/gadfly/internal/style"
)

// settingsMachine gives a test a home folder, variables, and a settings file with the given text (none when
// the text is empty).
func settingsMachine(t *testing.T, file string, set map[string]string) Deps {
	t.Helper()
	home := t.TempDir()
	all := map[string]string{"XDG_CONFIG_HOME": filepath.Join(home, "config")}
	for name, value := range set {
		all[name] = value
	}
	deps := Deps{Home: home, LookupEnv: func(name string) (string, bool) {
		v, ok := all[name]
		return v, ok
	}}
	if file != "" {
		path := settings.FilePath(deps.settingsEnv())
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(file), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return deps
}

// settingsExample is the recorded example of the command's output. The guide of the skill gadfly-cli shows
// its first lines.
const settingsExample = `flavor                        -                                                 built-in
cloneRoots                    ["/home/octo/code"]                               variable
orgs                          ["acme"]                                          file
lensModels                    -                                                 built-in
queue.exclude                 ["author:app/dependabot"]                         built-in
batch.max                     2                                                 file
batch.reviewCommand           /gadfly:gadfly-review-pr                          built-in
batch.loupeCommands           ["/gadfly:gadfly-review-pr","/gadfly-review-pr"]  built-in
batch.ticketProjects          -                                                 built-in
batch.confirmSeconds          600                                               built-in
batch.orcaSeconds             60                                                built-in
batch.closeGraceSeconds       60                                                built-in
batch.closeDeadlineSeconds    1800                                              built-in
batch.startGraceSeconds       180                                               built-in
batch.deadlineSeconds         3600                                              built-in
batch.cleanupIdleSeconds      3600                                              built-in
batch.limitHoldSeconds        18000                                             built-in
sweep.checkSeconds            45                                                built-in
sweep.checkParallel           6                                                 built-in
sweep.checkChangedOnly        false                                             built-in
sweep.checkLightQuery         false                                             built-in
bot.name                      Gadfly Reviewer                                   built-in
bot.project                   code-reviews                                      built-in
bot.projectFolder             ~/orca/projects                                   built-in
bot.sweepName                 gadfly review sweep                               built-in
bot.dailyName                 gadfly daily update                               built-in
bot.sweepSchedule             0 9-17 * * 1-5                                    built-in
bot.dailySchedule             30 8 * * 1-5                                      built-in
bot.precheckSeconds           60                                                built-in
bot.precheckPath              -                                                 built-in
bot.statusRuns                50                                                built-in
update.version                -                                                 built-in
update.auto                   true                                              built-in
update.notice                 true                                              built-in
update.noticeHours            24                                                built-in
update.noticeSeconds          2                                                 built-in
update.lockWaitSeconds        60                                                built-in
update.checkSeconds           45                                                built-in
update.harnesses              -                                                 built-in
update.attestation            when-present                                      built-in
flavors.keepDays              7                                                 built-in
extensions.syncOn             ["precheck"]                                      built-in
extensions.reviewMaxAgeHours  24                                                built-in
extensions.syncWarnDays       7                                                 built-in
extensions.describeSeconds    5                                                 built-in
extensions.checksSeconds      30                                                built-in
extensions.flavorSeconds      120                                               built-in
hooks.prNudge                 false                                             built-in
riskRulesDir                  docs/policy                                       built-in
risk.verdict                  on                                                built-in
`

func exampleMachine(t *testing.T) Deps {
	return settingsMachine(t, `{"orgs": ["acme"], "batch": {"max": 2}}`, map[string]string{"GADFLY_CLONE_ROOT": "/home/octo/code"})
}

func TestSettingsPrintsEachKeyItsValueAndItsSource(t *testing.T) {
	out, errOut, status := gadfly(t, exampleMachine(t), "settings")
	if out != settingsExample {
		t.Errorf("output:\n%s\nwant:\n%s", out, settingsExample)
	}
	if status != 0 || errOut != "" {
		t.Errorf("status %d, stderr %q", status, errOut)
	}
}

func TestTheGuideShowsTheRecordedSettingsExample(t *testing.T) {
	guide, err := skills.Get("gadfly-cli")
	if err != nil {
		t.Fatal(err)
	}
	// The guide shows the first lines, down to the first key of the batch group.
	head := settingsExample[:strings.Index(settingsExample, "batch.reviewCommand")]
	if !strings.Contains(guide.Body, head) {
		t.Error("the guide gadfly-cli does not hold the recorded example of `gadfly settings`; change the two together")
	}
}

func TestSettingsJSONKeepsTheTablesOrder(t *testing.T) {
	out, _, status := gadfly(t, exampleMachine(t), "settings", "--format", "json")
	if status != 0 {
		t.Fatalf("status %d", status)
	}
	var decoded map[string]struct {
		Value    any    `json:"value"`
		Source   string `json:"source"`
		Variable string `json:"variable"`
	}
	if err := json.Unmarshal([]byte(out), &decoded); err != nil {
		t.Fatalf("the output is not JSON: %v\n%s", err, out)
	}
	if len(decoded) != len(settings.Keys) {
		t.Errorf("the object has %d keys, want %d", len(decoded), len(settings.Keys))
	}
	if got := decoded["orgs"]; got.Source != "file" || len(got.Value.([]any)) != 1 || got.Variable != "" {
		t.Errorf("orgs = %+v", got)
	}
	// A value from a variable names the variable, because a key can have two.
	if got := decoded["cloneRoots"]; got.Source != "variable" || got.Variable != "GADFLY_CLONE_ROOT" {
		t.Errorf("cloneRoots = %+v, want the variable's name", got)
	}
	if strings.Count(out, `"variable":`) != 1 {
		t.Errorf("a key whose value is not from a variable has the member:\n%s", out)
	}
	if got := decoded["flavor"]; got.Value != nil || got.Source != "built-in" {
		t.Errorf("flavor = %+v, want null from built-in", got)
	}
	if got := decoded["batch.max"]; got.Value != 2.0 {
		t.Errorf("batch.max = %+v", got)
	}
	at := -1
	for _, key := range settings.Keys {
		next := strings.Index(out, `"`+key.Path+`": {`)
		if next <= at {
			t.Fatalf("%s is out of the table's order in:\n%s", key.Path, out)
		}
		at = next
	}
}

func TestSettingsTakesItsFormAsOneFlag(t *testing.T) {
	deps := exampleMachine(t)
	// The form is the flag that every command of gadfly spells the same way. A form that is not one of the two
	// is a usage error, and so is the flag that this command had before.
	for line, args := range map[string][]string{
		"error: --format takes text or json, and got 'yaml'\n": {"settings", "--format", "yaml"},
		"error: --format takes text or json, and got 'JSON'\n": {"settings", "--format", "JSON"},
		"error: --format takes text or json, and got ''\n":     {"settings", "--format", ""},
		"error: unknown flag: --json\n":                        {"settings", "--json"},
	} {
		out, errOut, status := gadfly(t, deps, args...)
		if out != "" || errOut != line || status != 2 {
			t.Errorf("gadfly %q: out %q, stderr %q, status %d; want %q and 2", args, out, errOut, status, line)
		}
	}
	// The form that is named and the form with no flag are the same lines.
	plain, _, _ := gadfly(t, deps, "settings")
	named, errOut, status := gadfly(t, deps, "settings", "--format", "text")
	if status != 0 || errOut != "" || named != plain || plain == "" {
		t.Errorf("--format text: status %d, stderr %q, and the lines differ from no flag's:\n%s", status, errOut, named)
	}
}

func TestSettingsWarnsAboutAKeyItDoesNotKnow(t *testing.T) {
	deps := settingsMachine(t, `{"futureKey": 1, "batch": {"max": 2}}`, nil)
	out, errOut, status := gadfly(t, deps, "settings")
	if status != 0 || !strings.Contains(out, "batch.max                     2") {
		t.Errorf("status %d, out:\n%s", status, out)
	}
	want := "warning: the settings file " + settings.FilePath(deps.settingsEnv()) + " holds the key futureKey, which this gadfly does not know\n"
	if errOut != want {
		t.Errorf("stderr %q, want %q", errOut, want)
	}
}

func TestSettingsExitsThreeForAValueThatFailsItsCheck(t *testing.T) {
	deps := settingsMachine(t, `{"batch": {"max": 0}}`, nil)
	out, errOut, status := gadfly(t, deps, "settings")
	want := "error: the setting batch.max from the settings file " + settings.FilePath(deps.settingsEnv()) + " is not valid: must be at least 1\n"
	if status != 3 || errOut != want || out != "" {
		t.Errorf("out %q, stderr %q, status %d", out, errOut, status)
	}
	// A seconds variable keeps the script's own message.
	deps = settingsMachine(t, "", map[string]string{"REVIEW_BATCH_CONFIRM_S": "soon"})
	_, errOut, status = gadfly(t, deps, "settings")
	if status != 3 || errOut != "error: REVIEW_BATCH_CONFIRM_S=soon is not a positive number of seconds\n" {
		t.Errorf("stderr %q, status %d", errOut, status)
	}
	// A file that is not JSON is a fault too.
	deps = settingsMachine(t, `{"batch": `, nil)
	if _, errOut, status = gadfly(t, deps, "settings"); status != 3 || !strings.Contains(errOut, "is not one JSON object") {
		t.Errorf("stderr %q, status %d", errOut, status)
	}
}

func TestSettingsSetAndUnset(t *testing.T) {
	deps := settingsMachine(t, "", map[string]string{"REVIEW_BATCH_REVIEW_CMD": "/from-variable"})
	for _, c := range []struct {
		args        []string
		out, errOut string
		status      int
	}{
		{[]string{"set", "batch.max", "2"}, "batch.max = 2\n", "", 0},
		{[]string{"set", "orgs", "acme", "other"}, "orgs = [\"acme\",\"other\"]\n", "", 0},
		{[]string{"set", "orgs"}, "orgs = []\n", "", 0},
		{[]string{"set", "bot.name", "Two Words"}, "bot.name = Two Words\n", "", 0},
		{[]string{"set", "lensModels.claude.default", "opus"}, "lensModels.claude.default = opus\n", "", 0},
		{[]string{"set", "batch.reviewCommand", "/from-file"}, "batch.reviewCommand = /from-file\n",
			"warning: the variable REVIEW_BATCH_REVIEW_CMD is set and wins over the file\n", 0},
		{[]string{"set", "batch.maximum", "2"}, "", "error: batch.maximum is not a setting\nfix: run `gadfly settings` for the keys\n", 1},
		{[]string{"set", "batch.max", "0"}, "", "error: the value for batch.max is not valid: must be at least 1\n", 1},
		{[]string{"set", "sweep.checkSeconds", "60"}, "",
			"error: the value for sweep.checkSeconds is not valid: sweep.checkSeconds (60) must be below bot.precheckSeconds (60)\n", 1},
		{[]string{"set", "batch.max"}, "", "error: batch.max takes one value, and got 0\n", 2},
		{[]string{"set", "batch.max", "1", "2"}, "", "error: batch.max takes one value, and got 2\n", 2},
		{[]string{"set"}, "", "error: requires at least 1 arg(s), only received 0\n", 2},
		{[]string{"unset", "batch.max"}, "removed batch.max\n", "", 0},
		{[]string{"unset", "batch.max"}, "batch.max was not set\n", "", 0},
		{[]string{"unset", "batch.mx"}, "batch.mx was not set, and is not a setting\n", "", 0},
		{[]string{"unset", "batch"}, "", "error: batch is a group of keys, and unset removes one key\nfix: run `gadfly settings` for the keys\n", 1},
		{[]string{"set", "bot.precheckSeconds", "100"}, "bot.precheckSeconds = 100\n", "", 0},
		{[]string{"set", "sweep.checkSeconds", "90"}, "sweep.checkSeconds = 90\n", "", 0},
		{[]string{"unset", "bot.precheckSeconds"}, "",
			"error: bot.precheckSeconds cannot be removed: sweep.checkSeconds (90) must be below bot.precheckSeconds (60)\nfix: gadfly settings set sweep.checkSeconds <value>\n", 1},
		{[]string{"unset", "sweep.checkSeconds"}, "removed sweep.checkSeconds\n", "", 0},
		{[]string{"unset", "bot.precheckSeconds"}, "removed bot.precheckSeconds\n", "", 0},
		{[]string{"unset"}, "", "error: accepts 1 arg(s), received 0\n", 2},
	} {
		out, errOut, status := gadfly(t, deps, append([]string{"settings"}, c.args...)...)
		if out != c.out || errOut != c.errOut || status != c.status {
			t.Errorf("settings %s: out %q, stderr %q, status %d; want %q, %q, %d", strings.Join(c.args, " "), out, errOut, status, c.out, c.errOut, c.status)
		}
	}
	out, _, _ := gadfly(t, deps, "settings")
	for _, want := range []string{
		"bot.name                      Two Words",
		"batch.reviewCommand           /from-variable",
		`lensModels                    {"claude":{"default":"opus"}}`,
		"orgs                          []",
		"batch.max                     4",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the listing lacks %q:\n%s", want, out)
		}
	}
}

func TestSettingsInit(t *testing.T) {
	deps := settingsMachine(t, "", map[string]string{"GITHUB_ORGS": "acme", "REVIEW_BATCH_CONFIRM_S": "900"})
	path := settings.FilePath(deps.settingsEnv())
	out, errOut, status := gadfly(t, deps, "settings", "init")
	if out != "wrote "+path+" with orgs, batch.confirmSeconds\nkeep the variables set: no skill reads the settings file yet\n" || errOut != "" || status != 0 {
		t.Errorf("out %q, stderr %q, status %d", out, errOut, status)
	}
	out, errOut, status = gadfly(t, deps, "settings", "init")
	wantErr := "error: the settings file " + path + " exists, and `gadfly settings init --force` would replace all of it\nfix: gadfly settings set <key> <value>\n"
	if out != "" || errOut != wantErr || status != 1 {
		t.Errorf("a second init: out %q, stderr %q, status %d", out, errOut, status)
	}
	if _, _, status = gadfly(t, deps, "settings", "init", "--force"); status != 0 {
		t.Errorf("init --force: status %d", status)
	}

	none := settingsMachine(t, "", nil)
	out, _, status = gadfly(t, none, "settings", "init")
	if out != "wrote "+settings.FilePath(none.settingsEnv())+" with no key\n" || status != 0 {
		t.Errorf("with no variable: out %q, status %d", out, status)
	}
	// A variable that fails its check stops init with a fault, and names the variable.
	bad := settingsMachine(t, "", map[string]string{"GITHUB_ORGS": "bad/org"})
	_, errOut, status = gadfly(t, bad, "settings", "init")
	if status != 3 || !strings.HasPrefix(errOut, "error: the setting orgs from the variable GITHUB_ORGS is not valid") {
		t.Errorf("stderr %q, status %d", errOut, status)
	}
}

func TestSettingsEditNeedsATerminal(t *testing.T) {
	opened := false
	deps := settingsMachine(t, "", nil)
	deps.EditSettings = func(settings.Env, style.Style, io.Reader, io.Writer) error {
		opened = true
		return nil
	}
	out, errOut, status := gadfly(t, deps, "settings", "edit")
	want := "error: `gadfly settings edit` runs only with a terminal on its input and output\nfix: gadfly settings set <key> <value>\n"
	if status != 1 || errOut != want || out != "" || opened {
		t.Errorf("out %q, stderr %q, status %d, opened %v", out, errOut, status, opened)
	}

	// With a terminal, the command hands the settings of this run to the editor.
	deps.IsTerminal = func() bool { return true }
	var got settings.Env
	deps.EditSettings = func(env settings.Env, _ style.Style, _ io.Reader, _ io.Writer) error {
		got = env
		return nil
	}
	if _, errOut, status = gadfly(t, deps, "settings", "edit"); status != 0 || errOut != "" {
		t.Errorf("stderr %q, status %d", errOut, status)
	}
	if got.Home != deps.Home {
		t.Errorf("the editor got the home folder %q, want %q", got.Home, deps.Home)
	}
	// What the editor returns is the command's error: a file that is not JSON is a fault.
	deps.EditSettings = func(settings.Env, style.Style, io.Reader, io.Writer) error {
		return errors.New("the settings file is not one JSON object")
	}
	if _, errOut, status = gadfly(t, deps, "settings", "edit"); status != 3 || errOut != "error: the settings file is not one JSON object\n" {
		t.Errorf("stderr %q, status %d", errOut, status)
	}
}

func TestSettingsAnswerWithAFlavorsBotFolderThatThisMachineLacks(t *testing.T) {
	// orca-bots reads a flavor's defaults for its gadfly review bot through `gadfly settings --format json`,
	// and stops the bot's commands when the command fails. gadfly reads neither folder of the bot, so a
	// flavor's folder that this machine lacks is reported as the flavor gives it.
	chosen := flavorFolder(t, "acme", map[string]string{
		"defaults.json": `{"bot": {"projectFolder": "/a/folder/that/is/not/there", "precheckPath": ["~/not/there"]}}`,
	})
	out, errOut, status := gadfly(t, flavorDeps(t, chosen), "settings", "--format", "json")
	if status != 0 || errOut != "" {
		t.Fatalf("status %d, stderr %q", status, errOut)
	}
	var got map[string]struct {
		Value  any    `json:"value"`
		Source string `json:"source"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	if v := got["bot.projectFolder"]; v.Value != "/a/folder/that/is/not/there" || v.Source != "flavor acme" {
		t.Errorf("bot.projectFolder = %+v", v)
	}
	if v := got["bot.precheckPath"]; !reflect.DeepEqual(v.Value, []any{"~/not/there"}) || v.Source != "flavor acme" {
		t.Errorf("bot.precheckPath = %+v", v)
	}
}
