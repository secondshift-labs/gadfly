package batch

import (
	"context"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/secondshift-labs/gadfly/internal/jscompat"
	"github.com/secondshift-labs/gadfly/internal/orca"
)

// verbsLine is what a missing or unknown verb prints, after "review-batch: ". It is the script's.
const verbsLine = "verbs: preflight | plan <pr-refs...> [--max N] [--neighbors repo,...] [--force] [--review-cmd <cmd>] | sweep [--max N] [--review-cmd <cmd>] [--dry-run] | launch <plan.json> --wave N --prompt-dir <dir> [--dry-run] [--no-confirm] | wait <plan.json> --wave N [--start-grace S] [--deadline S] | close-session"

// options holds the flags of a verb. Every verb but close-session takes every flag, as in the script.
type options struct {
	// max is the most reviews that run at one time.
	max int
	// wave is the wave to launch or to wait for, as the number that the script read: NaN for a value that is
	// no number. waveGiven says that --wave was there.
	wave      float64
	waveGiven bool
	// startGrace and deadline are numbers of seconds, which can be fractions.
	startGrace float64
	deadline   float64
	neighbors  []string
	// promptDir is the folder of the prompt files. No text means that none was given.
	promptDir string
	dryRun    bool
	noConfirm bool
	force     bool
	reviewCmd string

	// The three that the script did not have. check asks whether a sweep has work, and starts nothing. timing
	// prints how long each part of that check took. quietRepeats leaves out of a sweep's report each lasting
	// line that the sweep already printed on the same day.
	check        bool
	timing       bool
	quietRepeats bool
}

// parseArgs reads a verb's arguments as the script did. It is not cobra's parser, on purpose: a form such as
// --max=4 is refused here as it was, and each message for a bad flag is the script's.
func parseArgs(rest []string, cfg config) (options, []string, error) {
	o := options{
		max:        cfg.max,
		startGrace: cfg.startGrace.Seconds(),
		deadline:   cfg.deadline.Seconds(),
		neighbors:  []string{},
		reviewCmd:  cfg.reviewCommand,
	}
	max := float64(cfg.max)
	var positional []string
	// next returns the value after a flag. The script read rest[++i], which is undefined past the end.
	next := func(i *int) (string, bool) {
		*i++
		if *i < len(rest) {
			return rest[*i], true
		}
		return "", false
	}
	for i := 0; i < len(rest); i++ {
		switch arg := rest[i]; {
		case arg == "--max":
			max = jsNumber(next(&i))
		case arg == "--wave":
			o.wave, o.waveGiven = jsNumber(next(&i)), true
		case arg == "--start-grace":
			o.startGrace = jsNumber(next(&i))
		case arg == "--deadline":
			o.deadline = jsNumber(next(&i))
		case arg == "--neighbors":
			value, _ := next(&i)
			o.neighbors = append(o.neighbors, splitSpaceComma(value)...)
		case arg == "--prompt-dir":
			o.promptDir, _ = next(&i)
		case arg == "--dry-run":
			o.dryRun = true
		case arg == "--no-confirm":
			o.noConfirm = true
		case arg == "--force":
			o.force = true
		case arg == "--review-cmd":
			o.reviewCmd, _ = next(&i)
		case arg == "--check":
			o.check = true
		case arg == "--timing":
			o.timing = true
		case arg == "--quiet-repeats":
			o.quietRepeats = true
		// A flag with a typing mistake that fell through to the references is how `--Max 4` would become a
		// request to review pull request 4.
		case strings.HasPrefix(arg, "-"):
			return options{}, nil, fail("unknown flag '%s'", arg)
		default:
			positional = append(positional, arg)
		}
	}
	// The script's Number.isInteger, which is false for NaN, for an infinity and for a fraction. A whole
	// number that is too large for an int is no count of reviews either.
	if max != math.Trunc(max) || math.IsNaN(max) || math.IsInf(max, 0) || max < 1 || max > math.MaxInt32 {
		return options{}, nil, fail("--max must be a positive integer")
	}
	o.max = int(max)
	if jscompat.TrimSpace(o.reviewCmd) == "" {
		return options{}, nil, fail("--review-cmd needs a command, e.g. /code-review")
	}
	for _, t := range []struct {
		name  string
		value float64
	}{{"start-grace", o.startGrace}, {"deadline", o.deadline}} {
		if math.IsNaN(t.value) || math.IsInf(t.value, 0) || t.value <= 0 {
			return options{}, nil, fail("--%s must be a positive number of seconds", t.name)
		}
	}
	return o, positional, nil
}

// splitSpaceComma splits a list at each run of JavaScript's whitespace and commas, and drops the empty parts.
func splitSpaceComma(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ',' || jscompat.IsSpace(r) })
}

var (
	jsDecimal = regexp.MustCompile(`^[+-]?(Infinity|\d+\.?\d*(?:[eE][+-]?\d+)?|\.\d+(?:[eE][+-]?\d+)?)$`)
	jsRadix   = regexp.MustCompile(`^0([xX][0-9a-fA-F]+|[oO][0-7]+|[bB][01]+)$`)
)

