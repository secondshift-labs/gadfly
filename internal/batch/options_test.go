package batch

import (
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/secondshift-labs/gadfly/internal/orca"
)

// TestJsNumberReadsAFlagsValueAsJavaScriptDoes holds what Node's Number() printed for each text.
func TestJsNumberReadsAFlagsValueAsJavaScriptDoes(t *testing.T) {
	nan, inf := math.NaN(), math.Inf(1)
	for _, c := range []struct {
		text string
		want float64
	}{
		{"4", 4}, {"  7 ", 7}, {"0x10", 16}, {"0X1f", 31}, {"0o17", 15}, {"0b101", 5}, {"-0x10", nan}, {"+0x10", nan},
		{"1e3", 1000}, {"1E3", 1000}, {".5", 0.5}, {"5.", 5}, {"-.5", -0.5}, {"+.5", 0.5}, {".", nan}, {"", 0},
		{"   ", 0}, {"Infinity", inf}, {"-Infinity", -inf}, {"+Infinity", inf}, {"infinity", nan}, {"1_000", nan},
		{"4abc", nan}, {"abc", nan}, {"1e999", inf}, {"-1e999", -inf}, {"0x", nan}, {"1.5", 1.5}, {"-3", -3},
		{"+3", 3}, {"00012", 12}, {"1e", nan}, {"1e+2", 100}, {"0b102", nan}, {"\t12\n", 12}, {"12px", nan},
		{"NaN", nan}, {"0.1", 0.1}, {" 4 ", 4},
	} {
		got := jsNumber(c.text, true)
		if got != c.want && !(math.IsNaN(got) && math.IsNaN(c.want)) {
			t.Errorf("jsNumber(%q) = %v, want %v", c.text, got, c.want)
		}
	}
	// A flag that is the last word has no value, which is Number(undefined).
	if got := jsNumber("", false); !math.IsNaN(got) {
		t.Errorf("jsNumber of a missing value = %v, want NaN", got)
	}
}

func TestTheFlagsAreReadAsTheScriptReadThem(t *testing.T) {
	cfg := config{max: 4, startGrace: 180e9, deadline: 3600e9, reviewCommand: "/gadfly:gadfly-review-pr"}
	// With no flag, each value is the setting's.
	o, positional, err := parseArgs(nil, cfg)
	if err != nil || o.max != 4 || o.startGrace != 180 || o.deadline != 3600 || o.reviewCmd != "/gadfly:gadfly-review-pr" ||
		o.waveGiven || len(positional) != 0 || o.neighbors == nil {
		t.Errorf("defaults = %+v, %q, %v", o, positional, err)
	}
	// Every flag, with the references between them.
	o, positional, err = parseArgs([]string{
		"795", "--max", "2", "--wave", "0x2", "--start-grace", "1.5", "--deadline", "90", "acme/widget#12",
		"--neighbors", "gizmo, acme/tools", "--neighbors", "extra", "--prompt-dir", "/tmp/prompts", "--dry-run",
		"--no-confirm", "--force", "--review-cmd", "/code-review", "--check", "--timing", "--quiet-repeats",
	}, cfg)
	if err != nil {
		t.Fatal(err)
	}
	want := options{
		max: 2, wave: 2, waveGiven: true, startGrace: 1.5, deadline: 90,
		neighbors: []string{"gizmo", "acme/tools", "extra"}, promptDir: "/tmp/prompts", dryRun: true, noConfirm: true,
		force: true, reviewCmd: "/code-review", check: true, timing: true, quietRepeats: true,
	}
	if !reflect.DeepEqual(o, want) || !reflect.DeepEqual(positional, []string{"795", "acme/widget#12"}) {
		t.Errorf("flags = %+v, %q\nwant    %+v", o, positional, want)
	}
	// A wave that is no number is NaN and still counts as given: the verb then finds no pull request in it.
	o, _, err = parseArgs([]string{"--wave", "two"}, cfg)
	if err != nil || !o.waveGiven || !math.IsNaN(o.wave) {
		t.Errorf("--wave two = %v, given %v, err %v", o.wave, o.waveGiven, err)
	}
	// A flag whose value is missing reads no value, and takes nothing that is not there.
	o, _, err = parseArgs([]string{"--neighbors"}, cfg)
	if err != nil || len(o.neighbors) != 0 {
		t.Errorf("--neighbors with no value = %q, %v", o.neighbors, err)
	}
}

