package batch

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"

	"github.com/secondshift-labs/gadfly/internal/flavor"
	"github.com/secondshift-labs/gadfly/internal/orca"
	"github.com/secondshift-labs/gadfly/internal/proc"
	"github.com/secondshift-labs/gadfly/internal/settings"
)

// The launch code. It puts one review agent in one Orca worktree, in a terminal that runs the repository's Orca
// setup and, once that succeeds, claude with the prompt file as its first message. It is a port of the batch
// skill's zsh script, launch-tab, and it does what the script did, in the script's order. Orca owns the
// account, so nothing here sets or unsets CLAUDE_CONFIG_DIR.
//
// An untrusted pull request is one from a fork or from an outside author. Its launch skips the repository's
// setup and starts claude with the user's settings alone, so that nothing from the pull request's tree runs
// while the review is unattended.

// shQuote writes a value as one word of a shell's command line: in single quotes, where a shell expands
// nothing. Two characters never stand inside those quotes. A single quote would end them, and fish reads a
// backslash inside single quotes as an escape, where sh, bash and zsh read it as itself. So each of the two
// is written in double quotes of its own, between the single-quoted parts: `it's` is 'it'"'"'s'. sh, bash,
// zsh and fish read that form alike. Orca's own quoting for a terminal's command does the same.
//
// It is the one quoting function of the package, and the terminal's command is the one command line that the
// package builds as text, because Orca's terminal takes one. Every value in that command MUST go through
// here. A path, the name of a file in a pull request's tree and the value of a variable all come from outside,
// and a shell would read an unquoted one as part of the command.
func shQuote(value string) string {
	if value == "" {
		return "''"
	}
	var quoted strings.Builder
	plain := func(text string) {
		if text != "" {
			quoted.WriteString("'" + text + "'")
		}
	}
	start := 0
	for i := 0; i < len(value); i++ {
		switch value[i] {
		case '\'':
			plain(value[start:i])
			quoted.WriteString(`"'"`)
			start = i + 1
		case '\\':
			plain(value[start:i])
			quoted.WriteString(`"\\"`)
			start = i + 1
		}
	}
	plain(value[start:])
	return quoted.String()
}

// launchPlace is the worktree that a review runs in.
type launchPlace struct {
	// id is Orca's id for the worktree, and path is its folder.
	id   string
	path string
	// staleShells holds the handles of the plain shells that Orca opened in a worktree that it has just
	// created. A worktree that is reused has none to close.
	staleShells []string
}

