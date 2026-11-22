package batch

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/secondshift-labs/gadfly/internal/jscompat"
)

// Whether an idle agent stopped on something that a second run fixes. It is a port of the batch script's
// stall.js. The sweep reads the last screen of a review agent of an earlier run, and asks here.

// fold writes a text as a pattern that matches it in either case of each ASCII letter. A script's pattern
// with the `i` flag folds the case of ASCII letters only. Go's `(?i)` also takes the long s for an s and the
// Kelvin sign for a k, so no pattern of this package uses it.
func fold(text string) string {
	var pattern strings.Builder
	for _, r := range text {
		switch {
		case 'a' <= r && r <= 'z':
			pattern.WriteString("[" + string(r) + string(r-'a'+'A') + "]")
		case 'A' <= r && r <= 'Z':
			pattern.WriteString("[" + string(r-'A'+'a') + string(r) + "]")
		default:
			pattern.WriteString(regexp.QuoteMeta(string(r)))
		}
	}
	return pattern.String()
}

// space is `\s` as a script's pattern reads it.
const space = jscompat.SpaceClass

var (
	boxSides = strings.NewReplacer("│", " ", "┃", " ", "║", " ")
	spaceRun = regexp.MustCompile(space + `+`)
)

// screenLine makes one line of a captured screen plain: the sides of a box become spaces, each run of
// whitespace becomes one space, and the ends are trimmed.
func screenLine(line string) string {
	return jscompat.TrimSpace(spaceRun.ReplaceAllString(boxSides.Replace(line), " "))
}

// marked reports whether a line starts with a mark of the transcript. Claude marks a message of the
// assistant with `⏺`, or `●` on some terminals, and the result of a tool or an error with the `⎿` gutter. The
// lowest such line is where the transcript ended. What is below it is the input box and the footer.
func marked(line string) bool {
	return strings.HasPrefix(line, "⏺") || strings.HasPrefix(line, "●") || strings.HasPrefix(line, "⎿")
}

var (
	// apiError is anchored at the start of the line, after the gutter. A review quotes code, and the text
	// `API Error` inside a diff is no agent that stopped.
	apiError = regexp.MustCompile(`^(?:⎿` + space + `*)?(?:` + fold("API Error") + `\b|` + fold("Connection error") + `\b|` + fold("Request timed out") + `\b)`)
	// retrying matches a line that says Claude is still trying, which is no stop.
	retrying = regexp.MustCompile(`\b` + fold("Retrying in") + `\b`)
	// limitHit matches the line of a usage limit. Claude Code builds the limit's name from parts (`session`,
	// `5-hour`, `fast`, `weekly Opus`), so any words may stand before `limit`. The clause has to end there, or
	// a wrapped "You've hit your retry limit in …" of a review would read as one.
	//
	// The script's pattern looks ahead for that end, which a pattern of Go cannot do. This one matches the
	// end itself. The two accept the same lines, because only whether the line matches is asked.
	limitHit = regexp.MustCompile(`^(?:⎿` + space + `*)?(?:` + fold("You") + `['’]` + fold("ve hit your ") + `[\w '’-]*` + fold("limit") + space + `*(?:·|$)|` + fold("Claude ") + `(?:` + fold("AI ") + `)?` + fold("usage limit reached") + `)`)

	// resetsWord and inParens are the two ends that both patterns of a reset share: the word before the
	// time, and the zone's name in parentheses after it.
	resetsWord = `\b` + fold("reset") + `[sS]?` + space + `+(?:` + fold("at") + space + `+)?`
	inParens   = `(?:` + space + `*\(([^)]+)\))?`
	// resetAt reads a time of day on a 12-hour clock, and midnight reads the word.
	resetAt  = regexp.MustCompile(resetsWord + `(\d{1,2})(?::(\d{2}))?` + space + `*(` + fold("am") + `|` + fold("pm") + `)\b` + inParens)
	midnight = regexp.MustCompile(resetsWord + `(` + fold("UTC") + space + `+)?` + fold("midnight") + `\b` + inParens)
)

// tailLines is how many lines of a screen, counted from its end, are read.
const tailLines = 40

// The two kinds of stall.
const (
	stallLimit    = "limit"
	stallAPIError = "api-error"
)

// stall is why an agent stopped: on a usage limit, or on an error of the API. Line is the line of the screen
// that says so. Reset is when a limit ends, and is nil when the screen names no time and for an API error.
type stall struct {
	Kind  string
	Line  string
	Reset *resetTime
}

// resetTime is a time of day that a screen names: the hour from 0 to 23, the minute, and the zone's name.
// TZ has no text when the screen names no zone, which means the machine's own.
type resetTime struct {
	Hour   int
	Minute int
	TZ     string
}

