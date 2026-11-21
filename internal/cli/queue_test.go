package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/secondshift-labs/gadfly/internal/testutil/standin"
)

// recordedQueue is a machine with the stand-in gh of the queue's recorded comparison, at the recording's
// time. internal/queue/testdata holds the stand-in, its answers, and what the queue script printed for them.
func recordedQueue(t *testing.T) Deps {
	t.Helper()
	data, err := filepath.Abs(filepath.Join("..", "queue", "testdata"))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", filepath.Join(data, "bin"))
	t.Setenv("PR_QUEUE_FIXTURES", filepath.Join(data, "gh"))
	t.Setenv("PR_QUEUE_CALLS", "")
	deps := settingsMachine(t, "", map[string]string{"GITHUB_ORGS": "acme acme-internal"})
	deps.Version = "3.4.0"
	deps.Now = func() time.Time { return time.Date(2026, 8, 28, 12, 0, 0, 0, time.UTC) }
	return deps
}

func scriptPrinted(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "queue", "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestQueuePrintsWhatTheScriptPrinted(t *testing.T) {
	// The section is a word, with all for none, and the form is a flag, with markdown for none. Each pair
	// prints what one verb of the script printed.
	for file, args := range map[string][]string{
		"report.golden":         {"queue"},
		"report_reviews.golden": {"queue", "requested"},
		"report_mine.golden":    {"queue", "mine"},
		"all.golden.json":       {"queue", "--format", "json"},
		"reviews.golden.json":   {"queue", "requested", "--format", "json"},
		"mine.golden.json":      {"queue", "mine", "--format=json"},
	} {
		out, errOut, status := gadfly(t, recordedQueue(t), args...)
		if status != 0 || errOut != "" {
			t.Errorf("gadfly %s: status %d, stderr %q", strings.Join(args, " "), status, errOut)
		}
		if out != scriptPrinted(t, file) {
			t.Errorf("gadfly %s does not print the bytes of %s", strings.Join(args, " "), file)
		}
	}
	// The word all and the word markdown say what none says.
	for file, args := range map[string][]string{
		"report.golden":   {"queue", "all", "--format", "markdown"},
		"all.golden.json": {"queue", "--format", "json", "all"},
	} {
		if out, _, _ := gadfly(t, recordedQueue(t), args...); out != scriptPrinted(t, file) {
			t.Errorf("gadfly %s does not print the bytes of %s", strings.Join(args, " "), file)
		}
	}
}

func TestQueuePreflight(t *testing.T) {
	out, errOut, status := gadfly(t, recordedQueue(t), "queue", "preflight")
	// The script's line, with gadfly's version where the script named node's.
	want := "ok: gh authed as octo-viewer, gadfly 3.4.0, orgs: acme acme-internal (from the GITHUB_ORGS env var)\n"
	if out != want || errOut != "" || status != 0 {
		t.Errorf("out %q, stderr %q, status %d", out, errOut, status)
	}
	// From the settings file, the line names the file.
	deps := recordedQueue(t)
	file := settingsMachine(t, `{"orgs": ["acme"]}`, nil)
	deps.Home, deps.LookupEnv = file.Home, file.LookupEnv
	if out, _, status = gadfly(t, deps, "queue", "preflight"); status != 0 || !strings.HasSuffix(out, "orgs: acme (from the settings file)\n") {
		t.Errorf("from the file: out %q, status %d", out, status)
	}
}

func TestQueueRefusesWrongArgumentsBeforeItAsksGitHub(t *testing.T) {
	d := standin.Only(t)
	d.Add("gh", standin.Answer{})
	deps := settingsMachine(t, "", map[string]string{"GITHUB_ORGS": "acme"})
	// Wrong arguments are a usage error, as for every command of gadfly: status 2, and one error line.
	for line, args := range map[string][]string{
		"error: queue takes requested, mine or all, and got 'everything'\n": {"queue", "everything"},
		"error: queue takes requested, mine or all, and got 'report'\n":     {"queue", "report"},
		// The script's word for the first section is the JSON's key, and no word of the command.
		"error: queue takes requested, mine or all, and got 'reviews'\n":   {"queue", "reviews"},
		"error: queue takes requested, mine or all, and got ''\n":          {"queue", ""},
		"error: queue takes one word, requested, mine or all, and got 2\n": {"queue", "requested", "mine"},
		"error: --format takes markdown or json, and got 'yaml'\n":         {"queue", "--format", "yaml"},
		"error: --format takes markdown or json, and got 'JSON'\n":         {"queue", "mine", "--format", "JSON"},
		"error: unknown flag: --json\n":                                    {"queue", "--json"},
		// What a run leaves out is one qualifier for each flag, and nothing that could hold a second.
		"error: --exclude: \"is:draft OR is:open\" is not one search qualifier such as author:app/renovate or label:\"autorelease: pending\", with no dash before it and no comma in it\n": {"queue", "--exclude", "is:draft OR is:open"},
		"error: unknown command \"extra\" for \"gadfly queue preflight\"\n": {"queue", "preflight", "extra"},
	} {
		out, errOut, status := gadfly(t, deps, args...)
		if out != "" || errOut != line || status != 2 {
			t.Errorf("gadfly %q: out %q, stderr %q, status %d; want %q and 2", args, out, errOut, status, line)
		}
	}
	if calls := d.Calls("gh"); len(calls) != 0 {
		t.Errorf("gh was called for wrong arguments: %q", calls)
	}
	// The help names the words and the flag.
	out, errOut, status := gadfly(t, deps, "queue", "--help")
	if status != 0 || errOut != "" || !strings.Contains(out, "Usage: gadfly queue [requested|mine|all] [--format <markdown|json>] [--exclude <qualifier>]...\n") || !strings.Contains(out, "preflight") {
		t.Errorf("the help: status %d, stderr %q\n%s", status, errOut, out)
	}
}

