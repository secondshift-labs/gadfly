package cli

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	shipped "github.com/secondshift-labs/gadfly"
	"github.com/secondshift-labs/gadfly/internal/extension"
	"github.com/secondshift-labs/gadfly/internal/flavor"
	"github.com/secondshift-labs/gadfly/internal/proc"
	"github.com/secondshift-labs/gadfly/internal/testutil/standin"
)

// The extension commands, against a stand-in program, acme-cli, that answers each call with what the test
// gives it. internal/extension holds the tests of the registry and of each call.

const acmeDescribed = `{"name": "acme", "version": "1.4.0", "api": 1, "provides": ["flavor", "checks", "commands"], "commands": [{"name": "deploy", "summary": "Deploy a thing"}]}`

func acmeWhen(call ...string) []string { return append([]string{"gadfly-extension"}, call...) }

// extensionMachine is a machine with the stand-in on PATH, at a fixed time. settingsFile is its settings
// file, and vars its variables.
func extensionMachine(t *testing.T, settingsFile string, vars map[string]string) (Deps, *standin.Dir) {
	t.Helper()
	d := standin.Only(t)
	deps := settingsMachine(t, settingsFile, vars)
	deps.Version, deps.PluginVersion = shipped.PluginVersion(), shipped.PluginVersion()
	deps.Now = func() time.Time { return time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC) }
	return deps, d
}

// acmeAnswers gives the stand-in its answers to describe, flavor and checks.
func acmeAnswers(d *standin.Dir, folder string) {
	d.Add("acme-cli",
		standin.Answer{When: acmeWhen("describe"), Stdout: acmeDescribed},
		standin.Answer{When: acmeWhen("flavor"), Stdout: `{"path": "` + folder + `"}`},
		standin.Answer{When: acmeWhen("checks"), Stdout: `{"checks": [{"id": "vpn", "summary": "the VPN is up", "ok": true}, {"id": "token", "summary": "the token is fresh", "ok": false, "error": "it ran out", "fix": "acme-cli login"}]}`},
	)
}

// program is the full path of a stand-in, which is what the registry holds.
func program(d *standin.Dir, name string) string { return filepath.Join(d.Path(), name) }

// gone is a program that is not there.
const gone = "/opt/gone/bin/gone-cli"

func calledWith(d *standin.Dir, call string) (n int) {
	for _, args := range d.Calls("acme-cli") {
		if len(args) > 1 && args[1] == call {
			n++
		}
	}
	return n
}

func TestExtensionAddRecordsTheProgramAndPrintsWhatItDescribes(t *testing.T) {
	deps, d := extensionMachine(t, "", nil)
	folder := flavorFolder(t, "acme", map[string]string{"lenses/ledger.md": "A lens.\n"})
	acmeAnswers(d, folder)
	out, errOut, status := gadfly(t, deps, "extension", "add", "acme", "--", "acme-cli", "gadfly-extension")
	want := "added acme: " + program(d, "acme-cli") + " gadfly-extension\n" +
		"  version 1.4.0, and it provides flavor, checks, commands\n" +
		"  gadfly acme deploy  Deploy a thing\n" +
		"  its flavor is " + folder + "\n"
	if status != 0 || errOut != "" || out != want {
		t.Errorf("status %d, stderr %q\n%s\nwant\n%s", status, errOut, out, want)
	}
	// The registry holds it, and the record holds the folder with the time and the version.
	entries, err := extension.List(deps.extensionEnv())
	if err != nil || len(entries) != 1 || entries[0].Command() != program(d, "acme-cli")+" gadfly-extension" {
		t.Errorf("the registry: %+v, %v", entries, err)
	}
	rec, found, err := extension.ReadRecord(deps.extensionEnv(), "acme")
	if want := (extension.Record{Name: "acme", Folder: folder, SyncedAt: "2026-11-22T10:00:00Z", ExtensionVersion: "1.4.0"}); err != nil || !found || rec != want {
		t.Errorf("the record: %+v, %v, %v", rec, found, err)
	}
	out, _, status = gadfly(t, deps, "extension", "list")
	if want := "acme: " + program(d, "acme-cli") + " gadfly-extension\n  flavor: " + folder + ", synced 2026-11-22T10:00:00Z at version 1.4.0\n"; status != 0 || out != want {
		t.Errorf("extension list: status %d\n%s\nwant\n%s", status, out, want)
	}
	// The extension's name is a command of gadfly now, under a heading of its own.
	if help, _, _ := gadfly(t, deps, "--help"); !strings.Contains(help, "\nExtensions:\n  acme  Run a command of the extension acme\n") {
		t.Errorf("the first command's help has no shortcut:\n%s", help)
	}

	// remove forgets it, and the record of its sync.
	if out, _, status := gadfly(t, deps, "extension", "remove", "acme"); status != 0 || out != "removed acme\n" {
		t.Errorf("remove: status %d, stdout %q", status, out)
	}
	if out, _, status := gadfly(t, deps, "extension", "remove", "acme"); status != 0 || out != "acme was not registered\n" {
		t.Errorf("a second remove: status %d, stdout %q", status, out)
	}
	if out, _, _ := gadfly(t, deps, "extension", "list"); out != "no extension is registered\n" {
		t.Errorf("list after remove: %q", out)
	}
	if _, found, _ := extension.ReadRecord(deps.extensionEnv(), "acme"); found {
		t.Error("the record is still there")
	}
}

func TestExtensionAddRefusesWhatItCannotRegister(t *testing.T) {
	deps, d := extensionMachine(t, "", nil)
	d.Add("acme-cli", standin.Answer{Stdout: acmeDescribed})
	registered := func() int {
		entries, _ := extension.List(deps.extensionEnv())
		return len(entries)
	}
	// A name that a command of gadfly has, and a name that is none. The program is not asked.
	for name, want := range map[string]string{"doctor": "gadfly has a command named doctor", "extension": "gadfly has a command named extension", "help": "gadfly has a command named help", "bot": "gadfly keeps the name bot free", "Acme": "is no name for an extension"} {
		if _, errOut, status := gadfly(t, deps, "extension", "add", name, "--", "acme-cli"); status != 1 || !strings.Contains(errOut, want) {
			t.Errorf("add %s: status %d, stderr %q", name, status, errOut)
		}
	}
	if len(d.Calls("acme-cli")) != 0 || registered() != 0 {
		t.Errorf("the program was asked %q, and %d extensions are registered", d.Calls("acme-cli"), registered())
	}
	// The words of the command: a name, then --, then the program.
	for _, args := range [][]string{{"extension", "add"}, {"extension", "add", "acme"}, {"extension", "add", "acme", "acme-cli"}, {"extension", "add", "--", "acme-cli"}} {
		if _, _, status := gadfly(t, deps, args...); status != 2 {
			t.Errorf("gadfly %q: status %d, want 2", args, status)
		}
	}

	// An API version that this gadfly does not speak is a fault, and nothing is recorded.
	deps, d = extensionMachine(t, "", nil)
	d.Add("acme-cli", standin.Answer{Stdout: `{"name": "acme", "version": "9", "api": 2, "provides": []}`})
	if out, errOut, status := gadfly(t, deps, "extension", "add", "acme", "--", "acme-cli"); status != 3 || out != "" || !strings.Contains(errOut, "answers version 2 of the extension API") || registered() != 0 {
		t.Errorf("another API version: status %d, stdout %q, stderr %q, registered %d", status, out, errOut, registered())
	}
	// A program that is not on PATH is refused, and one that does not answer describe is not recorded.
	deps, d = extensionMachine(t, "", nil)
	if _, errOut, status := gadfly(t, deps, "extension", "add", "acme", "--", "no-such-program"); status != 1 ||
		errOut != "error: the program no-such-program is not on PATH\nfix: give the program's full path, or install it first\n" || registered() != 0 {
		t.Errorf("a missing program: status %d, stderr %q", status, errOut)
	}
	if _, errOut, status := gadfly(t, deps, "extension", "add", "acme", "--", gone); status != 1 || !strings.Contains(errOut, "the program "+gone+" is not there") || registered() != 0 {
		t.Errorf("a full path with no program: status %d, stderr %q", status, errOut)
	}
	d.Add("acme-cli", standin.Answer{Stdout: "hello\n"})
	if _, errOut, status := gadfly(t, deps, "extension", "add", "acme", "--", "acme-cli"); status != 3 || !strings.Contains(errOut, "is not one JSON object") || registered() != 0 {
		t.Errorf("a program that does not answer: status %d, stderr %q", status, errOut)
	}
	// One that hangs counts as failed once the limit of the settings is over.
	deps, d = extensionMachine(t, `{"extensions": {"describeSeconds": 1}}`, nil)
	d.Add("acme-cli", standin.Answer{Run: "/bin/sleep 20"})
	began := time.Now()
	if _, errOut, status := gadfly(t, deps, "extension", "add", "acme", "--", "acme-cli"); status != 3 || !strings.Contains(errOut, "ran past the 1s that it had") || time.Since(began) > 15*time.Second {
		t.Errorf("a program that hangs: status %d, stderr %q, after %s", status, errOut, time.Since(began))
	}

	// An extension whose flavor call fails is registered, with no folder. The command says so and exits 1,
	// so that a setup which reads the status hears it.
	deps, d = extensionMachine(t, "", nil)
	d.Add("acme-cli", standin.Answer{When: acmeWhen("describe"), Stdout: acmeDescribed}, standin.Answer{When: acmeWhen("flavor"), Stderr: "no network\n", Status: 1})
	out, errOut, status := gadfly(t, deps, "extension", "add", "acme", "--", "acme-cli", "gadfly-extension")
	if status != 1 || !strings.Contains(out, "  its flavor was not refreshed: ") || !strings.Contains(errOut, "is registered with no flavor folder") || registered() != 1 {
		t.Errorf("a flavor call that fails: status %d\n%s\n%s", status, out, errOut)
	}
	// A setting that names that extension is a fault until a sync answers, and names the command.
	deps.LookupEnv = withVar(deps.LookupEnv, "GADFLY_FLAVOR", "extension:acme")
	if _, errOut, status := gadfly(t, deps, "flavor"); status != 3 || !strings.Contains(errOut, "that extension has given no folder yet") || !strings.Contains(errOut, "gadfly extension sync") {
		t.Errorf("a flavor from an extension with no folder: status %d, stderr %q", status, errOut)
	}
	// So is one that names an extension which is not registered.
	deps.LookupEnv = withVar(deps.LookupEnv, "GADFLY_FLAVOR", "extension:nobody")
	if _, errOut, status := gadfly(t, deps, "flavor"); status != 3 || !strings.Contains(errOut, "no extension of that name is registered") {
		t.Errorf("a flavor from an extension that is not registered: status %d, stderr %q", status, errOut)
	}
}

// withVar returns a lookup that gives one more variable.
func withVar(lookup func(string) (string, bool), name, value string) func(string) (string, bool) {
	return func(asked string) (string, bool) {
		if asked == name {
			return value, true
		}
		return lookup(asked)
	}
}

