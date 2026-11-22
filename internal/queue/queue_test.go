package queue

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/secondshift-labs/gadfly/internal/proc"
	"github.com/secondshift-labs/gadfly/internal/settings"
	"github.com/secondshift-labs/gadfly/internal/testutil/standin"
)

// machine is a home folder and a stand-in gh that is logged in. vars are the environment variables that the
// settings see.
func machine(t *testing.T, vars map[string]string) (Env, *standin.Dir) {
	t.Helper()
	d := standin.Only(t)
	d.Add("gh", standin.Answer{When: []string{"auth", "status"}})
	return Env{
		Run:      proc.OS{},
		Settings: settings.Env{Home: t.TempDir(), Lookup: func(name string) (string, bool) { v, ok := vars[name]; return v, ok }},
		Version:  "3.4.0",
		Now:      func() time.Time { return time.Date(2026, 8, 28, 12, 0, 0, 0, time.UTC) },
	}, d
}

func orgs(list string) map[string]string { return map[string]string{"GITHUB_ORGS": list} }

func settingsFile(t *testing.T, e Env, text string) {
	t.Helper()
	path := settings.FilePath(e.Settings)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// failed requires a *Failure and returns its line.
func failed(t *testing.T, err error) string {
	t.Helper()
	var f *Failure
	if !errors.As(err, &f) {
		t.Fatalf("err = %v, want a failure of the queue", err)
	}
	return f.Msg
}

func TestPreflightNamesTheLoginTheVersionAndWhereTheOrgsCameFrom(t *testing.T) {
	// From the variable.
	e, d := machine(t, orgs("acme  acme-internal"))
	d.Add("gh", standin.Answer{When: []string{"api", "graphql"}, Stdout: "octo-viewer\n"})
	got, err := Preflight(context.Background(), e)
	if err != nil || got != "ok: gh authed as octo-viewer, gadfly 3.4.0, orgs: acme acme-internal (from the GITHUB_ORGS env var)\n" {
		t.Errorf("line %q, err %v", got, err)
	}
	// It makes the script's two calls and no search.
	if calls := d.Calls("gh"); len(calls) != 2 || strings.Join(calls[0], " ") != "auth status" ||
		strings.Join(calls[1], " ") != "api graphql -f query={viewer{login}} --jq .data.viewer.login" {
		t.Errorf("calls = %q", calls)
	}
	// From the settings file.
	e, d = machine(t, nil)
	settingsFile(t, e, `{"orgs": ["acme"]}`)
	d.Add("gh", standin.Answer{When: []string{"api", "graphql"}, Stdout: "octo-viewer\n"})
	if got, err = Preflight(context.Background(), e); err != nil || got != "ok: gh authed as octo-viewer, gadfly 3.4.0, orgs: acme (from the settings file)\n" {
		t.Errorf("line %q, err %v", got, err)
	}
	// The variable wins over the file, and the line says so.
	e, d = machine(t, orgs("other"))
	settingsFile(t, e, `{"orgs": ["acme"]}`)
	d.Add("gh", standin.Answer{When: []string{"api", "graphql"}, Stdout: "octo-viewer\n"})
	if got, err = Preflight(context.Background(), e); err != nil || !strings.HasSuffix(got, "orgs: other (from the GITHUB_ORGS env var)\n") {
		t.Errorf("line %q, err %v", got, err)
	}
}

func TestNoOrganizationsIsARefusalAndNeverAWiderSearch(t *testing.T) {
	want := "no organizations are set — run `gadfly settings set orgs my-org my-other-org`, or export GITHUB_ORGS as a space-separated list of the org logins to search, such as GITHUB_ORGS='my-org my-other-org'"
	for name, set := range map[string]func(t *testing.T, e Env){
		"nothing is set":            func(*testing.T, Env) {},
		"the file's list is empty":  func(t *testing.T, e Env) { settingsFile(t, e, `{"orgs": []}`) },
		"the file holds other keys": func(t *testing.T, e Env) { settingsFile(t, e, `{"batch": {"max": 2}}`) },
	} {
		t.Run(name, func(t *testing.T) {
			e, d := machine(t, nil)
			set(t, e)
			for verb, run := range verbs() {
				if got := failed(t, run(e)); got != want {
					t.Errorf("%s: %q", verb, got)
				}
			}
			// Nothing is asked of GitHub but whether the login is there.
			for _, call := range d.Calls("gh") {
				if strings.Join(call, " ") != "auth status" {
					t.Errorf("gh was called: %q", call)
				}
			}
		})
	}
}

// verbs runs each verb and gives back its error.
func verbs() map[string]func(e Env) error {
	ctx := context.Background()
	return map[string]func(e Env) error{
		"reviews":   func(e Env) error { _, err := Reviews(ctx, e); return err },
		"mine":      func(e Env) error { _, err := Mine(ctx, e); return err },
		"all":       func(e Env) error { _, err := All(ctx, e); return err },
		"report":    func(e Env) error { _, err := Report(ctx, e, "all"); return err },
		"preflight": func(e Env) error { _, err := Preflight(ctx, e); return err },
	}
}

func TestAListThatIsNotValidIsRefusedWithItsReason(t *testing.T) {
	// A variable that yields no login keeps the script's message.
	e, _ := machine(t, orgs("   "))
	_, err := Preflight(context.Background(), e)
	if got := failed(t, err); got != "$GITHUB_ORGS is set but yields no org login — give a space-separated list of org logins" {
		t.Errorf("a blank variable: %q", got)
	}
	// A login with a character that no login has is refused, and names the setting and its source.
	e, _ = machine(t, orgs("acme bad*org"))
	_, err = All(context.Background(), e)
	if got := failed(t, err); !strings.Contains(got, "orgs") || !strings.Contains(got, "letters, digits and dashes only") {
		t.Errorf("a login that is not valid: %q", got)
	}
	e, _ = machine(t, nil)
	settingsFile(t, e, `{"orgs": ["-acme"]}`)
	_, err = All(context.Background(), e)
	if got := failed(t, err); !strings.Contains(got, "letters, digits and dashes only") {
		t.Errorf("a login from the file that is not valid: %q", got)
	}
	// The variable is split as bash splits it: on the space, the tab and the newline. Any other whitespace
	// stays in its login, and such a login is refused, as the script refuses it.
	for _, raw := range []string{"acme\r", "acme\u00a0acme-internal", "acme\vacme-internal", "acme\u0085"} {
		e, d := machine(t, orgs(raw))
		_, err = All(context.Background(), e)
		if got := failed(t, err); !strings.Contains(got, "letters, digits and dashes only") {
			t.Errorf("GITHUB_ORGS=%q: %q", raw, got)
		}
		for _, call := range d.Calls("gh") {
			if strings.Join(call, " ") != "auth status" {
				t.Errorf("GITHUB_ORGS=%q: gh was called: %q", raw, call)
			}
		}
	}
	// A tab and a newline do split.
	e, d := machine(t, orgs("acme\tacme-internal\nacme-third"))
	d.Add("gh", standin.Answer{When: []string{"api", "graphql"}, Stdout: "octo-viewer\n"})
	if line, err := Preflight(context.Background(), e); err != nil || !strings.Contains(line, "orgs: acme acme-internal acme-third ") {
		t.Errorf("a tab and a newline: %q, %v", line, err)
	}
	// A settings file that cannot be read stops the queue too.
	e, _ = machine(t, nil)
	settingsFile(t, e, `{"orgs": `)
	_, err = All(context.Background(), e)
	if got := failed(t, err); !strings.Contains(got, "settings") {
		t.Errorf("a file that cannot be read: %q", got)
	}
}

func TestTheQueueNeedsGhAndALogin(t *testing.T) {
	e, _ := machine(t, orgs("acme"))
	standin.Only(t)
	for verb, run := range verbs() {
		if got := failed(t, run(e)); got != "gh not found — install the GitHub CLI" {
			t.Errorf("%s with no gh: %q", verb, got)
		}
	}
	d := standin.Only(t)
	d.Add("gh", standin.Answer{When: []string{"auth", "status"}, Stderr: "You are not logged into any GitHub hosts.\n", Status: 1})
	for verb, run := range verbs() {
		if got := failed(t, run(e)); got != "gh is not authenticated — run 'gh auth login' (needs the read:org and repo scopes)" {
			t.Errorf("%s with no login: %q", verb, got)
		}
	}
}

// searchArg is the query of a search, as gh receives it. A stand-in's answer is chosen by whole arguments.
const searchArg = "query=query($q: String!) { search(query: $q, type: ISSUE, first: 100) { issueCount nodes { ... on PullRequest { number repository { nameWithOwner } } } } }"

func TestAGhCallThatFailsStopsTheQueueWithGhsMessage(t *testing.T) {
	search := `{"data":{"search":{"issueCount":1,"nodes":[{"number":7,"repository":{"nameWithOwner":"acme/alpha"}}]}}}`
	for name, c := range map[string]struct {
		answers []standin.Answer
		want    string
		// calls is how many calls the queue makes before it stops, the check of the login among them.
		calls int
	}{
		"the viewer": {[]standin.Answer{{When: []string{"api", "graphql"}, Stderr: "gh: Bad credentials (HTTP 401)\n", Status: 1}},
			"gh api graphql exited with status 1: gh: Bad credentials (HTTP 401)", 2},
		"no login in the answer": {[]standin.Answer{{When: []string{"api", "graphql"}, Stdout: "null\n"}},
			"could not resolve your GitHub login from 'gh api graphql'", 2},
		"a search": {[]standin.Answer{
			{When: []string{"api", "graphql", "-f", "query={viewer{login}}"}, Stdout: "octo-viewer\n"},
			{When: []string{"api", "graphql"}, Stderr: "gh: Bad Gateway (HTTP 502)\n", Status: 1},
		}, "gh api graphql exited with status 1: gh: Bad Gateway (HTTP 502)", 3},
		"the details": {[]standin.Answer{
			{When: []string{"api", "graphql", "-f", "query={viewer{login}}"}, Stdout: "octo-viewer\n"},
			{When: []string{"api", "graphql", "-f", searchArg}, Stdout: search},
			{When: []string{"api", "graphql", "-f", searchArg}, Stdout: search},
			{When: []string{"api", "graphql"}, Stdout: `{"errors":[{"message":"Could not resolve to a Repository"}]}`, Stderr: "gh: Could not resolve to a Repository with the name 'acme/alpha'.\n", Status: 1},
		}, "gh api graphql exited with status 1: gh: Could not resolve to a Repository with the name 'acme/alpha'.", 5},
		"details that are no list": {[]standin.Answer{
			{When: []string{"api", "graphql", "-f", "query={viewer{login}}"}, Stdout: "octo-viewer\n"},
			{When: []string{"api", "graphql", "-f", searchArg}, Stdout: search},
			{When: []string{"api", "graphql", "-f", searchArg}, Stdout: search},
			{When: []string{"api", "graphql"}, Stdout: "not json"},
		}, "gh api graphql printed no list of pull requests", 5},
	} {
		t.Run(name, func(t *testing.T) {
			e, d := machine(t, orgs("acme"))
			d.Add("gh", c.answers...)
			_, err := All(context.Background(), e)
			if got := failed(t, err); !strings.HasPrefix(got, c.want) {
				t.Errorf("failure = %q, want it to start with %q", got, c.want)
			}
			if calls := d.Calls("gh"); len(calls) != c.calls {
				t.Errorf("the queue made %d calls before it stopped, want %d: %q", len(calls), c.calls, calls)
			}
			// The report stops the same way, and prints no queue.
			if text, err := Report(context.Background(), e, "all"); err == nil || text != "" {
				t.Errorf("the report: %q, %v", text, err)
			}
		})
	}
}

// The three searches of a queue for the organization acme, as gh receives each: its last argument.
const (
	requestedQ = "q=is:pr state:open archived:false draft:false -author:app/dependabot org:acme -author:@me review-requested:@me"
	reviewedQ  = "q=is:pr state:open archived:false draft:false -author:app/dependabot org:acme -author:@me reviewed-by:@me"
	ownQ       = "q=is:pr state:open archived:false -author:app/dependabot org:acme author:@me"
)

// found is a search's answer that holds the pull requests of one repository with the numbers.
func found(repo string, numbers ...int) string {
	var nodes []string
	for _, n := range numbers {
		nodes = append(nodes, `{"number":`+strconv.Itoa(n)+`,"repository":{"nameWithOwner":"`+repo+`"}}`)
	}
	return `{"data":{"search":{"issueCount":` + strconv.Itoa(len(numbers)) + `,"nodes":[` + strings.Join(nodes, ",") + `]}}}`
}

func TestACallThatFailsLateStopsTheQueueToo(t *testing.T) {
	// Every call after the first search is one that a queue could go on without, and print a part of itself
	// as if it were the whole. Each of them stops the queue, with gh's message and nothing of the queue.
	viewerOK := standin.Answer{When: []string{"api", "graphql", "-f", "query={viewer{login}}"}, Stdout: "octo-viewer\n"}
	search := func(q, stdout string) standin.Answer {
		return standin.Answer{When: []string{"api", "graphql", "-f", searchArg, "-f", q}, Stdout: stdout}
	}
	details := func(stdout string, keys ...string) standin.Answer {
		return standin.Answer{When: []string{"api", "graphql", "-f", "query=" + document(keys)}, Stdout: stdout}
	}
	broken := func(when ...string) standin.Answer {
		return standin.Answer{When: append([]string{"api", "graphql", "-f"}, when...), Stderr: "gh: Bad Gateway (HTTP 502)\n", Status: 1}
	}
	// Twenty-six pull requests wait on the viewer, so their details take two calls.
	var numbers []int
	var keys []string
	for n := 10; n < 36; n++ {
		numbers = append(numbers, n)
		keys = append(keys, "acme/alpha#"+strconv.Itoa(n))
	}
	for name, c := range map[string]struct {
		answers []standin.Answer
		// calls is how many calls the queue makes before it stops, the check of the login among them.
		calls int
	}{
		"the second search": {[]standin.Answer{
			viewerOK, search(requestedQ, found("acme/alpha", 7)), broken(searchArg, "-f", reviewedQ),
		}, 4},
		"the second call for details": {[]standin.Answer{
			viewerOK, search(requestedQ, found("acme/alpha", numbers...)), search(reviewedQ, found("acme/alpha")),
			details("[]", keys[:25]...), broken("query=" + document(keys[25:])),
		}, 6},
		"the search for the viewer's own": {[]standin.Answer{
			viewerOK, search(requestedQ, found("acme/alpha", 7)), search(reviewedQ, found("acme/alpha")),
			details("[]", "acme/alpha#7"), broken(searchArg, "-f", ownQ),
		}, 6},
		"the details of the viewer's own": {[]standin.Answer{
			viewerOK, search(requestedQ, found("acme/alpha", 7)), search(reviewedQ, found("acme/alpha")),
			details("[]", "acme/alpha#7"), search(ownQ, found("acme/beta", 9)), broken("query=" + document([]string{"acme/beta#9"})),
		}, 7},
	} {
		t.Run(name, func(t *testing.T) {
			e, d := machine(t, orgs("acme"))
			d.Add("gh", c.answers...)
			q, err := All(context.Background(), e)
			if got := failed(t, err); got != "gh api graphql exited with status 1: gh: Bad Gateway (HTTP 502)" {
				t.Errorf("failure = %q", got)
			}
			if q != nil {
				t.Errorf("a part of the queue came back: %+v", q)
			}
			if calls := d.Calls("gh"); len(calls) != c.calls {
				t.Errorf("the queue made %d calls before it stopped, want %d", len(calls), c.calls)
			}
			// The same answers stop the report, with no text.
			e, d = machine(t, orgs("acme"))
			d.Add("gh", c.answers...)
			if text, err := Report(context.Background(), e, "all"); err == nil || text != "" {
				t.Errorf("the report: %q, %v", text, err)
			}
		})
	}
	// Preflight asks for the login, and a call that fails there is a failure, and no line that says ok.
	e, d := machine(t, orgs("acme"))
	d.Add("gh", broken("query={viewer{login}}"))
	line, err := Preflight(context.Background(), e)
	if got := failed(t, err); got != "gh api graphql exited with status 1: gh: Bad Gateway (HTTP 502)" || line != "" {
		t.Errorf("preflight: line %q, failure %q", line, got)
	}
}

func TestASearchWithMoreThanAHundredResultsIsRefused(t *testing.T) {
	// The search reads one page. A queue that is cut short MUST NOT be reported as the whole queue.
	e, d := machine(t, orgs("acme"))
	d.Add("gh",
		standin.Answer{When: []string{"api", "graphql", "-f", "query={viewer{login}}"}, Stdout: "octo-viewer\n"},
		standin.Answer{When: []string{"api", "graphql"}, Stdout: `{"data":{"search":{"issueCount":101,"nodes":[]}}}`},
	)
	_, err := Reviews(context.Background(), e)
	if got := failed(t, err); !strings.HasPrefix(got, "search returned 101 results and the queue reads only the first 100") {
		t.Errorf("failure = %q", got)
	}
	// Exactly a hundred is the whole of it.
	e, d = machine(t, orgs("acme"))
	d.Add("gh",
		standin.Answer{When: []string{"api", "graphql", "-f", "query={viewer{login}}"}, Stdout: "octo-viewer\n"},
		standin.Answer{When: []string{"api", "graphql"}, Stdout: `{"data":{"search":{"issueCount":100,"nodes":[]}}}`},
	)
	if q, err := Reviews(context.Background(), e); err != nil || q.Reviews == nil || len(q.Reviews) != 0 {
		t.Errorf("a hundred results: %+v, %v", q, err)
	}
}

func TestEachVerbAsksOnlyForItsOwnSection(t *testing.T) {
	empty := `{"data":{"search":{"issueCount":0,"nodes":[]}}}`
	answers := []standin.Answer{
		{When: []string{"api", "graphql", "-f", "query={viewer{login}}"}, Stdout: "octo-viewer\n"},
		{When: []string{"api", "graphql"}, Stdout: empty},
	}
	searches := func(d *standin.Dir) []string {
		var qs []string
		for _, call := range d.Calls("gh") {
			if len(call) == 6 && strings.HasPrefix(call[5], "q=") {
				qs = append(qs, strings.TrimPrefix(call[5], "q="))
			}
		}
		return qs
	}
	// The organizations stand in every search, each with its own qualifier, in the order of the list.
	const scope = " org:acme org:acme-internal"
	reviewed := []string{
		"is:pr state:open archived:false draft:false -author:app/dependabot" + scope + " -author:@me review-requested:@me",
		"is:pr state:open archived:false draft:false -author:app/dependabot" + scope + " -author:@me reviewed-by:@me",
	}
	// The viewer's own are searched with drafts: nobody is asked to review a draft, and the viewer's own old
	// draft is what needs a nudge.
	own := "is:pr state:open archived:false -author:app/dependabot" + scope + " author:@me"

	e, d := machine(t, orgs("acme acme-internal"))
	d.Add("gh", answers...)
	q, err := Reviews(context.Background(), e)
	if err != nil || q.Mine != nil || q.Reviews == nil {
		t.Fatalf("reviews: %+v, %v", q, err)
	}
	if got := searches(d); strings.Join(got, "\n") != strings.Join(reviewed, "\n") {
		t.Errorf("the searches of reviews = %q", got)
	}
	// An empty queue is still a queue, with an empty list, and prints as one.
	if got := string(q.JSON()); got != "{\n  \"generated_at\": \"2026-08-28T12:00:00Z\",\n  \"viewer\": \"octo-viewer\",\n  \"orgs\": [\n    \"acme\",\n    \"acme-internal\"\n  ],\n  \"reviews\": []\n}\n" {
		t.Errorf("an empty queue prints as:\n%s", got)
	}

	e, d = machine(t, orgs("acme acme-internal"))
	d.Add("gh", answers...)
	if q, err = Mine(context.Background(), e); err != nil || q.Reviews != nil || q.Mine == nil {
		t.Fatalf("mine: %+v, %v", q, err)
	}
	if got := searches(d); len(got) != 1 || got[0] != own {
		t.Errorf("the searches of mine = %q", got)
	}
	// With nothing found, no detail call is made, and the report says so in the script's words.
	e, d = machine(t, orgs("acme acme-internal"))
	d.Add("gh", answers...)
	text, err := Report(context.Background(), e, "all")
	if err != nil || text != "nothing waiting on you\n\nnothing needs you on your own PRs\n" {
		t.Errorf("the report of an empty queue: %q, %v", text, err)
	}
	if got := searches(d); len(got) != 3 {
		t.Errorf("the searches of all = %q", got)
	}
	if calls := d.Calls("gh"); len(calls) != 5 {
		t.Errorf("an empty queue made %d calls, want the login, the viewer and three searches", len(calls))
	}
}

func TestTheQueueLeavesOutWhatTheSettingNames(t *testing.T) {
	empty := `{"data":{"search":{"issueCount":0,"nodes":[]}}}`
	// searches runs the whole queue and returns the three searches that it made.
	searches := func(t *testing.T, e Env, d *standin.Dir) []string {
		t.Helper()
		d.Add("gh",
			standin.Answer{When: []string{"api", "graphql", "-f", "query={viewer{login}}"}, Stdout: "octo-viewer\n"},
			standin.Answer{When: []string{"api", "graphql"}, Stdout: empty},
		)
		if _, err := All(context.Background(), e); err != nil {
			t.Fatal(err)
		}
		var qs []string
		for _, call := range d.Calls("gh") {
			if len(call) == 6 && strings.HasPrefix(call[5], "q=") {
				qs = append(qs, strings.TrimPrefix(call[5], "q="))
			}
		}
		if len(qs) != 3 {
			t.Fatalf("the queue made %d searches, want 3", len(qs))
		}
		return qs
	}
	const scope = " org:acme"
	want := func(left string) []string {
		return []string{
			"is:pr state:open archived:false draft:false" + left + scope + " -author:@me review-requested:@me",
			"is:pr state:open archived:false draft:false" + left + scope + " -author:@me reviewed-by:@me",
			"is:pr state:open archived:false" + left + scope + " author:@me",
		}
	}
	same := func(t *testing.T, got, want []string) {
		t.Helper()
		if strings.Join(got, "\n") != strings.Join(want, "\n") {
			t.Errorf("the searches:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	}

	// With nothing set, the searches are the script's: they leave out Dependabot's and nothing else.
	e, d := machine(t, orgs("acme"))
	same(t, searches(t, e, d), want(" -author:app/dependabot"))

	// Each qualifier of the setting is negated, in the setting's order, in all three searches. A value in
	// quotes stays one qualifier.
	e, d = machine(t, orgs("acme"))
	settingsFile(t, e, `{"queue": {"exclude": ["author:app/renovate", "label:\"autorelease: pending\"", "is:draft"]}}`)
	same(t, searches(t, e, d), want(` -author:app/renovate -label:"autorelease: pending" -is:draft`))

	// An empty list leaves nothing out, Dependabot's included.
	e, d = machine(t, orgs("acme"))
	settingsFile(t, e, `{"queue": {"exclude": []}}`)
	same(t, searches(t, e, d), want(""))

	// One run can leave out more. What it adds comes after the setting's, once.
	e, d = machine(t, orgs("acme"))
	e.Exclude = []string{"head:release-please--branches--main", "author:app/dependabot"}
	same(t, searches(t, e, d), want(" -author:app/dependabot -head:release-please--branches--main"))
}

func TestWhatTheQueueLeavesOutCanOnlyNarrowTheSearch(t *testing.T) {
	// A qualifier is one name and one value. Anything that could hold a second qualifier, an OR, or a dash
	// of its own is refused, so no item can widen a search past the organizations.
	for _, bad := range []string{
		"-author:app/renovate", "author:a OR author:b", "author:a org:elsewhere", "(author:a)", "author:", "renovate",
		"label:\"a\" org:elsewhere", "",
		// A backslash before the closing quote leaves the quote open on GitHub's side. Two such items
		// would pair their quotes, and what stood between them would be read as qualifiers of its own.
		`label:"zzz\"`, `label:" -org:acme repo:other/x "` + "\\", `author:a\b`, `label:"a\\"`,
		// A comma joins two values for GitHub, and two items for the settings' editor. Two items say it.
		"label:bug,wip", `label:"needs review, urgent"`,
		// A separator or a control character of Unicode is no part of a word.
		"author:a\u00a0org:elsewhere", "author:a\u2028b", "label:\"a\nb\"", "author:a\u200bb", "author:a\tb",
	} {
		t.Run(bad, func(t *testing.T) {
			// From the settings file, it is the settings' own refusal.
			e, _ := machine(t, orgs("acme"))
			settingsFile(t, e, `{"queue": {"exclude": [`+strconv.Quote(bad)+`]}}`)
			if bad != "" {
				_, err := All(context.Background(), e)
				if got := failed(t, err); !strings.Contains(got, "queue.exclude") {
					t.Errorf("from the file: %q", got)
				}
			}
			// For one run, it is the queue's.
			e, d := machine(t, orgs("acme"))
			e.Exclude = []string{bad}
			_, err := All(context.Background(), e)
			if got := failed(t, err); !strings.HasPrefix(got, "a pull request cannot be left out by ") {
				t.Errorf("for one run: %q", got)
			}
			// Nothing is searched with a qualifier that was refused.
			for _, call := range d.Calls("gh") {
				if strings.Join(call, " ") != "auth status" {
					t.Errorf("gh was called: %q", call)
				}
			}
		})
	}
}

func TestTwoItemsCannotPairTheirQuotes(t *testing.T) {
	// The pair that reached past the organizations on GitHub: the first item's quote is left open by a
	// backslash, the second item's first quote closes it, and `-org:acme repo:other/x` stands bare.
	first, second := `label:"zzz\"`, `label:" -org:acme repo:other/x "`
	if err := settings.Qualifier(first); err == nil {
		t.Errorf("%s passed, and its quote stays open", first)
	}
	// The second item is a plain quoted text on its own, and stays one qualifier when nothing before it
	// leaves a quote open.
	if err := settings.Qualifier(second); err != nil {
		t.Errorf("%s: %v", second, err)
	}
	e, d := machine(t, orgs("acme"))
	settingsFile(t, e, `{"queue": {"exclude": [`+strconv.Quote(first)+`, `+strconv.Quote(second)+`]}}`)
	_, err := All(context.Background(), e)
	if got := failed(t, err); !strings.Contains(got, "queue.exclude") {
		t.Errorf("the pair from the file: %q", got)
	}
	for _, call := range d.Calls("gh") {
		if strings.Join(call, " ") != "auth status" {
			t.Errorf("gh was called with the pair: %q", call)
		}
	}
	// What a person does write still passes.
	for _, ok := range []string{
		"author:app/renovate", `label:"autorelease: pending"`, "is:draft", "repo:acme/noisy", "head:release-please--branches--main",
		"created:>2026-01-01", "label:a:b", `label:"café au lait"`, `label:"needs (review)"`, "author:octo-dev",
	} {
		if err := settings.Qualifier(ok); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
}

func TestReportTakesReviewsMineOrAll(t *testing.T) {
	e, d := machine(t, orgs("acme"))
	for _, word := range []string{"", "everything", "Reviews"} {
		_, err := Report(context.Background(), e, word)
		if got := failed(t, err); got != "report takes reviews, mine or all — got '"+word+"'" {
			t.Errorf("report %q: %q", word, got)
		}
	}
	// A word that is refused costs no call.
	if calls := d.Calls("gh"); len(calls) != 0 {
		t.Errorf("gh was called: %q", calls)
	}
}

func TestTheDetailCallsHoldTwentyFivePullRequestsEach(t *testing.T) {
	var keys []string
	for i := range 51 {
		keys = append(keys, "acme/alpha#"+string(rune('a'+i%26))+string(rune('0'+i%10)))
	}
	e, d := machine(t, orgs("acme"))
	d.Add("gh", standin.Answer{When: []string{"api", "graphql"}, Stdout: "[]"})
	if _, err := e.details(context.Background(), keys); err != nil {
		t.Fatal(err)
	}
	calls := d.Calls("gh")
	if len(calls) != 3 {
		t.Fatalf("51 pull requests took %d calls, want 3", len(calls))
	}
	for i, want := range []int{25, 25, 1} {
		doc := strings.TrimPrefix(calls[i][3], "query=")
		if got := strings.Count(doc, ": repository(owner: "); got != want {
			t.Errorf("call %d asks for %d pull requests, want %d", i+1, got, want)
		}
		// Each call starts its aliases at p0 again, ends with the fragment, and is filtered by gh.
		if !strings.HasPrefix(doc, "query {\n  p0: repository(owner: \"acme\", name: \"alpha\") { pullRequest(number: ") ||
			!strings.HasSuffix(doc, "\n}\n"+fragment) || calls[i][4] != "--jq" || calls[i][5] != detailFilter {
			t.Errorf("call %d = %q", i+1, calls[i])
		}
	}
	// No pull request, no call.
	e, d = machine(t, orgs("acme"))
	if prs, err := e.details(context.Background(), nil); err != nil || len(prs) != 0 || len(d.Calls("gh")) != 0 {
		t.Errorf("no keys: %v, %v, %q", prs, err, d.Calls("gh"))
	}
}

func TestTheKeysAreOrderedByBytesAndWithoutRepeats(t *testing.T) {
	got := unique([]string{"acme/beta#2", "acme/alpha_tools#1", "acme/Zeta#3", "acme/alpha-tools#1", "acme/alpha.tools#1", "acme/beta#2", "acme-internal/x#1", "acme/alpha-tools#10", "acme/alpha-tools#9"})
	want := []string{"acme-internal/x#1", "acme/Zeta#3", "acme/alpha-tools#1", "acme/alpha-tools#10", "acme/alpha-tools#9", "acme/alpha.tools#1", "acme/alpha_tools#1", "acme/beta#2"}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("keys = %q, want %q", got, want)
	}
}

func TestATimeIsReadAsJavaScriptReadsIt(t *testing.T) {
	for text, want := range map[string]float64{
		"2026-08-28T12:00:00Z":      1787918400000,
		"2026-08-28T12:00:00.000Z":  1787918400000,
		"2026-08-28T12:00:00.250Z":  1787918400250,
		"2026-08-28T14:00:00+02:00": 1787918400000,
		"2026-08-28":                1787875200000,
	} {
		if got := parseTime(text); got != want {
			t.Errorf("parseTime(%q) = %v, want %v", text, got, want)
		}
	}
	// A text that is no time compares false with everything.
	for _, text := range []string{"", "yesterday", "0"} {
		if got := parseTime(text); got == got {
			t.Errorf("parseTime(%q) = %v, want no number", text, got)
		}
	}
	// A pull request with no commit comes last in its bucket, after one with a head from any real day.
	old := classifyReview(pr(t, obj{"number": 1, "commits": nodes(commitNode(obj{"committedDate": "2011-01-01T00:00:00Z"}))}), viewer)
	none := classifyReview(pr(t, obj{"number": 2, "commits": nodes()}), viewer)
	if none.HeadCommittedAt != nil {
		t.Fatalf("a pull request with no commit has the head %q", *none.HeadCommittedAt)
	}
	q := classified(t, "reviews", []*pullRequest{pr(t, obj{"number": 2, "commits": nodes()}), pr(t, obj{"number": 1, "commits": nodes(commitNode(obj{"committedDate": "2011-01-01T00:00:00Z"}))})}, nil)
	if q.Reviews[0].Number != old.Number || q.Reviews[1].Number != none.Number {
		t.Errorf("order = %d, %d", q.Reviews[0].Number, q.Reviews[1].Number)
	}
}

func TestChangedSinceAsksTheTwoSearchesOfTheReviewsForACountAlone(t *testing.T) {
	since := time.Date(2026, 8, 28, 11, 0, 0, 0, time.FixedZone("", 2*3600))
	queries := func(d *standin.Dir) []string {
		var qs []string
		for _, call := range d.Calls("gh") {
			if len(call) > 5 && strings.HasPrefix(call[5], "q=") {
				qs = append(qs, strings.TrimPrefix(call[5], "q="))
			}
		}
		return qs
	}
	// Nothing changed: both searches run, with the time in UTC, and each is the search of the reviews.
	e, d := machine(t, orgs("acme"))
	d.Add("gh", standin.Answer{When: []string{"api", "graphql"}, Stdout: `{"data":{"search":{"issueCount":0}}}`})
	changed, err := ChangedSince(context.Background(), e, since)
	if changed || err != nil {
		t.Errorf("changed = %v, %v", changed, err)
	}
	base := "is:pr state:open archived:false draft:false -author:app/dependabot org:acme -author:@me"
	want := []string{
		base + " review-requested:@me updated:>=2026-08-28T09:00:00Z",
		base + " reviewed-by:@me updated:>=2026-08-28T09:00:00Z",
	}
	if got := queries(d); !slices.Equal(got, want) {
		t.Errorf("searches = %q, want %q", got, want)
	}
	// The first search that finds one answers, and the second is not asked.
	e, d = machine(t, orgs("acme"))
	d.Add("gh", standin.Answer{When: []string{"api", "graphql"}, Stdout: `{"data":{"search":{"issueCount":2}}}`})
	if changed, err = ChangedSince(context.Background(), e, since); !changed || err != nil || len(queries(d)) != 1 {
		t.Errorf("changed = %v, %v, after %d searches", changed, err, len(queries(d)))
	}
	// A search that fails is an error, and never "nothing changed".
	e, d = machine(t, orgs("acme"))
	d.Add("gh", standin.Answer{When: []string{"api", "graphql"}, Stderr: "gh: rate limited\n", Status: 1})
	if changed, err = ChangedSince(context.Background(), e, since); changed || err == nil {
		t.Errorf("a failed search gave %v, %v", changed, err)
	}
	// With no organizations, nothing is searched.
	e, d = machine(t, nil)
	if _, err = ChangedSince(context.Background(), e, since); err == nil || len(queries(d)) != 0 {
		t.Errorf("no organizations: %v, after %d searches", err, len(queries(d)))
	}
}
