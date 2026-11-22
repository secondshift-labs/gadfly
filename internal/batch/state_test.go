package batch

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/secondshift-labs/gadfly/internal/jscompat"
)

// planBefore is a plan as Node wrote it on one line: a key that is a whole number, which JavaScript puts
// first, a member that no field of planDoc names, and two launches.
const planBefore = `{"10":"a whole-number key goes first","batch_id":"b7938c","plan_path":"PLAN","viewer":"octo","review_cmd":"/gadfly:gadfly-review-pr","loupe":"0.26.1","note":"a member that no field names","launch":[{"ref":"acme/widget#795","number":795,"wave":1,"headSha":"abc","trusted":true}],"skipped":[],"launched":[{"ref":"acme/widget#795","wave":1,"terminal_handle":"term_old","pane_key":"t:l","launched_at":"2026-08-27T10:00:00Z","worktree_id":"w0","worktree":"/w/old","tab_label":"w#795","head_sha":"old","review_cmd":"/gadfly:gadfly-review-pr","untrusted":false},{"ref":"acme/gizmo#12","wave":1,"terminal_handle":"term_g","pane_key":"t2:l2","launched_at":"2026-08-27T10:00:01Z","worktree_id":"w1","worktree":"/w/gizmo","tab_label":"g#12","extra":[1,{"a":null}]}],"after":1.5}`

// planAfter is what Node wrote for planBefore after the script's launch put one record into it:
// JSON.stringify(plan, null, 2) and a newline.
const planAfter = `{
  "10": "a whole-number key goes first",
  "batch_id": "b7938c",
  "plan_path": "PLAN",
  "viewer": "octo",
  "review_cmd": "/gadfly:gadfly-review-pr",
  "loupe": "0.26.1",
  "note": "a member that no field names",
  "launch": [
    {
      "ref": "acme/widget#795",
      "number": 795,
      "wave": 1,
      "headSha": "abc",
      "trusted": true
    }
  ],
  "skipped": [],
  "launched": [
    {
      "ref": "acme/gizmo#12",
      "wave": 1,
      "terminal_handle": "term_g",
      "pane_key": "t2:l2",
      "launched_at": "2026-08-27T10:00:01Z",
      "worktree_id": "w1",
      "worktree": "/w/gizmo",
      "tab_label": "g#12",
      "extra": [
        1,
        {
          "a": null
        }
      ]
    },
    {
      "ref": "acme/widget#795",
      "wave": 1,
      "terminal_handle": "term_new",
      "pane_key": "t9:l9",
      "launched_at": "2026-08-28T12:00:00Z",
      "worktree_id": "w9",
      "worktree": "/w/new \"quoted\"",
      "tab_label": "w#795",
      "head_sha": "abc",
      "review_cmd": "/gadfly:gadfly-review-pr",
      "untrusted": true
    }
  ],
  "after": 1.5
}
`

// stateRecord is the launch that the script recorded in planAfter.
func stateRecord() launchRecord {
	head, cmd := "abc", "/gadfly:gadfly-review-pr"
	return launchRecord{
		Ref: "acme/widget#795", Wave: 1, TerminalHandle: "term_new", PaneKey: "t9:l9", LaunchedAt: "2026-08-28T12:00:00Z",
		WorktreeID: "w9", Worktree: `/w/new "quoted"`, TabLabel: "w#795", HeadSHA: &head, ReviewCmd: &cmd, Untrusted: true,
	}
}

func TestALaunchIsRecordedInThePlanAsTheScriptWroteIt(t *testing.T) {
	doc, err := readPlan([]byte(planBefore))
	if err != nil {
		t.Fatal(err)
	}
	if doc.BatchID != "b7938c" || doc.ReviewCmd != "/gadfly:gadfly-review-pr" || !is(doc.Loupe, "0.26.1") ||
		len(doc.Launch) != 1 || doc.Launch[0].HeadSHA != "abc" || len(doc.Launched) != 2 {
		t.Fatalf("the plan was read as %+v", doc)
	}
	path := filepath.Join(t.TempDir(), "plan.json")
	if err := doc.record(path, stateRecord()); err != nil {
		t.Fatal(err)
	}
	// The earlier record of the same pull request is gone, the other one is kept as it was read, and every
	// other member of the file is in its place.
	if got := readFile(t, path); got != planAfter {
		t.Errorf("the plan was written as\n%s\nwant\n%s", got, planAfter)
	}
	// The fields follow the file.
	if len(doc.Launched) != 2 || doc.Launched[0].Ref != "acme/gizmo#12" || doc.Launched[1].TerminalHandle != "term_new" {
		t.Errorf("launched = %+v", doc.Launched)
	}
	// What was written reads back to the same plan.
	again, err := readPlan([]byte(readFile(t, path)))
	if err != nil || !reflect.DeepEqual(again.Launched, doc.Launched) {
		t.Errorf("read back: %+v, %v", again, err)
	}
}

