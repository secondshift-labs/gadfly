package settings

import (
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var keyPath = regexp.MustCompile(`^[a-z][A-Za-z]*(\.[a-z][A-Za-z]*)?$`)

func TestEveryKeyIsWhole(t *testing.T) {
	seen := map[string]bool{}
	for _, k := range Keys {
		if !keyPath.MatchString(k.Path) {
			t.Errorf("%q is not one or two names joined by a dot", k.Path)
		}
		if seen[k.Path] {
			t.Errorf("%s is in the table twice", k.Path)
		}
		seen[k.Path] = true
		if k.Default == nil {
			continue
		}
		// The built-in value has the key's kind and passes the key's own check.
		want := map[Kind]string{Text: "string", List: "[]string", Whole: "int", Number: "float64", Bool: "bool"}[k.Kind]
		if got := reflect.TypeOf(k.Default).String(); got != want {
			t.Errorf("the default of %s is a %s, want a %s", k.Path, got, want)
		}
		if k.check != nil {
			if err := k.check(world{isDir: func(string) bool { return true }}, k.Default); err != nil {
				t.Errorf("the default of %s fails its check: %v", k.Path, err)
			}
		}
	}
	if len(Keys) != 50 {
		t.Errorf("the table has %d keys; the design's table has 50, so change both", len(Keys))
	}
}

func TestTheDefaultsAreTheScriptsValues(t *testing.T) {
	for path, want := range map[string]any{
		"batch.max":                  4,
		"batch.reviewCommand":        "/gadfly:gadfly-review-pr",
		"batch.loupeCommands":        []string{"/gadfly:gadfly-review-pr", "/gadfly-review-pr"},
		"batch.confirmSeconds":       600.0,
		"batch.orcaSeconds":          60.0,
		"batch.closeGraceSeconds":    60.0,
		"batch.closeDeadlineSeconds": 1800.0,
		"batch.startGraceSeconds":    180.0,
		"batch.deadlineSeconds":      3600.0,
		"batch.cleanupIdleSeconds":   3600.0,
		"batch.limitHoldSeconds":     18000.0,
		"sweep.checkSeconds":         45,
		"bot.precheckSeconds":        60,
		"update.checkSeconds":        45,
		"extensions.syncOn":          []string{"precheck"},
		"riskRulesDir":               "docs/policy",
		"risk.verdict":               "on",
	} {
		k, ok := Find(path)
		if !ok {
			t.Errorf("%s is not in the table", path)
			continue
		}
		if !reflect.DeepEqual(k.Default, want) {
			t.Errorf("the default of %s is %v, want %v", path, k.Default, want)
		}
	}
	if _, ok := Find("batch"); ok {
		t.Error("a group's name was found as a key")
	}
}

func TestOnlyThreeVariablesTakeEmptyAsAValue(t *testing.T) {
	var got []string
	for _, k := range Keys {
		for _, v := range k.Vars {
			if v.EmptyIsValue {
				got = append(got, v.Name)
			}
		}
	}
	// The flavor's variable has two names.
	want := []string{"GADFLY_FLAVOR", "GADFLY_OVERLAY", "GADFLY_CLONE_ROOT", "REVIEW_BATCH_LOUPE_CMDS"}
	if !slices.Equal(got, want) {
		t.Errorf("empty is a value for %q, want %q", got, want)
	}
}

func TestTheVariablesAreReadAsTheScriptsReadThem(t *testing.T) {
	read := func(path, name, raw string) any {
		t.Helper()
		k, _ := Find(path)
		for _, v := range k.Vars {
			if v.Name == name {
				got, err := v.parse(name, raw)
				if err != nil {
					t.Fatalf("%s=%q: %v", name, raw, err)
				}
				return got
			}
		}
		t.Fatalf("%s has no variable %s", path, name)
		return nil
	}
	for _, c := range []struct {
		path, name, raw string
		want            any
	}{
		{"cloneRoots", "GADFLY_CLONE_ROOT", "/a:/b::/c", []string{"/a", "/b", "/c"}},
		{"cloneRoots", "GADFLY_CLONE_ROOT", "", []string{}},
		{"cloneRoots", "REVIEW_BATCH_CLONE_ROOT", "/old", []string{"/old"}},
		{"orgs", "GITHUB_ORGS", "  acme   other-org\n", []string{"acme", "other-org"}},
		{"batch.loupeCommands", "REVIEW_BATCH_LOUPE_CMDS", " /a , ,/b", []string{"/a", "/b"}},
		{"batch.loupeCommands", "REVIEW_BATCH_LOUPE_CMDS", "", []string{}},
		{"batch.ticketProjects", "REVIEW_BATCH_TICKET_PROJECTS", "abc, def  GHI,", []string{"abc", "def", "GHI"}},
		{"batch.confirmSeconds", "REVIEW_BATCH_CONFIRM_S", " 1.5 ", 1.5},
		{"batch.confirmSeconds", "REVIEW_BATCH_CONFIRM_S", "1e3", 1000.0},
		{"batch.confirmSeconds", "REVIEW_BATCH_CONFIRM_S", "0x10", 16.0},
	} {
		if got := read(c.path, c.name, c.raw); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s=%q gave %#v, want %#v", c.name, c.raw, got, c.want)
		}
	}
	// A GITHUB_ORGS that yields no login is refused with the queue script's own message, and is never an
	// empty list. The script dies on it, because the list is the boundary of what the queue searches.
	orgs, _ := Find("orgs")
	for _, raw := range []string{"   ", "\t\n"} {
		_, err := orgs.Vars[0].parse("GITHUB_ORGS", raw)
		if want := "$GITHUB_ORGS is set but yields no org login — give a space-separated list of org logins"; err == nil || err.Error() != want {
			t.Errorf("GITHUB_ORGS=%q: err = %v, want the script's message", raw, err)
		}
	}

	// The seconds are read as JavaScript's Number reads them, which is how the script reads them.
	for raw, want := range map[string]float64{
		"1e3": 1000, ".5": 0.5, "5.": 5, "+5": 5, " 7\n": 7, "0x10": 16, "0X1f": 31, "0o17": 15, "0b101": 5, "1.5e2": 150,
	} {
		if got, ok := jsNumber(raw); !ok || got != want {
			t.Errorf("jsNumber(%q) = %v, %v; want %v", raw, got, ok, want)
		}
	}
	for _, raw := range []string{"1_000", "-0x10", "0x1p-2", "0x", "inf", "nan", "NaN", "1e", "five", "1,5", "", "0x1.8"} {
		if got, ok := jsNumber(raw); ok {
			t.Errorf("jsNumber(%q) = %v, want it refused", raw, got)
		}
	}

	k, _ := Find("batch.orcaSeconds")
	for _, raw := range []string{"abc", "0", "-5", "Infinity", "NaN", "5s", "   ", "1_000", "0x1p-2", "-0x10"} {
		_, err := k.Vars[0].parse("REVIEW_BATCH_ORCA_TIMEOUT_S", raw)
		want := "REVIEW_BATCH_ORCA_TIMEOUT_S=" + raw + " is not a positive number of seconds"
		if err == nil || err.Error() != want {
			t.Errorf("%q: err = %v, want the script's message %q", raw, err, want)
		}
	}
}

