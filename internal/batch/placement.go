package batch

import (
	"crypto/sha1"
	"encoding/hex"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/secondshift-labs/gadfly/internal/jscompat"
)

// Names, the worktrees that are already there, and whether a review already covers a pull request at its
// head. It is a port of the batch script's placement.js. It is kept apart from the calls to GitHub, so that
// it can be tested with no network.

// tabLabelFor returns the title of a review's Orca card, <label>#<number>. Every review is its own card, and
// the bare #37 of two repositories would be one title to the person who reads the board. Nothing looks a card
// up by this label, so it is for the person. The name of the prompt file is made from it, and that is a key.
func tabLabelFor(repo string, number int, overrides map[string]string) string {
	return repoAbbrev(repo, overrides) + "#" + strconv.Itoa(number)
}

// repoAbbrev returns a repository's label: the one that the overlay's table gives its name, or else the
// initials of the name's parts between hyphens, so that `web-app` is `wa`. Two repositories with the same
// initials would share a label, so one of them takes a label from the table.
//
// The label MUST NOT depend on which pull requests are in the batch, or a repository's label would move from
// run to run.
func repoAbbrev(repo string, overrides map[string]string) string {
	name := repoName(repo)
	if label, ok := overrides[name]; ok {
		return label
	}
	return initials(name)
}

// repoName is the last part of a repository's name or of a clone's path, in small letters and with no dot
// before it, which is what the path of a worktree drops too.
func repoName(repo string) string {
	name := ""
	for _, part := range strings.Split(repo, "/") {
		if part != "" {
			name = part
		}
	}
	return strings.ToLower(strings.TrimPrefix(name, "."))
}

// initials takes the first character of each part. A name of one part has no initials to take, so it keeps
// its first three characters, which is a stem that does not move.
func initials(name string) string {
	var parts []string
	for _, part := range strings.Split(name, "-") {
		if part != "" {
			parts = append(parts, part)
		}
	}
	if len(parts) < 2 {
		return jscompat.Cut16(name, 3)
	}
	var label strings.Builder
	for _, part := range parts {
		label.WriteString(jscompat.Cut16(part, 1))
	}
	return label.String()
}

// worktreeNameFor returns the name of a review's worktree, review-<label>-<number>. Orca owns the checkout:
// its path is Orca's workspace folder and this name, and its branch is Orca's <gitUsername>/<name>. The name
// is the only part that gadfly chooses, so it is what finds a worktree that an earlier round left.
func worktreeNameFor(repo string, number int, overrides map[string]string) string {
	return "review-" + repoAbbrev(repo, overrides) + "-" + strconv.Itoa(number)
}

// findWorktree returns the Orca worktree that an earlier round of a pull request left, from the list of
// `orca worktree ps`, or nil. It is found by its repository and its name, and not by its name alone.
func findWorktree(worktrees []orcaWorktree, repoID, name string) *orcaWorktree {
	for i, w := range worktrees {
		if w.RepoID == repoID && basename(w.Path) == name {
			return &worktrees[i]
		}
	}
	return nil
}

// findReviewWorktree returns the review worktree of a pull request under any label, or nil. A label in the
// overlay's table can be added or changed between two rounds, and a worktree under the old label can still
// hold a live agent. A match on any label for this repository and this pull request keeps a plan from
// starting a second agent beside it.
//
// Of several, a worktree with a live agent comes first, then the one under the present name, then the first.
func findReviewWorktree(worktrees []orcaWorktree, repoID string, number int, name string) *orcaWorktree {
	anyLabel := regexp.MustCompile(`^review-[^-/]+-` + strconv.Itoa(number) + `$`)
	var matches []orcaWorktree
	for _, w := range worktrees {
		if w.RepoID == repoID && anyLabel.MatchString(basename(w.Path)) {
			matches = append(matches, w)
		}
	}
	for i := range matches {
		if findLiveTab(&matches[i]) != nil {
			return &matches[i]
		}
	}
	if current := findWorktree(matches, repoID, name); current != nil {
		return current
	}
	if len(matches) > 0 {
		return &matches[0]
	}
	return nil
}

// liveTab is the agent that runs in a worktree: its pane and its state.
type liveTab struct {
	PaneID      string `json:"pane_id"`
	AgentStatus string `json:"agent_status"`
}