// launchTab launches the review of one pull request, and returns the record of the agent that it started. For
// a dry run it returns the two lines that say what a launch would do, and changes nothing.
//
// A message from here has no "launch-tab: " before it, as the script's had. `launch` reports it after the pull
// request's reference.
func (r *run) launchTab(req launchRequest) (res launchResult, err error) {
	wave, err := r.launchChecked(req)
	if err != nil {
		return launchResult{}, err
	}

	settings := ""
	if req.Untrusted {
		settings = " --setting-sources user"
	}
	command := "claude" + settings + ` "$(cat ` + shQuote(req.PromptFile) + `)"`
	// Orca starts the terminal from its app's environment, not from this process's, so a loupe store override
	// that is set here would miss the agent, and its run would land in a store that `loupe review` never
	// reads.
	var agentEnv []string
	for _, name := range []string{"LOUPE_HOME", "XDG_DATA_HOME"} {
		if value, _ := r.e.variable(name); value != "" {
			agentEnv = append(agentEnv, name+"="+shQuote(value))
		}
	}
	// The flavor goes the same way, for the same reason: the review resolves the flavor at its first step,
	// and has to find the one that this session has. With a flavor in effect the agent gets its folder, this
	// gadfly first on its PATH, so that it resolves with the binary that launched it, and leave to read the
	// folder that holds every resolved folder. --add-dir takes a list, so it stands after the prompt, where
	// nothing follows it. A session that has the flavor turned off, with a variable that is set and empty,
	// hands that on, or the agent's settings file could choose a flavor again.
	//
	// The folder on PATH holds a link to this gadfly and nothing else. The binary's own folder can hold other
	// programs, a claude among them, and in front of PATH each would take the place of the terminal's own.
	//
	// An untrusted pull request's agent gets no added folder. A session can edit a folder that it was given
	// that way, and the resolved folders are what every later review of the flavor reads. The review skill's
	// own grant lets it read them.
	chain, err := r.flavorChain()
	if err != nil {
		return launchResult{}, err
	}
	switch {
	case len(chain) > 0:
		agentEnv = append(agentEnv, "GADFLY_FLAVOR="+shQuote(chain[0].Dir))
		if dir := r.gadflyAlone(req.DryRun); dir != "" {
			agentEnv = append(agentEnv, "PATH="+shQuote(dir)+`:"$PATH"`)
		}
		if !req.Untrusted {
			command += " --add-dir " + shQuote(flavor.ResolvedDir(r.e.Settings.Home))
		}
	case r.flavorTurnedOff():
		agentEnv = append(agentEnv, "GADFLY_FLAVOR=''")
	}
	// The agent of an untrusted pull request runs git itself, in a tree that holds the pull request's files:
	// a `status`, and a checkout for each reviewer. Each would run the repository's hooks, and a hooks folder
	// inside the tree is the pull request's own. So git's hooks, and the script that core.fsmonitor can name,
	// are off for the agent and for every program that it starts. The script did not have this.
	if req.Untrusted {
		agentEnv = append(agentEnv, gitNoHooksEnv...)
	}
	if len(agentEnv) > 0 {
		command = "env " + strings.Join(agentEnv, " ") + " " + command
	}

	// The review is created under its repository's main worktree, whose id is the repository's id and the
	// clone's path.
	parent := "id:" + req.RepoID + "::" + req.RepoRoot
	dispatcher, err := r.launchDispatcher()
	if err != nil {
		return launchResult{}, err
	}

	// The setup is the repository's own, read from Orca now and not copied here, so that it cannot drift from
	// what Orca runs for any other worktree.
	shown, err := r.launchOrca("repo show", orca.With("repo", "id:"+req.RepoID))
	if err != nil {
		return launchResult{}, err
	}
	var repo struct {
		Repo struct {
			Path         string `json:"path"`
			HookSettings struct {
				Scripts struct {
					Setup string `json:"setup"`
				} `json:"scripts"`
			} `json:"hookSettings"`
		} `json:"repo"`
	}
	decoded(shown, &repo)
	// The script read the setup through a command substitution, which drops the newlines at its end. A setup
	// that is nothing but newlines is no setup.
	setup := strings.TrimRight(repo.Repo.HookSettings.Scripts.Setup, "\n")
	runSetup := setup != "" && !req.Untrusted

	if req.DryRun {
		return launchResult{DryRun: launchDryRun(req, parent, dispatcher, command, runSetup)}, nil
	}

	head, err := r.launchFetch(req)
	if err != nil {
		return launchResult{}, err
	}
	// Every return from here names the head, also a failure: the caller counts the launch by it.
	defer func() { res.Head = head }()

	listed, err := r.launchOrca("worktree list", orca.With("repo", "id:"+req.RepoID))
	if err != nil {
		return launchResult{}, err
	}
	var list struct {
		Worktrees []struct {
			ID   string `json:"id"`
			Path string `json:"path"`
		} `json:"worktrees"`
	}
	decoded(listed, &list)
	var place launchPlace
	found := false
	for _, w := range list.Worktrees {
		// The worktree with this name is the one whose path ends in it.
		if w.Path[strings.LastIndexByte(w.Path, '/')+1:] == req.WorktreeName {
			place, found = launchPlace{id: w.ID, path: w.Path}, true
			break
		}
	}
	if found {
		err = r.launchReuse(req, place.path, head)
	} else {
		place, err = r.launchCreate(req, parent, head)
	}
	if err != nil {
		return launchResult{}, err
	}

	// The parent is named here as well, because that moves a worktree that an earlier round left under another
	// parent, or with no parent.
	nestUnder := parent
	if dispatcher != "" && dispatcher != place.id {
		nestUnder = "id:" + dispatcher
	}
	if _, err := r.launchOrca("worktree set", orca.With("worktree", "id:"+place.id),
		orca.With("display-name", req.TabLabel+" review"), orca.With("workspace-status", "in-review"),
		orca.With("comment", req.Ref), orca.With("parent-worktree", nestUnder)); err != nil {
		return launchResult{}, err
	}

	// Something in a review rewrites the repository's mise lock files, and a worktree with changes is one that
	// Orca will not remove in one step. So the terminal marks each tracked one with skip-worktree, after the
	// setup and before the agent, and git then ignores the rewrite. The reuse of a worktree undoes the mark.
	// The marking writes the index, which runs the `post-index-change` hook, so it runs with hooks off. It
	// then starts nothing, for a trusted and for an untrusted pull request alike.
	//
	// An untrusted pull request has no setup to wait for, so its files are marked here, from a list of
	// arguments, and the name of a file that the pull request chose never reaches a shell.
	if locks := r.launchLocks(place.path, false); len(locks) > 0 {
		mark := []string{"update-index", "--skip-worktree", "--"}
		if req.Untrusted {
			if _, ok := r.launchGit(append(inTree(place.path, mark...), locks...)...); !ok {
				return launchResult{}, fail("cannot mark the mise lockfiles in %s", place.path)
			}
		} else {
			quoted := make([]string, len(locks))
			for i, lock := range locks {
				quoted[i] = shQuote(lock)
			}
			command = "git " + strings.Join(append(slices.Clone(gitNoHooks), mark...), " ") + " " + strings.Join(quoted, " ") + " && " + command
		}
	}

	// The setup runs in a child bash, so that its `set -e` cannot end the terminal's shell, and `&&` means that
	// a setup that fails leaves its error on the screen, and no agent on a broken tree.
	if runSetup {
		setupFile, err := r.launchSetupFile(req.WorktreeName, setup)
		if err != nil {
			return launchResult{}, err
		}
		// The variables that Orca's own setup runner sets, and that its terminals do not carry: a setup that
		// copies from `$ORCA_ROOT_PATH` would fail here without them.
		orcaRoot := repo.Repo.Path
		if orcaRoot == "" {
			orcaRoot = req.RepoRoot
		}
		setupEnv := []string{
			"ORCA_ROOT_PATH=" + shQuote(orcaRoot),
			"ORCA_WORKTREE_PATH=" + shQuote(place.path),
			"ORCA_WORKSPACE_NAME=" + shQuote(basename(place.path)),
			"CONDUCTOR_ROOT_PATH=" + shQuote(orcaRoot),
			"GHOSTX_ROOT_PATH=" + shQuote(orcaRoot),
		}
		// `launch` reads the marker off the screen to report a setup that failed, and pickupOutcome matches
		// it. The command spells `$?`, so the command that the terminal echoes never matches the marker.
		command = "{ env " + strings.Join(setupEnv, " ") + " bash " + shQuote(setupFile) +
			` || { echo "review-batch: setup failed (exit $?)"; false; }; } && ` + command
	}

	launchedAt := r.e.now().UTC().Format("2006-01-02T15:04:05Z")
	created, err := r.launchOrca("terminal create", orca.With("worktree", "id:"+place.id),
		orca.With("title", req.TabLabel), orca.With("command", command))
	if err != nil {
		return launchResult{}, err
	}
	var terminal struct {
		Terminal struct {
			Handle string `json:"handle"`
		} `json:"terminal"`
		Handle string `json:"handle"`
	}
	decoded(created, &terminal)
	handle := terminal.Terminal.Handle
	if handle == "" {
		handle = terminal.Handle
	}
	if handle == "" {
		return launchResult{}, fail("orca terminal create returned no handle in %s", place.path)
	}
	// From here the agent runs and spends, so nothing below should stop the launch before its record is
	// returned: `launch` writes only the record into the plan, and an agent with no record is one that `wait`
	// never watches.
	//
	// `worktree ps` names each agent by `<tabId>:<leafId>`, and that is what `wait` has to match. The handle
	// never appears there. A miss is recorded as no text, which `wait` refuses by name.
	paneKey := r.launchPaneKey(handle)
	if paneKey == "" {
		r.warn("warning: no tab and leaf for %s — wait cannot watch %s", handle, req.Ref)
	}

	// A bare create opens one plain shell, which is closed now that the agent's terminal is up. A close that
	// fails is a warning: the agent has started, and a launch that stopped here would leave it with no record.
	for _, shell := range place.staleShells {
		if shell == handle {
			continue
		}
		if _, err := r.launchOrca("terminal close", orca.With("terminal", shell)); err != nil {
			r.warn("warning: the plain shell %s in %s is still open — %s", shell, place.path, err.Error())
		}
	}

	return launchResult{Record: launchRecord{
		Ref: req.Ref, Wave: wave, TerminalHandle: handle, PaneKey: paneKey, LaunchedAt: launchedAt,
		WorktreeID: place.id, Worktree: place.path, TabLabel: req.TabLabel,
	}}, nil
}

