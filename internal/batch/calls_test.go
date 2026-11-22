package batch

import (
	"strings"
	"testing"

	"github.com/secondshift-labs/gadfly/internal/orca"
	"github.com/secondshift-labs/gadfly/internal/settings"
	"github.com/secondshift-labs/gadfly/internal/testutil/standin"
)

func TestACallToOrcaGivesTheResultOrOrcasOwnWords(t *testing.T) {
	b := newBox(t)
	b.Stand.Add("orca",
		standin.Answer{When: []string{"worktree", "ps"}, Stdout: orcaOK(`{"worktrees":[{"worktreeId":"w1"}]}`)},
		standin.Answer{When: []string{"repo", "list"}, Stdout: orcaRefusal("runtime_unavailable", "the runtime is down"), Status: 1},
		standin.Answer{When: []string{"terminal", "list"}, Stdout: orcaOK(`null`)},
		standin.Answer{When: []string{"status"}, Stderr: "orca: cannot reach the app\n", Status: 3},
		standin.Answer{When: []string{"worktree", "list"}, Stdout: "not json\n"},
	)
	r := b.verbs()

	result, reason, err := r.orcaCall(false, "worktree ps", orca.With("limit", "10000"))
	var ps struct {
		Worktrees []orcaWorktree `json:"worktrees"`
	}
	if err != nil || reason != "" || !decoded(result, &ps) || len(ps.Worktrees) != 1 || ps.Worktrees[0].WorktreeID != "w1" {
		t.Errorf("result %s, reason %q, err %v", result, reason, err)
	}
	if calls := b.Stand.Calls("orca"); strings.Join(calls[0], " ") != "worktree ps --limit 10000 --json" {
		t.Errorf("the call was %q", calls[0])
	}

	// A refusal is Orca's message, and no error: the caller decides whether it matters.
	result, reason, err = r.orcaCall(false, "repo list")
	if err != nil || result != nil || reason != "the runtime is down" {
		t.Errorf("refusal: result %s, reason %q, err %v", result, reason, err)
	}
	// A result that is null is no result, and has no reason.
	if result, reason, err = r.orcaCall(false, "terminal list", orca.With("worktree", "id:w1")); err != nil || result != nil || reason != "" {
		t.Errorf("null: result %s, reason %q, err %v", result, reason, err)
	}
	// With nothing on stdout, the reason is what Orca printed on stderr.
	if _, reason, _ = r.orcaCall(false, "status"); reason != "orca: cannot reach the app" {
		t.Errorf("reason = %q", reason)
	}
	if _, reason, _ = r.orcaCall(false, "worktree list", orca.With("repo", "id:r1")); !strings.HasPrefix(reason, "unparseable JSON (") {
		t.Errorf("reason = %q", reason)
	}

	// The probe gives no result for each of those, and the strict call stops with the script's line.
	if result, err = r.orca("repo list"); result != nil || err != nil {
		t.Errorf("probe: %s, %v", result, err)
	}
	_, err = r.orcaOrDie("repo list")
	if got, want := failureOf(t, err), "orca repo list failed (the runtime is down) — check `orca status`, and start Orca with `orca open`"; got != want {
		t.Errorf("line = %q, want %q", got, want)
	}
	_, err = r.orcaOrDie("terminal list", orca.With("worktree", "id:w1"))
	if got, want := failureOf(t, err), "orca terminal list --worktree id:w1 failed — check `orca status`, and start Orca with `orca open`"; got != want {
		t.Errorf("line = %q, want %q", got, want)
	}
	if result, err = r.orcaOrDie("worktree ps", orca.With("limit", "10000")); err != nil || result == nil {
		t.Errorf("strict call: %s, %v", result, err)
	}
	// A result of another shape than the caller reads is a member that is not there.
	var wrong struct {
		Worktrees string `json:"worktrees"`
	}
	if decoded(result, &wrong) || decoded(nil, &ps) {
		t.Error("a result of the wrong shape, or no result, was read")
	}
}

func TestAnOrcaThatHangsStopsTheVerbUnlessTheCallIsSoft(t *testing.T) {
	b := newBox(t)
	b.Vars["REVIEW_BATCH_ORCA_TIMEOUT_S"] = "0.2"
	b.Stand.Add("orca", standin.Answer{Run: "/bin/sleep 5"})
	r := b.verbs()
	want := "orca worktree ps --limit 10000 did not answer within 0.2s — check `orca status`, restart Orca if it is wedged, or raise REVIEW_BATCH_ORCA_TIMEOUT_S"
	_, _, err := r.orcaCall(false, "worktree ps", orca.With("limit", "10000"))
	if got := failureOf(t, err); got != want {
		t.Errorf("line = %q, want %q", got, want)
	}
	// The probe stops the verb too: an Orca that hangs answers no later call either.
	if _, err = r.orca("worktree ps", orca.With("limit", "10000")); err == nil {
		t.Error("the probe went on after a timeout")
	}
	// A soft call returns the same words as its reason.
	result, reason, err := r.orcaCall(true, "worktree ps", orca.With("limit", "10000"))
	if err != nil || result != nil || reason != want {
		t.Errorf("soft: result %s, reason %q, err %v", result, reason, err)
	}
}

