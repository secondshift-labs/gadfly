// Package queue is the pull-request queue: which pull requests wait on the viewer's review, and which of the
// viewer's own need something. It is a port of the queue skill's script and its two modules. Everything that
// it prints is a fact read from GitHub and classified by fixed rules. It reads no diff and judges no change.
package queue

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/secondshift-labs/gadfly/internal/ghcli"
	"github.com/secondshift-labs/gadfly/internal/proc"
	"github.com/secondshift-labs/gadfly/internal/settings"
)

// Env is what the queue needs from the process. A test supplies its own.
type Env struct {
	Run      proc.Runner
	Settings settings.Env
	// Version is gadfly's version, which Preflight names.
	Version string
	// Now is the present time. Nil means time.Now.
	Now func() time.Time
	// Exclude holds search qualifiers for pull requests to leave out of this run, beside the ones that the
	// setting queue.exclude names. Each has the setting's form: name:value, with no dash before it.
	Exclude []string
}

func (e Env) gh() ghcli.Client { return ghcli.Client{Run: e.Run} }

func (e Env) now() time.Time {
	if e.Now != nil {
		return e.Now()
	}
	return time.Now()
}

// Failure is why a verb of the queue stopped. The command prints its text after `pr-queue: `, as the script
// did, and exits 1.
type Failure struct{ Msg string }

func (f *Failure) Error() string { return f.Msg }

// failure makes every error of a verb a *Failure, so that a caller has one kind to read. An error from gh
// keeps gh's own message.
func failure(err error) error {
	var f *Failure
	if err == nil || errors.As(err, &f) {
		return err
	}
	return &Failure{Msg: err.Error()}
}

// scope is what the searches cover: the organizations, where that list came from, and the qualifiers of the
// pull requests to leave out.
type scope struct {
	orgs    []string
	source  string
	exclude []string
}

// ready checks what every verb needs, in the script's order: gh on PATH, a login, and the organizations.
//
// The list of organizations is the boundary of the search, and not a filter for convenience. A search with
// no organization returns pull requests from anywhere, so no list is a refusal, and never a wider search.
// The list is never worked out from the login's memberships either: that would pull in organizations that a
// sweep at work has no business reading.
func (e Env) ready(ctx context.Context) (scope, error) {
	if _, err := e.Run.LookPath("gh"); err != nil {
		return scope{}, &Failure{Msg: "gh not found — install the GitHub CLI"}
	}
	if ok, err := e.gh().LoggedIn(ctx); err != nil || !ok {
		return scope{}, &Failure{Msg: "gh is not authenticated — run 'gh auth login' (needs the read:org and repo scopes)"}
	}
	s, err := settings.Load(e.Settings)
	if err != nil {
		return scope{}, failure(err)
	}
	orgs, _, err := s.List("orgs")
	if err != nil {
		return scope{}, failure(err)
	}
	if len(orgs) == 0 {
		return scope{}, &Failure{Msg: "no organizations are set — run `gadfly settings set orgs my-org my-other-org`, or export GITHUB_ORGS as a space-separated list of the org logins to search, such as GITHUB_ORGS='my-org my-other-org'"}
	}
	value, err := s.Resolve("orgs")
	if err != nil {
		return scope{}, failure(err)
	}
	source := "the settings file"
	switch {
	case value.Source == "variable":
		name, _ := s.Variable("orgs")
		source = "the " + name + " env var"
	case strings.HasPrefix(value.Source, "flavor "):
		source = "the " + value.Source
	}
	exclude, _, err := s.List("queue.exclude")
	if err != nil {
		return scope{}, failure(err)
	}
	for _, q := range e.Exclude {
		if err := settings.Qualifier(q); err != nil {
			return scope{}, &Failure{Msg: "a pull request cannot be left out by " + err.Error()}
		}
		if !slices.Contains(exclude, q) {
			exclude = append(slices.Clone(exclude), q)
		}
	}
	return scope{orgs: orgs, source: source, exclude: exclude}, nil
}

// build runs one of the three verbs that print the queue: reviews, mine or all.
func (e Env) build(ctx context.Context, only string) (*Queue, error) {
	sc, err := e.ready(ctx)
	if err != nil {
		return nil, err
	}
	// @me in a search is resolved by GitHub and never comes back in the answer, so the login is asked for.
	viewer, err := e.gh().Viewer(ctx)
	if err != nil {
		return nil, failure(err)
	}
	if viewer == "" {
		return nil, &Failure{Msg: "could not resolve your GitHub login from 'gh api graphql'"}
	}
	env := envelope{viewer: viewer, orgs: sc.orgs, only: only}
	if only == "reviews" || only == "all" {
		keys, err := e.reviewKeys(ctx, sc)
		if err != nil {
			return nil, failure(err)
		}
		if env.reviews, err = e.details(ctx, keys); err != nil {
			return nil, failure(err)
		}
	}
	if only == "mine" || only == "all" {
		keys, err := e.mineKeys(ctx, sc)
		if err != nil {
			return nil, failure(err)
		}
		if env.mine, err = e.details(ctx, keys); err != nil {
			return nil, failure(err)
		}
	}
	env.generatedAt = e.now().UTC().Format("2006-01-02T15:04:05Z")
	q, err := classify(env)
	return q, failure(err)
}

// Reviews returns the pull requests that wait on the viewer's review.
func Reviews(ctx context.Context, e Env) (*Queue, error) { return e.build(ctx, "reviews") }

// Mine returns the viewer's own open pull requests.
func Mine(ctx context.Context, e Env) (*Queue, error) { return e.build(ctx, "mine") }

// All returns both.
func All(ctx context.Context, e Env) (*Queue, error) { return e.build(ctx, "all") }

// Report returns the queue as the markdown block that the skill prints, with a newline at the end. which is
// reviews, mine or all. Any other word is refused before anything is asked of GitHub.
func Report(ctx context.Context, e Env, which string) (string, error) {
	if which != "reviews" && which != "mine" && which != "all" {
		return "", &Failure{Msg: "report takes reviews, mine or all — got '" + which + "'"}
	}
	q, err := e.build(ctx, which)
	if err != nil {
		return "", err
	}
	text, err := Render(q)
	if err != nil {
		return "", failure(err)
	}
	return text + "\n", nil
}

// Preflight checks what the queue needs and returns one line that says who is logged in, which gadfly this
// is, and which organizations the queue searches, with where that list came from. A queue that looks wrong
// can then be traced to its list in one line.
func Preflight(ctx context.Context, e Env) (string, error) {
	sc, err := e.ready(ctx)
	if err != nil {
		return "", err
	}
	viewer, err := e.gh().Viewer(ctx)
	if err != nil {
		return "", failure(err)
	}
	return "ok: gh authed as " + viewer + ", gadfly " + e.Version + ", orgs: " + strings.Join(sc.orgs, " ") + " (from " + sc.source + ")\n", nil
}