// launchChecked refuses a request that the script refused, in the script's order and with its messages, which
// name the flag that held each value. It returns the wave as a number.
func (r *run) launchChecked(req launchRequest) (wave int, err error) {
	// The script refused a stacked pull request's number while it read its arguments, before it looked for
	// the values that have to be there.
	for _, number := range req.StackPRs {
		if !launchDigits(number) {
			return 0, fail("--stack-pr must be a PR number, got: %s", number)
		}
	}
	for _, required := range []struct{ flag, value string }{
		{"--repo-root", req.RepoRoot}, {"--repo-id", req.RepoID}, {"--worktree-name", req.WorktreeName},
		{"--pr", req.PR}, {"--base", req.Base}, {"--ref", req.Ref}, {"--wave", req.Wave},
		{"--prompt-file", req.PromptFile}, {"--tab-label", req.TabLabel},
	} {
		if required.value == "" {
			return 0, fail("%s is required", required.flag)
		}
	}
	if launchDigits(req.Wave) {
		wave, err = strconv.Atoi(req.Wave)
	}
	if !launchDigits(req.Wave) || err != nil {
		return 0, fail("--wave must be a whole number, got: %s", req.Wave)
	}
	if unix.Access(req.PromptFile, unix.R_OK) != nil {
		return 0, fail("no prompt file at %s", req.PromptFile)
	}
	// A clone has a folder there, and a worktree a file.
	if info, err := os.Stat(req.RepoRoot + "/.git"); err != nil || (!info.IsDir() && !info.Mode().IsRegular()) {
		return 0, fail("%s is not a git checkout", req.RepoRoot)
	}
	if _, err := r.e.Run.LookPath("orca"); err != nil {
		return 0, fail("the orca CLI is not on PATH")
	}
	return wave, nil
}