// findLiveTab returns the agent of a worktree that has a live terminal, or nil. Such an agent is a review
// that somebody started: busy, or finished and not read. A second agent there would fight it over the index,
// so the pull request is dropped either way. The history of an agent in a worktree with no live terminal is
// no collision, and neither is a live terminal that holds a plain shell.
func findLiveTab(worktree *orcaWorktree) *liveTab {
	if worktree == nil || worktree.LiveTerminalCount <= 0 || len(worktree.Agents) == 0 {
		return nil
	}
	agent := worktree.Agents[0]
	return &liveTab{PaneID: agent.PaneKey, AgentStatus: shown(agent.State, "unknown")}
}

// loupeShow is the part of the answer of `loupe show` that roundFacts reads.
type loupeShow struct {
	Target *struct {
		HeadSHA string `json:"headSha"`
	} `json:"target"`
	Summary string `json:"summary"`
	Notes   []struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	} `json:"notes"`
	Replies []struct {
		NoteID string `json:"noteId"`
	} `json:"replies"`
}

// roundFacts reduces one answer of `loupe show` to what the routing of a round needs: its head, its summary,
// and the notes that are still owed an answer. It returns nil for no answer. A note that is open is not owed
// one by that alone: a note that was replied to waits on the user, and not on an agent.
func roundFacts(show *loupeShow) *loupeFacts {
	if show == nil {
		return nil
	}
	facts := &loupeFacts{Summary: show.Summary, Awaiting: []string{}}
	if show.Target != nil {
		facts.HeadSHA = show.Target.HeadSHA
	}
	for _, note := range show.Notes {
		answered := false
		for _, reply := range show.Replies {
			answered = answered || reply.NoteID == note.ID
		}
		if note.Status == "open" && !answered {
			facts.Awaiting = append(facts.Awaiting, note.ID)
		}
	}
	return facts
}

// isFinished reports whether a round is finished: it has a summary, and no note of it still awaits an
// answer. A summary is the last thing that a review writes, so a round with none never finished its report.
func isFinished(facts *loupeFacts) bool {
	return facts != nil && facts.Summary != "" && len(facts.Awaiting) == 0
}

// runRef names a loupe round by its ref.
type runRef struct {
	Ref string `json:"ref"`
}

// roundsOf returns the runs that are rounds of one pull request. The refs are compared without case.
func roundsOf(runs []loupeRun, repo string, number int) []loupeRun {
	prefix := strings.ToLower(repo + "#" + strconv.Itoa(number) + "@")
	var rounds []loupeRun
	for _, r := range runs {
		if strings.HasPrefix(strings.ToLower(r.Ref), prefix) {
			rounds = append(rounds, r)
		}
	}
	return rounds
}

// newestRound returns the run with the highest round, and of two with the same round the first. It returns
// nil for no runs.
func newestRound(runs []loupeRun) *loupeRun {
	var newest *loupeRun
	for i, r := range runs {
		if newest == nil || r.Round > newest.Round {
			newest = &runs[i]
		}
	}
	return newest
}

// atHead reports whether a round was captured at the pull request's head. A head with no text is no head to
// compare with.
func atHead(factsByRef map[string]*loupeFacts, r loupeRun, headSHA string) bool {
	facts := factsByRef[r.Ref]
	return headSHA != "" && facts != nil && facts.HeadSHA == headSHA
}

// runCollision returns the newest round at the pull request's head that is not published, when that round
// is finished, and nil otherwise. Only a finished draft at the head collides: only the user can take it
// further. A round that died before its summary, or that holds a note that nobody answered, is work that the
// review skill takes up again. It does not look at an older round at that head.
//
// factsByRef holds the facts of each candidate, which the caller reads one by one, because `loupe list`
// carries no head, no summary and no notes.
func runCollision(runs []loupeRun, repo string, number int, factsByRef map[string]*loupeFacts, headSHA string) *runRef {
	var drafts []loupeRun
	for _, r := range roundsOf(runs, repo, number) {
		if r.State != "published" && atHead(factsByRef, r, headSHA) {
			drafts = append(drafts, r)
		}
	}
	if newest := newestRound(drafts); newest != nil && isFinished(factsByRef[newest.Ref]) {
		return &runRef{Ref: newest.Ref}
	}
	return nil
}

