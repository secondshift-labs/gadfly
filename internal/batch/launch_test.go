package batch

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/secondshift-labs/gadfly/internal/jscompat"
	"github.com/secondshift-labs/gadfly/internal/testutil/standin"
)

// The tests of the verb `launch`. The first is the one case of the script's launch.test.js. The ones after it
// run the verb as `gadfly batch launch` does, against a stand-in orca, and those that start a launch for real
// use the rig of launchtab_test.go: real git in a temporary repository, and no Orca, agent or mise.

// launchPlanFile writes a plan that holds the entries to launch, and returns its path.
func launchPlanFile(t *testing.T, entries ...obj) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "review-batch-plan-abc123.json")
	writeFile(t, path, launchJSON(t, obj{
		"batch_id": "abc123", "plan_path": path, "review_cmd": "/gadfly:gadfly-review-pr",
		"launch": entries, "skipped": []obj{}, "launched": []obj{},
	}))
	return path
}

// launchRecorded returns the launches that the plan at a path records.
func launchRecorded(t *testing.T, path string) []launchRecord {
	t.Helper()
	doc, err := readPlan([]byte(readFile(t, path)))
	if err != nil {
		t.Fatal(err)
	}
	return doc.Launched
}

// The prompts of every wave are written before the first wave launches, so two pull requests of two waves
// that want one prompt file collide as well.
func TestTwoReposThatAbbreviateAlikeInTwoWavesStopTheFirstWave(t *testing.T) {
	b := newBox(t)
	dir := t.TempDir()
	planPath := filepath.Join(dir, "plan.json")
	pr := func(repo string, wave int) obj {
		return obj{"ref": "acme/" + repo + "#38", "repo": "acme/" + repo, "number": 38, "wave": wave, "tabLabel": "wa#38"}
	}
	writeFile(t, planPath, launchJSON(t, obj{"plan_path": planPath, "launch": []obj{pr("widget-api", 1), pr("web-app", 2)}}))
	writeFile(t, filepath.Join(dir, "wa-38.md"), "the prompt of acme/web-app#38\n")
	if status := b.run("launch", planPath, "--wave", "1", "--prompt-dir", dir); status == 0 {
		t.Error("the wave was not refused")
	}
	if got := b.Err.String(); !strings.Contains(got, "acme/web-app#38 and acme/widget-api#38 both want wa-38.md") || b.Out.Len() != 0 {
		t.Errorf("stderr = %q, stdout = %q", got, b.Out)
	}
}

func TestTwoReposThatAbbreviateAlikeStopTheWaveAndPointAtTheOverlaysLabelTable(t *testing.T) {
	b := newBox(t)
	dir := t.TempDir()
	planPath := filepath.Join(dir, "plan.json")
	pr := func(repo string) obj {
		return obj{"ref": "acme/" + repo + "#38", "repo": "acme/" + repo, "number": 38, "wave": 1, "tabLabel": "wa#38"}
	}
	writeFile(t, planPath, launchJSON(t, obj{"plan_path": planPath, "launch": []obj{pr("widget-api"), pr("web-app")}}))
	if status := b.run("launch", planPath, "--wave", "1", "--prompt-dir", dir); status == 0 {
		t.Error("the wave was not refused")
	}
	// With no flavor there is no table to add a label to, so the line says to set one.
	want := "review-batch: acme/web-app#38 and acme/widget-api#38 both want wa-38.md — their repos abbreviate alike, so set a flavor with `gadfly settings set flavor <folder>`, and give one of them its own label in that folder's batch/abbrev.json, as { \"<repo-name>\": \"<label>\" }\n"
	if got := b.Err.String(); got != want || b.Out.Len() != 0 {
		t.Errorf("stderr = %q\nwant     %q\nstdout = %q", got, want, b.Out)
	}
	// With a flavor, the line names the table of the chosen flavor's folder. It was the script's line, with
	// $GADFLY_OVERLAY/batch/abbrev.json as the place.
	chosen := flavorAt(t, t.TempDir(), "acme")
	b.Vars["GADFLY_FLAVOR"] = chosen
	b.reset()
	if status := b.run("launch", planPath, "--wave", "1", "--prompt-dir", dir); status == 0 {
		t.Error("the wave was not refused")
	}
	want = "review-batch: acme/web-app#38 and acme/widget-api#38 both want wa-38.md — their repos abbreviate alike, so give one of them its own label in " +
		filepath.Join(chosen, "batch", "abbrev.json") + ", as { \"<repo-name>\": \"<label>\" }\n"
	if got := b.Err.String(); got != want || b.Out.Len() != 0 {
		t.Errorf("stderr = %q\nwant     %q\nstdout = %q", got, want, b.Out)
	}
	// The team's flavor sits on the organization's, and only the organization's has a table. A new table in
	// the team's flavor would take the place of that one whole, and drop its labels. So the line names the
	// table that is in effect.
	org := flavorAt(t, t.TempDir(), "org")
	writeFile(t, filepath.Join(org, "batch", "abbrev.json"), `{"other": "oth"}`)
	team := t.TempDir()
	writeFile(t, filepath.Join(team, "gadfly-flavor.md"), "---\nname: team\nsupports: 9\nparent: "+org+"\n---\n")
	b.Vars["GADFLY_FLAVOR"] = team
	b.reset()
	if status := b.run("launch", planPath, "--wave", "1", "--prompt-dir", dir); status == 0 {
		t.Error("the wave was not refused")
	}
	if got := b.Err.String(); !strings.Contains(got, "its own label in "+filepath.Join(org, "batch", "abbrev.json")+", as") {
		t.Errorf("with a table in the parent flavor alone, stderr = %q", got)
	}
}

