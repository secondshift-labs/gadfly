package batch

import (
	"reflect"
	"slices"
	"strconv"
	"testing"
)

// These are the cases of the batch script's overlap.test.js, with the same pull requests and the same
// expected values.

func openPull(number int, head, base, title string) openPR {
	return openPR{Number: number, HeadRefName: head, BaseRefName: base, Title: str(title)}
}

func openPullBy(author string, number int, head, title string) openPR {
	return openPR{Number: number, HeadRefName: head, BaseRefName: "main", Title: str(title), Author: str(author)}
}

// The case that the skill was written for: two repositories, one stack of four with two pull requests that
// nobody asked about in its middle, and a ticket family across the two repositories.
var (
	waOpen = []openPR{
		openPull(795, "feat/DEF-518-toast-mfe", "main", "DEF-518 provide the toast helper"),
		openPull(796, "feat/DEF-518-toast-bi", "feat/DEF-518-toast-mfe", "DEF-518 cut every toast over"),
		openPull(800, "feat/GHI-846-post-scoping", "feat/DEF-518-toast-bi", "GHI-846 scope added posts"),
		openPull(801, "feat/GHI-846-loadall-gate", "feat/GHI-846-post-scoping", "GHI-846 gate loadAll"),
		openPull(802, "feat/GHI-846-stale-indicator", "feat/GHI-846-loadall-gate", "GHI-846 flag stale reports"),
		openPull(803, "feat/GHI-846-in-segment-modal", "feat/GHI-846-stale-indicator", "GHI-846 rebuild the modal"),
	}
	ukOpen = []openPR{
		openPull(268, "feat/DEF-519-toast-link-actions", "main", "DEF-519 add link actions"),
		openPull(269, "feat/DEF-520-select-option-groups", "feat/DEF-519-toast-link-actions", "DEF-520 group options"),
		openPull(271, "feat/DEF-522-test-selector-contract", "main", "DEF-522 test selector contract"),
	}
)

// numbersOf lists the numbers of a stack's entries.
func numbersOf(entries []stackEntry) []int {
	numbers := []int{}
	for _, e := range entries {
		numbers = append(numbers, e.Number)
	}
	return numbers
}

// setOf is the set of the given keys, as the script's tests build one.
func setOf(keys ...string) map[string]bool {
	set := map[string]bool{}
	for _, key := range keys {
		set[key] = true
	}
	return set
}

