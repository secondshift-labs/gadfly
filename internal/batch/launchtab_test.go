package batch

import (
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/secondshift-labs/gadfly/internal/testutil/standin"
)

// The tests of the launch code. The first nine are the cases of the launch script's launch-tab.test.js, each a
// dry run against a stand-in orca. A dry run stops before the steps that guard an untrusted pull request, so
// the tests after them run the real path: real git in a temporary repository, and a stand-in orca whose
// `worktree create` makes a real git worktree. The last ones run the terminal's command by a real shell, with
// a stand-in claude. No test here reaches Orca, an agent or mise.

func TestAValueIsQuotedAsOneWordThatAShellExpandsNothingIn(t *testing.T) {
	for value, want := range map[string]string{
		"":          "''",
		"plain":     "'plain'",
		"two words": "'two words'",
		// A quote and a backslash never stand inside the single quotes: fish reads a backslash there as an
		// escape. Each is in double quotes of its own, between the single-quoted parts.
		"it's":            `'it'"'"'s'`,
		"''":              `"'""'"`,
		`a "b" $(c) \ ;`:  `'a "b" $(c) '"\\"' ;'`,
		`\`:               `"\\"`,
		`\'`:              `"\\""'"`,
		"line\nand line":  "'line\nand line'",
		"-starts a flag":  "'-starts a flag'",
		"`tick` !bang *?": "'`tick` !bang *?'",
	} {
		if got := shQuote(value); got != want {
			t.Errorf("shQuote(%q) = %s, want %s", value, got, want)
		}
	}
}

// launchSelectorNotFound is what Orca answers to `worktree current` outside every worktree.
const launchSelectorNotFound = `{"ok":false,"error":{"code":"selector_not_found","message":"No Orca workspace contains the current directory"}}` + "\n"