func TestAPromptFileIsNamedByItsPullRequestsTabLabel(t *testing.T) {
	for _, c := range []struct {
		label  string
		number int
		want   string
	}{
		{"wa#795", 795, "wa-795.md"},
		// Each run of characters that the name does not keep is one hyphen.
		{"w a##7 / x", 7, "w-a-7-x.md"},
		{"keeps_these.and-these", 1, "keeps_these.and-these.md"},
		{"caf\u00e9#3", 3, "caf-3.md"},
		{"../../etc#1", 1, "..-..-etc-1.md"},
		// A plan's entry with no label is named by its number.
		{"", 37, "pr37.md"},
	} {
		if got := promptName(planEntry{TabLabel: c.label, Number: c.number}); got != c.want {
			t.Errorf("promptName(%q, %d) = %q, want %q", c.label, c.number, got, c.want)
		}
	}
}

func TestALaunchNeedsAPromptFolderAndAWaveThatThePlanHolds(t *testing.T) {
	b := newBox(t)
	dir := t.TempDir()
	planPath := launchPlanFile(t,
		obj{"ref": "acme/widget#7", "number": 7, "wave": 1, "tabLabel": "wi#7"},
		// An entry that names no wave is of none, and null is the number 0, as in the script.
		obj{"ref": "acme/widget#8", "number": 8, "tabLabel": "wi#8"},
		obj{"ref": "acme/widget#9", "number": 9, "wave": nil, "tabLabel": "wi#9"},
	)
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"launch", planPath, "--wave", "1"}, "launch needs --prompt-dir <dir> holding <tabLabel>.md per PR"},
		{[]string{"launch", planPath, "--wave", "1", "--prompt-dir"}, "launch needs --prompt-dir <dir> holding <tabLabel>.md per PR"},
		{[]string{"launch", planPath, "--wave", "2", "--prompt-dir", dir}, "no PRs in wave 2 of " + planPath},
		{[]string{"launch", planPath, "--wave", "1.5", "--prompt-dir", dir}, "no PRs in wave 1.5 of " + planPath},
		// The script read the wave as a number, and a value that is none is NaN there.
		{[]string{"launch", planPath, "--wave", "one", "--prompt-dir", dir}, "no PRs in wave NaN of " + planPath},
		{[]string{"launch", planPath, "--prompt-dir", dir, "--wave"}, "no PRs in wave NaN of " + planPath},
		// Wave 0 holds the entry whose wave is null, and not the entry that names none.
		{[]string{"launch", planPath, "--wave", "0", "--prompt-dir", dir}, "no prompt file for acme/widget#9 — expected " + filepath.Join(dir, "wi-9.md")},
		// A plan that is not there, where the script let Node's trace through.
		{[]string{"launch", planPath + ".gone", "--wave", "1", "--prompt-dir", dir}, "cannot read the plan at " + planPath + ".gone — open " + planPath + ".gone: no such file or directory"},
	} {
		b.reset()
		if status := b.run(c.args...); status != 1 {
			t.Errorf("%v: status %d", c.args, status)
		}
		if got := b.Err.String(); got != "review-batch: "+c.want+"\n" || b.Out.Len() != 0 {
			t.Errorf("%v: stderr = %q, want the line %q\nstdout = %q", c.args, got, c.want, b.Out)
		}
	}
	// A plan that is no JSON stops with one line too.
	broken := filepath.Join(dir, "broken.json")
	writeFile(t, broken, "{not json")
	b.reset()
	if status := b.run("launch", broken, "--wave", "1", "--prompt-dir", dir); status != 1 ||
		!strings.HasPrefix(b.Err.String(), "review-batch: the plan at "+broken+" is not a plan that can be read (") || strings.Count(b.Err.String(), "\n") != 1 {
		t.Errorf("status %d, stderr = %q", status, b.Err)
	}
}

func TestAMissingPromptFileStopsTheWholeWaveBeforeAnythingOpens(t *testing.T) {
	b := newBox(t)
	b.Stand.Add("orca", standin.Answer{Stdout: orcaOK(`{}`)})
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "wi-8.md"), "review\n")
	planPath := launchPlanFile(t,
		obj{"ref": "acme/widget#7", "number": 7, "wave": 1, "tabLabel": "wi#7"},
		obj{"ref": "acme/widget#8", "number": 8, "wave": 1, "tabLabel": "wi#8"},
		obj{"ref": "acme/gizmo#3", "number": 3, "wave": 1},
		obj{"ref": "acme/gizmo#4", "number": 4, "wave": 2, "tabLabel": "gi#4"},
	)
	before := readFile(t, planPath)
	if status := b.run("launch", planPath, "--wave", "1", "--prompt-dir", dir+"/"); status != 1 {
		t.Errorf("status %d", status)
	}
	want := "review-batch: no prompt file for acme/widget#7, acme/gizmo#3 — expected " + filepath.Join(dir, "wi-7.md") + ", " + filepath.Join(dir, "pr3.md") + "\n"
	if got := b.Err.String(); got != want {
		t.Errorf("stderr = %q\nwant     %q", got, want)
	}
	if calls := b.Stand.Calls("orca"); len(calls) != 0 || readFile(t, planPath) != before {
		t.Errorf("something was started or written: %v", calls)
	}
}

