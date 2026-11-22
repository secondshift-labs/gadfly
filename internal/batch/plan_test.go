package batch

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/secondshift-labs/gadfly/internal/jscompat"
	"github.com/secondshift-labs/gadfly/internal/settings"
	"github.com/secondshift-labs/gadfly/internal/testutil/standin"
)

// The script has no test of `plan`. The recorded comparison in compare_plan_test.go holds what a whole plan
// writes. The cases here hold each line that the script stopped with, where a stand-in can reach it, and what
// the flags and the settings change. The first group runs on the machine of the recording, whose stand-ins
// answer for a dozen pull requests. The second gives the stand-ins of each case only the answers that it
// needs, because a plan that stops asks little.

// planRead reads a plan file that a verb wrote.
func planRead(t *testing.T, path string) *planDoc {
	t.Helper()
	doc, err := readPlan([]byte(readFile(t, path)))
	if err != nil {
		t.Fatalf("the plan at %s cannot be read: %v", path, err)
	}
	return doc
}

// planRefs returns the refs of a list of entries, in their order.
func planRefs(entries []planEntry) []string {
	refs := []string{}
	for _, entry := range entries {
		refs = append(refs, entry.Ref)
	}
	return refs
}

// planEntryAt returns the entry of a pull request from a list of a plan. A plan that lacks it stops the test.
func planEntryAt(t *testing.T, entries []planEntry, ref string) planEntry {
	t.Helper()
	for _, entry := range entries {
		if entry.Ref == ref {
			return entry
		}
	}
	t.Fatalf("the plan has no entry %s among %q", ref, planRefs(entries))
	return planEntry{}
}

// planCallsTo counts the calls to one program in the text that the recording's stand-ins write.
func planCallsTo(calls, program string) int {
	n := 0
	for _, line := range strings.Split(calls, "\n") {
		if line == program {
			n++
		}
	}
	return n
}

// planFailure runs a plan that has to stop, and returns its line: what it printed on stderr after
// `review-batch: `. It requires status 1, nothing on stdout, and no file in the folder of the plans.
func planFailure(t *testing.T, b *box, args ...string) string {
	t.Helper()
	b.reset()
	status := b.run(append([]string{"plan"}, args...)...)
	line, isLine := strings.CutPrefix(b.Err.String(), "review-batch: ")
	line, ends := strings.CutSuffix(line, "\n")
	if status != 1 || b.Out.Len() != 0 || !isLine || !ends || strings.Contains(line, "\n") {
		t.Fatalf("status %d, stdout %q, stderr %q, want status 1 and one line on stderr", status, b.Out.String(), b.Err.String())
	}
	if entries, err := os.ReadDir(b.Env.PlanDir); err != nil || len(entries) != 0 {
		t.Errorf("the folder of the plans holds %v (%v), want nothing", entries, err)
	}
	return line
}

func TestPlanSkipsInTheScriptsOrderAndForceLiftsOnlyFinishedWork(t *testing.T) {
	path := "/ws/review-wid-7"
	live := &liveTab{PaneID: "tab1:leaf1", AgentStatus: "working"}
	draft, published := &runRef{Ref: "acme/widget#7@2"}, &runRef{Ref: "acme/widget#7@1"}
	onGitHub := &reviewAtHead{ID: 2345678902, State: "APPROVED"}
	const (
		liveLine      = "live agent tab1:leaf1 (working) in /ws/review-wid-7"
		draftLine     = "draft ready for review — run loupe review acme/widget#7@2"
		publishedLine = "already reviewed at this head — loupe run acme/widget#7@1"
		gitHubLine    = "already reviewed at this head on GitHub — review 2345678902 (APPROVED)"
		atHeadLine    = "already launched in worktree review-wid-7 at this head — check its terminal, --force relaunches"
	)
	for name, c := range map[string]struct {
		entry         planEntry
		plain, forced string
	}{
		// Live work outranks finished work, and --force reaches only the finished ones.
		"everything at once":     {planEntry{LiveTab: live, OpenRun: draft, PublishedRun: published, GithubReview: onGitHub, WorktreeAtHead: true}, liveLine, liveLine},
		"a draft and the rest":   {planEntry{OpenRun: draft, PublishedRun: published, GithubReview: onGitHub, WorktreeAtHead: true}, draftLine, draftLine},
		"a published round":      {planEntry{PublishedRun: published, GithubReview: onGitHub, WorktreeAtHead: true}, publishedLine, ""},
		"a review on GitHub":     {planEntry{GithubReview: onGitHub, WorktreeAtHead: true}, gitHubLine, ""},
		"a worktree at the head": {planEntry{WorktreeAtHead: true}, atHeadLine, ""},
		// A round that is owed an answer is no skip: the review takes it up again.
		"nothing but an answer round": {planEntry{AnswerRun: draft}, "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			c.entry.Worktree, c.entry.WorktreeName = &path, "review-wid-7"
			if got := planSkipReason(c.entry, false); got != c.plain {
				t.Errorf("the reason is %q, want %q", got, c.plain)
			}
			if got := planSkipReason(c.entry, true); got != c.forced {
				t.Errorf("with --force the reason is %q, want %q", got, c.forced)
			}
		})
	}
}