func TestLoupeIsNeededOnlyByAReviewCommandThatWritesLoupeRuns(t *testing.T) {
	b := newBox(t)
	r := b.verbs()
	// The first word decides, as in the script.
	for cmd, want := range map[string]bool{
		"/gadfly:gadfly-review-pr": true, "  /gadfly-review-pr --deep": true, "/code-review": false,
		"/code-review /gadfly-review-pr": false, "": false,
	} {
		if got := r.usesLoupe(cmd); got != want {
			t.Errorf("usesLoupe(%q) = %v, want %v", cmd, got, want)
		}
	}
	// No loupe on PATH: a command that writes no loupe runs goes on, and one that does stops.
	if version, err := r.loupeMode("/code-review"); version != "" || err != nil {
		t.Errorf("no loupe mode: %q, %v", version, err)
	}
	_, err := r.loupeMode("/gadfly:gadfly-review-pr")
	if got := failureOf(t, err); !strings.HasPrefix(got, "/gadfly:gadfly-review-pr needs loupe ") {
		t.Errorf("line = %q", got)
	}
	// With loupe, the version is read once for the run.
	b = newBox(t)
	b.Stand.Add("loupe", standin.Answer{When: []string{"--version"}, Stdout: `{"loupe":1,"ok":true,"loupeVersion":"0.26.3"}` + "\n"})
	r = b.verbs()
	for range 2 {
		if version, err := r.loupeMode("/gadfly:gadfly-review-pr"); version != "0.26.3" || err != nil {
			t.Errorf("loupe mode: %q, %v", version, err)
		}
	}
	if calls := b.Stand.Calls("loupe"); len(calls) != 1 {
		t.Errorf("loupe was asked %d times", len(calls))
	}
	// The setting names the commands that write loupe runs.
	b = newBox(t)
	b.Vars["REVIEW_BATCH_LOUPE_CMDS"] = "/code-review"
	if r = b.verbs(); !r.usesLoupe("/code-review") || r.usesLoupe("/gadfly:gadfly-review-pr") {
		t.Error("the list of commands did not follow the variable")
	}
}

func TestGitGivesItsOutputOrWhatItPrintedOnStderr(t *testing.T) {
	b := newBox(t)
	r := b.verbs()
	repo := gitRepo(t, t.TempDir(), "widget", "git@github.com:acme/widget.git")
	if out, err := r.git("-C", repo, "rev-parse", "--abbrev-ref", "HEAD"); out != "main" || err != nil {
		t.Errorf("git = %q, %v", out, err)
	}
	_, err := r.git("-C", repo, "rev-parse", "--verify", "-q", "refs/heads/none^{commit}")
	if err == nil {
		t.Error("a git that failed gave no error")
	}
	_, err = r.git("-C", repo, "checkout", "none")
	if err == nil || !strings.Contains(err.Error(), "none") || strings.HasSuffix(err.Error(), "\n") {
		t.Errorf("err = %v", err)
	}
	if out, ok := r.tryGit("-C", repo, "remote", "get-url", "origin"); out != "git@github.com:acme/widget.git" || !ok {
		t.Errorf("tryGit = %q, %v", out, ok)
	}
	if _, ok := r.tryGit("-C", repo, "remote", "get-url", "upstream"); ok {
		t.Error("tryGit reported a failed git as an answer")
	}
}

func TestEachValueOfTheScriptIsASettingThatItsVariableStillFeeds(t *testing.T) {
	// With nothing set, the script's own defaults.
	b := newBox(t)
	_, c, err := loadConfig(b.Env.Settings)
	if err != nil {
		t.Fatal(err)
	}
	if c.max != 4 || c.reviewCommand != defaultReviewCmd || len(c.loupeCommands) != 2 || seconds(c.confirm) != "600" ||
		seconds(c.orcaLimit) != "60" || seconds(c.closeGrace) != "60" || seconds(c.closeDeadline) != "1800" ||
		seconds(c.startGrace) != "180" || seconds(c.deadline) != "3600" || seconds(c.cleanupIdle) != "3600" ||
		seconds(c.limitHold) != "18000" || seconds(c.checkLimit) != "45" || c.checkParallel != 6 || c.checkChangedOnly || c.checkLightQuery {
		t.Errorf("defaults = %+v", c)
	}
	// The variables that the script read, with a fraction of a second where the script took one.
	b.Vars["REVIEW_BATCH_REVIEW_CMD"] = "/code-review"
	b.Vars["REVIEW_BATCH_CONFIRM_S"] = "1.5"
	b.Vars["REVIEW_BATCH_CLOSE_GRACE_S"] = "0x10"
	if _, c, err = loadConfig(b.Env.Settings); err != nil || c.reviewCommand != "/code-review" || seconds(c.confirm) != "1.5" || seconds(c.closeGrace) != "16" {
		t.Errorf("from variables: %+v, %v", c, err)
	}
	// The settings file, for a value that the script had no variable for.
	b = newBox(t)
	writeFile(t, settings.FilePath(b.Env.Settings), `{"batch": {"max": 2, "deadlineSeconds": 90}, "sweep": {"checkChangedOnly": true}}`)
	if _, c, err = loadConfig(b.Env.Settings); err != nil || c.max != 2 || seconds(c.deadline) != "90" || !c.checkChangedOnly {
		t.Errorf("from the file: %+v, %v", c, err)
	}
	// A value in the file that fails its check stops the verb, with a line that names the setting.
	writeFile(t, settings.FilePath(b.Env.Settings), `{"batch": {"max": 0}}`)
	_, _, err = loadConfig(b.Env.Settings)
	if got := failureOf(t, err); !strings.Contains(got, "batch.max") {
		t.Errorf("line = %q", got)
	}
}