func TestQueueExcludeLeavesOutMoreForOneRun(t *testing.T) {
	d := standin.Only(t)
	d.Add("gh",
		standin.Answer{When: []string{"auth", "status"}},
		standin.Answer{When: []string{"api", "graphql", "-f", "query={viewer{login}}"}, Stdout: "octo-viewer\n"},
		standin.Answer{When: []string{"api", "graphql"}, Stdout: `{"data":{"search":{"issueCount":0,"nodes":[]}}}`},
	)
	deps := settingsMachine(t, "", map[string]string{"GITHUB_ORGS": "acme"})
	out, errOut, status := gadfly(t, deps, "queue", "mine", "--exclude", "is:draft", "--exclude=author:app/renovate")
	if status != 0 || errOut != "" || out != "nothing needs you on your own PRs\n" {
		t.Fatalf("out %q, stderr %q, status %d", out, errOut, status)
	}
	calls := d.Calls("gh")
	want := "q=is:pr state:open archived:false -author:app/dependabot -is:draft -author:app/renovate org:acme author:@me"
	if last := calls[len(calls)-1]; last[len(last)-1] != want {
		t.Errorf("the search = %q, want %q", last[len(last)-1], want)
	}
}

func TestQueueStopsWithOneLineWhenItCannotRun(t *testing.T) {
	// No organizations: the listed message, and no search.
	d := standin.Only(t)
	d.Add("gh", standin.Answer{When: []string{"auth", "status"}})
	deps := settingsMachine(t, "", nil)
	for _, args := range [][]string{{"queue"}, {"queue", "all", "--format", "json"}, {"queue", "mine"}, {"queue", "preflight"}} {
		out, errOut, status := gadfly(t, deps, args...)
		want := "pr-queue: no organizations are set — run `gadfly settings set orgs my-org my-other-org`, or export GITHUB_ORGS as a space-separated list of the org logins to search, such as GITHUB_ORGS='my-org my-other-org'\n"
		if out != "" || errOut != want || status != 1 {
			t.Errorf("gadfly %q: out %q, stderr %q, status %d", args, out, errOut, status)
		}
	}
	for _, call := range d.Calls("gh") {
		if strings.Join(call, " ") != "auth status" {
			t.Errorf("gh was called with no organizations set: %q", call)
		}
	}
	// A gh call that fails: status 1, one line with gh's message, and no half of a queue on stdout.
	d = standin.Only(t)
	d.Add("gh",
		standin.Answer{When: []string{"auth", "status"}},
		standin.Answer{When: []string{"api", "graphql", "-f", "query={viewer{login}}"}, Stdout: "octo-viewer\n"},
		standin.Answer{When: []string{"api", "graphql"}, Stderr: "gh: Bad Gateway (HTTP 502)\nmore\n", Status: 1},
	)
	deps = settingsMachine(t, "", map[string]string{"GITHUB_ORGS": "acme"})
	out, errOut, status := gadfly(t, deps, "queue")
	if out != "" || errOut != "pr-queue: gh api graphql exited with status 1: gh: Bad Gateway (HTTP 502)\n" || status != 1 {
		t.Errorf("a gh call that fails: out %q, stderr %q, status %d", out, errOut, status)
	}
	// A call that fails after the first section was read: the search for the viewer's own. Nothing of the
	// first section is on stdout, in either form.
	for _, form := range []string{"markdown", "json"} {
		d = standin.Only(t)
		d.Add("gh",
			standin.Answer{When: []string{"auth", "status"}},
			standin.Answer{When: []string{"api", "graphql", "-f", "query={viewer{login}}"}, Stdout: "octo-viewer\n"},
			standin.Answer{When: []string{"api", "graphql"}, Stdout: `{"data":{"search":{"issueCount":0,"nodes":[]}}}`},
			standin.Answer{When: []string{"api", "graphql"}, Stdout: `{"data":{"search":{"issueCount":0,"nodes":[]}}}`},
			standin.Answer{When: []string{"api", "graphql"}, Stderr: "gh: Bad Gateway (HTTP 502)\n", Status: 1},
		)
		out, errOut, status = gadfly(t, deps, "queue", "all", "--format", form)
		if out != "" || errOut != "pr-queue: gh api graphql exited with status 1: gh: Bad Gateway (HTTP 502)\n" || status != 1 {
			t.Errorf("the third search fails, as %s: out %q, stderr %q, status %d", form, out, errOut, status)
		}
		if calls := d.Calls("gh"); len(calls) != 5 {
			t.Errorf("as %s: %d calls, want the login, the viewer and three searches", form, len(calls))
		}
	}
	// No gh at all.
	standin.Only(t)
	if _, errOut, status = gadfly(t, deps, "queue", "--format", "json"); errOut != "pr-queue: gh not found — install the GitHub CLI\n" || status != 1 {
		t.Errorf("no gh: stderr %q, status %d", errOut, status)
	}
}