func TestPlanWithForceLaunchesWhatWasAlreadyReviewedAndKeepsTheRecord(t *testing.T) {
	p := planRecorded(t)
	widget := filepath.Join(p.root, "clones", "widget")

	// With loupe, --force lifts one skip: the round that is published at the head.
	planPath, _, _ := p.plan(widget, "106", "107", "108", "--force")
	doc := planRead(t, planPath)
	if got := planRefs(doc.Launch); !reflect.DeepEqual(got, []string{"acme/widget#108"}) {
		t.Errorf("the launch list is %q, want pull request 108 alone", got)
	}
	if got := planRefs(doc.Skipped); !reflect.DeepEqual(got, []string{"acme/widget#106", "acme/widget#107"}) {
		t.Errorf("the skipped list is %q, want the live agent and the draft", got)
	}
	// The field stays set, which is the record of what was overridden, and the plan says why it is there.
	if entry := planEntryAt(t, doc.Launch, "acme/widget#108"); entry.PublishedRun == nil || entry.PublishedRun.Ref != "acme/widget#108@2" {
		t.Errorf("the published run of the launched entry is %+v", entry.PublishedRun)
	}
	if force := member(doc.whole, "force"); force != true {
		t.Errorf("force = %v, want true", force)
	}

	// Without loupe it lifts the two that only such a plan has: the review on GitHub, and the worktree
	// that is at the head already.
	planPath, _, _ = p.plan(widget, "106", "107", "108", "--force", "--review-cmd", "/code-review")
	doc = planRead(t, planPath)
	if got := planRefs(doc.Launch); !reflect.DeepEqual(got, []string{"acme/widget#107", "acme/widget#108"}) {
		t.Errorf("the launch list is %q, want pull requests 107 and 108", got)
	}
	if got := planRefs(doc.Skipped); !reflect.DeepEqual(got, []string{"acme/widget#106"}) {
		t.Errorf("the skipped list is %q, want the live agent alone", got)
	}
	if review := planEntryAt(t, doc.Launch, "acme/widget#107").GithubReview; review == nil || *review != (reviewAtHead{ID: 2345678902, State: "CHANGES_REQUESTED"}) {
		t.Errorf("the review of the launched entry is %+v", review)
	}
	if !planEntryAt(t, doc.Launch, "acme/widget#108").WorktreeAtHead {
		t.Error("the launched entry of 108 does not say that its worktree is at the head")
	}
}