func TestAPlanWithNoLaunchesGetsTheListAsItsLastMember(t *testing.T) {
	doc, err := readPlan([]byte(`{"plan_path":"PLAN","launch":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "plan.json")
	if err := doc.record(path, stateRecord()); err != nil {
		t.Fatal(err)
	}
	// Node's JSON.stringify of the same plan, on one line.
	want := `{"plan_path":"PLAN","launch":[],"launched":[{"ref":"acme/widget#795","wave":1,"terminal_handle":"term_new","pane_key":"t9:l9","launched_at":"2026-08-28T12:00:00Z","worktree_id":"w9","worktree":"/w/new \"quoted\"","tab_label":"w#795","head_sha":"abc","review_cmd":"/gadfly:gadfly-review-pr","untrusted":true}]}`
	if got := string(jscompat.Compact(doc.whole)); got != want {
		t.Errorf("the plan is\n%s\nwant\n%s", got, want)
	}
}

func TestTheLineOfALaunchHasTheScriptsEightMembers(t *testing.T) {
	want := `{"ref":"acme/widget#795","wave":1,"terminal_handle":"term_new","pane_key":"t9:l9","launched_at":"2026-08-28T12:00:00Z","worktree_id":"w9","worktree":"/w/new \"quoted\"","tab_label":"w#795"}`
	if got := string(jscompat.Compact(stateRecord().line())); got != want {
		t.Errorf("line = %s\nwant   %s", got, want)
	}
}

func TestAPlanIsLoadedOnlyFromItsOwnPath(t *testing.T) {
	b := newBox(t)
	r := b.verbs()
	path := r.planPath("b7938c")
	if filepath.Dir(path) != b.Env.PlanDir || filepath.Base(path) != "review-batch-plan-b7938c.json" {
		t.Errorf("plan path = %s", path)
	}
	writeFile(t, path, strings.Replace(planBefore, `"PLAN"`, `"`+path+`"`, 1))
	doc, err := r.loadPlan(path)
	if err != nil || doc.PlanPath != path {
		t.Fatalf("plan %+v, err %v", doc, err)
	}
	// The plan of another batch, at this path.
	other := filepath.Join(b.Env.PlanDir, "review-batch-plan-000000.json")
	writeFile(t, other, strings.Replace(planBefore, `"PLAN"`, `"`+path+`"`, 1))
	_, err = r.loadPlan(other)
	if got, want := failureOf(t, err), other+" holds a plan whose own plan_path is "+path+" — one batch's wave MUST NOT be launched against another batch's plan"; got != want {
		t.Errorf("refusal = %q, want %q", got, want)
	}
	// A plan from before the member.
	writeFile(t, other, `{"launch":[]}`)
	_, err = r.loadPlan(other)
	if got := failureOf(t, err); !strings.HasPrefix(got, other+" carries no plan_path — ") {
		t.Errorf("refusal = %q", got)
	}
	// A file that is missing, and one that is no plan. The script stopped with Node's trace for each.
	_, err = r.loadPlan(filepath.Join(b.Env.PlanDir, "none.json"))
	if got := failureOf(t, err); !strings.HasPrefix(got, "cannot read the plan at "+filepath.Join(b.Env.PlanDir, "none.json")+" — ") {
		t.Errorf("refusal = %q", got)
	}
	for _, text := range []string{`{"launch": [`, `[]`, `{"launch": 5}`} {
		writeFile(t, other, text)
		_, err = r.loadPlan(other)
		if got := failureOf(t, err); !strings.HasPrefix(got, "the plan at "+other+" is not a plan that can be read (") {
			t.Errorf("%s: refusal = %q", text, got)
		}
	}
	// With no folder named, the plans are in /tmp, where the script kept them.
	b.Env.PlanDir = ""
	if got := b.verbs().planPath("b7938c"); got != "/tmp/review-batch-plan-b7938c.json" {
		t.Errorf("plan path = %s", got)
	}
}

func TestTheLaunchesOfAnEarlierPlanAreCarriedOver(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "plan.json")
	// Only a missing file is a first plan.
	got, err := existingLaunched(path)
	if err != nil || !reflect.DeepEqual(got, []any{}) {
		t.Errorf("missing file: %v, %v", got, err)
	}
	// The list is carried as it was read, with a member that no field names.
	writeFile(t, path, planBefore)
	got, err = existingLaunched(path)
	list, isList := got.([]any)
	if err != nil || !isList || len(list) != 2 || member(list[1].(jscompat.Object), "extra") == nil {
		t.Errorf("launched = %v, %v", got, err)
	}
	// No member, and null there, are an empty list.
	for _, text := range []string{`{"launch":[]}`, `{"launched":null}`, `[]`, `5`} {
		writeFile(t, path, text)
		if got, err = existingLaunched(path); err != nil || !reflect.DeepEqual(got, []any{}) {
			t.Errorf("%s: %v, %v", text, got, err)
		}
	}
	// A broken file is never read as empty: that would drop the guard against a second tab.
	for _, text := range []string{`{"launched": [`, `null`, ``} {
		writeFile(t, path, text)
		_, err = existingLaunched(path)
		msg := failureOf(t, err)
		if !strings.HasPrefix(msg, "the existing plan at "+path+" is not valid JSON (") ||
			!strings.HasSuffix(msg, ") — check its launched panes by hand, then delete it to re-plan") {
			t.Errorf("%q: refusal = %q", text, msg)
		}
	}
	// A file that cannot be read.
	_, err = existingLaunched(dir)
	if got := failureOf(t, err); !strings.HasPrefix(got, "cannot read the existing plan at "+dir+" — ") {
		t.Errorf("refusal = %q", got)
	}
}

func TestAPlanIsWrittenThroughANewFileThatOnlyItsOwnerReads(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "plan.json")
	// A link that another user planted at the plan's path is replaced, and never followed.
	target := filepath.Join(dir, "target")
	writeFile(t, target, "theirs\n")
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	if err := writePlanFile(path, []byte("{}\n")); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, target); got != "theirs\n" {
		t.Errorf("the write followed the link: the target holds %q", got)
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 {
		t.Errorf("the plan is %v, %v", info, err)
	}
	if got := readFile(t, path); got != "{}\n" {
		t.Errorf("the plan holds %q", got)
	}
	// No temporary file is left, after a write that worked and after one that did not.
	err = writePlanFile(filepath.Join(dir, "none", "plan.json"), []byte("{}\n"))
	if got := failureOf(t, err); !strings.HasPrefix(got, "cannot write the plan at "+filepath.Join(dir, "none", "plan.json")+" — ") {
		t.Errorf("refusal = %q", got)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 2 {
		t.Errorf("the folder holds %v, %v", entries, err)
	}
}

func TestTheStateFilesAreAtTheScriptsPaths(t *testing.T) {
	b := newBox(t)
	r := b.verbs()
	dir := filepath.Join(b.Vars["XDG_STATE_HOME"], "gadfly-review-batch")
	if r.stateDir() != dir || r.statePath() != filepath.Join(dir, "sweep-state.json") ||
		r.lockPath() != filepath.Join(dir, "sweep.lock") || r.closeLog() != filepath.Join(dir, "close-session.log") {
		t.Errorf("paths = %s, %s, %s, %s", r.stateDir(), r.statePath(), r.lockPath(), r.closeLog())
	}
	// With no XDG_STATE_HOME, the folder is under ~/.local/state.
	delete(b.Vars, "XDG_STATE_HOME")
	if got, want := b.verbs().stateDir(), filepath.Join(b.Env.Settings.Home, ".local", "state", "gadfly-review-batch"); got != want {
		t.Errorf("state folder = %s, want %s", got, want)
	}
}

func TestAnEntryIsTrustedOnlyByTheMemberThatIsNamedExactly(t *testing.T) {
	// Go's decoding matches a key without regard to case. The script read `trusted` alone, and launched
	// every other spelling as untrusted.
	doc, err := readPlan([]byte(`{"plan_path": "P", "launch": [
		{"ref": "acme/widget#1", "trusted": true},
		{"ref": "acme/widget#2", "Trusted": true},
		{"ref": "acme/widget#3", "trusted": false, "TRUSTED": true},
		{"ref": "acme/widget#4", "TRUSTED": true, "trusted": false},
		{"ref": "acme/widget#5"},
		{"ref": "acme/widget#6", "trusted": null}
	], "skipped": [{"ref": "acme/widget#7", "tRusted": true}]}`))
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []bool{true, false, false, false, false, false} {
		if got := doc.Launch[i].Trusted; got != want {
			t.Errorf("%s: trusted = %v, want %v", doc.Launch[i].Ref, got, want)
		}
		if untrusted := len(trustArgs(doc.Launch[i])) == 1; untrusted == want {
			t.Errorf("%s: the launch's arguments for trust are %q", doc.Launch[i].Ref, trustArgs(doc.Launch[i]))
		}
	}
	if doc.Skipped[0].Trusted {
		t.Error("a skipped entry with another spelling of the key reads as trusted")
	}
}