// TestABadFlagStopsWithTheScriptsLine holds the line that the script printed for each command line.
func TestABadFlagStopsWithTheScriptsLine(t *testing.T) {
	for _, c := range []struct {
		args []string
		want string
	}{
		{nil, verbsLine},
		{[]string{"bogus"}, verbsLine},
		{[]string{"plan"}, "plan needs at least one PR reference"},
		{[]string{"plan", "--max=4", "1"}, "unknown flag '--max=4'"},
		{[]string{"plan", "--max", "0", "1"}, "--max must be a positive integer"},
		{[]string{"plan", "--max"}, "--max must be a positive integer"},
		{[]string{"plan", "--max", "2.5", "1"}, "--max must be a positive integer"},
		{[]string{"plan", "--max", "Infinity", "1"}, "--max must be a positive integer"},
		{[]string{"plan", "--review-cmd"}, "--review-cmd needs a command, e.g. /code-review"},
		{[]string{"plan", "--review-cmd", "  ", "1"}, "--review-cmd needs a command, e.g. /code-review"},
		{[]string{"wait", "p.json"}, "wait needs <plan.json> --wave N"},
		{[]string{"launch", "p.json"}, "launch needs <plan.json> --wave N --prompt-dir <dir>"},
		{[]string{"launch", "--wave", "1"}, "launch needs <plan.json> --wave N --prompt-dir <dir>"},
		{[]string{"sweep", "12"}, "sweep takes no PR references — it reads them from gadfly queue"},
		{[]string{"close-session", "x"}, "close-session takes no arguments or flags — it closes the Orca tab it runs in"},
		{[]string{"close-session", "--dry-run"}, "close-session takes no arguments or flags — it closes the Orca tab it runs in"},
		{[]string{"wait", "p", "--wave", "1", "--deadline", "0"}, "--deadline must be a positive number of seconds"},
		{[]string{"wait", "p", "--wave", "1", "--start-grace", "abc"}, "--start-grace must be a positive number of seconds"},
		// A bad flag is reported before an unknown verb, because the script read its flags first.
		{[]string{"bogus", "--Max", "4"}, "unknown flag '--Max'"},
		{[]string{"plan", "-x"}, "unknown flag '-x'"},
	} {
		b := newBox(t)
		if status := b.run(c.args...); status != 1 {
			t.Errorf("%q: status %d, want 1", c.args, status)
		}
		if got, want := b.Err.String(), "review-batch: "+c.want+"\n"; got != want {
			t.Errorf("%q printed\n%q, want\n%q", c.args, got, want)
		}
		if b.Out.Len() != 0 {
			t.Errorf("%q printed %q on stdout", c.args, b.Out.String())
		}
	}
}

func TestABadVariableIsReportedBeforeABadFlag(t *testing.T) {
	// The script read its variables when it loaded, before it read an argument.
	b := newBox(t)
	b.Vars["REVIEW_BATCH_CONFIRM_S"] = "abc"
	if status := b.run("bogus", "--Max"); status != 1 ||
		b.Err.String() != "review-batch: REVIEW_BATCH_CONFIRM_S=abc is not a positive number of seconds\n" {
		t.Errorf("status %d, printed %q", status, b.Err.String())
	}
	b = newBox(t)
	b.Vars["REVIEW_BATCH_ORCA_TIMEOUT_S"] = "0"
	if status := b.run("preflight"); status != 1 ||
		b.Err.String() != "review-batch: REVIEW_BATCH_ORCA_TIMEOUT_S=0 is not a positive number of seconds\n" {
		t.Errorf("status %d, printed %q", status, b.Err.String())
	}
}

func TestAListOfArgumentsBecomesACommandAndItsFlags(t *testing.T) {
	command, flags := fromArgs([]string{"terminal", "close", "--terminal", "term_1", "--tab"})
	if command != "terminal close" || !reflect.DeepEqual(orca.Args(command, flags...), []string{"terminal", "close", "--terminal", "term_1", "--tab"}) {
		t.Errorf("command %q, arguments %q", command, orca.Args(command, flags...))
	}
	// A flag that takes no value can come before one that does.
	command, flags = fromArgs([]string{"worktree", "rm", "--force", "--worktree", "id:w1"})
	if got := strings.Join(orca.Args(command, flags...), " "); got != "worktree rm --force --worktree id:w1" {
		t.Errorf("arguments = %q", got)
	}
	// A command with no flag.
	if command, flags = fromArgs([]string{"status"}); command != "status" || len(flags) != 0 {
		t.Errorf("command %q, flags %v", command, flags)
	}
}
