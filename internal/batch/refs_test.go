package batch

import (
	"reflect"
	"testing"
)

// These are the cases of the batch script's refs.test.js, with the same references and the same expected
// values.

const cwdRepo = "acme/platform-v2"

// parsedRef reads a reference that MUST parse.
func parsedRef(t *testing.T, raw, cwd string, resolve func(string) string) prRef {
	t.Helper()
	got, err := parseRef(raw, cwd, resolve)
	if err != nil {
		t.Fatalf("parseRef(%q): %v", raw, err)
	}
	return got
}

// refused reports whether a reference is refused.
func refused(raw, cwd string, resolve func(string) string) bool {
	_, err := parseRef(raw, cwd, resolve)
	return err != nil
}

// A pattern such as `^([^/\s]+)/([^#\s]+)#?(\d+)$` gives the last digit of the repository's name back to
// the number, which makes this pull request 2 of `acme/platform-v`, a repository that does not exist.
func TestARepoNameEndingInADigitIsNotAPRNumber(t *testing.T) {
	if !refused("acme/platform-v2", cwdRepo, nil) {
		t.Error("acme/platform-v2 was read as a reference")
	}
	if got := parsedRef(t, "acme/platform-v2#7", cwdRepo, nil); got != (prRef{"acme/platform-v2", 7}) {
		t.Errorf("acme/platform-v2#7 = %+v", got)
	}
}

// Without the anchored form of a URL, `owner/repo/pull/12` is pull request 2 of `owner/repo/pull/1`.
func TestAPathThatLooksLikeAURLButIsNotDoesNotSilentlyParse(t *testing.T) {
	if !refused("owner/repo/pull/12", cwdRepo, nil) {
		t.Error("owner/repo/pull/12 was read as a reference")
	}
}

func TestTheQualifiedFormsNeedTheirHash(t *testing.T) {
	if got := parsedRef(t, "o/r#12", cwdRepo, nil); got != (prRef{"o/r", 12}) {
		t.Errorf("o/r#12 = %+v", got)
	}
	if got := parsedRef(t, "ui-kit#271", cwdRepo, nil); got != (prRef{"acme/ui-kit", 271}) {
		t.Errorf("ui-kit#271 = %+v", got)
	}
	if !refused("o/r12", cwdRepo, nil) {
		t.Error("o/r12 was read as a reference")
	}
}

func TestBareNumbersMeanTheRepoYouAreStandingIn(t *testing.T) {
	for _, raw := range []string{"803", "#803"} {
		if got := parsedRef(t, raw, cwdRepo, nil); got != (prRef{cwdRepo, 803}) {
			t.Errorf("%s = %+v", raw, got)
		}
	}
	// Outside a clone there is nothing to resolve against, and a guess would review a stranger's pull
	// request in whichever repository came first.
	for _, raw := range []string{"803", "ui-kit#271"} {
		if !refused(raw, "", nil) {
			t.Errorf("%s was read outside a clone", raw)
		}
	}
}

func TestPRURLsParseWithOrWithoutSchemeAndTrailingJunk(t *testing.T) {
	for _, raw := range []string{
		"https://github.com/o/r/pull/42",
		"github.com/o/r/pull/42",
		"https://github.com/o/r/pull/42/files",
		"https://github.com/o/r/pull/42#discussion_r1",
	} {
		if got := parsedRef(t, raw, "", nil); got != (prRef{"o/r", 42}) {
			t.Errorf("%s = %+v", raw, got)
		}
	}
}

func TestGarbageIsRejectedRatherThanCoerced(t *testing.T) {
	for _, raw := range []string{"", "not a ref", "o/r#", "#", "o//r#1"} {
		if !refused(raw, cwdRepo, nil) {
			t.Errorf("%q was read as a reference", raw)
		}
	}
}