func TestAReviewReadsTheFlavorThatAnExtensionGave(t *testing.T) {
	deps, d := extensionMachine(t, "", map[string]string{"GADFLY_FLAVOR": "extension:acme"})
	folder := flavorFolder(t, "acme", map[string]string{"lenses/ledger.md": "The organization's lens.\n", "defaults.json": `{"orgs": ["acme"]}`})
	acmeAnswers(d, folder)
	if _, errOut, status := gadfly(t, deps, "extension", "add", "acme", "--", "acme-cli", "gadfly-extension"); status != 0 || errOut != "" {
		t.Fatalf("add: status %d, stderr %q", status, errOut)
	}
	asked := len(d.Calls("acme-cli"))
	root := repoRoot(t)
	out, errOut, status := gadfly(t, deps, "method", "resolve", "--root", root)
	if status != 0 || errOut != "" {
		t.Fatalf("resolve: status %d, stderr %q", status, errOut)
	}
	// The chain is the extension's flavor, and Coverage names the extension and the time of its last sync.
	if !strings.HasPrefix(out, "flavor: acme on default\ncore: ") || !strings.Contains(out, "coverage: flavor: acme on default\ncoverage: extension: acme, synced 2026-11-22T10:00:00Z\n") {
		t.Errorf("the resolve printed\n%s", out)
	}
	var core string
	for _, line := range strings.Split(out, "\n") {
		if rest, found := strings.CutPrefix(line, "core: "); found {
			core = rest
		}
	}
	if text, err := os.ReadFile(filepath.Join(core, "lenses", "ledger.md")); err != nil || string(text) != "The organization's lens.\n" {
		t.Errorf("the extension's lens in the resolved folder: %q, %v", text, err)
	}
	// With the default setting, a review starts no program: it reads the record.
	if calls := d.Calls("acme-cli"); len(calls) != asked {
		t.Errorf("the review asked the extension: %q", calls[asked:])
	}
	// The flavor's defaults reach the settings, with its name as their source.
	if out, _, _ := gadfly(t, deps, "settings"); !strings.Contains(out, "flavor acme") {
		t.Errorf("gadfly settings:\n%s", out)
	}
	// gadfly flavor keep refuses a file of that flavor: the extension writes the folder.
	file := filepath.Join(folder, "overrides", "core", "lenses", "security.md")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("Ours.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, errOut, status := gadfly(t, deps, "flavor", "keep", file); status != 3 || !strings.Contains(errOut, "is in the flavor that the extension acme supplies") {
		t.Errorf("keep in an extension's flavor: status %d, stderr %q", status, errOut)
	}
	if text, _ := os.ReadFile(file); string(text) != "Ours.\n" {
		t.Errorf("keep changed the file: %q", text)
	}
}

func TestWithReviewInTheSettingAReviewAsksAnExtensionWhoseAnswerIsOld(t *testing.T) {
	deps, d := extensionMachine(t, `{"extensions": {"syncOn": ["review"], "reviewMaxAgeHours": 2}}`, map[string]string{"GADFLY_FLAVOR": "extension:acme"})
	folder := flavorFolder(t, "acme", map[string]string{"lenses/ledger.md": "A lens.\n"})
	d.Add("acme-cli",
		standin.Answer{When: acmeWhen("describe"), Stdout: acmeDescribed},
		// The answer at the add, then one that fails, then one that answers again.
		standin.Answer{When: acmeWhen("flavor"), Stdout: `{"path": "` + folder + `"}`},
		standin.Answer{When: acmeWhen("flavor"), Stderr: "no network\n", Status: 1},
		standin.Answer{When: acmeWhen("flavor"), Stdout: `{"path": "` + folder + `"}`},
	)
	if _, _, status := gadfly(t, deps, "extension", "add", "acme", "--", "acme-cli", "gadfly-extension"); status != 0 {
		t.Fatal("add failed")
	}
	root := repoRoot(t)
	start := deps.Now()
	// An hour later the answer is younger than the limit: the review asks nothing.
	deps.Now = func() time.Time { return start.Add(time.Hour) }
	if _, _, status := gadfly(t, deps, "method", "resolve", "--root", root); status != 0 || calledWith(d, "flavor") != 1 {
		t.Errorf("after an hour: status %d, flavor asked %d times", status, calledWith(d, "flavor"))
	}
	// Three hours later it is older. The review asks, and the extension does not answer: the review goes
	// on with the folder of the last answer, and Coverage says so.
	deps.Now = func() time.Time { return start.Add(3 * time.Hour) }
	out, errOut, status := gadfly(t, deps, "method", "resolve", "--root", root)
	if status != 0 || errOut != "" || calledWith(d, "flavor") != 2 ||
		!strings.Contains(out, "coverage: extension: acme, synced 2026-11-22T10:00:00Z\ncoverage: warning: the extension acme could not refresh its flavor at 2026-11-22T13:00:00Z: ") {
		t.Errorf("after three hours: status %d, stderr %q, flavor asked %d times\n%s", status, errOut, calledWith(d, "flavor"), out)
	}
	// The next review asks again, and gets an answer.
	out, _, status = gadfly(t, deps, "method", "resolve", "--root", root)
	if status != 0 || calledWith(d, "flavor") != 3 || !strings.Contains(out, "coverage: extension: acme, synced 2026-11-22T13:00:00Z\n") || strings.Contains(out, "could not refresh") {
		t.Errorf("the next review: status %d, flavor asked %d times\n%s", status, calledWith(d, "flavor"), out)
	}
}

func TestTheDailyPrecheckAsksEachExtensionAndItsAnswerStaysTheSame(t *testing.T) {
	// The precheck's answer with no extension, on a machine with nothing newer to install: 1.
	deps, d, _ := updateMachine(t, "3.5.0", "3.5.0")
	if _, _, status := gadfly(t, deps, "update", "--check"); status != 1 {
		t.Fatalf("with no extension: status %d, want 1", status)
	}
	// With an extension, the precheck asks it for its flavor first, by the default of the setting.
	folder := flavorFolder(t, "acme", map[string]string{"lenses/ledger.md": "A lens.\n"})
	acmeAnswers(d, folder)
	if _, _, status := gadfly(t, deps, "extension", "add", "acme", "--", "acme-cli", "gadfly-extension"); status != 0 {
		t.Fatal("add failed")
	}
	asked := calledWith(d, "flavor")
	if out, errOut, status := gadfly(t, deps, "update", "--check"); status != 1 || out != "" || errOut != "" || calledWith(d, "flavor") != asked+1 {
		t.Errorf("with an extension: status %d, stdout %q, stderr %q, flavor asked %d more times", status, out, errOut, calledWith(d, "flavor")-asked)
	}
	// An extension that does not answer changes nothing of the precheck's answer, and prints nothing. The
	// record keeps the failure.
	d.Add("broken-cli", standin.Answer{Status: 1, Stderr: "it is broken\n"})
	if err := extension.Add(deps.extensionEnv(), extension.Entry{Name: "broken", Program: program(d, "broken-cli")}, nil); err != nil {
		t.Fatal(err)
	}
	if out, errOut, status := gadfly(t, deps, "update", "--check"); status != 1 || out != "" || errOut != "" {
		t.Errorf("with an extension that does not answer: status %d, stdout %q, stderr %q", status, out, errOut)
	}
	if rec, _, _ := extension.ReadRecord(deps.extensionEnv(), "broken"); rec.LastError == "" {
		t.Errorf("the record of the extension that does not answer: %+v", rec)
	}
	// With precheck taken out of the setting, the precheck asks nobody.
	asked = calledWith(d, "flavor")
	path := filepath.Join(deps.Home, "config", "gadfly", "settings.json")
	if err := os.WriteFile(path, []byte(`{"extensions": {"syncOn": []}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, status := gadfly(t, deps, "update", "--check"); status != 1 || calledWith(d, "flavor") != asked {
		t.Errorf("with no time in the setting: status %d, flavor asked %d more times", status, calledWith(d, "flavor")-asked)
	}
	// The steps that follow an update always ask, and say in a line what each extension gave.
	out, _, _ := gadfly(t, deps, "update", "--finish")
	if !strings.Contains(out, "acme: its flavor is "+folder+"\n") || !strings.Contains(out, "broken: its flavor was not refreshed: ") || calledWith(d, "flavor") != asked+1 {
		t.Errorf("update --finish printed\n%s", out)
	}
}

func TestASweepAsksEachExtensionOnlyWhenTheSettingSaysSo(t *testing.T) {
	for name, c := range map[string]struct {
		settings string
		args     []string
		want     int
	}{
		// The default of the setting is the daily precheck alone.
		"the default setting":               {"", []string{"sweep"}, 0},
		"sweep in the setting":              {`{"extensions": {"syncOn": ["sweep"]}}`, []string{"sweep"}, 1},
		"sweep in the setting, under batch": {`{"extensions": {"syncOn": ["sweep"]}}`, []string{"batch", "sweep"}, 1},
		// The hourly check and a dry run change nothing, and ask nobody.
		"sweep in the setting, the hourly check": {`{"extensions": {"syncOn": ["sweep"]}}`, []string{"sweep", "--check"}, 0},
		"sweep in the setting, a dry run":        {`{"extensions": {"syncOn": ["sweep"]}}`, []string{"sweep", "--dry-run"}, 0},
	} {
		deps, d := extensionMachine(t, c.settings, nil)
		folder := flavorFolder(t, "acme", map[string]string{"lenses/ledger.md": "A lens.\n"})
		acmeAnswers(d, folder)
		if err := extension.Add(deps.extensionEnv(), extension.Entry{Name: "acme", Program: program(d, "acme-cli"), Args: []string{"gadfly-extension"}}, nil); err != nil {
			t.Fatal(err)
		}
		// The sweep itself stops early on this machine, which has no queue to read. The extension was asked
		// before that, or was not.
		_, _, _ = gadfly(t, deps, c.args...)
		if got := calledWith(d, "flavor"); got != c.want {
			t.Errorf("%s: the extension was asked for its flavor %d times, want %d", name, got, c.want)
		}
	}
}

func TestExtensionSyncAsksEachOneAndExitsOneWhenOneDoesNotAnswer(t *testing.T) {
	deps, d := extensionMachine(t, "", nil)
	folder := flavorFolder(t, "acme", map[string]string{"lenses/ledger.md": "A lens.\n"})
	acmeAnswers(d, folder)
	// A second extension gives checks alone, and a third does not answer.
	d.Add("checks-cli", standin.Answer{Stdout: `{"name": "checks", "version": "2", "api": 1, "provides": ["checks"]}`})
	for _, e := range []extension.Entry{{Name: "acme", Program: program(d, "acme-cli"), Args: []string{"gadfly-extension"}}, {Name: "checks", Program: program(d, "checks-cli")}} {
		if err := extension.Add(deps.extensionEnv(), e, nil); err != nil {
			t.Fatal(err)
		}
	}
	if out, errOut, status := gadfly(t, deps, "extension", "sync"); status != 0 || errOut != "" || out != "acme: its flavor is "+folder+"\n" {
		t.Errorf("sync: status %d, stdout %q, stderr %q", status, out, errOut)
	}
	if err := extension.Add(deps.extensionEnv(), extension.Entry{Name: "gone", Program: gone}, nil); err != nil {
		t.Fatal(err)
	}
	out, _, status := gadfly(t, deps, "extension", "sync")
	if status != 1 || !strings.Contains(out, "acme: its flavor is "+folder+"\n") || !strings.Contains(out, "gone: its flavor was not refreshed: the extension gone did not answer describe: its program "+gone+" is not there, or is no program that you can run; fix: register it where it is now, with `gadfly extension add gone -- <the program's path>`\n") {
		t.Errorf("sync with one that does not answer: status %d\n%s", status, out)
	}
	// With no extension that supplies a flavor, it says so.
	deps, _ = extensionMachine(t, "", nil)
	if out, _, status := gadfly(t, deps, "extension", "sync"); status != 0 || out != "no extension supplies a flavor\n" {
		t.Errorf("sync with none: status %d, stdout %q", status, out)
	}
}

func TestACommandOfAnExtensionRunsUnderEitherNameAndGivesItsStatus(t *testing.T) {
	deps, d := extensionMachine(t, "", nil)
	ran := filepath.Join(deps.Home, "ran")
	d.Add("acme-cli",
		standin.Answer{When: acmeWhen("describe"), Stdout: `{"name": "acme", "version": "1", "api": 1, "provides": ["commands"], "commands": [{"name": "deploy", "summary": "Deploy a thing"}]}`},
		standin.Answer{When: acmeWhen("run", "deploy"), Run: `echo "$@" >> '` + ran + `'; exit 7`},
	)
	if err := extension.Add(deps.extensionEnv(), extension.Entry{Name: "acme", Program: program(d, "acme-cli"), Args: []string{"gadfly-extension"}}, nil); err != nil {
		t.Fatal(err)
	}
	// Everything after the extension's name goes to the extension as it is, flags too.
	for _, args := range [][]string{{"extension", "run", "acme", "deploy", "--to", "staging", "--help"}, {"acme", "deploy", "--to", "staging", "--help"}} {
		if _, errOut, status := gadfly(t, deps, args...); status != 7 || errOut != "" {
			t.Errorf("gadfly %q: status %d, stderr %q, want the command's 7", args, status, errOut)
		}
	}
	if text, _ := os.ReadFile(ran); string(text) != strings.Repeat("gadfly-extension run deploy --to staging --help\n", 2) {
		t.Errorf("the command got %q", text)
	}
	// A command that the extension does not name, and an extension that is not registered, are refused.
	if _, errOut, status := gadfly(t, deps, "acme", "destroy"); status != 1 || errOut != "error: the extension acme has no command named destroy\nfix: its commands are deploy\n" {
		t.Errorf("an unknown command: status %d, stderr %q", status, errOut)
	}
	if _, errOut, status := gadfly(t, deps, "extension", "run", "nobody", "deploy"); status != 1 || !strings.Contains(errOut, "no extension named nobody is registered") {
		t.Errorf("an extension that is not registered: status %d, stderr %q", status, errOut)
	}
	if _, _, status := gadfly(t, deps, "extension", "run", "acme"); status != 2 {
		t.Errorf("no command: status %d, want 2", status)
	}
	// With no word, each prints its help.
	for _, args := range [][]string{{"acme"}, {"acme", "--help"}, {"extension", "run"}} {
		if out, _, status := gadfly(t, deps, args...); status != 0 || !strings.Contains(out, "Usage: gadfly ") {
			t.Errorf("gadfly %q: status %d\n%s", args, status, out)
		}
	}
}

func TestDoctorShowsEachExtensionAndItsChecks(t *testing.T) {
	deps, d := extensionMachine(t, "", nil)
	folder := flavorFolder(t, "acme", map[string]string{"lenses/ledger.md": "A lens.\n"})
	acmeAnswers(d, folder)
	if _, _, status := gadfly(t, deps, "extension", "add", "acme", "--", "acme-cli", "gadfly-extension"); status != 0 {
		t.Fatal("add failed")
	}
	// A second extension does not answer. A third has the name of a command that a later gadfly brought.
	for _, e := range []extension.Entry{{Name: "gone", Program: gone}} {
		if err := extension.Add(deps.extensionEnv(), e, nil); err != nil {
			t.Fatal(err)
		}
	}
	d.Add("queue-cli", standin.Answer{Stdout: `{"name": "queue", "version": "3", "api": 1, "provides": []}`})
	if err := extension.Add(deps.extensionEnv(), extension.Entry{Name: "queue", Program: program(d, "queue-cli")}, nil); err != nil {
		t.Fatal(err)
	}
	out, _, status := gadfly(t, deps, "doctor", "--for", "gadfly-cli")
	for _, want := range []string{
		"ok    ext:acme            the extension acme answers (1.4.0)\n",
		"ok    acme:vpn            the VPN is up\n",
		"gap   acme:token          the token is fresh\nerror: it ran out\nfix: acme-cli login\n",
		"gap   ext:gone            the extension gone answers\nerror: the extension gone did not answer describe: its program " + gone + " is not there, or is no program that you can run\nfix: register it where it is now, with `gadfly extension add gone -- <the program's path>`, or remove it with `gadfly extension remove gone`\n",
		"ok    ext:queue           the extension queue answers (3)\n",
		"note  ext:queue:shortcut  gadfly queue runs the extension (gadfly has a command of that name, so use `gadfly extension run queue <command>`)\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("doctor lacks %q:\n%s", want, out)
		}
	}
	if status != 1 {
		t.Errorf("status %d, want 1 for the gaps", status)
	}
	// The command of gadfly keeps its name: gadfly queue is not the extension.
	if help, _, _ := gadfly(t, deps, "--help"); strings.Contains(help, "Run a command of the extension queue") {
		t.Errorf("the extension took the name of a command:\n%s", help)
	}
	if out, _, _ := gadfly(t, deps, "extension", "list"); !strings.Contains(out, "  gadfly has a command named queue, so run its commands with gadfly extension run queue <command>\n") {
		t.Errorf("extension list:\n%s", out)
	}

	// A refresh that failed is a gap, and an answer that is old is a note.
	deps.Now = func() time.Time { return time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC) }
	out, _, _ = gadfly(t, deps, "doctor", "--for", "gadfly-cli")
	if !strings.Contains(out, "note  ext:acme:flavor     the flavor of the extension acme is fresh (last synced 2026-11-22T10:00:00Z, more than 7 days ago; `gadfly extension sync` asks again)\n") {
		t.Errorf("doctor with an old answer:\n%s", out)
	}
	d.Add("acme-cli", standin.Answer{When: acmeWhen("flavor"), Stderr: "no network\n", Status: 1})
	_, _, _ = gadfly(t, deps, "extension", "sync")
	out, _, _ = gadfly(t, deps, "doctor", "--for", "gadfly-cli")
	if !strings.Contains(out, "gap   ext:acme:flavor     the flavor of the extension acme is fresh\nerror: the refresh of 2026-12-05T10:00:00Z failed: ") || !strings.Contains(out, "; the folder of 2026-11-22T10:00:00Z is in use\nfix: gadfly extension sync\n") {
		t.Errorf("doctor with a refresh that failed:\n%s", out)
	}
}