func TestADryRunOfAWavePrintsWhatEachLaunchWouldDoAndWritesNothing(t *testing.T) {
	b := newBox(t)
	root := t.TempDir()
	repo, prompts := filepath.Join(root, "widget"), filepath.Join(root, "prompts")
	writeFile(t, filepath.Join(repo, ".git", "HEAD"), "ref: refs/heads/main\n")
	writeFile(t, filepath.Join(prompts, "wi-7.md"), "review\n")
	writeFile(t, filepath.Join(prompts, "wi-8.md"), "review\n")
	writeFile(t, filepath.Join(prompts, "wi-9.md"), "review\n")
	b.Stand.Add("orca",
		standin.Answer{When: []string{"worktree", "current"}, Stdout: launchSelectorNotFound, Status: 1},
		standin.Answer{When: []string{"repo", "show"}, Stdout: orcaOK(`{"repo":{"hookSettings":{"scripts":{"setup":"pnpm install"}}}}`)},
	)
	entry := func(number int, base string, more obj) obj {
		e := obj{
			"ref": "acme/widget#" + itoa(number), "repo": "acme/widget", "repoRoot": repo, "repoId": "r1", "number": number,
			"baseRefName": base, "headSha": "abc", "worktreeName": "review-wi-" + itoa(number), "tabLabel": "wi#" + itoa(number), "wave": 1,
		}
		for key, value := range more {
			e[key] = value
		}
		return e
	}
	planPath := launchPlanFile(t,
		// Pull request 7 is in the middle of a stack: 6 is below it, on main, and 8 and 9 are above it.
		entry(7, "pr6", obj{
			"trusted":     true,
			"lineage":     []obj{{"number": 6, "head": "pr6", "base": "main"}, {"number": 7, "head": "pr7", "base": "pr6"}},
			"descendants": []obj{{"number": 8, "head": "pr8", "base": "pr7"}, {"number": 9, "head": "pr9", "base": "pr8"}},
		}),
		// Pull request 8 is from a fork, and pull request 9 is of the next wave.
		entry(8, "pr7", obj{"trusted": false, "trustReason": "fork"}),
		entry(9, "pr8", obj{"wave": 2}),
	)
	before := readFile(t, planPath)

	if status := b.run("launch", planPath, "--wave", "1", "--prompt-dir", prompts, "--dry-run"); status != 0 {
		t.Fatalf("status %d: %s", status, b.Err)
	}
	// The script's lines for the same plan, with the values of the terminal's command in single quotes.
	want := "would fetch pull/7/head and origin/pr6, stack PRs 8,9 and origin/main, then ensure Orca worktree 'review-wi-7' in repo r1 at pull/7/head, nested under id:r1::" + repo + "\n" +
		`would open terminal 'wi#7' running the repo setup, then: claude "$(cat '` + filepath.Join(prompts, "wi-7.md") + `')"` + "\n" +
		"would fetch pull/8/head and origin/pr7, then ensure Orca worktree 'review-wi-8' in repo r1 at origin/pr7, then reset to pull/8/head with git hooks off, and mark its mise config untrusted, nested under id:r1::" + repo + "\n" +
		`untrusted PR: would skip the repo setup and open terminal 'wi#8' running: env GIT_CONFIG_COUNT=2 GIT_CONFIG_KEY_0=core.hooksPath GIT_CONFIG_VALUE_0=/dev/null GIT_CONFIG_KEY_1=core.fsmonitor GIT_CONFIG_VALUE_1=false claude --setting-sources user "$(cat '` + filepath.Join(prompts, "wi-8.md") + `')"` + "\n"
	if got := b.Out.String(); got != want {
		t.Errorf("stdout =\n%s\nwant\n%s", got, want)
	}
	if b.Err.Len() != 0 {
		t.Errorf("stderr = %q", b.Err)
	}
	// Nothing was written, nothing was fetched or created, and no agent was looked for.
	if readFile(t, planPath) != before {
		t.Error("the plan was written")
	}
	if names := launchCallNames(b); !reflect.DeepEqual(names, []string{"worktree current", "repo show", "worktree current", "repo show"}) {
		t.Errorf("the calls were %v", names)
	}
}

func TestAWaveIsLaunchedRecordedInThePlanAndConfirmed(t *testing.T) {
	g := launchRigNew(t)
	g.orca()
	eight := g.second()
	tree8 := filepath.Join(g.trees, "review-wi-8")
	g.b.Stand.Add("orca", standin.Answer{When: []string{"worktree", "ps"}, Stdout: orcaOK(launchJSON(t, obj{"worktrees": []obj{
		{"worktreeId": g.id(), "agents": []obj{{"paneKey": "tab1:leaf1", "state": "working"}}},
		{"worktreeId": "r1::" + tree8, "agents": []obj{{"paneKey": "tab2:leaf2", "state": "waiting"}}},
	}}))})
	untrusted := g.entry(8, eight)
	untrusted["trusted"], untrusted["trustReason"] = false, "fork"
	planPath := launchPlanFile(t, g.entry(7, g.head), untrusted)
	before := readFile(t, planPath)
	prompts := filepath.Dir(g.prompt)

	if status := g.b.run("launch", planPath, "--wave", "1", "--prompt-dir", prompts); status != 0 {
		t.Fatalf("status %d: %s", status, g.b.Err)
	}
	want := "acme/widget#7: term_agent (wi#7, " + g.worktree() + ")\n" +
		"acme/widget#8: term_agent2 (wi#8, " + tree8 + ") — untrusted (fork): no setup, no project settings\n" +
		"acme/widget#7: started\n" +
		"acme/widget#8: started\n"
	if got := g.b.Out.String(); got != want || g.b.Err.Len() != 0 {
		t.Errorf("stdout =\n%s\nwant\n%s\nstderr = %q", got, want, g.b.Err)
	}

	// Each launch is in the plan, with the head, the review command and the trust that `launch` adds, and the
	// rest of the plan is as it was.
	head7, head8, cmd := g.head, eight, "/gadfly:gadfly-review-pr"
	first := g.record()
	first.HeadSHA, first.ReviewCmd = &head7, &cmd
	second := launchRecord{
		Ref: "acme/widget#8", Wave: 1, TerminalHandle: "term_agent2", PaneKey: "tab2:leaf2", LaunchedAt: "2026-08-28T12:00:00Z",
		WorktreeID: "r1::" + tree8, Worktree: tree8, TabLabel: "wi#8", HeadSHA: &head8, ReviewCmd: &cmd, Untrusted: true,
	}
	if got := launchRecorded(t, planPath); !reflect.DeepEqual(got, []launchRecord{first, second}) {
		t.Errorf("launched = %+v\nwant       %+v", got, []launchRecord{first, second})
	}
	was, err := readPlan([]byte(before))
	if err != nil {
		t.Fatal(err)
	}
	wantPlan := append(jscompat.Marshal(withMember(was.whole, "launched", []any{first.object(), second.object()})), '\n')
	if got := readFile(t, planPath); got != string(wantPlan) {
		t.Errorf("the plan is\n%s\nwant\n%s", got, wantPlan)
	}
	// The trusted one is at its head, and the untrusted one was made at the base and then moved to its head.
	if at := git(t, g.worktree(), "rev-parse", "HEAD"); at != g.head {
		t.Errorf("pull request 7's worktree is at %s, want %s", at, g.head)
	}
	if at := git(t, tree8, "rev-parse", "HEAD"); at != eight {
		t.Errorf("pull request 8's worktree is at %s, want %s", at, eight)
	}
	calls := launchCalls(g.b)
	var creates []string
	for _, call := range calls {
		if strings.HasPrefix(call, "worktree create ") {
			creates = append(creates, call)
		}
	}
	parent := " --parent-worktree id:r1::" + g.repo + " --setup skip --json"
	if want := []string{
		"worktree create --repo id:r1 --name review-wi-7 --base-branch refs/review-batch/pr7" + parent,
		"worktree create --repo id:r1 --name review-wi-8 --base-branch refs/remotes/origin/feat" + parent,
	}; !reflect.DeepEqual(creates, want) {
		t.Errorf("the worktrees were created with\n%s", strings.Join(creates, "\n"))
	}
	// One call asked for every agent of the wave, and no terminal was read for an agent that had started.
	if got := calls[len(calls)-1]; got != "worktree ps --limit 10000 --json" || len(g.b.Slept) != 0 {
		t.Errorf("the last call was %q, and the waits were %v", got, g.b.Slept)
	}

	// A second run of the wave opens no second tab on a pull request that already started.
	asked := len(calls)
	g.b.reset()
	if status := g.b.run("launch", planPath, "--wave", "1", "--prompt-dir", prompts); status != 0 {
		t.Fatalf("status %d: %s", status, g.b.Err)
	}
	if got, want := g.b.Out.String(), "acme/widget#7: already launched — skipping\nacme/widget#8: already launched — skipping\n"; got != want {
		t.Errorf("stdout = %q, want %q", got, want)
	}
	if again := g.b.Stand.Calls("orca"); len(again) != asked || readFile(t, planPath) != string(wantPlan) {
		t.Errorf("the second run asked Orca %v", again[asked:])
	}
}

