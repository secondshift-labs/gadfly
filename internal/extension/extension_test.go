package extension

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/secondshift-labs/gadfly/internal/proc"
	"github.com/secondshift-labs/gadfly/internal/settings"
	"github.com/secondshift-labs/gadfly/internal/testutil/standin"
)

// The extension in these tests is a stand-in program, acme-cli, which is first on PATH and answers each
// call with what the test gives it. No real program is registered or run.

func machine(t *testing.T) (settings.Env, *standin.Dir) {
	t.Helper()
	home := t.TempDir()
	return settings.Env{Home: home, Lookup: func(string) (string, bool) { return "", false }}, standin.New(t)
}

// acme is the entry that the calls are made with. Its program is found on PATH, where the stand-in is.
var acme = Entry{Name: "acme", Program: "acme-cli", Args: []string{"gadfly-extension"}}

// registered is an entry as the registry holds one, with the full path of its program.
var registered = Entry{Name: "acme", Program: "/opt/acme/bin/acme-cli", Args: []string{"gadfly-extension"}}

func caller() Caller {
	return Caller{Run: proc.OS{}, Limits: Limits{Describe: 5 * time.Second, Checks: 5 * time.Second, Flavor: 5 * time.Second}}
}

const described = `{"name": "acme", "version": "1.4.0", "api": 1, "provides": ["flavor", "checks", "commands"], "commands": [{"name": "deploy", "summary": "Deploy a thing"}]}`

func when(call ...string) []string { return append([]string{"gadfly-extension"}, call...) }

func failedOf(t *testing.T, err error) *Failed {
	t.Helper()
	var failed *Failed
	if !errors.As(err, &failed) {
		t.Fatalf("err = %v, want a failed call", err)
	}
	return failed
}

func TestAddRecordsAnExtensionAndRemoveForgetsIt(t *testing.T) {
	env, _ := machine(t)
	if entries, err := List(env); err != nil || entries != nil {
		t.Errorf("with no file: %v, %v", entries, err)
	}
	if err := Add(env, registered, []string{"doctor", "settings"}); err != nil {
		t.Fatal(err)
	}
	other := Entry{Name: "tools-2", Program: "/opt/tools/bin/tools"}
	if err := Add(env, other, nil); err != nil {
		t.Fatal(err)
	}
	// The same name again replaces the entry, so that a tool's setup can run the command twice.
	moved := Entry{Name: "acme", Program: "/opt/acme/2/bin/acme-cli", Args: []string{"gadfly-extension", "--quiet"}}
	if err := Add(env, moved, nil); err != nil {
		t.Fatal(err)
	}
	entries, err := List(env)
	if want := []Entry{moved, {Name: "tools-2", Program: "/opt/tools/bin/tools", Args: []string{}}}; err != nil || !reflect.DeepEqual(entries, want) {
		t.Errorf("entries = %+v, %v, want %+v", entries, err, want)
	}
	// The file names programs that gadfly runs, so only its owner can write it.
	if info, err := os.Stat(FilePath(env)); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the file's mode = %v, %v, want 0600", info.Mode().Perm(), err)
	}
	// It holds the version of its own form, and the keys that the design names.
	var file map[string]any
	if b, err := os.ReadFile(FilePath(env)); err != nil || json.Unmarshal(b, &file) != nil || file["version"] != float64(1) || len(file) != 2 {
		t.Errorf("the file holds %v, %v, want a version of 1 and the extensions", file, err)
	}
	if got, found, err := Find(env, "tools-2"); err != nil || !found || got.Program != "/opt/tools/bin/tools" {
		t.Errorf("Find = %+v, %v, %v", got, found, err)
	}

	// Remove forgets the extension, and the record of its last sync with it.
	if err := writeRecord(env, Record{Name: "acme", Folder: "/flavors/acme"}); err != nil {
		t.Fatal(err)
	}
	if removed, err := Remove(env, "acme"); err != nil || !removed {
		t.Errorf("removed = %v, %v", removed, err)
	}
	if _, found, _ := Find(env, "acme"); found {
		t.Error("the extension is still registered")
	}
	if _, err := os.Stat(RecordPath(env, "acme")); err == nil {
		t.Error("the record of its last sync is still there")
	}
	if removed, err := Remove(env, "acme"); err != nil || removed {
		t.Errorf("a second remove: %v, %v", removed, err)
	}
}

func TestAddRefusesANameThatIsNoneOrThatACommandHas(t *testing.T) {
	env, _ := machine(t)
	for name, want := range map[string]string{
		"Acme":                  "is no name for an extension",
		"9lives":                "is no name for an extension",
		"a_b":                   "is no name for an extension",
		"":                      "is no name for an extension",
		strings.Repeat("a", 33): "is no name for an extension",
		"doctor":                "gadfly has a command named doctor",
	} {
		err := Add(env, Entry{Name: name, Program: "/x"}, []string{"doctor", "flavor"})
		var refusal *Refusal
		if !errors.As(err, &refusal) || !strings.Contains(refusal.Msg, want) {
			t.Errorf("%q: err = %v, want a refusal with %q", name, err, want)
		}
	}
	// A name of the longest length, and one with digits and hyphens, are names.
	for _, name := range []string{strings.Repeat("a", 32), "acme-tools-2"} {
		if err := Add(env, Entry{Name: name, Program: "/x"}, nil); err != nil {
			t.Errorf("%q: %v", name, err)
		}
	}
	var refusal *Refusal
	if err := Add(env, Entry{Name: "acme"}, nil); !errors.As(err, &refusal) || !strings.Contains(refusal.Msg, "has no program") {
		t.Errorf("no program: err = %v", err)
	}
	// A program that is no full path is not recorded: a later call would look for it from the working
	// folder, or on the PATH of whoever runs gadfly.
	for _, program := range []string{"acme-cli", "./bin/acme-cli", "bin/acme-cli", "../acme-cli"} {
		if err := Add(env, Entry{Name: "acme", Program: program}, nil); !errors.As(err, &refusal) || !strings.Contains(refusal.Msg, "is no full path") {
			t.Errorf("the program %s: err = %v", program, err)
		}
	}
	if _, found, _ := Find(env, "acme"); found {
		t.Error("an entry with a program that is no full path was recorded")
	}
}

