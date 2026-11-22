package ghcli

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/secondshift-labs/gadfly/internal/proc"
	"github.com/secondshift-labs/gadfly/internal/testutil/standin"
)

func TestTheBatchCallsSendTheScriptsArguments(t *testing.T) {
	d := standin.New(t)
	d.Add("gh",
		standin.Answer{When: []string{"api", "user"}, Stdout: "octo\n"},
		standin.Answer{When: []string{"repo", "view", "--json", "nameWithOwner"}, Stdout: "acme/widget\n"},
		standin.Answer{When: []string{"pr", "list"}, Stdout: `[{"number":7,"headRefName":"feat/x"}]`},
		standin.Answer{When: []string{"repo", "view", "acme/widget"}, Stdout: "main\n"},
		standin.Answer{When: []string{"pr", "view", "7", "--repo", "acme/widget", "--json", "state"}, Stdout: "MERGED\n"},
		standin.Answer{When: []string{"pr", "view"}, Stdout: `{"number":7,"title":"Add x"}`},
		standin.Answer{When: []string{"api", "repos/acme/widget/pulls/7/files"}, Stdout: "a.go\n\nb/c.go\n"},
		standin.Answer{When: []string{"api", "repos/acme/widget/pulls/7/reviews"}, Stdout: `{"id":1,"login":"octo"}` + "\n" + `{"id":2,"login":"pat"}` + "\n"},
		standin.Answer{When: []string{"api", "repos/acme/widget/pulls/7"}, Stdout: `{"author_association":"MEMBER"}`},
	)
	c := Client{Run: proc.OS{}}
	ctx := context.Background()

	if got, err := c.User(ctx); got != "octo" || err != nil {
		t.Errorf("User = %q, %v", got, err)
	}
	if got := c.RepoSlug(ctx, t.TempDir()); got != "acme/widget" {
		t.Errorf("RepoSlug = %q", got)
	}
	var open []struct {
		Number      int    `json:"number"`
		HeadRefName string `json:"headRefName"`
	}
	if err := c.OpenPulls(ctx, "acme/widget", 1000, &open); err != nil || len(open) != 1 || open[0].Number != 7 || open[0].HeadRefName != "feat/x" {
		t.Errorf("OpenPulls = %+v, %v", open, err)
	}
	if got, err := c.DefaultBranch(ctx, "acme/widget"); got != "main" || err != nil {
		t.Errorf("DefaultBranch = %q, %v", got, err)
	}
	var view struct {
		Title string `json:"title"`
	}
	if err := c.PullView(ctx, "acme/widget", 7, &view); err != nil || view.Title != "Add x" {
		t.Errorf("PullView = %+v, %v", view, err)
	}
	var pull struct {
		AuthorAssociation string `json:"author_association"`
	}
	if err := c.Pull(ctx, "acme/widget", 7, &pull); err != nil || pull.AuthorAssociation != "MEMBER" {
		t.Errorf("Pull = %+v, %v", pull, err)
	}
	if got, err := c.PullFiles(ctx, "acme/widget", 7); err != nil || !reflect.DeepEqual(got, []string{"a.go", "b/c.go"}) {
		t.Errorf("PullFiles = %q, %v", got, err)
	}
	if got, err := c.PullReviews(ctx, "acme/widget", 7); err != nil || !reflect.DeepEqual(got, []string{`{"id":1,"login":"octo"}`, `{"id":2,"login":"pat"}`}) {
		t.Errorf("PullReviews = %q, %v", got, err)
	}
	if got, err := c.PullState(ctx, "acme/widget", 7); got != "MERGED" || err != nil {
		t.Errorf("PullState = %q, %v", got, err)
	}

	want := [][]string{
		{"api", "user", "--jq", ".login"},
		{"repo", "view", "--json", "nameWithOwner", "--jq", ".nameWithOwner"},
		{"pr", "list", "--repo", "acme/widget", "--state", "open", "--limit", "1000", "--json", "number,headRefName,baseRefName,title,author,isDraft,isCrossRepository"},
		{"repo", "view", "acme/widget", "--json", "defaultBranchRef", "--jq", ".defaultBranchRef.name"},
		{"pr", "view", "7", "--repo", "acme/widget", "--json", "number,title,author,headRefName,baseRefName,headRefOid,additions,deletions,changedFiles,isDraft,url"},
		{"api", "repos/acme/widget/pulls/7"},
		{"api", "repos/acme/widget/pulls/7/files", "--paginate", "--jq", ".[].filename"},
		{"api", "repos/acme/widget/pulls/7/reviews", "--paginate", "--jq", ".[] | {id, login: .user.login, commit: .commit_id, state, submittedAt: .submitted_at}"},
		{"pr", "view", "7", "--repo", "acme/widget", "--json", "state", "--jq", ".state"},
	}
	if calls := d.Calls("gh"); !reflect.DeepEqual(calls, want) {
		t.Errorf("calls:\n%q\nwant:\n%q", calls, want)
	}
}

func TestABatchCallThatFailsNamesItsFirstThreeArguments(t *testing.T) {
	d := standin.New(t)
	d.Add("gh",
		standin.Answer{When: []string{"pr", "list"}, Stderr: "HTTP 502: Bad Gateway\n", Status: 1},
		standin.Answer{When: []string{"repo", "view", "acme/widget"}, Status: 4},
		standin.Answer{When: []string{"pr", "view"}, Stdout: "not json"},
		standin.Answer{When: []string{"api", "repos/acme/widget/pulls/7"}, Stdout: ""},
		standin.Answer{When: []string{"repo", "view"}, Stderr: "no git remotes found\n", Status: 1},
	)
	c := Client{Run: proc.OS{}}
	ctx := context.Background()

	var into []int
	err := c.OpenPulls(ctx, "acme/widget", 1000, &into)
	var failed *CallError
	if !errors.As(err, &failed) || err.Error() != "gh pr list --repo failed: HTTP 502: Bad Gateway" {
		t.Errorf("OpenPulls: %v", err)
	}
	// A call that printed nothing on stderr says how it ended.
	if _, err := c.DefaultBranch(ctx, "acme/widget"); err == nil || err.Error() != "gh repo view acme/widget failed: gh exited with status 4" {
		t.Errorf("DefaultBranch: %v", err)
	}
	var view struct{}
	err = c.PullView(ctx, "acme/widget", 7, &view)
	if !errors.As(err, &failed) || !failed.Unparseable || failed.Call != "pr view 7" {
		t.Errorf("PullView: %v", err)
	}
	// An answer with no text is no error, and leaves the caller's value as it was.
	pull := struct{ Kept string }{Kept: "as it was"}
	if err := c.Pull(ctx, "acme/widget", 7, &pull); err != nil || pull.Kept != "as it was" {
		t.Errorf("Pull = %+v, %v", pull, err)
	}
	// A folder that is no clone has no slug, and that is an answer.
	if got := c.RepoSlug(ctx, t.TempDir()); got != "" {
		t.Errorf("RepoSlug = %q", got)
	}
}

func TestABatchCallWithNoGhSaysSo(t *testing.T) {
	standin.Only(t)
	_, err := Client{Run: proc.OS{}}.User(context.Background())
	var failed *CallError
	if !errors.As(err, &failed) || failed.Call != "api user --jq" || failed.Detail == "" {
		t.Errorf("User: %v", err)
	}
}
