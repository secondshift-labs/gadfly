package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/secondshift-labs/gadfly/internal/testutil/standin"
)

// batchVerbsLine is the script's line for a missing or unknown verb.
const batchVerbsLine = "verbs: preflight | plan <pr-refs...> [--max N] [--neighbors repo,...] [--force] [--review-cmd <cmd>] | sweep [--max N] [--review-cmd <cmd>] [--dry-run] | launch <plan.json> --wave N --prompt-dir <dir> [--dry-run] [--no-confirm] | wait <plan.json> --wave N [--start-grace S] [--deadline S] | close-session"

func TestABadBatchCommandLineIsTheScriptsLineAndStatusOne(t *testing.T) {
	// The verbs read their own arguments, so none of these is cobra's usage error with status 2.
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"batch"}, batchVerbsLine},
		{[]string{"batch", "bogus"}, batchVerbsLine},
		{[]string{"batch", "plan"}, "plan needs at least one PR reference"},
		{[]string{"batch", "plan", "--max=4", "1"}, "unknown flag '--max=4'"},
		{[]string{"batch", "plan", "--Max", "4"}, "unknown flag '--Max'"},
		{[]string{"batch", "wait", "p.json"}, "wait needs <plan.json> --wave N"},
		{[]string{"batch", "launch", "p.json"}, "launch needs <plan.json> --wave N --prompt-dir <dir>"},
		{[]string{"batch", "close-session", "x"}, "close-session takes no arguments or flags — it closes the Orca tab it runs in"},
		{[]string{"batch", "sweep", "12"}, "sweep takes no PR references — it reads them from gadfly queue"},
		// gadfly sweep is gadfly batch sweep.
		{[]string{"sweep", "12"}, "sweep takes no PR references — it reads them from gadfly queue"},
		{[]string{"sweep", "--max", "0"}, "--max must be a positive integer"},
	} {
		out, errOut, status := gadfly(t, Deps{}, c.args...)
		if out != "" || errOut != "review-batch: "+c.want+"\n" || status != 1 {
			t.Errorf("gadfly %q: status %d, stdout %q, stderr\n%q, want\n%q", c.args, status, out, errOut, "review-batch: "+c.want+"\n")
		}
	}
}

func TestTheHelpOfABatchVerbListsTheFlagsThatTheVerbReads(t *testing.T) {
	out, errOut, status := gadfly(t, Deps{}, "batch", "plan", "--help")
	if status != 0 || errOut != "" ||
		!strings.Contains(out, "Usage: gadfly batch plan <pr>... [--max <n>] [--neighbors <repos>] [--force] [--review-cmd <command>]\n") {
		t.Errorf("status %d, stderr %q\n%s", status, errOut, out)
	}
	// A flag that a verb cannot run without is shown with no brackets, as the verbs' own usage line shows it,
	// and its line under Options says so.
	for verb, usage := range map[string]string{
		"launch": "Usage: gadfly batch launch <plan> --wave <n> --prompt-dir <dir> [--dry-run] [--no-confirm]\n",
		"wait":   "Usage: gadfly batch wait <plan> --wave <n> [--start-grace <seconds>] [--deadline <seconds>]\n",
	} {
		page, _, status := gadfly(t, Deps{}, "batch", verb, "--help")
		if status != 0 || !strings.Contains(page, usage) || !strings.Contains(page, "The wave of the plan to act on (required)\n") {
			t.Errorf("gadfly batch %s --help: status %d\n%s", verb, status, page)
		}
	}
	// --help is read wherever it stands among the words, because cobra parses none of them.
	if again, _, status := gadfly(t, Deps{}, "batch", "plan", "795", "--max", "2", "--help"); status != 0 || again != out {
		t.Errorf("status %d\n%s", status, again)
	}
	// gadfly sweep and gadfly batch sweep take the same flags.
	short, _, _ := gadfly(t, Deps{}, "sweep", "--help")
	long, _, _ := gadfly(t, Deps{}, "batch", "sweep", "--help")
	options := func(page string) string {
		_, rest, _ := strings.Cut(page, "\nOptions:\n")
		list, _, _ := strings.Cut(rest, "\n\n")
		return list
	}
	if options(short) == "" || options(short) != options(long) {
		t.Errorf("gadfly sweep lists\n%s\nand gadfly batch sweep lists\n%s", options(short), options(long))
	}
	for _, flag := range []string{"--max <n>", "--review-cmd <command>", "--dry-run", "--check", "--timing", "--quiet-repeats"} {
		if !strings.Contains(options(short), "  "+flag+" ") {
			t.Errorf("gadfly sweep --help does not list %s:\n%s", flag, options(short))
		}
	}
	// The worker that close-session starts is in no help page.
	if page, _, _ := gadfly(t, Deps{}, "batch", "--help"); strings.Contains(page, "worker") {
		t.Errorf("the help of gadfly batch names the worker:\n%s", page)
	}
}