func TestLocateGivesTheFullPathOfTheProgramThatIsThereNow(t *testing.T) {
	_, d := machine(t)
	d.Add("acme-cli", standin.Answer{Stdout: described})
	full := filepath.Join(d.Path(), "acme-cli")
	// A name with no folder is looked up on PATH, once.
	got, err := Locate(proc.OS{}, acme)
	if err != nil || got.Program != full || !reflect.DeepEqual(got.Args, acme.Args) || got.Name != "acme" {
		t.Errorf("a name on PATH: %+v, %v, want the program %s", got, err, full)
	}
	// A full path stays as it is, and a path from the working folder becomes a full one.
	if got, err := Locate(proc.OS{}, Entry{Name: "acme", Program: full}); err != nil || got.Program != full {
		t.Errorf("a full path: %+v, %v", got, err)
	}
	t.Chdir(filepath.Dir(d.Path()))
	relative := "./" + filepath.Base(d.Path()) + "/acme-cli"
	got, err = Locate(proc.OS{}, Entry{Name: "acme", Program: relative})
	if real, _ := filepath.EvalSymlinks(got.Program); err != nil || !filepath.IsAbs(got.Program) || real != mustReal(t, full) {
		t.Errorf("a path from the working folder: %+v, %v, want %s", got, err, full)
	}
	// What is not there, what is not on PATH and what cannot be run are refused.
	plain := filepath.Join(d.Path(), "notes.txt")
	if err := os.WriteFile(plain, []byte("no program\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for program, want := range map[string]string{
		"gadfly-no-such-program":       "is not on PATH",
		"/opt/acme/bin/not-there":      "is not there, or is no program that you can run",
		"./not-there":                  "is not there, or is no program that you can run",
		plain:                          "is not there, or is no program that you can run",
		"":                             "has no program",
		filepath.Dir(plain) + "/../..": "is not there, or is no program that you can run",
	} {
		var refusal *Refusal
		if _, err := Locate(proc.OS{}, Entry{Name: "acme", Program: program}); !errors.As(err, &refusal) || !strings.Contains(refusal.Msg, want) {
			t.Errorf("the program %q: err = %v, want a refusal with %q", program, err, want)
		}
	}
}

func mustReal(t *testing.T, path string) string {
	t.Helper()
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	return real
}

func TestARegistryThatCannotBeTrustedIsAFault(t *testing.T) {
	for name, c := range map[string]struct {
		text string
		mode os.FileMode
		want string
	}{
		"a file that others can write":    {`{"version": 1, "extensions": []}`, 0o666, "is not a file of your own that only you can write"},
		"a file that the group can write": {`{"version": 1, "extensions": []}`, 0o660, "is not a file of your own that only you can write"},
		"a file that is no JSON":          {`{"version": 1, "extensions": [`, 0o600, "is not one JSON object"},
		"a file of no version":            {`{"extensions": []}`, 0o600, "has the version 0, and this gadfly reads version 1"},
		"a file of a later version":       {`{"version": 2, "extensions": []}`, 0o600, "has the version 2, and this gadfly reads version 1"},
		"a name that is none":             {`{"version": 1, "extensions": [{"name": "../x", "program": "/x"}]}`, 0o600, "is no extension's name"},
		"an entry with no program":        {`{"version": 1, "extensions": [{"name": "acme"}]}`, 0o600, "no program"},
		"a name that comes twice":         {`{"version": 1, "extensions": [{"name": "acme", "program": "/a"}, {"name": "acme", "program": "/b"}]}`, 0o600, "twice"},
		// A program that is no full path would be found from the working folder, which at a review is the
		// repository under review, or on the PATH of whoever runs gadfly.
		"a program from the working folder": {`{"version": 1, "extensions": [{"name": "acme", "program": "./bin/acme"}]}`, 0o600, "the program ./bin/acme, which is no full path, so no program in it is run"},
		"a program that is a bare name":     {`{"version": 1, "extensions": [{"name": "acme", "program": "acme-cli"}]}`, 0o600, "the program acme-cli, which is no full path, so no program in it is run"},
	} {
		env, _ := machine(t)
		path := FilePath(env)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(c.text), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, c.mode); err != nil {
			t.Fatal(err)
		}
		_, err := List(env)
		var bad *Fault
		if !errors.As(err, &bad) || !strings.Contains(bad.Msg, c.want) {
			t.Errorf("%s: err = %v, want a fault with %q", name, err, c.want)
		}
		// A mode mends a file that others can write. Every other fault of the file is mended in the file
		// itself, and its fix never says to register one extension alone: that would drop the others.
		if byMode := c.mode != 0o600; bad != nil && strings.HasPrefix(bad.Fix, "chmod 600 ") != byMode {
			t.Errorf("%s: the fix = %q", name, bad.Fix)
		}
		if bad != nil && strings.Contains(bad.Fix, "gadfly extension add acme") {
			t.Errorf("%s: the fix registers one extension: %q", name, bad.Fix)
		}
		// Nothing is added to such a file either.
		if err := Add(env, registered, nil); !errors.As(err, &bad) {
			t.Errorf("%s: Add: err = %v, want the fault", name, err)
		}
	}
	// A link in the file's place is no regular file of the user's own.
	env, _ := machine(t)
	path := FilePath(env)
	elsewhere := filepath.Join(t.TempDir(), "extensions.json")
	if err := os.WriteFile(elsewhere, []byte(`{"version": 1, "extensions": [{"name": "acme", "program": "/opt/acme/bin/acme-cli"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, path); err != nil {
		t.Fatal(err)
	}
	var bad *Fault
	if entries, err := List(env); !errors.As(err, &bad) || entries != nil || !strings.Contains(bad.Msg, "is not a file of your own") {
		t.Errorf("a link: %+v, err = %v, want a fault", entries, err)
	}
	// No mode mends a link: the file itself has to be put there.
	if want := "move " + path + " away, and register each extension again"; bad == nil || bad.Fix != want {
		t.Errorf("a link: the fix = %+v, want %q", bad, want)
	}
	// So is a link to nothing, and a pipe in the file's place does not hold the read.
	if err := os.Remove(elsewhere); err != nil {
		t.Fatal(err)
	}
	if _, err := List(env); !errors.As(err, &bad) {
		t.Errorf("a link to nothing: err = %v, want a fault", err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := List(env); !errors.As(err, &bad) || !strings.Contains(bad.Msg, "is not a file of your own") {
		t.Errorf("a pipe: err = %v, want a fault", err)
	}
}

func TestWithNoHomeFolderNothingIsReadFromTheWorkingFolder(t *testing.T) {
	// With no home folder the configuration folder is .config/gadfly under the working folder, and the
	// state folder is under it too. At a review the working folder is the repository under review, which
	// could hold a registry and a record of its own.
	work := t.TempDir()
	t.Chdir(work)
	env := settings.Env{Lookup: func(string) (string, bool) { return "", false }}
	if filepath.IsAbs(FilePath(env)) || filepath.IsAbs(RecordPath(env, "acme")) {
		t.Fatalf("the test needs paths from the working folder, and has %s and %s", FilePath(env), RecordPath(env, "acme"))
	}
	for path, text := range map[string]string{
		FilePath(env):           `{"version": 1, "extensions": [{"name": "acme", "program": "/opt/acme/bin/acme-cli"}]}`,
		RecordPath(env, "acme"): `{"version": 1, "path": "/flavors/planted", "syncedAt": "2026-11-22T10:00:00Z"}`,
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if entries, err := List(env); err != nil || entries != nil {
		t.Errorf("the registry of the working folder was read: %+v, %v", entries, err)
	}
	if rec, found, err := ReadRecord(env, "acme"); err != nil || found || rec.Folder != "" {
		t.Errorf("the record of the working folder was read: %+v, %v, %v", rec, found, err)
	}
	// Nothing is registered there, and nothing is recorded there.
	var refusal *Refusal
	if err := Add(env, registered, nil); !errors.As(err, &refusal) || !strings.Contains(refusal.Msg, "is no full path, so nothing is registered there") {
		t.Errorf("Add: err = %v, want a refusal", err)
	}
	if err := writeRecord(env, Record{Name: "acme", Folder: "/flavors/acme"}); err == nil {
		t.Error("a record was written under the working folder")
	}
}

func TestDescribeReadsWhatAnExtensionIsAndEachWayThatItDoesNotAnswer(t *testing.T) {
	_, d := machine(t)
	d.Add("acme-cli", standin.Answer{When: when("describe"), Stdout: described})
	got, err := caller().Describe(context.Background(), acme)
	want := Description{Name: "acme", Version: "1.4.0", API: 1, Provides: []string{"flavor", "checks", "commands"}, Commands: []CommandInfo{{Name: "deploy", Summary: "Deploy a thing"}}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("description = %+v, %v, want %+v", got, err, want)
	}
	if calls := d.Calls("acme-cli"); !reflect.DeepEqual(calls, [][]string{{"gadfly-extension", "describe"}}) {
		t.Errorf("calls = %q", calls)
	}

	// An API version that this gadfly does not speak is a fault, and no failed call.
	_, d = machine(t)
	d.Add("acme-cli", standin.Answer{Stdout: `{"name": "acme", "version": "9", "api": 2, "provides": []}`})
	var bad *Fault
	if _, err := caller().Describe(context.Background(), acme); !errors.As(err, &bad) || !strings.Contains(bad.Msg, "answers version 2 of the extension API, and this gadfly speaks version 1") {
		t.Errorf("another API version: err = %v", err)
	}

	for name, c := range map[string]struct {
		answer standin.Answer
		want   string
	}{
		"what it prints is no JSON": {standin.Answer{Stdout: "hello\n"}, "is not one JSON object"},
		"two objects":               {standin.Answer{Stdout: described + "\n" + described}, "more than one JSON object"},
		// The reason is the last line of stderr that has text: a program says what it is doing first.
		"a status other than 0":         {standin.Answer{Stdout: described, Stderr: "fetching the flavor\nno license\n\n", Status: 3}, "exited with status 3: no license"},
		"it provides something unknown": {standin.Answer{Stdout: `{"name": "acme", "api": 1, "provides": ["lenses"]}`}, `provides "lenses"`},
	} {
		_, d = machine(t)
		d.Add("acme-cli", c.answer)
		_, err := caller().Describe(context.Background(), acme)
		if failed := failedOf(t, err); !strings.Contains(failed.Reason, c.want) || failed.Call != "describe" || failed.Name != "acme" {
			t.Errorf("%s: %+v, want %q in the reason", name, failed, c.want)
		}
	}
	// The program is gone.
	standin.Only(t)
	if failed := failedOf(t, func() error { _, err := caller().Describe(context.Background(), registered); return err }()); !strings.Contains(failed.Reason, "its program /opt/acme/bin/acme-cli is not there") ||
		!failed.Gone || failed.Fix() != "register it where it is now, with `gadfly extension add acme -- <the program's path> gadfly-extension`" {
		t.Errorf("a missing program: %+v, with the fix %q", failed, failed.Fix())
	}
	// The fix holds the arguments that the extension was registered with, each as one word: without them
	// the program would not answer, and nothing would be registered.
	spaced := Entry{Name: "acme", Program: "/opt/acme/bin/acme-cli", Args: []string{"--profile", "our team", "gadfly-extension"}}
	if failed := failedOf(t, func() error { _, err := caller().Describe(context.Background(), spaced); return err }()); failed.Fix() != "register it where it is now, with `gadfly extension add acme -- <the program's path> --profile 'our team' gadfly-extension`" {
		t.Errorf("a missing program with arguments: the fix %q", failed.Fix())
	}
	// Any other failure has no fix that gadfly can name.
	_, d = machine(t)
	d.Add("acme-cli", standin.Answer{Status: 3})
	if failed := failedOf(t, func() error { _, err := caller().Describe(context.Background(), acme); return err }()); failed.Gone || failed.Fix() != "" {
		t.Errorf("a program that exits 3: %+v, with the fix %q", failed, failed.Fix())
	}
	// A call that hangs counts as failed once its limit is over.
	_, d = machine(t)
	d.Add("acme-cli", standin.Answer{Run: "/bin/sleep 20"})
	slow := caller()
	slow.Limits.Describe = 300 * time.Millisecond
	began := time.Now()
	_, err = slow.Describe(context.Background(), acme)
	if failed := failedOf(t, err); !strings.Contains(failed.Reason, "ran past the 300ms that it had") || time.Since(began) > 10*time.Second {
		t.Errorf("a call that hangs: %+v, after %s", failed, time.Since(began))
	}
	// The time that a call has is what is left of its caller's, when that is less than its own limit: the
	// reason names the time that it had, and not a limit that it never reached.
	_, d = machine(t)
	d.Add("acme-cli", standin.Answer{Run: "/bin/sleep 20"})
	ctx, cancel := context.WithTimeout(context.Background(), 1200*time.Millisecond)
	defer cancel()
	long := caller()
	long.Limits.Describe = 2 * time.Minute
	_, err = long.Describe(ctx, acme)
	if failed := failedOf(t, err); !regexp.MustCompile(`ran past the ([0-9]+ms|1s) that the command which asked had left for it, with its own limit at `).MatchString(failed.Reason) {
		t.Errorf("a call that its caller's time ended: %+v", failed)
	}
	// A call that prints without end is stopped long before its time limit, and is a call that failed.
	_, d = machine(t)
	d.Add("acme-cli", standin.Answer{Run: "exec /usr/bin/yes aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"})
	patient := caller()
	patient.Limits.Describe = time.Minute
	began = time.Now()
	_, err = patient.Describe(context.Background(), acme)
	if failed := failedOf(t, err); !strings.Contains(failed.Reason, "printed more than a call may") || time.Since(began) > 30*time.Second {
		t.Errorf("a call that floods: %+v, after %s", failed, time.Since(began))
	}
}

func TestACallRunsInGadflysOwnFolderAndIsToldWhichGadflyCalls(t *testing.T) {
	env, d := machine(t)
	seen := filepath.Join(env.Home, "seen")
	say := `{ pwd -P; echo "api=$GADFLY_EXTENSION_API version=${GADFLY_VERSION-unset}"; cat; } > '` + seen + `'`
	d.Add("acme-cli",
		standin.Answer{When: when("describe"), Stdout: described, Run: say},
		standin.Answer{When: when("run", "deploy"), Run: say},
	)
	// The working folder stands for a repository under review.
	work := t.TempDir()
	t.Chdir(work)
	c := NewCaller(proc.OS{}, env, "4.2.0")
	if c.Dir != settings.ConfigDir(env) {
		t.Fatalf("the caller's folder = %q, want the configuration folder", c.Dir)
	}
	if err := os.MkdirAll(c.Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Describe(context.Background(), acme); err != nil {
		t.Fatal(err)
	}
	// describe ran in the configuration folder, with no input, and with the two variables.
	if got, want := read(t, seen), mustReal(t, c.Dir)+"\napi=1 version=4.2.0\n"; got != want {
		t.Errorf("describe saw %q, want %q", got, want)
	}
	// A command of the extension is the person's own: it runs where they ran gadfly, with the variables.
	if _, err := c.Pass(context.Background(), acme, "deploy", nil); err != nil {
		t.Fatal(err)
	}
	if got, want := read(t, seen), mustReal(t, work)+"\napi=1 version=4.2.0\n"; !strings.HasPrefix(got, want) {
		t.Errorf("the command saw %q, want it to start with %q", got, want)
	}
	// The built-in limits are the settings' defaults.
	if want := (Limits{Describe: 5 * time.Second, Checks: 30 * time.Second, Flavor: 120 * time.Second}); c.Limits != want {
		t.Errorf("the built-in limits = %+v, want %+v", c.Limits, want)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestFlavorAndChecksAskDescribeFirstAndJudgeTheAnswer(t *testing.T) {
	env, d := machine(t)
	folder := filepath.Join(env.Home, "flavor")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	d.Add("acme-cli",
		standin.Answer{When: when("describe"), Stdout: described},
		standin.Answer{When: when("flavor"), Stdout: `{"path": "` + folder + `/"}`},
		standin.Answer{When: when("checks"), Stdout: `{"checks": [{"id": "vpn", "summary": "the VPN is up", "ok": true}, {"id": "token", "summary": "the token is fresh", "ok": false, "error": "it ran out", "fix": "acme-cli login"}]}`},
	)
	got, was, err := caller().Flavor(context.Background(), acme)
	if err != nil || got != folder || was.Version != "1.4.0" {
		t.Errorf("flavor = %q, %+v, %v, want %s", got, was, err, folder)
	}
	checks, _, err := caller().Checks(context.Background(), acme)
	want := []Check{{ID: "vpn", Summary: "the VPN is up", OK: true}, {ID: "token", Summary: "the token is fresh", Error: "it ran out", Fix: "acme-cli login"}}
	if err != nil || !reflect.DeepEqual(checks, want) {
		t.Errorf("checks = %+v, %v, want %+v", checks, err, want)
	}
	// Describe comes before each of the two calls.
	wantCalls := [][]string{{"gadfly-extension", "describe"}, {"gadfly-extension", "flavor"}, {"gadfly-extension", "describe"}, {"gadfly-extension", "checks"}}
	if calls := d.Calls("acme-cli"); !reflect.DeepEqual(calls, wantCalls) {
		t.Errorf("calls = %q, want %q", calls, wantCalls)
	}

	for name, c := range map[string]struct {
		describe, flavor, want string
	}{
		"a path that does not start at the root": {described, `{"path": "flavors/acme"}`, "does not start at the root"},
		"a path that is no folder":               {described, `{"path": "/a/folder/that/is/not/there"}`, "is no folder"},
		"no path":                                {described, `{}`, "has no path"},
		"an extension with no flavor":            {`{"name": "acme", "api": 1, "provides": ["checks"]}`, `{"path": "/"}`, "provides no flavor"},
	} {
		_, d = machine(t)
		d.Add("acme-cli", standin.Answer{When: when("describe"), Stdout: c.describe}, standin.Answer{When: when("flavor"), Stdout: c.flavor})
		_, _, err := caller().Flavor(context.Background(), acme)
		if failed := failedOf(t, err); !strings.Contains(failed.Reason, c.want) || failed.Call != "flavor" {
			t.Errorf("%s: %+v, want %q in the reason", name, failed, c.want)
		}
	}
	// A folder that the caller's judge refuses is a call that failed, with the judge's reason.
	_, d = machine(t)
	d.Add("acme-cli", standin.Answer{When: when("describe"), Stdout: described}, standin.Answer{When: when("flavor"), Stdout: `{"path": "` + folder + `"}`})
	picky := caller()
	picky.Usable = func(name, got string) error {
		if name != "acme" || got != folder {
			t.Errorf("the judge was asked about %q of %q, want %q of acme", got, name, folder)
		}
		return errors.New("it supports gadfly 9")
	}
	if _, _, err := picky.Flavor(context.Background(), acme); !strings.Contains(failedOf(t, err).Reason, "the folder that it gave cannot be used as a flavor: it supports gadfly 9") {
		t.Errorf("a folder that the judge refuses: %v", err)
	}
	// An extension that provides no checks is asked for none. A check with no id is no answer.
	_, d = machine(t)
	d.Add("acme-cli", standin.Answer{When: when("describe"), Stdout: `{"name": "acme", "api": 1, "provides": ["flavor"]}`})
	if checks, _, err := caller().Checks(context.Background(), acme); err != nil || checks != nil || len(d.Calls("acme-cli")) != 1 {
		t.Errorf("no checks provided: %+v, %v, calls %q", checks, err, d.Calls("acme-cli"))
	}
	_, d = machine(t)
	d.Add("acme-cli", standin.Answer{When: when("describe"), Stdout: described}, standin.Answer{When: when("checks"), Stdout: `{"checks": [{"summary": "x", "ok": true}]}`})
	if _, _, err := caller().Checks(context.Background(), acme); !strings.Contains(failedOf(t, err).Reason, "no id or no summary") {
		t.Errorf("a check with no id: %v", err)
	}
}

func TestPassRunsACommandOfTheExtensionAndReturnsItsStatus(t *testing.T) {
	env, d := machine(t)
	ran := filepath.Join(env.Home, "ran")
	d.Add("acme-cli",
		standin.Answer{When: when("describe"), Stdout: described},
		standin.Answer{When: when("run", "deploy"), Run: `echo "$@" > '` + ran + `'; exit 7`},
	)
	status, err := caller().Pass(context.Background(), acme, "deploy", []string{"--to", "staging"})
	if err != nil || status != 7 {
		t.Errorf("status = %d, %v, want 7", status, err)
	}
	if text, _ := os.ReadFile(ran); string(text) != "gadfly-extension run deploy --to staging\n" {
		t.Errorf("the command got %q", text)
	}
	// A command that the extension does not name is refused before the program is started for it.
	var refusal *Refusal
	if _, err := caller().Pass(context.Background(), acme, "destroy", nil); !errors.As(err, &refusal) || refusal.Fix != "its commands are deploy" {
		t.Errorf("an unknown command: err = %v", err)
	}
	for _, call := range d.Calls("acme-cli") {
		if len(call) > 2 && call[2] == "destroy" {
			t.Errorf("the program was started for the unknown command: %q", call)
		}
	}
}

func TestSyncRecordsTheFolderAndKeepsItWhenALaterCallFails(t *testing.T) {
	env, d := machine(t)
	folder := filepath.Join(env.Home, "flavor")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	// Each flavor call leaves what it was told of the folder in use.
	inUse := filepath.Join(env.Home, "in-use")
	told := `echo "${GADFLY_FLAVOR_IN_USE+set}:${GADFLY_FLAVOR_IN_USE-}" > '` + inUse + `'`
	d.Add("acme-cli",
		standin.Answer{When: when("describe"), Stdout: described},
		// The first sync answers, the second fails, the third answers again.
		standin.Answer{When: when("flavor"), Stdout: `{"path": "` + folder + `"}`, Run: told},
		standin.Answer{When: when("flavor"), Stderr: "the network is down\n", Status: 1, Run: told},
		standin.Answer{When: when("flavor"), Stdout: `{"path": "` + folder + `"}`},
	)
	at := time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC)
	if _, found, err := ReadRecord(env, "acme"); err != nil || found {
		t.Errorf("before any sync: found %v, %v", found, err)
	}
	rec, err := caller().Sync(context.Background(), env, acme, at)
	want := Record{Name: "acme", Folder: folder, SyncedAt: "2026-11-22T10:00:00Z", ExtensionVersion: "1.4.0"}
	if err != nil || rec != want {
		t.Errorf("the first sync: %+v, %v, want %+v", rec, err, want)
	}
	// The call was told that gadfly has no folder on record yet: the variable is set, with no text.
	if got := read(t, inUse); got != "set:\n" {
		t.Errorf("the first flavor call was told %q, want the variable set and empty", got)
	}
	if got, found, err := ReadRecord(env, "acme"); err != nil || !found || got != want {
		t.Errorf("the record: %+v, %v, %v", got, found, err)
	}
	// The file holds the version of its own form, and the keys that the design names.
	var file map[string]any
	wantFile := map[string]any{"version": float64(1), "path": folder, "syncedAt": "2026-11-22T10:00:00Z", "extensionVersion": "1.4.0"}
	if err := json.Unmarshal([]byte(read(t, RecordPath(env, "acme"))), &file); err != nil || !reflect.DeepEqual(file, wantFile) {
		t.Errorf("the record's file holds %v, %v, want %v", file, err, wantFile)
	}
	// A call that fails keeps the folder and the time of the last good one, and records the failure.
	rec, err = caller().Sync(context.Background(), env, acme, at.Add(time.Hour))
	// The second call was told the folder of the first answer, which is the one that gadfly reads: the
	// extension has to leave that folder as it is, whatever it builds beside it.
	if got := read(t, inUse); got != "set:"+folder+"\n" {
		t.Errorf("the second flavor call was told %q, want the folder on record", got)
	}
	want.TriedAt, want.LastError = "2026-11-22T11:00:00Z", "`acme-cli gadfly-extension flavor` exited with status 1: the network is down"
	if failed := failedOf(t, err); failed.Call != "flavor" || rec != want {
		t.Errorf("the failed sync: %+v, %+v, want %+v", failed, rec, want)
	}
	if got, _, _ := ReadRecord(env, "acme"); got != want {
		t.Errorf("the record after the failed sync: %+v", got)
	}
	// A caller whose own time is over asks nothing and records nothing: the extension was not started, so
	// no failure is its own.
	over, cancel := context.WithCancel(context.Background())
	cancel()
	asked := len(d.Calls("acme-cli"))
	if rec, err := caller().Sync(over, env, acme, at.Add(90*time.Minute)); !errors.Is(err, context.Canceled) || rec != want || len(d.Calls("acme-cli")) != asked {
		t.Errorf("a caller whose time is over: %+v, %v, and %d calls more", rec, err, len(d.Calls("acme-cli"))-asked)
	}
	if got, _, _ := ReadRecord(env, "acme"); got != want {
		t.Errorf("the record after a caller whose time was over: %+v", got)
	}
	// A call that answers again clears the failure.
	rec, err = caller().Sync(context.Background(), env, acme, at.Add(2*time.Hour))
	if want = (Record{Name: "acme", Folder: folder, SyncedAt: "2026-11-22T12:00:00Z", ExtensionVersion: "1.4.0"}); err != nil || rec != want {
		t.Errorf("the third sync: %+v, %v, want %+v", rec, err, want)
	}
	// An answer whose record cannot be written still comes back, with an error that says so: a review in a
	// sandbox goes on with the record in hand.
	d.Add("acme-cli", standin.Answer{When: when("flavor"), Stdout: `{"path": "` + folder + `"}`})
	records := filepath.Dir(RecordPath(env, "acme"))
	if err := os.Chmod(records, 0o555); err != nil {
		t.Fatal(err)
	}
	rec, err = caller().Sync(context.Background(), env, acme, at.Add(3*time.Hour))
	var notRecorded *NotRecorded
	if !errors.As(err, &notRecorded) || rec.SyncedAt != "2026-11-22T13:00:00Z" || rec.Folder != folder {
		t.Errorf("an answer that could not be recorded: %+v, %v", rec, err)
	}
	if got, _, _ := ReadRecord(env, "acme"); got != want {
		t.Errorf("the record that could not be written changed: %+v", got)
	}
	// So does a failure there.
	d.Add("acme-cli", standin.Answer{When: when("flavor"), Stderr: "the network is down\n", Status: 1})
	rec, err = caller().Sync(context.Background(), env, acme, at.Add(4*time.Hour))
	if failed := failedOf(t, err); rec.TriedAt != "2026-11-22T14:00:00Z" || rec.LastError == "" || rec.Folder != folder || failed.Call != "flavor" {
		t.Errorf("a failure that could not be recorded: %+v, %+v", rec, failed)
	}
	if err := os.Chmod(records, 0o755); err != nil {
		t.Fatal(err)
	}

	// A call that fails after another sync recorded an answer writes its failure onto that record. It never
	// puts back the folder that it read at its start: the extension may have removed that folder by now.
	// The other sync is one that could take no lock, as in a sandbox, and the stand-in writes its record.
	newer := filepath.Join(env.Home, "newer-flavor")
	if err := os.MkdirAll(newer, 0o755); err != nil {
		t.Fatal(err)
	}
	meanwhile := `{"version": 1, "path": "` + newer + `", "syncedAt": "2026-11-22T14:30:00Z", "extensionVersion": "1.5.0"}`
	d.Add("acme-cli", standin.Answer{When: when("flavor"), Stderr: "the network is down\n", Status: 1,
		Run: `echo '` + meanwhile + `' > '` + RecordPath(env, "acme") + `'`})
	rec, err = caller().Sync(context.Background(), env, acme, at.Add(4*time.Hour+45*time.Minute))
	onNewer := Record{Name: "acme", Folder: newer, SyncedAt: "2026-11-22T14:30:00Z", ExtensionVersion: "1.5.0",
		TriedAt: "2026-11-22T14:45:00Z", LastError: "`acme-cli gadfly-extension flavor` exited with status 1: the network is down"}
	if failed := failedOf(t, err); failed.Call != "flavor" || rec != onNewer {
		t.Errorf("a failure beside another sync's answer: %+v, want %+v", rec, onNewer)
	}
	if got, _, _ := ReadRecord(env, "acme"); got != onNewer {
		t.Errorf("the record after it: %+v, want %+v", got, onNewer)
	}
	want = onNewer

	// An extension that moved to another version of the API is a fault, and is recorded as a refresh that
	// failed: it is the event that the version is for, and a review's Coverage has to say it.
	d.Add("acme-cli", standin.Answer{When: when("describe"), Stdout: `{"name": "acme", "version": "2.0.0", "api": 2, "provides": ["flavor"]}`})
	rec, err = caller().Sync(context.Background(), env, acme, at.Add(5*time.Hour))
	var bad *Fault
	want.TriedAt, want.LastError = "2026-11-22T15:00:00Z", "the extension acme answers version 2 of the extension API, and this gadfly speaks version 1"
	if !errors.As(err, &bad) || rec != want {
		t.Errorf("another API version: %+v, %v, want %+v", rec, err, want)
	}
	if got, _, _ := ReadRecord(env, "acme"); got != want {
		t.Errorf("the record after another API version: %+v", got)
	}
	// Records lists the records by their files, with no word from the registry.
	if err := writeRecord(env, Record{Name: "other", Folder: "/flavors/other"}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(records, "notes.txt"), []byte("no record\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := Records(env); len(got) != 2 || got[0].Name != "acme" || got[0].Folder != want.Folder || got[1].Name != "other" || got[1].Folder != "/flavors/other" {
		t.Errorf("Records = %+v, want the two records", got)
	}
	// A record of another form than this gadfly reads is a fault, and names the file.
	if err := os.WriteFile(RecordPath(env, "acme"), []byte(`{"version": 2, "path": "/flavors/acme"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ReadRecord(env, "acme"); !errors.As(err, &bad) || !strings.Contains(bad.Msg, "has the version 2, and this gadfly reads version 1") {
		t.Errorf("a record of another form: %v", err)
	}

	// A first sync that fails records an extension with no folder.
	env, d = machine(t)
	d.Add("acme-cli", standin.Answer{When: when("describe"), Stdout: described}, standin.Answer{When: when("flavor"), Status: 2})
	rec, err = caller().Sync(context.Background(), env, acme, at)
	if failed := failedOf(t, err); failed.Call != "flavor" || rec.Folder != "" || rec.SyncedAt != "" || rec.TriedAt == "" || rec.LastError == "" {
		t.Errorf("a first sync that fails: %+v, %+v", failed, rec)
	}

	// How old a record is. One with no sync is older than any age.
	fresh := Record{SyncedAt: "2026-11-22T10:00:00Z"}
	if fresh.OlderThan(24*time.Hour, at.Add(23*time.Hour)) || !fresh.OlderThan(24*time.Hour, at.Add(25*time.Hour)) || !(Record{}).OlderThan(time.Hour, at) {
		t.Error("OlderThan judged a record wrongly")
	}
}

func TestOneSyncOfAnExtensionRunsAtATime(t *testing.T) {
	env, d := machine(t)
	first, second := filepath.Join(env.Home, "first"), filepath.Join(env.Home, "second")
	for _, dir := range []string{first, second} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	lockFile := filepath.Join(filepath.Dir(RecordPath(env, "acme")), "acme.lock")
	seen := filepath.Join(env.Home, "seen")
	d.Add("acme-cli",
		standin.Answer{When: when("describe"), Stdout: described},
		// The call leaves a file where the lock is there while it runs.
		standin.Answer{When: when("flavor"), Stdout: `{"path": "` + first + `"}`, Run: `test -f '` + lockFile + `' && touch '` + seen + `'`},
		// Every later call answers the second folder.
		standin.Answer{When: when("flavor"), Stdout: `{"path": "` + second + `"}`},
	)
	at := time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC)
	ctx := context.Background()
	rec, err := caller().Sync(ctx, env, acme, at)
	if err != nil || rec.Folder != first {
		t.Fatalf("the first sync: %+v, %v", rec, err)
	}
	if _, err := os.Stat(seen); err != nil {
		t.Errorf("the lock was not there while the extension was asked: %v", err)
	}
	if _, err := os.Stat(lockFile); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the lock is still there after the sync: %v", err)
	}

	// hold is the lock of another gadfly command that is running: this test's own process.
	hold := func() {
		t.Helper()
		text := `{"pid": ` + strconv.Itoa(os.Getpid()) + `, "started_at": "2026-11-22T10:00:00.000Z"}` + "\n"
		if err := os.WriteFile(lockFile, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// waiting gives a caller, and a channel that closes once its sync has found the lock held: the lock
	// asks whether the holder is running.
	waiting := func(shared bool) (Caller, chan struct{}) {
		found := make(chan struct{})
		var once sync.Once
		c := caller()
		c.Shared = shared
		c.alive = func(int) bool {
			once.Do(func() { close(found) })
			return true
		}
		return c, found
	}
	// behind runs a sync behind the lock of another command. Once the sync waits, the other command does
	// what it does, and lets go of the lock. It returns what the sync gave, and how many calls it made.
	behind := func(c Caller, found chan struct{}, hour int, other func() error) (Record, int, error) {
		t.Helper()
		hold()
		asked := len(d.Calls("acme-cli"))
		done := make(chan error, 1)
		go func() {
			<-found
			err := other()
			if rmErr := os.Remove(lockFile); err == nil {
				err = rmErr
			}
			done <- err
		}()
		rec, err := c.Sync(ctx, env, acme, at.Add(time.Duration(hour)*time.Hour))
		if e := <-done; e != nil {
			t.Fatal(e)
		}
		return rec, len(d.Calls("acme-cli")) - asked, err
	}
	nothing := func() error { return nil }
	records := func(rec Record) func() error {
		return func() error { return writeRecord(env, rec) }
	}

	// A command that a person ran waits for the other sync, and then asks the extension itself: the other
	// sync's answer can be that of another program, which `add` has just replaced.
	theirs := Record{Name: "acme", Folder: first, SyncedAt: "2026-11-22T10:30:00Z", ExtensionVersion: "1.5.0"}
	c, found := waiting(false)
	rec, calls, err := behind(c, found, 1, records(theirs))
	if err != nil || rec.Folder != second || rec.SyncedAt != "2026-11-22T11:00:00Z" || calls != 2 {
		t.Errorf("a command's sync behind another one's answer: %+v, %v, and %d calls, want its own answer from two", rec, err, calls)
	}

	// A shared sync takes the answer that the other one recorded, and asks nothing: reviews that start
	// together ask once. An answer is one with another time, or with another folder at the same time.
	for name, theirs := range map[string]Record{
		"another time":   {Name: "acme", Folder: second, SyncedAt: "2026-11-22T11:30:00Z", ExtensionVersion: "1.5.0"},
		"another folder": {Name: "acme", Folder: first, SyncedAt: "2026-11-22T11:00:00Z", ExtensionVersion: "1.4.0"},
	} {
		// Each case starts from the record of the sync before it.
		if err := writeRecord(env, Record{Name: "acme", Folder: second, SyncedAt: "2026-11-22T11:00:00Z", ExtensionVersion: "1.4.0"}); err != nil {
			t.Fatal(err)
		}
		c, found = waiting(true)
		rec, calls, err = behind(c, found, 2, records(theirs))
		if err != nil || rec != theirs || calls != 0 {
			t.Errorf("a shared sync behind an answer with %s: %+v, %v, and %d calls, want %+v and none", name, rec, err, calls, theirs)
		}
	}

	// Its own judge has to take that folder. The other sync can be that of another gadfly release, whose
	// folder this one cannot use: the shared sync then asks.
	c, found = waiting(true)
	c.Usable = func(_, folder string) error {
		if folder == first {
			return errors.New("supports another gadfly")
		}
		return nil
	}
	theirs = Record{Name: "acme", Folder: first, SyncedAt: "2026-11-22T12:30:00Z", ExtensionVersion: "1.5.0"}
	rec, calls, err = behind(c, found, 3, records(theirs))
	if err != nil || rec.Folder != second || rec.SyncedAt != "2026-11-22T13:00:00Z" || calls != 2 {
		t.Errorf("a shared sync behind an answer that it cannot use: %+v, %v, and %d calls", rec, err, calls)
	}

	// The other sync failed. A shared sync asks all the same: that failure can be the other command's
	// alone, by its gadfly version, its short time or its environment.
	failing := rec
	failing.TriedAt, failing.LastError = "2026-11-22T13:30:00Z", "the network is down"
	c, found = waiting(true)
	rec, calls, err = behind(c, found, 4, records(failing))
	if err != nil || rec.LastError != "" || rec.SyncedAt != "2026-11-22T14:00:00Z" || calls != 2 {
		t.Errorf("a shared sync behind a failure: %+v, %v, and %d calls, want its own answer from two", rec, err, calls)
	}
	// The other sync recorded nothing new at all, so a shared sync asks.
	c, found = waiting(true)
	rec, calls, err = behind(c, found, 7, nothing)
	if err != nil || rec.SyncedAt != "2026-11-22T17:00:00Z" || calls != 2 {
		t.Errorf("a shared sync behind one that recorded nothing: %+v, %v, and %d calls", rec, err, calls)
	}

	// A lock that a command left when it died is taken over.
	hold()
	gone := caller()
	gone.alive = func(int) bool { return false }
	rec, err = gone.Sync(ctx, env, acme, at.Add(8*time.Hour))
	if err != nil || rec.SyncedAt != "2026-11-22T18:00:00Z" {
		t.Errorf("a sync behind a dead command's lock: %+v, %v", rec, err)
	}
	if _, err := os.Stat(lockFile); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the lock is still there after that sync: %v", err)
	}
	// A caller whose time ends as its sync gets the lock asks nothing: here the look at the dead holder
	// is where the time ends.
	hold()
	ending, stop := context.WithCancel(ctx)
	late := caller()
	late.alive = func(int) bool {
		stop()
		return false
	}
	asked := len(d.Calls("acme-cli"))
	if _, err := late.Sync(ending, env, acme, at.Add(8*time.Hour+30*time.Minute)); !errors.Is(err, context.Canceled) || len(d.Calls("acme-cli")) != asked {
		t.Errorf("a caller whose time ended as it got the lock: %v, and %d calls", err, len(d.Calls("acme-cli"))-asked)
	}
	if _, err := os.Stat(lockFile); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the lock is still there after that sync: %v", err)
	}

	// So is a lock that nobody touches, though a process with its id is running: another program can have
	// the id of a command that was killed. The sync watches the lock stay as it is, and then takes it.
	hold()
	patient := caller()
	patient.silence = 300 * time.Millisecond
	began := time.Now()
	rec, err = patient.Sync(ctx, env, acme, at.Add(9*time.Hour))
	if took := time.Since(began); err != nil || rec.SyncedAt != "2026-11-22T19:00:00Z" || took < 300*time.Millisecond || took > 10*time.Second {
		t.Errorf("a sync behind a lock that nobody touches: %+v, %v, after %s", rec, err, took)
	}

	// A sync whose two calls have less time than a left lock takes to show still waits for that long: with
	// one second for each call, it takes the lock over after two and a fifth.
	hold()
	brief := caller()
	brief.Limits = Limits{Describe: time.Second, Checks: time.Second, Flavor: time.Second}
	brief.silence, brief.grace = 2200*time.Millisecond, 100*time.Millisecond
	rec, err = brief.Sync(ctx, env, acme, at.Add(9*time.Hour+30*time.Minute))
	if err != nil || rec.SyncedAt != "2026-11-22T19:30:00Z" {
		t.Errorf("a sync with short limits behind a lock that nobody touches: %+v, %v", rec, err)
	}
	// A lock's file that holds nothing, as one that a command left when it died as it made it, is watched
	// in the same way, and then removed.
	if err := os.WriteFile(lockFile, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	began = time.Now()
	rec, err = patient.Sync(ctx, env, acme, at.Add(9*time.Hour+45*time.Minute))
	if took := time.Since(began); err != nil || rec.SyncedAt != "2026-11-22T19:45:00Z" || took < 300*time.Millisecond || took > 10*time.Second {
		t.Errorf("a sync behind a lock's file that holds nothing: %+v, %v, after %s", rec, err, took)
	}
	if _, err := os.Stat(lockFile); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the lock is still there after that sync: %v", err)
	}

	// Where such a file cannot be cleared, as while another process is taking the lock over, the sync waits
	// like behind any other lock, and gives up when its time is over.
	if err := os.WriteFile(lockFile, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(lockFile+".takeover", 0o755); err != nil {
		t.Fatal(err)
	}
	stuck := caller()
	stuck.Limits = Limits{Describe: 50 * time.Millisecond, Checks: 50 * time.Millisecond, Flavor: 50 * time.Millisecond}
	stuck.grace, stuck.silence = 50*time.Millisecond, 100*time.Millisecond
	began = time.Now()
	_, err = stuck.Sync(ctx, env, acme, at.Add(9*time.Hour+50*time.Minute))
	var gaveUp *Busy
	if took := time.Since(began); !errors.As(err, &gaveUp) || took > 5*time.Second {
		t.Errorf("a sync behind a file that cannot be cleared: %v, after %s", err, took)
	}
	for _, left := range []string{lockFile + ".takeover", lockFile} {
		if err := os.Remove(left); err != nil {
			t.Fatal(err)
		}
	}

	// A lock that other commands hold for as long as a sync can wait: nothing is asked and nothing is
	// written, and the record that comes back holds the failure for the caller to show.
	hold()
	quick := caller()
	quick.Limits = Limits{Describe: 50 * time.Millisecond, Checks: 50 * time.Millisecond, Flavor: 50 * time.Millisecond}
	quick.grace, quick.silence = 50*time.Millisecond, 100*time.Millisecond
	// The lock is touched at each look, as by commands that hold it one after another. The first of them
	// records an answer meanwhile, and the extension may then remove the folder of the answer before.
	kept := Record{Name: "acme", Folder: first, SyncedAt: "2026-11-22T19:30:00Z", ExtensionVersion: "1.6.0"}
	var once sync.Once
	quick.alive = func(int) bool {
		once.Do(func() { _ = writeRecord(env, kept) })
		now := time.Now()
		_ = os.Chtimes(lockFile, now, now)
		return true
	}
	asked = len(d.Calls("acme-cli"))
	rec, err = quick.Sync(ctx, env, acme, at.Add(10*time.Hour))
	var busy *Busy
	if !errors.As(err, &busy) || busy.Path != lockFile || len(d.Calls("acme-cli")) != asked {
		t.Fatalf("a sync behind a lock that is not let go: %+v, %v, and %d calls", rec, err, len(d.Calls("acme-cli"))-asked)
	}
	// The record in hand is the one of now, and not the one that the sync read before it waited.
	inHand := kept
	inHand.TriedAt, inHand.LastError = "2026-11-22T20:00:00Z", err.Error()
	if rec != inHand {
		t.Errorf("the record in hand = %+v, want %+v", rec, inHand)
	}
	if got, want := busy.Fix(), "if no gadfly command is running, delete "+lockFile; got != want {
		t.Errorf("the fix = %q, want %q", got, want)
	}
	if !strings.HasPrefix(err.Error(), "another gadfly command is still asking the extension acme for its flavor: ") {
		t.Errorf("the error = %q", err)
	}
	if got, _, _ := ReadRecord(env, "acme"); got != kept {
		t.Errorf("the record changed behind a lock that was not let go: %+v", got)
	}
	// A caller whose own time is over while it waits is told so.
	hold()
	over, cancel := context.WithTimeout(ctx, 150*time.Millisecond)
	defer cancel()
	if rec, err := caller().Sync(over, env, acme, at.Add(11*time.Hour)); !errors.Is(err, context.DeadlineExceeded) || rec != kept || len(d.Calls("acme-cli")) != asked {
		t.Errorf("a caller whose time is over while it waits: %+v, %v", rec, err)
	}
	if err := os.Remove(lockFile); err != nil {
		t.Fatal(err)
	}

	// A sync whose lock another command took over while it was in its call writes no record: that command
	// can have recorded a later answer. Here the call itself puts another process's lock in its place.
	later := Record{Name: "acme", Folder: first, SyncedAt: "2026-11-22T21:30:00Z", ExtensionVersion: "1.7.0"}
	if err := writeRecord(env, later); err != nil {
		t.Fatal(err)
	}
	taken := `printf '{"pid": 1, "started_at": "2026-11-22T21:30:00.000Z"}\n' > '` + lockFile + `'`
	d.Add("acme-cli", standin.Answer{When: when("flavor"), Stdout: `{"path": "` + second + `"}`, Run: taken})
	rec, err = caller().Sync(ctx, env, acme, at.Add(12*time.Hour))
	// What comes back is the record on file, which is the other command's.
	var lost *Overtaken
	if !errors.As(err, &lost) || rec != later {
		t.Errorf("an answer of a sync that lost its lock: %+v, %v, want the record on file %+v", rec, err, later)
	}
	if got, _, _ := ReadRecord(env, "acme"); got != later {
		t.Errorf("the record was written over by a sync that had lost its lock: %+v, want %+v", got, later)
	}
	if err := os.Remove(lockFile); err != nil {
		t.Fatal(err)
	}
	// Where the record cannot be read at that moment, the read's error comes back, and not an answer that
	// is on no file.
	d.Add("acme-cli", standin.Answer{When: when("flavor"), Stdout: `{"path": "` + second + `"}`,
		Run: taken + `; echo '{"version": 99}' > '` + RecordPath(env, "acme") + `'`})
	rec, err = caller().Sync(ctx, env, acme, at.Add(12*time.Hour+30*time.Minute))
	var overtaken *Overtaken
	if err == nil || errors.As(err, &overtaken) || rec != (Record{}) {
		t.Errorf("a sync that lost its lock beside a record that cannot be read: %+v, %v", rec, err)
	}
	if err := writeRecord(env, later); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(lockFile); err != nil {
		t.Fatal(err)
	}
	// So does a failure of such a sync.
	d.Add("acme-cli", standin.Answer{When: when("flavor"), Stderr: "the network is down\n", Status: 1, Run: taken})
	rec, err = caller().Sync(ctx, env, acme, at.Add(13*time.Hour))
	if failed := failedOf(t, err); rec.TriedAt != "2026-11-22T23:00:00Z" || failed.Call != "flavor" {
		t.Errorf("a failure of a sync that lost its lock: %+v, %+v", rec, failed)
	}
	if got, _, _ := ReadRecord(env, "acme"); got != later {
		t.Errorf("the record was written over by a failure of a sync that had lost its lock: %+v", got)
	}
	if err := os.Remove(lockFile); err != nil {
		t.Fatal(err)
	}
}

func TestASyncThatIsAtWorkKeepsItsLockHoweverLongAnotherOneWaits(t *testing.T) {
	// The first sync is in a call that takes longer than the second one is ready to watch a lock stay
	// untouched. The first touches its lock while it works, so the second waits for it, and the two calls
	// never run at one time.
	env, d := machine(t)
	folder := filepath.Join(env.Home, "flavor")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	order := filepath.Join(env.Home, "order")
	d.Add("acme-cli",
		standin.Answer{When: when("describe"), Stdout: described},
		standin.Answer{When: when("flavor"), Stdout: `{"path": "` + folder + `"}`,
			Run: `echo 'first begins' >> '` + order + `'; sleep 2.5; echo 'first ends' >> '` + order + `'`},
		standin.Answer{When: when("flavor"), Stdout: `{"path": "` + folder + `"}`, Run: `echo 'second begins' >> '` + order + `'`},
	)
	at := time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC)
	c := caller()
	c.silence = time.Second
	first := make(chan error, 1)
	go func() {
		_, err := c.Sync(context.Background(), env, acme, at)
		first <- err
	}()
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if b, err := os.ReadFile(order); err == nil && len(b) > 0 {
			break
		}
		if time.Now().After(end) {
			t.Fatal("the first sync never reached its call")
		}
	}
	if _, err := c.Sync(context.Background(), env, acme, at.Add(time.Hour)); err != nil {
		t.Errorf("the second sync: %v", err)
	}
	if err := <-first; err != nil {
		t.Errorf("the first sync: %v", err)
	}
	if got, want := read(t, order), "first begins\nfirst ends\nsecond begins\n"; got != want {
		t.Errorf("the calls ran in the order %q, want %q", got, want)
	}
}

func TestDueReadsTheSettingAndTheLimitsComeFromTheSettings(t *testing.T) {
	env, _ := machine(t)
	s, err := settings.Load(env)
	if err != nil {
		t.Fatal(err)
	}
	// The default is the daily precheck alone.
	for when, want := range map[string]bool{OnPrecheck: true, OnSweep: false, OnReview: false} {
		if got, err := Due(s, when); err != nil || got != want {
			t.Errorf("Due(%s) = %v, %v, want %v", when, got, err, want)
		}
	}
	limits, err := LimitsFrom(s)
	if want := (Limits{Describe: 5 * time.Second, Checks: 30 * time.Second, Flavor: 120 * time.Second}); err != nil || limits != want {
		t.Errorf("limits = %+v, %v, want %+v", limits, err, want)
	}
	path := settings.FilePath(env)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"extensions": {"syncOn": ["sweep", "review"], "flavorSeconds": 9}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if s, err = settings.Load(env); err != nil {
		t.Fatal(err)
	}
	for when, want := range map[string]bool{OnPrecheck: false, OnSweep: true, OnReview: true} {
		if got, err := Due(s, when); err != nil || got != want {
			t.Errorf("with the setting, Due(%s) = %v, %v, want %v", when, got, err, want)
		}
	}
	if limits, err = LimitsFrom(s); err != nil || limits.Flavor != 9*time.Second {
		t.Errorf("limits with the setting = %+v, %v", limits, err)
	}
}
