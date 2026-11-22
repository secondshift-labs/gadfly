package batch

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"github.com/secondshift-labs/gadfly/internal/jscompat"
	"github.com/secondshift-labs/gadfly/internal/orca"
)

// The verb `plan`: the facts of a batch of reviews. It reads what overlaps what, where each review will run,
// and what already runs, writes them to a plan file, and launches nothing. The launching is another verb, so
// that a plan can be read, and trimmed, before anything spends money. It is a port of the script's plan and
// githubReviews.

// planOpenLimit is the most open pull requests that a plan reads for one repository. The script named it
// OPEN_PR_LIMIT, and the message for a repository that reaches it still does.
const planOpenLimit = 1000

// planFacts is what a plan reads once for the whole batch, and makes the entry of each pull request from.
type planFacts struct {
	// viewer is the login that gh is logged in as.
	viewer string
	// labels holds the labels of the overlay's table, by the repository's name.
	labels map[string]string
	// clones holds the local clone of each repository of the batch, and repoIDs Orca's id for it.
	clones  map[string]string
	repoIDs map[string]string
	// open holds the open pull requests of each repository, and worktrees every worktree that Orca lists.
	open      []repoPulls
	worktrees []orcaWorktree
	// loupe is loupe's version, or no text for a review command that writes no loupe runs. runs holds
	// loupe's rounds, and is empty without loupe.
	loupe string
	runs  []loupeRun
}

