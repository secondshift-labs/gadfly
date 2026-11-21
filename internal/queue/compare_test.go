package queue

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/secondshift-labs/gadfly/internal/proc"
	"github.com/secondshift-labs/gadfly/internal/settings"
)

// The recorded comparison. testdata holds what the queue script printed for the answers of a stand-in gh, at
// a fixed time, and these tests require the same bytes from the Go code against the same stand-in.
// testdata/README.md says how the files were recorded.

// recordedEnv is the machine of the recording: the stand-in gh as the whole of PATH, the two organizations
// from the variable, and the recording's time.
func recordedEnv(t *testing.T) Env {
	t.Helper()
	bin, err := filepath.Abs(filepath.Join("testdata", "bin"))
	if err != nil {
		t.Fatal(err)
	}
	fixtures, err := filepath.Abs(filepath.Join("testdata", "gh"))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	t.Setenv("PR_QUEUE_FIXTURES", fixtures)
	t.Setenv("PR_QUEUE_CALLS", "")
	vars := map[string]string{"GITHUB_ORGS": "acme acme-internal"}
	return Env{
		Run:      proc.OS{},
		Settings: settings.Env{Home: t.TempDir(), Lookup: func(name string) (string, bool) { v, ok := vars[name]; return v, ok }},
		Version:  "3.4.0",
		Now:      func() time.Time { return time.Date(2026, 8, 28, 12, 0, 0, 0, time.UTC) },
	}
}

func golden(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// same fails with the first line where two texts differ, because a whole queue is too long to read.
func same(t *testing.T, name, got, want string) {
	t.Helper()
	if got == want {
		return
	}
	line, start := 1, 0
	for i := 0; i < len(got) && i < len(want); i++ {
		if got[i] != want[i] {
			break
		}
		if got[i] == '\n' {
			line, start = line+1, i+1
		}
	}
	end := func(s string) string {
		if start > len(s) {
			return ""
		}
		rest := s[start:]
		for i, c := range rest {
			if c == '\n' {
				return rest[:i]
			}
		}
		return rest
	}
	t.Errorf("%s differs from the script's output at line %d:\n  go:     %q\n  script: %q", name, line, end(got), end(want))
}

func TestTheQueuePrintsTheScriptsBytes(t *testing.T) {
	ctx := context.Background()
	for name, verb := range map[string]func(context.Context, Env) (*Queue, error){
		"reviews.golden.json": Reviews,
		"mine.golden.json":    Mine,
		"all.golden.json":     All,
	} {
		t.Run(name, func(t *testing.T) {
			q, err := verb(ctx, recordedEnv(t))
			if err != nil {
				t.Fatal(err)
			}
			same(t, name, string(q.JSON()), golden(t, name))
		})
	}
}

func TestTheReportPrintsTheScriptsBytes(t *testing.T) {
	for name, which := range map[string]string{
		"report.golden":         "all",
		"report_reviews.golden": "reviews",
		"report_mine.golden":    "mine",
	} {
		t.Run(name, func(t *testing.T) {
			got, err := Report(context.Background(), recordedEnv(t), which)
			if err != nil {
				t.Fatal(err)
			}
			same(t, name, got, golden(t, name))
		})
	}
}

func TestTheQueueMakesTheScriptsCalls(t *testing.T) {
	// The stand-in gh writes down each call. A whole run makes the calls that the script made, with the same
	// arguments, in the same order: the login, the viewer, two searches and their details in two calls, and
	// one search and its details.
	e := recordedEnv(t)
	calls := filepath.Join(t.TempDir(), "calls")
	t.Setenv("PR_QUEUE_CALLS", calls)
	if _, err := All(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(calls)
	if err != nil {
		t.Fatal(err)
	}
	same(t, "the calls", string(got), golden(t, "calls.golden"))
}