// launchDigits reports whether a text is a whole number as the script's pattern read one: ASCII digits alone,
// and at least one of them.
func launchDigits(text string) bool {
	if text == "" {
		return false
	}
	for i := 0; i < len(text); i++ {
		if text[i] < '0' || text[i] > '9' {
			return false
		}
	}
	return true
}

// launchOrca asks Orca for one step of the launch. Every call of the launch but two goes through here, so
// that a call that Orca refuses, or that fails, stops the launch with the call's name and Orca's own message,
// and does not come up later as a value that is missing.
//
// A result that lacks a member is not a failure here: each caller reads the members that it needs, and says so
// when one is not there.
func (r *run) launchOrca(command string, flags ...orca.Flag) (json.RawMessage, error) {
	result, reason, err := r.orcaCall(false, command, flags...)
	if err != nil {
		return nil, err
	}
	if reason != "" {
		return nil, fail("orca %s failed: %s", command, reason)
	}
	return result, nil
}

// launchDispatcher returns the id of the worktree that the launch was started from, or no text when it was
// started from none. A review nests under the dispatching session's own worktree, so that a batch's reviews
// sit together whatever repository each is in. Outside a worktree Orca answers selector_not_found, which is
// an answer. Any other refusal stops the launch, so that one pull request of a wave cannot land under another
// parent than the rest.
//
// This call asks Orca's client itself, because orcaCall returns Orca's message and not its code. An Orca that
// hangs stops the launch here in orcaCall's words, as it does at every other call.
func (r *run) launchDispatcher() (string, error) {
	answer := r.orcaClient().Call(r.ctx, r.cfg.orcaLimit, "worktree current")
	if answer.TimedOut {
		return "", fail("orca worktree current did not answer within %ss — check `orca status`, restart Orca if it is wedged, or raise REVIEW_BATCH_ORCA_TIMEOUT_S", seconds(r.cfg.orcaLimit))
	}
	var current struct {
		Worktree struct {
			ID string `json:"id"`
		} `json:"worktree"`
	}
	decoded(answer.Result, &current)
	dispatcher := current.Worktree.ID
	if dispatcher == "" && answer.Code != "selector_not_found" {
		why := answer.Error
		if why == "" {
			why = "the answer names no worktree"
		}
		return "", fail("orca worktree current failed: %s", why)
	}
	// A dispatcher that is itself a review worktree would chain reviews under each other, and a later round
	// that is run from the child would close the loop.
	if strings.HasPrefix(basename(dispatcher), "review-") {
		return "", nil
	}
	return dispatcher, nil
}