// plan writes the plan file of a batch and returns its path. It writes the file itself because the path is a
// hash of the references, which the caller cannot know before the run.
func (r *run) plan(refs []string, o options) (string, error) {
	labels, err := abbrevOverrides(r.e.variable)
	if err != nil {
		return "", failure(err)
	}
	me, err := r.gh().User(r.ctx)
	if err != nil {
		return "", failure(err)
	}
	cwdRepo := r.cwdRepoSlug()
	// Two spellings of one pull request, such as `795` and a URL, would plan two agents onto one worktree.
	seen := map[string]bool{}
	var batchRefs []prRef
	var repos []string
	for _, raw := range refs {
		ref, err := r.parseRefOrDie(raw, cwdRepo)
		if err != nil {
			return "", err
		}
		if key := strings.ToLower(planRef(ref)); !seen[key] {
			seen[key] = true
			batchRefs = append(batchRefs, ref)
		}
	}
	for _, ref := range batchRefs {
		if !slices.Contains(repos, ref.Repo) {
			repos = append(repos, ref.Repo)
		}
	}

	facts := planFacts{viewer: me, labels: labels, clones: map[string]string{}, repoIDs: map[string]string{}}
	for _, repo := range repos {
		root, err := r.findClone(repo)
		if err != nil {
			return "", err
		}
		if root == "" {
			return "", fail("no local clone of %s — clone it, or set GADFLY_CLONE_ROOT", repo)
		}
		facts.clones[repo] = root
	}

	// Orca creates each review's worktree from the clone that it tracks, so a clone that Orca does not know
	// cannot host one.
	tracked, err := r.orcaRepos()
	if err != nil {
		return "", err
	}
	for _, repo := range repos {
		root := realpathOr(facts.clones[repo])
		// A repository on another host has no folder on this machine. It is passed over, because a path with
		// no text would resolve to the folder that the process runs in.
		hit := slices.IndexFunc(tracked, func(t orcaRepo) bool { return t.Path != "" && realpathOr(t.Path) == root })
		if hit < 0 {
			return "", fail("Orca does not track %s — add it with `orca repo add --path %s`", facts.clones[repo], facts.clones[repo])
		}
		facts.repoIDs[repo] = tracked[hit].ID
	}

	// `--neighbors` widens the ticket edges past the batch's own repositories, at one `gh pr list` for each
	// repository that it adds. They are never cloned and never launched, only read, so they need no local
	// checkout.
	var owners []string
	for _, repo := range repos {
		if owner, _, _ := strings.Cut(repo, "/"); !slices.Contains(owners, owner) {
			owners = append(owners, owner)
		}
	}
	extraRepos := []string{}
	for _, name := range o.neighbors {
		if !strings.Contains(name, "/") {
			// To take the first repository's owner would send a batch of several owners, or one whose first
			// entry is a fork, to a repository of the same name in the wrong organization.
			if len(owners) != 1 {
				return "", fail("--neighbors %s needs an owner: this batch spans %s", name, strings.Join(owners, ", "))
			}
			name = owners[0] + "/" + name
		}
		if !slices.Contains(repos, name) {
			extraRepos = append(extraRepos, name)
		}
	}

	// One list for each repository, and not one call for each pull request: the lineage of a stack has to see
	// open pull requests that are not in the batch, and those are the ones that a fetch of each pull request
	// would never look up.
	openPRs := jscompat.Object{}
	for _, repo := range slices.Concat(repos, extraRepos) {
		pulls, whole, err := r.planOpen(repo)
		if err != nil {
			return "", err
		}
		// A repository that is named twice is read twice, and keeps its first place, as a member of the
		// script's object did.
		if at := slices.IndexFunc(facts.open, func(p repoPulls) bool { return p.Repo == repo }); at >= 0 {
			facts.open[at].Open = pulls
		} else {
			facts.open = append(facts.open, repoPulls{Repo: repo, Open: pulls})
		}
		openPRs = withMember(openPRs, repo, whole)
	}

	// Which `KEY-nnn` forms are real tickets here is learned from how these repositories name their branches:
	// without that gate, two pull requests that only mention `UTF-8` get an edge of one ticket. The batch's
	// own repositories only: the branches of `--neighbors` would invent such edges between members of the
	// batch, which is not what that flag widens.
	var branches []string
	for _, repo := range repos {
		for _, pull := range openIn(facts.open, repo) {
			branches = append(branches, pull.HeadRefName)
		}
	}
	extraProjects, _, err := r.settings.List("batch.ticketProjects")
	if err != nil {
		return "", failure(err)
	}
	projects := projectKeysFromBranches(branches, extraProjects)

	if facts.worktrees, err = r.planWorktrees(); err != nil {
		return "", err
	}
	if facts.loupe, err = r.loupeMode(o.reviewCmd); err != nil {
		return "", err
	}
	if facts.loupe != "" {
		var list struct {
			Runs []loupeRun `json:"runs"`
		}
		if err := r.loupeList(&list); err != nil {
			return "", err
		}
		facts.runs = list.Runs
	}

	var batch, skipped []planEntry
	for _, ref := range batchRefs {
		entry, err := r.planEntryOf(ref, facts)
		if err != nil {
			return "", err
		}
		if entry.SkipReason = planSkipReason(entry, o.force); entry.SkipReason != "" {
			skipped = append(skipped, entry)
		} else {
			batch = append(batch, entry)
		}
	}

	keyed, overlaps := buildOverlaps(batch, facts.open, projects)
	// A skipped pull request already has an agent or a draft on it, so it is not something for a neighbor's
	// reviewer to treat as background that nobody reviewed.
	requested := map[string]bool{}
	for _, entry := range slices.Concat(batch, skipped) {
		requested[entry.Ref] = true
	}
	neighbors := buildNeighbors(keyed, facts.open, projects, requested)
	placed := assignWaves(keyed, facts.open, o.max)

	batchRefNames := make([]string, len(batchRefs))
	for i, ref := range batchRefs {
		batchRefNames[i] = planRef(ref)
	}
	id := batchId(batchRefNames)
	planPath := r.planPath(id)

	withLoupe := facts.loupe != ""
	waves := 0
	launch := make([]jscompat.Object, len(placed))
	for i, entry := range placed {
		waves = max(waves, entry.Wave)
		launch[i] = append(planEntryObject(entry, withLoupe),
			jscompat.Member{Key: "tickets", Value: entry.Tickets},
			jscompat.Member{Key: "wave", Value: entry.Wave},
			jscompat.Member{Key: "overlaps", Value: planOverlaps(overlaps[entry.Ref])},
			jscompat.Member{Key: "neighbors", Value: planNeighbors(neighbors[entry.Ref])},
		)
	}
	skips := make([]jscompat.Object, len(skipped))
	for i, entry := range skipped {
		skips[i] = append(planEntryObject(entry, withLoupe), jscompat.Member{Key: "skipReason", Value: entry.SkipReason})
	}
	ticketProjects := make([]string, 0, len(projects))
	for project := range projects {
		ticketProjects = append(ticketProjects, project)
	}
	slices.SortFunc(ticketProjects, compare16)

	// A second plan, after a skip was trimmed, is routine and lands on this same path. To drop `launched`
	// there would open a tab again on every pull request of a wave that already runs. `launch` and `wait`
	// both look an entry up by its ref, so one whose ref left the plan is ignored.
	launched, err := existingLaunched(planPath)
	if err != nil {
		return "", err
	}
	body := jscompat.Object{
		{Key: "batch_id", Value: id},
		{Key: "plan_path", Value: planPath},
		{Key: "viewer", Value: me},
		{Key: "review_cmd", Value: o.reviewCmd},
		{Key: "loupe", Value: planText(facts.loupe)},
		{Key: "ticket_projects", Value: ticketProjects},
		{Key: "neighbor_repos", Value: extraRepos},
		{Key: "force", Value: o.force},
		{Key: "max_concurrent", Value: o.max},
		{Key: "waves", Value: waves},
		{Key: "launch", Value: launch},
		{Key: "skipped", Value: skips},
		{Key: "open_prs", Value: openPRs},
		{Key: "launched", Value: launched},
	}
	if err := writePlanFile(planPath, append(jscompat.Marshal(body), '\n')); err != nil {
		return "", err
	}
	return planPath, nil
}