func TestPlanTakesTheReviewCommandAndTheLoupeCommandsFromTheirSettings(t *testing.T) {
	p := planRecorded(t)
	widget := filepath.Join(p.root, "clones", "widget")

	// The variable that the script read feeds the setting. Its command writes no loupe runs, so loupe is
	// not asked at all, and each entry carries the two records that such a plan reads in loupe's place.
	p.Vars["REVIEW_BATCH_REVIEW_CMD"] = "/code-review"
	planPath, plan, calls := p.plan(widget, "104")
	doc := planRead(t, planPath)
	if doc.ReviewCmd != "/code-review" || doc.Loupe != nil {
		t.Errorf("review_cmd %q, loupe %v, want /code-review and null", doc.ReviewCmd, doc.Loupe)
	}
	if n := planCallsTo(calls, "loupe"); n != 0 {
		t.Errorf("loupe was called %d times, want none", n)
	}
	if !strings.Contains(plan, "\"githubReview\": null,\n      \"worktreeAtHead\": false,\n      \"tickets\"") {
		t.Error("the entry lacks the two records of a plan with no loupe, after answerRun and before tickets")
	}

	// The list of the commands that write loupe runs is a setting too. With the command in it, and its
	// argument after it, the plan is one of loupe.
	p.Vars["REVIEW_BATCH_LOUPE_CMDS"] = "/gadfly-review-pr, /code-review"
	planPath, plan, calls = p.plan(widget, "104", "--review-cmd", "/code-review 104")
	doc = planRead(t, planPath)
	if doc.ReviewCmd != "/code-review 104" || !is(doc.Loupe, "0.31.0") {
		t.Errorf("review_cmd %q, loupe %v, want the command and loupe's version", doc.ReviewCmd, doc.Loupe)
	}
	if n := planCallsTo(calls, "loupe"); n != 3 {
		t.Errorf("loupe was called %d times, want its version, its list and one round", n)
	}
	if strings.Contains(plan, "githubReview") || strings.Contains(plan, "worktreeAtHead") {
		t.Error("an entry of a plan with loupe carries a record of a plan with no loupe")
	}
}

func TestPlanTakesTheTicketProjectsFromTheirSetting(t *testing.T) {
	p := planRecorded(t)
	widget := filepath.Join(p.root, "clones", "widget")
	projects := func(planPath string) any { return member(planRead(t, planPath).whole, "ticket_projects") }

	// The variable of the recording, with the keys that the branches of the batch's one repository teach.
	planPath, _, _ := p.plan(widget, "104")
	if got := projects(planPath); !reflect.DeepEqual(got, []any{"ABC", "DEF", "GHI", "JKL"}) {
		t.Errorf("ticket_projects = %v", got)
	}
	// The settings file gives the list where the variable is not set, and a key is made upper-case.
	delete(p.Vars, "REVIEW_BATCH_TICKET_PROJECTS")
	writeFile(t, settings.FilePath(p.Env.Settings), `{"batch": {"ticketProjects": ["zzz"]}}`)
	planPath, _, _ = p.plan(widget, "104")
	if got := projects(planPath); !reflect.DeepEqual(got, []any{"ABC", "DEF", "ZZZ"}) {
		t.Errorf("ticket_projects = %v, want the file's key after the branches' two", got)
	}
}

func TestPlanReadsAReferenceAgainstTheWorkingFolderOfItsEnv(t *testing.T) {
	// The stand-in gh knows the repository of one folder only: the clone of acme/widget. The test's own
	// working folder is this package's, which is in another repository.
	p := planRecorded(t)

	// Four spellings of one pull request are one entry, and one agent.
	planPath, _, calls := p.plan(filepath.Join(p.root, "clones", "widget"),
		"103", "#103", "widget#103", "https://github.com/acme/widget/pull/103")
	doc := planRead(t, planPath)
	if got := planRefs(doc.Launch); !reflect.DeepEqual(got, []string{"acme/widget#103"}) || len(doc.Skipped) != 0 {
		t.Errorf("the launch list is %q and %d are skipped, want pull request 103 alone", got, len(doc.Skipped))
	}
	want := filepath.Join(p.Env.PlanDir, "review-batch-plan-"+batchId([]string{"acme/widget#103"})+".json")
	if planPath != want || doc.PlanPath != want || doc.BatchID != batchId([]string{"acme/widget#103"}) {
		t.Errorf("the plan is at %s and names %s, want %s", planPath, doc.PlanPath, want)
	}
	// A plan launches nothing: it asks Orca for its repositories, twice, and for its worktrees.
	if n := planCallsTo(calls, "orca"); n != 3 || strings.Contains(calls, "terminal") || strings.Contains(calls, "create") {
		t.Errorf("orca was called %d times:\n%s", n, calls)
	}

	// From a folder that is no clone, a bare number has no repository, and no plan is written.
	if err := os.Remove(planPath); err != nil {
		t.Fatal(err)
	}
	p.Env.Dir = p.root
	if got, want := planFailure(t, p.box, "103"), "'103' has no repo — run from a clone, or write owner/repo#103"; got != want {
		t.Errorf("line = %q, want %q", got, want)
	}
}