// launchDryRun writes the two lines of a dry run. They are the script's, word for word, but for the values in
// the terminal's command, which are in single quotes here.
func launchDryRun(req launchRequest, parent, dispatcher, command string, runSetup bool) string {
	at := "pull/" + req.PR + "/head"
	if req.Untrusted {
		at = "origin/" + req.Base + ", then reset to pull/" + req.PR + "/head with git hooks off, and mark its mise config untrusted"
	}
	stack := ""
	if len(req.StackPRs) > 0 {
		stack = ", stack PRs " + strings.Join(req.StackPRs, ",")
	}
	if req.StackBase != "" {
		stack += " and origin/" + req.StackBase
	}
	under := parent
	if dispatcher != "" {
		under = "id:" + dispatcher
	}
	fetch := "would fetch pull/" + req.PR + "/head and origin/" + req.Base + stack + ", then ensure Orca worktree '" +
		req.WorktreeName + "' in repo " + req.RepoID + " at " + at + ", nested under " + under
	switch {
	case runSetup:
		return fetch + "\nwould open terminal '" + req.TabLabel + "' running the repo setup, then: " + command
	case req.Untrusted:
		return fetch + "\nuntrusted PR: would skip the repo setup and open terminal '" + req.TabLabel + "' running: " + command
	}
	return fetch + "\nwould open terminal '" + req.TabLabel + "' with no repo setup, running: " + command
}

// launchGit runs git for the launch, and reports whether it succeeded. The script let git print its own words
// on stderr, above the launch's line, so the words of a git that fails are passed on there.
func (r *run) launchGit(args ...string) (string, bool) {
	out, err := r.git(args...)
	if err != nil {
		_, _ = fmt.Fprintln(r.e.Stderr, err.Error())
		return "", false
	}
	return out, true
}

// launchFetch fetches what the review reads, and returns the commit of the pull request's head.
func (r *run) launchFetch(req launchRequest) (head string, err error) {
	// A private ref, and not a branch: git refuses to fetch into a branch that a reused worktree has checked
	// out. Not FETCH_HEAD either: every fetch in the clone rewrites it, so two launches in one repository
	// could read each other's head.
	fetched := "refs/review-batch/pr" + req.PR
	// The base is fetched too, because the prompt diffs `origin/<base>...HEAD`: a stale base pulls merged
	// commits into the diff, and a stacked base that was never fetched has no ref.
	refspecs := []string{
		"+refs/pull/" + req.PR + "/head:" + fetched,
		"+refs/heads/" + req.Base + ":refs/remotes/origin/" + req.Base,
	}
	// The pull requests that are stacked above, and the base at the bottom of the stack, are fetched here and
	// not by the agent: the agent judges this pull request against the top of the stack, and a fetch from its
	// own terminal would stop on a permission prompt.
	for _, number := range req.StackPRs {
		refspecs = append(refspecs, "+refs/pull/"+number+"/head:refs/review-batch/pr"+number)
	}
	if req.StackBase != "" && req.StackBase != req.Base {
		refspecs = append(refspecs, "+refs/heads/"+req.StackBase+":refs/remotes/origin/"+req.StackBase)
	}
	if _, ok := r.launchGit(append([]string{"-C", req.RepoRoot, "fetch", "-q", "origin"}, refspecs...)...); !ok {
		return "", fail("cannot fetch pull/%s/head, %s and the stack around it in %s", req.PR, req.Base, req.RepoRoot)
	}
	head, ok := r.launchGit("-C", req.RepoRoot, "rev-parse", fetched)
	if !ok {
		return "", fail("no %s after fetching pull/%s/head", fetched, req.PR)
	}
	if _, ok := r.tryGit("-C", req.RepoRoot, "rev-parse", "-q", "--verify", "origin/"+req.Base); !ok {
		return "", fail("no origin/%s after fetching it in %s — the review has no base to diff against", req.Base, req.RepoRoot)
	}
	return head, nil
}