// planRef writes a reference as the plan names a pull request: owner/name#number.
func planRef(ref prRef) string {
	return ref.Repo + "#" + strconv.Itoa(ref.Number)
}

// planListed is one open pull request as `gh pr list` gives it.
type planListed struct {
	Number            int         `json:"number"`
	HeadRefName       string      `json:"headRefName"`
	BaseRefName       string      `json:"baseRefName"`
	Title             *string     `json:"title"`
	Author            *planAuthor `json:"author"`
	IsDraft           bool        `json:"isDraft"`
	IsCrossRepository bool        `json:"isCrossRepository"`
}

// planAuthor is a pull request's author as gh gives it. The plan keeps the login alone.
type planAuthor struct {
	Login *string `json:"login"`
}

// login returns the author's login, or nil where gh gave no author or no login.
func (a *planAuthor) login() *string {
	if a == nil {
		return nil
	}
	return a.Login
}

// planOpen reads the open pull requests of one repository. It returns them twice: as the decision modules
// take them, and as the plan file holds them under `open_prs`. The second is what gh printed for each pull
// request, with every key in the place that gh gave it, the author's login in the author's place, and
// `headIsDefault` added last.
func (r *run) planOpen(repo string) ([]openPR, []jscompat.Object, error) {
	var raw json.RawMessage
	if err := r.gh().OpenPulls(r.ctx, repo, planOpenLimit, &raw); err != nil {
		return nil, nil, failure(err)
	}
	listed, whole, err := planListOf(repo, raw)
	if err != nil {
		return nil, nil, err
	}
	// gh cuts the list at the limit without a word, and a lineage with holes in it hands an agent the wrong
	// stack.
	if len(listed) >= planOpenLimit {
		return nil, nil, fail("%s has %d or more open PRs — raise OPEN_PR_LIMIT in review-batch", repo, planOpenLimit)
	}
	defaultBranch, err := r.gh().DefaultBranch(r.ctx, repo)
	if err != nil {
		return nil, nil, failure(err)
	}
	pulls := make([]openPR, len(listed))
	for i, pull := range listed {
		login := pull.Author.login()
		headIsDefault := !pull.IsCrossRepository && pull.HeadRefName == defaultBranch
		pulls[i] = openPR{
			Number:            pull.Number,
			HeadRefName:       pull.HeadRefName,
			BaseRefName:       pull.BaseRefName,
			Title:             pull.Title,
			Author:            login,
			IsDraft:           pull.IsDraft,
			IsCrossRepository: pull.IsCrossRepository,
			HeadIsDefault:     headIsDefault,
		}
		whole[i] = withMember(withMember(whole[i], "author", planNullable(login)), "headIsDefault", headIsDefault)
	}
	return pulls, whole, nil
}