// jsNumber is JavaScript's Number() of a flag's value: NaN for a value that is not there or is no number, 0
// for a text that is empty or is all whitespace, and the hexadecimal, octal and binary forms that JavaScript
// reads.
func jsNumber(text string, given bool) float64 {
	if !given {
		return math.NaN()
	}
	s := jscompat.TrimSpace(text)
	switch {
	case s == "":
		return 0
	case jsRadix.MatchString(s):
		base := map[byte]int{'x': 16, 'X': 16, 'o': 8, 'O': 8, 'b': 2, 'B': 2}[s[1]]
		n, err := strconv.ParseUint(s[2:], base, 64)
		if err != nil {
			// More digits than 64 bits hold. JavaScript rounds such a number. No flag here takes one, and
			// every flag refuses an infinity.
			return math.Inf(1)
		}
		return float64(n)
	case jsDecimal.MatchString(s):
		n, err := strconv.ParseFloat(strings.Replace(s, "Infinity", "Inf", 1), 64)
		// A number past the largest one is an infinity in both languages, and Go reports it as an error too.
		if err != nil && !math.IsInf(n, 0) {
			return math.NaN()
		}
		return n
	}
	return math.NaN()
}

// seconds writes a time as the script's messages do: a number of seconds, with no fraction when it has none.
func seconds(d time.Duration) string {
	return jscompat.Number(d.Seconds())
}

func itoa(n int) string { return strconv.Itoa(n) }

// fromArgs turns a list of arguments for Orca, as a decision module returns one, into the command and the
// flags that a call takes. The command is the words before the first flag. A flag whose next word is another
// flag, or that is the last word, takes no value.
func fromArgs(args []string) (command string, flags []orca.Flag) {
	i := 0
	for i < len(args) && !strings.HasPrefix(args[i], "--") {
		i++
	}
	command = strings.Join(args[:i], " ")
	for i < len(args) {
		name := strings.TrimPrefix(args[i], "--")
		if i+1 < len(args) && !strings.HasPrefix(args[i+1], "--") {
			flags = append(flags, orca.With(name, args[i+1]))
			i += 2
			continue
		}
		flags = append(flags, orca.On(name))
		i++
	}
	return command, flags
}

// errStopped is the error of a verb that has printed what it had to say, and ends with status 1. The script
// did that with a bare process.exit(1): a wave with an agent that failed, a launch whose agents did not all
// start, and a check that found no work.
var errStopped = errors.New("stopped")

// Main runs one verb of `gadfly batch` and returns the exit status. A failure prints one line on stderr,
// "review-batch: <message>", and the status is 1, as the script's was.
//
// The check of a sweep is the one exception. An automation starts the sweep only when the check ends with
// status 0, so a check that fails for any reason ends with 0 too: the line is printed, the sweep runs, meets
// the same fault, and reports it where a person reads it. That holds for a setting that cannot be read and
// for a wrong flag as well. The check ends with 1 only when it established that there is nothing to do.
func Main(ctx context.Context, e Env, args []string) int {
	err := dispatch(ctx, e, args)
	switch {
	case err == nil:
		return 0
	case errors.Is(err, errStopped):
		return 1
	}
	_, _ = fmt.Fprintf(e.Stderr, "review-batch: %s\n", err.Error())
	if len(args) > 0 && args[0] == "sweep" && slices.Contains(args[1:], "--check") {
		return 0
	}
	return 1
}

// dispatch reads the settings and the arguments, in the script's order, and runs the verb. The script read
// its variables when it loaded and its arguments before it looked at the verb, so a bad variable is reported
// before a bad flag, and a bad flag before an unknown verb.
func dispatch(ctx context.Context, e Env, args []string) error {
	s, cfg, err := loadConfig(e.Settings)
	if err != nil {
		return err
	}
	verb, rest := "", []string(nil)
	if len(args) > 0 {
		verb, rest = args[0], args[1:]
	}
	o, positional, err := parseArgs(rest, cfg)
	if err != nil {
		return err
	}
	r := &run{ctx: ctx, e: e, cfg: cfg, settings: s, clones: map[string]string{}}
	switch verb {
	case "preflight":
		return r.preflight(o)
	case "plan":
		if len(positional) == 0 {
			return fail("plan needs at least one PR reference")
		}
		planPath, err := r.plan(positional, o)
		if err != nil {
			return err
		}
		r.say("%s\n", planPath)
		return nil
	case "sweep":
		if len(positional) > 0 {
			return fail("sweep takes no PR references — it reads them from gadfly queue")
		}
		if o.check {
			return r.precheck(o)
		}
		return r.sweep(o)
	case "launch":
		if len(positional) == 0 || !o.waveGiven {
			return fail("launch needs <plan.json> --wave N --prompt-dir <dir>")
		}
		return r.launch(positional[0], o.wave, o)
	case "wait":
		if len(positional) == 0 || !o.waveGiven {
			return fail("wait needs <plan.json> --wave N")
		}
		return r.wait(positional[0], o.wave, o)
	case "close-session":
		if len(rest) > 0 {
			return fail("close-session takes no arguments or flags — it closes the Orca tab it runs in")
		}
		return r.closeSession()
	case "close-session-worker":
		return r.closeSessionWorker()
	}
	return fail("%s", verbsLine)
}