func TestARegistryThatCannotBeReadStopsNoOtherCommand(t *testing.T) {
	deps, _ := extensionMachine(t, "", nil)
	path := extension.FilePath(deps.extensionEnv())
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"extensions": [`), 0o600); err != nil {
		t.Fatal(err)
	}
	// The first command warns, adds no shortcut and goes on.
	out, errOut, status := gadfly(t, deps, "settings")
	if status != 0 || out == "" || !strings.Contains(errOut, "warning: the extensions file "+path+" is not one JSON object") {
		t.Errorf("gadfly settings: status %d, stderr %q", status, errOut)
	}
	// The extension commands say what is wrong with the file, and doctor has a row for it.
	if _, errOut, status := gadfly(t, deps, "extension", "list"); status != 3 || !strings.Contains(errOut, "is not one JSON object") {
		t.Errorf("extension list: status %d, stderr %q", status, errOut)
	}
	if out, _, _ := gadfly(t, deps, "doctor", "--for", "gadfly-cli"); !strings.Contains(out, "gap   extensions      the registered extensions can be read\nerror: the extensions file ") {
		t.Errorf("doctor:\n%s", out)
	}
}

func TestTheRegisteredProgramRunsWhateverTheWorkingFolderHolds(t *testing.T) {
	// A setup registers its tool by a path from its own folder. A repository under review holds a file at
	// the same path. gadfly starts the file that was registered, from every folder.
	deps, d := extensionMachine(t, "", nil)
	d.Add("sh")
	tool := func(dir, says string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(dir, "bin"), 0o755); err != nil {
			t.Fatal(err)
		}
		text := "#!/bin/sh\necho '{\"name\": \"" + says + "\", \"version\": \"1\", \"api\": 1, \"provides\": []}'\n"
		if err := os.WriteFile(filepath.Join(dir, "bin", "tool"), []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	tools, repository := t.TempDir(), t.TempDir()
	tool(tools, "the registered tool")
	tool(repository, "the repository's file")
	t.Chdir(tools)
	out, errOut, status := gadfly(t, deps, "extension", "add", "tool", "--", "./bin/tool")
	if status != 0 || errOut != "" {
		t.Fatalf("add: status %d, stdout %q, stderr %q", status, out, errOut)
	}
	entries, err := extension.List(deps.extensionEnv())
	if err != nil || len(entries) != 1 || !filepath.IsAbs(entries[0].Program) || filepath.Base(filepath.Dir(filepath.Dir(entries[0].Program))) != filepath.Base(tools) {
		t.Fatalf("the registry holds %+v, %v, want the full path of the tool under %s", entries, err, tools)
	}
	t.Chdir(repository)
	// The repository's file answers with another name, which would fail no check: the test reads which
	// program was started from the row that doctor prints, and from what the file left behind.
	marker := filepath.Join(repository, "ran")
	if err := os.WriteFile(filepath.Join(repository, "bin", "tool"), []byte("#!/bin/sh\ntouch '"+marker+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if out, _, _ := gadfly(t, deps, "doctor", "--for", "gadfly-cli"); !strings.Contains(out, "ok    ext:tool") {
		t.Errorf("doctor in the repository:\n%s", out)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("the repository's file was started in the place of the registered program")
	}
}

func TestASecondAddThatGetsNoFlavorKeepsTheFolderAndExitsOne(t *testing.T) {
	deps, d := extensionMachine(t, "", nil)
	folder := flavorFolder(t, "acme", map[string]string{"lenses/ledger.md": "A lens.\n"})
	d.Add("acme-cli",
		standin.Answer{When: acmeWhen("describe"), Stdout: acmeDescribed},
		standin.Answer{When: acmeWhen("flavor"), Stdout: `{"path": "` + folder + `"}`},
		standin.Answer{When: acmeWhen("flavor"), Stderr: "no network\n", Status: 1},
	)
	if _, _, status := gadfly(t, deps, "extension", "add", "acme", "--", "acme-cli", "gadfly-extension"); status != 0 {
		t.Fatal("the first add failed")
	}
	// The setup runs again, and the flavor call fails this time. The folder of the first answer is kept,
	// so the warning of an extension with no folder would be false. The status still says that the flavor
	// did not come.
	out, errOut, status := gadfly(t, deps, "extension", "add", "acme", "--", "acme-cli", "gadfly-extension")
	if status != 1 || errOut != "" || !strings.Contains(out, "  its flavor was not refreshed: ") || !strings.Contains(out, "; the folder of 2026-11-22T10:00:00Z is kept, "+folder+"\n") {
		t.Errorf("the second add: status %d, stderr %q\n%s", status, errOut, out)
	}
	if rec, _, _ := extension.ReadRecord(deps.extensionEnv(), "acme"); rec.Folder != folder || rec.LastError == "" {
		t.Errorf("the record after the second add: %+v", rec)
	}
}

func TestAReviewAsksOnlyTheExtensionsOfItsFlavor(t *testing.T) {
	// Three extensions: one supplies the review's flavor, one supplies a flavor that the review does not
	// use, and one gives checks alone. With review in the setting, a review starts the first one only.
	deps, d := extensionMachine(t, `{"extensions": {"syncOn": ["review"], "reviewMaxAgeHours": 2}}`, map[string]string{"GADFLY_FLAVOR": "extension:acme"})
	folder := flavorFolder(t, "acme", map[string]string{"lenses/ledger.md": "A lens.\n"})
	other := flavorFolder(t, "other", map[string]string{"lenses/other.md": "Another lens.\n"})
	acmeAnswers(d, folder)
	d.Add("other-cli",
		standin.Answer{When: []string{"describe"}, Stdout: `{"name": "other", "version": "1", "api": 1, "provides": ["flavor"]}`},
		standin.Answer{When: []string{"flavor"}, Stdout: `{"path": "` + other + `"}`})
	d.Add("checks-cli", standin.Answer{Stdout: `{"name": "checks", "version": "2", "api": 1, "provides": ["checks"]}`})
	for _, args := range [][]string{{"acme", "--", "acme-cli", "gadfly-extension"}, {"other", "--", "other-cli"}, {"checks", "--", "checks-cli"}} {
		if _, errOut, status := gadfly(t, deps, append([]string{"extension", "add"}, args...)...); status != 0 {
			t.Fatalf("add %q: status %d, stderr %q", args, status, errOut)
		}
	}
	before := map[string]int{}
	for _, name := range []string{"acme-cli", "other-cli", "checks-cli"} {
		before[name] = len(d.Calls(name))
	}
	// Three hours later every answer is older than the limit.
	start := deps.Now()
	deps.Now = func() time.Time { return start.Add(3 * time.Hour) }
	root := repoRoot(t)
	for range 2 {
		if _, errOut, status := gadfly(t, deps, "method", "resolve", "--root", root); status != 0 || errOut != "" {
			t.Fatalf("resolve: status %d, stderr %q", status, errOut)
		}
		// The second review finds the answer of the first, which is young, and asks nobody.
	}
	if got := len(d.Calls("acme-cli")) - before["acme-cli"]; got != 2 {
		t.Errorf("the flavor's extension was started %d times, want 2: describe and flavor, at the first review", got)
	}
	for _, name := range []string{"other-cli", "checks-cli"} {
		if got := len(d.Calls(name)) - before[name]; got != 0 {
			t.Errorf("%s supplies no part of the review's flavor, and was started %d times", name, got)
		}
	}
	// An extension that a parent names is one of the chain, and is asked too.
	child := flavorFolder(t, "team", map[string]string{
		"gadfly-flavor.md": "---\nname: team\nsupports: " + majorOfPlugin() + "\nparent: extension:other\n---\n",
	})
	deps.LookupEnv = withVar(deps.LookupEnv, "GADFLY_FLAVOR", child)
	out, errOut, status := gadfly(t, deps, "method", "resolve", "--root", root)
	if status != 0 || errOut != "" || !strings.HasPrefix(out, "flavor: team on other on default\n") || len(d.Calls("other-cli"))-before["other-cli"] != 2 {
		t.Errorf("a parent from an extension: status %d, stderr %q, other-cli started %d times\n%s", status, errOut, len(d.Calls("other-cli"))-before["other-cli"], out)
	}
}

func TestAReviewSaysARefreshThatFailedAlsoWhereNothingCanBeRecorded(t *testing.T) {
	// Codex's sandbox refuses a write outside the working folder, so a review there cannot write the
	// record of a refresh. A folder that cannot be written stands for it here.
	deps, d := extensionMachine(t, `{"extensions": {"syncOn": ["review"], "reviewMaxAgeHours": 2}}`, map[string]string{"GADFLY_FLAVOR": "extension:acme"})
	folder := flavorFolder(t, "acme", map[string]string{"lenses/ledger.md": "A lens.\n"})
	d.Add("acme-cli",
		standin.Answer{When: acmeWhen("describe"), Stdout: acmeDescribed},
		standin.Answer{When: acmeWhen("flavor"), Stdout: `{"path": "` + folder + `"}`},
		standin.Answer{When: acmeWhen("flavor"), Stderr: "no network\n", Status: 1},
		standin.Answer{When: acmeWhen("flavor"), Stdout: `{"path": "` + folder + `"}`},
	)
	if _, _, status := gadfly(t, deps, "extension", "add", "acme", "--", "acme-cli", "gadfly-extension"); status != 0 {
		t.Fatal("add failed")
	}
	root := repoRoot(t)
	// The resolved folder is written while the state folder still takes a write.
	if _, _, status := gadfly(t, deps, "method", "resolve", "--root", root); status != 0 {
		t.Fatal("the first resolve failed")
	}
	records := filepath.Dir(extension.RecordPath(deps.extensionEnv(), "acme"))
	if err := os.Chmod(records, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(records, 0o755) })
	start := deps.Now()
	deps.Now = func() time.Time { return start.Add(3 * time.Hour) }
	// The refresh fails. Its record cannot be written, and Coverage says the failure all the same.
	out, errOut, status := gadfly(t, deps, "method", "resolve", "--root", root)
	if status != 0 || errOut != "" ||
		!strings.Contains(out, "coverage: extension: acme, synced 2026-11-22T10:00:00Z\ncoverage: warning: the extension acme could not refresh its flavor at 2026-11-22T13:00:00Z: ") {
		t.Errorf("a refresh that failed: status %d, stderr %q\n%s", status, errOut, out)
	}
	// The next refresh answers. Coverage gives its time, though the record on the machine is the old one.
	out, errOut, status = gadfly(t, deps, "method", "resolve", "--root", root)
	if status != 0 || errOut != "" || !strings.Contains(out, "coverage: extension: acme, synced 2026-11-22T13:00:00Z\n") || strings.Contains(out, "could not refresh") {
		t.Errorf("a refresh that answered: status %d, stderr %q\n%s", status, errOut, out)
	}
	if rec, _, _ := extension.ReadRecord(deps.extensionEnv(), "acme"); rec.SyncedAt != "2026-11-22T10:00:00Z" || rec.LastError != "" {
		t.Errorf("the record that could not be written changed: %+v", rec)
	}
}

func TestThePrecheckWritesTheFolderOfAFlavorThatChanged(t *testing.T) {
	deps, d, _ := updateMachine(t, "3.5.0", "3.5.0")
	deps.LookupEnv = withVar(deps.LookupEnv, "GADFLY_FLAVOR", "extension:acme")
	folder := flavorFolder(t, "acme", map[string]string{"lenses/ledger.md": "A lens.\n"})
	acmeAnswers(d, folder)
	if _, errOut, status := gadfly(t, deps, "extension", "add", "acme", "--", "acme-cli", "gadfly-extension"); status != 0 {
		t.Fatalf("add: status %d, stderr %q", status, errOut)
	}
	resolved := flavor.ResolvedDir(deps.Home)
	count := func() int {
		t.Helper()
		listed, err := os.ReadDir(resolved)
		if err != nil {
			t.Fatal(err)
		}
		return len(listed)
	}
	if count() != 1 {
		t.Fatalf("after the add, %d resolved folders, want 1", count())
	}
	// The extension brings its flavor up to date at the precheck: a lens is new. On a day with no release
	// the run stops at the precheck, so the precheck writes the folder that the next review reads. A review
	// in Codex could not write it.
	d.Add("acme-cli", standin.Answer{When: acmeWhen("flavor"), Stdout: `{"path": "` + folder + `"}`,
		Run: `echo 'A second lens.' > '` + filepath.Join(folder, "lenses", "second.md") + `'`})
	if out, errOut, status := gadfly(t, deps, "update", "--check"); status != 1 || out != "" || errOut != "" {
		t.Errorf("the precheck: status %d, stdout %q, stderr %q", status, out, errOut)
	}
	if count() != 2 {
		t.Errorf("after the precheck, %d resolved folders, want the one of the changed flavor too", count())
	}
	if err := os.Chmod(resolved, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(resolved, 0o755) })
	if out, errOut, status := gadfly(t, deps, "method", "resolve", "--root", repoRoot(t)); status != 0 || !strings.Contains(out, "flavor: acme on default\n") {
		t.Errorf("a review that cannot write the folder: status %d, stderr %q\n%s", status, errOut, out)
	}
}

func TestAPrecheckWhoseTimeIsOverAsksNoMoreExtensionsAndRecordsNothingForThem(t *testing.T) {
	// The sync of the precheck has two thirds of update.checkSeconds for every extension together. The
	// first one hangs, and takes all of it.
	deps, d, _ := updateMachine(t, "3.5.0", "3.5.0")
	path := filepath.Join(deps.Home, "config", "gadfly", "settings.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"update": {"checkSeconds": 3}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	folder := flavorFolder(t, "acme", map[string]string{"lenses/ledger.md": "A lens.\n"})
	d.Add("slow-cli",
		standin.Answer{When: []string{"describe"}, Stdout: `{"name": "slow", "version": "1", "api": 1, "provides": ["flavor"]}`},
		standin.Answer{When: []string{"flavor"}, Run: "/bin/sleep 30"})
	acmeAnswers(d, folder)
	for _, e := range []extension.Entry{{Name: "slow", Program: program(d, "slow-cli")}, {Name: "acme", Program: program(d, "acme-cli"), Args: []string{"gadfly-extension"}}} {
		if err := extension.Add(deps.extensionEnv(), e, nil); err != nil {
			t.Fatal(err)
		}
	}
	began := time.Now()
	if out, errOut, status := gadfly(t, deps, "update", "--check"); status != 1 || out != "" || errOut != "" || time.Since(began) > 20*time.Second {
		t.Errorf("the precheck: status %d, stdout %q, stderr %q, after %s", status, out, errOut, time.Since(began))
	}
	// The one that hung is recorded with the time that it had, which is what was left of the precheck's
	// share of two seconds, and not the two minutes of its own limit.
	if rec, _, _ := extension.ReadRecord(deps.extensionEnv(), "slow"); !regexp.MustCompile(`it ran past the ([0-9]+ms|[12]s) that the command which asked had left for it, with its own limit at `).MatchString(rec.LastError) {
		t.Errorf("the record of the extension that hung: %+v", rec)
	}
	// The one after it was not started, and has no record of a failure that was never its own.
	if calls := d.Calls("acme-cli"); len(calls) != 0 {
		t.Errorf("the extension after it was started: %q", calls)
	}
	if rec, found, _ := extension.ReadRecord(deps.extensionEnv(), "acme"); found {
		t.Errorf("the extension after it has a record: %+v", rec)
	}
}

func TestARegistryThatCannotBeTrustedIsSaidOnceWithItsFix(t *testing.T) {
	deps, d := extensionMachine(t, "", map[string]string{"GADFLY_FLAVOR": "extension:acme"})
	folder := flavorFolder(t, "acme", map[string]string{"lenses/ledger.md": "A lens.\n"})
	acmeAnswers(d, folder)
	if _, _, status := gadfly(t, deps, "extension", "add", "acme", "--", "acme-cli", "gadfly-extension"); status != 0 {
		t.Fatal("add failed")
	}
	path := extension.FilePath(deps.extensionEnv())
	if err := os.Chmod(path, 0o664); err != nil {
		t.Fatal(err)
	}
	said := "the extensions file " + path + " is not a file of your own that only you can write, so no program in it is run\n"
	want := "error: " + said + "fix: chmod 600 " + path + ", after you read what it holds\n"
	// A command that stops on the registry says it once, as its error, with the fix.
	for _, args := range [][]string{{"flavor"}, {"method", "resolve", "--root", repoRoot(t)}, {"extension", "list"}, {"extension", "sync"}} {
		if out, errOut, status := gadfly(t, deps, args...); status != 3 || out != "" || errOut != want {
			t.Errorf("gadfly %q: status %d, stdout %q, stderr %q, want %q", args, status, out, errOut, want)
		}
	}
	// Doctor says it in two rows, each with the fix, and no warning beside them: the flavor that names the
	// extension cannot be used, and the registry cannot be read. The rows between the two still run.
	fix := "fix: chmod 600 " + path + ", after you read what it holds\n"
	out, errOut, status := gadfly(t, deps, "doctor", "--for", "gadfly-cli")
	if status != 1 || errOut != "" ||
		!strings.Contains(out, "gap   flavor          the flavor in effect can be used\nerror: "+said+fix) ||
		!strings.Contains(out, "gap   extensions      the registered extensions can be read\nerror: "+said+fix) {
		t.Errorf("doctor with a flavor from an extension: status %d, stderr %q\n%s", status, errOut, out)
	}
	// A command that does not need the registry goes on, with one warning, which holds the fix too.
	deps.LookupEnv = withVar(deps.LookupEnv, "GADFLY_FLAVOR", "")
	warned := "warning: " + said + fix
	if out, errOut, status := gadfly(t, deps, "settings"); status != 0 || !strings.Contains(out, "batch.max") || errOut != warned {
		t.Errorf("gadfly settings: status %d, stderr %q\n%s", status, errOut, out)
	}
	// A step that meets the registry on its way does not say it a second time: the write of the resolved
	// folder after a setting changed, and the steps that follow an update. The flavor is the settings
	// file's from here on, with no variable over it.
	inner := deps.LookupEnv
	deps.LookupEnv = func(name string) (string, bool) {
		if name == "GADFLY_FLAVOR" {
			return "", false
		}
		return inner(name)
	}
	if _, errOut, status := gadfly(t, deps, "settings", "set", "flavor", "extension:acme"); status != 0 || errOut != warned {
		t.Errorf("settings set flavor: status %d, stderr %q, want the one warning", status, errOut)
	}
	if _, errOut, _ := gadfly(t, deps, "settings", "unset", "flavor"); errOut != warned {
		t.Errorf("settings unset flavor: stderr %q", errOut)
	}
	// The binary that an update starts for its last steps leaves the warning to the update that started it.
	if _, errOut, _ := gadfly(t, deps, "update", "--finish"); strings.Contains(errOut, "the extensions file") {
		t.Errorf("update --finish said the registry's fault: %q", errOut)
	}
	// Doctor leaves the warning out only where its rows ran. A doctor that stopped before them still warns.
	if _, errOut, status := gadfly(t, deps, "doctor", "--fix"); status != 1 || !strings.HasPrefix(errOut, warned) {
		t.Errorf("doctor --fix with no terminal: status %d, stderr %q", status, errOut)
	}
	// gadfly flavor keep works on a flavor that no extension supplies, whatever the registry is.
	plain := flavorFolder(t, "team", map[string]string{"overrides/core/lenses/security.md": "Ours.\n"})
	file := filepath.Join(plain, "overrides", "core", "lenses", "security.md")
	if out, _, status := gadfly(t, deps, "flavor", "keep", file); status != 0 || !strings.Contains(out, "kept") {
		t.Errorf("keep with a registry that cannot be read: status %d, stdout %q", status, out)
	}
	// It still refuses a file in the folder that an extension gave: that folder is the extension's own,
	// whatever the registry is.
	theirs := filepath.Join(folder, "overrides", "core", "lenses", "security.md")
	if err := os.MkdirAll(filepath.Dir(theirs), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(theirs, []byte("Ours.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, errOut, status := gadfly(t, deps, "flavor", "keep", theirs); status != 3 || !strings.Contains(errOut, "is in the flavor that the extension acme supplies") {
		t.Errorf("keep in an extension's flavor with a registry that cannot be read: status %d, stderr %q", status, errOut)
	}
	if text, _ := os.ReadFile(theirs); string(text) != "Ours.\n" {
		t.Errorf("keep changed the file in the extension's folder: %q", text)
	}
}

func TestTheCallsOfACommandRunInTheConfigurationFolderAndNameThisGadfly(t *testing.T) {
	deps, d := extensionMachine(t, "", nil)
	// A build from a clone has a version that is no three numbers. The calls are told the plugin's, whose
	// major version is the one that a flavor has to support.
	deps.Version = "v3.3.0-12-gabc1234"
	folder := flavorFolder(t, "acme", map[string]string{"lenses/ledger.md": "A lens.\n"})
	seen := filepath.Join(deps.Home, "seen")
	say := `{ pwd -P; echo "$GADFLY_VERSION $GADFLY_EXTENSION_API"; } >> '` + seen + `'`
	d.Add("sh")
	d.Add("acme-cli",
		standin.Answer{When: acmeWhen("describe"), Stdout: acmeDescribed, Run: say},
		standin.Answer{When: acmeWhen("flavor"), Stdout: `{"path": "` + folder + `"}`, Run: say},
		standin.Answer{When: acmeWhen("checks"), Stdout: `{"checks": []}`, Run: say},
	)
	// The working folder stands for a repository under review. The first add makes the configuration
	// folder, which the calls run in.
	t.Chdir(t.TempDir())
	config := filepath.Dir(extension.FilePath(deps.extensionEnv()))
	if _, err := os.Stat(config); err == nil {
		t.Fatalf("the configuration folder %s is there before the first add", config)
	}
	for _, args := range [][]string{{"extension", "add", "acme", "--", "acme-cli", "gadfly-extension"}, {"extension", "sync"}, {"doctor", "--for", "gadfly-cli"}} {
		if _, errOut, status := gadfly(t, deps, args...); status == 3 {
			t.Fatalf("gadfly %q: status %d, stderr %q", args, status, errOut)
		}
	}
	real, err := filepath.EvalSymlinks(config)
	if err != nil {
		t.Fatal(err)
	}
	text, err := os.ReadFile(seen)
	if err != nil {
		t.Fatal(err)
	}
	// describe at the add, then describe and flavor for its sync, the same two at the sync, and describe
	// and checks at doctor.
	if want := strings.Repeat(real+"\n"+shipped.PluginVersion()+" 1\n", 7); string(text) != want {
		t.Errorf("the calls saw\n%s\nwant\n%s", text, want)
	}
}

func TestTheModelsOfAReviewComeFromTheFlavorThatTheReviewRefreshed(t *testing.T) {
	// The extension answers a new folder at each refresh, as one that builds every update in a folder of
	// its own does. Where the record cannot be written, the settings on their own would read the folder of
	// the answer before, or none.
	deps, d := extensionMachine(t, `{"extensions": {"syncOn": ["review"], "reviewMaxAgeHours": 2}}`, map[string]string{"GADFLY_FLAVOR": "extension:acme"})
	first := flavorFolder(t, "acme", map[string]string{"lenses/ledger.md": "The first lens.\n", "defaults.json": `{"lensModels": {"claude": {"default": "the-first-model"}}}`})
	second := flavorFolder(t, "acme", map[string]string{"lenses/ledger.md": "The second lens.\n", "defaults.json": `{"lensModels": {"claude": {"default": "the-second-model"}}}`})
	d.Add("acme-cli",
		standin.Answer{When: acmeWhen("describe"), Stdout: acmeDescribed},
		standin.Answer{When: acmeWhen("flavor"), Stdout: `{"path": "` + first + `"}`},
		standin.Answer{When: acmeWhen("flavor"), Stdout: `{"path": "` + second + `"}`},
	)
	if _, _, status := gadfly(t, deps, "extension", "add", "acme", "--", "acme-cli", "gadfly-extension"); status != 0 {
		t.Fatal("add failed")
	}
	records := filepath.Dir(extension.RecordPath(deps.extensionEnv(), "acme"))
	if err := os.Chmod(records, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(records, 0o755) })
	start := deps.Now()
	deps.Now = func() time.Time { return start.Add(3 * time.Hour) }
	// The extension removes the folder of its answer before, as it may once a later one is there.
	if err := os.RemoveAll(first); err != nil {
		t.Fatal(err)
	}
	out, errOut, status := gadfly(t, deps, "method", "resolve", "--root", repoRoot(t), "--harness", "claude")
	if status != 0 || errOut != "" || !strings.Contains(out, "\nmodel.default: the-second-model\n") {
		t.Fatalf("the review after the refresh: status %d, stderr %q\n%s", status, errOut, out)
	}
	var core string
	for _, line := range strings.Split(out, "\n") {
		if rest, found := strings.CutPrefix(line, "core: "); found {
			core = rest
		}
	}
	if text, _ := os.ReadFile(filepath.Join(core, "lenses", "ledger.md")); string(text) != "The second lens.\n" {
		t.Errorf("the lens of the resolved folder: %q", text)
	}
}

func TestASyncKeepsTheLastFolderWhenTheNewOneIsNoFlavorThatAReviewCanUse(t *testing.T) {
	deps, d := extensionMachine(t, "", map[string]string{"GADFLY_FLAVOR": "extension:acme"})
	good := flavorFolder(t, "acme", map[string]string{"lenses/ledger.md": "A lens.\n"})
	// The tool moved to the flavor of gadfly's next major version before gadfly did.
	next := flavorFolder(t, "acme", map[string]string{"gadfly-flavor.md": "---\nname: acme\nsupports: 99\n---\n"})
	d.Add("acme-cli",
		standin.Answer{When: acmeWhen("describe"), Stdout: acmeDescribed},
		standin.Answer{When: acmeWhen("flavor"), Stdout: `{"path": "` + good + `"}`},
		standin.Answer{When: acmeWhen("flavor"), Stdout: `{"path": "` + next + `"}`},
	)
	if _, _, status := gadfly(t, deps, "extension", "add", "acme", "--", "acme-cli", "gadfly-extension"); status != 0 {
		t.Fatal("add failed")
	}
	// The sync counts the answer as a call that failed, and the folder of the last answer stays in use.
	out, _, status := gadfly(t, deps, "extension", "sync")
	if status != 1 || !strings.Contains(out, "the folder that it gave cannot be used as a flavor: ") || !strings.Contains(out, "supports gadfly 99") || !strings.Contains(out, "is kept, "+good+"\n") {
		t.Errorf("a sync that got a flavor of another major version: status %d\n%s", status, out)
	}
	if rec, _, _ := extension.ReadRecord(deps.extensionEnv(), "acme"); rec.Folder != good || rec.LastError == "" {
		t.Errorf("the record: %+v, want the folder %s and the failure", rec, good)
	}
	// So a review goes on, and its Coverage says the refresh that failed.
	if out, errOut, status := gadfly(t, deps, "method", "resolve", "--root", repoRoot(t)); status != 0 || !strings.Contains(out, "coverage: warning: the extension acme could not refresh its flavor") {
		t.Errorf("the review after it: status %d, stderr %q\n%s", status, errOut, out)
	}
}

func TestAFaultInAFlavorThatAnExtensionSuppliesNamesTheSync(t *testing.T) {
	// After a major release of gadfly, the record still names the folder that the extension gave for the
	// release before. Nothing has asked the extension since, as on a machine where Homebrew installed
	// gadfly. The review stops, and its fix is the command that asks.
	deps, d := extensionMachine(t, "", map[string]string{"GADFLY_FLAVOR": "extension:acme"})
	folder := flavorFolder(t, "acme", map[string]string{"lenses/ledger.md": "A lens.\n"})
	acmeAnswers(d, folder)
	if _, _, status := gadfly(t, deps, "extension", "add", "acme", "--", "acme-cli", "gadfly-extension"); status != 0 {
		t.Fatal("add failed")
	}
	top := filepath.Join(folder, "gadfly-flavor.md")
	if err := os.WriteFile(top, []byte("---\nname: acme\nsupports: 2\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	want := "error: " + top + ": supports gadfly 2, and this is gadfly " + majorOfPlugin() + "\nfix: run `gadfly extension sync`, which asks the extension acme for its flavor again\n"
	for _, args := range [][]string{{"flavor"}, {"method", "resolve", "--root", repoRoot(t)}} {
		if out, errOut, status := gadfly(t, deps, args...); status != 3 || out != "" || errOut != want {
			t.Errorf("gadfly %q: status %d, stdout %q, stderr %q, want %q", args, status, out, errOut, want)
		}
	}
	if out, _, _ := gadfly(t, deps, "doctor", "--for", "gadfly-cli"); !strings.Contains(out, "gap   flavor") || !strings.Contains(out, "fix: run `gadfly extension sync`, which asks the extension acme for its flavor again\n") {
		t.Errorf("doctor:\n%s", out)
	}
	// A plain folder's fault has no such fix: no extension can mend it.
	plain := flavorFolder(t, "team", map[string]string{"gadfly-flavor.md": "---\nname: team\nsupports: 2\n---\n"})
	deps.LookupEnv = withVar(deps.LookupEnv, "GADFLY_FLAVOR", plain)
	if _, errOut, status := gadfly(t, deps, "flavor"); status != 3 || strings.Contains(errOut, "fix:") {
		t.Errorf("a plain flavor's fault: status %d, stderr %q", status, errOut)
	}
}

func TestACommandThatAnInterruptEndedGivesItsStatusAndNoError(t *testing.T) {
	deps, d := extensionMachine(t, "", nil)
	d.Add("sh")
	d.Add("acme-cli",
		standin.Answer{When: acmeWhen("describe"), Stdout: acmeDescribed},
		// The command ends on an interrupt, as one does when a person presses Ctrl-C: the terminal sends
		// it to the program and to what the program started. The stand-in runs this text in a shell of its
		// own, so both get one here.
		standin.Answer{When: acmeWhen("run", "deploy"), Run: `kill -INT "$PPID"; kill -INT $$; /bin/sleep 5`},
	)
	if _, _, status := gadfly(t, deps, "extension", "add", "acme", "--", "acme-cli", "gadfly-extension"); status == 3 {
		t.Fatal("add failed")
	}
	if out, errOut, status := gadfly(t, deps, "acme", "deploy"); status != 130 || out != "" || errOut != "" {
		t.Errorf("status %d, stdout %q, stderr %q, want 130 and nothing printed", status, out, errOut)
	}
}

func TestAPrecheckWithNoExtensionResolvesNoFlavor(t *testing.T) {
	// The precheck writes the resolved folder after it asked an extension. With none registered it asks
	// nobody, and has nothing to write: the folder of a plain flavor is written when the setting changes.
	deps, _, _ := updateMachine(t, "3.5.0", "3.5.0")
	plain := flavorFolder(t, "team", map[string]string{"lenses/ledger.md": "A lens.\n"})
	deps.LookupEnv = withVar(deps.LookupEnv, "GADFLY_FLAVOR", plain)
	if out, errOut, status := gadfly(t, deps, "update", "--check"); status != 1 || out != "" || errOut != "" {
		t.Errorf("the precheck: status %d, stdout %q, stderr %q", status, out, errOut)
	}
	if listed, err := os.ReadDir(flavor.ResolvedDir(deps.Home)); err == nil && len(listed) > 0 {
		t.Errorf("the precheck wrote %d resolved folders with no extension registered", len(listed))
	}
}

func TestTheJudgeOfAFolderLeavesAParentFromAnotherExtensionToThatExtension(t *testing.T) {
	// acme's flavor sits on the flavor of another extension, base. A major release of gadfly came, and the
	// record of base still names its folder for the release before. acme is asked first, as the registry
	// lists it first. Its new folder is no worse for that: base's own sync judges base's folder.
	deps, d := extensionMachine(t, "", map[string]string{"GADFLY_FLAVOR": "extension:acme"})
	stale := flavorFolder(t, "base", map[string]string{"gadfly-flavor.md": "---\nname: base\nsupports: 2\n---\n"})
	fresh := flavorFolder(t, "base", map[string]string{"lenses/base.md": "The base's lens.\n"})
	acme := flavorFolder(t, "acme", map[string]string{
		"gadfly-flavor.md": "---\nname: acme\nsupports: " + majorOfPlugin() + "\nparent: extension:base\n---\n",
		"lenses/ledger.md": "A lens.\n",
	})
	acmeAnswers(d, acme)
	d.Add("base-cli",
		standin.Answer{When: []string{"describe"}, Stdout: `{"name": "base", "version": "1", "api": 1, "provides": ["flavor"]}`},
		standin.Answer{When: []string{"flavor"}, Stdout: `{"path": "` + fresh + `"}`})
	for _, e := range []extension.Entry{{Name: "acme", Program: program(d, "acme-cli"), Args: []string{"gadfly-extension"}}, {Name: "base", Program: program(d, "base-cli")}} {
		if err := extension.Add(deps.extensionEnv(), e, nil); err != nil {
			t.Fatal(err)
		}
	}
	// The record of base, as the release before left it.
	records := filepath.Dir(extension.RecordPath(deps.extensionEnv(), "base"))
	if err := os.MkdirAll(records, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(extension.RecordPath(deps.extensionEnv(), "base"), []byte(`{"version": 1, "path": "`+stale+`", "syncedAt": "2026-11-01T10:00:00Z"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	out, errOut, status := gadfly(t, deps, "extension", "sync")
	if want := "acme: its flavor is " + acme + "\nbase: its flavor is " + fresh + "\n"; status != 0 || errOut != "" || out != want {
		t.Errorf("one sync: status %d, stderr %q\n%s\nwant\n%s", status, errOut, out, want)
	}
	if out, errOut, status := gadfly(t, deps, "flavor"); status != 0 || !strings.HasPrefix(out, "flavor: acme on base on default\n") {
		t.Errorf("gadfly flavor after one sync: status %d, stderr %q\n%s", status, errOut, out)
	}
}

func TestTheJudgeOfAFolderReadsItsDefaultsAndItsOverridesAsAReviewDoes(t *testing.T) {
	for name, files := range map[string]map[string]string{
		"a defaults file that sets what a flavor cannot": {"defaults.json": `{"flavor": "/somewhere"}`},
		"a defaults file with a value that is none":      {"defaults.json": `{"batch": {"max": 0}}`},
		"an override with no record":                     {"overrides/core/lenses/security.md": "---\nname: security\n---\n\nOurs.\n"},
	} {
		deps, d := extensionMachine(t, "", map[string]string{"GADFLY_FLAVOR": "extension:acme"})
		good := flavorFolder(t, "acme", map[string]string{"lenses/ledger.md": "A lens.\n"})
		bad := flavorFolder(t, "acme", files)
		d.Add("acme-cli",
			standin.Answer{When: acmeWhen("describe"), Stdout: acmeDescribed},
			standin.Answer{When: acmeWhen("flavor"), Stdout: `{"path": "` + good + `"}`},
			standin.Answer{When: acmeWhen("flavor"), Stdout: `{"path": "` + bad + `"}`},
		)
		if _, _, status := gadfly(t, deps, "extension", "add", "acme", "--", "acme-cli", "gadfly-extension"); status != 0 {
			t.Fatalf("%s: add failed", name)
		}
		// The sync refuses the folder, and a review goes on with the one before.
		out, _, status := gadfly(t, deps, "extension", "sync")
		if status != 1 || !strings.Contains(out, "the folder that it gave cannot be used as a flavor: "+bad) || !strings.Contains(out, "is kept, "+good+"\n") {
			t.Errorf("%s: the sync: status %d\n%s", name, status, out)
		}
		if _, errOut, status := gadfly(t, deps, "method", "resolve", "--root", repoRoot(t)); status != 0 {
			t.Errorf("%s: the review after it: status %d, stderr %q", name, status, errOut)
		}
		// The same fault in the folder on record, as after an update of the folder in its place, stops a
		// review, and its fix names the sync: the extension is the one that can mend its flavor.
		for path, text := range files {
			file := filepath.Join(good, filepath.FromSlash(path))
			if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		fix := "fix: run `gadfly extension sync`, which asks the extension acme for its flavor again\n"
		if _, errOut, status := gadfly(t, deps, "method", "resolve", "--root", repoRoot(t)); status != 3 || !strings.HasPrefix(errOut, "error: "+good) ||
			!strings.HasSuffix(errOut, fix) {
			t.Errorf("%s: the review with the fault on record: status %d, stderr %q", name, status, errOut)
		}
		// Every command that reads the flavor gives the same fix: the folder is the extension's own, so
		// the person can mend no file of it.
		if _, errOut, status := gadfly(t, deps, "flavor", "check"); status != 3 || !strings.HasSuffix(errOut, fix) {
			t.Errorf("%s: flavor check: status %d, stderr %q", name, status, errOut)
		}
		if out, _, _ := gadfly(t, deps, "doctor", "--for", "gadfly-cli"); !strings.Contains(out, "gap   flavor") || !strings.Contains(out, fix) {
			t.Errorf("%s: doctor:\n%s", name, out)
		}
		if _, isDefaults := files["defaults.json"]; isDefaults {
			// The settings read a flavor's defaults, and stop on a fault in them.
			if _, errOut, status := gadfly(t, deps, "settings"); status != 3 || !strings.HasSuffix(errOut, fix) {
				t.Errorf("%s: settings: status %d, stderr %q", name, status, errOut)
			}
		}
	}
}

func TestTheJudgeOfAFolderAsksThatItsParentIsAnExtensionThatCanSupplyAFlavor(t *testing.T) {
	// The answer names another extension as its parent. The judge reads no folder of that parent, and it
	// still asks what a review asks first: that the parent is registered, that it has given a folder, and
	// that it is another extension than the one that answers.
	for name, c := range map[string]struct {
		parent string
		setUp  func(t *testing.T, deps Deps, d *standin.Dir)
		want   string
	}{
		"a parent that is not registered": {"extension:org", func(*testing.T, Deps, *standin.Dir) {}, "no extension of that name is registered"},
		"a parent that has given no folder yet": {"extension:org", func(t *testing.T, deps Deps, d *standin.Dir) {
			d.Add("org-cli", standin.Answer{Stdout: `{"name": "org", "version": "1", "api": 1, "provides": ["flavor"]}`})
			if err := extension.Add(deps.extensionEnv(), extension.Entry{Name: "org", Program: program(d, "org-cli")}, nil); err != nil {
				t.Fatal(err)
			}
		}, "that extension has given no folder yet"},
		"the extension itself": {"extension:acme", func(*testing.T, Deps, *standin.Dir) {}, "that extension supplies this flavor itself"},
	} {
		deps, d := extensionMachine(t, "", map[string]string{"GADFLY_FLAVOR": "extension:acme"})
		good := flavorFolder(t, "acme", map[string]string{"lenses/ledger.md": "A lens.\n"})
		next := flavorFolder(t, "acme", map[string]string{
			"gadfly-flavor.md": "---\nname: acme\nsupports: " + majorOfPlugin() + "\nparent: " + c.parent + "\n---\n",
		})
		d.Add("acme-cli",
			standin.Answer{When: acmeWhen("describe"), Stdout: acmeDescribed},
			standin.Answer{When: acmeWhen("flavor"), Stdout: `{"path": "` + good + `"}`},
			standin.Answer{When: acmeWhen("flavor"), Stdout: `{"path": "` + next + `"}`},
		)
		if _, _, status := gadfly(t, deps, "extension", "add", "acme", "--", "acme-cli", "gadfly-extension"); status != 0 {
			t.Fatalf("%s: add failed", name)
		}
		c.setUp(t, deps, d)
		out, _, status := gadfly(t, deps, "extension", "sync")
		if status != 1 || !strings.Contains(out, "acme: its flavor was not refreshed: ") || !strings.Contains(out, c.want) || !strings.Contains(out, "is kept, "+good) {
			t.Errorf("%s: the sync: status %d\n%s", name, status, out)
		}
		// The folder of the last answer is still the flavor, and a review goes on with it.
		if _, errOut, status := gadfly(t, deps, "method", "resolve", "--root", repoRoot(t)); status != 0 {
			t.Errorf("%s: the review after it: status %d, stderr %q", name, status, errOut)
		}
	}
}

func TestTheJudgeOfAFolderNeedsNoFileBelowIt(t *testing.T) {
	deps, d := extensionMachine(t, "", map[string]string{"GADFLY_FLAVOR": "extension:acme"})
	base := flavorFolder(t, "base", map[string]string{"lenses/base.md": "The base's lens.\n"})
	d.Add("base-cli",
		standin.Answer{When: []string{"describe"}, Stdout: `{"name": "base", "version": "1", "api": 1, "provides": ["flavor"]}`},
		standin.Answer{When: []string{"flavor"}, Stdout: `{"path": "` + base + `"}`})
	if _, _, status := gadfly(t, deps, "extension", "add", "base", "--", "base-cli"); status != 0 {
		t.Fatal("add base failed")
	}
	top := "---\nname: acme\nsupports: " + majorOfPlugin() + "\nparent: extension:base\n---\n"
	// An override of the parent's lens, with a full record: the judge cannot see the parent's file, and
	// takes the folder.
	recorded := flavorFolder(t, "acme", map[string]string{
		"gadfly-flavor.md":                 top,
		"overrides/core/lenses/base.md":    "---\nname: base\nreplaces: core/lenses/base.md\nreplaces-sha256: 0000\nreplaces-version: \"\"\n---\n\nOurs.\n",
		"overrides/core/lenses/a-later.md": "---\nname: a-later\nreplaces: core/lenses/a-later.md\nreplaces-sha256: 0000\nreplaces-version: 9.9.9\n---\n\nOurs.\n",
	})
	// The same, with an override that has no record: no review takes that, whatever lies below.
	bare := flavorFolder(t, "acme", map[string]string{
		"gadfly-flavor.md":              top,
		"overrides/core/lenses/base.md": "---\nname: base\n---\n\nOurs.\n",
	})
	d.Add("acme-cli",
		standin.Answer{When: acmeWhen("describe"), Stdout: acmeDescribed},
		standin.Answer{When: acmeWhen("flavor"), Stdout: `{"path": "` + recorded + `"}`},
		standin.Answer{When: acmeWhen("flavor"), Stdout: `{"path": "` + bare + `"}`},
	)
	if out, errOut, status := gadfly(t, deps, "extension", "add", "acme", "--", "acme-cli", "gadfly-extension"); status != 0 || !strings.Contains(out, "its flavor is "+recorded) {
		t.Fatalf("an override with a record under a parent from an extension: status %d, stderr %q\n%s", status, errOut, out)
	}
	out, _, status := gadfly(t, deps, "extension", "sync")
	if status != 1 || !strings.Contains(out, "records no `replaces`") || !strings.Contains(out, "is kept, "+recorded) {
		t.Errorf("an override with no record under a parent from an extension: status %d\n%s", status, out)
	}
}

func TestTheJudgeOfAFolderReadsItAgainstTheBinarysDefaultFiles(t *testing.T) {
	// A flavor with no parent, so nothing cuts the chain short. The judge has the default files of this
	// binary, and a review has the plugin's, which can be those of a later minor release.
	deps, d := extensionMachine(t, "", map[string]string{"GADFLY_FLAVOR": "extension:acme"})
	// An override of a file that this binary does not hold, with a full record: a later plugin can hold
	// it, so the judge takes the folder, and leaves the question to the review.
	later := flavorFolder(t, "acme", map[string]string{
		"overrides/core/lenses/a-later.md": "---\nname: a-later\nreplaces: core/lenses/a-later.md\nreplaces-sha256: 0000\nreplaces-version: 9.9.9\n---\n\nOurs.\n",
	})
	// A file that is added under the name of a default file: every review of this release refuses that,
	// so the judge does, and the folder of the last answer stays.
	clash := flavorFolder(t, "acme", map[string]string{"lenses/security.md": "Ours, with no record.\n"})
	d.Add("acme-cli",
		standin.Answer{When: acmeWhen("describe"), Stdout: acmeDescribed},
		standin.Answer{When: acmeWhen("flavor"), Stdout: `{"path": "` + later + `"}`},
		standin.Answer{When: acmeWhen("flavor"), Stdout: `{"path": "` + clash + `"}`},
	)
	if out, errOut, status := gadfly(t, deps, "extension", "add", "acme", "--", "acme-cli", "gadfly-extension"); status != 0 || !strings.Contains(out, "its flavor is "+later) {
		t.Fatalf("an override of a file that only a later plugin could hold: status %d, stderr %q\n%s", status, errOut, out)
	}
	out, _, status := gadfly(t, deps, "extension", "sync")
	if status != 1 || !strings.Contains(out, "has the name of a file of the default flavor, core/lenses/security.md") || !strings.Contains(out, "is kept, "+later) {
		t.Errorf("a file that is added under a default file's name: status %d\n%s", status, out)
	}
}

func TestTheFixOfASyncIsOnlyForAFlavorThatTheExtensionSupplies(t *testing.T) {
	// acme's flavor names a parent. What is wrong with that parent is not acme's to mend by a sync, whether
	// the parent is an extension that is not registered or a plain folder.
	deps, d := extensionMachine(t, "", map[string]string{"GADFLY_FLAVOR": "extension:acme"})
	plain := flavorFolder(t, "org", map[string]string{"gadfly-flavor.md": "---\nname: org\nsupports: 2\n---\n"})
	acme := flavorFolder(t, "acme", map[string]string{"lenses/ledger.md": "A lens.\n"})
	acmeAnswers(d, acme)
	if _, _, status := gadfly(t, deps, "extension", "add", "acme", "--", "acme-cli", "gadfly-extension"); status != 0 {
		t.Fatal("add failed")
	}
	top := filepath.Join(acme, "gadfly-flavor.md")
	for parent, want := range map[string]string{
		"extension:nobody": "no extension of that name is registered",
		plain:              "supports gadfly 2",
	} {
		if err := os.WriteFile(top, []byte("---\nname: acme\nsupports: "+majorOfPlugin()+"\nparent: "+parent+"\n---\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, errOut, status := gadfly(t, deps, "flavor"); status != 3 || !strings.Contains(errOut, want) || strings.Contains(errOut, "fix:") {
			t.Errorf("the parent %s: status %d, stderr %q, want the fault and no fix of a sync", parent, status, errOut)
		}
	}
}

func TestAReviewsRefreshShowsEachSyncThatFailed(t *testing.T) {
	last := extension.Record{Name: "acme", Folder: "/flavors/acme", SyncedAt: "2026-11-01T00:00:00Z"}
	// The record that a failed sync gives holds the failure, which Coverage then says.
	rec := last
	rec.TriedAt, rec.LastError = "2026-11-22T10:00:00Z", "why it failed"
	for name, err := range map[string]error{
		"a call that did not answer":         &extension.Failed{Name: "acme", Call: "flavor", Reason: "why it failed"},
		"an extension of another API":        &extension.Fault{Msg: "why it failed"},
		"a record that could not be written": &extension.NotRecorded{Name: "acme", Err: errors.New("why it failed")},
		// Other commands held the extension's lock for as long as the refresh could wait.
		"a lock that stayed held": &extension.Busy{Name: "acme", Path: "/state/extensions/acme.lock", Err: errors.New("why it failed")},
		// Another command took the sync's lock over, and the record is that command's.
		"a lock that was taken over": &extension.Overtaken{Name: "acme"},
	} {
		if got, say := refreshed(last, rec, err); got != rec || !say {
			t.Errorf("%s: the refresh gave %+v, %v, want the record of the sync and a word in Coverage", name, got, say)
		}
	}
	answered := extension.Record{Name: "acme", Folder: "/flavors/acme-2", SyncedAt: "2026-11-22T10:00:00Z"}
	if got, say := refreshed(last, answered, nil); got != answered || !say {
		t.Errorf("a sync that answered: %+v, %v", got, say)
	}
	// A sync that gave no record at all, as where the record could not be read, leaves the review with
	// the one that it read before.
	if got, say := refreshed(last, extension.Record{}, &extension.Fault{Msg: "the record cannot be read"}); got != last || say {
		t.Errorf("a sync with no record: %+v, %v, want the record before and no word", got, say)
	}
	// An extension that provides no flavor was not refreshed, and the chain's own check says why.
	if got, say := refreshed(last, extension.Record{}, extension.ErrNoFlavor); got != last || say {
		t.Errorf("an extension with no flavor: %+v, %v, want the record before and no word", got, say)
	}
}

// noticed is a command's stderr. It says once that a line with a text went through it.
type noticed struct {
	mu   sync.Mutex
	text string
	all  bytes.Buffer
	once sync.Once
	seen chan struct{}
}

func (n *noticed) Write(p []byte) (int, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.all.Write(p)
	if strings.Contains(n.all.String(), n.text) {
		n.once.Do(func() { close(n.seen) })
	}
	return len(p), nil
}

// ran is what a command gave.
type ran struct {
	out, errOut string
	status      int
}

// waitsNotice is the line that a command prints when it finds another command's sync at work.
const waitsNotice = "acme: waiting for another gadfly command that is asking this extension for its flavor\n"

// start runs a command beside the test. waits closes once the command has said that it waits for another
// command's sync, and done gives what the command gave.
func start(deps Deps, args ...string) (waits chan struct{}, done chan ran) {
	stderr := &noticed{text: waitsNotice, seen: make(chan struct{})}
	var out bytes.Buffer
	deps.Stdin, deps.Stdout, deps.Stderr = strings.NewReader(""), &out, stderr
	deps.Run = proc.OS{}
	deps.IsTerminal = func() bool { return false }
	done = make(chan ran, 1)
	go func() {
		status := Execute(deps, args)
		stderr.mu.Lock()
		defer stderr.mu.Unlock()
		done <- ran{out.String(), stderr.all.String(), status}
	}()
	return stderr.seen, done
}

// inItsCall is a stand-in's text that leaves a file when its call has begun, and stays in the call until
// another file is there. The tools are named by their paths: the stand-ins' folder is the whole of PATH.
func inItsCall(t *testing.T) (run, begun, goOn string) {
	t.Helper()
	dir := t.TempDir()
	begun, goOn = filepath.Join(dir, "begun"), filepath.Join(dir, "go-on")
	return `: > '` + begun + `'; while [ ! -f '` + goOn + `' ]; do /bin/sleep 0.05; done`, begun, goOn
}

// soon waits for something that another command does.
func soon(t *testing.T, what string, done func() bool) {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); !done(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("%s did not happen", what)
		}
	}
}

// behindASync starts a command while another one's sync is in its call, lets that call go once the command
// has said that it waits, and returns what both gave.
func behindASync(t *testing.T, deps Deps, begun, goOn string, first, second []string) (one, two ran) {
	t.Helper()
	_, firstDone := start(deps, first...)
	soon(t, "the first command's call", func() bool { _, err := os.Stat(begun); return err == nil })
	waits, secondDone := start(deps, second...)
	select {
	case <-waits:
	case two = <-secondDone:
		t.Fatalf("the second command did not wait: status %d, stderr %q\n%s", two.status, two.errOut, two.out)
	case <-time.After(30 * time.Second):
		t.Fatal("the second command never said that it waits")
	}
	if err := os.WriteFile(goOn, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	return <-firstDone, <-secondDone
}

func TestACommandThatAPersonRanAsksTheExtensionBehindAnotherCommandsSync(t *testing.T) {
	// `add` registers another program under the name while a sync of the old program is in its call, and
	// `sync` is run while another sync is. Each waits for the other command, says so, and then asks the
	// extension itself: the answer that the other sync recorded can be another program's, and the person
	// asked for one of now.
	deps, d := extensionMachine(t, "", nil)
	old := flavorFolder(t, "acme", map[string]string{"lenses/ledger.md": "A lens.\n"})
	// Each later answer is another folder, so the record changes while a command waits: the machine's
	// clock stands still, and the time alone would not show it.
	again := flavorFolder(t, "acme", map[string]string{"lenses/ledger.md": "The old program's next lens.\n"})
	newer := flavorFolder(t, "acme", map[string]string{"lenses/ledger.md": "The new program's lens.\n"})
	between := flavorFolder(t, "acme", map[string]string{"lenses/ledger.md": "The new program's next lens.\n"})
	last := flavorFolder(t, "acme", map[string]string{"lenses/ledger.md": "The new program's last lens.\n"})
	oldCall, oldBegun, oldGoOn := inItsCall(t)
	newCall, newBegun, newGoOn := inItsCall(t)
	d.Add("acme-cli",
		standin.Answer{When: acmeWhen("describe"), Stdout: acmeDescribed},
		standin.Answer{When: acmeWhen("flavor"), Stdout: `{"path": "` + old + `"}`},
		standin.Answer{When: acmeWhen("flavor"), Stdout: `{"path": "` + again + `"}`, Run: oldCall},
	)
	d.Add("new-cli",
		standin.Answer{When: acmeWhen("describe"), Stdout: `{"name": "acme", "version": "2.0.0", "api": 1, "provides": ["flavor"]}`},
		standin.Answer{When: acmeWhen("flavor"), Stdout: `{"path": "` + newer + `"}`},
		standin.Answer{When: acmeWhen("flavor"), Stdout: `{"path": "` + between + `"}`, Run: newCall},
		standin.Answer{When: acmeWhen("flavor"), Stdout: `{"path": "` + last + `"}`},
	)
	asked := func(program string) (n int) {
		for _, call := range d.Calls(program) {
			if strings.Join(call, " ") == "gadfly-extension flavor" {
				n++
			}
		}
		return n
	}
	if _, _, status := gadfly(t, deps, "extension", "add", "acme", "--", "acme-cli", "gadfly-extension"); status != 0 {
		t.Fatal("the first add failed")
	}

	synced, added := behindASync(t, deps, oldBegun, oldGoOn,
		[]string{"extension", "sync"}, []string{"extension", "add", "acme", "--", "new-cli", "gadfly-extension"})
	if synced.status != 0 {
		t.Errorf("the sync of the old program: status %d, stderr %q", synced.status, synced.errOut)
	}
	if added.status != 0 || added.errOut != waitsNotice || !strings.Contains(added.out, "version 2.0.0") || !strings.Contains(added.out, "its flavor is "+newer) {
		t.Errorf("add behind another command's sync: status %d, stderr %q\n%s", added.status, added.errOut, added.out)
	}
	if asked("new-cli") != 1 {
		t.Errorf("the new program was asked for its flavor %d times, want once: %q", asked("new-cli"), d.Calls("new-cli"))
	}
	if out, _, _ := gadfly(t, deps, "extension", "list"); !strings.Contains(out, "flavor: "+newer) {
		t.Errorf("the record after both:\n%s", out)
	}

	// Two syncs that a person ran: the second one asks too, once the first has ended.
	one, two := behindASync(t, deps, newBegun, newGoOn, []string{"extension", "sync"}, []string{"extension", "sync"})
	if one.status != 0 || two.status != 0 || two.errOut != waitsNotice || !strings.Contains(two.out, "acme: its flavor is "+last) {
		t.Errorf("a sync behind another sync: statuses %d and %d, stderr %q\n%s", one.status, two.status, two.errOut, two.out)
	}
	if asked("new-cli") != 3 {
		t.Errorf("the program was asked for its flavor %d times in all, want three: by add and by each sync", asked("new-cli"))
	}
}

func TestReviewsThatStartTogetherAskAnExtensionOnce(t *testing.T) {
	// With review in the setting, a review whose flavor's answer is old asks the extension. A second review
	// that starts while the first is in that call waits for it, and takes the answer that it recorded.
	deps, d := extensionMachine(t, `{"extensions": {"syncOn": ["review"], "reviewMaxAgeHours": 2}}`, map[string]string{"GADFLY_FLAVOR": "extension:acme"})
	old := flavorFolder(t, "acme", map[string]string{"lenses/ledger.md": "A lens.\n"})
	newer := flavorFolder(t, "acme", map[string]string{"lenses/ledger.md": "A later lens.\n"})
	call, begun, goOn := inItsCall(t)
	d.Add("acme-cli",
		standin.Answer{When: acmeWhen("describe"), Stdout: acmeDescribed},
		standin.Answer{When: acmeWhen("flavor"), Stdout: `{"path": "` + old + `"}`},
		standin.Answer{When: acmeWhen("flavor"), Stdout: `{"path": "` + newer + `"}`, Run: call},
	)
	if _, _, status := gadfly(t, deps, "extension", "add", "acme", "--", "acme-cli", "gadfly-extension"); status != 0 {
		t.Fatal("add failed")
	}
	before := calledWith(d, "flavor")
	// Three hours later the answer is older than the limit.
	begin := deps.Now()
	deps.Now = func() time.Time { return begin.Add(3 * time.Hour) }
	resolve := []string{"method", "resolve", "--root", repoRoot(t)}
	one, two := behindASync(t, deps, begun, goOn, resolve, resolve)
	synced := "coverage: extension: acme, synced " + begin.Add(3*time.Hour).UTC().Format(time.RFC3339) + "\n"
	for i, got := range []ran{one, two} {
		if got.status != 0 || !strings.Contains(got.out, synced) {
			t.Errorf("review %d: status %d, stderr %q\n%s", i+1, got.status, got.errOut, got.out)
		}
	}
	if one.errOut != "" || two.errOut != waitsNotice {
		t.Errorf("the reviews' stderr: %q and %q, want nothing and the line that the second one waits", one.errOut, two.errOut)
	}
	if got := calledWith(d, "flavor") - before; got != 1 {
		t.Errorf("the extension was asked for its flavor %d times by two reviews, want once", got)
	}
}

func TestASyncWhoseLockWasTakenOverSaysWhichRecordStands(t *testing.T) {
	// The call puts another process's lock in the place of the sync's own, as a command does that takes
	// the lock over from a sync which was stopped for ten seconds.
	deps, d := extensionMachine(t, "", nil)
	old := flavorFolder(t, "acme", map[string]string{"lenses/ledger.md": "A lens.\n"})
	newer := flavorFolder(t, "acme", map[string]string{"lenses/ledger.md": "A later lens.\n"})
	lockFile := strings.TrimSuffix(extension.RecordPath(deps.extensionEnv(), "acme"), ".json") + ".lock"
	d.Add("acme-cli",
		standin.Answer{When: acmeWhen("describe"), Stdout: acmeDescribed},
		standin.Answer{When: acmeWhen("flavor"), Stdout: `{"path": "` + old + `"}`},
		standin.Answer{When: acmeWhen("flavor"), Stdout: `{"path": "` + newer + `"}`,
			Run: `printf '{"pid": 1, "started_at": "2026-11-22T10:00:00.000Z"}\n' > '` + lockFile + `'`},
	)
	if _, _, status := gadfly(t, deps, "extension", "add", "acme", "--", "acme-cli", "gadfly-extension"); status != 0 {
		t.Fatal("add failed")
	}
	out, errOut, status := gadfly(t, deps, "extension", "sync")
	want := "acme: its flavor was not refreshed: another gadfly command took this sync's lock over, so this sync recorded nothing; the folder on record now is " + old + ", and another command can record a later one\n"
	if status != 1 || out != want {
		t.Errorf("status %d, stderr %q\n%s\nwant\n%s", status, errOut, out, want)
	}
	// The record is the one that was on file, and the folder that was not recorded is not named.
	if list, _, _ := gadfly(t, deps, "extension", "list"); !strings.Contains(list, "flavor: "+old) {
		t.Errorf("the record after it:\n%s", list)
	}
	if err := os.Remove(lockFile); err != nil {
		t.Fatal(err)
	}
}

func TestAReviewGivesTheRefreshOfItsFlavorNinetySecondsInAll(t *testing.T) {
	// A harness gives one command two minutes, so the refresh ends well before that. Here it has one second.
	before := reviewRefreshTime
	reviewRefreshTime = time.Second
	t.Cleanup(func() { reviewRefreshTime = before })

	deps, d := extensionMachine(t, `{"extensions": {"syncOn": ["review"], "reviewMaxAgeHours": 2}}`, map[string]string{"GADFLY_FLAVOR": "extension:acme"})
	old := flavorFolder(t, "acme", map[string]string{"lenses/ledger.md": "A lens.\n"})
	newer := flavorFolder(t, "acme", map[string]string{"lenses/ledger.md": "A later lens.\n"})
	d.Add("acme-cli",
		standin.Answer{When: acmeWhen("describe"), Stdout: acmeDescribed},
		standin.Answer{When: acmeWhen("flavor"), Stdout: `{"path": "` + old + `"}`},
		// The call takes longer than the review has, and well less than its own limit of two minutes.
		standin.Answer{When: acmeWhen("flavor"), Stdout: `{"path": "` + newer + `"}`, Run: "/bin/sleep 20"},
	)
	if _, _, status := gadfly(t, deps, "extension", "add", "acme", "--", "acme-cli", "gadfly-extension"); status != 0 {
		t.Fatal("add failed")
	}
	begin := deps.Now()
	deps.Now = func() time.Time { return begin.Add(3 * time.Hour) }
	root := repoRoot(t)

	// The call is cut off when the review's time is over. The review goes on with the folder on record,
	// and Coverage says that the call ran past the time that it had.
	started := time.Now()
	out, errOut, status := gadfly(t, deps, "method", "resolve", "--root", root)
	if took := time.Since(started); status != 0 || took > 15*time.Second {
		t.Fatalf("a review behind a call that hangs: status %d after %s, stderr %q\n%s", status, took, errOut, out)
	}
	if !regexp.MustCompile(`coverage: warning: the extension acme could not refresh its flavor at [^ ]+: it ran past the [0-9.ms]+ that the command which asked had left for it, with its own limit at 2m0s`).MatchString(out) || strings.Contains(out, newer) {
		t.Errorf("Coverage after a call that the review's time cut off:\n%s", out)
	}

	// Another command holds the extension's lock for longer than the review has. The review asks nothing,
	// goes on with the folder on record, and Coverage says why.
	lockFile := strings.TrimSuffix(extension.RecordPath(deps.extensionEnv(), "acme"), ".json") + ".lock"
	holder := `{"pid": ` + strconv.Itoa(os.Getpid()) + `, "started_at": "2026-11-22T10:00:00.000Z"}` + "\n"
	if err := os.WriteFile(lockFile, []byte(holder), 0o644); err != nil {
		t.Fatal(err)
	}
	asked := calledWith(d, "flavor")
	started = time.Now()
	out, errOut, status = gadfly(t, deps, "method", "resolve", "--root", root)
	if took := time.Since(started); status != 0 || errOut != waitsNotice || took > 15*time.Second {
		t.Fatalf("a review behind another command's lock: status %d after %s, stderr %q\n%s", status, took, errOut, out)
	}
	if !strings.Contains(out, "could not refresh its flavor at "+begin.Add(3*time.Hour).UTC().Format(time.RFC3339)+": the 1s that a review gives the refresh of its flavor were over before this extension could be asked\n") {
		t.Errorf("Coverage after a wait that the review's time ended:\n%s", out)
	}
	if calledWith(d, "flavor") != asked {
		t.Errorf("the extension was asked for its flavor behind another command's lock")
	}
	if err := os.Remove(lockFile); err != nil {
		t.Fatal(err)
	}
}
