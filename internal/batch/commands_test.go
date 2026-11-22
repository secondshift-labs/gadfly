package batch

import (
	"reflect"
	"testing"

	"github.com/secondshift-labs/gadfly/internal/settings"
)

// These are the cases of the batch script's commands.test.js, with the same variables and the same expected
// values. That file loaded the module again for each value of REVIEW_BATCH_LOUPE_CMDS. Here the settings of a
// machine with that variable are read.

// lookupIn reads a variable from a test's own environment.
func lookupIn(vars map[string]string) func(name string) (string, bool) {
	return func(name string) (string, bool) {
		value, set := vars[name]
		return value, set
	}
}

// settingsOf gives a test the settings of a machine that has no settings file and only the given variables,
// so that no test reads the settings of the person who runs it.
func settingsOf(t *testing.T, vars map[string]string) *settings.Settings {
	t.Helper()
	s, err := settings.Load(settings.Env{Lookup: lookupIn(vars), Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func loupeCmdsWith(t *testing.T, vars map[string]string) []string {
	t.Helper()
	cmds, err := loupeReviewCmds(settingsOf(t, vars))
	if err != nil {
		t.Fatal(err)
	}
	return cmds
}

func TestTheDefaultReviewCommandIsTheNamespacedGadflyPRSkill(t *testing.T) {
	if defaultReviewCmd != "/gadfly:gadfly-review-pr" {
		t.Errorf("the default review command is %q", defaultReviewCmd)
	}
}

func TestTheLoupeDefaultMatchesBothThePluginNameAndTheBareName(t *testing.T) {
	want := []string{"/gadfly:gadfly-review-pr", "/gadfly-review-pr"}
	if got := loupeCmdsWith(t, nil); !reflect.DeepEqual(got, want) {
		t.Errorf("the loupe commands are %q, want %q", got, want)
	}
}

func TestReviewBatchLoupeCmdsReplacesTheLoupeList(t *testing.T) {
	if got := loupeCmdsWith(t, map[string]string{"REVIEW_BATCH_LOUPE_CMDS": " /a , /b ,"}); !reflect.DeepEqual(got, []string{"/a", "/b"}) {
		t.Errorf("the loupe commands are %q, want /a and /b", got)
	}
	if got := loupeCmdsWith(t, map[string]string{"REVIEW_BATCH_LOUPE_CMDS": ""}); got == nil || len(got) != 0 {
		t.Errorf("the loupe commands are %#v, want an empty list", got)
	}
}

// This case has no twin in the script's tests. The script's two values are built-in values of the settings
// now, and this holds each to the other, so that a change to one fails here until the other follows.
func TestTheConstantsAreTheSettingsBuiltInValues(t *testing.T) {
	for path, want := range map[string]any{
		"batch.reviewCommand": defaultReviewCmd,
		"batch.loupeCommands": defaultLoupeReviewCmds,
	} {
		key, ok := settings.Find(path)
		if !ok {
			t.Errorf("%s is not a setting", path)
			continue
		}
		if !reflect.DeepEqual(key.Default, want) {
			t.Errorf("the built-in value of %s is %#v, want %#v", path, key.Default, want)
		}
	}
}
