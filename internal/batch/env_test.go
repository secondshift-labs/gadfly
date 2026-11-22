package batch

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// These are the cases of the batch script's env.test.js, with the same variables and the same expected
// values. The script's case for queueCommand has no twin here, because the function is gone: the sweep reads
// the queue through a package.

// rootsWith returns the clone roots of a machine with the given variables, from the working folder /cwd.
// repoRoot is the root of the repository that holds /cwd, or no text for a folder in no repository.
func rootsWith(t *testing.T, vars map[string]string, repoRoot string) []string {
	t.Helper()
	roots, err := cloneRoots(settingsOf(t, vars), "/cwd", func(string) string { return repoRoot })
	if err != nil {
		t.Fatal(err)
	}
	return roots
}

func TestGadflyCloneRootWinsOverReviewBatchCloneRoot(t *testing.T) {
	roots := rootsWith(t, map[string]string{"GADFLY_CLONE_ROOT": "/a", "REVIEW_BATCH_CLONE_ROOT": "/b"}, "")
	if !slices.Contains(roots, "/a") {
		t.Errorf("the roots %q lack the folder of GADFLY_CLONE_ROOT", roots)
	}
	if slices.Contains(roots, "/b") {
		t.Errorf("the roots %q hold the folder of REVIEW_BATCH_CLONE_ROOT", roots)
	}
}

func TestReviewBatchCloneRootIsUsedWhenGadflyCloneRootIsUnset(t *testing.T) {
	if roots := rootsWith(t, map[string]string{"REVIEW_BATCH_CLONE_ROOT": "/fallback"}, ""); !slices.Contains(roots, "/fallback") {
		t.Errorf("the roots %q lack /fallback", roots)
	}
}

func TestAColonSeparatedListSplitsIntoMultipleRoots(t *testing.T) {
	roots := rootsWith(t, map[string]string{"GADFLY_CLONE_ROOT": "/x:/y:/z"}, "")
	for _, want := range []string{"/x", "/y", "/z"} {
		if !slices.Contains(roots, want) {
			t.Errorf("the roots %q lack %s", roots, want)
		}
	}
}

func TestCwdIsAddedWhenNeitherEnvVarIsSetAndRepoRootFromReturnsNull(t *testing.T) {
	if roots := rootsWith(t, nil, ""); !reflect.DeepEqual(roots, []string{"/cwd"}) {
		t.Errorf("the roots are %q, want only /cwd", roots)
	}
}

func TestTheParentOfTheGitRootAndTheRootItselfAreAddedWhenRepoRootFromReturnsAPath(t *testing.T) {
	roots := rootsWith(t, nil, "/home/me/projects/platform-v2")
	for _, want := range []string{"/home/me/projects", "/home/me/projects/platform-v2"} {
		if !slices.Contains(roots, want) {
			t.Errorf("the roots %q lack %s", roots, want)
		}
	}
	if slices.Contains(roots, "/cwd") {
		t.Errorf("the roots %q hold the working folder, though a repository was found", roots)
	}
}

// overlayWith makes an overlay folder. With a text, the folder holds batch/abbrev.json with that text.
func overlayWith(t *testing.T, text *string) string {
	t.Helper()
	dir := t.TempDir()
	if text != nil {
		if err := os.Mkdir(filepath.Join(dir, "batch"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "batch", "abbrev.json"), []byte(*text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func overridesIn(overlay string) (map[string]string, error) {
	return abbrevOverrides([]string{overlay})
}

func TestNoOverlayOrAnOverlayWithoutBatchAbbrevJSONGivesAnEmptyLabelTable(t *testing.T) {
	if got, err := abbrevOverrides(nil); err != nil || got == nil || len(got) != 0 {
		t.Errorf("no overlay: %v, %v", got, err)
	}
	if got, err := overridesIn(overlayWith(t, nil)); err != nil || got == nil || len(got) != 0 {
		t.Errorf("an overlay with no file: %v, %v", got, err)
	}
}

func TestTheLabelTableIsTheOneOfTheFirstFlavorThatHasOne(t *testing.T) {
	// A team's flavor on an organization's. The team's flavor has no table, so the organization's counts.
	team, org := overlayWith(t, nil), overlayWith(t, str(`{ "widget-api": "wap" }`))
	got, err := abbrevOverrides([]string{team, org})
	if want := map[string]string{"widget-api": "wap"}; err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("with a table in the parent alone: %v, %v, want %v", got, err, want)
	}
	// With a table of its own, the team's takes the place of the organization's whole: no label of the
	// second is read.
	team = overlayWith(t, str(`{ "web-app": "wbp" }`))
	got, err = abbrevOverrides([]string{team, org})
	if want := map[string]string{"web-app": "wbp"}; err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("with a table in each: %v, %v, want %v", got, err, want)
	}
	// A malformed table of the first flavor is an error, and never a fall back to the table below it.
	team = overlayWith(t, str(`["wbp"]`))
	if got, err := abbrevOverrides([]string{team, org}); err == nil || !strings.Contains(err.Error(), filepath.Join(team, "batch", "abbrev.json")) {
		t.Errorf("with a malformed table on top: %v, %v, want an error that names the file", got, err)
	}
}

func TestTheOverlaysBatchAbbrevJSONMapsARepoNameToItsLabel(t *testing.T) {
	got, err := overridesIn(overlayWith(t, str("{ \"widget-api\": \"wap\", \"Web-App\": \"wbp\" }\n")))
	if want := map[string]string{"widget-api": "wap", "web-app": "wbp"}; err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("abbrevOverrides = %v, %v, want %v", got, err, want)
	}
}

func TestAMalformedBatchAbbrevJSONFailsAndNamesItsPathNeverFallingBackToInitials(t *testing.T) {
	for _, text := range []string{"{ not json", `["wap"]`, "null", `{ "widget-api": 3 }`, `{ "widget-api": "" }`, `{ "widget-api": "w-a" }`} {
		overlay := overlayWith(t, &text)
		got, err := overridesIn(overlay)
		if err == nil || !strings.Contains(err.Error(), filepath.Join(overlay, "batch", "abbrev.json")) {
			t.Errorf("%s: %v, %v, want an error that names the file", text, got, err)
		}
	}
}