func TestOriginSlugReadsEveryRemoteSpelling(t *testing.T) {
	for _, url := range []string{
		"git@github.com:acme/tools.git",
		"https://github.com/acme/tools.git",
		"https://github.com/acme/tools",
		"ssh://git@github.com/acme/tools.git\n",
	} {
		if got := originSlug(url); got != "acme/tools" {
			t.Errorf("originSlug(%q) = %q", url, got)
		}
	}
	// The script's case is a URL of null, which is no text here.
	if got := originSlug(""); got != "" {
		t.Errorf("originSlug of no URL = %q", got)
	}
}

// A test of the end, such as one for the suffix `acme/tools`, accepts this URL and reviews the fork.
func TestAForkIsNotTheRepoItForked(t *testing.T) {
	if got := originSlug("git@github.com:fork-acme/tools.git"); got != "fork-acme/tools" {
		t.Errorf("originSlug = %q", got)
	}
}

// A batch is launched from the folder that holds the clones, which is no clone itself. `gh repo view`
// answers nothing there, so without the search of the clones every `repo#N` is refused.
func TestABareRepoNResolvesFromACloneWhenTheCwdIsNotOne(t *testing.T) {
	resolve := func(name string) string {
		if name == "web-app" {
			return "acme/web-app"
		}
		return ""
	}
	if got := parsedRef(t, "web-app#865", "", resolve); got != (prRef{"acme/web-app", 865}) {
		t.Errorf("web-app#865 = %+v", got)
	}
	if !refused("no-such-repo#1", "", resolve) {
		t.Error("no-such-repo#1 was read as a reference")
	}
}

// Inside a clone the owner is known, and the search is work on the file system for an answer that is in
// hand.
func TestTheCwdStillWinsOverTheCloneSearch(t *testing.T) {
	called := 0
	resolve := func(string) string {
		called++
		return "someone-else/ui-kit"
	}
	if got := parsedRef(t, "ui-kit#271", cwdRepo, resolve); got != (prRef{"acme/ui-kit", 271}) {
		t.Errorf("ui-kit#271 = %+v", got)
	}
	if called != 0 {
		t.Errorf("the search of the clones ran %d times", called)
	}
}

func TestTwoClonesOfOneNameUnderDifferentOwnersAreRefusedNotGuessed(t *testing.T) {
	for _, c := range []struct {
		clones []clone
		want   string
	}{
		{[]clone{{Slug: "acme/tools"}, {Slug: "other/tools"}}, ""},
		{[]clone{{Slug: "acme/tools"}, {Slug: "acme/tools"}}, "acme/tools"},
		// A clone whose origin names no repository has a slug of null in the script, which is no text here.
		{[]clone{{Slug: ""}}, ""},
		{[]clone{}, ""},
	} {
		if got := ownerFromClones(c.clones); got != c.want {
			t.Errorf("ownerFromClones(%+v) = %q, want %q", c.clones, got, c.want)
		}
	}
}

func TestClonesOfFindsACloneTwoLevelsDownByItsOriginNotItsPath(t *testing.T) {
	orca := []clone{
		{Dir: "/home/me/projects/web-app", Slug: "acme/web-app"},
		{Dir: "/home/me/projects", Slug: ""},
		{Dir: "/home/me/forks/web-app", Slug: "fork-acme/web-app"},
	}
	if got := clonesOf(orca, "acme/web-app"); !reflect.DeepEqual(got, []string{"/home/me/projects/web-app"}) {
		t.Errorf("clonesOf acme/web-app = %q", got)
	}
	if got := clonesOf(orca, "acme/mobile-client"); !reflect.DeepEqual(got, []string{}) {
		t.Errorf("clonesOf acme/mobile-client = %q", got)
	}
	slugs := []string{}
	for _, c := range clonesNamed(orca, "web-app") {
		slugs = append(slugs, c.Slug)
	}
	if !reflect.DeepEqual(slugs, []string{"acme/web-app", "fork-acme/web-app"}) {
		t.Errorf("clonesNamed web-app = %q", slugs)
	}
}