func TestTheCheckOfASweepEndsWithZeroForAFaultAndPrintsNoNotice(t *testing.T) {
	// A machine with no program at all, so that the check cannot ask Orca. A fault never ends the check
	// with 1, which an automation would record as "nothing to do", and skip the hour.
	d := standin.Only(t)
	deps := settingsMachine(t, "", nil)
	out, errOut, status := gadfly(t, deps, "sweep", "--check")
	if status != 0 || out != "" || !strings.HasPrefix(errOut, "review-batch: orca worktree ps --limit 10000 failed") {
		t.Errorf("no Orca: status %d, stdout %q, stderr %q", status, out, errOut)
	}
	// The same fault stops a sweep that is no check with 1, and gadfly batch sweep is the same command.
	for _, args := range [][]string{{"batch", "sweep", "--check"}, {"sweep", "--check", "--timing"}} {
		if _, errOut, status := gadfly(t, deps, args...); status != 0 || !strings.Contains(errOut, "review-batch: orca worktree ps") {
			t.Errorf("gadfly %q: status %d, stderr %q", args, status, errOut)
		}
	}
	// A settings file that cannot be read.
	broken := settingsMachine(t, "{", nil)
	if _, errOut, status := gadfly(t, broken, "sweep", "--check"); status != 0 || !strings.HasPrefix(errOut, "review-batch: ") {
		t.Errorf("a broken settings file: status %d, stderr %q", status, errOut)
	}
	if _, _, status := gadfly(t, broken, "sweep", "--max", "1"); status != 1 {
		t.Errorf("a sweep with a broken settings file: status %d, want 1", status)
	}

	// A release is when a command ends with a look for a newer release, which asks gh and writes a file.
	// The check runs unattended before every sweep, and ends with no look. The look gets more seconds than
	// its two, because a stand-in gh on a busy machine has taken longer than that to start.
	release := settingsMachine(t, `{"update": {"noticeSeconds": 30}}`, nil)
	release.Version, release.PluginVersion = "3.4.0", "3.4.0"
	release.StderrIsTerminal = func() bool { return true }
	if _, _, status := gadfly(t, release, "sweep", "--check"); status != 0 {
		t.Errorf("the check as a release: status %d", status)
	}
	if calls := d.Calls("gh"); len(calls) != 0 {
		t.Errorf("the check asked gh for a newer release: %q", calls)
	}
	if _, err := os.Stat(filepath.Join(release.Home, ".local")); err == nil {
		t.Error("the check as a release wrote under the state folder")
	}
	// The same machine does give another command its look, so the check above can fail.
	d.Add("gh", standin.Answer{Stdout: "{}\n"})
	if _, _, status := gadfly(t, release, "settings"); status != 0 || len(d.Calls("gh")) == 0 {
		t.Errorf("gadfly settings: status %d, and gh was asked %d times, so this test cannot tell a look from none", status, len(d.Calls("gh")))
	}
}
