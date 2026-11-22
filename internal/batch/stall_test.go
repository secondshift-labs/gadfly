package batch

import (
	"reflect"
	"strings"
	"testing"
	"time"

	// The zones of the tests come from the binary, so that no case depends on the machine's own files.
	_ "time/tzdata"
)

// These are the cases of the batch script's stall.test.js, with the same screens and the same expected
// values.

// inputBox is the input box and the footer that Claude draws below a transcript.
var inputBox = []string{
	"╭" + strings.Repeat("─", 62) + "╮",
	"│ >" + strings.Repeat(" ", 60) + "│",
	"╰" + strings.Repeat("─", 62) + "╯",
	"  ⏵⏵ accept edits on (shift+tab to cycle)        Opus 5.5 · 42% ctx",
}

// screenOf is a screen: the lines of a transcript, an empty line, and the input box.
func screenOf(transcript ...string) string {
	return strings.Join(append(append(transcript, ""), inputBox...), "\n")
}

// lineAbove is a screen with one line right above the input box.
func lineAbove(line string) string {
	return strings.Join(append([]string{line}, inputBox...), "\n")
}

// kindOf is the kind of a screen's stall, or no text for a screen with none.
func kindOf(screen string) string {
	if s := classifyStall(screen); s != nil {
		return s.Kind
	}
	return ""
}

// msOf is JavaScript's Date.parse of a time in ISO form, and isoOf is toISOString of its answer.
func msOf(t *testing.T, iso string) float64 {
	t.Helper()
	at, err := time.Parse(time.RFC3339, iso)
	if err != nil {
		t.Fatal(err)
	}
	return float64(at.UnixMilli())
}

func isoOf(ms float64) string {
	return time.UnixMilli(int64(ms)).UTC().Format("2006-01-02T15:04:05.000Z")
}

func TestATurnThatEndedOnAnAPIErrorIsAStall(t *testing.T) {
	s := screenOf(
		"⏺ Reading the reviewer findings back from loupe.",
		"",
		"⏺ Bash(loupe show --run o/r#7@2 --json)",
		`  ⎿  {"loupe":1,"ok":true, ...}`,
		"  ⎿  API Error: Connection error.",
	)
	want := &stall{Kind: "api-error", Line: "⎿ API Error: Connection error."}
	if got := classifyStall(s); !reflect.DeepEqual(got, want) {
		t.Errorf("classifyStall = %+v, want %+v", got, want)
	}
}

func TestAnOverloaded529AndATimeoutAreAPIErrorsToo(t *testing.T) {
	for _, line := range []string{
		`  ⎿  API Error: 529 {"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`,
		"  ⎿  API Error: Request timed out.",
	} {
		if got := kindOf(screenOf(line)); got != "api-error" {
			t.Errorf("%s: kind %q", line, got)
		}
	}
}

func TestARetryLineIsClaudeStillTryingNotAStop(t *testing.T) {
	if got := classifyStall(screenOf("  ⎿  API Error (Connection error.) · Retrying in 4 seconds… (attempt 2/10)")); got != nil {
		t.Errorf("classifyStall = %+v, want none", got)
	}
}

func TestAnAPIErrorEarlierInTheTranscriptDoesNotCountOnceALaterMessageEndedTheTurn(t *testing.T) {
	s := screenOf(
		"  ⎿  API Error: Connection error.",
		"> /gadfly-review-pr 7",
		"⏺ Picking the review back up at Step 6.",
		"  The draft is in loupe as o/r#7@2.",
	)
	if got := classifyStall(s); got != nil {
		t.Errorf("classifyStall = %+v, want none", got)
	}
}

func TestAnAPIErrorStringQuotedInsideADiffIsNotAStall(t *testing.T) {
	s := screenOf(
		"⏺ The handler swallows the error:",
		`    throw new Error("API Error: upstream failed")`,
		"  and nothing logs it.",
	)
	if got := classifyStall(s); got != nil {
		t.Errorf("classifyStall = %+v, want none", got)
	}
}

func TestASessionLimitNamesItsResetTimeAndZone(t *testing.T) {
	s := screenOf("⏺ Spawning the verifiers.", "  ⎿  You've hit your session limit · resets 3pm (America/New_York)")
	want := &stall{
		Kind:  "limit",
		Line:  "⎿ You've hit your session limit · resets 3pm (America/New_York)",
		Reset: &resetTime{Hour: 15, Minute: 0, TZ: "America/New_York"},
	}
	if got := classifyStall(s); !reflect.DeepEqual(got, want) {
		t.Errorf("classifyStall = %+v, want %+v", got, want)
	}
}

func TestASessionLimitWithNoTimeOnScreenIsHeldWithNoReset(t *testing.T) {
	got := classifyStall(screenOf("You’ve hit your session limit"))
	if got == nil || got.Reset != nil {
		t.Errorf("classifyStall = %+v, want a limit with no reset", got)
	}
}

