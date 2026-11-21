package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/charmbracelet/colorprofile"

	"github.com/secondshift-labs/gadfly/internal/style"
)

func onTerminal() bool { return true }

// colorTerminal is the environment of a terminal that has color, with any other variables added.
func colorTerminal(more map[string]string) func(string) (string, bool) {
	return func(name string) (string, bool) {
		if v, ok := more[name]; ok {
			return v, true
		}
		if name == "TERM" {
			return "xterm-256color", true
		}
		return "", false
	}
}

func hasColor(s string) bool { return strings.Contains(s, "\x1b[") }

func TestDoctorOnATerminalPrintsTheSameTextWithColor(t *testing.T) {
	prMachine(t)
	plain, _, _ := gadfly(t, Deps{}, "doctor", "--for", "gadfly-review-pr")
	colored, errOut, status := gadfly(t, Deps{StdoutIsTerminal: onTerminal, LookupEnv: colorTerminal(nil)}, "doctor", "--for", "gadfly-review-pr")
	if status != 1 || errOut != "" {
		t.Errorf("status %d, stderr %q", status, errOut)
	}
	if !hasColor(colored) {
		t.Fatalf("the output on a terminal has no color:\n%q", colored)
	}
	if got := style.Strip(colored); got != plain {
		t.Errorf("without its color the output differs from the plain one:\n%q\nwant:\n%q", got, plain)
	}
	// With NO_COLOR a terminal gets the plain text, and so does an output that is not a terminal.
	deps := Deps{StdoutIsTerminal: onTerminal, LookupEnv: colorTerminal(map[string]string{"NO_COLOR": "1"})}
	if out, _, _ := gadfly(t, deps, "doctor", "--for", "gadfly-review-pr"); out != plain {
		t.Errorf("with NO_COLOR the output differs from the plain one:\n%q", out)
	}
	if out, _, _ := gadfly(t, Deps{LookupEnv: colorTerminal(nil)}, "doctor", "--for", "gadfly-review-pr"); out != plain {
		t.Errorf("with no terminal the output differs from the plain one:\n%q", out)
	}
}

func TestSettingsOnATerminalPrintsTheSameTextWithColor(t *testing.T) {
	deps := exampleMachine(t)
	lookup := deps.LookupEnv
	deps.StdoutIsTerminal = onTerminal
	deps.LookupEnv = func(name string) (string, bool) {
		if name == "TERM" {
			return "xterm-256color", true
		}
		return lookup(name)
	}
	colored, _, status := gadfly(t, deps, "settings")
	if status != 0 || !hasColor(colored) {
		t.Fatalf("status %d, output %q", status, colored)
	}
	if got := style.Strip(colored); got != settingsExample {
		t.Errorf("without its color the output differs from the plain one:\n%s", got)
	}
	// The JSON form never has color.
	if out, _, _ := gadfly(t, deps, "settings", "--format", "json"); hasColor(out) {
		t.Error("--format json printed color")
	}
}

func TestAnErrorOnATerminalHasAColoredLabel(t *testing.T) {
	plainOut, plainErr, _ := gadfly(t, Deps{}, "doctor", "--for", "nobody")
	out, errOut, status := gadfly(t, Deps{StderrIsTerminal: onTerminal, LookupEnv: colorTerminal(nil)}, "doctor", "--for", "nobody")
	if status != 2 || out != plainOut || !hasColor(errOut) {
		t.Errorf("out %q, stderr %q, status %d", out, errOut, status)
	}
	if got := style.Strip(errOut); got != plainErr {
		t.Errorf("without its color the error differs: %q, want %q", got, plainErr)
	}
}

func TestPaintedKeepsEveryByteOfTheText(t *testing.T) {
	color := style.ForProfile(colorprofile.TrueColor, true)
	var out bytes.Buffer
	w, flush := painted(&out, color, func(_ style.Style, line string) string { return "<" + line + ">" })
	// A line that arrives in pieces is painted once, whole. A last line with no end is written by flush.
	for _, piece := range []string{"one\ntw", "o\n", "", "three"} {
		if n, err := w.Write([]byte(piece)); err != nil || n != len(piece) {
			t.Fatalf("Write(%q) = %d, %v", piece, n, err)
		}
	}
	flush()
	if got := out.String(); got != "<one>\n<two>\n<three>" {
		t.Errorf("output = %q", got)
	}
	// With color off, the writer is the one that was given.
	if w, _ := painted(&out, style.Plain(), nil); w != &out {
		t.Error("with color off the writer was wrapped")
	}
}

func TestThePaintFunctionsChangeOnlyTheColor(t *testing.T) {
	color := style.ForProfile(colorprofile.TrueColor, true)
	for _, line := range []string{
		"ok    git             git runs",
		"gap   loupe           loupe is 0.26.0 or later",
		"skip  gh-login        gh is logged in (needs gh)",
		"note  mise            mise (present)",
		"error: loupe is not on PATH",
		"fix: gadfly doctor --fix",
		"warning: the variable X is set",
		"running loupe's installer",
		"",
		"okay",
	} {
		for name, paint := range map[string]func(style.Style, string) string{"doctor": paintDoctor, "label": paintLabel} {
			if got := style.Strip(paint(color, line)); got != line {
				t.Errorf("%s changed the text of %q to %q", name, line, got)
			}
		}
	}
	for _, line := range []string{
		"batch.max  4  built-in",
		"orgs       [\"acme\"]  file",
		"flavor     /x  variable",
		"bot.name   Acme  flavor acme",
		"no-source-here",
	} {
		if got := style.Strip(paintSettings(color, line)); got != line {
			t.Errorf("paintSettings changed the text of %q to %q", line, got)
		}
	}
	if !hasColor(paintDoctor(color, "gap   loupe  x")) || paintDoctor(color, "plain line") != "plain line" {
		t.Error("paintDoctor colors the wrong lines")
	}
	for _, line := range []string{"error: x", "fix: y", "warning: z"} {
		if !hasColor(paintLabel(color, line)) {
			t.Errorf("paintLabel left %q with no color", line)
		}
	}
}

func TestAWarningOnATerminalHasAColoredLabel(t *testing.T) {
	plain := settingsMachine(t, `{"futureKey": 1}`, nil)
	_, plainErr, _ := gadfly(t, plain, "settings")
	if !strings.HasPrefix(plainErr, "warning: the settings file ") || hasColor(plainErr) {
		t.Fatalf("stderr %q", plainErr)
	}
	colored := settingsMachine(t, `{"futureKey": 1}`, map[string]string{"TERM": "xterm-256color"})
	colored.StderrIsTerminal = onTerminal
	_, errOut, status := gadfly(t, colored, "settings")
	if status != 0 || !hasColor(errOut) || !strings.HasPrefix(style.Strip(errOut), "warning: the settings file ") {
		t.Errorf("status %d, stderr %q", status, errOut)
	}
}
