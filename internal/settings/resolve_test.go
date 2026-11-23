package settings

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// machine gives a test a home folder, a settings file with the given text (none when the text is empty) and
// the given variables.
func machine(t *testing.T, file string, set map[string]string) Env {
	t.Helper()
	home := t.TempDir()
	all := map[string]string{"XDG_CONFIG_HOME": filepath.Join(home, "config")}
	for name, value := range set {
		all[name] = value
	}
	env := vars(home, all)
	if file != "" {
		if err := os.MkdirAll(ConfigDir(env), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(FilePath(env), []byte(file), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return env
}

func load(t *testing.T, env Env) *Settings {
	t.Helper()
	s, err := Load(env)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func resolve(t *testing.T, s *Settings, path string) Value {
	t.Helper()
	v, err := s.Resolve(path)
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return v
}

func TestEachSourceWinsInItsOrder(t *testing.T) {
	file := `{"batch": {"reviewCommand": "/from-file", "max": 2}}`
	flavor := func(key string) (any, string, bool) {
		switch key {
		case "batch.reviewCommand":
			return "/from-flavor", "acme", true
		case "batch.max":
			return 3, "acme", true
		case "bot.name":
			return "Acme Reviewer", "acme", true
		}
		return nil, "", false
	}

	s := load(t, machine(t, file, map[string]string{"REVIEW_BATCH_REVIEW_CMD": "/from-variable"}))
	s.FlavorDefaults = flavor
	for path, want := range map[string]Value{
		"batch.reviewCommand": {V: "/from-variable", Source: "variable"},
		"batch.max":           {V: 2, Source: "file"},
		"bot.name":            {V: "Acme Reviewer", Source: "flavor acme"},
		"bot.project":         {V: "code-reviews", Source: "built-in"},
		"orgs":                {V: nil, Source: "built-in"},
	} {
		if got := resolve(t, s, path); !reflect.DeepEqual(got, want) {
			t.Errorf("%s = %+v, want %+v", path, got, want)
		}
	}

	// With no variable, the file wins over the flavor.
	s = load(t, machine(t, file, nil))
	s.FlavorDefaults = flavor
	if got := resolve(t, s, "batch.reviewCommand"); got != (Value{V: "/from-file", Source: "file"}) {
		t.Errorf("batch.reviewCommand = %+v", got)
	}
	// With no file either, the flavor wins over the built-in value.
	s = load(t, machine(t, "", nil))
	s.FlavorDefaults = flavor
	if got := resolve(t, s, "batch.max"); got != (Value{V: 3, Source: "flavor acme"}) {
		t.Errorf("batch.max = %+v", got)
	}
}

func TestAFlavorCannotSetTheFlavorOrTheVersion(t *testing.T) {
	s := load(t, machine(t, "", nil))
	s.FlavorDefaults = func(string) (any, string, bool) { return "3.0.0", "acme", true }
	for _, path := range []string{"flavor", "update.version"} {
		if got := resolve(t, s, path); got.Source != "built-in" || got.V != nil {
			t.Errorf("%s = %+v, want no value from the flavor", path, got)
		}
	}
}

func TestTheChosenFlavorGivesItsDefaultsThroughTheEnvironment(t *testing.T) {
	chosen := t.TempDir()
	file := `{"flavor": "` + chosen + `", "batch": {"max": 2}, "lensModels": {"claude": {"default": "from-file"}}}`
	// The flavor's function is asked once for the flavor that the settings choose.
	var asked []string
	env := machine(t, file, nil)
	env.Flavor = func(_ Env, flavor string) (func(string) (any, string, bool), error) {
		asked = append(asked, flavor)
		return func(key string) (any, string, bool) {
			switch key {
			case "bot.name":
				return "Acme Reviewer", "acme", true
			case "batch.max":
				return float64(9), "acme", true
			case "lensModels":
				return map[string]any{"claude": map[string]any{"default": "from-flavor", "second-opinion": "from-flavor"}, "pi": map[string]any{"default": "pi-flavor"}}, "acme", true
			}
			return nil, "", false
		}, nil
	}
	s := load(t, env)
	if !reflect.DeepEqual(asked, []string{chosen}) {
		t.Errorf("the flavor's function was asked %q, want once for %s", asked, chosen)
	}
	for path, want := range map[string]Value{
		"bot.name":  {V: "Acme Reviewer", Source: "flavor acme"},
		"batch.max": {V: 2, Source: "file"},
		// The models are taken one by one: the file's model for one tier, and the flavor's for each other.
		"lensModels": {V: map[string]map[string]string{"claude": {"default": "from-file", "second-opinion": "from-flavor"}, "pi": {"default": "pi-flavor"}}, Source: "file"},
	} {
		if got := resolve(t, s, path); !reflect.DeepEqual(got, want) {
			t.Errorf("%s = %+v, want %+v", path, got, want)
		}
	}
	// With no flavor chosen, the function is not asked.
	asked = nil
	none := machine(t, "", nil)
	none.Flavor = env.Flavor
	if s = load(t, none); len(asked) != 0 || resolve(t, s, "bot.name").Source != "built-in" {
		t.Errorf("with no flavor, the function was asked %q, and bot.name is %+v", asked, resolve(t, s, "bot.name"))
	}

	// A flavor that cannot be read is no error of the load. A key that the file sets keeps its value, and
	// the setting flavor can still be read. Every other key answers with the flavor's fault.
	fault := errors.New("/flavors/acme/gadfly-flavor.md: gives the flavor no name")
	env.Flavor = func(Env, string) (func(string) (any, string, bool), error) { return nil, fault }
	s = load(t, env)
	if got := resolve(t, s, "batch.max"); got != (Value{V: 2, Source: "file"}) {
		t.Errorf("batch.max = %+v", got)
	}
	if got := resolve(t, s, "flavor"); got != (Value{V: chosen, Source: "file"}) {
		t.Errorf("flavor = %+v", got)
	}
	for _, path := range []string{"bot.name", "orgs", "lensModels"} {
		if _, err := s.Resolve(path); !errors.Is(err, fault) {
			t.Errorf("%s: err = %v, want the flavor's fault", path, err)
		}
	}
	// A lenient environment takes such a flavor as no flavor, and says why once.
	var said []error
	lenient := env.Lenient(func(err error) { said = append(said, err) })
	for range 2 {
		s = load(t, lenient)
		if got := resolve(t, s, "bot.name"); got.Source != "built-in" {
			t.Errorf("bot.name with a lenient environment = %+v", got)
		}
	}
	if len(said) != 1 || !errors.Is(said[0], fault) {
		t.Errorf("the lenient environment said %v, want the fault once", said)
	}
	// A flavor that can be read gives its defaults to a lenient environment as to any other.
	env.Flavor = func(Env, string) (func(string) (any, string, bool), error) {
		return func(key string) (any, string, bool) { return "Acme Reviewer", "acme", key == "bot.name" }, nil
	}
	if got := resolve(t, load(t, env.Lenient(nil)), "bot.name"); got.Source != "flavor acme" {
		t.Errorf("bot.name with a lenient environment and a flavor that reads = %+v", got)
	}
}

func TestAnEmptyVariableIsAValueForThreeAndNotSetForTheRest(t *testing.T) {
	file := `{
		"flavor": "` + t.TempDir() + `",
		"cloneRoots": ["/from-file"],
		"orgs": ["from-file"],
		"batch": {"loupeCommands": ["/from-file"], "reviewCommand": "/from-file", "confirmSeconds": 5, "ticketProjects": ["FILE"]}
	}`
	s := load(t, machine(t, file, map[string]string{
		"GADFLY_FLAVOR":                "",
		"GADFLY_CLONE_ROOT":            "",
		"REVIEW_BATCH_CLONE_ROOT":      "/older",
		"REVIEW_BATCH_LOUPE_CMDS":      "",
		"GITHUB_ORGS":                  "",
		"REVIEW_BATCH_REVIEW_CMD":      "",
		"REVIEW_BATCH_CONFIRM_S":       "",
		"REVIEW_BATCH_TICKET_PROJECTS": "",
	}))
	for path, want := range map[string]Value{
		// A value: the flavor is off, no folder comes from the variable, and no command writes loupe runs.
		"flavor":              {V: "", Source: "variable"},
		"cloneRoots":          {V: []string{}, Source: "variable"},
		"batch.loupeCommands": {V: []string{}, Source: "variable"},
		// Not set: the file gives the value.
		"orgs":                 {V: []string{"from-file"}, Source: "file"},
		"batch.reviewCommand":  {V: "/from-file", Source: "file"},
		"batch.confirmSeconds": {V: 5.0, Source: "file"},
		"batch.ticketProjects": {V: []string{"FILE"}, Source: "file"},
	} {
		if got := resolve(t, s, path); !reflect.DeepEqual(got, want) {
			t.Errorf("%s = %+v, want %+v", path, got, want)
		}
	}

	// The older clone variable is read only when the newer one is not set, and its empty value is not a value.
	s = load(t, machine(t, file, map[string]string{"REVIEW_BATCH_CLONE_ROOT": "/older:/also"}))
	if got := resolve(t, s, "cloneRoots"); !reflect.DeepEqual(got, Value{V: []string{"/older", "/also"}, Source: "variable"}) {
		t.Errorf("cloneRoots = %+v", got)
	}
	s = load(t, machine(t, file, map[string]string{"REVIEW_BATCH_CLONE_ROOT": ""}))
	if got := resolve(t, s, "cloneRoots"); !reflect.DeepEqual(got, Value{V: []string{"/from-file"}, Source: "file"}) {
		t.Errorf("cloneRoots = %+v", got)
	}
}

func TestTheNewFlavorVariableWinsOverTheOldOne(t *testing.T) {
	newer, older := t.TempDir(), t.TempDir()
	s := load(t, machine(t, "", map[string]string{"GADFLY_FLAVOR": newer, "GADFLY_OVERLAY": older}))
	if got := resolve(t, s, "flavor"); got != (Value{V: newer, Source: "variable"}) {
		t.Errorf("flavor = %+v, want the value of GADFLY_FLAVOR", got)
	}
	s = load(t, machine(t, "", map[string]string{"GADFLY_OVERLAY": older}))
	if got := resolve(t, s, "flavor"); got != (Value{V: older, Source: "variable"}) {
		t.Errorf("flavor = %+v, want the value of GADFLY_OVERLAY", got)
	}
	// An empty newer variable turns the flavor off, whatever the older one holds.
	s = load(t, machine(t, "", map[string]string{"GADFLY_FLAVOR": "", "GADFLY_OVERLAY": older}))
	if got := resolve(t, s, "flavor"); got != (Value{V: "", Source: "variable"}) {
		t.Errorf("flavor = %+v, want the flavor off", got)
	}
}

func TestAValueThatFailsItsCheckNamesTheKeyAndTheSource(t *testing.T) {
	for _, c := range []struct {
		name, file string
		set        map[string]string
		key, want  string
	}{
		{"the file", `{"batch": {"max": 0}}`, nil, "batch.max",
			"the setting batch.max from the settings file @FILE@ is not valid: must be at least 1"},
		{"a wrong type in the file", `{"batch": {"max": "four"}}`, nil, "batch.max",
			"the setting batch.max from the settings file @FILE@ is not valid: must be a whole number"},
		{"a fraction for a whole number", `{"batch": {"max": 2.5}}`, nil, "batch.max",
			"the setting batch.max from the settings file @FILE@ is not valid: must be a whole number"},
		{"a list with a number in it", `{"orgs": ["acme", 7]}`, nil, "orgs",
			"the setting orgs from the settings file @FILE@ is not valid: must be a list of text"},
		{"a variable", "", map[string]string{"GITHUB_ORGS": "acme -bad"}, "orgs",
			`the setting orgs from the variable GITHUB_ORGS is not valid: "-bad" is not letters, digits and dashes only`},
		{"a flavor folder that is not there", "", map[string]string{"GADFLY_OVERLAY": "/no/such/folder"}, "flavor",
			`the setting flavor from the variable GADFLY_OVERLAY is not valid: "/no/such/folder" is not a folder`},
		{"a seconds variable keeps the script's message", "", map[string]string{"REVIEW_BATCH_CONFIRM_S": "soon"}, "batch.confirmSeconds",
			"REVIEW_BATCH_CONFIRM_S=soon is not a positive number of seconds"},
		{"a blank orgs variable keeps the script's message, and does not hide the file", `{"orgs": ["from-file"]}`, map[string]string{"GITHUB_ORGS": "   "}, "orgs",
			"$GITHUB_ORGS is set but yields no org login — give a space-separated list of org logins"},
	} {
		t.Run(c.name, func(t *testing.T) {
			env := machine(t, c.file, c.set)
			_, err := load(t, env).Resolve(c.key)
			var invalid *Invalid
			if !errors.As(err, &invalid) {
				t.Fatalf("err = %v, want an Invalid", err)
			}
			if want := strings.ReplaceAll(c.want, "@FILE@", FilePath(env)); err.Error() != want {
				t.Errorf("err = %q, want %q", err, want)
			}
			if invalid.Key != c.key {
				t.Errorf("key = %q", invalid.Key)
			}
		})
	}
}

func TestAPrecheckEndsBeforeOrcasLimit(t *testing.T) {
	// Each of the two keys that end a precheck MUST be below the limit that Orca gives it.
	for name, file := range map[string]string{
		"the sweep's equals the limit": `{"sweep": {"checkSeconds": 60}}`,
		"the sweep's is above it":      `{"sweep": {"checkSeconds": 90}}`,
		"the limit is lowered":         `{"bot": {"precheckSeconds": 45}}`,
	} {
		t.Run(name, func(t *testing.T) {
			s := load(t, machine(t, file, nil))
			for _, path := range []string{"sweep.checkSeconds", "bot.precheckSeconds"} {
				_, err := s.Resolve(path)
				var invalid *Invalid
				if !errors.As(err, &invalid) || !strings.Contains(invalid.Reason, "must be below bot.precheckSeconds") {
					t.Errorf("%s: err = %v, want the order to be refused", path, err)
				}
			}
		})
	}
	s := load(t, machine(t, `{"update": {"checkSeconds": 61}}`, nil))
	if _, err := s.Resolve("update.checkSeconds"); err == nil {
		t.Error("update.checkSeconds above the limit was accepted")
	}
	// Raised together, they pass. A key outside the pairs is not touched by a bad pair.
	s = load(t, machine(t, `{"sweep": {"checkSeconds": 100}, "bot": {"precheckSeconds": 120}}`, nil))
	if got := resolve(t, s, "sweep.checkSeconds"); got.V != 100 {
		t.Errorf("sweep.checkSeconds = %+v", got)
	}
	if got := resolve(t, s, "bot.precheckSeconds"); got.V != 120 {
		t.Errorf("bot.precheckSeconds = %+v", got)
	}
	s = load(t, machine(t, `{"sweep": {"checkSeconds": 90}}`, nil))
	if got := resolve(t, s, "batch.max"); got.V != 4 {
		t.Errorf("batch.max = %+v", got)
	}
}

func TestAKeyThatTheTableLacksIsIgnoredAndReported(t *testing.T) {
	file := `{"batch": {"max": 2, "futureKey": true}, "another": {"deep": 1}, "lensModels": {"claude": {"default": "opus"}}}`
	s := load(t, machine(t, file, nil))
	if want := []string{"another", "batch.futureKey"}; !reflect.DeepEqual(s.Unknown, want) {
		t.Errorf("unknown = %q, want %q", s.Unknown, want)
	}
	if got := resolve(t, s, "batch.max"); got.V != 2 {
		t.Errorf("batch.max = %+v", got)
	}
	want := map[string]map[string]string{"claude": {"default": "opus"}}
	if got := resolve(t, s, "lensModels"); !reflect.DeepEqual(got.V, want) || got.Source != "file" {
		t.Errorf("lensModels = %+v", got)
	}
	if _, err := s.Resolve("batch.futureKey"); err == nil {
		t.Error("a key that the table lacks was resolved")
	}
}

func TestLoad(t *testing.T) {
	s := load(t, machine(t, "", nil))
	if s.Exists || len(s.Unknown) != 0 {
		t.Errorf("no file: exists %v, unknown %q", s.Exists, s.Unknown)
	}
	if s = load(t, machine(t, "{}\n", nil)); !s.Exists {
		t.Error("a file that is there is reported as missing")
	}
	for name, file := range map[string]string{
		"not JSON":    `{"batch": `,
		"a list":      `["batch"]`,
		"null":        `null`,
		"two objects": `{} {}`,
	} {
		if _, err := Load(machine(t, file, nil)); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	// A value in the file never passed through a shell, so a leading ~ is the home folder.
	env := machine(t, `{"bot": {"projectFolder": "~/projects"}}`, nil)
	if err := os.MkdirAll(filepath.Join(env.Home, "projects"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := resolve(t, load(t, env), "bot.projectFolder"); got.V != "~/projects" {
		t.Errorf("bot.projectFolder = %+v, want the value as it is written", got)
	}
}

func TestFormat(t *testing.T) {
	for _, c := range []struct {
		v    any
		want string
	}{
		{nil, "-"},
		{[]string(nil), "-"},
		{map[string]map[string]string(nil), "-"},
		{"", `""`},
		{"text", "text"},
		{true, "true"},
		{7, "7"},
		{600.0, "600"},
		{1.5, "1.5"},
		{[]string{}, "[]"},
		{[]string{"a", "b"}, `["a","b"]`},
		{map[string]map[string]string{"pi": {"default": "m"}}, `{"pi":{"default":"m"}}`},
	} {
		if got := Format(c.v); got != c.want {
			t.Errorf("Format(%#v) = %q, want %q", c.v, got, c.want)
		}
	}
}

func TestVariableNamesTheOneThatWins(t *testing.T) {
	s := load(t, machine(t, `{"orgs": ["from-file"]}`, map[string]string{
		"GITHUB_ORGS":             "acme",
		"REVIEW_BATCH_REVIEW_CMD": "",
		"REVIEW_BATCH_CONFIRM_S":  "soon",
		"GADFLY_OVERLAY":          "",
	}))
	for path, want := range map[string]string{
		"orgs":                 "GITHUB_ORGS",
		"flavor":               "GADFLY_OVERLAY",
		"batch.confirmSeconds": "REVIEW_BATCH_CONFIRM_S",
		"batch.reviewCommand":  "",
		"batch.max":            "",
		"nope":                 "",
	} {
		name, ok := s.Variable(path)
		if name != want || ok != (want != "") {
			t.Errorf("Variable(%s) = %q, %v; want %q", path, name, ok, want)
		}
	}
}

func TestAFlavorsValueIsCheckedAsEveryOtherIs(t *testing.T) {
	for name, c := range map[string]struct {
		raw  any
		want string
	}{
		"a value that fails its check": {0, "the setting batch.max from the flavor acme is not valid: must be at least 1"},
		"a value of the wrong type":    {"four", "the setting batch.max from the flavor acme is not valid: must be a whole number"},
	} {
		t.Run(name, func(t *testing.T) {
			s := load(t, machine(t, "", nil))
			s.FlavorDefaults = func(key string) (any, string, bool) { return c.raw, "acme", key == "batch.max" }
			_, err := s.Resolve("batch.max")
			var invalid *Invalid
			if !errors.As(err, &invalid) || err.Error() != c.want {
				t.Errorf("err = %v, want %q", err, c.want)
			}
		})
	}
}

func TestAFlavorsDefaultIsJudgedByWhatIsTheSameOnEveryMachine(t *testing.T) {
	for raw, want := range map[string]string{
		`{"batch": {"max": 0}}`:                                    "must be at least 1",
		`{"batch": {"max": "two"}}`:                                "must be a whole number",
		`{"bot": {"sweepSchedule": "hourly"}}`:                     `"hourly" is not five cron fields`,
		`{"orgs": ["bad org"]}`:                                    `"bad org" is not letters, digits and dashes only`,
		`{"update": {"harnesses": "claude"}}`:                      "must be a list of text",
		`{"bot": {"projectFolder": "projects"}}`:                   `"projects" is no full path, and a folder in a flavor's defaults starts with / or with ~/`,
		`{"bot": {"projectFolder": ""}}`:                           `"" is no full path, and a folder in a flavor's defaults starts with / or with ~/`,
		`{"bot": {"precheckPath": ["~/bin", "~other/bin"]}}`:       `"~other/bin" is no full path, and a folder in a flavor's defaults starts with / or with ~/`,
		`{"bot": {"projectFolder": "/not/there"}}`:                 "",
		`{"bot": {"projectFolder": "~"}}`:                          "",
		`{"bot": {"precheckPath": ["/not/there", "~/not/there"]}}`: "",
		`{"update": {"harnesses": ["a-later-harness"]}}`:           "",
		`{"update": {"attestation": "a-later-word"}}`:              "",
		`{"lensModels": {"a-later-harness": {"a-tier": "m"}}}`:     "",
		`{"lensModels": {"claude": {"a-later-tier": "m"}}}`:        "",
		`{"someday": {"key": 1}}`:                                  "",
		// A model with no text is no model on any machine, and beside a harness that only a later
		// release has it is still one.
		`{"lensModels": {"pi": {"default": ""}}}`:                                          "the model for pi.default is empty",
		`{"lensModels": {"a-later-harness": {"default": "m"}, "claude": {"default": ""}}}`: "the model for claude.default is empty",
		`{"update": {"harnesses": ["claude", "a-later-harness", ""]}}`:                     "",
	} {
		values, err := ParseDefaults("defaults.json", []byte(raw))
		if err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		got := ""
		for path, value := range values {
			if err := CheckDefault(path, value); err != nil {
				got = err.Error()
			}
		}
		if got != want {
			t.Errorf("%s: %q, want %q", raw, got, want)
		}
	}
	// A word that this release does not know is passed over at the read, so that a flavor which was written
	// for a newer gadfly stops no review and no update here. What is left of the value is the flavor's
	// value, also when nothing is left: a flavor that names only a time which this gadfly lacks asks for none
	// of the times that it has. The one text key with named values takes its strictest value for a word
	// that it does not know, so that a flavor never gets a weaker one than it meant.
	env := machine(t, "", nil)
	defaults := map[string]any{
		"update.attestation": "a-later-word",
		"update.harnesses":   []any{"claude", "a-later-harness"},
		"extensions.syncOn":  []any{"a-later-time"},
		"lensModels": map[string]any{
			"claude":          map[string]any{"default": "the-flavors-model", "second-opinion": "the-flavors-second", "a-later-tier": "m"},
			"a-later-harness": map[string]any{"default": "m"},
		},
	}
	given := func(key string) (any, string, bool) { raw, ok := defaults[key]; return raw, "acme", ok }
	flavored := load(t, env)
	flavored.FlavorDefaults = given
	for path, want := range map[string]Value{
		// Each value holds the words that were taken out, for a command that stops or does less because
		// of it and has to say which word to mend.
		"update.attestation": {V: "required", Source: "flavor acme", Unknown: `"a-later-word"`},
		"update.harnesses":   {V: []string{"claude"}, Source: "flavor acme", Unknown: `"a-later-harness"`},
		"extensions.syncOn":  {V: []string{}, Source: "flavor acme", Unknown: `"a-later-time"`},
		"lensModels": {V: map[string]map[string]string{"claude": {"default": "the-flavors-model", "second-opinion": "the-flavors-second"}}, Source: "flavor acme",
			Unknown: "the harness a-later-harness, the tier claude.a-later-tier"},
	} {
		if got, err := flavored.Resolve(path); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s = %+v, %v, want %+v", path, got, err, want)
		}
	}
	// Unknown gives each such word, for the commands that say it: it can be a typing mistake as well.
	for path, want := range map[string][]string{
		"lensModels":         {"the harness a-later-harness", "the tier claude.a-later-tier"},
		"update.harnesses":   {`"a-later-harness"`},
		"update.attestation": {`"a-later-word"`},
		"extensions.syncOn":  {`"a-later-time"`},
		"batch.max":          nil,
		"someday.key":        nil,
	} {
		if got := Unknown(path, defaults[path]); !reflect.DeepEqual(got, want) {
			t.Errorf("Unknown(%s) = %q, want %q", path, got, want)
		}
	}
	// Each text key with named values has a strictest one among them, or a flavor's unknown word would
	// leave such a key with no value that its check takes.
	for _, key := range Keys {
		if key.Kind == Text && len(key.Choices) > 0 && !slices.Contains(key.Choices, key.strictest) {
			t.Errorf("%s has named values and no strictest one among them: %q", key.Path, key.strictest)
		}
	}
	// The machine's own model goes before the flavor's, one by one, whatever else the flavor's models hold.
	if _, _, err := Set(env, "lensModels.claude.default", []string{"my-own-model"}); err != nil {
		t.Fatal(err)
	}
	flavored = load(t, env)
	flavored.FlavorDefaults = given
	wantModels := map[string]map[string]string{"claude": {"default": "my-own-model", "second-opinion": "the-flavors-second"}}
	if got, err := flavored.Resolve("lensModels"); err != nil || !reflect.DeepEqual(got.V, wantModels) {
		t.Errorf("lensModels with the machine's own model = %+v, %v, want %+v", got.V, err, wantModels)
	}

	// The read of the key still refuses what the file's check left to it, and names the flavor.
	s := load(t, machine(t, "", nil))
	s.FlavorDefaults = func(key string) (any, string, bool) { return "/not/there", "acme", key == "bot.projectFolder" }
	_, err := s.Resolve("bot.projectFolder")
	if want := `the setting bot.projectFolder from the flavor acme is not valid: "/not/there" is not a folder`; err == nil || err.Error() != want {
		t.Errorf("the read = %v, want %q", err, want)
	}
	// A value of the machine's own goes before it.
	env = machine(t, "", nil)
	if _, _, err := Set(env, "bot.projectFolder", []string{env.Home}); err != nil {
		t.Fatal(err)
	}
	s = load(t, env)
	s.FlavorDefaults = func(key string) (any, string, bool) { return "/not/there", "acme", key == "bot.projectFolder" }
	if v, err := s.Resolve("bot.projectFolder"); err != nil || v.V != env.Home {
		t.Errorf("with the machine's own value: %v, %v", v, err)
	}
}

func TestTheOrderIsBlamedOnTheKeyThatWasSet(t *testing.T) {
	// The limit was lowered in the file. Both keys of the pair are not valid, and both name the one to mend.
	env := machine(t, `{"bot": {"precheckSeconds": 30}}`, nil)
	s := load(t, env)
	for _, path := range []string{"sweep.checkSeconds", "bot.precheckSeconds", "update.checkSeconds"} {
		_, err := s.Resolve(path)
		var invalid *Invalid
		if !errors.As(err, &invalid) {
			t.Fatalf("%s: err = %v", path, err)
		}
		if invalid.Key != "bot.precheckSeconds" || invalid.From != "the settings file "+FilePath(env) {
			t.Errorf("%s blames %s from %s, want bot.precheckSeconds from the file", path, invalid.Key, invalid.From)
		}
	}
	// With both set, each is named for itself.
	s = load(t, machine(t, `{"sweep": {"checkSeconds": 90}, "bot": {"precheckSeconds": 80}}`, nil))
	for _, path := range []string{"sweep.checkSeconds", "bot.precheckSeconds"} {
		_, err := s.Resolve(path)
		var invalid *Invalid
		if !errors.As(err, &invalid) || invalid.Key != path {
			t.Errorf("%s: err = %v, want it to name itself", path, err)
		}
	}
	if !s.InFile("sweep.checkSeconds") || s.InFile("batch.max") {
		t.Error("InFile is wrong about what the file holds")
	}
}

func TestTheTypedReaders(t *testing.T) {
	s := load(t, machine(t, `{"update": {"version": "v3.2.0", "harnesses": [], "notice": false}, "batch": {"max": 2}}`, nil))
	if got, err := s.Text("update.version"); err != nil || got != "v3.2.0" {
		t.Errorf("Text = %q, %v", got, err)
	}
	if got, err := s.Text("flavor"); err != nil || got != "" {
		t.Errorf("Text of a key with no value = %q, %v", got, err)
	}
	if got, err := s.Int("batch.max"); err != nil || got != 2 {
		t.Errorf("Int = %d, %v", got, err)
	}
	if got, err := s.Bool("update.notice"); err != nil || got {
		t.Errorf("Bool = %v, %v", got, err)
	}
	// An empty list is a value, and no value is not a list.
	if got, has, err := s.List("update.harnesses"); err != nil || !has || len(got) != 0 {
		t.Errorf("List of an empty list = %q, %v, %v", got, has, err)
	}
	if got, has, err := s.List("orgs"); err != nil || has || got != nil {
		t.Errorf("List of a key with no value = %q, %v, %v", got, has, err)
	}
	if got, has, err := s.List("extensions.syncOn"); err != nil || !has || len(got) != 1 {
		t.Errorf("List of a built-in list = %q, %v, %v", got, has, err)
	}
	// A reader of the wrong kind says so, and a value that fails its check stays an error.
	if _, err := s.Int("update.version"); err == nil {
		t.Error("Int of a text key gave no error")
	}
	if _, err := s.Bool("batch.max"); err == nil {
		t.Error("Bool of a number key gave no error")
	}
	bad := load(t, machine(t, `{"batch": {"max": 0}}`, nil))
	if _, err := bad.Int("batch.max"); err == nil {
		t.Error("Int of a value that fails its check gave no error")
	}
	if got := BatchStateDir(vars("/home/u", nil)); got != "/home/u/.local/state/gadfly-review-batch" {
		t.Errorf("BatchStateDir = %q", got)
	}
}