// planListOf reads what `gh pr list` printed for a repository, twice: into the fields that a plan reads, and
// as the objects that gh printed, each key in its place. The two lists have one entry for each pull request,
// in gh's order.
//
// The script went on with an answer that is no list of objects, and stopped in Node's own words at the first
// use of it. This stops with one line.
func planListOf(repo string, raw json.RawMessage) ([]planListed, []jscompat.Object, error) {
	if raw == nil {
		return nil, nil, fail("gh pr list --repo printed nothing for %s, where the list of its open pull requests was expected", repo)
	}
	unparseable := func(detail string) error {
		return fail("gh pr list --repo returned unparseable JSON: %s", detail)
	}
	parsed, err := jscompat.Parse(raw)
	if err != nil {
		return nil, nil, unparseable(err.Error())
	}
	items, isList := parsed.([]any)
	if !isList {
		return nil, nil, unparseable("the answer for " + repo + " is no list of pull requests")
	}
	whole := make([]jscompat.Object, len(items))
	for i, item := range items {
		object, isObject := item.(jscompat.Object)
		if !isObject {
			return nil, nil, unparseable("an entry of the list for " + repo + " is no pull request")
		}
		whole[i] = object
	}
	var listed []planListed
	if err := json.Unmarshal(raw, &listed); err != nil {
		return nil, nil, unparseable(err.Error())
	}
	return listed, whole, nil
}

// planWorktrees returns every worktree that Orca lists. The collision check reads them, so a list that Orca
// cut short stops the plan: it is a check with holes in it.
//
// An answer that cannot be read as that list stops the plan too. The script read it member by member, and
// took one of another form for no worktrees at all, which is the answer that launches onto a live review.
func (r *run) planWorktrees() ([]orcaWorktree, error) {
	const limit = "10000"
	result, err := r.orcaOrDie("worktree ps", orca.With("limit", limit))
	if err != nil {
		return nil, err
	}
	var ps struct {
		Truncated  bool            `json:"truncated"`
		Worktrees  *[]orcaWorktree `json:"worktrees"`
		TotalCount *float64        `json:"totalCount"`
	}
	if !decoded(result, &ps) {
		return nil, fail("orca worktree ps --limit %s gave an answer that cannot be read as a list of worktrees — check `orca status`", limit)
	}
	if ps.Truncated {
		// A count or a total that is not there is printed as the script printed it.
		listed, total := "undefined", "undefined"
		if ps.Worktrees != nil {
			listed = strconv.Itoa(len(*ps.Worktrees))
		}
		if ps.TotalCount != nil {
			total = jscompat.Number(*ps.TotalCount)
		}
		return nil, fail("orca worktree ps truncated at %s of %s — raise its --limit here", listed, total)
	}
	if ps.Worktrees == nil {
		return nil, nil
	}
	return *ps.Worktrees, nil
}

// planView is what a plan reads of one pull request from `gh pr view`.
type planView struct {
	URL          string      `json:"url"`
	Title        string      `json:"title"`
	Author       *planAuthor `json:"author"`
	HeadRefName  string      `json:"headRefName"`
	BaseRefName  string      `json:"baseRefName"`
	HeadRefOid   string      `json:"headRefOid"`
	Additions    int         `json:"additions"`
	Deletions    int         `json:"deletions"`
	ChangedFiles int         `json:"changedFiles"`
}