func TestALaunchThatFailsStopsTheWaveAndTheNextRunSkipsWhatStarted(t *testing.T) {
	g := launchRigNew(t)
	g.orca()
	// Orca refuses the worktree of pull request 8 once, and creates it at the next run.
	g.b.Stand.Add("orca", standin.Answer{When: []string{"worktree", "create"}, Stdout: orcaRefusal("worktree_failed", "the disk is full"), Status: 1})
	eight := g.second()
	// Pull request 7's entry is from a plan that has no mark of trust and no head, so it launches as not
	// trusted, for a reason that nobody recorded.
	old := g.entry(7, "")
	delete(old, "trusted")
	delete(old, "trustReason")
	delete(old, "headSha")
	planPath := launchPlanFile(t, old, g.entry(8, eight))
	prompts := filepath.Dir(g.prompt)

	if status := g.b.run("launch", planPath, "--wave", "1", "--prompt-dir", prompts); status != 1 {
		t.Fatalf("status %d", status)
	}
	if got, want := g.b.Out.String(), "acme/widget#7: term_agent (wi#7, "+g.worktree()+") — untrusted (unknown): no setup, no project settings\n"; got != want {
		t.Errorf("stdout = %q, want %q", got, want)
	}
	if got, want := g.b.Err.String(), "review-batch: launch failed for acme/widget#8 — orca worktree create failed: the disk is full\n"; got != want {
		t.Errorf("stderr = %q, want %q", got, want)
	}
	// The launch that did start is in the plan, so that `wait` can see it, and its record carries no head,
	// because its entry had none. No agent was looked for.
	cmd := "/gadfly:gadfly-review-pr"
	first := g.record()
	first.ReviewCmd, first.Untrusted = &cmd, true
	if got := launchRecorded(t, planPath); !reflect.DeepEqual(got, []launchRecord{first}) {
		t.Errorf("launched = %+v\nwant       %+v", got, []launchRecord{first})
	}
	if strings.Contains(readFile(t, planPath), "head_sha") {
		t.Error("the record carries a head that its entry did not have")
	}
	for _, name := range launchCallNames(g.b) {
		if name == "worktree ps" {
			t.Error("the agents were looked for after a launch failed")
		}
	}

	// The next run skips the one that started and launches the other. With --no-confirm it looks for no agent.
	g.b.reset()
	if status := g.b.run("launch", planPath, "--wave", "1", "--prompt-dir", prompts, "--no-confirm"); status != 0 {
		t.Fatalf("status %d: %s", status, g.b.Err)
	}
	tree8 := filepath.Join(g.trees, "review-wi-8")
	if got, want := g.b.Out.String(), "acme/widget#7: already launched — skipping\nacme/widget#8: term_agent2 (wi#8, "+tree8+")\n"; got != want {
		t.Errorf("stdout = %q, want %q", got, want)
	}
	if got := launchRecorded(t, planPath); len(got) != 2 || got[1].Ref != "acme/widget#8" || got[1].Untrusted || !is(got[1].HeadSHA, eight) {
		t.Errorf("launched = %+v", got)
	}
	for _, name := range launchCallNames(g.b) {
		if name == "worktree ps" || name == "terminal read" {
			t.Errorf("--no-confirm looked for an agent with %q", name)
		}
	}
}

func TestALaunchWhoseAgentDoesNotStartEndsWithStatus1(t *testing.T) {
	g := launchRigNew(t)
	g.orca()
	// The worktree has no agent, and its terminal shows a setup that failed.
	g.b.Stand.Add("orca",
		standin.Answer{When: []string{"worktree", "ps"}, Stdout: orcaOK(launchJSON(t, obj{"worktrees": []obj{{"worktreeId": g.id(), "agents": []obj{}}}}))},
		standin.Answer{When: []string{"terminal", "read"}, Stdout: orcaOK(`{"terminal":{"tail":["$ pnpm install","the registry is down","review-batch: setup failed (exit 3)",""]}}`)},
	)
	planPath := launchPlanFile(t, g.entry(7, g.head))
	if status := g.b.run("launch", planPath, "--wave", "1", "--prompt-dir", filepath.Dir(g.prompt)); status != 1 {
		t.Fatalf("status %d", status)
	}
	want := "acme/widget#7: term_agent (wi#7, " + g.worktree() + ")\nacme/widget#7: setup failed: the registry is down\n"
	if got := g.b.Out.String(); got != want || g.b.Err.Len() != 0 {
		t.Errorf("stdout = %q, want %q\nstderr = %q", got, want, g.b.Err)
	}
	// The launch is recorded all the same: the terminal is there.
	if got := launchRecorded(t, planPath); len(got) != 1 || got[0].TerminalHandle != "term_agent" {
		t.Errorf("launched = %+v", got)
	}
	calls := launchCalls(g.b)
	if got := calls[len(calls)-2:]; !reflect.DeepEqual(got, []string{"worktree ps --limit 10000 --json", "terminal read --terminal term_agent --json"}) {
		t.Errorf("the last calls were %v", got)
	}
}

