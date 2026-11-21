package settings

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func fileText(t *testing.T, env Env) string {
	t.Helper()
	b, err := os.ReadFile(FilePath(env))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestSetWritesANestedObjectAndCreatesTheFile(t *testing.T) {
	env := machine(t, "", nil)
	if v, _, err := Set(env, "batch.max", []string{"2"}); err != nil || v != 2 {
		t.Fatalf("value %v, err %v", v, err)
	}
	if _, _, err := Set(env, "orgs", []string{"acme", "other"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Set(env, "update.notice", []string{"false"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Set(env, "batch.confirmSeconds", []string{"1.5"}); err != nil {
		t.Fatal(err)
	}
	want := `{
  "batch": {
    "confirmSeconds": 1.5,
    "max": 2
  },
  "orgs": [
    "acme",
    "other"
  ],
  "update": {
    "notice": false
  }
}
`
	if got := fileText(t, env); got != want {
		t.Errorf("file:\n%s\nwant:\n%s", got, want)
	}
	s := load(t, env)
	if got := resolve(t, s, "orgs"); !reflect.DeepEqual(got, Value{V: []string{"acme", "other"}, Source: "file"}) {
		t.Errorf("orgs = %+v", got)
	}
}

func TestSetOnAListReplacesTheList(t *testing.T) {
	env := machine(t, `{"orgs": ["one", "two", "three"]}`, nil)
	if _, _, err := Set(env, "orgs", []string{"four"}); err != nil {
		t.Fatal(err)
	}
	if got := resolve(t, load(t, env), "orgs"); !reflect.DeepEqual(got.V, []string{"four"}) {
		t.Errorf("orgs = %v, want the new list alone", got.V)
	}
	// No value writes an empty list.
	if v, _, err := Set(env, "orgs", nil); err != nil || !reflect.DeepEqual(v, []string{}) {
		t.Fatalf("value %#v, err %v", v, err)
	}
	if got := fileText(t, env); got != "{\n  \"orgs\": []\n}\n" {
		t.Errorf("file = %q", got)
	}
}

func TestSetRefusesAKeyThatTheTableLacks(t *testing.T) {
	env := machine(t, `{"batch": {"max": 2}}`, nil)
	before := fileText(t, env)
	for _, path := range []string{"batch.maximum", "batch", "nope", "lensModels.claude", "lensModels.claude.default.extra"} {
		_, _, err := Set(env, path, []string{"1"})
		var refused *Refused
		if !errors.As(err, &refused) || !strings.Contains(refused.Msg, "is not a setting") {
			t.Errorf("%s: err = %v, want a refusal", path, err)
		}
	}
	if got := fileText(t, env); got != before {
		t.Errorf("a refused set changed the file:\n%s", got)
	}
}

func TestSetRefusesAValueThatFailsItsCheck(t *testing.T) {
	env := machine(t, "", nil)
	for _, c := range []struct {
		path  string
		words []string
		want  string
	}{
		{"batch.max", []string{"0"}, "the value for batch.max is not valid: must be at least 1"},
		{"batch.max", []string{"two"}, `the value for batch.max is not valid: "two" is not a whole number`},
		{"batch.max", []string{"2.5"}, `the value for batch.max is not valid: "2.5" is not a whole number`},
		{"update.notice", []string{"yes"}, `the value for update.notice is not valid: "yes" is not true or false`},
		{"batch.confirmSeconds", []string{"0"}, "the value for batch.confirmSeconds is not valid: must be above 0"},
		{"update.attestation", []string{"always"}, `the value for update.attestation is not valid: "always" is not one of when-present, required`},
		{"orgs", []string{"acme", "bad org"}, `the value for orgs is not valid: "bad org" is not letters, digits and dashes only`},
		{"flavor", []string{"/no/such/folder"}, `the value for flavor is not valid: "/no/such/folder" is not a folder`},
		{"sweep.checkSeconds", []string{"60"}, "the value for sweep.checkSeconds is not valid: sweep.checkSeconds (60) must be below bot.precheckSeconds (60)"},
		{"bot.precheckSeconds", []string{"45"}, "the value for bot.precheckSeconds is not valid: sweep.checkSeconds (45) must be below bot.precheckSeconds (45)"},
		{"lensModels.codex.default", []string{"x"}, `the value for lensModels.codex.default is not valid: the harness "codex" is not one of claude, pi`},
		{"lensModels", []string{"x"}, "lensModels is set one value at a time"},
	} {
		_, _, err := Set(env, c.path, c.words)
		var refused *Refused
		if !errors.As(err, &refused) {
			t.Errorf("%s %q: err = %v, want a refusal", c.path, c.words, err)
			continue
		}
		if refused.Msg != c.want {
			t.Errorf("%s %q: %q, want %q", c.path, c.words, refused.Msg, c.want)
		}
	}
	if _, err := os.Stat(FilePath(env)); err == nil {
		t.Error("a refused set created the file")
	}
}

func TestSetAsksForOneValueWhereTheKeyTakesOne(t *testing.T) {
	env := machine(t, "", nil)
	for _, c := range []struct {
		path  string
		words []string
	}{
		{"batch.max", nil},
		{"batch.max", []string{"1", "2"}},
		{"bot.name", []string{"Two", "Words"}},
		{"lensModels.claude.default", nil},
	} {
		_, _, err := Set(env, c.path, c.words)
		var bad *BadUse
		if !errors.As(err, &bad) || !strings.Contains(bad.Msg, "takes one value") {
			t.Errorf("%s %q: err = %v, want a usage error", c.path, c.words, err)
		}
	}
}

func TestSetOneModelAtATime(t *testing.T) {
	env := machine(t, "", nil)
	if _, _, err := Set(env, "lensModels.claude.second-opinion", []string{"fable"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Set(env, "lensModels.pi.default", []string{"some/model"}); err != nil {
		t.Fatal(err)
	}
	want := map[string]map[string]string{"claude": {"second-opinion": "fable"}, "pi": {"default": "some/model"}}
	if got := resolve(t, load(t, env), "lensModels"); !reflect.DeepEqual(got.V, want) {
		t.Errorf("lensModels = %v, want %v", got.V, want)
	}
	if removed, err := Unset(env, "lensModels.pi.default"); err != nil || !removed {
		t.Fatalf("removed %v, err %v", removed, err)
	}
	want = map[string]map[string]string{"claude": {"second-opinion": "fable"}}
	if got := resolve(t, load(t, env), "lensModels"); !reflect.DeepEqual(got.V, want) {
		t.Errorf("lensModels after unset = %v, want %v", got.V, want)
	}
}

func TestSetNamesAVariableThatWins(t *testing.T) {
	env := machine(t, "", map[string]string{"REVIEW_BATCH_REVIEW_CMD": "/from-variable"})
	_, variable, err := Set(env, "batch.reviewCommand", []string{"/from-file"})
	if err != nil || variable != "REVIEW_BATCH_REVIEW_CMD" {
		t.Errorf("variable %q, err %v", variable, err)
	}
	if _, variable, err = Set(env, "batch.max", []string{"2"}); err != nil || variable != "" {
		t.Errorf("variable %q, err %v", variable, err)
	}
}

func TestSetKeepsWhatItDoesNotKnow(t *testing.T) {
	// An older gadfly that sets a key leaves a newer gadfly's key, and an exact number, as they were written.
	env := machine(t, `{"futureKey": {"deep": 12345678901234567890}, "batch": {"future": 1.50}}`, nil)
	if _, _, err := Set(env, "batch.max", []string{"3"}); err != nil {
		t.Fatal(err)
	}
	got := fileText(t, env)
	for _, want := range []string{`"deep": 12345678901234567890`, `"future": 1.50`, `"max": 3`} {
		if !strings.Contains(got, want) {
			t.Errorf("the file lacks %s:\n%s", want, got)
		}
	}
}

func TestUnset(t *testing.T) {
	env := machine(t, `{"batch": {"max": 2}, "orgs": ["acme"], "futureKey": true}`, nil)
	if removed, err := Unset(env, "batch.max"); err != nil || !removed {
		t.Fatalf("removed %v, err %v", removed, err)
	}
	// The object that the removal left empty goes too.
	if got := fileText(t, env); strings.Contains(got, "batch") {
		t.Errorf("the empty object stayed:\n%s", got)
	}
	// A key that the table lacks can be removed, which is the fix that doctor prints.
	if removed, err := Unset(env, "futureKey"); err != nil || !removed {
		t.Fatalf("removed %v, err %v", removed, err)
	}
	before := fileText(t, env)
	for _, path := range []string{"batch.max", "nope", "orgs.acme", "bot.name"} {
		if removed, err := Unset(env, path); err != nil || removed {
			t.Errorf("%s: removed %v, err %v; want not set and no error", path, removed, err)
		}
	}
	if got := fileText(t, env); got != before {
		t.Errorf("an unset of a key that was not set changed the file:\n%s", got)
	}
	// With no file, nothing is created.
	empty := machine(t, "", nil)
	if removed, err := Unset(empty, "batch.max"); err != nil || removed {
		t.Errorf("removed %v, err %v", removed, err)
	}
	if _, err := os.Stat(FilePath(empty)); err == nil {
		t.Error("unset created the file")
	}
}

func TestInitWritesTheVariablesThatAreSet(t *testing.T) {
	flavor := t.TempDir()
	env := machine(t, "", map[string]string{
		"GADFLY_OVERLAY":               flavor,
		"GADFLY_CLONE_ROOT":            "/a:/b",
		"GITHUB_ORGS":                  "acme other",
		"REVIEW_BATCH_LOUPE_CMDS":      "",
		"REVIEW_BATCH_CONFIRM_S":       "900",
		"REVIEW_BATCH_REVIEW_CMD":      "",
		"REVIEW_BATCH_TICKET_PROJECTS": "abc",
		"UNRELATED":                    "x",
	})
	path, keys, err := Init(env, false)
	if err != nil {
		t.Fatal(err)
	}
	if path != FilePath(env) {
		t.Errorf("path = %q", path)
	}
	wantKeys := []string{"flavor", "cloneRoots", "orgs", "batch.loupeCommands", "batch.ticketProjects", "batch.confirmSeconds"}
	if !reflect.DeepEqual(keys, wantKeys) {
		t.Errorf("keys = %q, want %q", keys, wantKeys)
	}
	// With the variables gone, the file gives the same values.
	later := vars(env.Home, map[string]string{"XDG_CONFIG_HOME": filepath.Join(env.Home, "config")})
	s := load(t, later)
	for path, want := range map[string]any{
		"flavor":               flavor,
		"cloneRoots":           []string{"/a", "/b"},
		"orgs":                 []string{"acme", "other"},
		"batch.loupeCommands":  []string{},
		"batch.ticketProjects": []string{"ABC"},
		"batch.confirmSeconds": 900.0,
		"batch.reviewCommand":  "/gadfly:gadfly-review-pr",
	} {
		if got := resolve(t, s, path); !reflect.DeepEqual(got.V, want) {
			t.Errorf("%s = %#v, want %#v", path, got.V, want)
		}
	}
}

func TestInitWithNoVariableWritesAnEmptyObject(t *testing.T) {
	env := machine(t, "", map[string]string{"GADFLY_FLAVOR": ""})
	_, keys, err := Init(env, false)
	if err != nil || len(keys) != 0 {
		t.Fatalf("keys %q, err %v", keys, err)
	}
	if got := fileText(t, env); got != "{}\n" {
		t.Errorf("file = %q", got)
	}
}

func TestInitRefusesAFileThatExists(t *testing.T) {
	env := machine(t, `{"batch": {"max": 2}}`, map[string]string{"GITHUB_ORGS": "acme"})
	_, _, err := Init(env, false)
	var refused *Refused
	if !errors.As(err, &refused) || !strings.HasSuffix(refused.Msg, "settings.json exists") || refused.Fix != "gadfly settings init --force" {
		t.Fatalf("err = %#v, want a refusal with the fix", err)
	}
	if got := fileText(t, env); !strings.Contains(got, `"max": 2`) {
		t.Errorf("a refused init changed the file:\n%s", got)
	}
	if _, _, err := Init(env, true); err != nil {
		t.Fatal(err)
	}
	if got := fileText(t, env); strings.Contains(got, "max") || !strings.Contains(got, "acme") {
		t.Errorf("init --force did not replace the file:\n%s", got)
	}
}

func TestInitRefusesAVariableThatFailsItsCheck(t *testing.T) {
	env := machine(t, "", map[string]string{"GITHUB_ORGS": "bad/org"})
	_, _, err := Init(env, false)
	var invalid *Invalid
	if !errors.As(err, &invalid) || invalid.Key != "orgs" {
		t.Fatalf("err = %v, want an invalid orgs", err)
	}
	if _, err := os.Stat(FilePath(env)); err == nil {
		t.Error("init wrote a file with a value that fails its check")
	}
}

func TestAWriteThatIsInterruptedLeavesTheOldFileWhole(t *testing.T) {
	env := machine(t, `{"batch": {"max": 2}}`, nil)
	before := fileText(t, env)
	failing := func(string, string) error { return errors.New("the disk went away") }
	err := writeWith(FilePath(env), map[string]any{"batch": map[string]any{"max": 9}}, failing)
	if err == nil || !strings.Contains(err.Error(), "the disk went away") {
		t.Fatalf("err = %v", err)
	}
	if got := fileText(t, env); got != before {
		t.Errorf("the old file changed:\n%s", got)
	}
	entries, err := os.ReadDir(ConfigDir(env))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "settings.json" {
		t.Errorf("the temporary file was left behind: %v", entries)
	}
}

func TestFlattenWalksOnlyTheGroupsOfTheTable(t *testing.T) {
	raw := map[string]any{
		"flavor": "/x",
		"batch":  map[string]any{"max": 1, "future": map[string]any{"a": 1}},
		"bot":    "not an object",
		"zzz":    map[string]any{"a": 1},
	}
	known, unknown := flatten(raw)
	if !reflect.DeepEqual(known, map[string]any{"flavor": "/x", "batch.max": 1}) {
		t.Errorf("known = %v", known)
	}
	if want := []string{"batch.future", "bot", "zzz"}; !reflect.DeepEqual(unknown, want) {
		t.Errorf("unknown = %q, want %q", unknown, want)
	}
}

func TestPutRefusesAMemberThatIsNotAnObject(t *testing.T) {
	env := machine(t, `{"batch": "oops"}`, nil)
	if _, _, err := Set(env, "batch.max", []string{"2"}); err == nil || !strings.Contains(err.Error(), "is not an object") {
		t.Errorf("err = %v", err)
	}
}