// planEntryOf gathers the facts of one pull request of the batch: what GitHub says of it, whether its code
// may run unattended, the worktree that an earlier round left, and each record of a review at its head. The
// entry's SkipReason is not set here.
func (r *run) planEntryOf(ref prRef, facts planFacts) (planEntry, error) {
	repo, number := ref.Repo, ref.Number
	var view *planView
	if err := r.gh().PullView(r.ctx, repo, number, &view); err != nil {
		return planEntry{}, failure(err)
	}
	// The script read the members of an answer that is not there, and stopped in Node's own words.
	if view == nil {
		return planEntry{}, fail("gh pr view %d printed nothing for %s, where the pull request was expected", number, repo)
	}
	// `gh pr view` has no author association, so the trust check reads the pull request of the REST API.
	var pull *restPull
	if err := r.gh().Pull(r.ctx, repo, number, &pull); err != nil {
		return planEntry{}, failure(err)
	}
	trusted := prTrust(pull)
	files, err := r.gh().PullFiles(r.ctx, repo, number)
	if err != nil {
		return planEntry{}, failure(err)
	}

	// One `show` for each round of this pull request that is not published, and for no other: `list` carries
	// no head, no summary and no notes, and a published round can never collide.
	factsByRef := map[string]*loupeFacts{}
	var published []loupeRun
	for _, round := range roundsOf(facts.runs, repo, number) {
		if round.State == "published" {
			published = append(published, round)
			continue
		}
		if factsByRef[round.Ref], err = r.planRoundFacts(round.Ref); err != nil {
			return planEntry{}, err
		}
	}
	// One more `show`, for the newest published round only, and not one for each round: its head is the only
	// thing that decides whether this pull request was already reviewed where it now stands.
	if newest := newestRound(published); newest != nil {
		if factsByRef[newest.Ref], err = r.planRoundFacts(newest.Ref); err != nil {
			return planEntry{}, err
		}
	}

	repoID := facts.repoIDs[repo]
	worktreeName := worktreeNameFor(repo, number, facts.labels)
	existing := findReviewWorktree(facts.worktrees, repoID, number, worktreeName)
	// Null until Orca creates it: Orca picks the path, so a worktree that is not made yet has none to record.
	var worktree *string
	if existing != nil {
		worktreeName = basename(existing.Path)
		worktree = &existing.Path
	}
	open := openIn(facts.open, repo)
	entry := planEntry{
		Ref:          planRef(ref),
		Repo:         repo,
		RepoRoot:     facts.clones[repo],
		RepoID:       repoID,
		Number:       number,
		URL:          view.URL,
		Title:        view.Title,
		Author:       view.Author.login(),
		Trusted:      trusted.Trusted,
		TrustReason:  trusted.Reason,
		HeadRefName:  view.HeadRefName,
		BaseRefName:  view.BaseRefName,
		HeadSHA:      view.HeadRefOid,
		Additions:    view.Additions,
		Deletions:    view.Deletions,
		ChangedFiles: view.ChangedFiles,
		Files:        files,
		WorktreeName: worktreeName,
		Worktree:     worktree,
		TabLabel:     tabLabelFor(repo, number, facts.labels),
		Lineage:      lineage(number, open),
		Descendants:  descendants(number, open),
		LiveTab:      findLiveTab(existing),
		OpenRun:      runCollision(facts.runs, repo, number, factsByRef, view.HeadRefOid),
		PublishedRun: publishedCollision(facts.runs, repo, number, factsByRef, view.HeadRefOid),
		AnswerRun:    answerRound(facts.runs, repo, number, factsByRef, view.HeadRefOid),
	}
	if facts.loupe != "" {
		return entry, nil
	}
	// Without loupe, GitHub and the review worktree are the only records of a review that already ran.
	reviews, err := r.githubReviews(repo, number)
	if err != nil {
		return planEntry{}, err
	}
	entry.GithubReview = githubReviewAtHead(reviews, facts.viewer, view.HeadRefOid)
	// A review that posts nothing leaves no record on GitHub, so without this a second sweep launches the
	// pull request again at the same head. The launch moves the worktree to the pull request's head, so HEAD
	// there says that a review was launched at it.
	if existing != nil && existing.Path != "" {
		head, ok := r.tryGit(inTree(existing.Path, "rev-parse", "HEAD")...)
		entry.WorktreeAtHead = ok && head == view.HeadRefOid
	}
	return entry, nil
}