func TestPlanWithNothingToLaunchHasNoWaveAndANeighborNamedTwiceIsReadTwice(t *testing.T) {
	p := planRecorded(t)
	planPath, plan, calls := p.plan(filepath.Join(p.root, "clones", "widget"),
		"106", "--neighbors", "gadget", "--neighbors", "acme/widget gadget")
	doc := planRead(t, planPath)
	// The one pull request has a live agent, so the plan launches nothing, in no wave.
	if len(doc.Launch) != 0 || len(doc.Skipped) != 1 || member(doc.whole, "waves") != float64(0) {
		t.Errorf("%d to launch, %d skipped, waves %v", len(doc.Launch), len(doc.Skipped), member(doc.whole, "waves"))
	}
	if !strings.Contains(plan, "\n  \"waves\": 0,\n  \"launch\": [],\n  \"skipped\": [\n") {
		t.Error("the plan does not hold an empty launch list after a wave count of 0")
	}
	// The batch's own repository is no neighbor. A neighbor that is named twice is listed twice and read
	// twice, as the script did it, and its pull requests are in the plan once.
	if got := member(doc.whole, "neighbor_repos"); !reflect.DeepEqual(got, []any{"acme/gadget", "acme/gadget"}) {
		t.Errorf("neighbor_repos = %v", got)
	}
	if n := strings.Count(calls, "[4] acme/gadget\n[5] --state"); n != 2 {
		t.Errorf("the open pull requests of acme/gadget were read %d times, want 2", n)
	}
	open, _ := member(doc.whole, "open_prs").(jscompat.Object)
	repos := []string{}
	for _, m := range open {
		repos = append(repos, m.Key)
	}
	if !reflect.DeepEqual(repos, []string{"acme/widget", "acme/gadget"}) {
		t.Errorf("open_prs holds %q", repos)
	}
}

func TestPlanStopsOnAPlanThatIsThereAndBroken(t *testing.T) {
	// Only a missing file is a first plan. To read a broken one as empty would drop the guard against a
	// second tab on a pull request that is already under review.
	p := planRecorded(t)
	p.Env.Dir = filepath.Join(p.root, "clones", "widget")
	planPath := filepath.Join(p.Env.PlanDir, "review-batch-plan-"+batchId([]string{"acme/widget#103"})+".json")
	writeFile(t, planPath, `{"launched": [`)

	p.reset()
	status := p.run("plan", "103")
	prefix := "review-batch: the existing plan at " + planPath + " is not valid JSON ("
	suffix := ") — check its launched panes by hand, then delete it to re-plan\n"
	if got := p.Err.String(); status != 1 || p.Out.Len() != 0 || !strings.HasPrefix(got, prefix) || !strings.HasSuffix(got, suffix) {
		t.Errorf("status %d, stdout %q, stderr %q", status, p.Out.String(), got)
	}
	if got := readFile(t, planPath); got != `{"launched": [` {
		t.Errorf("the broken plan was written over: %q", got)
	}
}

func TestPlanStopsWhenGhFailsForAPullRequest(t *testing.T) {
	// Pull request 109 is open, and the stand-in gh has no answer for a view of it.
	p := planRecorded(t)
	p.Env.Dir = filepath.Join(p.root, "clones", "widget")
	if got, want := planFailure(t, p.box, "109"), "gh pr view 109 failed: stand-in: there is no answer gh/view-acme-widget-109.json"; got != want {
		t.Errorf("line = %q, want %q", got, want)
	}
}