// publishedCollision returns the newest published round when it is at the pull request's head, and nil
// otherwise. Such a round is a review that already ran and already reached the user, so a fresh agent would
// find it again at the cost of a worktree, a tab and a session. To publish is final, and a published round
// cannot be half written, so there is no test here of whether the round is finished.
func publishedCollision(runs []loupeRun, repo string, number int, factsByRef map[string]*loupeFacts, headSHA string) *runRef {
	var published []loupeRun
	for _, r := range roundsOf(runs, repo, number) {
		if r.State == "published" {
			published = append(published, r)
			continue
		}
		// A round at this head that is not published is work that the review skill takes up again, and it
		// outranks whatever was published before it. runCollision has already taken the finished ones, so
		// what reaches here died in the middle of its report. A skip on the published round would drop
		// that draft without a word.
		if atHead(factsByRef, r, headSHA) {
			return nil
		}
	}
	if newest := newestRound(published); newest != nil && atHead(factsByRef, *newest, headSHA) {
		return &runRef{Ref: newest.Ref}
	}
	return nil
}

// answerRound returns the pull request's newest round when it is not published, was captured at an older
// head, and is still owed an answer, and nil otherwise. The review skill routes on the newest round. Such a
// round is answered in place when the head has only moved ahead, and then nothing new is captured, so the
// wait needs this ref to credit the agent with. The comparison of the heads is the agent's to run. This only
// marks the round that it may use.
func answerRound(runs []loupeRun, repo string, number int, factsByRef map[string]*loupeFacts, headSHA string) *runRef {
	newest := newestRound(roundsOf(runs, repo, number))
	if newest == nil || newest.State == "published" {
		return nil
	}
	facts := factsByRef[newest.Ref]
	if headSHA != "" && facts != nil && facts.HeadSHA != "" && facts.HeadSHA != headSHA && len(facts.Awaiting) > 0 {
		return &runRef{Ref: newest.Ref}
	}
	return nil
}

// prReview is one review of a pull request on GitHub, as the plan reads it: one object to a line, with these
// keys. Login and SubmittedAt have no text where GitHub gives null.
type prReview struct {
	ID          int64  `json:"id"`
	Login       string `json:"login"`
	Commit      string `json:"commit"`
	State       string `json:"state"`
	SubmittedAt string `json:"submittedAt"`
}

// reviewAtHead is the viewer's deciding review on the head commit: its id on GitHub and its state.
type reviewAtHead struct {
	ID    int64  `json:"id"`
	State string `json:"state"`
}

// githubReviewAtHead returns the viewer's latest deciding review on the head commit, or nil. Without loupe,
// GitHub is the only record of a review that already ran. Only a decision counts, as in the queue: GitHub
// files every reply in a thread as a COMMENTED review, and a PENDING one has not reached the author.
func githubReviewAtHead(reviews []prReview, login, headSHA string) *reviewAtHead {
	if login == "" || headSHA == "" {
		return nil
	}
	viewer := strings.ToLower(login)
	var latest *prReview
	for i, r := range reviews {
		if strings.ToLower(r.Login) != viewer || r.Commit != headSHA || (r.State != "APPROVED" && r.State != "CHANGES_REQUESTED") {
			continue
		}
		// Of two with the same time the first wins, as it does in the script's stable sort.
		if latest == nil || jscompat.Compare(r.SubmittedAt, latest.SubmittedAt) > 0 {
			latest = &reviews[i]
		}
	}
	if latest == nil {
		return nil
	}
	return &reviewAtHead{ID: latest.ID, State: latest.State}
}

// batchId returns the id of a batch: six hex digits of the SHA-1 of its refs, sorted and joined with spaces.
// Each batch needs a plan file of its own, or a second batch that is planned during a launch overwrites the
// first one's, and the second wave opens tabs on the wrong pull requests. The id is made of the refs alone,
// so a second plan of one batch reaches the same file, and keeps the list of launches that stops a second
// tab from opening on a pull request that is already under review.
func batchId(refs []string) string {
	sorted := slices.Clone(refs)
	slices.SortFunc(sorted, compare16)
	sum := sha1.Sum([]byte(strings.Join(sorted, " ")))
	return hex.EncodeToString(sum[:])[:6]
}

