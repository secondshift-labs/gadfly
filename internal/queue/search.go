package queue

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/secondshift-labs/gadfly/internal/ghcli"
)

// The searches and the detail calls of the queue script, with the arguments that the script sent.

// Two filters, and not one. Nobody is asked to review a draft, but the viewer's own old, red draft is what
// needs a nudge, and one filter without drafts would hide it.
const (
	reviewFilter = "is:pr state:open archived:false draft:false"
	mineFilter   = "is:pr state:open archived:false"
)

// excluded writes each qualifier of what the queue leaves out with a dash before it. The list comes from the
// setting queue.exclude, whose built-in value is the one author that the script left out, so the searches
// are the script's on a machine that sets nothing. A qualifier is always negated here, so the list can only
// narrow a search and never widen it past the organizations.
func excluded(qualifiers []string) string {
	var b strings.Builder
	for _, q := range qualifiers {
		b.WriteString(" -" + q)
	}
	return b.String()
}

// fragment is what a detail call asks of each pull request.
const fragment = `fragment D on PullRequest {
  number title url createdAt updatedAt additions deletions changedFiles
  reviewDecision mergeable isDraft
  repository { nameWithOwner }
  author { login }
  commits(last: 100) { nodes { commit {
    oid committedDate messageHeadline
    parents { totalCount }
    authors(first: 1) { nodes { user { login } name } }
    statusCheckRollup { state }
  } } }
  reviews(last: 100) { nodes { author { login } state submittedAt } }
  reviewRequests(first: 20) { nodes { requestedReviewer {
    __typename ... on User { login } ... on Team { slug } } } }
  reviewThreads(last: 100) { nodes { isResolved } }
  timelineItems(last: 100, itemTypes: [REVIEW_REQUESTED_EVENT]) {
    nodes { ... on ReviewRequestedEvent { createdAt requestedReviewer {
      __typename ... on User { login } ... on Team { slug } } } }
  }
}`

// detailFilter is the filter that gh applies to a detail call's answer: the pull requests, without the ones
// that GitHub did not give.
const detailFilter = "[.data[] | .pullRequest | select(. != null)]"

// perCall is how many pull requests one detail call asks for. The calls MUST stay batched: one call for
// each pull request took more than two minutes on a queue of 23.
const perCall = 25

// searchLimit is how many results a search reads. There is no second page, so a search with more is refused
// and not reported as a whole queue.
const searchLimit = 100

func orgQualifiers(orgs []string) string {
	var b strings.Builder
	for _, org := range orgs {
		b.WriteString(" org:" + org)
	}
	return b.String()
}

func (e Env) search(ctx context.Context, query string) ([]string, error) {
	found, err := e.gh().Search(ctx, query)
	if err != nil {
		return nil, err
	}
	if found.Count > searchLimit {
		return nil, &Failure{Msg: fmt.Sprintf("search returned %d results and the queue reads only the first %d — narrow the orgs setting, or $GITHUB_ORGS, before trusting the queue", found.Count, searchLimit)}
	}
	return found.Keys, nil
}

// unique sorts the keys and drops the repeats, as the script's `sort -u` did. The order is by bytes, on
// every machine. The script's order came from the machine's locale.
func unique(keys []string) []string {
	slices.Sort(keys)
	return slices.Compact(keys)
}

// reviewKeys finds the pull requests that wait on the viewer's review. A parenthesized OR in a search
// silently finds nothing: `(review-requested:@me OR reviewed-by:@me)` gave no result where the two halves
// gave 12 and 11. So the two halves run one after the other, and their results are joined.
func (e Env) reviewKeys(ctx context.Context, sc scope) ([]string, error) {
	requested, err := e.search(ctx, reviewQuery(sc)+reviewHalves[0])
	if err != nil {
		return nil, err
	}
	reviewed, err := e.search(ctx, reviewQuery(sc)+reviewHalves[1])
	if err != nil {
		return nil, err
	}
	return unique(append(requested, reviewed...)), nil
}

// reviewQuery is what the two searches of the reviews share, and reviewHalves is what each one adds.
func reviewQuery(sc scope) string {
	return reviewFilter + excluded(sc.exclude) + orgQualifiers(sc.orgs) + " -author:@me"
}

var reviewHalves = [2]string{" review-requested:@me", " reviewed-by:@me"}

// ChangedSince reports whether any pull request in the scope of the reviews was updated at or after a time.
// It runs the two searches of the reviews with `updated:>=<the time>` added, and reads the count of each and
// no result. It is the first question of the sweep's check when the setting sweep.checkChangedOnly is on:
// two small calls, where the queue itself takes many seconds.
//
// The answer covers the pull requests that the searches reach, and no more. A pull request whose only
// change is one that GitHub does not count as an update is not seen.
func ChangedSince(ctx context.Context, e Env, since time.Time) (bool, error) {
	sc, err := e.ready(ctx)
	if err != nil {
		return false, err
	}
	updated := " updated:>=" + since.UTC().Format("2006-01-02T15:04:05Z")
	for _, half := range reviewHalves {
		n, err := e.gh().SearchCount(ctx, reviewQuery(sc)+half+updated)
		if err != nil {
			return false, failure(err)
		}
		if n > 0 {
			return true, nil
		}
	}
	return false, nil
}

func (e Env) mineKeys(ctx context.Context, sc scope) ([]string, error) {
	keys, err := e.search(ctx, mineFilter+excluded(sc.exclude)+orgQualifiers(sc.orgs)+" author:@me")
	if err != nil {
		return nil, err
	}
	return unique(keys), nil
}

// document writes one detail call's query: an alias for each pull request, p0 and up.
func document(keys []string) string {
	var b strings.Builder
	b.WriteString("query {")
	for i, key := range keys {
		// The repository is what stands before the last #, the owner what stands before its first slash, and
		// the name what stands after its last.
		repo, number := key, key
		if at := strings.LastIndex(key, "#"); at >= 0 {
			repo, number = key[:at], key[at+1:]
		}
		owner, name := repo, repo
		if at := strings.Index(repo, "/"); at >= 0 {
			owner = repo[:at]
		}
		if at := strings.LastIndex(repo, "/"); at >= 0 {
			name = repo[at+1:]
		}
		fmt.Fprintf(&b, "\n  p%d: repository(owner: \"%s\", name: \"%s\") { pullRequest(number: %s) { ...D } }", i, owner, name, number)
	}
	b.WriteString("\n}\n")
	b.WriteString(fragment)
	return b.String()
}

// details asks for each pull request's details, perCall to a call, and returns them in the order that gh
// gave them. Inside one call that is gh's own order of the aliases, which is by their text: p0, p1, p10.
func (e Env) details(ctx context.Context, keys []string) ([]*pullRequest, error) {
	var all []*pullRequest
	for chunk := range slices.Chunk(keys, perCall) {
		out, err := e.gh().GraphQL(ctx, []ghcli.Field{{Name: "query", Value: document(chunk)}}, detailFilter)
		if err != nil {
			return nil, err
		}
		var prs []*pullRequest
		if err := json.Unmarshal(out, &prs); err != nil {
			return nil, fmt.Errorf("gh api graphql printed no list of pull requests: %w", err)
		}
		all = append(all, prs...)
	}
	return all, nil
}
