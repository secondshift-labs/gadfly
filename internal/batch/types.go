// Package batch is the batch review: one Orca worktree and one agent for each pull request, after the pull
// requests' relations are worked out. It is a port of the batch skill's script, review-batch, and of the twelve
// modules that hold its decisions.
//
// Each of the twelve files named after a module takes facts that a caller gathered and returns a value, a
// decision, a list of arguments or a text. As in the script, those files start no program, write no file and
// read no clock: a time, the settings and a lookup arrive as arguments.
//
// Two rules hold across the files. A number of milliseconds is a float64, because the script's numbers are,
// and a time that cannot be read is NaN there. A function that returns a text or null in the script returns
// the text or no text here, wherever the script's text is never empty.
package batch

// The shapes that two or more of the modules read. Each field's tag is the key that the script reads, so that
// a caller can decode the JSON of Orca, of loupe and of the plan file into them. A shape that one module alone
// reads is in that module's file.

// orcaWorktree is one worktree, as `orca worktree ps` lists it.
type orcaWorktree struct {
	WorktreeID string `json:"worktreeId"`
	// RepoID is Orca's id for the repository that the worktree belongs to.
	RepoID string `json:"repoId"`
	Path   string `json:"path"`
	// LiveTerminalCount is how many of the worktree's terminals are open.
	LiveTerminalCount int         `json:"liveTerminalCount"`
	Agents            []orcaAgent `json:"agents"`
}

// orcaAgent is one agent of a worktree, as `orca worktree ps` lists it.
type orcaAgent struct {
	// PaneKey names the agent's pane, as <tab>:<leaf>.
	PaneKey string `json:"paneKey"`
	// State is working, waiting, blocked, done or idle. It is nil for a row that carries none, which the
	// script tells from an empty one.
	State *string `json:"state"`
	// Interrupted marks a turn that Esc or a crash ended. Orca reports such a turn as done with this flag,
	// and not as a state of its own.
	Interrupted bool `json:"interrupted"`
	// WorkingMode is monitoring for a turn that ended on a background watch.
	WorkingMode string `json:"workingMode"`
	// Prompt is the last message that the session was sent, or nil.
	Prompt *string `json:"prompt"`
	// StateStartedAt is when the agent came into its state, in milliseconds. It is nil when Orca gives none.
	StateStartedAt *float64 `json:"stateStartedAt"`
}

// loupeRun is one round of a loupe review, as `loupe list` lists it.
type loupeRun struct {
	// Ref is owner/name#number@round for a round of a pull request.
	Ref string `json:"ref"`
	// State is published for a round that reached GitHub. Every other state is a round that is not published.
	State string `json:"state"`
	Round int    `json:"round"`
	// CapturedAt is when the round was captured, as a time in ISO form.
	CapturedAt string `json:"capturedAt"`
}

// loupeFacts is what the routing of one loupe round needs from `loupe show`: the head that the round was
// captured at, its summary, and the ids of the notes that are still owed an answer. roundFacts makes one.
type loupeFacts struct {
	// HeadSHA has no text when the round names no head.
	HeadSHA  string
	Summary  string
	Awaiting []string
}

// keepFacts is what a caller found out about a git worktree that may be removed. The caller gathers every
// fact. One that it could not gather arrives as Error, and keeps the tree.
type keepFacts struct {
	// Error says why the facts could not be gathered. The other fields mean nothing when it has text.
	Error string
	// Locked says that git holds the tree for a process, and Dirty that it has uncommitted changes.
	Locked bool
	Dirty  bool
	// Reachable says that the tree's HEAD is on some other ref, so that no commit goes with the tree.
	Reachable bool
	// InUse is the pid of a process whose working folder is inside the tree, or no text.
	InUse string
	// MtimeMs is when the tree was last changed, in milliseconds.
	MtimeMs float64
}

// stackEntry is one pull request of a stack: its number, its head branch and its base branch.
type stackEntry struct {
	Number int    `json:"number"`
	Head   string `json:"head"`
	Base   string `json:"base"`
}

