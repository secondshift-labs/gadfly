package batch

import (
	"encoding/json"
	"reflect"
	"testing"
)

// These are the cases of the batch script's trust.test.js, with the same pull requests and the same expected
// values.

type obj = map[string]any

// decode reads a value through its JSON, so that a test builds a shape as the script's test wrote it and the
// tags are held to the keys.
func decode[T any](t *testing.T, value any) T {
	t.Helper()
	text, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	var out T
	if err := json.Unmarshal(text, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// pullOf holds the parts of GitHub's pull request that trust reads. A head repository of nil is a fork that
// was deleted.
func pullOf(t *testing.T, association string, headRepo any) *restPull {
	t.Helper()
	head := obj{"repo": nil}
	if headRepo != nil {
		head = obj{"repo": obj{"full_name": headRepo}}
	}
	pull := decode[restPull](t, obj{
		"author_association": association,
		"head":               head,
		"base":               obj{"repo": obj{"full_name": "acme/widget"}},
	})
	return &pull
}

func trusted() trust { return trust{Trusted: true} }

func TestASameRepoPRFromAnOwnerMemberOrCollaboratorIsTrusted(t *testing.T) {
	for _, a := range []string{"OWNER", "MEMBER", "COLLABORATOR"} {
		if got := prTrust(pullOf(t, a, "acme/widget")); !reflect.DeepEqual(got, trusted()) {
			t.Errorf("%s: %+v", a, got)
		}
	}
}

func TestAPRFromAForkIsUntrustedWhoeverWroteIt(t *testing.T) {
	if got := prTrust(pullOf(t, "MEMBER", "someone/widget")); !reflect.DeepEqual(got, untrusted("fork")) {
		t.Errorf("prTrust = %+v", got)
	}
}

func TestAPRWhoseForkWasDeletedIsUntrusted(t *testing.T) {
	if got := prTrust(pullOf(t, "OWNER", nil)); !reflect.DeepEqual(got, untrusted("fork")) {
		t.Errorf("prTrust = %+v", got)
	}
}

func TestAnOutsideAuthorIsUntrustedOnASameRepoBranchToo(t *testing.T) {
	for _, a := range []string{"CONTRIBUTOR", "FIRST_TIME_CONTRIBUTOR", "FIRST_TIMER", "NONE"} {
		if got := prTrust(pullOf(t, a, "acme/widget")); !reflect.DeepEqual(got, untrusted("outside author ("+a+")")) {
			t.Errorf("%s: %+v", a, got)
		}
	}
}

func TestAnAnswerTrustCannotReadIsUntrusted(t *testing.T) {
	if got := prTrust(nil); !reflect.DeepEqual(got, untrusted("unknown")) {
		t.Errorf("no answer: %+v", got)
	}
	empty := decode[restPull](t, obj{})
	if got := prTrust(&empty); !reflect.DeepEqual(got, untrusted("fork")) {
		t.Errorf("an empty answer: %+v", got)
	}
}

func TestRepoNamesCompareWithoutCase(t *testing.T) {
	if got := prTrust(pullOf(t, "MEMBER", "Acme/Widget")); !got.Trusted {
		t.Errorf("prTrust = %+v", got)
	}
}

func TestOnlyAPRThePlanMarksTrustedLaunchesWithoutUntrusted(t *testing.T) {
	for _, c := range []struct {
		entry obj
		want  []string
	}{
		{obj{"trusted": true}, []string{}},
		{obj{"trusted": false}, []string{"--untrusted"}},
		// A plan that was written before trust existed fails closed.
		{obj{}, []string{"--untrusted"}},
	} {
		if got := trustArgs(decode[planEntry](t, c.entry)); !reflect.DeepEqual(got, c.want) {
			t.Errorf("trustArgs(%v) = %q, want %q", c.entry, got, c.want)
		}
	}
}