// planRoundFacts reads one loupe round with `show`, and reduces it to what the routing of a round needs.
func (r *run) planRoundFacts(ref string) (*loupeFacts, error) {
	var show loupeShow
	if err := r.loupeShow(ref, &show); err != nil {
		return nil, err
	}
	return roundFacts(&show), nil
}

// planSkipReason says why a pull request is not launched, or returns no text for one that is.
//
// Live work outranks finished work: an agent in the worktree, then a draft that nobody has published, then a
// review that already ran at this very head. `--force` reaches only the finished ones. The first two mean two
// agents that fight over one index, or a draft whose work would be lost.
func planSkipReason(entry planEntry, force bool) string {
	switch {
	case entry.LiveTab != nil:
		// An agent that is live has a worktree, so the path is there.
		return "live agent " + entry.LiveTab.PaneID + " (" + entry.LiveTab.AgentStatus + ") in " + shown(entry.Worktree, "")
	case entry.OpenRun != nil:
		return "draft ready for review — run loupe review " + entry.OpenRun.Ref
	case entry.PublishedRun != nil && !force:
		return "already reviewed at this head — loupe run " + entry.PublishedRun.Ref
	case entry.GithubReview != nil && !force:
		return "already reviewed at this head on GitHub — review " + strconv.FormatInt(entry.GithubReview.ID, 10) + " (" + entry.GithubReview.State + ")"
	case entry.WorktreeAtHead && !force:
		return "already launched in worktree " + entry.WorktreeName + " at this head — check its terminal, --force relaunches"
	}
	return ""
}

// githubReviews returns the reviews of a pull request on GitHub. gh prints each page as a list of its own, so
// the call's filter prints one JSON object to a line.
//
// The script did not catch a line that is no JSON, and stopped with Node's trace. This stops with one line.
func (r *run) githubReviews(repo string, number int) ([]prReview, error) {
	lines, err := r.gh().PullReviews(r.ctx, repo, number)
	if err != nil {
		return nil, failure(err)
	}
	reviews := make([]prReview, len(lines))
	for i, line := range lines {
		if err := json.Unmarshal([]byte(line), &reviews[i]); err != nil {
			return nil, fail("gh api repos/%s/pulls/%d/reviews --paginate returned unparseable JSON: %s", repo, number, err.Error())
		}
	}
	return reviews, nil
}

// planText is a text as the plan file holds it where the script's value is a text or null: null for no text.
func planText(text string) any {
	if text == "" {
		return nil
	}
	return text
}

// planNullable is a text that can be missing as the plan file holds it: null for a missing one.
func planNullable(text *string) any {
	if text == nil {
		return nil
	}
	return *text
}

// planEntryObject is a pull request's entry as the plan file holds it, with the keys in the script's order.
// The list of the pull request's files is left out: it is what the shared files are worked out from, and it
// is the largest thing in an entry. The two records of a review without loupe are members only of a plan
// whose review command writes no loupe runs.
//
// A caller adds what its list has more: the reason of a skip, or the tickets, the wave and the edges of a
// launch.
func planEntryObject(entry planEntry, withLoupe bool) jscompat.Object {
	var liveTab any
	if entry.LiveTab != nil {
		liveTab = jscompat.Object{
			{Key: "pane_id", Value: entry.LiveTab.PaneID},
			{Key: "agent_status", Value: entry.LiveTab.AgentStatus},
		}
	}
	object := jscompat.Object{
		{Key: "ref", Value: entry.Ref},
		{Key: "repo", Value: entry.Repo},
		{Key: "repoRoot", Value: entry.RepoRoot},
		{Key: "repoId", Value: entry.RepoID},
		{Key: "number", Value: entry.Number},
		{Key: "url", Value: entry.URL},
		{Key: "title", Value: entry.Title},
		{Key: "author", Value: planNullable(entry.Author)},
		{Key: "trusted", Value: entry.Trusted},
		{Key: "trustReason", Value: planNullable(entry.TrustReason)},
		{Key: "headRefName", Value: entry.HeadRefName},
		{Key: "baseRefName", Value: entry.BaseRefName},
		{Key: "headSha", Value: entry.HeadSHA},
		{Key: "additions", Value: entry.Additions},
		{Key: "deletions", Value: entry.Deletions},
		{Key: "changedFiles", Value: entry.ChangedFiles},
		{Key: "worktreeName", Value: entry.WorktreeName},
		{Key: "worktree", Value: planNullable(entry.Worktree)},
		{Key: "tabLabel", Value: entry.TabLabel},
		{Key: "lineage", Value: planStack(entry.Lineage)},
		{Key: "descendants", Value: planStack(entry.Descendants)},
		{Key: "liveTab", Value: liveTab},
		{Key: "openRun", Value: planRun(entry.OpenRun)},
		{Key: "publishedRun", Value: planRun(entry.PublishedRun)},
		{Key: "answerRun", Value: planRun(entry.AnswerRun)},
	}
	if withLoupe {
		return object
	}
	var review any
	if entry.GithubReview != nil {
		review = jscompat.Object{
			{Key: "id", Value: entry.GithubReview.ID},
			{Key: "state", Value: entry.GithubReview.State},
		}
	}
	return append(object,
		jscompat.Member{Key: "githubReview", Value: review},
		jscompat.Member{Key: "worktreeAtHead", Value: entry.WorktreeAtHead},
	)
}