// planEntry is one pull request of a plan: an entry of the plan file's `launch` list or of its `skipped` list.
// The fields are in the order that the script writes their keys. The tags serve the reading of a plan file.
// They do not decide how one is written: which keys an entry has depends on the list that it is in.
type planEntry struct {
	// machine marks a skip that the sweep made because this machine cannot host the review: it has no
	// clone, or Orca does not track the clone, or tracks several. It is never in a plan file.
	machine bool
	// Ref is owner/name#number.
	Ref  string `json:"ref"`
	Repo string `json:"repo"`
	// RepoRoot is the local clone, and RepoID is Orca's id for it.
	RepoRoot string `json:"repoRoot"`
	RepoID   string `json:"repoId"`
	Number   int    `json:"number"`
	URL      string `json:"url"`
	Title    string `json:"title"`
	// Author is the author's login, or nil for an author that GitHub no longer knows.
	Author *string `json:"author"`
	// Trusted says that the pull request's code may run unattended. A plan from before this field carries
	// no mark, and reads as not trusted. TrustReason says why not, and is nil for a trusted one.
	Trusted      bool    `json:"trusted"`
	TrustReason  *string `json:"trustReason"`
	HeadRefName  string  `json:"headRefName"`
	BaseRefName  string  `json:"baseRefName"`
	HeadSHA      string  `json:"headSha"`
	Additions    int     `json:"additions"`
	Deletions    int     `json:"deletions"`
	ChangedFiles int     `json:"changedFiles"`
	// Files holds the paths that the pull request changes. The plan file leaves it out: the list is what the
	// shared files are worked out from, and it is the largest thing in an entry.
	Files        []string `json:"files"`
	WorktreeName string   `json:"worktreeName"`
	// Worktree is the review worktree's path. It is nil until Orca creates the worktree, because Orca picks
	// the path.
	Worktree *string `json:"worktree"`
	TabLabel string  `json:"tabLabel"`
	// Lineage is the stack below the pull request, bottom first, with the pull request itself last.
	// Descendants holds the open pull requests that are stacked above it.
	Lineage     []stackEntry `json:"lineage"`
	Descendants []stackEntry `json:"descendants"`
	// LiveTab is the agent that already runs in the entry's worktree, or nil. OpenRun is a finished draft
	// at the head that nobody has published, PublishedRun a published round at the head, and AnswerRun a
	// round at an older head that is owed an answer. Each is nil when there is none.
	LiveTab      *liveTab `json:"liveTab"`
	OpenRun      *runRef  `json:"openRun"`
	PublishedRun *runRef  `json:"publishedRun"`
	AnswerRun    *runRef  `json:"answerRun"`
	// GithubReview and WorktreeAtHead are the two records of a review at this head that a plan reads when
	// its review command writes no loupe runs. Only such a plan's entries have the two keys.
	GithubReview   *reviewAtHead `json:"githubReview"`
	WorktreeAtHead bool          `json:"worktreeAtHead"`
	// SkipReason says why a skipped entry is not launched. Only an entry of `skipped` has it.
	SkipReason string `json:"skipReason"`
	// The four fields below are set for an entry of `launch` only. Tickets holds the entry's ticket keys,
	// and Wave is its wave, counted from 1. Overlaps holds its edges to the other pull requests of the
	// batch, and Neighbors the open pull requests outside the batch that its tickets point at.
	Tickets   []string   `json:"tickets"`
	Wave      int        `json:"wave"`
	Overlaps  []overlap  `json:"overlaps"`
	Neighbors []neighbor `json:"neighbors"`
}

// is reports whether a text that can be missing holds this value.
func is(value *string, want string) bool { return value != nil && *value == want }

// shown returns a text that can be missing, or the given word for one that is. Where the script prints such a
// text, it prints its own word for a value that is not there: undefined for a member that an object lacks,
// and null for one that is null.
func shown(value *string, missing string) string {
	if value == nil {
		return missing
	}
	return *value
}