func sortedKeys(set map[string]bool) []string {
	keys := []string{}
	for key := range set {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

func TestTicketKeysComeFromTheTitleAndTheBranch(t *testing.T) {
	for _, c := range []struct {
		title, head string
		want        []string
	}{
		{"DEF-504 DEF-505 reconcile", "fix/DEF-504-devbox", []string{"DEF-504", "DEF-505"}},
		{"no ticket here", "feat/GHI-846-modal", []string{"GHI-846"}},
		{"bump to v2-3", "chore/bump", []string{}},
	} {
		if got := ticketKeys(c.title, c.head, nil); !reflect.DeepEqual(got, c.want) {
			t.Errorf("ticketKeys(%q, %q) = %q, want %q", c.title, c.head, got, c.want)
		}
	}
}

// KEY-nnn is also the form of every standard. With no gate, two pull requests that have nothing to do with
// each other and both name UTF-8 get an edge of a shared ticket: a dependency that does not exist, told to
// a reviewer as if it did.
func TestACitedStandardIsNotATicket(t *testing.T) {
	for _, title := range []string{"fix UTF-8 handling in export", "switch to SHA-256", "HTTP-2 upgrade", "per RFC-2119", "see ADR-021"} {
		if got := ticketKeys(title, "chore/x", nil); len(got) != 0 {
			t.Errorf("ticketKeys(%q) = %q, want none", title, got)
		}
	}
}

func TestTheProjectCorpusIsLearnedFromBranchNames(t *testing.T) {
	// The script's last branch is null, which is no text here.
	branches := []string{"feat/DEF-518-toast-mfe", "feat/GHI-846-post-scoping", "chore/no-ticket", ""}
	projects := projectKeysFromBranches(branches, nil)
	if got := sortedKeys(projects); !reflect.DeepEqual(got, []string{"DEF", "GHI"}) {
		t.Errorf("the projects are %q, want DEF and GHI", got)
	}

	// A prefix that no branch uses stays out, so that prose cannot make a ticket.
	if got := ticketKeys("ABC-351 consent UI", "chore/x", projects); len(got) != 0 {
		t.Errorf("a prefix of no branch: %q", got)
	}
	if got := ticketKeys("DEF-518 toast", "chore/x", projects); !reflect.DeepEqual(got, []string{"DEF-518"}) {
		t.Errorf("a prefix of a branch: %q", got)
	}

	// A project with no open pull request yet needs the override, or it is passed over in silence.
	withOverride := projectKeysFromBranches(branches, []string{"abc, devx"})
	if got := ticketKeys("ABC-351 consent UI", "chore/x", withOverride); !reflect.DeepEqual(got, []string{"ABC-351"}) {
		t.Errorf("a prefix of the override: %q", got)
	}
}

func TestAStackEdgeIsBaseRefEqualsHeadRefNotANameMatch(t *testing.T) {
	edges := stackEdges(waOpen)
	childOf := func(child int) int {
		return slices.IndexFunc(edges, func(e stackEdge) bool { return e.Child == child })
	}
	if i := childOf(796); i < 0 || edges[i] != (stackEdge{Parent: 795, Child: 796}) {
		t.Errorf("the edges %+v lack 795 as the parent of 796", edges)
	}
	// #795 sits on main, so it has no parent.
	if childOf(795) >= 0 {
		t.Errorf("the edges %+v give 795 a parent", edges)
	}
}

func TestADefaultBranchOrForkHeadIsNeverAStackParent(t *testing.T) {
	open := []openPR{
		{Number: 1, HeadRefName: "main", BaseRefName: "production", HeadIsDefault: true},
		{Number: 2, HeadRefName: "feat", BaseRefName: "main"},
		{Number: 3, HeadRefName: "patch-1", BaseRefName: "main", IsCrossRepository: true},
		{Number: 4, HeadRefName: "fix", BaseRefName: "patch-1"},
	}
	if got := stackEdges(open); len(got) != 0 {
		t.Errorf("stackEdges = %+v, want none", got)
	}
	for _, number := range []int{2, 4} {
		if got := numbersOf(lineage(number, open)); !reflect.DeepEqual(got, []int{number}) {
			t.Errorf("the lineage of %d is %v", number, got)
		}
	}
	for _, number := range []int{1, 3} {
		if got := descendants(number, open); len(got) != 0 {
			t.Errorf("the descendants of %d are %+v, want none", number, got)
		}
	}
}

// A queue shows #803 beside #800. To compare #803 with the head of #800 makes the agent report the code of
// #801 and #802 as this pull request's.
func TestLineageExposesThePRsBetweenTwoBatchMembers(t *testing.T) {
	if got := numbersOf(lineage(803, waOpen)); !reflect.DeepEqual(got, []int{795, 796, 800, 801, 802, 803}) {
		t.Errorf("the lineage of 803 is %v", got)
	}
}

// A review of #796 alone has no overlaps, and its lineage looks down at #795. Nothing else says that four
// pull requests are already stacked on this head.
func TestDescendantsExposeTheChildrenABatchNeverAskedAbout(t *testing.T) {
	for _, c := range []struct {
		number int
		open   []openPR
		want   []int
	}{
		{796, waOpen, []int{800, 801, 802, 803}},
		// The top of the stack has none.
		{803, waOpen, []int{}},
		// A pull request off main with nothing on it.
		{271, ukOpen, []int{}},
		{268, ukOpen, []int{269}},
	} {
		if got := numbersOf(descendants(c.number, c.open)); !reflect.DeepEqual(got, c.want) {
			t.Errorf("the descendants of %d are %v, want %v", c.number, got, c.want)
		}
	}
}

func TestDescendantsFlattenABranchingStackBreadthFirst(t *testing.T) {
	forked := []openPR{
		{Number: 10, HeadRefName: "base", BaseRefName: "main"},
		{Number: 11, HeadRefName: "left", BaseRefName: "base"},
		{Number: 12, HeadRefName: "right", BaseRefName: "base"},
		{Number: 13, HeadRefName: "leaf", BaseRefName: "left"},
	}
	if got := numbersOf(descendants(10, forked)); !reflect.DeepEqual(got, []int{11, 12, 13}) {
		t.Errorf("the descendants of 10 are %v", got)
	}
}

func TestTicketFamilyCatchesOnePushSpreadAcrossAdjacentTickets(t *testing.T) {
	if got := ticketFamily([]string{"DEF-518"}, []string{"DEF-519"}); !reflect.DeepEqual(got, [][2]string{{"DEF-518", "DEF-519"}}) {
		t.Errorf("two tickets that follow each other: %q", got)
	}
	for why, b := range map[string]string{
		"far apart is not a family":                        "DEF-540",
		"different projects are not a family":              "GHI-519",
		"the same key is same-ticket, reported on its own": "DEF-518",
	} {
		if got := ticketFamily([]string{"DEF-518"}, []string{b}); len(got) != 0 {
			t.Errorf("%s: %q", why, got)
		}
	}
}

func TestSharedFilesAreTheIntersectionSorted(t *testing.T) {
	if got := sharedFiles([]string{"b.vue", "a.js"}, []string{"a.js", "c.ts", "b.vue"}); !reflect.DeepEqual(got, []string{"a.js", "b.vue"}) {
		t.Errorf("sharedFiles = %q", got)
	}
	if got := sharedFiles([]string{}, []string{"a.js"}); len(got) != 0 {
		t.Errorf("sharedFiles with an empty list = %q", got)
	}
}

// edgesOf lists the edges of one pull request as kind:other, sorted.
func edgesOf(overlaps map[string][]overlap, ref string) []string {
	edges := []string{}
	for _, o := range overlaps[ref] {
		edges = append(edges, o.Kind+":"+o.Other)
	}
	slices.Sort(edges)
	return edges
}

func TestOverlapsAreSymmetricAndNameTheReason(t *testing.T) {
	batch := []planEntry{
		{Ref: "o/wa#795", Repo: "o/wa", Number: 795, Title: *waOpen[0].Title, HeadRefName: waOpen[0].HeadRefName, Files: []string{"toast.js"}},
		{Ref: "o/wa#796", Repo: "o/wa", Number: 796, Title: *waOpen[1].Title, HeadRefName: waOpen[1].HeadRefName, Files: []string{"toast.js", "bi.vue"}},
		{Ref: "o/uk#268", Repo: "o/uk", Number: 268, Title: *ukOpen[0].Title, HeadRefName: ukOpen[0].HeadRefName, Files: []string{"toast.vue"}},
	}
	_, overlaps := buildOverlaps(batch, []repoPulls{{"o/wa", waOpen}, {"o/uk", ukOpen}}, nil)

	for _, c := range []struct{ ref, edge string }{
		{"o/wa#796", "stack-parent:o/wa#795"},
		{"o/wa#795", "stack-child:o/wa#796"},
		// Both carry DEF-518.
		{"o/wa#795", "same-ticket:o/wa#796"},
		// Both edit toast.js.
		{"o/wa#795", "shared-files:o/wa#796"},
		// The edge across repositories that no other signal finds: two repositories, and no shared key.
		{"o/uk#268", "ticket-family:o/wa#795"},
	} {
		if edges := edgesOf(overlaps, c.ref); !slices.Contains(edges, c.edge) {
			t.Errorf("the edges of %s are %q, and lack %s", c.ref, edges, c.edge)
		}
	}
	// Shared files count inside one repository only.
	if slices.ContainsFunc(overlaps["o/uk#268"], func(o overlap) bool { return o.Kind == "shared-files" }) {
		t.Errorf("the edges of o/uk#268 hold shared files: %+v", overlaps["o/uk#268"])
	}
}

// The pair that got past every edge above it: wa#865 (ABC-439) calls mc#37 (ABC-340), two halves of one
// feature that are 99 ticket numbers apart. A read of the titles caught it, and nothing in the graph did.
func TestSameProjectInTwoReposIsACandidateEdgeHoweverFarApartTheTickets(t *testing.T) {
	batch := []planEntry{
		{Ref: "o/wa#865", Repo: "o/wa", Number: 865, Title: "ABC-439 call the channel endpoint", HeadRefName: "feat/ABC-439-channels"},
		{Ref: "o/mc#37", Repo: "o/mc", Number: 37, Title: "ABC-340 serve brand channels", HeadRefName: "feat/ABC-340-channels-api"},
	}
	_, overlaps := buildOverlaps(batch, []repoPulls{{"o/wa", []openPR{}}, {"o/mc", []openPR{}}}, setOf("ABC"))

	// A family window of 99 would make an edge of every pair of ABC.
	if got := ticketFamily([]string{"ABC-439"}, []string{"ABC-340"}); len(got) != 0 {
		t.Errorf("ABC-439 and ABC-340 are a family: %q", got)
	}
	for ref, other := range map[string]string{"o/wa#865": "o/mc#37", "o/mc#37": "o/wa#865"} {
		want := []overlap{{Kind: "cross-repo-project", Other: other, Projects: []string{"ABC"}}}
		if got := overlaps[ref]; !reflect.DeepEqual(got, want) {
			t.Errorf("the edges of %s are %+v, want %+v", ref, got, want)
		}
	}
}

func TestTheCrossRepoCandidateNeverCompetesWithAStrongerEdge(t *testing.T) {
	same := func(number int, repo, title, head string) planEntry {
		return planEntry{Ref: "o/" + repo + "#" + strconv.Itoa(number), Repo: "o/" + repo, Number: number, Title: title, HeadRefName: head}
	}
	none := []openPR{}

	// In one repository, shared files, the stack and the family already own the pair. The candidate is for
	// two repositories only: inside one, this is just two tickets.
	_, inRepo := buildOverlaps(
		[]planEntry{same(1, "wa", "ABC-439 a", "feat/ABC-439-a"), same(2, "wa", "ABC-340 b", "feat/ABC-340-b")},
		[]repoPulls{{"o/wa", none}}, setOf("ABC"))
	if got, ok := inRepo["o/wa#1"]; !ok || len(got) != 0 {
		t.Errorf("in one repository: %+v", got)
	}

	// Across repositories and already linked by a shared key: one bullet, the stronger one.
	_, keyed := buildOverlaps(
		[]planEntry{same(1, "wa", "ABC-439 a", "feat/ABC-439-a"), same(2, "mc", "ABC-439 b", "feat/ABC-439-b")},
		[]repoPulls{{"o/wa", none}, {"o/mc", none}}, setOf("ABC"))
	if got := edgesOf(keyed, "o/wa#1"); !reflect.DeepEqual(got, []string{"same-ticket:o/mc#2"}) {
		t.Errorf("with a shared key: %q", got)
	}

	// Across repositories with two projects: no candidate at all.
	_, unrelated := buildOverlaps(
		[]planEntry{same(1, "wa", "ABC-439 a", "feat/ABC-439-a"), same(2, "mc", "DEF-12 b", "feat/DEF-12-b")},
		[]repoPulls{{"o/wa", none}, {"o/mc", none}}, setOf("ABC", "DEF"))
	if got, ok := unrelated["o/wa#1"]; !ok || len(got) != 0 {
		t.Errorf("with two projects: %+v", got)
	}
}

func TestTheSharedProjectPrefixesAreReportedAndAPRWithNoTicketHasNone(t *testing.T) {
	a := planEntry{Repo: "o/wa", Tickets: []string{"ABC-439", "DEF-12"}}
	b := planEntry{Repo: "o/mc", Tickets: []string{"DEF-900", "ABC-340"}}
	if got := crossRepoProject(a, b); !reflect.DeepEqual(got, []string{"ABC", "DEF"}) {
		t.Errorf("crossRepoProject = %q", got)
	}
	sameRepo := b
	sameRepo.Repo = "o/wa"
	if got := crossRepoProject(a, sameRepo); len(got) != 0 {
		t.Errorf("in one repository: %q", got)
	}
	if got := crossRepoProject(a, planEntry{Repo: "o/mc", Tickets: []string{}}); len(got) != 0 {
		t.Errorf("with no ticket: %q", got)
	}
}

func TestWavesGoBottomOfStackFirstAndRespectTheCap(t *testing.T) {
	batch := []planEntry{}
	for _, n := range []int{795, 796, 800, 803} {
		batch = append(batch, planEntry{Ref: "o/wa#" + strconv.Itoa(n), Repo: "o/wa", Number: n})
	}
	waved := assignWaves(batch, []repoPulls{{"o/wa", waOpen}}, 2)
	numbers, waves := []int{}, []int{}
	for _, pr := range waved {
		numbers, waves = append(numbers, pr.Number), append(waves, pr.Wave)
	}
	if !reflect.DeepEqual(numbers, []int{795, 796, 800, 803}) || !reflect.DeepEqual(waves, []int{1, 1, 2, 2}) {
		t.Errorf("the order is %v in the waves %v", numbers, waves)
	}
}

func TestAPRWhoseBaseIsNotAnOpenPRStillGetsAWave(t *testing.T) {
	batch := []planEntry{{Ref: "o/uk#271", Repo: "o/uk", Number: 271}}
	if waved := assignWaves(batch, []repoPulls{{"o/uk", ukOpen}}, 4); len(waved) != 1 || waved[0].Wave != 1 {
		t.Errorf("assignWaves = %+v", waved)
	}
}

// The case that neighbors were written for: one pull request that is launched alone, with its ticket
// siblings outside the batch, where overlaps inside a batch cannot see them.
var (
	abcOpen = []openPR{
		openPullBy("alice", 759, "feat/ABC-351-consent-modal", "ABC-351 consent modal"),
		openPullBy("sam", 758, "feat/ABC-351-drawer-root", "ABC-351 drawer root route"),
		openPullBy("sam", 654, "feat/ABC-334-ycp-card", "ABC-334 creator partnerships card"),
		openPullBy("dana", 656, "feat/ABC-335-brand-channels", "ABC-335 brand channel list"),
		openPullBy("dana", 755, "feat/ABC-349-consent-copy", "ABC-349 consent copy"),
		openPullBy("bot", 700, "chore/bump-deps", "bump deps"),
	}
	abcProjects = setOf("ABC")
	abcBatch    = []planEntry{{Ref: "o/wa#759", Repo: "o/wa", Number: 759, Title: "ABC-351 consent modal", HeadRefName: "feat/ABC-351-consent-modal"}}
	abcRepos    = []repoPulls{{"o/wa", abcOpen}}
)

// abcNeighbors returns the neighbors of the batch's one pull request, among the given repositories.
func abcNeighbors(openPrsByRepo []repoPulls, exclude map[string]bool) []neighbor {
	keyed, _ := buildOverlaps(abcBatch, abcRepos, abcProjects)
	return buildNeighbors(keyed, openPrsByRepo, abcProjects, exclude)["o/wa#759"]
}

func neighborRefs(neighbors []neighbor) []string {
	refs := []string{}
	for _, n := range neighbors {
		refs = append(refs, n.Ref)
	}
	return refs
}

// The overlaps pair the members of a batch with each other, so a batch of one has none, and the pull
// requests that decide this review's lane could not be seen.
func TestABatchOfOneStillSeesItsTicketSiblingsOutsideTheBatch(t *testing.T) {
	_, overlaps := buildOverlaps(abcBatch, abcRepos, abcProjects)
	if got, ok := overlaps["o/wa#759"]; !ok || len(got) != 0 {
		t.Errorf("the overlaps are %+v, want none", got)
	}
	got := []string{}
	for _, n := range abcNeighbors(abcRepos, nil) {
		got = append(got, n.Kind+" "+n.Ref)
	}
	slices.Sort(got)
	if want := []string{"same-ticket o/wa#758", "ticket-family o/wa#755"}; !reflect.DeepEqual(got, want) {
		t.Errorf("the neighbors are %q, want %q", got, want)
	}
}

// ABC-334 is 17 tickets from ABC-351, which is no single push spread over tickets that follow each other. A
// window wide enough to reach it would loosen every edge inside a batch too.
func TestTheFamilyWindowIsTheSame4OutOfBatchAsInIt(t *testing.T) {
	refs := neighborRefs(abcNeighbors(abcRepos, nil))
	for _, ref := range []string{"o/wa#654", "o/wa#656"} {
		if slices.Contains(refs, ref) {
			t.Errorf("%s is in the family of ABC-351: %q", ref, refs)
		}
	}
}

func TestANeighbourCarriesWhatThePromptNeedsToNameIt(t *testing.T) {
	neighbors := abcNeighbors(abcRepos, nil)
	i := slices.IndexFunc(neighbors, func(n neighbor) bool { return n.Ref == "o/wa#758" })
	want := neighbor{Kind: "same-ticket", Ref: "o/wa#758", Title: str("ABC-351 drawer root route"), Author: str("sam"), Tickets: []string{"ABC-351"}}
	if i < 0 || !reflect.DeepEqual(neighbors[i], want) {
		t.Errorf("the neighbors %+v lack %+v", neighbors, want)
	}
}

// A skipped pull request already has an agent or a draft on it. To say that nobody reviews it would be a
// lie that the prompt acts on.
func TestAPRInTheBatchIsNeverItsOwnNeighbourAndNorIsASkippedOne(t *testing.T) {
	refs := neighborRefs(abcNeighbors(abcRepos, setOf("o/wa#759", "o/wa#758")))
	for _, ref := range []string{"o/wa#759", "o/wa#758"} {
		if slices.Contains(refs, ref) {
			t.Errorf("%s is a neighbor: %q", ref, refs)
		}
	}
}

func TestATicketlessNeighbourIsNotAnEdge(t *testing.T) {
	// A bump of the dependencies shares nothing.
	if refs := neighborRefs(abcNeighbors(abcRepos, nil)); slices.Contains(refs, "o/wa#700") {
		t.Errorf("o/wa#700 is a neighbor: %q", refs)
	}
}

// The case of `--neighbors`: a pull request of the web app whose backend pull request is in a repository
// with nothing in the batch.
func TestNeighboursReachAcrossReposTheBatchNeverTouches(t *testing.T) {
	neighbors := abcNeighbors([]repoPulls{
		{"o/wa", abcOpen},
		{"o/mc", []openPR{openPullBy("dana", 87, "feat/ABC-351-consent-api", "ABC-351 consent API")}},
	}, nil)
	if !slices.ContainsFunc(neighbors, func(n neighbor) bool { return n.Ref == "o/mc#87" && n.Kind == "same-ticket" }) {
		t.Errorf("the neighbors %+v lack o/mc#87 with the same ticket", neighbors)
	}
}

// The prompt gets one bullet for each neighbor, and the shared key is the stronger reason: a second entry
// would say a weaker form of it again.
func TestANeighbourThatSharesAKeyIsNotAlsoReportedAsFamily(t *testing.T) {
	open := []repoPulls{{"o/wa", []openPR{
		openPullBy("alice", 759, "feat/ABC-334-a", "ABC-334 a"),
		openPullBy("sam", 760, "feat/ABC-334-b", "ABC-334 ABC-336 b"),
	}}}
	batch := []planEntry{{Ref: "o/wa#759", Repo: "o/wa", Number: 759, Title: "ABC-334 a", HeadRefName: "feat/ABC-334-a"}}
	keyed, _ := buildOverlaps(batch, open, abcProjects)
	got := []string{}
	for _, n := range buildNeighbors(keyed, open, abcProjects, nil)["o/wa#759"] {
		got = append(got, n.Kind+" "+n.Ref)
	}
	if !reflect.DeepEqual(got, []string{"same-ticket o/wa#760"}) {
		t.Errorf("the neighbors are %q", got)
	}
}
