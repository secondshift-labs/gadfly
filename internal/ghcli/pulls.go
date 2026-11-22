package ghcli

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/secondshift-labs/gadfly/internal/proc"
)

// The calls that the batch commands make: who the viewer is, a repository's open pull requests and default
// branch, and one pull request's facts, files, reviews and state. Each is a read. The batch scripts made these
// calls, and each function here sends the arguments that the script sent.

// batchLimit is the longest that one of these calls may take. A list of a thousand pull requests, and a file
// list that gh pages through, take longer than the half minute that a call gets by default.
const batchLimit = 5 * time.Minute

// CallError is one of these calls that gave no answer. Its text is the line that the batch scripts printed for
// it, in which the call's first three arguments name it.
type CallError struct {
	// Call holds the first three arguments, such as "pr list --repo".
	Call string
	// Detail is what gh printed on stderr, or how it ended.
	Detail string
	// Unparseable reports that gh did answer, with text that is not JSON.
	Unparseable bool
}

func (e *CallError) Error() string {
	if e.Unparseable {
		return "gh " + e.Call + " returned unparseable JSON: " + e.Detail
	}
	return "gh " + e.Call + " failed: " + e.Detail
}

// text runs gh in a folder and returns what it printed, without the space around it.
func (c Client) text(ctx context.Context, dir string, args ...string) (string, error) {
	call := strings.Join(args[:min(len(args), 3)], " ")
	res, err := c.Run.Capture(ctx, proc.Cmd{Name: "gh", Args: args, Dir: dir, Limit: batchLimit})
	if err != nil {
		return "", &CallError{Call: call, Detail: err.Error()}
	}
	if res.Status != 0 {
		detail := strings.TrimSpace(string(res.Stderr))
		if detail == "" {
			detail = "gh exited with status " + strconv.Itoa(res.Status)
		}
		return "", &CallError{Call: call, Detail: detail}
	}
	return strings.TrimSpace(string(res.Stdout)), nil
}

// decode runs gh and reads its answer as JSON into the caller's value. An answer with no text leaves the value
// as it is, which is how the script read it.
func (c Client) decode(ctx context.Context, into any, args ...string) error {
	out, err := c.text(ctx, "", args...)
	if err != nil || out == "" {
		return err
	}
	if err := json.Unmarshal([]byte(out), into); err != nil {
		return &CallError{Call: strings.Join(args[:min(len(args), 3)], " "), Detail: err.Error(), Unparseable: true}
	}
	return nil
}

// lines splits what gh printed into its lines that hold text.
func lines(out string) []string {
	var kept []string
	for _, line := range strings.Split(out, "\n") {
		if line != "" {
			kept = append(kept, line)
		}
	}
	return kept
}

// User returns the login that gh is logged in as, from `gh api user`.
func (c Client) User(ctx context.Context) (string, error) {
	return c.text(ctx, "", "api", "user", "--jq", ".login")
}

// RepoSlug returns owner/name for the repository of a folder, or nothing when gh cannot tell: the folder is no
// clone, or its remote is not one that gh knows.
func (c Client) RepoSlug(ctx context.Context, dir string) string {
	slug, err := c.text(ctx, dir, "repo", "view", "--json", "nameWithOwner", "--jq", ".nameWithOwner")
	if err != nil {
		return ""
	}
	return slug
}

// OpenPulls reads a repository's open pull requests, at most limit of them, into the caller's list. gh cuts
// the list at the limit without a word, so a caller that gets limit entries cannot tell that it has them all.
func (c Client) OpenPulls(ctx context.Context, repo string, limit int, into any) error {
	return c.decode(ctx, into, "pr", "list", "--repo", repo, "--state", "open", "--limit", strconv.Itoa(limit),
		"--json", "number,headRefName,baseRefName,title,author,isDraft,isCrossRepository")
}

// DefaultBranch returns the name of a repository's default branch.
func (c Client) DefaultBranch(ctx context.Context, repo string) (string, error) {
	return c.text(ctx, "", "repo", "view", repo, "--json", "defaultBranchRef", "--jq", ".defaultBranchRef.name")
}

// PullView reads the facts of one pull request that a plan needs into the caller's value.
func (c Client) PullView(ctx context.Context, repo string, number int, into any) error {
	return c.decode(ctx, into, "pr", "view", strconv.Itoa(number), "--repo", repo,
		"--json", "number,title,author,headRefName,baseRefName,headRefOid,additions,deletions,changedFiles,isDraft,url")
}

// Pull reads one pull request from the REST API into the caller's value. `gh pr view` has no author
// association, which the trust check reads.
func (c Client) Pull(ctx context.Context, repo string, number int, into any) error {
	return c.decode(ctx, into, "api", "repos/"+repo+"/pulls/"+strconv.Itoa(number))
}

// PullFiles returns the paths of the files that a pull request changes.
func (c Client) PullFiles(ctx context.Context, repo string, number int) ([]string, error) {
	out, err := c.text(ctx, "", "api", "repos/"+repo+"/pulls/"+strconv.Itoa(number)+"/files", "--paginate", "--jq", ".[].filename")
	return lines(out), err
}

// PullReviews returns a pull request's reviews, each as one line of JSON with the keys id, login, commit, state
// and submittedAt. gh prints each page as its own list, so the filter prints one object to a line.
func (c Client) PullReviews(ctx context.Context, repo string, number int) ([]string, error) {
	out, err := c.text(ctx, "", "api", "repos/"+repo+"/pulls/"+strconv.Itoa(number)+"/reviews", "--paginate",
		"--jq", ".[] | {id, login: .user.login, commit: .commit_id, state, submittedAt: .submitted_at}")
	return lines(out), err
}

// PullState returns a pull request's state: OPEN, MERGED or CLOSED.
func (c Client) PullState(ctx context.Context, repo string, number int) (string, error) {
	return c.text(ctx, "", "pr", "view", strconv.Itoa(number), "--repo", repo, "--json", "state", "--jq", ".state")
}