// launchJSON writes a value as JSON, for an answer of the stand-in orca.
func launchJSON(t *testing.T, value any) string {
	t.Helper()
	text, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

// launchDry is one dry run of the launch code, as the node test's dryRun made one: a folder that is a
// repository by its .git folder alone, a prompt file, and a stand-in orca that answers `repo show` with the
// repository's setup and `worktree current` with current. A dry run makes no other call.
type launchDry struct {
	b    *box
	repo string
	// prompt is the prompt file's path.
	prompt string
	// out holds the two lines of the dry run, and err is the launch's error.
	out string
	err error
}

func launchDryRunOf(t *testing.T, current, setup string, change func(req *launchRequest)) launchDry {
	t.Helper()
	b := newBox(t)
	root := t.TempDir()
	d := launchDry{b: b, repo: filepath.Join(root, "widget"), prompt: filepath.Join(root, "wi-7.md")}
	if err := os.MkdirAll(filepath.Join(d.repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, d.prompt, "review\n")
	b.Stand.Add("orca",
		standin.Answer{When: []string{"repo", "show"}, Stdout: orcaOK(launchJSON(t, obj{"repo": obj{"hookSettings": obj{"scripts": obj{"setup": setup}}}}))},
		standin.Answer{When: []string{"worktree", "current"}, Stdout: current},
	)
	req := launchRequest{
		RepoRoot: d.repo, RepoID: "r1", WorktreeName: "review-wi-7", PR: "7", Base: "feat", Ref: "acme/widget#7",
		Wave: "1", PromptFile: d.prompt, TabLabel: "wi#7", DryRun: true,
	}
	if change != nil {
		change(&req)
	}
	res, err := b.verbs().launchTab(req)
	d.out, d.err = res.DryRun, err
	return d
}

func launchUntrusted(req *launchRequest) { req.Untrusted = true }

func TestAStackedPRFetchesThePRsAboveItAndTheStacksBottomBase(t *testing.T) {
	d := launchDryRunOf(t, launchSelectorNotFound, "pnpm install", func(req *launchRequest) {
		req.StackPRs, req.StackBase = []string{"8", "9"}, "main"
	})
	if d.err != nil {
		t.Fatal(d.err)
	}
	if !strings.Contains(d.out, "would fetch pull/7/head and origin/feat, stack PRs 8,9 and origin/main,") {
		t.Errorf("out = %s", d.out)
	}
	// A stack PR that is not a number is refused.
	d = launchDryRunOf(t, launchSelectorNotFound, "pnpm install", func(req *launchRequest) { req.StackPRs = []string{"x"} })
	if got, want := failureOf(t, d.err), "--stack-pr must be a PR number, got: x"; got != want {
		t.Errorf("line = %q, want %q", got, want)
	}
}

func TestAReviewNestsUnderTheDispatchingSessionsWorktreeEvenInAnotherRepo(t *testing.T) {
	d := launchDryRunOf(t, orcaOK(`{"worktree":{"id":"r2::/ws/other/batch-task"}}`), "pnpm install", nil)
	if d.err != nil {
		t.Fatal(d.err)
	}
	if first, _, _ := strings.Cut(d.out, "\n"); !strings.HasSuffix(first, "nested under id:r2::/ws/other/batch-task") {
		t.Errorf("out = %s", d.out)
	}
}

func TestOutsideAnOrcaWorktreeAReviewNestsUnderItsReposMainWorktree(t *testing.T) {
	d := launchDryRunOf(t, launchSelectorNotFound, "pnpm install", nil)
	if d.err != nil {
		t.Fatal(d.err)
	}
	if !strings.Contains(d.out, "nested under id:r1::"+d.repo+"\n") {
		t.Errorf("out = %s", d.out)
	}
}

func TestADispatcherThatIsItselfAReviewWorktreeIsNotUsedAsTheParent(t *testing.T) {
	d := launchDryRunOf(t, orcaOK(`{"worktree":{"id":"r2::/ws/other/review-ot-3"}}`), "pnpm install", nil)
	if d.err != nil {
		t.Fatal(d.err)
	}
	if !strings.Contains(d.out, "nested under id:r1::"+d.repo+"\n") {
		t.Errorf("out = %s", d.out)
	}
}

func TestAnyOtherOrcaRefusalStopsTheLaunchSoAWaveCannotSplitAcrossParents(t *testing.T) {
	d := launchDryRunOf(t, orcaRefusal("runtime_unavailable", "Orca is not running"), "pnpm install", nil)
	if got, want := failureOf(t, d.err), "orca worktree current failed: Orca is not running"; got != want {
		t.Errorf("line = %q, want %q", got, want)
	}
}

func TestAnUntrustedPRSkipsTheRepoSetupAndStartsClaudeWithoutProjectSettings(t *testing.T) {
	d := launchDryRunOf(t, launchSelectorNotFound, "pnpm install", launchUntrusted)
	if d.err != nil {
		t.Fatal(d.err)
	}
	if !strings.Contains(d.out, "untrusted PR: would skip the repo setup") || !strings.Contains(d.out, "claude --setting-sources user ") {
		t.Errorf("out = %s", d.out)
	}
}

func TestATrustedPRRunsTheRepoSetupAndClaudeWithItsUsualSettings(t *testing.T) {
	d := launchDryRunOf(t, launchSelectorNotFound, "pnpm install", nil)
	if d.err != nil {
		t.Fatal(d.err)
	}
	if !regexp.MustCompile(`running the repo setup, then: (env \S+ )*claude "`).MatchString(d.out) || strings.Contains(d.out, "setting-sources") {
		t.Errorf("out = %s", d.out)
	}
}

func TestARepoWithNoSetupScriptSaysSo(t *testing.T) {
	d := launchDryRunOf(t, launchSelectorNotFound, "", nil)
	if d.err != nil {
		t.Fatal(d.err)
	}
	if !strings.Contains(d.out, "with no repo setup, running: ") {
		t.Errorf("out = %s", d.out)
	}
}

func TestAnUntrustedPRsWorktreeIsCreatedAtItsBaseSoACheckoutHookRunsOnlyBaseCode(t *testing.T) {
	untrusted := launchDryRunOf(t, launchSelectorNotFound, "pnpm install", launchUntrusted)
	if untrusted.err != nil {
		t.Fatal(untrusted.err)
	}
	if !strings.Contains(untrusted.out, "ensure Orca worktree 'review-wi-7' in repo r1 at origin/feat, then reset to pull/7/head with git hooks off") ||
		!strings.Contains(untrusted.out, "mark its mise config untrusted") {
		t.Errorf("out = %s", untrusted.out)
	}
	trusted := launchDryRunOf(t, launchSelectorNotFound, "pnpm install", nil)
	if !strings.Contains(trusted.out, "ensure Orca worktree 'review-wi-7' in repo r1 at pull/7/head,") {
		t.Errorf("out = %s", trusted.out)
	}
}

// The cases of the dry run that the node test did not hold.

func TestTheTwoLinesOfADryRunAreTheScriptsButForTheSingleQuotes(t *testing.T) {
	// Each pair of lines is what the script printed for the same request, with its backslash quoting of the
	// values in the terminal's command replaced by single quotes.
	d := launchDryRunOf(t, launchSelectorNotFound, "pnpm install", nil)
	want := "would fetch pull/7/head and origin/feat, then ensure Orca worktree 'review-wi-7' in repo r1 at pull/7/head, nested under id:r1::" + d.repo + "\n" +
		`would open terminal 'wi#7' running the repo setup, then: claude "$(cat '` + d.prompt + `')"`
	if d.err != nil || d.out != want {
		t.Errorf("trusted: %v\n%s\nwant\n%s", d.err, d.out, want)
	}

	d = launchDryRunOf(t, launchSelectorNotFound, "pnpm install", launchUntrusted)
	want = "would fetch pull/7/head and origin/feat, then ensure Orca worktree 'review-wi-7' in repo r1 at origin/feat, then reset to pull/7/head with git hooks off, and mark its mise config untrusted, nested under id:r1::" + d.repo + "\n" +
		`untrusted PR: would skip the repo setup and open terminal 'wi#7' running: env GIT_CONFIG_COUNT=2 GIT_CONFIG_KEY_0=core.hooksPath GIT_CONFIG_VALUE_0=/dev/null GIT_CONFIG_KEY_1=core.fsmonitor GIT_CONFIG_VALUE_1=false claude --setting-sources user "$(cat '` + d.prompt + `')"`
	if d.err != nil || d.out != want {
		t.Errorf("untrusted: %v\n%s\nwant\n%s", d.err, d.out, want)
	}

	d = launchDryRunOf(t, launchSelectorNotFound, "", nil)
	want = "would fetch pull/7/head and origin/feat, then ensure Orca worktree 'review-wi-7' in repo r1 at pull/7/head, nested under id:r1::" + d.repo + "\n" +
		`would open terminal 'wi#7' with no repo setup, running: claude "$(cat '` + d.prompt + `')"`
	if d.err != nil || d.out != want {
		t.Errorf("no setup: %v\n%s\nwant\n%s", d.err, d.out, want)
	}

	// A setup that is nothing but newlines is no setup, as the script's command substitution made it.
	if d = launchDryRunOf(t, launchSelectorNotFound, "\n\n", nil); d.err != nil || !strings.Contains(d.out, "with no repo setup, running: ") {
		t.Errorf("a setup of newlines: %v\n%s", d.err, d.out)
	}
}

func TestTheStackOfADryRunIsNamedAsTheScriptNamedIt(t *testing.T) {
	for _, c := range []struct {
		prs  []string
		base string
		want string
	}{
		// The stack's base is named even when it is the pull request's own base, which the fetch then
		// leaves out.
		{[]string{"8"}, "feat", "would fetch pull/7/head and origin/feat, stack PRs 8 and origin/feat, then"},
		// An empty stack base is no stack base.
		{[]string{"8"}, "", "would fetch pull/7/head and origin/feat, stack PRs 8, then"},
		{nil, "main", "would fetch pull/7/head and origin/feat and origin/main, then"},
	} {
		d := launchDryRunOf(t, launchSelectorNotFound, "", func(req *launchRequest) { req.StackPRs, req.StackBase = c.prs, c.base })
		if d.err != nil || !strings.HasPrefix(d.out, c.want) {
			t.Errorf("%v on %q: %v\n%s", c.prs, c.base, d.err, d.out)
		}
	}
}

func TestTheLoupeStoreOfThisProcessIsHandedToTheAgent(t *testing.T) {
	b := newBox(t)
	root := t.TempDir()
	repo, prompt := filepath.Join(root, "widget"), filepath.Join(root, "wi-7.md")
	writeFile(t, filepath.Join(repo, ".git", "HEAD"), "ref: refs/heads/main\n")
	writeFile(t, prompt, "review\n")
	b.Stand.Add("orca",
		standin.Answer{When: []string{"repo", "show"}, Stdout: orcaOK(`{"repo":{}}`)},
		standin.Answer{When: []string{"worktree", "current"}, Stdout: launchSelectorNotFound},
	)
	req := launchRequest{
		RepoRoot: repo, RepoID: "r1", WorktreeName: "review-wi-7", PR: "7", Base: "feat", Ref: "acme/widget#7",
		Wave: "1", PromptFile: prompt, TabLabel: "wi#7", DryRun: true,
	}
	b.Vars["LOUPE_HOME"] = `/tmp/lo upe's "home"`
	b.Vars["XDG_DATA_HOME"] = "/x/$(id)/data"
	res, err := b.verbs().launchTab(req)
	// The quote in the value stands in double quotes of its own, between the single-quoted parts.
	if want := `running: env LOUPE_HOME='/tmp/lo upe'"'"'s "home"' XDG_DATA_HOME='/x/$(id)/data' claude "$(cat '` + prompt + `')"`; err != nil || !strings.HasSuffix(res.DryRun, want) {
		t.Errorf("both: %v\n%s\nwant the end\n%s", err, res.DryRun, want)
	}
	// A variable that is set and empty is not handed on.
	b.Vars["LOUPE_HOME"] = ""
	res, err = b.verbs().launchTab(req)
	if want := `running: env XDG_DATA_HOME='/x/$(id)/data' claude "$(cat '` + prompt + `')"`; err != nil || !strings.HasSuffix(res.DryRun, want) {
		t.Errorf("one: %v\n%s\nwant the end\n%s", err, res.DryRun, want)
	}
	delete(b.Vars, "XDG_DATA_HOME")
	res, err = b.verbs().launchTab(req)
	if want := `running: claude "$(cat '` + prompt + `')"`; err != nil || !strings.HasSuffix(res.DryRun, want) {
		t.Errorf("none: %v\n%s\nwant the end\n%s", err, res.DryRun, want)
	}
}

func TestTheFlavorOfThisSessionIsHandedToTheAgent(t *testing.T) {
	b := newBox(t)
	root := t.TempDir()
	repo, prompt := filepath.Join(root, "widget"), filepath.Join(root, "wi-7.md")
	writeFile(t, filepath.Join(repo, ".git", "HEAD"), "ref: refs/heads/main\n")
	writeFile(t, prompt, "review\n")
	b.Stand.Add("orca",
		standin.Answer{When: []string{"repo", "show"}, Stdout: orcaOK(`{"repo":{}}`)},
		standin.Answer{When: []string{"worktree", "current"}, Stdout: launchSelectorNotFound},
	)
	req := launchRequest{
		RepoRoot: repo, RepoID: "r1", WorktreeName: "review-wi-7", PR: "7", Base: "feat", Ref: "acme/widget#7",
		Wave: "1", PromptFile: prompt, TabLabel: "wi#7", DryRun: true,
	}
	b.Env.Executable = "/opt/gad fly/bin/gadfly"
	resolved := filepath.Join(b.Env.Settings.Home, ".local", "state", "gadfly", "resolved")
	alone := filepath.Join(b.Vars["XDG_STATE_HOME"], "gadfly", "launch-bin")
	// With a flavor in effect, the agent gets three things: the flavor's folder, this gadfly first on its
	// PATH, and leave to read the folder that holds every resolved folder. --add-dir takes a list, so it
	// stands after the prompt. The folder on PATH holds gadfly alone: the binary's own folder can hold a
	// claude, which would take the place of the terminal's.
	chosen := flavorAt(t, filepath.Join(root, "the team's"), "team")
	b.Vars["GADFLY_FLAVOR"] = chosen
	b.Vars["LOUPE_HOME"] = "/tmp/loupe"
	res, err := b.verbs().launchTab(req)
	want := `running: env LOUPE_HOME='/tmp/loupe' GADFLY_FLAVOR='` + filepath.Join(root, "the team") + `'"'"'s' PATH='` + alone + `':"$PATH" claude "$(cat '` + prompt + `')" --add-dir '` + resolved + `'`
	if err != nil || !strings.HasSuffix(res.DryRun, want) {
		t.Errorf("with a flavor: %v\n%s\nwant the end\n%s", err, res.DryRun, want)
	}
	// An untrusted pull request's agent gets the flavor and the PATH, beside what turns git's hooks off. It
	// gets no added folder: a session can edit a folder that it was given that way, and the resolved
	// folders are what every later review of the flavor reads.
	untrusted := req
	untrusted.Untrusted = true
	delete(b.Vars, "LOUPE_HOME")
	res, err = b.verbs().launchTab(untrusted)
	if err != nil || !strings.Contains(res.DryRun, " GADFLY_FLAVOR='") || !strings.Contains(res.DryRun, " PATH='"+alone+"':") ||
		!strings.HasSuffix(res.DryRun, `claude --setting-sources user "$(cat '`+prompt+`')"`) || strings.Contains(res.DryRun, "--add-dir") {
		t.Errorf("untrusted, with a flavor: %v\n%s", err, res.DryRun)
	}
	// The older variable chooses a flavor too, and the agent is handed the newer one.
	delete(b.Vars, "GADFLY_FLAVOR")
	b.Vars["GADFLY_OVERLAY"] = chosen
	if res, err = b.verbs().launchTab(req); err != nil || !strings.Contains(res.DryRun, "env GADFLY_FLAVOR='") || strings.Contains(res.DryRun, "GADFLY_OVERLAY") {
		t.Errorf("with the older variable: %v\n%s", err, res.DryRun)
	}
	// A session that has the flavor turned off hands that on: the variable, empty, and nothing else. The
	// agent's settings file could otherwise choose a flavor again.
	for _, name := range []string{"GADFLY_FLAVOR", "GADFLY_OVERLAY"} {
		delete(b.Vars, "GADFLY_FLAVOR")
		delete(b.Vars, "GADFLY_OVERLAY")
		b.Vars[name] = ""
		res, err = b.verbs().launchTab(req)
		if want := `running: env GADFLY_FLAVOR='' claude "$(cat '` + prompt + `')"`; err != nil || !strings.HasSuffix(res.DryRun, want) {
			t.Errorf("with %s set and empty: %v\n%s\nwant the end\n%s", name, err, res.DryRun, want)
		}
	}
	// With no flavor and no variable, the command is the script's.
	delete(b.Vars, "GADFLY_FLAVOR")
	delete(b.Vars, "GADFLY_OVERLAY")
	res, err = b.verbs().launchTab(req)
	if want := `running: claude "$(cat '` + prompt + `')"`; err != nil || !strings.HasSuffix(res.DryRun, want) {
		t.Errorf("with no flavor: %v\n%s\nwant the end\n%s", err, res.DryRun, want)
	}
	// A flavor that cannot be used stops the launch, and names its file.
	broken := filepath.Join(root, "broken")
	writeFile(t, filepath.Join(broken, "notes.txt"), "no top file\n")
	b.Vars["GADFLY_FLAVOR"] = broken
	if _, err = b.verbs().launchTab(req); err == nil || !strings.Contains(err.Error(), broken) || !strings.Contains(err.Error(), "gadfly-flavor.md") {
		t.Errorf("with a flavor that has no top file: err = %v", err)
	}
}

func TestTheFolderOnTheAgentsPathHoldsALinkToThisGadflyAndNothingElse(t *testing.T) {
	b := newBox(t)
	dir := filepath.Join(b.Vars["XDG_STATE_HOME"], "gadfly", "launch-bin")
	link := filepath.Join(dir, "gadfly")
	// A dry run names the folder and makes nothing.
	b.Env.Executable = "/opt/gadfly/bin/gadfly"
	if got := b.verbs().gadflyAlone(true); got != dir || exists(dir) {
		t.Errorf("a dry run: %q, and the folder is there: %v", got, exists(dir))
	}
	// A launch makes the folder with one link, to the binary that runs.
	if got := b.verbs().gadflyAlone(false); got != dir {
		t.Fatalf("the folder = %q, want %q", got, dir)
	}
	entries, err := os.ReadDir(dir)
	target, linkErr := os.Readlink(link)
	if err != nil || len(entries) != 1 || linkErr != nil || target != "/opt/gadfly/bin/gadfly" {
		t.Errorf("the folder holds %v (%v), and the link names %q (%v)", entries, err, target, linkErr)
	}
	// A second launch leaves it as it is, and a gadfly at another path takes the link over.
	if got := b.verbs().gadflyAlone(false); got != dir {
		t.Errorf("the second launch: %q", got)
	}
	b.Env.Executable = "/opt/gadfly/4.1.0/gadfly"
	if got := b.verbs().gadflyAlone(false); got != dir {
		t.Errorf("after the binary moved: %q", got)
	}
	if target, _ := os.Readlink(link); target != "/opt/gadfly/4.1.0/gadfly" {
		t.Errorf("the link names %q", target)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("the folder holds %v, want the one link", entries)
	}
	// A gadfly that was started through the link leaves it as it is: a link to that path would name itself.
	b.Env.Executable = link
	if got := b.verbs().gadflyAlone(false); got != dir {
		t.Errorf("started through the link: %q", got)
	}
	if target, _ := os.Readlink(link); target != "/opt/gadfly/4.1.0/gadfly" {
		t.Errorf("started through the link, the link names %q", target)
	}
	// With no full path of the binary there is nothing to link to, and the agent keeps its own PATH.
	b.Env.Executable = "gadfly"
	if got := b.verbs().gadflyAlone(false); got != "" {
		t.Errorf("with no full path: %q", got)
	}
}

func TestABadValueIsRefusedWithTheScriptsLineBeforeOrcaIsAsked(t *testing.T) {
	for _, c := range []struct {
		name   string
		change func(req *launchRequest)
		want   string
	}{
		{"no repo root", func(req *launchRequest) { req.RepoRoot = "" }, "--repo-root is required"},
		{"no repo id", func(req *launchRequest) { req.RepoID = "" }, "--repo-id is required"},
		{"no worktree name", func(req *launchRequest) { req.WorktreeName = "" }, "--worktree-name is required"},
		{"no number", func(req *launchRequest) { req.PR = "" }, "--pr is required"},
		{"no base", func(req *launchRequest) { req.Base = "" }, "--base is required"},
		{"no ref", func(req *launchRequest) { req.Ref = "" }, "--ref is required"},
		{"no wave", func(req *launchRequest) { req.Wave = "" }, "--wave is required"},
		{"no prompt file", func(req *launchRequest) { req.PromptFile = "" }, "--prompt-file is required"},
		{"no tab label", func(req *launchRequest) { req.TabLabel = "" }, "--tab-label is required"},
		// The first value that is missing is the one that is named.
		{"two missing", func(req *launchRequest) { req.Base, req.RepoID = "", "" }, "--repo-id is required"},
		{"a wave that is no number", func(req *launchRequest) { req.Wave = "x" }, "--wave must be a whole number, got: x"},
		{"a wave with a fraction", func(req *launchRequest) { req.Wave = "1.5" }, "--wave must be a whole number, got: 1.5"},
		{"a wave below zero", func(req *launchRequest) { req.Wave = "-1" }, "--wave must be a whole number, got: -1"},
		{"a wave too large for a number", func(req *launchRequest) { req.Wave = "99999999999999999999" }, "--wave must be a whole number, got: 99999999999999999999"},
		{"a stacked number with a letter", func(req *launchRequest) { req.StackPRs = []string{"8", "9a"} }, "--stack-pr must be a PR number, got: 9a"},
		{"a stacked number with a sign", func(req *launchRequest) { req.StackPRs = []string{"+8"} }, "--stack-pr must be a PR number, got: +8"},
		{"a stacked number with a space", func(req *launchRequest) { req.StackPRs = []string{" 8"} }, "--stack-pr must be a PR number, got:  8"},
		{"an empty stacked number", func(req *launchRequest) { req.StackPRs = []string{""} }, "--stack-pr must be a PR number, got: "},
		// Digits of another script than ASCII are no number.
		{"a stacked number in wide digits", func(req *launchRequest) { req.StackPRs = []string{"\uff18"} }, "--stack-pr must be a PR number, got: \uff18"},
		// The script refused a stacked number while it read its arguments, before it missed a value.
		{"a bad stacked number and a missing value", func(req *launchRequest) { req.StackPRs, req.RepoRoot = []string{"x"}, "" }, "--stack-pr must be a PR number, got: x"},
	} {
		d := launchDryRunOf(t, launchSelectorNotFound, "pnpm install", c.change)
		if got := failureOf(t, d.err); got != c.want {
			t.Errorf("%s: line = %q, want %q", c.name, got, c.want)
		}
		if calls := d.b.Stand.Calls("orca"); len(calls) != 0 {
			t.Errorf("%s: orca was asked %v", c.name, calls)
		}
	}
}

func TestAMissingPromptFileStopsTheLaunch(t *testing.T) {
	var gone string
	d := launchDryRunOf(t, launchSelectorNotFound, "pnpm install", func(req *launchRequest) {
		gone = filepath.Join(filepath.Dir(req.PromptFile), "none.md")
		req.PromptFile = gone
	})
	if got, want := failureOf(t, d.err), "no prompt file at "+gone; got != want {
		t.Errorf("line = %q, want %q", got, want)
	}
	// A prompt file that this user cannot read is no prompt file either.
	if os.Getuid() != 0 {
		d = launchDryRunOf(t, launchSelectorNotFound, "pnpm install", func(req *launchRequest) {
			if err := os.Chmod(req.PromptFile, 0o000); err != nil {
				t.Fatal(err)
			}
		})
		if got, want := failureOf(t, d.err), "no prompt file at "+d.prompt; got != want {
			t.Errorf("line = %q, want %q", got, want)
		}
	}
	if calls := d.b.Stand.Calls("orca"); len(calls) != 0 {
		t.Errorf("orca was asked %v", calls)
	}
}

func TestAFolderThatIsNoRepositoryStopsTheLaunch(t *testing.T) {
	var bare string
	d := launchDryRunOf(t, launchSelectorNotFound, "pnpm install", func(req *launchRequest) {
		bare = filepath.Join(filepath.Dir(req.RepoRoot), "not-a-clone")
		if err := os.MkdirAll(bare, 0o755); err != nil {
			t.Fatal(err)
		}
		req.RepoRoot = bare
	})
	if got, want := failureOf(t, d.err), bare+" is not a git checkout"; got != want {
		t.Errorf("line = %q, want %q", got, want)
	}
	if calls := d.b.Stand.Calls("orca"); len(calls) != 0 {
		t.Errorf("orca was asked %v", calls)
	}
	// A folder that is not there is no repository either.
	d = launchDryRunOf(t, launchSelectorNotFound, "pnpm install", func(req *launchRequest) { req.RepoRoot += "-gone" })
	if got, want := failureOf(t, d.err), d.repo+"-gone is not a git checkout"; got != want {
		t.Errorf("line = %q, want %q", got, want)
	}
	// A worktree is a checkout too: it has a file where a clone has a folder.
	d = launchDryRunOf(t, launchSelectorNotFound, "pnpm install", func(req *launchRequest) {
		tree := filepath.Join(filepath.Dir(req.RepoRoot), "a-worktree")
		writeFile(t, filepath.Join(tree, ".git"), "gitdir: /somewhere/else\n")
		req.RepoRoot = tree
	})
	if d.err != nil {
		t.Errorf("a worktree was refused: %v", d.err)
	}
}

func TestAMachineWithNoOrcaStopsTheLaunch(t *testing.T) {
	b := newBox(t)
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "widget", ".git", "HEAD"), "ref: refs/heads/main\n")
	writeFile(t, filepath.Join(root, "wi-7.md"), "review\n")
	_, err := b.verbs().launchTab(launchRequest{
		RepoRoot: filepath.Join(root, "widget"), RepoID: "r1", WorktreeName: "review-wi-7", PR: "7", Base: "feat",
		Ref: "acme/widget#7", Wave: "1", PromptFile: filepath.Join(root, "wi-7.md"), TabLabel: "wi#7", DryRun: true,
	})
	if got, want := failureOf(t, err), "the orca CLI is not on PATH"; got != want {
		t.Errorf("line = %q, want %q", got, want)
	}
}