// classifyStall reads a screen and says whether its agent stopped on a usage limit or on an API error. It
// returns nil for anything else: a turn that finished, a hand-off, a question.
//
// It reads the last lines that hold text, from the bottom up, and stops with nil at the first line that
// carries a mark of the transcript and is no match itself. So an error above the last mark is never matched.
func classifyStall(screen string) *stall {
	var lines []string
	for _, raw := range strings.Split(screen, "\n") {
		if line := screenLine(raw); line != "" {
			lines = append(lines, line)
		}
	}
	if len(lines) > tailLines {
		lines = lines[len(lines)-tailLines:]
	}
	for i := len(lines) - 1; i >= 0; i-- {
		line := lines[i]
		switch {
		case limitHit.MatchString(line):
			return &stall{Kind: stallLimit, Line: line, Reset: parseReset(line)}
		case apiError.MatchString(line):
			if retrying.MatchString(line) {
				return nil
			}
			return &stall{Kind: stallAPIError, Line: line}
		case marked(line):
			return nil
		}
	}
	return nil
}

// parseReset reads the time that a line says a limit resets at, or returns nil when the line names none.
func parseReset(line string) *resetTime {
	if m := midnight.FindStringSubmatch(line); m != nil {
		if m[1] != "" {
			return &resetTime{TZ: "UTC"}
		}
		return &resetTime{TZ: jscompat.TrimSpace(m[2])}
	}
	m := resetAt.FindStringSubmatch(line)
	if m == nil {
		return nil
	}
	hour, _ := strconv.Atoi(m[1])
	minute := 0
	if m[2] != "" {
		minute, _ = strconv.Atoi(m[2])
	}
	if hour < 1 || hour > 12 || minute > 59 {
		return nil
	}
	hour %= 12
	if strings.ToLower(m[3]) == "pm" {
		hour += 12
	}
	return &resetTime{Hour: hour, Minute: minute, TZ: jscompat.TrimSpace(m[4])}
}

// maxDateMs is the largest time, in milliseconds either side of 1970, that a JavaScript Date holds.
const maxDateMs = 8.64e15

// wallAsUtc returns the fields of the wall clock at a time in a zone, read as if they were UTC. The
// difference from the time itself is the zone's offset at that instant. The fields end at the second, as
// they do in the script. ok is false for a time that a JavaScript Date cannot hold.
func wallAsUtc(ms float64, zone *time.Location) (wall float64, ok bool) {
	if math.IsNaN(ms) || math.Abs(ms) > maxDateMs {
		return 0, false
	}
	t := time.UnixMilli(int64(ms)).In(zone)
	return float64(time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), 0, time.UTC).UnixMilli()), true
}

var errInvalidTime = errors.New("invalid time value")

// resetInstant returns the first instant at or after sinceMs whose wall clock reads the reset's hour and
// minute, in milliseconds. Claude names a time of day and no date, so the time of the stop decides which day
// is meant. The zone is the one that the screen named, or the machine's own when it named none.
//
// It returns an error for a zone that the time zone database does not hold, so that a caller can name the
// screen that it came from. The script's third argument, a zone to use in place of the screen's, is left
// out: no caller gave it.
func resetInstant(reset resetTime, sinceMs float64) (float64, error) {
	zone, name := time.Local, "the local zone"
	if reset.TZ != "" {
		// Local is Go's own name for the machine's zone, and no zone of the database.
		if reset.TZ == "Local" {
			return 0, errors.New("unknown time zone " + reset.TZ)
		}
		named, err := time.LoadLocation(reset.TZ)
		if err != nil {
			return 0, err
		}
		zone, name = named, reset.TZ
	}
	wall, ok := wallAsUtc(sinceMs, zone)
	if !ok {
		return 0, errInvalidTime
	}
	offset := wall - sinceMs
	day := time.UnixMilli(int64(sinceMs + offset)).UTC()
	for add := 0; add <= 2; add++ {
		guess := float64(time.Date(day.Year(), day.Month(), day.Day()+add, reset.Hour, reset.Minute, 0, 0, time.UTC).UnixMilli()) - offset
		guessWall, ok := wallAsUtc(guess, zone)
		if !ok {
			return 0, errInvalidTime
		}
		// One correction takes in a change of daylight saving between the stop and the reset.
		if at := guess - (guessWall - guess - offset); at >= sinceMs {
			return at, nil
		}
	}
	since := time.UnixMilli(int64(sinceMs)).UTC().Format("2006-01-02T15:04:05.000Z")
	return 0, fmt.Errorf("no %d:%02d in %s after %s", reset.Hour, reset.Minute, name, since)
}

// nudgeKey returns the key that a nudge is recorded under. A push gives the pull request a new head and the
// agent a new review, so a stop there is a new stop, under a new key.
func nudgeKey(handle, headSHA string) string {
	return handle + "@" + headSHA
}