// planStack is a lineage or a list of descendants as the plan file holds it.
func planStack(stack []stackEntry) []jscompat.Object {
	list := make([]jscompat.Object, len(stack))
	for i, pull := range stack {
		list[i] = jscompat.Object{
			{Key: "number", Value: pull.Number},
			{Key: "head", Value: pull.Head},
			{Key: "base", Value: pull.Base},
		}
	}
	return list
}

// planRun is a loupe round as the plan file names one: an object with its ref, or null for none.
func planRun(round *runRef) any {
	if round == nil {
		return nil
	}
	return jscompat.Object{{Key: "ref", Value: round.Ref}}
}

// planPairs is a list of pairs of ticket keys as the plan file holds it: a list of lists of two.
func planPairs(pairs [][2]string) []any {
	list := make([]any, len(pairs))
	for i, pair := range pairs {
		list[i] = []string{pair[0], pair[1]}
	}
	return list
}

// planOverlaps is the edges of one pull request to the others of the batch, as the plan file holds them. An
// edge carries the one list that its kind has, and an edge of a stack carries none.
func planOverlaps(edges []overlap) []jscompat.Object {
	list := make([]jscompat.Object, len(edges))
	for i, edge := range edges {
		object := jscompat.Object{{Key: "kind", Value: edge.Kind}, {Key: "other", Value: edge.Other}}
		switch edge.Kind {
		case sameTicket:
			object = append(object, jscompat.Member{Key: "tickets", Value: edge.Tickets})
		case ticketFamilyKind:
			object = append(object, jscompat.Member{Key: "pairs", Value: planPairs(edge.Pairs)})
		case sharedFilesKind:
			object = append(object, jscompat.Member{Key: "files", Value: edge.Files})
		case crossRepoKind:
			object = append(object, jscompat.Member{Key: "projects", Value: edge.Projects})
		}
		list[i] = object
	}
	return list
}

// planNeighbors is the open pull requests outside the batch that one pull request's tickets point at, as the
// plan file holds them.
func planNeighbors(neighbors []neighbor) []jscompat.Object {
	list := make([]jscompat.Object, len(neighbors))
	for i, card := range neighbors {
		object := jscompat.Object{
			{Key: "kind", Value: card.Kind},
			{Key: "ref", Value: card.Ref},
			{Key: "title", Value: planNullable(card.Title)},
			{Key: "author", Value: planNullable(card.Author)},
		}
		if card.Kind == sameTicket {
			object = append(object, jscompat.Member{Key: "tickets", Value: card.Tickets})
		} else {
			object = append(object, jscompat.Member{Key: "pairs", Value: planPairs(card.Pairs)})
		}
		list[i] = object
	}
	return list
}
