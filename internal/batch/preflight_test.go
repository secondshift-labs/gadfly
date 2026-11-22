package batch

import (
	"reflect"
	"strings"
	"testing"

	"github.com/secondshift-labs/gadfly/internal/testutil/standin"
)

// The script has no test of `preflight`. These cases hold its two lines as the script printed them against
// the same answers, with gadfly's version where the script's first line held Node's.

// The usual answers of the three programs that a preflight asks.
var (
	preflightLogin = standin.Answer{When: []string{"api", "user"}, Stdout: "octo\n"}
	preflightOrca  = standin.Answer{When: []string{"status"}, Stdout: orcaOK(`{"app":{"running":true},"runtime":{"state":"ready","reachable":true,"appVersion":"1.4.2"}}`)}
	preflightLoupe = []standin.Answer{
		{When: []string{"--version"}, Stdout: `{"loupe":1,"loupeVersion":"0.31.0"}` + "\n"},
		{When: []string{"list"}, Stdout: `{"loupe":1,"ok":true,"runs":[]}` + "\n"},
	}
)

// preflightCalls returns the calls that a program received, each as one line.
func preflightCalls(b *box, program string) []string {
	lines := []string{}
	for _, call := range b.Stand.Calls(program) {
		lines = append(lines, strings.Join(call, " "))
	}
	return lines
}

// preflightStops requires that a preflight ended with status 1, with one line on stderr and nothing on
// stdout.
func preflightStops(t *testing.T, b *box, want string, args ...string) {
	t.Helper()
	status := b.run(append([]string{"preflight"}, args...)...)
	if status != 1 || b.Out.Len() != 0 || b.Err.String() != "review-batch: "+want+"\n" {
		t.Errorf("status %d, stdout %q\nstderr %q\nwant   %q", status, b.Out.String(), b.Err.String(), "review-batch: "+want+"\n")
	}
}

const preflightNoOrca = "Orca is NOT running or its CLI is not on PATH — install Orca, start it with `orca open`, and check `orca status`. Each repo in a batch also has to be an Orca repo: `orca repo add --path <clone>`"

func TestPreflightWithAReviewCommandThatWritesLoupeRuns(t *testing.T) {
	b := newBox(t)
	b.Stand.Add("gh", preflightLogin)
	b.Stand.Add("orca", preflightOrca)
	b.Stand.Add("loupe", preflightLoupe...)

	if status := b.run("preflight"); status != 0 {
		t.Fatalf("status %d: %s", status, b.Err.String())
	}
	want := "ok: gh authed as octo, gadfly 9.9.9, orca: running 1.4.2, loupe: 0.31.0\n" +
		"mode: loupe (/gadfly:gadfly-review-pr)\n"
	if b.Out.String() != want || b.Err.Len() != 0 {
		t.Errorf("stdout %q, stderr %q\nwant   %q", b.Out.String(), b.Err.String(), want)
	}
	// The script's calls, in its order within each program. The list is read only to learn that the store
	// can be read.
	if got := preflightCalls(b, "gh"); !reflect.DeepEqual(got, []string{"api user --jq .login"}) {
		t.Errorf("gh calls = %q", got)
	}
	if got := preflightCalls(b, "orca"); !reflect.DeepEqual(got, []string{"status --json"}) {
		t.Errorf("orca calls = %q", got)
	}
	if got := preflightCalls(b, "loupe"); !reflect.DeepEqual(got, []string{"--version --json", "list --json"}) {
		t.Errorf("loupe calls = %q", got)
	}
}

func TestPreflightWithAReviewCommandThatWritesNoLoupeRuns(t *testing.T) {
	want := "ok: gh authed as octo, gadfly 9.9.9, orca: running 1.4.2, loupe: not used\n" +
		"mode: no loupe (/code-review writes no loupe runs) — skips come from your GitHub reviews and review worktrees at the PR head\n"
	for name, c := range map[string]struct {
		vars map[string]string
		args []string
	}{
		"the flag":     {nil, []string{"--review-cmd", "/code-review"}},
		"the variable": {map[string]string{"REVIEW_BATCH_REVIEW_CMD": "/code-review"}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			// No loupe is on PATH here, and none is asked for.
			b := newBox(t)
			b.Stand.Add("gh", preflightLogin)
			b.Stand.Add("orca", preflightOrca)
			for name, value := range c.vars {
				b.Vars[name] = value
			}
			if status := b.run(append([]string{"preflight"}, c.args...)...); status != 0 {
				t.Fatalf("status %d: %s", status, b.Err.String())
			}
			if b.Out.String() != want || b.Err.Len() != 0 {
				t.Errorf("stdout %q, stderr %q\nwant   %q", b.Out.String(), b.Err.String(), want)
			}
		})
	}
}

func TestPreflightTakesTheLoupeCommandsFromTheirSetting(t *testing.T) {
	// The first word of the review command decides, and the variable replaces the list: the built-in review
	// command writes no loupe runs here, and /code-review does.
	b := newBox(t)
	b.Vars["REVIEW_BATCH_LOUPE_CMDS"] = "/code-review"
	b.Stand.Add("gh", preflightLogin)
	b.Stand.Add("orca", preflightOrca)
	b.Stand.Add("loupe", preflightLoupe...)

	if status := b.run("preflight", "--review-cmd", "/code-review 7"); status != 0 {
		t.Fatalf("status %d: %s", status, b.Err.String())
	}
	want := "ok: gh authed as octo, gadfly 9.9.9, orca: running 1.4.2, loupe: 0.31.0\nmode: loupe (/code-review 7)\n"
	if b.Out.String() != want {
		t.Errorf("stdout %q\nwant   %q", b.Out.String(), want)
	}

	b.reset()
	if status := b.run("preflight"); status != 0 {
		t.Fatalf("status %d: %s", status, b.Err.String())
	}
	if !strings.HasSuffix(b.Out.String(), ", loupe: not used\nmode: no loupe (/gadfly:gadfly-review-pr writes no loupe runs) — skips come from your GitHub reviews and review worktrees at the PR head\n") {
		t.Errorf("stdout %q", b.Out.String())
	}
}