// The answers that the cases below share. A case adds its own answer for a call before the usual one, because
// a stand-in takes the first answer that matches.
var (
	planLogin = standin.Answer{When: []string{"api", "user"}, Stdout: "octo\n"}
	// The working folder of these cases is no clone.
	planNoCwdRepo = standin.Answer{When: []string{"repo", "view", "--json"}, Stderr: "no git remotes found\n", Status: 1}
	planOpenOne   = standin.Answer{When: []string{"pr", "list", "--repo", "acme/widget"},
		Stdout: `[{"author":{"login":"octo-author"},"baseRefName":"main","headRefName":"feat/one","isCrossRepository":false,"isDraft":false,"number":7,"title":"One"}]` + "\n"}
	planDefaultBranch = standin.Answer{When: []string{"repo", "view", "acme/widget"}, Stdout: "main\n"}
	planViewOne       = standin.Answer{When: []string{"pr", "view", "7"},
		Stdout: `{"additions":1,"author":{"login":"octo-author"},"baseRefName":"main","changedFiles":1,"deletions":0,"headRefName":"feat/one","headRefOid":"7a7a7a7a7a7a7a7a7a7a7a7a7a7a7a7a7a7a7a7a","isDraft":false,"number":7,"title":"One","url":"https://github.com/acme/widget/pull/7"}` + "\n"}
	planPullOne = standin.Answer{When: []string{"api", "repos/acme/widget/pulls/7"},
		Stdout: `{"author_association":"MEMBER","head":{"repo":{"full_name":"acme/widget"}},"base":{"repo":{"full_name":"acme/widget"}}}` + "\n"}
	planFilesOne   = standin.Answer{When: []string{"api", "repos/acme/widget/pulls/7/files"}, Stdout: "a.go\n"}
	planNoWorktree = standin.Answer{When: []string{"worktree", "ps"}, Stdout: orcaOK(`{"worktrees":[],"totalCount":0,"truncated":false}`)}
	planLoupe      = []standin.Answer{
		{When: []string{"--version"}, Stdout: `{"loupe":1,"loupeVersion":"0.31.0"}` + "\n"},
		{When: []string{"list"}, Stdout: `{"loupe":1,"ok":true,"runs":[]}` + "\n"},
	}
)

// planTracked is Orca's answer for its repositories: one for each folder, with the ids repo-1, repo-2 and
// so on.
func planTracked(paths ...string) standin.Answer {
	repos := []string{}
	for i, path := range paths {
		repos = append(repos, `{"id":"repo-`+itoa(i+1)+`","path":"`+path+`"}`)
	}
	return standin.Answer{When: []string{"repo", "list"}, Stdout: orcaOK(`{"repos":[` + strings.Join(repos, ",") + `]}`)}
}

// planGhCalls returns the calls that gh received, each as its first three arguments.
func planGhCalls(b *box) []string {
	calls := []string{}
	for _, call := range b.Stand.Calls("gh") {
		calls = append(calls, strings.Join(call[:min(len(call), 3)], " "))
	}
	return calls
}

func TestPlanRefusesAReferenceThatItCannotRead(t *testing.T) {
	b := newBox(t)
	b.Stand.Add("gh", planLogin, planNoCwdRepo)
	b.Stand.Add("orca", planTracked())
	for raw, want := range map[string]string{
		// The `#` is written and never guessed: a name that ends in a digit cannot be told from a name
		// and a number.
		"acme/widget-7": "cannot read 'acme/widget-7' as a PR reference — use owner/repo#123, repo#123, 123, or a PR URL",
		"12":            "'12' has no repo — run from a clone, or write owner/repo#12",
		// No clone of that name is in Orca or under the working folder, so nothing gives the owner.
		"widget#3": "'widget#3' needs an owner — run from a clone, or write owner/repo#3",
	} {
		if got := planFailure(t, b, "acme/widget#7", raw); got != want {
			t.Errorf("%s: line = %q, want %q", raw, got, want)
		}
	}
	// A reference that cannot be read stops the plan before it asks for a pull request.
	if got := planGhCalls(b); !reflect.DeepEqual(got[:2], []string{"api user --jq", "repo view --json"}) || len(got) != 6 {
		t.Errorf("gh calls = %q", got)
	}
}