// planPathFor names the plan file of a batch. It touches no file.
func planPathFor(id string) string {
	return "/tmp/review-batch-plan-" + id + ".json"
}

// samePath reports whether two paths name one file. /tmp is a link to /private/tmp on macOS, and an agent's
// scratch folder is spelled the long way, so a comparison of the texts would accuse a caller of a launch
// across batches over one file that is spelled in two ways. The folder is resolved and not the file, so that
// a plan path that nothing has written yet can be compared too.
func samePath(a, b string) bool {
	resolved := func(path string) string {
		// The folder is made whole and tidied before its links are followed, as Node does it. So `..` after
		// a link is the folder that holds the link, and not the one that holds the link's target.
		if dir, err := filepath.Abs(dirname(path)); err == nil {
			if real, err := filepath.EvalSymlinks(dir); err == nil {
				return filepath.Join(real, basename(path))
			}
		}
		if abs, err := filepath.Abs(path); err == nil {
			return abs
		}
		return path
	}
	return resolved(a) == resolved(b)
}

// planPathMismatch returns the text of a refusal, or no text when the two paths name one file. argvPath is
// the path that a launch or a wait was handed, and planPath is the plan_path that the plan at that path
// carries. Both verbs get the path as an argument, so nothing else sees when that argument names the plan of
// another batch than the wave belongs to.
func planPathMismatch(argvPath, planPath string) string {
	if planPath == "" {
		return argvPath + " carries no plan_path — it was written by an older review-batch, so re-run `review-batch plan` and use the path it names"
	}
	if samePath(argvPath, planPath) {
		return ""
	}
	return argvPath + " holds a plan whose own plan_path is " + planPath + " — one batch's wave MUST NOT be launched against another batch's plan"
}

// launchRecord is one entry of a plan's `launched` list: the line that the launch of one pull request
// printed, with the head and the review command that the launch added. HeadSHA and ReviewCmd are nil in a
// record from before those two fields.
type launchRecord struct {
	Ref            string  `json:"ref"`
	Wave           int     `json:"wave"`
	TerminalHandle string  `json:"terminal_handle"`
	PaneKey        string  `json:"pane_key"`
	LaunchedAt     string  `json:"launched_at"`
	WorktreeID     string  `json:"worktree_id"`
	Worktree       string  `json:"worktree"`
	TabLabel       string  `json:"tab_label"`
	HeadSHA        *string `json:"head_sha"`
	ReviewCmd      *string `json:"review_cmd"`
	Untrusted      bool    `json:"untrusted"`
	// Attempt is which launch of its head the record is, and is 0 in a record of a first launch, which
	// carries no such member.
	Attempt int `json:"attempt"`
	// Failed is why a second or later launch of a head failed. Such a record has no terminal: it is there
	// so that the launch counts, and is not tried again every hour.
	Failed string `json:"failed"`
}

// launchedFor returns the record of an earlier launch of a pull request at its present head and with this
// review command, or nil. A push or another review command makes an earlier launch history, and no live
// review. A record with no head or no review command is from before those fields and still counts, so that
// an old plan never opens a second tab.
func launchedFor(launched []launchRecord, pr planEntry, reviewCmd string) *launchRecord {
	for i, l := range launched {
		if l.Ref == pr.Ref && (l.HeadSHA == nil || *l.HeadSHA == pr.HeadSHA) && (l.ReviewCmd == nil || *l.ReviewCmd == reviewCmd) {
			return &launched[i]
		}
	}
	return nil
}

// stackArgs returns the launch's arguments for a stacked pull request: each pull request above it, and the
// base at the bottom of its stack. The agent judges the pull request against the top of the stack, and a
// fetch from its own terminal would stop on a permission prompt, so the launch fetches them.
func stackArgs(pr planEntry) []string {
	args := []string{}
	if len(pr.Descendants) == 0 {
		return args
	}
	for _, above := range pr.Descendants {
		args = append(args, "--stack-pr", strconv.Itoa(above.Number))
	}
	if len(pr.Lineage) > 0 && pr.Lineage[0].Base != "" {
		args = append(args, "--stack-base", pr.Lineage[0].Base)
	}
	return args
}