func TestPreflightNamesAnOrcaThatGivesNoVersionUnknown(t *testing.T) {
	b := newBox(t)
	b.Stand.Add("gh", preflightLogin)
	b.Stand.Add("orca", standin.Answer{When: []string{"status"}, Stdout: orcaOK(`{"runtime":{"reachable":true}}`)})
	b.Stand.Add("loupe", preflightLoupe...)

	if status := b.run("preflight"); status != 0 {
		t.Fatalf("status %d: %s", status, b.Err.String())
	}
	if want := "ok: gh authed as octo, gadfly 9.9.9, orca: running unknown, loupe: 0.31.0\n"; !strings.HasPrefix(b.Out.String(), want) {
		t.Errorf("stdout %q, want it to start with %q", b.Out.String(), want)
	}
}

func TestPreflightStopsWithoutAnOrcaThatIsReachable(t *testing.T) {
	for name, answers := range map[string][]standin.Answer{
		// An exit status of 0 alone would call a runtime that is still starting ready.
		"a runtime that is starting": {{When: []string{"status"}, Stdout: orcaOK(`{"runtime":{"state":"starting","reachable":false,"appVersion":"1.4.2"}}`)}},
		"no runtime in the answer":   {{When: []string{"status"}, Stdout: orcaOK(`{"app":{"running":true}}`)}},
		"reachable is no true":       {{When: []string{"status"}, Stdout: orcaOK(`{"runtime":{"reachable":"yes","appVersion":"1.4.2"}}`)}},
		"a version with no text":     {{When: []string{"status"}, Stdout: orcaOK(`{"runtime":{"reachable":true,"appVersion":""}}`)}},
		"a refusal":                  {{When: []string{"status"}, Stdout: orcaRefusal("runtime_unavailable", "the runtime is not running"), Status: 1}},
		"an answer that is no JSON":  {{When: []string{"status"}, Stdout: "Orca is starting\n"}},
		"no orca on PATH":            nil,
	} {
		t.Run(name, func(t *testing.T) {
			b := newBox(t)
			b.Stand.Add("gh", preflightLogin)
			b.Stand.Add("loupe", preflightLoupe...)
			if answers != nil {
				b.Stand.Add("orca", answers...)
			}
			preflightStops(t, b, preflightNoOrca)
			// Orca is asked before loupe, and nothing past it is.
			if got := preflightCalls(b, "loupe"); len(got) != 0 {
				t.Errorf("loupe calls = %q, want none", got)
			}
		})
	}
}

func TestPreflightStopsWhenOrcaHangs(t *testing.T) {
	b := newBox(t)
	b.Vars["REVIEW_BATCH_ORCA_TIMEOUT_S"] = "0.2"
	b.Stand.Add("gh", preflightLogin)
	b.Stand.Add("orca", standin.Answer{Run: "/bin/sleep 5"})
	preflightStops(t, b, "orca status did not answer within 0.2s — check `orca status`, restart Orca if it is wedged, or raise REVIEW_BATCH_ORCA_TIMEOUT_S")
}

func TestPreflightStopsWhenGhIsNotLoggedIn(t *testing.T) {
	b := newBox(t)
	b.Stand.Add("gh", standin.Answer{When: []string{"api", "user"}, Stderr: "gh: To get started with GitHub CLI, please run:  gh auth login\n", Status: 4})
	b.Stand.Add("orca", preflightOrca)
	preflightStops(t, b, "gh api user --jq failed: gh: To get started with GitHub CLI, please run:  gh auth login")
	// gh is asked first, and nothing past it is.
	if got := preflightCalls(b, "orca"); len(got) != 0 {
		t.Errorf("orca calls = %q, want none", got)
	}
}

func TestPreflightStopsOnALoupeThatIsMissingOldOrBroken(t *testing.T) {
	install := "curl -fsSL https://secondshift-labs.github.io/loupe/install.sh | sh"
	for name, c := range map[string]struct {
		answers []standin.Answer
		want    string
	}{
		// Such a review command captures into loupe before it reads a line of the diff.
		"no loupe on PATH": {nil,
			"/gadfly:gadfly-review-pr needs loupe 0.26.0 or later on PATH — install it with `" + install + "`, or pass --review-cmd <cmd> naming a review command that writes no loupe runs"},
		"an old loupe": {[]standin.Answer{{When: []string{"--version"}, Stdout: `{"loupe":1,"loupeVersion":"0.25.3"}`}},
			"loupe 0.25.3 is older than 0.26.0 — reinstall it with `" + install + "` (if mise installed it, run `mise unuse -g github:eriksaulnier/loupe` first), then `which -a loupe` to check nothing older shadows it"},
		"a store that cannot be read": {[]standin.Answer{
			preflightLoupe[0],
			{When: []string{"list"}, Stdout: `{"loupe":1,"ok":false,"error":{"message":"the store is locked","fix":"close the other loupe"}}`, Status: 1},
		}, "loupe list refused: the store is locked — fix: close the other loupe"},
	} {
		t.Run(name, func(t *testing.T) {
			b := newBox(t)
			b.Stand.Add("gh", preflightLogin)
			b.Stand.Add("orca", preflightOrca)
			if c.answers != nil {
				b.Stand.Add("loupe", c.answers...)
			}
			preflightStops(t, b, c.want)
		})
	}
}