func TestTheChecks(t *testing.T) {
	w := world{home: "/home/u", isDir: func(path string) bool { return path == "/there" || path == "/home/u/there" }}
	for _, c := range []struct {
		path string
		v    any
		ok   bool
	}{
		{"flavor", "", true},
		{"flavor", "/there", true},
		{"flavor", "~/there", true},
		{"flavor", "/absent", false},
		{"flavor", "extension:acme", true},
		{"flavor", "extension:", false},
		{"orgs", []string{"acme", "a-b", "A1"}, true},
		{"orgs", []string{"acme", "-bad"}, false},
		{"orgs", []string{"has space"}, false},
		{"orgs", []string{"*"}, false},
		{"lensModels", map[string]map[string]string{"claude": {"default": "opus", "second-opinion": "fable"}, "pi": {"default": "x"}}, true},
		{"lensModels", map[string]map[string]string{"codex": {"default": "x"}}, false},
		{"lensModels", map[string]map[string]string{"claude": {"third": "x"}}, false},
		{"lensModels", map[string]map[string]string{"claude": {"default": ""}}, false},
		{"batch.max", 1, true},
		{"batch.max", 0, false},
		{"batch.reviewCommand", "", false},
		{"batch.confirmSeconds", 0.5, true},
		{"batch.confirmSeconds", 0.0, false},
		{"sweep.checkParallel", 16, true},
		{"sweep.checkParallel", 17, false},
		{"sweep.checkParallel", 0, false},
		// Orca takes a precheck's time limit from 1 to 600 seconds.
		{"bot.precheckSeconds", 600, true},
		{"bot.precheckSeconds", 601, false},
		{"bot.precheckSeconds", 0, false},
		{"bot.sweepSchedule", "0 9-17 * * 1-5", true},
		{"bot.sweepSchedule", "*/5 * * * MON-FRI", true},
		{"bot.sweepSchedule", "0 9 * *", false},
		{"bot.sweepSchedule", "0 9 * * 1 2", false},
		{"bot.sweepSchedule", "0 9 * * $(id)", false},
		{"update.version", "3.2.0", true},
		{"update.version", "v3.2.0", true},
		{"update.version", "3.2", false},
		{"update.version", "latest", false},
		{"update.lockWaitSeconds", 0, true},
		{"update.lockWaitSeconds", -1, false},
		{"update.harnesses", []string{"claude", "codex", "pi"}, true},
		{"update.harnesses", []string{"cursor"}, false},
		{"update.attestation", "required", true},
		{"update.attestation", "always", false},
		{"extensions.syncOn", []string{"precheck", "sweep", "review"}, true},
		{"extensions.syncOn", []string{"always"}, false},
		{"extensions.syncOn", []string{}, true},
		// A folder of the reviewed repository, from its root, that cannot leave it.
		{"riskRulesDir", "docs/policy", true},
		{"riskRulesDir", "policy", true},
		{"riskRulesDir", "", false},
		{"riskRulesDir", "/docs/policy", false},
		{"riskRulesDir", "~/policy", false},
		{"riskRulesDir", "../policy", false},
		{"riskRulesDir", "docs/../../policy", false},
		{"riskRulesDir", "./docs", false},
		{"riskRulesDir", "docs//policy", false},
		{"riskRulesDir", "docs/policy/", false},
		{"riskRulesDir", `docs\policy`, false},
		{"risk.verdict", "on", true},
		{"risk.verdict", "off", true},
		{"risk.verdict", "no", false},
	} {
		k, ok := Find(c.path)
		if !ok {
			t.Fatalf("%s is not in the table", c.path)
		}
		err := k.check(w, c.v)
		if (err == nil) != c.ok {
			t.Errorf("%s = %v: err = %v, want ok = %v", c.path, c.v, err, c.ok)
		}
	}
}