func TestPlanNeedsALocalCloneThatOrcaTracks(t *testing.T) {
	t.Run("no local clone", func(t *testing.T) {
		b := newBox(t)
		b.Stand.Add("gh", planLogin, planNoCwdRepo)
		b.Stand.Add("orca", planTracked())
		if got, want := planFailure(t, b, "acme/widget#7"), "no local clone of acme/widget — clone it, or set GADFLY_CLONE_ROOT"; got != want {
			t.Errorf("line = %q, want %q", got, want)
		}
	})
	// Each of the two variables that the script read feeds the setting of the clone folders. The clone is
	// found under such a folder, and Orca does not know it.
	for _, variable := range []string{"GADFLY_CLONE_ROOT", "REVIEW_BATCH_CLONE_ROOT"} {
		t.Run("a clone under "+variable+" that Orca does not track", func(t *testing.T) {
			b := newBox(t)
			roots := t.TempDir()
			clone := gitRepo(t, roots, "widget", "git@github.com:acme/widget.git")
			b.Vars[variable] = t.TempDir() + ":" + roots
			b.Stand.Add("gh", planLogin, planNoCwdRepo)
			b.Stand.Add("orca", planTracked())
			want := "Orca does not track " + clone + " — add it with `orca repo add --path " + clone + "`"
			if got := planFailure(t, b, "acme/widget#7"); got != want {
				t.Errorf("line = %q, want %q", got, want)
			}
		})
	}
	t.Run("a repository of Orca with no folder is not the clone", func(t *testing.T) {
		// A repository on another host has no path. A path with no text would resolve to the folder that
		// the process runs in, which here is the clone itself.
		b := newBox(t)
		roots := t.TempDir()
		clone := gitRepo(t, roots, "widget", "git@github.com:acme/widget.git")
		t.Chdir(clone)
		b.Vars["GADFLY_CLONE_ROOT"] = roots
		b.Stand.Add("gh", planLogin, planNoCwdRepo)
		b.Stand.Add("orca", standin.Answer{When: []string{"repo", "list"}, Stdout: orcaOK(`{"repos":[{"id":"repo-remote"},{"id":"repo-null","path":null}]}`)})
		want := "Orca does not track " + clone + " — add it with `orca repo add --path " + clone + "`"
		if got := planFailure(t, b, "acme/widget#7"); got != want {
			t.Errorf("line = %q, want %q", got, want)
		}
	})
}

func TestPlanRefusesTwoClonesOfOneRepositoryInOrca(t *testing.T) {
	b := newBox(t)
	first := gitRepo(t, t.TempDir(), "widget", "git@github.com:acme/widget.git")
	second := gitRepo(t, t.TempDir(), "widget-again", "https://github.com/acme/widget")
	b.Stand.Add("gh", planLogin, planNoCwdRepo)
	b.Stand.Add("orca", planTracked(first, second))
	want := "Orca tracks 2 clones of acme/widget (" + first + ", " + second + ") — keep one of them in Orca so the review knows which to use"
	if got := planFailure(t, b, "acme/widget#7"); got != want {
		t.Errorf("line = %q, want %q", got, want)
	}
}

func TestPlanNeedsAnOwnerForANeighborOfABatchOfTwoOwners(t *testing.T) {
	// To take the first repository's owner would send the batch to a repository of that name in the wrong
	// organization.
	b := newBox(t)
	widget := gitRepo(t, t.TempDir(), "widget", "git@github.com:acme/widget.git")
	gizmo := gitRepo(t, t.TempDir(), "gizmo", "https://github.com/zeta/gizmo.git")
	b.Stand.Add("gh", planLogin, planNoCwdRepo)
	b.Stand.Add("orca", planTracked(widget, gizmo))
	want := "--neighbors gadget needs an owner: this batch spans acme, zeta"
	if got := planFailure(t, b, "acme/widget#7", "zeta/gizmo#2", "--neighbors", "acme/other,gadget"); got != want {
		t.Errorf("line = %q, want %q", got, want)
	}
	// It stops before the first list of open pull requests.
	if got := planGhCalls(b); !reflect.DeepEqual(got, []string{"api user --jq", "repo view --json"}) {
		t.Errorf("gh calls = %q", got)
	}
}