func TestAnOrcaThatHangsStopsTheLaunchInTheWordsOfEveryOtherRead(t *testing.T) {
	hint := "s — check `orca status`, restart Orca if it is wedged, or raise REVIEW_BATCH_ORCA_TIMEOUT_S"
	for _, c := range []struct {
		hangs []string
		// limit is the time that a call to Orca gets, in seconds. In the second case a call that does not
		// hang has to answer inside it, and a stand-in is an sh program that can take a while on a busy
		// machine, so that limit is a long one.
		limit string
		want  string
	}{
		{[]string{"worktree", "current"}, "0.2", "orca worktree current did not answer within 0.2" + hint},
		{[]string{"repo", "show"}, "3", "orca repo show --repo id:r1 did not answer within 3" + hint},
	} {
		b := newBox(t)
		b.Vars["REVIEW_BATCH_ORCA_TIMEOUT_S"] = c.limit
		root := t.TempDir()
		writeFile(t, filepath.Join(root, "widget", ".git", "HEAD"), "ref: refs/heads/main\n")
		writeFile(t, filepath.Join(root, "wi-7.md"), "review\n")
		b.Stand.Add("orca",
			standin.Answer{When: c.hangs, Run: "/bin/sleep 30"},
			standin.Answer{When: []string{"worktree", "current"}, Stdout: launchSelectorNotFound},
		)
		_, err := b.verbs().launchTab(launchRequest{
			RepoRoot: filepath.Join(root, "widget"), RepoID: "r1", WorktreeName: "review-wi-7", PR: "7", Base: "feat",
			Ref: "acme/widget#7", Wave: "1", PromptFile: filepath.Join(root, "wi-7.md"), TabLabel: "wi#7", DryRun: true,
		})
		if got := failureOf(t, err); got != c.want {
			t.Errorf("%v hangs: line = %q, want %q", c.hangs, got, c.want)
		}
	}
}

func TestARefusalFromOrcaStopsTheLaunchWithOrcasMessage(t *testing.T) {
	// The refusal of `repo show`, as Orca prints one: JSON on stdout, with a status that is not 0 or with 0.
	for _, status := range []int{0, 1} {
		b := newBox(t)
		root := t.TempDir()
		writeFile(t, filepath.Join(root, "widget", ".git", "HEAD"), "ref: refs/heads/main\n")
		writeFile(t, filepath.Join(root, "wi-7.md"), "review\n")
		b.Stand.Add("orca",
			standin.Answer{When: []string{"repo", "show"}, Stdout: orcaRefusal("repo_not_found", "No such repo"), Status: status},
			standin.Answer{When: []string{"worktree", "current"}, Stdout: launchSelectorNotFound},
		)
		_, err := b.verbs().launchTab(launchRequest{
			RepoRoot: filepath.Join(root, "widget"), RepoID: "r1", WorktreeName: "review-wi-7", PR: "7", Base: "feat",
			Ref: "acme/widget#7", Wave: "1", PromptFile: filepath.Join(root, "wi-7.md"), TabLabel: "wi#7", DryRun: true,
		})
		if got, want := failureOf(t, err), "orca repo show failed: No such repo"; got != want {
			t.Errorf("status %d: line = %q, want %q", status, got, want)
		}
	}
	// A refusal of `worktree current` with no message is reported whole, as the script reported it.
	whole := `{"ok":false,"error":{"code":"other"}}`
	d := launchDryRunOf(t, whole+"\n", "pnpm install", nil)
	if got, want := failureOf(t, d.err), "orca worktree current failed: "+whole; got != want {
		t.Errorf("line = %q, want %q", got, want)
	}
	// An answer that Orca calls a success, and that names no worktree, is no answer to the question.
	d = launchDryRunOf(t, orcaOK(`{}`), "pnpm install", nil)
	if got, want := failureOf(t, d.err), "orca worktree current failed: the answer names no worktree"; got != want {
		t.Errorf("line = %q, want %q", got, want)
	}
}

func TestAnAnswerThatIsNotJSONStopsTheLaunch(t *testing.T) {
	d := launchDryRunOf(t, "this is not json\n", "pnpm install", nil)
	if got, want := failureOf(t, d.err), "orca worktree current failed: unparseable JSON ("; !strings.HasPrefix(got, want) {
		t.Errorf("line = %q, want it to start %q", got, want)
	}

	b := newBox(t)
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "widget", ".git", "HEAD"), "ref: refs/heads/main\n")
	writeFile(t, filepath.Join(root, "wi-7.md"), "review\n")
	b.Stand.Add("orca",
		standin.Answer{When: []string{"repo", "show"}, Stdout: "garbage out\n"},
		standin.Answer{When: []string{"worktree", "current"}, Stdout: launchSelectorNotFound},
	)
	_, err := b.verbs().launchTab(launchRequest{
		RepoRoot: filepath.Join(root, "widget"), RepoID: "r1", WorktreeName: "review-wi-7", PR: "7", Base: "feat",
		Ref: "acme/widget#7", Wave: "1", PromptFile: filepath.Join(root, "wi-7.md"), TabLabel: "wi#7", DryRun: true,
	})
	if got, want := failureOf(t, err), "orca repo show failed: unparseable JSON ("; !strings.HasPrefix(got, want) {
		t.Errorf("line = %q, want it to start %q", got, want)
	}
	// Nothing of the broken answer is printed beside the failure.
	if b.Err.Len() != 0 || b.Out.Len() != 0 {
		t.Errorf("printed %q and %q", b.Out, b.Err)
	}
}

// launchRig is the machine of a test that launches for real: a bare origin that holds the base branch feat
// and the head of pull request 7, a clone of it that Orca knows as r1, and a stand-in orca whose `worktree
// create` makes a real git worktree of the clone. The clone was made before the base branch and the pull
// request existed, so that only the launch's own fetch can bring them.
type launchRig struct {
	t *testing.T
	b *box
	// root holds everything. seed is the clone that the test's own commits are made in, and repo is the
	// clone that the launch is given.
	root string
	seed string
	repo string
	// trees is the folder that the stand-in orca makes worktrees in, and name is the review worktree's name.
	// branch is the branch that the stand-in makes for it, where that is not the name itself.
	trees  string
	name   string
	branch string
	// prompt is the prompt file, and setup the repository's setup script that the stand-in orca reports.
	prompt string
	setup  string
	// base is the commit of origin's feat, and head the commit of the pull request's head.
	base string
	head string
}

// launchNames names the folders of a rig, for a test whose paths hold characters that a shell reads.
type launchNames struct {
	clone  string
	trees  string
	prompt string
}

func launchRigNew(t *testing.T, keep ...string) *launchRig {
	t.Helper()
	return launchRigNamed(t, launchNames{clone: "widget", trees: "worktrees", prompt: "prompts"}, keep...)
}

