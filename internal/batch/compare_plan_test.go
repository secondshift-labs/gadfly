package batch

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The recorded comparison of `plan`. testdata/plan holds the two plan files that the script wrote for the
// answers of three stand-ins, and the calls that it made to them. These tests require the same bytes and the
// same calls from the Go verb, against the same stand-ins. testdata/plan/README.md says how the files were
// recorded.

// planHead108 is the commit of the review worktree of pull request 108, which the answer of `gh pr view` for
// that pull request holds as its head. testdata/plan/record.sh makes the same commit.
const planHead108 = "b5c531dbb4e10bd90346123605b0a773f23c09e3"

// planRecording is the machine of the recording: the two clones and the two review worktrees under one
// folder, the recording's stand-ins before git and sh on PATH, and the two variables that the recording set.
type planRecording struct {
	*box
	// here is testdata/plan, and root the folder that holds the clones and the worktrees.
	here string
	root string
	// calls is the file that the stand-ins write each call to.
	calls string
}

func planRecorded(t *testing.T) *planRecording {
	t.Helper()
	here, err := filepath.Abs(filepath.Join("testdata", "plan"))
	if err != nil {
		t.Fatal(err)
	}
	b := newBox(t)
	// The folder with its links followed, which is how the recording spells its own.
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// No setting of the person who runs the test may reach git, and the commit below has to come out the same
	// on every machine. The shared helper gives the commit its author.
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_SYSTEM", "/dev/null")
	t.Setenv("GIT_AUTHOR_DATE", "2026-08-28T12:00:00Z")
	t.Setenv("GIT_COMMITTER_DATE", "2026-08-28T12:00:00Z")

	gitRepo(t, filepath.Join(root, "clones"), "widget", "git@github.com:acme/widget.git")
	gitRepo(t, filepath.Join(root, "clones"), "gizmo-api", "https://github.com/acme/gizmo-api.git")
	for _, tree := range []struct{ name, message string }{
		{"review-wdg-101", "an earlier head of pull request 101"},
		{"review-wdg-108", "the head of pull request 108"},
	} {
		dir := filepath.Join(root, "worktrees", tree.name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		git(t, dir, "init", "-q", "-b", "main", "--object-format=sha1")
		git(t, dir, "commit", "-q", "--allow-empty", "-m", tree.message)
	}
	if head := git(t, filepath.Join(root, "worktrees", "review-wdg-108"), "rev-parse", "HEAD"); head != planHead108 {
		t.Fatalf("the commit of review-wdg-108 is %s, and the answers hold %s", head, planHead108)
	}

	calls := filepath.Join(t.TempDir(), "calls")
	t.Setenv("PATH", filepath.Join(here, "bin")+string(os.PathListSeparator)+b.Stand.Path())
	t.Setenv("PLAN_ROOT", root)
	t.Setenv("PLAN_CALLS", calls)
	b.Vars["GADFLY_OVERLAY"] = filepath.Join(here, "overlay")
	b.Vars["REVIEW_BATCH_TICKET_PROJECTS"] = "ghi, jkl"
	return &planRecording{box: b, here: here, root: root, calls: calls}
}

// plan runs the verb from a folder and returns the plan that it wrote, with the two folders of this test
// replaced by the markers of the recording, and the calls that the stand-ins received. It requires that the
// verb printed the plan's path and nothing else.
func (p *planRecording) plan(dir string, args ...string) (planPath, plan, calls string) {
	p.t.Helper()
	p.reset()
	if err := os.WriteFile(p.calls, nil, 0o644); err != nil {
		p.t.Fatal(err)
	}
	p.Env.Dir = dir
	if status := p.run(append([]string{"plan"}, args...)...); status != 0 {
		p.t.Fatalf("plan ended with status %d: %s", status, p.Err.String())
	}
	if p.Err.Len() > 0 {
		p.t.Errorf("plan printed on stderr: %s", p.Err.String())
	}
	planPath = strings.TrimSuffix(p.Out.String(), "\n")
	if filepath.Dir(planPath) != p.Env.PlanDir || p.Out.String() != planPath+"\n" {
		p.t.Fatalf("plan printed %q, want the path of a plan in %s and a newline", p.Out.String(), p.Env.PlanDir)
	}
	marked := strings.NewReplacer(p.root, "<root>", p.Env.PlanDir, "<plans>")
	return planPath, marked.Replace(readFile(p.t, planPath)), readFile(p.t, p.calls)
}

// planGolden returns a file of the recording.
func planGolden(t *testing.T, name string) string {
	t.Helper()
	return readFile(t, filepath.Join("testdata", "plan", name))
}

// planSame fails with the first line where two texts differ, because a whole plan is too long to read.
func planSame(t *testing.T, name, got, want string) {
	t.Helper()
	if got == want {
		return
	}
	gotLines, wantLines := strings.Split(got, "\n"), strings.Split(want, "\n")
	for i := 0; i < len(gotLines) || i < len(wantLines); i++ {
		g, w := "(the end)", "(the end)"
		if i < len(gotLines) {
			g = gotLines[i]
		}
		if i < len(wantLines) {
			w = wantLines[i]
		}
		if g != w {
			t.Errorf("%s differs from the script's at line %d:\n  go:     %q\n  script: %q", name, i+1, g, w)
			return
		}
	}
}

func TestPlanWritesTheScriptsPlanAndMakesItsCalls(t *testing.T) {
	p := planRecorded(t)

	// The first plan: a review command that writes loupe runs, from the clone of acme/widget, so that a bare
	// number and a bare name are completed from the working folder. The arguments are the recording's.
	planPath, plan, calls := p.plan(filepath.Join(p.root, "clones", "widget"),
		"101", "#102", "widget#103", "acme/widget#104", "https://github.com/acme/widget/pull/105",
		"github.com/acme/widget/pull/106/files", "acme/widget#107", "108", "112", "gizmo-api#7",
		"https://www.github.com/acme/widget/pull/101", "Acme/Widget#102",
		"--max", "3", "--neighbors", "gadget, acme/gizmo-api")
	planSame(t, "the plan", plan, planGolden(t, "plan.golden.json"))
	planSame(t, "the calls", calls, planGolden(t, "calls.golden"))

	// The plan is the only file in its folder, and only its owner reads it: the temporary file that it was
	// written through is gone.
	entries, err := os.ReadDir(p.Env.PlanDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != filepath.Base(planPath) {
		t.Errorf("the folder of the plans holds %v, want the plan alone", entries)
	}
	if info, err := os.Stat(planPath); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the plan's mode is %v (%v), want 0600", info.Mode().Perm(), err)
	}

	// The second plan: the same pull requests, a review command that writes no loupe runs, and a folder that
	// is no clone, so that a bare name is completed from Orca's repositories. The plan at the path is
	// replaced by one that holds launches, which the second plan carries over.
	writeFile(t, planPath, planGolden(t, "launched-before.json"))
	again, plan, calls := p.plan(p.root,
		"widget#101", "acme/widget#102", "widget#103", "widget#104", "acme/widget#105", "widget#106",
		"widget#107", "widget#108", "widget#112", "gizmo-api#7",
		"--review-cmd", "/code-review", "--neighbors", "acme/gadget")
	if again != planPath {
		t.Errorf("the second plan is at %s, and the first at %s", again, planPath)
	}
	planSame(t, "the plan with no loupe", plan, planGolden(t, "plan-no-loupe.golden.json"))
	planSame(t, "the calls with no loupe", calls, planGolden(t, "calls-no-loupe.golden"))
}