// launchPickup is a launch whose pickup is checked: the record of pull request n, in the worktree w<n> and
// the pane t<n>:l<n>, with the terminal term_<n>.
func launchPickup(n string) launchRecord {
	return launchRecord{Ref: "acme/widget#" + n, Wave: 1, TerminalHandle: "term_" + n, PaneKey: "t" + n + ":l" + n, WorktreeID: "w" + n}
}

// launchPs is Orca's answer to `worktree ps` with one agent in each named state: the agent of pull request n
// is in the pane t<n>:l<n> of the worktree w<n>. A state of no text is a worktree with no agent.
func launchPs(t *testing.T, states map[string]string) standin.Answer {
	t.Helper()
	worktrees := []obj{}
	for n, state := range states {
		agents := []obj{}
		if state != "" {
			agents = append(agents, obj{"paneKey": "t" + n + ":l" + n, "state": state})
		}
		worktrees = append(worktrees, obj{"worktreeId": "w" + n, "agents": agents})
	}
	return standin.Answer{When: []string{"worktree", "ps"}, Stdout: orcaOK(launchJSON(t, obj{"worktrees": worktrees}))}
}

func TestEachAgentIsConfirmedOnceItTakesItsPrompt(t *testing.T) {
	b := newBox(t)
	b.Vars["REVIEW_BATCH_CONFIRM_S"] = "40"
	quiet := standin.Answer{When: []string{"terminal", "read"}, Stdout: orcaOK(`{"terminal":{"tail":["$ claude", ""]}}`)}
	b.Stand.Add("orca",
		// At the first poll pull request 1 works, 2 has no agent yet, 3 is idle, and 4's worktree is not listed.
		launchPs(t, map[string]string{"1": "working", "2": "", "3": "idle"}),
		// At the second, 2 waits on a person, which is a start, and 3's terminal shows a setup that failed.
		launchPs(t, map[string]string{"1": "working", "2": "waiting", "3": "idle"}),
		// After that nothing changes, and 4 never shows.
		launchPs(t, map[string]string{"1": "done", "2": "done", "3": "idle"}),
		standin.Answer{When: []string{"terminal", "read", "--terminal", "term_3"}, Stdout: orcaOK(`{"terminal":{"tail":["$ pnpm install"]}}`)},
		standin.Answer{When: []string{"terminal", "read", "--terminal", "term_3"}, Stdout: orcaOK(`{"terminal":{"tail":["$ pnpm install","  ENOSPC: no space left  ","review-batch: setup failed (exit 1)",""]}}`)},
		quiet,
	)
	r := b.verbs()
	unconfirmed, err := r.confirmPickup([]launchRecord{launchPickup("1"), launchPickup("2"), launchPickup("3"), launchPickup("4")})
	if err != nil {
		t.Fatal(err)
	}
	want := "acme/widget#1: started\n" +
		"acme/widget#2: started\n" +
		"acme/widget#3: setup failed: ENOSPC: no space left\n" +
		"acme/widget#4: not confirmed after 45s (term_4)\n"
	if got := b.Out.String(); got != want || unconfirmed != 2 {
		t.Errorf("unconfirmed = %d, stdout =\n%s\nwant\n%s", unconfirmed, got, want)
	}
	// The limit of 40 seconds passed at the fourth poll, 45 seconds in.
	if !reflect.DeepEqual(b.Slept, []time.Duration{15 * time.Second, 15 * time.Second, 15 * time.Second}) {
		t.Errorf("the waits were %v", b.Slept)
	}
	// Each poll is one `worktree ps` for the whole wave, and a terminal is read only for an agent that has
	// not started.
	wantCalls := []string{
		"worktree ps", "terminal read --terminal term_2", "terminal read --terminal term_3", "terminal read --terminal term_4",
		"worktree ps", "terminal read --terminal term_3", "terminal read --terminal term_4",
		"worktree ps", "terminal read --terminal term_4",
		"worktree ps", "terminal read --terminal term_4",
	}
	var calls []string
	for _, call := range launchCalls(b) {
		call = strings.TrimSuffix(call, " --json")
		calls = append(calls, strings.TrimSuffix(call, " --limit 10000"))
	}
	if !reflect.DeepEqual(calls, wantCalls) {
		t.Errorf("the calls were\n%s\nwant\n%s", strings.Join(calls, "\n"), strings.Join(wantCalls, "\n"))
	}
}

func TestAnOrcaThatFailsDuringTheCheckLeavesTheAgentsUnconfirmed(t *testing.T) {
	b := newBox(t)
	b.Vars["REVIEW_BATCH_CONFIRM_S"] = "20"
	b.Stand.Add("orca", standin.Answer{Stdout: orcaRefusal("runtime_unavailable", "Orca is not running"), Status: 1})
	unconfirmed, err := b.verbs().confirmPickup([]launchRecord{launchPickup("1"), launchPickup("2")})
	if err != nil {
		t.Fatal(err)
	}
	want := "acme/widget#1: not confirmed after 30s (term_1)\nacme/widget#2: not confirmed after 30s (term_2)\n"
	if got := b.Out.String(); got != want || unconfirmed != 2 {
		t.Errorf("unconfirmed = %d, stdout = %q, want %q", unconfirmed, got, want)
	}

	// An Orca that hangs stops the verb, as it stops every other read.
	b = newBox(t)
	b.Vars["REVIEW_BATCH_ORCA_TIMEOUT_S"] = "0.2"
	b.Stand.Add("orca", standin.Answer{Run: "/bin/sleep 5"})
	_, err = b.verbs().confirmPickup([]launchRecord{launchPickup("1")})
	if got, want := failureOf(t, err), "orca worktree ps --limit 10000 did not answer within 0.2s"; !strings.HasPrefix(got, want) {
		t.Errorf("line = %q, want it to start %q", got, want)
	}
}