// launchReuse moves a worktree that an earlier round left to the pull request's head.
func (r *run) launchReuse(req launchRequest, worktree, head string) error {
	// A worktree that is left over from an earlier round is reused only when it is on the branch that Orca
	// made for this name. Anything else is other work under our name, and to refuse beats a silent review of
	// the wrong code.
	on, _ := r.tryGit(inTree(worktree, "rev-parse", "--abbrev-ref", "HEAD")...)
	if on != req.WorktreeName && !strings.HasSuffix(on, "/"+req.WorktreeName) {
		return fail("%s exists but is on '%s', not Orca's branch for '%s'", worktree, on, req.WorktreeName)
	}
	// A review rewrites the repository's mise lock files, which the terminal of the launch hid from git with
	// skip-worktree. They are shown again and restored first, or the test for uncommitted work below stops a
	// second review, and the reset leaves them behind. Only the files that carry the mark are touched. A
	// checkout of files runs the `post-checkout` hook, and a write of the index runs `post-index-change`, so
	// the unmarking and the restore run with hooks off for every pull request.
	if locks := r.launchLocks(worktree, true); len(locks) > 0 {
		_, ok := r.launchGit(append(inTree(worktree, "update-index", "--no-skip-worktree", "--"), locks...)...)
		if ok {
			// `checkout` reads each name as a pathspec, and a pull request chose the names. One such as
			// `:(exclude)x/mise.lock` would restore every other tracked file, and throw away the uncommitted
			// work that the test below exists to stop for. So the names are read as they are written.
			restore := append([]string{"-C", worktree, "--literal-pathspecs"}, gitNoHooks...)
			_, ok = r.launchGit(append(append(restore, "checkout", "-q", "--"), locks...)...)
		}
		if !ok {
			return fail("cannot restore the mise lockfiles in %s", worktree)
		}
	}
	// `reset --hard` throws uncommitted work away, so a worktree that has some is a stop, and not something
	// to clean up on a person's behalf. A status that cannot be read counts as none, as it did in the script.
	// `status` refreshes the index, so it runs with hooks off too. An untracked file counts even where git is
	// set to hide it, because `reset --hard` overwrites one that is in the way.
	if status, _ := r.launchGit(inTree(worktree, "status", "--porcelain", "--untracked-files=normal")...); status != "" {
		return fail("%s has uncommitted changes — deal with them before re-reviewing pr%s", worktree, req.PR)
	}
	return r.launchMove(req, worktree, head)
}

