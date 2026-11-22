package extension

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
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

var acme = Entry{Name: "acme", Program: "acme-cli", Args: []string{"gadfly-extension"}}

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
	if err := Add(env, acme, []string{"doctor", "settings"}); err != nil {
		t.Fatal(err)
	}
	other := Entry{Name: "tools-2", Program: "/opt/tools/bin/tools"}
	if err := Add(env, other, nil); err != nil {
		t.Fatal(err)
	}
	// The same name again replaces the entry, so that a tool's setup can run the command twice.
	moved := Entry{Name: "acme", Program: "/opt/acme/bin/acme-cli", Args: []string{"gadfly-extension", "--quiet"}}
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
		err := Add(env, Entry{Name: name, Program: "x"}, []string{"doctor", "flavor"})
		var refusal *Refusal
		if !errors.As(err, &refusal) || !strings.Contains(refusal.Msg, want) {
			t.Errorf("%q: err = %v, want a refusal with %q", name, err, want)
		}
	}
	// A name of the longest length, and one with digits and hyphens, are names.
	for _, name := range []string{strings.Repeat("a", 32), "acme-tools-2"} {
		if err := Add(env, Entry{Name: name, Program: "x"}, nil); err != nil {
			t.Errorf("%q: %v", name, err)
		}
	}
	var refusal *Refusal
	if err := Add(env, Entry{Name: "acme"}, nil); !errors.As(err, &refusal) || !strings.Contains(refusal.Msg, "has no program") {
		t.Errorf("no program: err = %v", err)
	}
}

func TestARegistryThatCannotBeTrustedIsAFault(t *testing.T) {
	for name, c := range map[string]struct {
		text string
		mode os.FileMode
		want string
	}{
		"a file that others can write":    {`{"extensions": []}`, 0o666, "is not a file of your own that only you can write"},
		"a file that the group can write": {`{"extensions": []}`, 0o660, "is not a file of your own that only you can write"},
		"a file that is no JSON":          {`{"extensions": [`, 0o600, "is not one JSON object"},
		"a name that is none":             {`{"extensions": [{"name": "../x", "program": "x"}]}`, 0o600, "is no extension's name"},
		"an entry with no program":        {`{"extensions": [{"name": "acme"}]}`, 0o600, "no program"},
		"a name that comes twice":         {`{"extensions": [{"name": "acme", "program": "a"}, {"name": "acme", "program": "b"}]}`, 0o600, "twice"},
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
		// Nothing is added to such a file either.
		if err := Add(env, acme, nil); !errors.As(err, &bad) {
			t.Errorf("%s: Add: err = %v, want the fault", name, err)
		}
	}
	// A link in the file's place is no regular file of the user's own.
	env, _ := machine(t)
	path := FilePath(env)
	elsewhere := filepath.Join(t.TempDir(), "extensions.json")
	if err := os.WriteFile(elsewhere, []byte(`{"extensions": []}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, path); err != nil {
		t.Fatal(err)
	}
	var bad *Fault
	if _, err := List(env); !errors.As(err, &bad) {
		t.Errorf("a link: err = %v, want a fault", err)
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
		"what it prints is no JSON":     {standin.Answer{Stdout: "hello\n"}, "is not one JSON object"},
		"two objects":                   {standin.Answer{Stdout: described + "\n" + described}, "more than one JSON object"},
		"a status other than 0":         {standin.Answer{Stdout: described, Stderr: "no license\nmore\n", Status: 3}, "exited with status 3: no license"},
		"it provides something unknown": {standin.Answer{Stdout: `{"name": "acme", "api": 1, "provides": ["lenses"]}`}, `provides "lenses"`},
	} {
		_, d = machine(t)
		d.Add("acme-cli", c.answer)
		_, err := caller().Describe(context.Background(), acme)
		if failed := failedOf(t, err); !strings.Contains(failed.Reason, c.want) || failed.Call != "describe" || failed.Name != "acme" {
			t.Errorf("%s: %+v, want %q in the reason", name, failed, c.want)
		}
	}
	// The program is not on PATH.
	standin.Only(t)
	if failed := failedOf(t, func() error { _, err := caller().Describe(context.Background(), acme); return err }()); !strings.Contains(failed.Reason, "is not on PATH") {
		t.Errorf("a missing program: %+v", failed)
	}
	// A call that hangs counts as failed once its limit is over.
	_, d = machine(t)
	d.Add("acme-cli", standin.Answer{Run: "/bin/sleep 20"})
	slow := caller()
	slow.Limits.Describe = 300 * time.Millisecond
	began := time.Now()
	_, err = slow.Describe(context.Background(), acme)
	if failed := failedOf(t, err); !strings.Contains(failed.Reason, "ran past its limit") || time.Since(began) > 10*time.Second {
		t.Errorf("a call that hangs: %+v, after %s", failed, time.Since(began))
	}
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
	d.Add("acme-cli",
		standin.Answer{When: when("describe"), Stdout: described},
		// The first sync answers, the second fails, the third answers again.
		standin.Answer{When: when("flavor"), Stdout: `{"path": "` + folder + `"}`},
		standin.Answer{When: when("flavor"), Stderr: "the network is down\n", Status: 1},
		standin.Answer{When: when("flavor"), Stdout: `{"path": "` + folder + `"}`},
	)
	at := time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC)
	if _, found, err := ReadRecord(env, "acme"); err != nil || found {
		t.Errorf("before any sync: found %v, %v", found, err)
	}
	rec, err := caller().Sync(context.Background(), env, acme, at)
	want := Record{Name: "acme", Folder: folder, SyncedAt: "2026-11-22T10:00:00Z", Version: "1.4.0"}
	if err != nil || rec != want {
		t.Errorf("the first sync: %+v, %v, want %+v", rec, err, want)
	}
	if read, found, err := ReadRecord(env, "acme"); err != nil || !found || read != want {
		t.Errorf("the record: %+v, %v, %v", read, found, err)
	}
	// A call that fails keeps the folder and the time of the last good one, and records the failure.
	rec, err = caller().Sync(context.Background(), env, acme, at.Add(time.Hour))
	want.TriedAt, want.LastError = "2026-11-22T11:00:00Z", "`acme-cli gadfly-extension flavor` exited with status 1: the network is down"
	if failed := failedOf(t, err); failed.Call != "flavor" || rec != want {
		t.Errorf("the failed sync: %+v, %+v, want %+v", failed, rec, want)
	}
	if read, _, _ := ReadRecord(env, "acme"); read != want {
		t.Errorf("the record after the failed sync: %+v", read)
	}
	// A call that answers again clears the failure.
	rec, err = caller().Sync(context.Background(), env, acme, at.Add(2*time.Hour))
	if want = (Record{Name: "acme", Folder: folder, SyncedAt: "2026-11-22T12:00:00Z", Version: "1.4.0"}); err != nil || rec != want {
		t.Errorf("the third sync: %+v, %v, want %+v", rec, err, want)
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