func TestTheSecondsOfTheCheckAreRoundedAsTheScriptRoundedThem(t *testing.T) {
	b := newBox(t)
	b.Vars["REVIEW_BATCH_CONFIRM_S"] = "8"
	b.Stand.Add("orca", standin.Answer{Stdout: orcaOK(`{}`)})
	// The clock moves 7.5 seconds at each reading: one reading at the start, and one after each poll.
	now := b.Now
	b.Env.Now = func() time.Time {
		now = now.Add(7500 * time.Millisecond)
		return now
	}
	b.Env.Sleep = func(time.Duration) {}
	unconfirmed, err := b.verbs().confirmPickup([]launchRecord{launchPickup("1")})
	// Seven and a half seconds round up to 8, which is the limit.
	if got, want := b.Out.String(), "acme/widget#1: not confirmed after 8s (term_1)\n"; err != nil || got != want || unconfirmed != 1 {
		t.Errorf("unconfirmed = %d, err = %v, stdout = %q, want %q", unconfirmed, err, got, want)
	}
}

func TestTheFlagsOfAStackAndOfTrustAreReadIntoTheRequest(t *testing.T) {
	stacked := planEntry{
		Descendants: []stackEntry{{Number: 8, Head: "pr8", Base: "pr7"}, {Number: 9, Head: "pr9", Base: "pr8"}},
		Lineage:     []stackEntry{{Number: 6, Head: "pr6", Base: "main"}, {Number: 7, Head: "pr7", Base: "pr6"}},
	}
	var req launchRequest
	launchFlags(&req, append(stackArgs(stacked), trustArgs(stacked)...))
	if !reflect.DeepEqual(req, launchRequest{StackPRs: []string{"8", "9"}, StackBase: "main", Untrusted: true}) {
		t.Errorf("req = %+v", req)
	}
	req = launchRequest{}
	launchFlags(&req, append(stackArgs(planEntry{Trusted: true}), trustArgs(planEntry{Trusted: true})...))
	if !reflect.DeepEqual(req, launchRequest{}) {
		t.Errorf("req = %+v", req)
	}
	// A flag at the end with no value after it is not read past the list.
	req = launchRequest{}
	launchFlags(&req, []string{"--untrusted", "--stack-pr"})
	if !reflect.DeepEqual(req, launchRequest{Untrusted: true}) {
		t.Errorf("req = %+v", req)
	}
}

func TestAPlanAtAnotherPathThanItNamesIsRefusedBeforeAnythingOpens(t *testing.T) {
	// The path is an argument, so nothing else sees it when the wave of one batch is launched against the
	// plan of another.
	b := newBox(t)
	dir := t.TempDir()
	planPath := launchPlanFile(t, obj{"ref": "acme/widget#7", "number": 7, "wave": 1, "tabLabel": "wi#7"})
	moved := filepath.Join(dir, "moved.json")
	if err := os.Rename(planPath, moved); err != nil {
		t.Fatal(err)
	}
	if status := b.run("launch", moved, "--wave", "1", "--prompt-dir", dir); status != 1 ||
		!strings.Contains(b.Err.String(), "one batch's wave MUST NOT be launched against another batch's plan") {
		t.Errorf("status %d, stderr = %q", status, b.Err)
	}
}

// launchTerminals is Orca's answer to the list of a worktree's terminals, with these handles.
func launchTerminals(t *testing.T, id string, handles ...string) standin.Answer {
	t.Helper()
	terminals := []obj{}
	for _, handle := range handles {
		terminals = append(terminals, obj{"handle": handle, "tabId": "tab1", "leafId": "leaf1", "orphaned": false})
	}
	return standin.Answer{When: []string{"terminal", "list", "--worktree", "id:" + id}, Stdout: orcaOK(launchJSON(t, obj{"terminals": terminals}))}
}