func TestALoupeHandOffOrAFinishedSummaryIsLeftAlone(t *testing.T) {
	if got := classifyStall(screenOf("⏺ Handed off: loupe review is open in the pane beside this one. Waiting on your notes.")); got != nil {
		t.Errorf("a hand-off: %+v", got)
	}
	if got := classifyStall(""); got != nil {
		t.Errorf("an empty screen: %+v", got)
	}
}

func TestParseResetReads12HourTimesWithMinutes(t *testing.T) {
	// A zone of null in the script is no text here.
	for line, want := range map[string]*resetTime{
		"resets 12:30am (Europe/Paris)": {Hour: 0, Minute: 30, TZ: "Europe/Paris"},
		"Your limit will reset at 12pm": {Hour: 12, Minute: 0},
		"resets soon":                   nil,
	} {
		if got := parseReset(line); !reflect.DeepEqual(got, want) {
			t.Errorf("parseReset(%q) = %+v, want %+v", line, got, want)
		}
	}
}

// resetAfter is resetInstant's answer as a time in ISO form.
func resetAfter(t *testing.T, reset resetTime, since string) string {
	t.Helper()
	at, err := resetInstant(reset, msOf(t, since))
	if err != nil {
		t.Fatal(err)
	}
	return isoOf(at)
}

func TestResetInstantPicksTheFirstMatchingWallTimeAfterTheStop(t *testing.T) {
	// 1:10pm in New York (EDT).
	if got := resetAfter(t, resetTime{Hour: 15, TZ: "America/New_York"}, "2026-10-19T17:10:00Z"); got != "2026-10-19T19:00:00.000Z" {
		t.Errorf("resetInstant = %s", got)
	}
}

func TestResetInstantRollsToTheNextDayWhenTheTimeAlreadyPassed(t *testing.T) {
	// 11:10pm in New York.
	if got := resetAfter(t, resetTime{Hour: 2, TZ: "America/New_York"}, "2026-10-20T03:10:00Z"); got != "2026-10-20T06:00:00.000Z" {
		t.Errorf("resetInstant = %s", got)
	}
}

func TestResetInstantSurvivesADSTChangeBetweenTheStopAndTheReset(t *testing.T) {
	// 12:30am EDT, the night that the clocks fall back.
	if got := resetAfter(t, resetTime{Hour: 3, TZ: "America/New_York"}, "2026-11-01T04:30:00Z"); got != "2026-11-01T08:00:00.000Z" {
		t.Errorf("resetInstant = %s", got)
	}
}

// The script's case stops at the present time. No time changes the answer, so this one is fixed.
func TestResetInstantThrowsOnAZoneIntlDoesNotKnow(t *testing.T) {
	if at, err := resetInstant(resetTime{Hour: 3, TZ: "Mars/Olympus"}, msOf(t, "2026-10-19T17:10:00Z")); err == nil {
		t.Errorf("resetInstant = %v, want an error", at)
	}
}

func TestNudgeKeyTiesAStopToTheHeadItHappenedAt(t *testing.T) {
	if nudgeKey("term_1", "aaa") == nudgeKey("term_1", "bbb") {
		t.Error("two heads share one key")
	}
}

func TestLimitNamesBuiltFromPartsAndTheStringsClaudeCodeReallyPrintsAreLimits(t *testing.T) {
	for _, line := range []string{
		"  ⎿  You've hit your session limit · resets 4:20pm (America/New_York) · progress saved",
		"  ⎿  You've hit your 5-hour limit · resets 4am (America/New_York)",
		"  ⎿  You've hit your weekly Opus limit · resets at UTC midnight",
		"  ⎿  You've hit your fast limit",
	} {
		if got := kindOf(lineAbove(line)); got != "limit" {
			t.Errorf("%s: kind %q", line, got)
		}
	}
}

func TestAMidnightResetParsesTo0000InUTCWhenItSaysSo(t *testing.T) {
	for line, want := range map[string]*resetTime{
		"resets at UTC midnight":             {TZ: "UTC"},
		"resets midnight (America/New_York)": {TZ: "America/New_York"},
	} {
		if got := parseReset(line); !reflect.DeepEqual(got, want) {
			t.Errorf("parseReset(%q) = %+v, want %+v", line, got, want)
		}
	}
}

func TestTheAPIErrorsClaudeCodeReallyPrintsAreStalls(t *testing.T) {
	for _, line := range []string{
		"  ⎿  API Error: Connection lost mid-response",
		"  ⎿  API Error: 529 Overloaded. This is a server-side issue, usually temporary — try again in a moment.",
		"  ⎿  API Error: Your computer went to sleep mid-response. The response above may be incomplete.",
	} {
		if got := kindOf(lineAbove(line)); got != "api-error" {
			t.Errorf("%s: kind %q", line, got)
		}
	}
}

func TestAWrappedReviewLineAboutSomeOtherLimitIsNotASessionLimit(t *testing.T) {
	screen := strings.Join(append([]string{"⏺ The retry path is the risk here.", "  You've hit your retry limit in `fetchWithBackoff` when the"}, inputBox...), "\n")
	if got := classifyStall(screen); got != nil {
		t.Errorf("classifyStall = %+v, want none", got)
	}
}