func TestTicketProjectsAreMadeUpperCase(t *testing.T) {
	k, _ := Find("batch.ticketProjects")
	in := []string{"abc", "Def"}
	if got := k.normalize(in); !reflect.DeepEqual(got, []string{"ABC", "DEF"}) {
		t.Errorf("normalize = %v", got)
	}
	if strings.Join(in, ",") != "abc,Def" {
		t.Error("normalize changed the list that it was given")
	}
}

func TestEveryKeySaysWhatItIsFor(t *testing.T) {
	for _, k := range Keys {
		if len(k.Help) < 20 || !strings.HasSuffix(k.Help, ".") {
			t.Errorf("%s has no one-sentence help: %q", k.Path, k.Help)
		}
	}
	for path := range help {
		if _, ok := Find(path); !ok {
			t.Errorf("the help table has %s, which is not a setting", path)
		}
	}
}

func TestTheChoicesAreWhatTheCheckTakes(t *testing.T) {
	w := world{isDir: func(string) bool { return true }}
	var withChoices []string
	for _, k := range Keys {
		if len(k.Choices) == 0 {
			continue
		}
		withChoices = append(withChoices, k.Path)
		for _, choice := range append(slices.Clone(k.Choices), "not-a-choice") {
			var value any = choice
			if k.Kind == List {
				value = []string{choice}
			}
			if err := k.check(w, value); (err == nil) != (choice != "not-a-choice") {
				t.Errorf("%s: the check of %q gave %v", k.Path, choice, err)
			}
		}
	}
	if want := []string{"update.harnesses", "update.attestation", "extensions.syncOn", "risk.verdict"}; !slices.Equal(withChoices, want) {
		t.Errorf("the keys with choices are %q, want %q", withChoices, want)
	}
}

func TestTheBotsFoldersAreNotLookedFor(t *testing.T) {
	// orca-bots reads both, and looks for each on its own machine. A check here would stop `gadfly settings`,
	// which orca-bots asks for a flavor's defaults, on a machine that lacks a flavor's folder.
	for _, path := range []string{"bot.projectFolder", "bot.precheckPath"} {
		k, ok := Find(path)
		if !ok || k.check != nil || !k.Folder {
			t.Errorf("%s: found %v, a check %v, a folder %v; want a folder with no check", path, ok, k.check != nil, k.Folder)
		}
	}
}

func TestTheBotsSettingsMovedToOrcaBots(t *testing.T) {
	// The ten keys of the Orca bot stay in the table, so that `gadfly settings --format json` still gives a
	// flavor's defaults for them to orca-bots. Each names the key that orca-bots reads, and no other key moved.
	moved := 0
	for _, k := range Keys {
		name, isBot := strings.CutPrefix(k.Path, "bot.")
		switch {
		case isBot && k.Moved != "gadfly-review."+name:
			t.Errorf("%s moved to %q, want gadfly-review.%s", k.Path, k.Moved, name)
		case isBot && !strings.HasPrefix(k.Help, "For orca-bots, which reads it from a flavor: "):
			t.Errorf("%s does not say that orca-bots reads it: %q", k.Path, k.Help)
		case !isBot && k.Moved != "":
			t.Errorf("%s moved to %q, and it is no key of the bot", k.Path, k.Moved)
		}
		if isBot {
			moved++
		}
	}
	if moved != 10 {
		t.Errorf("%d keys of the bot, want 10", moved)
	}
}