func TestPlanStopsOnAListOfOpenPullRequestsThatItCannotTrust(t *testing.T) {
	thousand := "[" + strings.TrimSuffix(strings.Repeat(`{"number":1,"headRefName":"b","baseRefName":"main"},`, 1000), ",") + "]\n"
	for name, c := range map[string]struct {
		answer   standin.Answer
		want     string
		isPrefix bool
	}{
		// gh cuts the list at the limit without a word, and a lineage with holes in it hands an agent the
		// wrong stack.
		"a thousand open pull requests": {standin.Answer{Stdout: thousand},
			"acme/widget has 1000 or more open PRs — raise OPEN_PR_LIMIT in review-batch", false},
		"gh fails": {standin.Answer{Stderr: "GraphQL: Could not resolve to a Repository with the name 'acme/widget'.\n", Status: 1},
			"gh pr list --repo failed: GraphQL: Could not resolve to a Repository with the name 'acme/widget'.", false},
		"text that is no JSON": {standin.Answer{Stdout: "no pull requests match your search\n"},
			"gh pr list --repo returned unparseable JSON: ", true},
		// The script went on with each of the three below, and stopped in Node's own words.
		"JSON that is no list": {standin.Answer{Stdout: `{"number":7}` + "\n"},
			"gh pr list --repo returned unparseable JSON: the answer for acme/widget is no list of pull requests", false},
		"a list that holds no pull request": {standin.Answer{Stdout: "[null]\n"},
			"gh pr list --repo returned unparseable JSON: an entry of the list for acme/widget is no pull request", false},
		"nothing at all": {standin.Answer{},
			"gh pr list --repo printed nothing for acme/widget, where the list of its open pull requests was expected", false},
	} {
		t.Run(name, func(t *testing.T) {
			b := newBox(t)
			clone := gitRepo(t, t.TempDir(), "widget", "git@github.com:acme/widget.git")
			c.answer.When = []string{"pr", "list", "--repo", "acme/widget"}
			b.Stand.Add("gh", planLogin, planNoCwdRepo, c.answer)
			b.Stand.Add("orca", planTracked(clone))
			got := planFailure(t, b, "acme/widget#7")
			// The text after a prefix is the runtime's own, which is Go's here and was Node's in the script.
			if c.isPrefix {
				got = got[:min(len(got), len(c.want))]
			}
			if got != c.want {
				t.Errorf("line = %q, want %q", got, c.want)
			}
			// The list is checked before the default branch is asked for.
			if calls := planGhCalls(b); !reflect.DeepEqual(calls, []string{"api user --jq", "repo view --json", "pr list --repo"}) {
				t.Errorf("gh calls = %q", calls)
			}
		})
	}
}

func TestPlanStopsWhenOrcaCannotSayWhatRuns(t *testing.T) {
	down := "check `orca status`, and start Orca with `orca open`"
	t.Run("no answer for the repositories", func(t *testing.T) {
		b := newBox(t)
		b.Stand.Add("gh", planLogin, planNoCwdRepo)
		b.Stand.Add("orca", standin.Answer{When: []string{"repo", "list"}, Stdout: orcaRefusal("runtime_unavailable", "the runtime is not running"), Status: 1})
		if got, want := planFailure(t, b, "acme/widget#7"), "orca repo list failed (the runtime is not running) — "+down; got != want {
			t.Errorf("line = %q, want %q", got, want)
		}
	})
	for name, c := range map[string]struct {
		answer standin.Answer
		want   string
	}{
		// An empty answer from a runtime that is down would read as "nothing is running", and launch onto a
		// review that is live.
		"no answer for the worktrees": {standin.Answer{Stdout: orcaRefusal("runtime_unavailable", "the runtime is not running"), Status: 1},
			"orca worktree ps --limit 10000 failed (the runtime is not running) — " + down},
		// A list that was cut short is a collision check with holes in it.
		"a list that Orca cut short": {standin.Answer{Stdout: orcaOK(`{"worktrees":[{"worktreeId":"w1"},{"worktreeId":"w2"}],"totalCount":9,"truncated":true}`)},
			"orca worktree ps truncated at 2 of 9 — raise its --limit here"},
		"a cut list that names no count": {standin.Answer{Stdout: orcaOK(`{"truncated":true}`)},
			"orca worktree ps truncated at undefined of undefined — raise its --limit here"},
		// The script took an answer of another form for no worktrees at all.
		"an answer that is no list of worktrees": {standin.Answer{Stdout: orcaOK(`{"worktrees":"none"}`)},
			"orca worktree ps --limit 10000 gave an answer that cannot be read as a list of worktrees — check `orca status`"},
	} {
		t.Run(name, func(t *testing.T) {
			b := newBox(t)
			clone := gitRepo(t, t.TempDir(), "widget", "git@github.com:acme/widget.git")
			c.answer.When = []string{"worktree", "ps"}
			b.Stand.Add("gh", planLogin, planNoCwdRepo, planOpenOne, planDefaultBranch)
			b.Stand.Add("orca", planTracked(clone), c.answer)
			b.Stand.Add("loupe", planLoupe...)
			if got := planFailure(t, b, "acme/widget#7"); got != c.want {
				t.Errorf("line = %q, want %q", got, c.want)
			}
			// Orca is asked before loupe and before the pull request itself.
			if n := len(b.Stand.Calls("loupe")); n != 0 {
				t.Errorf("loupe was called %d times, want none", n)
			}
		})
	}
}

