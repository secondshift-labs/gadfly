package doctor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/secondshift-labs/gadfly/internal/proc"
	"github.com/secondshift-labs/gadfly/internal/settings"
)

// handoverMachine is a home folder with gadfly's record of the bot, orca-bots' record of it, both or neither,
// under the state home of the settings that it returns. stateHome, when it is not empty, is XDG_STATE_HOME.
func handoverMachine(t *testing.T, stateHome string, gadflys, orcaBots bool) settings.Env {
	t.Helper()
	env := settings.Env{Home: t.TempDir()}
	if stateHome != "" {
		env.Lookup = func(name string) (string, bool) {
			if name == "XDG_STATE_HOME" {
				return stateHome, true
			}
			return "", false
		}
	}
	write := func(path string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(`{"bot": "Gadfly Reviewer"}`), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if gadflys {
		write(filepath.Join(settings.StateDir(env), "bot.json"))
	}
	if orcaBots {
		write(filepath.Join(settings.StateHome(env), "orca-bots", "gadfly-review.json"))
	}
	return env
}

func TestBotHandoverWaitsForGadflysRecordAndNoneOfOrcaBots(t *testing.T) {
	for name, c := range map[string]struct {
		gadflys, orcaBots, says bool
	}{
		"a machine that never had gadfly bot":   {false, false, false},
		"a bot that waits for orca-bots":        {true, false, true},
		"a bot that orca-bots has taken over":   {true, true, false},
		"a bot that orca-bots set up by itself": {false, true, false},
	} {
		t.Run(name, func(t *testing.T) {
			env := handoverMachine(t, "", c.gadflys, c.orcaBots)
			want := ""
			if c.says {
				want = handoverText(env)
			}
			if got := BotHandover(env); got != want {
				t.Errorf("BotHandover = %q, want %q", got, want)
			}
		})
	}
	// The state home is XDG_STATE_HOME when it is a full path, as orca-bots reads it, and ~/.local/state when it
	// is not: a record under another state home is no record.
	state := t.TempDir()
	if env := handoverMachine(t, state, true, false); BotHandover(env) != handoverText(env) || !strings.Contains(BotHandover(env), filepath.Join(state, "gadfly", "bot.json")) {
		t.Errorf("with XDG_STATE_HOME: %q", BotHandover(env))
	}
	if got := BotHandover(handoverMachine(t, state, true, true)); got != "" {
		t.Errorf("with XDG_STATE_HOME and orca-bots' record: %q", got)
	}
	env := handoverMachine(t, "relative/state", true, false)
	if settings.StateHome(env) != filepath.Join(env.Home, ".local", "state") || BotHandover(env) != handoverText(env) {
		t.Errorf("a relative XDG_STATE_HOME: the state home is %s, and the handover %q", settings.StateHome(env), BotHandover(env))
	}
}

// handoverText is what BotHandover says on a machine, with the path of its gadfly record.
func handoverText(env settings.Env) string {
	return "each automation that gadfly bot set up on this machine fails at every run while it is turned on, until orca-bots takes it over: " +
		"install orca-bots with `curl -fsSL https://secondshift-labs.github.io/orca-bots/install.sh | sh`, then run `orca-bots gadfly-review update`; " +
		"with no such bot left in Orca, remove " + filepath.Join(settings.StateDir(env), "bot.json") + " instead"
}

func TestDoctorNotesABotThatWaitsForOrcaBots(t *testing.T) {
	var want string
	row := func(gadflys, orcaBots bool, target string) (string, int) {
		t.Helper()
		e := Env{Run: proc.OS{}, Settings: handoverMachine(t, "", gadflys, orcaBots)}
		want = "note  orca-bot  gadfly bot moved to orca-bots (" + handoverText(e.Settings) + ")\n"
		out, gaps, err := doctor(t, e, target, nil)
		if err != nil {
			t.Fatal(err)
		}
		return out, gaps
	}
	// A note and no gap, in a run of every row and in a run for a skill, such as the batch skill that
	// orca-bots' own doctor asks about.
	for _, target := range []string{"", Batch} {
		if out, gaps := row(true, false, target); out != want || gaps != 0 {
			t.Errorf("--for %q: gaps %d\n%s\nwant\n%s", target, gaps, out, want)
		}
	}
	// No row on a machine that never had gadfly bot, or once orca-bots has taken the bot over.
	for _, c := range [][2]bool{{false, false}, {true, true}} {
		if out, _ := row(c[0], c[1], ""); strings.Contains(out, "orca-bot") {
			t.Errorf("gadfly's record %v, orca-bots' %v: a row\n%s", c[0], c[1], out)
		}
	}
}