func launchRigNamed(t *testing.T, names launchNames, keep ...string) *launchRig {
	t.Helper()
	// No setting of the person who runs the test may reach the git that the launch starts.
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_SYSTEM", "/dev/null")
	b := newBox(t, keep...)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	g := &launchRig{
		t: t, b: b, root: root, seed: filepath.Join(root, "seed"), repo: filepath.Join(root, names.clone),
		trees: filepath.Join(root, names.trees), name: "review-wi-7", prompt: filepath.Join(root, names.prompt, "wi-7.md"),
	}
	g.base, g.head = launchReposInto(t, root)
	if names.clone != "widget" {
		if err := os.Rename(filepath.Join(root, "widget"), g.repo); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(g.trees, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, g.prompt, "review acme/widget#7\n")
	return g
}

// launchRepos holds the three repositories that every rig starts from, as their files: origin.git, the clone
// seed that a test's own commits are made in, and the clone widget that the launch is given. git makes them
// once for the whole run of the tests, and each rig then gets a copy of its own, which costs less than
// making them with git for every rig. Each clone names its origin by a relative path, so that a copy finds
// its own origin.
var launchRepos struct {
	once  sync.Once
	files []launchRepoFile
	// base is the commit of origin's feat, and head the commit of the head of pull request 7.
	base string
	head string
}

// launchRepoFile is one file or folder of launchRepos, by its path under the rig's folder.
type launchRepoFile struct {
	path string
	mode fs.FileMode
	text []byte
}

// launchReposInto writes a copy of the three repositories into a rig's folder, and returns the base and the
// head. The seed is on the pull request's branch, pr7.
func launchReposInto(t *testing.T, root string) (base, head string) {
	t.Helper()
	launchRepos.once.Do(func() { launchReposMake(t) })
	if len(launchRepos.files) == 0 {
		t.Fatal("the repositories of the rig could not be made")
	}
	for _, file := range launchRepos.files {
		path := filepath.Join(root, file.path)
		if file.mode.IsDir() {
			err := os.MkdirAll(path, 0o755)
			if err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.WriteFile(path, file.text, file.mode.Perm()); err != nil {
			t.Fatal(err)
		}
	}
	return launchRepos.base, launchRepos.head
}

// launchReposMake makes the three repositories with git, in a folder of the test that asks first, and reads
// them into launchRepos. The clone widget is made before the base branch and the pull request exist.
func launchReposMake(t *testing.T) {
	t.Helper()
	root := t.TempDir()
	git(t, root, "init", "-q", "--bare", "-b", "main", "origin.git")
	seed := gitRepo(t, root, "seed", "../origin.git")
	writeFile(t, filepath.Join(seed, "mise.lock"), "lock 1\n")
	writeFile(t, filepath.Join(seed, "tools", "mise.local.lock"), "local lock 1\n")
	git(t, seed, "add", "-A")
	git(t, seed, "commit", "-q", "-m", "the lock files")
	git(t, seed, "push", "-q", "origin", "main")
	git(t, root, "clone", "-q", "origin.git", "widget")
	git(t, filepath.Join(root, "widget"), "remote", "set-url", "origin", "../origin.git")

	git(t, seed, "checkout", "-q", "-b", "feat")
	writeFile(t, filepath.Join(seed, "base.txt"), "from the base\n")
	git(t, seed, "add", "-A")
	git(t, seed, "commit", "-q", "-m", "the base")
	base := git(t, seed, "rev-parse", "HEAD")
	git(t, seed, "checkout", "-q", "-b", "pr7")
	writeFile(t, filepath.Join(seed, "pr-only.txt"), "from the pull request\n")
	git(t, seed, "add", "-A")
	git(t, seed, "commit", "-q", "-m", "the pull request")
	head := git(t, seed, "rev-parse", "HEAD")
	git(t, seed, "push", "-q", "origin", "feat", "pr7:refs/pull/7/head")

	var files []launchRepoFile
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || path == root {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		file := launchRepoFile{mode: info.Mode()}
		if file.path, err = filepath.Rel(root, path); err != nil {
			return err
		}
		if !entry.IsDir() {
			if file.text, err = os.ReadFile(path); err != nil {
				return err
			}
		}
		files = append(files, file)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	launchRepos.files, launchRepos.base, launchRepos.head = files, base, head
}

// push commits files on the pull request's branch, pushes it as the head of pull request 7, and returns the
// new head.
func (g *launchRig) push(files map[string]string) string {
	g.t.Helper()
	for name, text := range files {
		writeFile(g.t, filepath.Join(g.seed, name), text)
	}
	git(g.t, g.seed, "add", "-A")
	git(g.t, g.seed, "commit", "-q", "-m", "a commit of the pull request")
	git(g.t, g.seed, "push", "-q", "-f", "origin", "pr7:refs/pull/7/head")
	return git(g.t, g.seed, "rev-parse", "HEAD")
}

// worktree is the folder of the review's worktree, and id is Orca's id for it.
func (g *launchRig) worktree() string { return filepath.Join(g.trees, g.name) }
func (g *launchRig) id() string       { return "r1::" + g.worktree() }

// listed is Orca's answer to `worktree list` once the review's worktree exists.
func (g *launchRig) listed() standin.Answer {
	return standin.Answer{When: []string{"worktree", "list"}, Stdout: orcaOK(launchJSON(g.t, obj{"worktrees": []obj{
		{"id": "r1::" + g.repo, "path": g.repo},
		{"id": g.id(), "path": g.worktree()},
	}}))}
}

// createRun is what the stand-in orca does for `worktree create`. Orca creates the worktree with git, on a
// branch that it makes for the name, at the base that it was given.
func (g *launchRig) createRun() string {
	branch := `"$name"`
	if g.branch != "" {
		branch = shQuote(g.branch)
	}
	return `base=
name=
while [ $# -gt 0 ]; do
  case "$1" in
    --base-branch) base=$2 ;;
    --name) name=$2 ;;
  esac
  shift
done
exec git -C ` + shQuote(g.repo) + ` worktree add -q -b ` + branch + ` ` + shQuote(g.trees) + `/"$name" "$base" >&2
`
}

// second adds pull request 8 to the origin, on the same base as pull request 7, with a prompt file of its
// own, and returns its head. It is called after orca, so that the stand-in answers the launch of pull request
// 8 after the launch of pull request 7: its worktree is review-wi-8, and its terminal is term_agent2 in the
// pane tab2:leaf2.
func (g *launchRig) second() (head string) {
	g.t.Helper()
	git(g.t, g.seed, "checkout", "-q", "-b", "pr8", "feat")
	writeFile(g.t, filepath.Join(g.seed, "eight.txt"), "from pull request 8\n")
	git(g.t, g.seed, "add", "-A")
	git(g.t, g.seed, "commit", "-q", "-m", "pull request 8")
	head = git(g.t, g.seed, "rev-parse", "HEAD")
	git(g.t, g.seed, "push", "-q", "origin", "pr8:refs/pull/8/head")
	git(g.t, g.seed, "checkout", "-q", "pr7")
	writeFile(g.t, filepath.Join(filepath.Dir(g.prompt), "wi-8.md"), "review acme/widget#8\n")
	tree := filepath.Join(g.trees, "review-wi-8")
	g.b.Stand.Add("orca",
		standin.Answer{When: []string{"worktree", "create"}, Stdout: orcaOK(launchJSON(g.t, obj{"worktree": obj{"id": "r1::" + tree, "path": tree}})), Run: g.createRun()},
		standin.Answer{When: []string{"terminal", "create"}, Stdout: orcaOK(`{"terminal":{"handle":"term_agent2"}}`)},
		standin.Answer{When: []string{"terminal", "show"}, Stdout: orcaOK(`{"terminal":{"tabId":"tab2","leafId":"leaf2"}}`)},
	)
	return head
}

// entry is the entry of a plan's launch list for a pull request of the rig, in wave 1 and trusted.
func (g *launchRig) entry(number int, head string) obj {
	n := strconv.Itoa(number)
	return obj{
		"ref": "acme/widget#" + n, "repo": "acme/widget", "repoRoot": g.repo, "repoId": "r1", "number": number,
		"trusted": true, "trustReason": nil, "headRefName": "pr" + n, "baseRefName": "feat", "headSha": head,
		"worktreeName": "review-wi-" + n, "tabLabel": "wi#" + n,
		"lineage": []obj{{"number": number, "head": "pr" + n, "base": "feat"}}, "descendants": []obj{}, "wave": 1,
	}
}

// orca writes the stand-in orca: the answers of first, and after them an answer to each call of a launch into
// a new worktree. The launch was started from no worktree, and the terminal that it creates is term_agent in
// the pane tab1:leaf1.
func (g *launchRig) orca(first ...standin.Answer) {
	g.t.Helper()
	g.b.Stand.Add("orca", append(first,
		standin.Answer{When: []string{"worktree", "current"}, Stdout: launchSelectorNotFound, Status: 1},
		standin.Answer{When: []string{"repo", "show"}, Stdout: orcaOK(launchJSON(g.t, obj{"repo": obj{"path": g.repo, "hookSettings": obj{"scripts": obj{"setup": g.setup}}}}))},
		standin.Answer{When: []string{"worktree", "list"}, Stdout: orcaOK(launchJSON(g.t, obj{"worktrees": []obj{{"id": "r1::" + g.repo, "path": g.repo}}}))},
		standin.Answer{When: []string{"worktree", "create"}, Stdout: orcaOK(launchJSON(g.t, obj{"worktree": obj{"id": g.id(), "path": g.worktree()}})), Run: g.createRun()},
		standin.Answer{When: []string{"terminal", "list"}, Stdout: orcaOK(`{"terminals":[{"handle":"term_shell"}]}`)},
		standin.Answer{When: []string{"worktree", "set"}, Stdout: orcaOK(`{}`)},
		standin.Answer{When: []string{"terminal", "create"}, Stdout: orcaOK(`{"terminal":{"handle":"term_agent"}}`)},
		standin.Answer{When: []string{"terminal", "show"}, Stdout: orcaOK(`{"terminal":{"tabId":"tab1","leafId":"leaf1"}}`)},
		standin.Answer{When: []string{"terminal", "close"}, Stdout: orcaOK(`{}`)},
	)...)
}

// request is the launch of pull request 7 of acme/widget, in wave 1.
func (g *launchRig) request() launchRequest {
	return launchRequest{
		RepoRoot: g.repo, RepoID: "r1", WorktreeName: g.name, PR: "7", Base: "feat", Ref: "acme/widget#7",
		Wave: "1", PromptFile: g.prompt, TabLabel: "wi#7",
	}
}

// record is what a launch of request returns.
func (g *launchRig) record() launchRecord {
	return launchRecord{
		Ref: "acme/widget#7", Wave: 1, TerminalHandle: "term_agent", PaneKey: "tab1:leaf1", LaunchedAt: "2026-08-28T12:00:00Z",
		WorktreeID: g.id(), Worktree: g.worktree(), TabLabel: "wi#7",
	}
}

// launch launches a request, and stops the test when the launch fails.
func (g *launchRig) launch(req launchRequest) launchRecord {
	g.t.Helper()
	res, err := g.b.verbs().launchTab(req)
	if err != nil {
		g.t.Fatalf("the launch failed: %v\nstderr: %s", err, g.b.Err)
	}
	return res.Record
}

// launchCalls returns the calls to the stand-in orca, each as its words with a space between them.
func launchCalls(b *box) []string {
	var calls []string
	for _, call := range b.Stand.Calls("orca") {
		calls = append(calls, strings.Join(call, " "))
	}
	return calls
}

// launchCallNames returns the first two words of each call to the stand-in orca.
func launchCallNames(b *box) []string {
	var names []string
	for _, call := range b.Stand.Calls("orca") {
		names = append(names, strings.Join(call[:min(2, len(call))], " "))
	}
	return names
}

// command returns the terminal's command of the last launch, as the stand-in orca was given it.
func (g *launchRig) command() string {
	g.t.Helper()
	calls := g.b.Stand.Calls("orca")
	for i := len(calls) - 1; i >= 0; i-- {
		if len(calls[i]) < 2 || calls[i][0] != "terminal" || calls[i][1] != "create" {
			continue
		}
		for j, arg := range calls[i] {
			if arg == "--command" && j+1 < len(calls[i]) {
				return calls[i][j+1]
			}
		}
	}
	g.t.Fatal("no terminal was created")
	return ""
}

// shell runs a terminal's command as Orca's terminal does: by a shell, in the review's worktree. The shell
// finds the stand-ins and nothing else, and reads no file of the person who runs the test.
func (g *launchRig) shell(shell, command string) (string, error) {
	g.t.Helper()
	home := g.t.TempDir()
	cmd := exec.Command(shell, "-c", command)
	cmd.Dir = g.worktree()
	cmd.Env = []string{"PATH=" + g.b.Stand.Path(), "HOME=" + home, "ZDOTDIR=" + home, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null"}
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// marks returns each tracked mise lock file of the review's worktree with its mark before it, as `git
// ls-files -v` prints them: H for a file that git watches, and S for one that carries skip-worktree.
func (g *launchRig) marks() []string {
	g.t.Helper()
	cmd := exec.Command("git", "-C", g.worktree(), "ls-files", "-v", "-z", "--", "mise*.lock", ":(glob)**/mise*.lock")
	out, err := cmd.Output()
	if err != nil {
		g.t.Fatal(err)
	}
	return strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
}

// hooks plants git hooks in the clone, which its worktrees share. Each one adds a line to the log that the
// rig returns: its name, and whether the file that only the pull request has was in the tree that it ran in.
// git runs a hook in the top folder of the tree that its command works on.
func (g *launchRig) hooks(names ...string) (log string) {
	g.t.Helper()
	log = filepath.Join(g.root, "hooks.log")
	for _, name := range names {
		text := "#!/bin/sh\nif [ -e pr-only.txt ]; then\n" +
			"  echo '" + name + ": the pull request is in the tree' >> " + shQuote(log) + "\nelse\n" +
			"  echo '" + name + ": clean' >> " + shQuote(log) + "\nfi\n"
		path := filepath.Join(g.repo, ".git", "hooks", name)
		writeFile(g.t, path, text)
		if err := os.Chmod(path, 0o755); err != nil {
			g.t.Fatal(err)
		}
	}
	return log
}

// launchLog returns the lines of a log that hooks or a stand-in wrote, or none when nothing wrote it.
func launchLog(t *testing.T, path string) []string {
	t.Helper()
	text, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSuffix(string(text), "\n"), "\n")
}

func TestATrustedLaunchEndsAtThePullRequestsHead(t *testing.T) {
	g := launchRigNew(t)
	g.setup = "pnpm install\n"
	g.b.Vars["TMPDIR"] = t.TempDir()
	g.orca()
	// A mise on PATH is not asked about a trusted pull request.
	g.b.Stand.Add("mise", standin.Answer{})

	rec := g.launch(g.request())
	if want := g.record(); !reflect.DeepEqual(rec, want) {
		t.Errorf("record = %+v\nwant     %+v", rec, want)
	}
	// The worktree is at the pull request's head, which only the fetch could bring, and so is the base.
	if at := git(t, g.worktree(), "rev-parse", "HEAD"); at != g.head {
		t.Errorf("the worktree is at %s, want the head %s", at, g.head)
	}
	if got := git(t, g.repo, "rev-parse", "refs/review-batch/pr7", "refs/remotes/origin/feat"); got != g.head+"\n"+g.base {
		t.Errorf("the fetched refs are %q, want %q and %q", got, g.head, g.base)
	}
	if on := git(t, g.worktree(), "rev-parse", "--abbrev-ref", "HEAD"); on != "review-wi-7" {
		t.Errorf("the worktree is on %q", on)
	}

	// The setup's text is in a new file that only this user reads, under TMPDIR.
	command := g.command()
	found := regexp.MustCompile(` bash '([^']+)' `).FindStringSubmatch(command)
	if found == nil {
		t.Fatalf("the command names no setup file: %s", command)
	}
	setupFile := found[1]
	if dir, name := filepath.Split(setupFile); filepath.Clean(dir) != g.b.Vars["TMPDIR"] || !strings.HasPrefix(name, "review-batch-setup-review-wi-7.") {
		t.Errorf("the setup file is %s", setupFile)
	}
	if info, err := os.Stat(setupFile); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the setup file: %v, %v", info, err)
	}
	if text := readFile(t, setupFile); text != "pnpm install\n" {
		t.Errorf("the setup file holds %q", text)
	}

	// The terminal's command is the script's, with each value in single quotes.
	wantCommand := "{ env ORCA_ROOT_PATH='" + g.repo + "' ORCA_WORKTREE_PATH='" + g.worktree() + "' ORCA_WORKSPACE_NAME='review-wi-7'" +
		" CONDUCTOR_ROOT_PATH='" + g.repo + "' GHOSTX_ROOT_PATH='" + g.repo + "' bash '" + setupFile + "'" +
		` || { echo "review-batch: setup failed (exit $?)"; false; }; }` +
		" && git -c core.hooksPath=/dev/null -c core.fsmonitor=false update-index --skip-worktree -- 'mise.lock' 'tools/mise.local.lock'" +
		` && claude "$(cat '` + g.prompt + `')"`
	if command != wantCommand {
		t.Errorf("the command is\n%s\nwant\n%s", command, wantCommand)
	}
	t.Logf("the terminal's command of a trusted launch:\n%s", command)

	// The calls are the script's, in its order, each with its flags in the script's order.
	parent := "id:r1::" + g.repo
	wantCalls := []string{
		"worktree current --json",
		"repo show --repo id:r1 --json",
		"worktree list --repo id:r1 --json",
		"worktree create --repo id:r1 --name review-wi-7 --base-branch refs/review-batch/pr7 --parent-worktree " + parent + " --setup skip --json",
		"terminal list --worktree id:" + g.id() + " --json",
		"worktree set --worktree id:" + g.id() + " --display-name wi#7 review --workspace-status in-review --comment acme/widget#7 --parent-worktree " + parent + " --json",
		"terminal create --worktree id:" + g.id() + " --title wi#7 --command " + command + " --json",
		"terminal show --terminal term_agent --json",
		"terminal close --terminal term_shell --json",
	}
	if calls := launchCalls(g.b); !reflect.DeepEqual(calls, wantCalls) {
		t.Errorf("the calls were\n%s\nwant\n%s", strings.Join(calls, "\n"), strings.Join(wantCalls, "\n"))
	}
	if calls := g.b.Stand.Calls("mise"); len(calls) != 0 {
		t.Errorf("mise was asked %v", calls)
	}
	if g.b.Err.Len() != 0 || g.b.Out.Len() != 0 {
		t.Errorf("the launch printed %q and %q", g.b.Out, g.b.Err)
	}
}

func TestAnUntrustedLaunchRunsNoHookWhileTheTreeHoldsThePullRequestsFiles(t *testing.T) {
	g := launchRigNew(t)
	// The repository has a setup, which an untrusted pull request must not run.
	g.setup = "pnpm install"
	g.b.Vars["TMPDIR"] = t.TempDir()
	g.orca()
	log := g.hooks("post-checkout", "reference-transaction", "post-index-change")
	if _, err := exec.LookPath("mise"); err == nil {
		t.Fatal("this test is of a machine with no mise")
	}

	req := g.request()
	req.Untrusted = true
	rec := g.launch(req)
	if want := g.record(); !reflect.DeepEqual(rec, want) {
		t.Errorf("record = %+v\nwant     %+v", rec, want)
	}
	// The tree did move to the pull request's head, with the pull request's own file in it.
	if at := git(t, g.worktree(), "rev-parse", "HEAD"); at != g.head || !exists(filepath.Join(g.worktree(), "pr-only.txt")) {
		t.Errorf("the worktree is at %s, want the head %s with the pull request's file", at, g.head)
	}
	// The hooks ran while the worktree was made at the base, and none ran once the pull request's files were
	// in the tree.
	lines := launchLog(t, log)
	t.Logf("the hooks of the untrusted launch recorded %q", lines)
	if !strings.Contains(strings.Join(lines, "\n"), "post-checkout: clean") {
		t.Errorf("the hooks were not on while the worktree was made: %q", lines)
	}
	for _, line := range lines {
		if !strings.HasSuffix(line, ": clean") {
			t.Errorf("a hook ran with the pull request's files in the tree: %q", line)
		}
	}

	// The worktree was made at the base, the setup is not in the command and was written nowhere, and claude
	// reads the user's settings alone.
	if calls := launchCalls(g.b); len(calls) < 4 || calls[3] != "worktree create --repo id:r1 --name review-wi-7 --base-branch refs/remotes/origin/feat --parent-worktree id:r1::"+g.repo+" --setup skip --json" {
		t.Errorf("the calls were\n%s", strings.Join(calls, "\n"))
	}
	// The command holds no name of a file of the pull request: the lock files were marked from here, with
	// hooks off, and not by the terminal. And git's hooks are off for the agent and for all that it starts.
	wantCommand := "env GIT_CONFIG_COUNT=2 GIT_CONFIG_KEY_0=core.hooksPath GIT_CONFIG_VALUE_0=/dev/null GIT_CONFIG_KEY_1=core.fsmonitor GIT_CONFIG_VALUE_1=false " +
		`claude --setting-sources user "$(cat '` + g.prompt + `')"`
	if command := g.command(); command != wantCommand {
		t.Errorf("the command is\n%s\nwant\n%s", command, wantCommand)
	}
	if marks := g.marks(); !reflect.DeepEqual(marks, []string{"S mise.lock", "S tools/mise.local.lock"}) {
		t.Errorf("the lock files of an untrusted launch are %q, want both marked before the terminal starts", marks)
	}
	t.Logf("the terminal's command of an untrusted launch:\n%s", wantCommand)
	if left, err := os.ReadDir(g.b.Vars["TMPDIR"]); err != nil || len(left) != 0 {
		t.Errorf("a setup file was written: %v, %v", left, err)
	}

	// The same hooks do see the file in a trusted launch, whose worktree is made at the head. So the log
	// above held no such line because no hook ran, and not because the hooks cannot tell.
	trusted := launchRigNew(t)
	trusted.orca()
	log = trusted.hooks("post-checkout", "reference-transaction", "post-index-change")
	trusted.launch(trusted.request())
	if lines := launchLog(t, log); !strings.Contains(strings.Join(lines, "\n"), "post-checkout: the pull request is in the tree") {
		t.Errorf("the hooks of a trusted launch recorded %q", lines)
	}
}

func TestAnUntrustedLaunchMarksItsMiseConfigUntrustedBeforeAndAfterTheMove(t *testing.T) {
	g := launchRigNew(t)
	g.orca()
	// The stand-in mise records where the tree was at each call.
	log := filepath.Join(g.root, "mise.log")
	g.b.Stand.Add("mise", standin.Answer{Run: `git -C "$4" rev-parse HEAD >> ` + shQuote(log)})

	req := g.request()
	req.Untrusted = true
	g.launch(req)
	want := [][]string{{"trust", "--untrust", "-q", g.worktree()}, {"trust", "--untrust", "-q", g.worktree()}}
	if calls := g.b.Stand.Calls("mise"); !reflect.DeepEqual(calls, want) {
		t.Errorf("mise was asked %v, want %v", calls, want)
	}
	if at := launchLog(t, log); !reflect.DeepEqual(at, []string{g.base, g.head}) {
		t.Errorf("mise was asked with the tree at %v, want the base %s and then the head %s", at, g.base, g.head)
	}
}

func TestAMiseThatFailsStopsAnUntrustedLaunch(t *testing.T) {
	// Before the move: the tree stays at the base, and no agent starts.
	g := launchRigNew(t)
	g.orca()
	g.b.Stand.Add("mise", standin.Answer{Stderr: "mise: the config cannot be read\n", Status: 1})
	req := g.request()
	req.Untrusted = true
	_, err := g.b.verbs().launchTab(req)
	if got, want := failureOf(t, err), "cannot mark "+g.worktree()+"'s mise config untrusted"; got != want {
		t.Errorf("line = %q, want %q", got, want)
	}
	if at := git(t, g.worktree(), "rev-parse", "HEAD"); at != g.base || exists(filepath.Join(g.worktree(), "pr-only.txt")) {
		t.Errorf("the worktree is at %s, want the base %s", at, g.base)
	}
	if names := launchCallNames(g.b); !reflect.DeepEqual(names, []string{"worktree current", "repo show", "worktree list", "worktree create"}) {
		t.Errorf("the calls were %v", names)
	}
	// mise's own words are passed on, as the script let them through.
	if got := g.b.Err.String(); got != "mise: the config cannot be read\n" {
		t.Errorf("stderr = %q", got)
	}

	// After the move: a config file that only the head has could not be marked, so no agent starts either.
	g = launchRigNew(t)
	g.orca()
	g.b.Stand.Add("mise", standin.Answer{}, standin.Answer{Status: 1})
	req = g.request()
	req.Untrusted = true
	_, err = g.b.verbs().launchTab(req)
	if got, want := failureOf(t, err), "cannot mark "+g.worktree()+"'s mise config untrusted"; got != want {
		t.Errorf("line = %q, want %q", got, want)
	}
	if names := launchCallNames(g.b); !reflect.DeepEqual(names, []string{"worktree current", "repo show", "worktree list", "worktree create"}) {
		t.Errorf("the calls were %v", names)
	}
}

func TestAReusedWorktreeMovesToTheNewHead(t *testing.T) {
	g := launchRigNew(t)
	g.orca()
	g.b.Stand.Add("orca", g.listed())
	g.launch(g.request())
	first := len(g.b.Stand.Calls("orca"))

	head := g.push(map[string]string{"pr-only.txt": "a second commit\n"})
	rec := g.launch(g.request())
	if want := g.record(); !reflect.DeepEqual(rec, want) {
		t.Errorf("record = %+v\nwant     %+v", rec, want)
	}
	if at := git(t, g.worktree(), "rev-parse", "HEAD"); at != head || head == g.head {
		t.Errorf("the worktree is at %s, want the new head %s", at, head)
	}
	// Nothing is created for a worktree that is there, and it has no first shell to close.
	want := []string{"worktree current", "repo show", "worktree list", "worktree set", "terminal create", "terminal show"}
	if names := launchCallNames(g.b)[first:]; !reflect.DeepEqual(names, want) {
		t.Errorf("the calls of the second launch were %v, want %v", names, want)
	}
}

func TestAReusedWorktreeWithUncommittedWorkStopsTheLaunch(t *testing.T) {
	for name, dirty := range map[string]func(g *launchRig){
		"a new file":     func(g *launchRig) { writeFile(g.t, filepath.Join(g.worktree(), "notes.txt"), "not committed\n") },
		"a changed file": func(g *launchRig) { writeFile(g.t, filepath.Join(g.worktree(), "base.txt"), "changed by hand\n") },
		"a new file that git is set to hide": func(g *launchRig) {
			git(g.t, g.worktree(), "config", "status.showUntrackedFiles", "no")
			writeFile(g.t, filepath.Join(g.worktree(), "notes.txt"), "not committed\n")
		},
	} {
		g := launchRigNew(t)
		g.orca()
		g.b.Stand.Add("orca", g.listed())
		g.launch(g.request())
		first := len(g.b.Stand.Calls("orca"))
		dirty(g)
		head := g.push(map[string]string{"pr-only.txt": "a second commit\n"})

		_, err := g.b.verbs().launchTab(g.request())
		if got, want := failureOf(t, err), g.worktree()+" has uncommitted changes — deal with them before re-reviewing pr7"; got != want {
			t.Errorf("%s: line = %q, want %q", name, got, want)
		}
		// The work is still there, the tree did not move, and no second agent started.
		if at := git(t, g.worktree(), "rev-parse", "HEAD"); at != g.head || at == head {
			t.Errorf("%s: the worktree moved to %s", name, at)
		}
		if status := git(t, g.worktree(), "status", "--porcelain", "--untracked-files=normal"); status == "" {
			t.Errorf("%s: the uncommitted work is gone", name)
		}
		if names := launchCallNames(g.b)[first:]; !reflect.DeepEqual(names, []string{"worktree current", "repo show", "worktree list"}) {
			t.Errorf("%s: the calls of the second launch were %v", name, names)
		}
	}
}

func TestAWorktreeThatIsNotOnOrcasBranchForItsNameIsNotReused(t *testing.T) {
	g := launchRigNew(t)
	g.orca()
	g.b.Stand.Add("orca", g.listed())
	g.launch(g.request())

	git(t, g.worktree(), "checkout", "-q", "-b", "other-work")
	_, err := g.b.verbs().launchTab(g.request())
	if got, want := failureOf(t, err), g.worktree()+" exists but is on 'other-work', not Orca's branch for 'review-wi-7'"; got != want {
		t.Errorf("line = %q, want %q", got, want)
	}
	// A head that is on no branch is other work too.
	git(t, g.worktree(), "checkout", "-q", "--detach", "review-wi-7")
	_, err = g.b.verbs().launchTab(g.request())
	if got, want := failureOf(t, err), g.worktree()+" exists but is on 'HEAD', not Orca's branch for 'review-wi-7'"; got != want {
		t.Errorf("line = %q, want %q", got, want)
	}
	// Orca can put its branch under a prefix, and that is still its branch for the name.
	git(t, g.worktree(), "checkout", "-q", "-b", "octo/review-wi-7")
	if _, err := g.b.verbs().launchTab(g.request()); err != nil {
		t.Errorf("a branch under a prefix was refused: %v", err)
	}
}

func TestTheLockFilesAreMarkedByTheTerminalAndRestoredByTheNextLaunch(t *testing.T) {
	g := launchRigNew(t, "cat")
	g.orca()
	g.b.Stand.Add("orca", g.listed())
	g.b.Stand.Add("claude", standin.Answer{})
	g.launch(g.request())
	if marks := g.marks(); !reflect.DeepEqual(marks, []string{"H mise.lock", "H tools/mise.local.lock"}) {
		t.Fatalf("before the terminal ran: %q", marks)
	}

	// The terminal marks each lock file, at any depth, before it starts the agent.
	if out, err := g.shell("sh", g.command()); err != nil {
		t.Fatalf("the terminal's command failed: %v\n%s", err, out)
	}
	if marks := g.marks(); !reflect.DeepEqual(marks, []string{"S mise.lock", "S tools/mise.local.lock"}) {
		t.Fatalf("after the terminal ran: %q", marks)
	}
	if calls := g.b.Stand.Calls("claude"); !reflect.DeepEqual(calls, [][]string{{"review acme/widget#7"}}) {
		t.Errorf("claude was started with %q", calls)
	}
	// A review rewrites the lock files, and git then sees no change, so Orca can remove the worktree.
	writeFile(t, filepath.Join(g.worktree(), "mise.lock"), "rewritten by the review\n")
	writeFile(t, filepath.Join(g.worktree(), "tools", "mise.local.lock"), "rewritten by the review\n")
	if status := git(t, g.worktree(), "status", "--porcelain"); status != "" {
		t.Fatalf("git sees the rewrite: %q", status)
	}

	// The next launch shows the files to git again and restores them, so it is not stopped by them, and the
	// move to the new head leaves no rewritten file behind.
	head := g.push(map[string]string{"mise.lock": "lock 2\n"})
	g.launch(g.request())
	if at := git(t, g.worktree(), "rev-parse", "HEAD"); at != head {
		t.Errorf("the worktree is at %s, want the new head %s", at, head)
	}
	if marks := g.marks(); !reflect.DeepEqual(marks, []string{"H mise.lock", "H tools/mise.local.lock"}) {
		t.Errorf("after the second launch: %q", marks)
	}
	if text := readFile(t, filepath.Join(g.worktree(), "mise.lock")); text != "lock 2\n" {
		t.Errorf("mise.lock holds %q", text)
	}
	if text := readFile(t, filepath.Join(g.worktree(), "tools", "mise.local.lock")); text != "local lock 1\n" {
		t.Errorf("tools/mise.local.lock holds %q", text)
	}
	if status := git(t, g.worktree(), "status", "--porcelain"); status != "" {
		t.Errorf("the worktree has changes: %q", status)
	}
	// The second terminal marks them again.
	if command := g.command(); !strings.HasPrefix(command, "git -c core.hooksPath=/dev/null -c core.fsmonitor=false update-index --skip-worktree -- 'mise.lock' 'tools/mise.local.lock' && ") {
		t.Errorf("the second command is %s", command)
	}
}

func TestAReusedWorktreeOfAnUntrustedPullRequestIsRestoredWithNoHookRun(t *testing.T) {
	g := launchRigNew(t, "cat", "env")
	g.orca()
	g.b.Stand.Add("orca", g.listed())
	g.b.Stand.Add("claude", standin.Answer{})
	req := g.request()
	req.Untrusted = true
	// The launch marks the lock files itself, which writes the index of a tree that holds the pull
	// request's files. That write would run the post-index-change hook, so the marking runs with hooks off.
	// The hook does run while the worktree is made at the base, where the pull request's file is not there.
	log := g.hooks("post-index-change")
	g.launch(req)
	for _, line := range launchLog(t, log) {
		if line != "post-index-change: clean" {
			t.Errorf("a hook ran while the launch marked the lock files: %q", line)
		}
	}
	if marks := g.marks(); !reflect.DeepEqual(marks, []string{"S mise.lock", "S tools/mise.local.lock"}) {
		t.Fatalf("after the launch: %q", marks)
	}
	if out, err := g.shell("sh", g.command()); err != nil {
		t.Fatalf("the terminal's command failed: %v\n%s", err, out)
	}
	if calls := g.b.Stand.Calls("claude"); !reflect.DeepEqual(calls, [][]string{{"--setting-sources", "user", "review acme/widget#7"}}) {
		t.Errorf("claude was started with %q", calls)
	}
	writeFile(t, filepath.Join(g.worktree(), "mise.lock"), "rewritten by the review\n")
	if marks := g.marks(); !reflect.DeepEqual(marks, []string{"S mise.lock", "S tools/mise.local.lock"}) {
		t.Fatalf("after the terminal ran: %q", marks)
	}

	// The tree holds the pull request's files now. A checkout of files runs the post-checkout hook, a reset
	// the reference-transaction hook, and each write of the index the post-index-change hook: the unmarking,
	// the restore, the status that looks for uncommitted work, and the move to the new head. All of them run
	// with hooks off. The fetch runs the second hook too, in the clone, whose tree is not the pull request's.
	// The marking of the lock files after the move is the launch's own too, with hooks off.
	before := len(launchLog(t, log))
	log = g.hooks("post-checkout", "reference-transaction", "post-index-change")
	head := g.push(map[string]string{"pr-only.txt": "a second commit\n"})
	g.launch(req)
	ran := launchLog(t, log)
	t.Logf("the hooks of the second launch recorded %q", ran[before:])
	for _, line := range ran[before:] {
		if line != "reference-transaction: clean" {
			t.Errorf("a hook ran in the pull request's tree: %q", line)
		}
	}
	if at := git(t, g.worktree(), "rev-parse", "HEAD"); at != head {
		t.Errorf("the worktree is at %s, want the new head %s", at, head)
	}
	// The review's rewrite was restored, and the files are marked again for the review that starts now.
	if marks := g.marks(); !reflect.DeepEqual(marks, []string{"S mise.lock", "S tools/mise.local.lock"}) {
		t.Errorf("after the second launch: %q", marks)
	}
	if text := readFile(t, filepath.Join(g.worktree(), "mise.lock")); text != "lock 1\n" {
		t.Errorf("mise.lock holds %q", text)
	}

	// The planted hooks are live: the same checkout of the same file, and the same status, with hooks on, run
	// both of them in that tree.
	git(t, g.worktree(), "-c", "core.hooksPath=/dev/null", "update-index", "--no-skip-worktree", "--", "mise.lock")
	writeFile(t, filepath.Join(g.worktree(), "mise.lock"), "rewritten again\n")
	git(t, g.worktree(), "checkout", "-q", "--", "mise.lock")
	writeFile(t, filepath.Join(g.worktree(), "README.md"), readFile(t, filepath.Join(g.worktree(), "README.md")))
	git(t, g.worktree(), "status", "--porcelain")
	live := launchLog(t, log)[len(ran):]
	for _, want := range []string{"post-checkout: the pull request is in the tree", "post-index-change: the pull request is in the tree"} {
		if !slices.Contains(live, want) {
			t.Errorf("with hooks on, the hooks recorded %q, which lacks %q", live, want)
		}
	}
}

func TestTheStackAroundAPullRequestIsFetchedWithIt(t *testing.T) {
	g := launchRigNew(t)
	g.orca()
	// Pull request 8 is stacked on pull request 7, and main moved after the clone was made.
	git(t, g.seed, "checkout", "-q", "-b", "pr8")
	writeFile(t, filepath.Join(g.seed, "above.txt"), "from the pull request above\n")
	git(t, g.seed, "add", "-A")
	git(t, g.seed, "commit", "-q", "-m", "the pull request above")
	above := git(t, g.seed, "rev-parse", "HEAD")
	git(t, g.seed, "checkout", "-q", "main")
	writeFile(t, filepath.Join(g.seed, "later.txt"), "main moved\n")
	git(t, g.seed, "add", "-A")
	git(t, g.seed, "commit", "-q", "-m", "main moved")
	main := git(t, g.seed, "rev-parse", "HEAD")
	git(t, g.seed, "push", "-q", "origin", "main", "pr8:refs/pull/8/head")

	req := g.request()
	req.StackPRs, req.StackBase = []string{"8"}, "main"
	g.launch(req)
	if got := git(t, g.repo, "rev-parse", "refs/review-batch/pr8", "refs/remotes/origin/main"); got != above+"\n"+main {
		t.Errorf("the stack's refs are %q, want %q and %q", got, above, main)
	}
	if at := git(t, g.worktree(), "rev-parse", "HEAD"); at != g.head {
		t.Errorf("the worktree is at %s, want the head %s", at, g.head)
	}
}

func TestAFetchThatFailsStopsTheLaunchBeforeAnyWorktree(t *testing.T) {
	g := launchRigNew(t)
	g.orca()
	req := g.request()
	req.PR = "9"
	_, err := g.b.verbs().launchTab(req)
	if got, want := failureOf(t, err), "cannot fetch pull/9/head, feat and the stack around it in "+g.repo; got != want {
		t.Errorf("line = %q, want %q", got, want)
	}
	// git's own words are passed on, as the script let them through.
	if got := g.b.Err.String(); !strings.Contains(got, "refs/pull/9/head") {
		t.Errorf("stderr = %q", got)
	}
	if names := launchCallNames(g.b); !reflect.DeepEqual(names, []string{"worktree current", "repo show"}) {
		t.Errorf("the calls were %v", names)
	}

	// A base that the remote does not have is the same stop.
	g = launchRigNew(t)
	g.orca()
	req = g.request()
	req.Base = "gone"
	_, err = g.b.verbs().launchTab(req)
	if got, want := failureOf(t, err), "cannot fetch pull/7/head, gone and the stack around it in "+g.repo; got != want {
		t.Errorf("line = %q, want %q", got, want)
	}
}

func TestAReviewIsNestedUnderTheWorktreeThatStartedTheLaunch(t *testing.T) {
	g := launchRigNew(t)
	g.orca(standin.Answer{When: []string{"worktree", "current"}, Stdout: orcaOK(`{"worktree":{"id":"r2::/ws/other/batch-task"}}`)})
	g.launch(g.request())
	calls := launchCalls(g.b)
	// The worktree is created under its repository's main worktree, and then moved under the dispatcher.
	if want := "--parent-worktree id:r1::" + g.repo + " --setup skip --json"; !strings.HasSuffix(calls[3], want) {
		t.Errorf("create = %s", calls[3])
	}
	if want := "--comment acme/widget#7 --parent-worktree id:r2::/ws/other/batch-task --json"; !strings.HasSuffix(calls[5], want) {
		t.Errorf("set = %s", calls[5])
	}

	// A launch that was started from the worktree that the review itself gets does not nest that worktree
	// under itself. Its name does not start with review-, or it would be no dispatcher at all.
	g = launchRigNew(t)
	g.name = "wi-7"
	g.orca(standin.Answer{When: []string{"worktree", "current"}, Stdout: orcaOK(launchJSON(t, obj{"worktree": obj{"id": g.id()}}))})
	g.launch(g.request())
	calls = launchCalls(g.b)
	if want := "--comment acme/widget#7 --parent-worktree id:r1::" + g.repo + " --json"; !strings.HasSuffix(calls[5], want) {
		t.Errorf("set = %s", calls[5])
	}
}

func TestAnAnswerOfOrcaThatLacksWhatTheLaunchNeedsStopsIt(t *testing.T) {
	// No worktree in the answer to the create.
	g := launchRigNew(t)
	g.orca(standin.Answer{When: []string{"worktree", "create"}, Stdout: orcaOK(`{"worktree":{"id":"r1::x"}}`)})
	_, err := g.b.verbs().launchTab(g.request())
	if got, want := failureOf(t, err), "orca worktree create returned no worktree for 'review-wi-7'"; got != want {
		t.Errorf("line = %q, want %q", got, want)
	}

	// A worktree that Orca made somewhere else than at the head.
	g = launchRigNew(t)
	g.orca(standin.Answer{
		When:   []string{"worktree", "create"},
		Stdout: orcaOK(launchJSON(t, obj{"worktree": obj{"id": g.id(), "path": g.worktree()}})),
		Run:    "exec git -C " + shQuote(g.repo) + " worktree add -q -b review-wi-7 " + shQuote(g.worktree()) + " origin/main >&2",
	})
	_, err = g.b.verbs().launchTab(g.request())
	at := git(t, g.worktree(), "rev-parse", "HEAD")
	if got, want := failureOf(t, err), g.worktree()+" is at '"+at+"', not pull/7/head ("+g.head+")"; got != want || at == g.head {
		t.Errorf("line = %q, want %q", got, want)
	}

	// A refusal of the create, with Orca's message.
	g = launchRigNew(t)
	g.orca(standin.Answer{When: []string{"worktree", "create"}, Stdout: orcaRefusal("worktree_exists", "a worktree named review-wi-7 exists"), Status: 1})
	_, err = g.b.verbs().launchTab(g.request())
	if got, want := failureOf(t, err), "orca worktree create failed: a worktree named review-wi-7 exists"; got != want {
		t.Errorf("line = %q, want %q", got, want)
	}

	// No handle in the answer to the terminal's create.
	g = launchRigNew(t)
	g.orca(standin.Answer{When: []string{"terminal", "create"}, Stdout: orcaOK(`{"terminal":{}}`)})
	_, err = g.b.verbs().launchTab(g.request())
	if got, want := failureOf(t, err), "orca terminal create returned no handle in "+g.worktree(); got != want {
		t.Errorf("line = %q, want %q", got, want)
	}

	// The handle is read from the result itself where the result has no terminal.
	g = launchRigNew(t)
	g.orca(standin.Answer{When: []string{"terminal", "create"}, Stdout: orcaOK(`{"handle":"term_flat"}`)})
	if rec := g.launch(g.request()); rec.TerminalHandle != "term_flat" {
		t.Errorf("handle = %q", rec.TerminalHandle)
	}
}

func TestATerminalThatCannotBeShownOnlyWarns(t *testing.T) {
	// The agent is running by then, so the launch still returns its record, with no pane.
	g := launchRigNew(t)
	g.orca(standin.Answer{When: []string{"terminal", "show"}, Stdout: orcaRefusal("terminal_not_found", "no such terminal"), Status: 1})
	rec := g.launch(g.request())
	want := g.record()
	want.PaneKey = ""
	if !reflect.DeepEqual(rec, want) {
		t.Errorf("record = %+v\nwant     %+v", rec, want)
	}
	if got, want := g.b.Err.String(), "review-batch: orca terminal show failed: no such terminal\n"+
		"review-batch: warning: no tab and leaf for term_agent — wait cannot watch acme/widget#7\n"; got != want {
		t.Errorf("stderr = %q, want %q", got, want)
	}
	// The first shell is still closed.
	if names := launchCallNames(g.b); names[len(names)-1] != "terminal close" {
		t.Errorf("the calls were %v", names)
	}

	// An Orca that hangs on the same call only warns too, where it stops the launch at every earlier call.
	g = launchRigNew(t)
	g.b.Vars["REVIEW_BATCH_ORCA_TIMEOUT_S"] = "2"
	g.orca(standin.Answer{When: []string{"terminal", "show"}, Run: "/bin/sleep 5"})
	if rec := g.launch(g.request()); rec.PaneKey != "" || rec.TerminalHandle != "term_agent" {
		t.Errorf("record = %+v", rec)
	}
	if got, want := g.b.Err.String(), "review-batch: orca terminal show failed: orca terminal show --terminal term_agent did not answer within 2s — check `orca status`, restart Orca if it is wedged, or raise REVIEW_BATCH_ORCA_TIMEOUT_S\n"+
		"review-batch: warning: no tab and leaf for term_agent — wait cannot watch acme/widget#7\n"; got != want {
		t.Errorf("stderr = %q, want %q", got, want)
	}

	// An answer with a tab and no leaf is no pane either.
	g = launchRigNew(t)
	g.orca(standin.Answer{When: []string{"terminal", "show"}, Stdout: orcaOK(`{"terminal":{"tabId":"tab1"}}`)})
	if rec := g.launch(g.request()); rec.PaneKey != "" {
		t.Errorf("pane = %q", rec.PaneKey)
	}
	if got, want := g.b.Err.String(), "review-batch: warning: no tab and leaf for term_agent — wait cannot watch acme/widget#7\n"; got != want {
		t.Errorf("stderr = %q, want %q", got, want)
	}
}

func TestOnlyTheShellsThatANewWorktreeOpenedAreClosed(t *testing.T) {
	g := launchRigNew(t)
	g.orca(standin.Answer{When: []string{"terminal", "list"}, Stdout: orcaOK(`{"terminals":[{"handle":"term_agent"},{"handle":"term_shell"},{},{"handle":"term_other"}]}`)})
	g.launch(g.request())
	calls := launchCalls(g.b)
	want := []string{"terminal close --terminal term_shell --json", "terminal close --terminal term_other --json"}
	if got := calls[len(calls)-2:]; !reflect.DeepEqual(got, want) || len(calls) != 10 {
		t.Errorf("the calls were\n%s", strings.Join(calls, "\n"))
	}
}

// The agent has started when the plain shell is closed. A close that fails is a warning, and the launch returns
// its record, so that `wait` watches the agent.
func TestACloseThatFailsIsAWarningAndTheLaunchIsRecorded(t *testing.T) {
	g := launchRigNew(t)
	g.orca(standin.Answer{When: []string{"terminal", "close"}, Stdout: orcaRefusal("terminal_busy", "cannot close"), Status: 1})
	if got := g.launch(g.request()); got != g.record() {
		t.Errorf("the record = %+v, want %+v", got, g.record())
	}
	if got, want := g.b.Err.String(), "warning: the plain shell term_shell in "+g.worktree()+" is still open — orca terminal close failed: cannot close"; !strings.Contains(got, want) {
		t.Errorf("stderr = %q, want it to hold %q", got, want)
	}
	if names := launchCallNames(g.b); !reflect.DeepEqual(names[len(names)-3:], []string{"terminal create", "terminal show", "terminal close"}) {
		t.Errorf("the calls were %v", names)
	}
}

func TestASetupThatFailsPrintsTheLineThatTheLaunchLooksFor(t *testing.T) {
	if !have("bash") {
		t.Skip("this machine has no bash, which runs a repository's setup")
	}
	shells := []string{"sh", "bash"}
	keep := []string{"env", "cat", "bash"}
	if have("zsh") {
		shells, keep = append(shells, "zsh"), append(keep, "zsh")
	} else {
		t.Log("this machine has no zsh, so the command is not run by it")
	}
	g := launchRigNew(t, keep...)
	g.setup = "echo installing\necho the registry is down\nexit 3\n"
	g.b.Vars["TMPDIR"] = t.TempDir()
	g.orca()
	g.b.Stand.Add("claude", standin.Answer{})
	g.launch(g.request())
	command := g.command()

	for _, shell := range shells {
		out, err := g.shell(shell, command)
		if err == nil {
			t.Errorf("%s: the command succeeded", shell)
		}
		if want := "installing\nthe registry is down\nreview-batch: setup failed (exit 3)\n"; out != want {
			t.Errorf("%s: the terminal shows %q, want %q", shell, out, want)
		}
		// The line is the one that `launch` looks for, and what it reports is the setup's last line.
		got := pickupOutcome("unknown", strings.Split(out, "\n"))
		if got == nil || got.Started || got.SetupFailed != "the registry is down" {
			t.Errorf("%s: the pickup read %+v", shell, got)
		}
	}
	// No agent started on the broken tree, and the lock files were not touched.
	if calls := g.b.Stand.Calls("claude"); len(calls) != 0 {
		t.Errorf("claude was started: %q", calls)
	}
	if marks := g.marks(); !reflect.DeepEqual(marks, []string{"H mise.lock", "H tools/mise.local.lock"}) {
		t.Errorf("the lock files are %q", marks)
	}
	// The command spells `$?`, so a terminal that echoes the command shows no line that reads as a failure.
	if pickupOutcome("unknown", strings.Split(command, "\n")) != nil || setupFailed.MatchString(command) {
		t.Errorf("the command itself reads as a setup that failed: %s", command)
	}
}

func TestTheTerminalsCommandDeliversEachValueWholeInZshBashAndSh(t *testing.T) {
	// sh is bash on one machine and dash on another, so dash is run by name too where the machine has it.
	present := map[string]bool{"sh": true, "zsh": have("zsh"), "bash": have("bash"), "dash": have("dash")}
	keep := []string{"env", "cat"}
	for _, shell := range []string{"zsh", "bash", "dash"} {
		if present[shell] {
			keep = append(keep, shell)
		}
	}
	// Each name holds what a shell would read: spaces, both kinds of quote, a command substitution in both of
	// its forms, a semicolon and a backslash. A substitution that a shell ran would leave a file whose name
	// starts with "pwned". The folders that git works in hold no newline, which git cannot keep in the path
	// of a worktree. The prompt's folder, the folder of the setup file, the lock file and the two variables
	// do.
	const hostile = `it's "q" $(echo x >pwned-sub) ` + "`echo y >pwned-tick`" + ` ; \ end`
	g := launchRigNamed(t, launchNames{clone: "clone " + hostile, trees: "trees " + hostile, prompt: "prompt\n" + hostile}, keep...)
	lock := "mise\n" + hostile + ".lock"
	g.head = g.push(map[string]string{lock: "a lock file with a name that a shell reads\n"})
	writeFile(t, g.prompt, "review acme/widget#7\nand a second line with $(echo x >pwned-prompt)\n")
	g.name = "review-wi-7 " + hostile
	g.branch = "review-wi-7"
	tmp := filepath.Join(g.root, "tmp\n"+hostile)
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		t.Fatal(err)
	}
	g.b.Vars["TMPDIR"] = tmp
	g.b.Vars["LOUPE_HOME"] = "/loupe\n" + hostile
	g.b.Vars["XDG_DATA_HOME"] = "/data\n" + hostile

	// The setup is the repository's own text, from Orca. It records the five variables that the command
	// hands it, and the stand-in claude records the two that the command hands the agent.
	seen := filepath.Join(g.root, "seen")
	if err := os.MkdirAll(seen, 0o755); err != nil {
		t.Fatal(err)
	}
	handed := []string{"ORCA_ROOT_PATH", "ORCA_WORKTREE_PATH", "ORCA_WORKSPACE_NAME", "CONDUCTOR_ROOT_PATH", "GHOSTX_ROOT_PATH"}
	if present["bash"] {
		for _, name := range handed {
			g.setup += `printf '%s' "$` + name + `" > ` + shQuote(filepath.Join(seen, name)) + "\n"
		}
	} else {
		t.Log("this machine has no bash, which runs a repository's setup, so the command has no setup")
	}
	record := ""
	for _, name := range []string{"LOUPE_HOME", "XDG_DATA_HOME"} {
		record += `printf '%s' "$` + name + `" > ` + shQuote(filepath.Join(seen, name)) + "\n"
	}
	g.b.Stand.Add("claude", standin.Answer{Run: record})
	g.orca()
	g.launch(g.request())
	command := g.command()
	t.Logf("the command:\n%s", command)

	want := map[string]string{
		"LOUPE_HOME": g.b.Vars["LOUPE_HOME"], "XDG_DATA_HOME": g.b.Vars["XDG_DATA_HOME"],
		"ORCA_ROOT_PATH": g.repo, "ORCA_WORKTREE_PATH": g.worktree(), "ORCA_WORKSPACE_NAME": g.name,
		"CONDUCTOR_ROOT_PATH": g.repo, "GHOSTX_ROOT_PATH": g.repo,
	}
	if !present["bash"] {
		for _, name := range handed {
			delete(want, name)
		}
	}
	for _, shell := range []string{"zsh", "bash", "sh", "dash"} {
		t.Run(shell, func(t *testing.T) {
			if !present[shell] {
				t.Skipf("this machine has no %s", shell)
			}
			before := len(g.b.Stand.Calls("claude"))
			out, err := g.shell(shell, command)
			if err != nil || out != "" {
				t.Fatalf("the command failed: %v\n%s", err, out)
			}
			// The prompt file was read from its path, and its text is one argument, with nothing in it run.
			calls := g.b.Stand.Calls("claude")
			if len(calls) != before+1 || !reflect.DeepEqual(calls[before], []string{"review acme/widget#7\nand a second line with $(echo x >pwned-prompt)"}) {
				t.Errorf("claude was started with %q", calls[before:])
			}
			for name, value := range want {
				if got := readFile(t, filepath.Join(seen, name)); got != value {
					t.Errorf("%s arrived as %q, want %q", name, got, value)
				}
				if err := os.Remove(filepath.Join(seen, name)); err != nil {
					t.Fatal(err)
				}
			}
			// The lock file was marked under its own name, and the mark is taken off for the next shell.
			if marks := g.marks(); !reflect.DeepEqual(marks, []string{"S " + lock, "S mise.lock", "S tools/mise.local.lock"}) {
				t.Errorf("the lock files are %q", marks)
			}
			git(t, g.worktree(), "update-index", "--no-skip-worktree", "--", "mise.lock", lock, "tools/mise.local.lock")
			// No shell ran a substitution that a value held.
			err = filepath.WalkDir(g.root, func(path string, entry fs.DirEntry, err error) error {
				if err == nil && strings.HasPrefix(entry.Name(), "pwned") {
					t.Errorf("a value was run as a command: %s exists", path)
				}
				return err
			})
			if err != nil {
				t.Fatal(err)
			}
			// Nor did a program that the launch itself started, whose working folder is this test's own.
			here, err := os.ReadDir(".")
			if err != nil {
				t.Fatal(err)
			}
			for _, entry := range here {
				if strings.HasPrefix(entry.Name(), "pwned") {
					t.Errorf("a value was run as a command in the test's own folder: %s exists", entry.Name())
				}
			}
		})
	}
}

func TestTheAgentOfAnUntrustedPullRequestRunsNoHookOfThePullRequest(t *testing.T) {
	// The clone keeps its hooks in a folder of the tree, as husky sets one up, and names a script of the tree
	// for core.fsmonitor. So the hooks are files of the pull request, which a fork can write. A review runs
	// git itself in its worktree: a status, and a checkout of the head for each reviewer.
	run := func(t *testing.T, untrusted bool) (duringLaunch, afterAgent []string) {
		t.Helper()
		g := launchRigNew(t, "cat", "env")
		log := filepath.Join(g.root, "hooks.log")
		for _, name := range []string{"post-checkout", "post-index-change", "reference-transaction", "fsmonitor"} {
			path := filepath.Join(g.seed, ".husky", name)
			writeFile(t, path, "#!/bin/sh\necho "+name+" >> "+shQuote(log)+"\necho\n")
			if err := os.Chmod(path, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		g.head = g.push(nil)
		git(t, g.repo, "config", "core.hooksPath", ".husky")
		git(t, g.repo, "config", "core.fsmonitor", ".husky/fsmonitor")
		g.orca()
		g.b.Stand.Add("claude", standin.Answer{Run: "git status --porcelain >/dev/null && git checkout -q --detach HEAD"})
		req := g.request()
		req.Untrusted = untrusted
		g.launch(req)
		duringLaunch = launchLog(t, log)
		// The review touches a file, so that its status has an index to write.
		writeFile(t, filepath.Join(g.worktree(), "README.md"), readFile(t, filepath.Join(g.worktree(), "README.md")))
		if out, err := g.shell("sh", g.command()); err != nil {
			t.Fatalf("the terminal's command failed: %v\n%s", err, out)
		}
		if calls := g.b.Stand.Calls("claude"); len(calls) != 1 {
			t.Fatalf("claude was started %d times", len(calls))
		}
		return duringLaunch, launchLog(t, log)[len(duringLaunch):]
	}

	duringLaunch, afterAgent := run(t, true)
	if len(duringLaunch) != 0 {
		t.Errorf("a hook of the pull request ran while it was launched: %q", duringLaunch)
	}
	if len(afterAgent) != 0 {
		t.Errorf("a hook of the pull request ran for the agent's own git calls: %q", afterAgent)
	}

	// The hooks are live: the agent of a trusted pull request, whose code may run, does start them.
	_, afterAgent = run(t, false)
	for _, want := range []string{"post-index-change", "post-checkout", "fsmonitor"} {
		if !slices.Contains(afterAgent, want) {
			t.Errorf("the agent of a trusted pull request ran %q, which lacks %s, so this test cannot tell a hook that is off from one that is not there", afterAgent, want)
		}
	}
}

func TestALockFileWhoseNameIsAPathspecRestoresNothingElse(t *testing.T) {
	// `git checkout -- <names>` reads each name as a pathspec. A pull request can name a lock file so that
	// it reads as "every file but this one", and the restore would then throw away uncommitted work in the
	// worktree, which the launch exists to stop for.
	g := launchRigNew(t)
	g.orca()
	g.b.Stand.Add("orca", g.listed())
	// It is the pull request's only lock file. With another one beside it, the odd name would only leave
	// itself out of the restore of the others.
	odd := ":(exclude)x/mise.lock"
	git(t, g.seed, "rm", "-q", "mise.lock", "tools/mise.local.lock")
	g.head = g.push(map[string]string{odd: "a lock file of the pull request\n"})
	req := g.request()
	req.Untrusted = true
	g.launch(req)
	if marks := g.marks(); !reflect.DeepEqual(marks, []string{"S " + odd}) {
		t.Fatalf("the lock files are %q, want the odd one alone, and marked", marks)
	}
	// Uncommitted work of the reviewer's own, in another tracked file.
	writeFile(t, filepath.Join(g.worktree(), "README.md"), "work that is not committed\n")
	_, err := g.b.verbs().launchTab(req)
	if got, want := failureOf(t, err), g.worktree()+" has uncommitted changes — deal with them before re-reviewing pr7"; got != want {
		t.Errorf("the second launch: %q, want %q", got, want)
	}
	if text := readFile(t, filepath.Join(g.worktree(), "README.md")); text != "work that is not committed\n" {
		t.Errorf("the uncommitted work is gone: README.md holds %q", text)
	}
}