func TestPlanNeedsLoupeForAReviewCommandThatWritesLoupeRuns(t *testing.T) {
	// Such a command captures into loupe before it reads a line of the diff, so an agent that was launched
	// with no loupe would stop at its own preflight, after the worktree and the tab were spent.
	b := newBox(t)
	clone := gitRepo(t, t.TempDir(), "widget", "git@github.com:acme/widget.git")
	b.Stand.Add("gh", planLogin, planNoCwdRepo, planOpenOne, planDefaultBranch)
	b.Stand.Add("orca", planTracked(clone), planNoWorktree)
	want := "/gadfly:gadfly-review-pr needs loupe 0.26.0 or later on PATH — install it with `curl -fsSL https://secondshift-labs.github.io/loupe/install.sh | sh`, or pass --review-cmd <cmd> naming a review command that writes no loupe runs"
	if got := planFailure(t, b, "acme/widget#7"); got != want {
		t.Errorf("line = %q, want %q", got, want)
	}
}

func TestPlanStopsOnAnAnswerOfGhForAPullRequestThatItCannotRead(t *testing.T) {
	// The script did not catch either of these, and stopped with Node's trace.
	t.Run("a view that prints nothing", func(t *testing.T) {
		b := newBox(t)
		clone := gitRepo(t, t.TempDir(), "widget", "git@github.com:acme/widget.git")
		b.Stand.Add("gh", planLogin, planNoCwdRepo, planOpenOne, planDefaultBranch, standin.Answer{When: []string{"pr", "view", "7"}})
		b.Stand.Add("orca", planTracked(clone), planNoWorktree)
		b.Stand.Add("loupe", planLoupe...)
		want := "gh pr view 7 printed nothing for acme/widget, where the pull request was expected"
		if got := planFailure(t, b, "acme/widget#7"); got != want {
			t.Errorf("line = %q, want %q", got, want)
		}
	})
	t.Run("a review that is no JSON", func(t *testing.T) {
		b := newBox(t)
		clone := gitRepo(t, t.TempDir(), "widget", "git@github.com:acme/widget.git")
		b.Stand.Add("gh", planLogin, planNoCwdRepo, planOpenOne, planDefaultBranch, planViewOne, planPullOne, planFilesOne,
			standin.Answer{When: []string{"api", "repos/acme/widget/pulls/7/reviews"}, Stdout: `{"id":1,"login":"octo"}` + "\n" + "jq: error\n"})
		b.Stand.Add("orca", planTracked(clone), planNoWorktree)
		prefix := "gh api repos/acme/widget/pulls/7/reviews --paginate returned unparseable JSON: "
		if got := planFailure(t, b, "acme/widget#7", "--review-cmd", "/code-review"); !strings.HasPrefix(got, prefix) {
			t.Errorf("line = %q, want it to start with %q", got, prefix)
		}
	})
}

func TestPlanStopsOnATableOfLabelsThatIsMalformed(t *testing.T) {
	// A label that is dropped renames that repository's review worktrees without a word, so a table that
	// cannot be read stops the plan before it asks anything.
	b := newBox(t)
	overlay := flavorAt(t, t.TempDir(), "acme")
	table := filepath.Join(overlay, "batch", "abbrev.json")
	writeFile(t, table, `["wdg"]`)
	b.Vars["GADFLY_OVERLAY"] = overlay
	b.Stand.Add("gh", planLogin)
	want := table + ` must be a JSON object of { "<repo-name>": "<label>" }`
	if got := planFailure(t, b, "acme/widget#7"); got != want {
		t.Errorf("line = %q, want %q", got, want)
	}
	if calls := b.Stand.Calls("gh"); len(calls) != 0 {
		t.Errorf("gh calls = %q, want none", calls)
	}
}