func TestAReviewIsLaunchedAgainOnceItsTerminalIsGone(t *testing.T) {
	g := launchRigNew(t)
	g.orca()
	g.b.Stand.Add("orca", g.listed())
	// What Orca answers at the three later runs. The launch's terminal is still open, with no agent in it.
	// Then it is gone, and an agent is in the review's worktree. Then neither is there.
	rows := func(live int, agents ...obj) standin.Answer {
		return standin.Answer{When: []string{"worktree", "ps"}, Stdout: orcaOK(launchJSON(t, obj{"truncated": false, "worktrees": []obj{
			{"worktreeId": g.id(), "repoId": "r1", "path": g.worktree(), "liveTerminalCount": live, "agents": agents},
		}}))}
	}
	g.b.Stand.Add("orca", launchTerminals(t, g.id(), "term_other", "term_agent"), launchTerminals(t, g.id(), "term_other"),
		rows(1, obj{"paneKey": "tab9:leaf9", "state": "done"}), rows(0))
	planPath := launchPlanFile(t, g.entry(7, g.head))
	prompts := filepath.Dir(g.prompt)
	start := g.b.Now
	run := func(after time.Duration) string {
		t.Helper()
		g.b.Now = start.Add(after)
		g.b.reset()
		if status := g.b.run("launch", planPath, "--wave", "1", "--prompt-dir", prompts, "--no-confirm"); status != 0 {
			t.Fatalf("status %d: %s", status, g.b.Err)
		}
		return g.b.Out.String()
	}
	// asked counts the calls to Orca of one kind.
	asked := func(kind string) int {
		n := 0
		for _, name := range launchCallNames(g.b) {
			if name == kind {
				n++
			}
		}
		return n
	}
	started, passedOver := "acme/widget#7: term_agent (wi#7, "+g.worktree()+")\n", "acme/widget#7: already launched — skipping\n"

	if got := run(0); got != started {
		t.Fatalf("the first launch printed %q, want %q", got, started)
	}
	lists := asked("terminal list")
	// Ten minutes later the agent can still be on its way, behind the repository's setup. Orca is not asked.
	if got := run(10 * time.Minute); got != passedOver || asked("terminal list") != lists || asked("worktree ps") != 0 {
		t.Errorf("after ten minutes: %q, and Orca was asked for terminals %d times and for its rows %d times", got, asked("terminal list")-lists, asked("worktree ps"))
	}
	// An hour later the launch's terminal is still open, and Orca lists no agent in it: a setup that runs
	// long or that failed, or the shell that an agent left. A second terminal would share the worktree with
	// it, so the review is passed over, and the line says what clears that.
	open := "acme/widget#7: already launched — skipping (its terminal term_agent is still open; close that tab to launch the review again)\n"
	if got := run(time.Hour); got != open || asked("worktree ps") != 0 {
		t.Errorf("after an hour, with the terminal open: %q, and Orca's rows were read %d times", got, asked("worktree ps"))
	}
	// Later the terminal is gone, and an agent is in the review's worktree, as Orca's rows say.
	if got := run(2 * time.Hour); got != passedOver || asked("worktree ps") != 1 {
		t.Errorf("after two hours, with an agent: %q, and Orca's rows were read %d times", got, asked("worktree ps"))
	}
	if records := launchRecorded(t, planPath); len(records) != 1 || records[0].Attempt != 0 || strings.Contains(readFile(t, planPath), "attempt") {
		t.Errorf("the record of the first launch is %+v", records)
	}
	// At last neither is there. The review is started again, and the record says that it is the second launch.
	again := "acme/widget#7: launched before at " + sweepTime(float64(start.UnixMilli())) + ", and its terminal is gone — launching again\n" + started
	if got := run(3 * time.Hour); got != again {
		t.Errorf("after three hours, with no terminal and no agent: %q, want %q", got, again)
	}
	records := launchRecorded(t, planPath)
	if len(records) != 1 || records[0].Attempt != 2 || records[0].LaunchedAt != "2026-08-28T15:00:00Z" {
		t.Errorf("the record after the second launch is %+v", records)
	}
	if !strings.Contains(readFile(t, planPath), `"attempt": 2`) {
		t.Errorf("the plan holds no mark of the second launch:\n%s", readFile(t, planPath))
	}
}

// A push between the plan and the launch moves the head that the worktree holds. The record names that head,
// which the agent reviews, and not the plan's, and counts the launch among the launches of that head.
func TestTheRecordNamesTheHeadThatTheLaunchFetched(t *testing.T) {
	g := launchRigNew(t)
	g.orca()
	g.b.Stand.Add("orca", g.listed(), launchTerminals(t, g.id()),
		standin.Answer{When: []string{"worktree", "ps"}, Stdout: orcaOK(`{"truncated":false,"worktrees":[]}`)})
	planPath := launchPlanFile(t, g.entry(7, g.head))
	prompts := filepath.Dir(g.prompt)
	if status := g.b.run("launch", planPath, "--wave", "1", "--prompt-dir", prompts, "--no-confirm"); status != 0 {
		t.Fatalf("status %d: %s", status, g.b.Err)
	}
	// Two hours later the terminal is gone, and a push lands before the plan, at its old head, is launched
	// again. That is the first launch of the new head, and not the second of the plan's.
	g.b.Now = g.b.Now.Add(2 * time.Hour)
	pushed := g.push(map[string]string{"later.txt": "pushed after the plan\n"})
	g.b.reset()
	if status := g.b.run("launch", planPath, "--wave", "1", "--prompt-dir", prompts, "--no-confirm"); status != 0 {
		t.Fatalf("status %d: %s", status, g.b.Err)
	}
	if records := launchRecorded(t, planPath); len(records) != 1 || !is(records[0].HeadSHA, pushed) || records[0].Attempt != 0 {
		t.Errorf("the records = %+v, want one first launch at %s", records, pushed)
	}
}

// The first launch of a plan fetched a head that a push made newer than the plan's. When the same plan runs
// again and that launch fails, it is the second launch of the fetched head: it is recorded, so that it counts,
// and the wave goes on.
func TestARetryOfAFetchedHeadThatFailsIsRecordedAtThatHead(t *testing.T) {
	g := launchRigNew(t)
	g.orca()
	g.b.Stand.Add("orca", g.listed(), launchTerminals(t, g.id()),
		standin.Answer{When: []string{"worktree", "ps"}, Stdout: orcaOK(`{"truncated":false,"worktrees":[]}`)})
	planPath := launchPlanFile(t, g.entry(7, g.head))
	prompts := filepath.Dir(g.prompt)
	pushed := g.push(map[string]string{"later.txt": "pushed after the plan\n"})
	if status := g.b.run("launch", planPath, "--wave", "1", "--prompt-dir", prompts, "--no-confirm"); status != 0 {
		t.Fatalf("status %d: %s", status, g.b.Err)
	}
	// The agent left a file of its own, which stops the next launch after its fetch.
	writeFile(t, filepath.Join(g.worktree(), "notes.txt"), "the agent's notes\n")
	g.b.Now = g.b.Now.Add(2 * time.Hour)
	g.b.reset()
	if status := g.b.run("launch", planPath, "--wave", "1", "--prompt-dir", prompts, "--no-confirm"); status != 1 {
		t.Fatalf("status %d: %s", status, g.b.Err)
	}
	records := launchRecorded(t, planPath)
	if len(records) != 1 || records[0].Attempt != 2 || !is(records[0].HeadSHA, pushed) || !strings.Contains(records[0].Failed, "uncommitted changes") {
		t.Errorf("the records = %+v, want the failed second launch at %s", records, pushed)
	}
}