// launchCreate has Orca create the review's worktree, and returns it with the shells that Orca opened in it.
func (r *run) launchCreate(req launchRequest, parent, head string) (launchPlace, error) {
	// The worktree of an untrusted pull request starts at its base, so that a checkout hook that runs tracked
	// scripts runs the base's, and not the pull request's.
	createFrom := "refs/review-batch/pr" + req.PR
	if req.Untrusted {
		createFrom = "refs/remotes/origin/" + req.Base
	}
	// The setup is skipped here because it runs in the agent's own terminal, chained to the agent: Orca's
	// setup terminal gives nothing to wait on, so an agent that is started beside it would race it. Orca
	// applies its links either way.
	created, err := r.launchOrca("worktree create", orca.With("repo", "id:"+req.RepoID),
		orca.With("name", req.WorktreeName), orca.With("base-branch", createFrom),
		orca.With("parent-worktree", parent), orca.With("setup", "skip"))
	if err != nil {
		return launchPlace{}, err
	}
	var made struct {
		Worktree struct {
			ID   string `json:"id"`
			Path string `json:"path"`
		} `json:"worktree"`
	}
	decoded(created, &made)
	place := launchPlace{id: made.Worktree.ID, path: made.Worktree.Path}
	if place.id == "" || place.path == "" {
		return launchPlace{}, fail("orca worktree create returned no worktree for '%s'", req.WorktreeName)
	}
	if req.Untrusted {
		if err := r.launchMove(req, place.path, head); err != nil {
			return launchPlace{}, err
		}
	}
	got, _ := r.tryGit(inTree(place.path, "rev-parse", "HEAD")...)
	if got != head {
		return launchPlace{}, fail("%s is at '%s', not pull/%s/head (%s)", place.path, got, req.PR, head)
	}
	// A bare create opens one plain shell. The terminals are listed before the agent's exists, so everything
	// in the list is that shell.
	terms, err := r.launchOrca("terminal list", orca.With("worktree", "id:"+place.id))
	if err != nil {
		return launchPlace{}, err
	}
	var listed struct {
		Terminals []struct {
			Handle string `json:"handle"`
		} `json:"terminals"`
	}
	decoded(terms, &listed)
	for _, t := range listed.Terminals {
		if t.Handle != "" {
			place.staleShells = append(place.staleShells, t.Handle)
		}
	}
	return place, nil
}

// launchMove moves a worktree to the pull request's head. For an untrusted pull request the move runs with
// git's hooks off: a reset still runs the `reference-transaction` hooks, which can call the pull request's
// tracked scripts once its files are in place.
func (r *run) launchMove(req launchRequest, worktree, head string) error {
	if err := r.launchUntrustMise(req, worktree); err != nil {
		return err
	}
	args := []string{"-C", worktree}
	if req.Untrusted {
		args = append(args, gitNoHooks...)
	}
	if _, ok := r.launchGit(append(args, "reset", "--hard", "-q", head)...); !ok {
		return fail("cannot move %s to pull/%s/head", worktree, req.PR)
	}
	return r.launchUntrustMise(req, worktree)
}

// launchUntrustMise marks the mise config of an untrusted pull request's worktree as not trusted. A path that
// was trusted in an earlier round would let a shell load the pull request's mise config, hooks included. It is
// called before the tree moves to the pull request's head, and again after, for a config file that only the
// head has. Where mise is not on PATH, nothing can have trusted the path through it, and the step is skipped.
func (r *run) launchUntrustMise(req launchRequest, worktree string) error {
	if !req.Untrusted {
		return nil
	}
	if _, err := r.e.Run.LookPath("mise"); err != nil {
		return nil
	}
	res, err := r.e.Run.Capture(r.ctx, proc.Cmd{Name: "mise", Args: []string{"trust", "--untrust", "-q", worktree}, Dir: r.e.Dir})
	if err == nil && res.Status == 0 {
		return nil
	}
	// mise's own words went to stderr in the script, above the launch's line.
	if said := strings.TrimSpace(string(res.Stderr)); said != "" {
		_, _ = fmt.Fprintln(r.e.Stderr, said)
	}
	return fail("cannot mark %s's mise config untrusted", worktree)
}

// launchLocks returns the mise lock files that git tracks in a worktree, at any depth. With marked it returns
// only the ones that carry the skip-worktree mark.
//
// The files are listed with their marks in both cases, where the script asked for the marks only when it
// read them. Each entry then starts with its mark, so the trim that the package's git call applies to a whole
// output cannot take whitespace from the start of the first file's name.
func (r *run) launchLocks(worktree string, marked bool) []string {
	out, _ := r.launchGit(inTree(worktree, "ls-files", "-v", "-z", "--", "mise*.lock", ":(glob)**/mise*.lock")...)
	var locks []string
	for _, entry := range strings.Split(out, "\x00") {
		// An entry is its mark, a space and the path. `S` marks a skip-worktree entry, and `s` one that is
		// also assume-unchanged.
		if len(entry) < 3 || entry[1] != ' ' {
			continue
		}
		if marked && entry[0] != 'S' && entry[0] != 's' {
			continue
		}
		locks = append(locks, entry[2:])
	}
	return locks
}