func TestASecondLaunchThatFailsIsRecordedAndTheWaveGoesOn(t *testing.T) {
	g := launchRigNew(t)
	g.orca()
	g.b.Stand.Add("orca", g.listed())
	eight := g.second()
	tree8 := filepath.Join(g.trees, "review-wi-8")
	g.b.Stand.Add("orca", launchTerminals(t, g.id()),
		standin.Answer{When: []string{"worktree", "ps"}, Stdout: orcaOK(`{"truncated":false,"worktrees":[]}`)})
	prompts := filepath.Dir(g.prompt)
	first := launchPlanFile(t, g.entry(7, g.head))
	if status := g.b.run("launch", first, "--wave", "1", "--prompt-dir", prompts, "--no-confirm"); status != 0 {
		t.Fatalf("status %d: %s", status, g.b.Err)
	}
	// The agent ended and left a file of its own in the review's worktree. Two hours later a wave holds
	// that pull request and another one.
	writeFile(t, filepath.Join(g.worktree(), "notes.txt"), "the agent's notes\n")
	head7, cmd := g.head, "/gadfly:gadfly-review-pr"
	earlier := g.record()
	earlier.HeadSHA, earlier.ReviewCmd = &head7, &cmd
	sweepPlanOf(t, g.b, "abcdef", earlier.object())
	both := launchPlanFile(t, g.entry(7, g.head), g.entry(8, eight))
	g.b.Now = g.b.Now.Add(2 * time.Hour)
	g.b.reset()
	status := g.b.run("launch", both, "--wave", "1", "--prompt-dir", prompts, "--no-confirm")
	// The second launch of pull request 7 fails on the worktree that holds work. The wave goes on to pull
	// request 8, and the status says that a launch failed.
	want := "acme/widget#7: launched before at " + sweepTime(dateParse("2026-08-28T12:00:00Z")) + ", and its terminal is gone — launching again\n" +
		"acme/widget#7: the launch failed — " + g.worktree() + " has uncommitted changes — deal with them before re-reviewing pr7\n" +
		"acme/widget#8: term_agent2 (wi#8, " + tree8 + ")\n"
	if got := g.b.Out.String(); status != 1 || got != want || g.b.Err.Len() != 0 {
		t.Errorf("status %d, stderr %q, stdout =\n%s\nwant\n%s", status, g.b.Err, got, want)
	}
	// The failed launch is on record as the second of its head, with why it failed and no terminal, so that
	// the sweep counts it and does not plan the review a third time.
	records := launchRecorded(t, both)
	if len(records) != 2 || records[0].Ref != "acme/widget#7" || records[0].Attempt != 2 || records[0].TerminalHandle != "" ||
		!strings.HasSuffix(records[0].Failed, "has uncommitted changes — deal with them before re-reviewing pr7") || !is(records[0].HeadSHA, g.head) || records[1].Ref != "acme/widget#8" {
		t.Errorf("the records = %+v", records)
	}
	// The agent's file is still there.
	if !exists(filepath.Join(g.worktree(), "notes.txt")) {
		t.Error("the file in the worktree is gone")
	}
}

func TestALaunchThatAnotherPlanRecordsHoldsThisOneBack(t *testing.T) {
	g := launchRigNew(t)
	// What Orca answers when it is asked for the terminals of the review's worktree: first the terminal of
	// the earlier launch is open, and from then on it is gone.
	g.orca(launchTerminals(t, g.id(), "term_agent"))
	g.b.Stand.Add("orca", standin.Answer{When: []string{"worktree", "ps"}, Stdout: orcaOK(`{"truncated":false,"worktrees":[]}`)})
	// Another batch launched pull request 7 at this head five minutes ago. Its plan is in the plan folder.
	head, cmd := g.head, "/gadfly:gadfly-review-pr"
	other := g.record()
	other.LaunchedAt, other.HeadSHA, other.ReviewCmd = "2026-08-28T11:55:00Z", &head, &cmd
	sweepPlanOf(t, g.b, "abcdef", other.object())
	planPath := launchPlanFile(t, g.entry(7, g.head))
	run := func() string {
		t.Helper()
		g.b.reset()
		if status := g.b.run("launch", planPath, "--wave", "1", "--prompt-dir", filepath.Dir(g.prompt), "--no-confirm"); status != 0 {
			t.Fatalf("status %d: %s", status, g.b.Err)
		}
		return g.b.Out.String()
	}
	passedOver := "acme/widget#7: already launched — skipping\n"
	if got := run(); got != passedOver {
		t.Errorf("stdout = %q, want %q", got, passedOver)
	}
	if names := launchCallNames(g.b); len(names) != 0 {
		t.Errorf("the launch called Orca: %v", names)
	}
	// A launch at an older head was into the same worktree: a review's worktree belongs to the pull request
	// and not to a head. Five minutes old, its agent can still be on its way.
	old := "0000000000000000000000000000000000000000"
	other.HeadSHA = &old
	sweepPlanOf(t, g.b, "abcdef", other.object())
	if got := run(); got != passedOver || len(launchCallNames(g.b)) != 0 {
		t.Errorf("a launch of five minutes ago at an older head: %q, and Orca was called: %v", got, launchCallNames(g.b))
	}
	// An hour old, with its terminal still open, it holds the launch back all the same.
	other.LaunchedAt = "2026-08-28T11:00:00Z"
	sweepPlanOf(t, g.b, "abcdef", other.object())
	open := "acme/widget#7: already launched — skipping (its terminal term_agent is still open; close that tab to launch the review again)\n"
	if got := run(); got != open {
		t.Errorf("a launch at an older head whose terminal is open: %q, want %q", got, open)
	}
	// Once that terminal is gone, the review is started. It is the first launch of this head, so the line
	// of a second launch is not printed, and the record carries no mark of one.
	started := "acme/widget#7: term_agent (wi#7, " + g.worktree() + ")\n"
	if got := run(); got != started {
		t.Errorf("a launch at an older head whose terminal is gone: %q, want %q", got, started)
	}
	if records := launchRecorded(t, planPath); len(records) != 1 || records[0].Attempt != 0 {
		t.Errorf("the record of the launch at the new head is %+v", records)
	}
}