// launchSetupFile writes the repository's setup to a new file that the terminal's bash runs, and returns the
// file's path. The name is random and the file is created exclusively, not under a fixed name: where TMPDIR is
// not set the folder is /tmp, which every user shares, and a link or a file that was planted there under a
// known name would be what bash runs.
func (r *run) launchSetupFile(worktreeName, setup string) (string, error) {
	dir, _ := r.e.variable("TMPDIR")
	if dir == "" {
		dir = "/tmp"
	}
	file, err := os.CreateTemp(dir, "review-batch-setup-"+worktreeName+".*")
	if err != nil {
		return "", fail("cannot create a setup script file for %s", worktreeName)
	}
	_, err = file.WriteString(setup + "\n")
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return "", fail("cannot write the setup script to %s", file.Name())
	}
	return file.Name(), nil
}

// launchPaneKey returns the key of the pane that a terminal runs in, as `<tabId>:<leafId>`, or no text when
// Orca does not give both. The agent is already running, so a call that fails here only warns, and a call that
// hangs is a call that failed.
func (r *run) launchPaneKey(handle string) string {
	shown, reason, err := r.orcaCall(true, "terminal show", orca.With("terminal", handle))
	if err != nil {
		reason = err.Error()
	}
	if reason != "" {
		r.warn("orca terminal show failed: %s", reason)
		return ""
	}
	var terminal struct {
		Terminal struct {
			TabID  string `json:"tabId"`
			LeafID string `json:"leafId"`
		} `json:"terminal"`
	}
	decoded(shown, &terminal)
	if terminal.Terminal.TabID == "" || terminal.Terminal.LeafID == "" {
		return ""
	}
	return terminal.Terminal.TabID + ":" + terminal.Terminal.LeafID
}

// flavorTurnedOff reports whether this session has the flavor turned off: one of the flavor's two variables
// is set and empty, which gives the default flavor whatever the settings file says.
func (r *run) flavorTurnedOff() bool {
	for _, name := range []string{"GADFLY_FLAVOR", "GADFLY_OVERLAY"} {
		if value, set := r.e.variable(name); set {
			return value == ""
		}
	}
	return false
}

// gadflyAlone returns a folder that holds one thing, a link named gadfly to the binary that runs, and makes
// it where it is not there or names another binary. It is launch-bin in gadfly's state folder. A dry run
// makes nothing, and names the folder that a launch would make. With no path of the binary, and where the
// folder cannot be made, it returns no text, and the agent finds gadfly on its own PATH.
func (r *run) gadflyAlone(dryRun bool) string {
	if !filepath.IsAbs(r.e.Executable) {
		return ""
	}
	dir := filepath.Join(settings.StateDir(r.e.Settings), "launch-bin")
	link := filepath.Join(dir, "gadfly")
	if dryRun {
		return dir
	}
	if target, err := os.Readlink(link); err == nil && target == r.e.Executable {
		return dir
	}
	// This gadfly was started through the link: an agent of an earlier launch runs a launch of its own. A
	// link to that path would name itself, and the agents' first call of gadfly would fail. The link
	// already names the binary that runs, so it stays.
	if own, err := os.Lstat(link); err == nil {
		if started, err := os.Lstat(r.e.Executable); err == nil && os.SameFile(own, started) {
			return dir
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return ""
	}
	// A link under a name of its own, moved into place, so that a launch at the same time never finds the
	// name with no link behind it.
	tmp := filepath.Join(dir, ".gadfly."+strconv.Itoa(os.Getpid()))
	_ = os.Remove(tmp)
	if err := os.Symlink(r.e.Executable, tmp); err != nil {
		return ""
	}
	if err := os.Rename(tmp, link); err != nil {
		_ = os.Remove(tmp)
		return ""
	}
	return dir
}
