package batch

import (
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/secondshift-labs/gadfly/internal/jscompat"
)

// The relations between the pull requests of one batch. It is a port of the batch script's overlap.js. Every
// edge here is read from GitHub's facts about the pull requests, and never worked out from a diff. The model
// writes why each edge matters, and an edge that was guessed would make it report a dependency that does not
// exist.

// openPR is one open pull request of a repository, as the plan file keeps it under `open_prs`: what
// `gh pr list` gives, with the author's login in place of the author, and with HeadIsDefault added.
type openPR struct {
	Number      int    `json:"number"`
	HeadRefName string `json:"headRefName"`
	BaseRefName string `json:"baseRefName"`
	// Title and Author are nil where GitHub gave none.
	Title  *string `json:"title"`
	Author *string `json:"author"`
	// IsCrossRepository marks a pull request from a fork. HeadIsDefault marks one whose head is the
	// repository's default branch, as a release pull request's is.
	IsDraft           bool `json:"isDraft"`
	IsCrossRepository bool `json:"isCrossRepository"`
	HeadIsDefault     bool `json:"headIsDefault"`
}

// repoPulls holds the open pull requests of one repository. A list of them stands for the script's object
// that maps a repository to its open pull requests. It is a list because the script reads that object in
// the order that the repositories were added, and the order of the neighbors in a plan follows it.
type repoPulls struct {
	Repo string
	Open []openPR
}

// openIn returns the open pull requests of one repository, or none for a repository that the list lacks.
func openIn(openPrsByRepo []repoPulls, repo string) []openPR {
	for _, r := range openPrsByRepo {
		if r.Repo == repo {
			return r.Open
		}
	}
	return nil
}

var ticketPattern = regexp.MustCompile(`\b([A-Z][A-Z0-9]+)-(\d+)\b`)

// neverAProject holds prefixes that are never a ticket's project. KEY-nnn is also the form of every standard
// that a title cites, such as UTF-8, SHA-256 and RFC-2119. To read those as tickets would put an edge between
// two pull requests that only name the same encoding. This list is a second line. The first is the set of
// projects that projectKeysFromBranches learns.
var neverAProject = map[string]bool{
	"UTF": true, "SHA": true, "MD": true, "HTTP": true, "HTTPS": true, "RFC": true, "ISO": true, "UTC": true,
	"AES": true, "RSA": true, "TLS": true, "SSL": true, "IPV": true, "BASE": true, "GZIP": true, "ADR": true,
	"CVE": true, "PEP": true, "ES": true, "X": true,
}

// compare16 orders two texts by their UTF-16 units, which is the order of JavaScript's sort with no
// comparator. For ASCII text it is the order of the bytes.
func compare16(a, b string) int {
	return slices.Compare(utf16.Encode([]rune(a)), utf16.Encode([]rune(b)))
}

var separators = regexp.MustCompile(`(?:` + space + `|,)+`)

// projectKeysFromBranches learns the live ticket projects from the names of the open pull requests' branches,
// where a project's key stands as a part of its own, KEY-nnn. extra names projects that have no open pull
// request yet. Each of its items can hold several keys, with spaces or commas between them, in either case.
//
// The result is never nil. That matters to ticketKeys, where no set at all lets every prefix through.
func projectKeysFromBranches(branchNames, extra []string) map[string]bool {
	keys := map[string]bool{}
	for _, branch := range branchNames {
		for _, m := range ticketPattern.FindAllStringSubmatch(branch, -1) {
			if !neverAProject[m[1]] {
				keys[m[1]] = true
			}
		}
	}
	for _, item := range extra {
		for _, key := range separators.Split(item, -1) {
			if key != "" {
				keys[strings.ToUpper(key)] = true
			}
		}
	}
	return keys
}

// ticketKeys returns the ticket keys of a pull request, sorted, from its title and from its head branch. Both
// carry the key, and either one alone misses cases: a branch can be `fix/typo` on a pull request with a
// ticket, and a title can name a ticket that the branch does not.
//
// projects holds the prefixes that count. A nil set accepts every prefix that is no known standard, which is
// looser than what a plan does. A set with nothing in it accepts none.
func ticketKeys(title, headRefName string, projects map[string]bool) []string {
	keys := []string{}
	for _, text := range []string{title, headRefName} {
		for _, m := range ticketPattern.FindAllStringSubmatch(text, -1) {
			if neverAProject[m[1]] || (projects != nil && !projects[m[1]]) {
				continue
			}
			if key := m[1] + "-" + m[2]; !slices.Contains(keys, key) {
				keys = append(keys, key)
			}
		}
	}
	slices.SortFunc(keys, compare16)
	return keys
}

// canParent reports whether a pull request's head can be the parent of a stack. It can only when it is a
// branch of this repository other than the default one. The `patch-1` of a fork, or the `main` of a release
// pull request, shares its name with what every other pull request is based on, and would become the parent
// of them all.
func canParent(p openPR) bool {
	return !p.IsCrossRepository && !p.HeadIsDefault
}

// byStackHead maps a head branch to the pull request that can be a parent with it. Of two pull requests with
// one head, the later in the list wins.
func byStackHead(openPrs []openPR) map[string]openPR {
	byHead := map[string]openPR{}
	for _, p := range openPrs {
		if canParent(p) {
			byHead[p.HeadRefName] = p
		}
	}
	return byHead
}

// stackEdge says that one pull request sits on another: the child's base is the parent's head.
type stackEdge struct {
	Parent int
	Child  int
}

// stackEdges returns the stack edges among a repository's open pull requests. An edge is a fact and no
// guess: B sits on A when B's base branch is A's head branch, in one repository.
func stackEdges(openPrs []openPR) []stackEdge {
	byHead := byStackHead(openPrs)
	edges := []stackEdge{}
	for _, child := range openPrs {
		if parent, ok := byHead[child.BaseRefName]; ok && parent.Number != child.Number {
			edges = append(edges, stackEdge{Parent: parent.Number, Child: child.Number})
		}
	}
	return edges
}

func stackEntryOf(p openPR) stackEntry {
	return stackEntry{Number: p.Number, Head: p.HeadRefName, Base: p.BaseRefName}
}

// lineage returns the stack below a pull request, bottom first, with the pull request itself last. It walks
// down to whatever the pull request sits on in the end, through pull requests that are not in the batch. A
// queue can show #803 beside #800 while two pull requests that nobody asked about sit between them. An agent
// that is told the wrong parent compares with the wrong ref, and reports its ancestor's code.
func lineage(number int, openPrs []openPR) []stackEntry {
	byNumber := map[int]openPR{}
	for _, p := range openPrs {
		byNumber[p.Number] = p
	}
	byHead := byStackHead(openPrs)
	chain := []stackEntry{}
	seen := map[int]bool{}
	for cur, ok := byNumber[number]; ok && !seen[cur.Number]; cur, ok = byHead[cur.BaseRefName] {
		seen[cur.Number] = true
		chain = append(chain, stackEntryOf(cur))
	}
	slices.Reverse(chain)
	return chain
}

// descendants returns the open pull requests that are built on top of a pull request, at any distance, the
// nearest first. It is the mirror of lineage, and the half that nothing else shows: a child is code that
// already sits on this head, so a signature that this review asks to change costs every pull request above
// it. A stack can branch, so this is a tree, and no chain.
func descendants(number int, openPrs []openPR) []stackEntry {
	above := []stackEntry{}
	root := slices.IndexFunc(openPrs, func(p openPR) bool { return p.Number == number })
	if root < 0 || !canParent(openPrs[root]) {
		return above
	}
	childrenOf := func(head string) []openPR {
		var children []openPR
		for _, p := range openPrs {
			if p.BaseRefName == head && p.Number != number {
				children = append(children, p)
			}
		}
		return children
	}
	seen := map[int]bool{number: true}
	queue := childrenOf(openPrs[root].HeadRefName)
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if seen[cur.Number] {
			continue
		}
		seen[cur.Number] = true
		above = append(above, stackEntryOf(cur))
		if canParent(cur) {
			queue = append(queue, childrenOf(cur.HeadRefName)...)
		}
	}
	return above
}

// familyWindow is how far apart the numbers of two tickets of one project may be for the two to count as one
// family.
const familyWindow = 4

// ticketNumber splits a ticket key into its project and its number. The number is NaN for a key that has no
// number of digits, so that such a key is in no family. A key that ticketKeys made always has one.
func ticketNumber(key string) (project string, number float64) {
	parts := strings.Split(key, "-")
	if len(parts) < 2 || parts[1] == "" || strings.Trim(parts[1], "0123456789") != "" {
		return parts[0], math.NaN()
	}
	number, _ = strconv.ParseFloat(parts[1], 64)
	return parts[0], number
}

// ticketFamily returns the pairs of keys, one from each list, that have the same project and numbers close
// together. It is weaker than a shared key, and kept apart from it on purpose: one push can be spread over
// tickets that follow each other in two repositories, with no shared key and no stack edge for any other
// signal to catch.
func ticketFamily(aKeys, bKeys []string) [][2]string {
	hits := [][2]string{}
	for _, a := range aKeys {
		aProject, aNumber := ticketNumber(a)
		for _, b := range bKeys {
			bProject, bNumber := ticketNumber(b)
			if aProject == bProject && a != b && math.Abs(aNumber-bNumber) <= familyWindow {
				hits = append(hits, [2]string{a, b})
			}
		}
	}
	return hits
}

// crossRepoProject returns the ticket projects that two pull requests of two repositories share, sorted. It
// is weaker than ticketFamily on purpose, and for two repositories only: two halves of one feature can be 99
// ticket numbers apart, and nothing else here links them. A wider family window would make an edge of every
// pair of one project.
//
// It names a candidate and makes no claim. Two pull requests of one project in two repositories can be one
// feature, or can have nothing to do with each other. The reviewer's prompt asks, and the graph cannot answer.
func crossRepoProject(a, b planEntry) []string {
	shared := []string{}
	if a.Repo == b.Repo {
		return shared
	}
	prefix := func(key string) string {
		project, _, _ := strings.Cut(key, "-")
		return project
	}
	theirs := map[string]bool{}
	for _, key := range b.Tickets {
		theirs[prefix(key)] = true
	}
	for _, key := range a.Tickets {
		if project := prefix(key); theirs[project] && !slices.Contains(shared, project) {
			shared = append(shared, project)
		}
	}
	slices.SortFunc(shared, compare16)
	return shared
}

// sharedFiles returns the files of the second list that the first list holds too, sorted. A pull request's
// files are its own delta, which GitHub works out against the pull request's base. So a file in both lists
// is one that both pull requests edit, and not the mark of one that holds the other's commits.
func sharedFiles(aFiles, bFiles []string) []string {
	shared := []string{}
	for _, file := range bFiles {
		if slices.Contains(aFiles, file) {
			shared = append(shared, file)
		}
	}
	slices.SortStableFunc(shared, compare16)
	return shared
}

// The kinds of an overlap and of a neighbor.
const (
	stackParent      = "stack-parent"
	stackChild       = "stack-child"
	sameTicket       = "same-ticket"
	ticketFamilyKind = "ticket-family"
	sharedFilesKind  = "shared-files"
	crossRepoKind    = "cross-repo-project"
)

// overlap is one edge from a pull request of a batch to another one of it. Kind says which of the four
// lists after Other the edge carries: a stack edge carries none.
type overlap struct {
	Kind string `json:"kind"`
	// Other is the ref of the pull request at the other end.
	Other    string      `json:"other"`
	Tickets  []string    `json:"tickets"`
	Pairs    [][2]string `json:"pairs"`
	Files    []string    `json:"files"`
	Projects []string    `json:"projects"`
}

// neighbor is an open pull request outside the batch that shares a ticket, or a ticket family, with one
// inside it. Tickets is set for the kind same-ticket, and Pairs for ticket-family.
type neighbor struct {
	Kind    string      `json:"kind"`
	Ref     string      `json:"ref"`
	Title   *string     `json:"title"`
	Author  *string     `json:"author"`
	Tickets []string    `json:"tickets"`
	Pairs   [][2]string `json:"pairs"`
}

// common returns the keys of the first list that the second holds too.
func common(keys, others []string) []string {
	var shared []string
	for _, key := range keys {
		if slices.Contains(others, key) {
			shared = append(shared, key)
		}
	}
	return shared
}

// buildNeighbors returns, for each pull request of the batch by its ref, the open pull requests outside the
// batch that its tickets point at. They cost nothing, because a plan fetches every open pull request of each
// repository for the lineage. Without them a batch of one sees no ticket siblings at all, which is the context
// that keeps an agent out of a neighbor's code. Nobody reviews these: they are background, and no targets.
//
// exclude holds the refs that are no neighbors. With nil, those are the refs of the batch. No neighbor has
// the kind shared-files, on purpose: that needs the list of changed files of each pull request, which is one
// call to GitHub for each neighbor.
func buildNeighbors(keyed []planEntry, openPrsByRepo []repoPulls, projects, exclude map[string]bool) map[string][]neighbor {
	mine := exclude
	if mine == nil {
		mine = map[string]bool{}
		for _, pr := range keyed {
			mine[pr.Ref] = true
		}
	}
	neighbors := map[string][]neighbor{}
	for _, pr := range keyed {
		neighbors[pr.Ref] = []neighbor{}
	}
	for _, repo := range openPrsByRepo {
		for _, other := range repo.Open {
			ref := repo.Repo + "#" + strconv.Itoa(other.Number)
			if mine[ref] {
				continue
			}
			theirs := ticketKeys(shown(other.Title, ""), other.HeadRefName, projects)
			if len(theirs) == 0 {
				continue
			}
			for _, pr := range keyed {
				card := neighbor{Ref: ref, Title: other.Title, Author: other.Author}
				// The prompt gets one bullet for each neighbor, and a shared key is the stronger reason. A
				// second entry for the same pull request would spend a bullet on a weaker form of it.
				if shared := common(pr.Tickets, theirs); len(shared) > 0 {
					card.Kind, card.Tickets = sameTicket, shared
				} else if family := ticketFamily(pr.Tickets, theirs); len(family) > 0 {
					card.Kind, card.Pairs = ticketFamilyKind, family
				} else {
					continue
				}
				neighbors[pr.Ref] = append(neighbors[pr.Ref], card)
			}
		}
	}
	return neighbors
}

// buildOverlaps returns the batch with each pull request's tickets set, and for each one by its ref the
// edges to the others of the batch. A stack edge is added only when both ends are in the batch, an edge of
// shared files only inside one repository, and an edge of a shared project across repositories only where
// no other edge links the pair.
func buildOverlaps(batch []planEntry, openPrsByRepo []repoPulls, projects map[string]bool) (keyed []planEntry, overlaps map[string][]overlap) {
	keyed = slices.Clone(batch)
	overlaps = map[string][]overlap{}
	var repos []string
	for i := range keyed {
		keyed[i].Tickets = ticketKeys(keyed[i].Title, keyed[i].HeadRefName, projects)
		overlaps[keyed[i].Ref] = []overlap{}
		if !slices.Contains(repos, keyed[i].Repo) {
			repos = append(repos, keyed[i].Repo)
		}
	}
	add := func(from string, edge overlap) { overlaps[from] = append(overlaps[from], edge) }
	inBatch := func(repo string, number int) (planEntry, bool) {
		i := slices.IndexFunc(keyed, func(pr planEntry) bool { return pr.Repo == repo && pr.Number == number })
		if i < 0 {
			return planEntry{}, false
		}
		return keyed[i], true
	}

	for _, repo := range repos {
		for _, edge := range stackEdges(openIn(openPrsByRepo, repo)) {
			parent, hasParent := inBatch(repo, edge.Parent)
			child, hasChild := inBatch(repo, edge.Child)
			if hasParent && hasChild {
				add(child.Ref, overlap{Kind: stackParent, Other: parent.Ref})
				add(parent.Ref, overlap{Kind: stackChild, Other: child.Ref})
			}
		}
	}

	for i, a := range keyed {
		for _, b := range keyed[i+1:] {
			if shared := common(a.Tickets, b.Tickets); len(shared) > 0 {
				add(a.Ref, overlap{Kind: sameTicket, Other: b.Ref, Tickets: shared})
				add(b.Ref, overlap{Kind: sameTicket, Other: a.Ref, Tickets: shared})
			}
			if family := ticketFamily(a.Tickets, b.Tickets); len(family) > 0 {
				add(a.Ref, overlap{Kind: ticketFamilyKind, Other: b.Ref, Pairs: family})
				add(b.Ref, overlap{Kind: ticketFamilyKind, Other: a.Ref, Pairs: family})
			}
			if a.Repo != b.Repo {
				continue
			}
			if files := sharedFiles(a.Files, b.Files); len(files) > 0 {
				add(a.Ref, overlap{Kind: sharedFilesKind, Other: b.Ref, Files: files})
				add(b.Ref, overlap{Kind: sharedFilesKind, Other: a.Ref, Files: files})
			}
		}
	}

	// Last, and only where nothing stronger links the pair. An edge of a ticket, of a family or of a stack
	// says more than "the same project", and a second bullet that says it again in a weaker form costs the
	// prompt a line. This bounds the kind and not the count: each counterpart still gets a bullet of its own.
	for i, a := range keyed {
		for _, b := range keyed[i+1:] {
			if slices.ContainsFunc(overlaps[a.Ref], func(edge overlap) bool { return edge.Other == b.Ref }) {
				continue
			}
			if shared := crossRepoProject(a, b); len(shared) > 0 {
				add(a.Ref, overlap{Kind: crossRepoKind, Other: b.Ref, Projects: shared})
				add(b.Ref, overlap{Kind: crossRepoKind, Other: a.Ref, Projects: shared})
			}
		}
	}
	return keyed, overlaps
}

// stackDepth is how many pull requests a pull request's stack holds below it, itself counted.
func stackDepth(pr planEntry, openPrsByRepo []repoPulls) int {
	return len(lineage(pr.Number, openIn(openPrsByRepo, pr.Repo)))
}

// assignWaves returns the batch in the order of its waves, with each pull request's wave set, counted from 1,
// and at most max pull requests in a wave. The bottom of a stack comes first, and then the order of the refs.
//
// The reviews do not depend on each other, so this is no order of dependency. It is the order in which the
// reviews are worth a read: a deep fault in the base pull request decides whether the ones above it are worth
// a read at all.
func assignWaves(batch []planEntry, openPrsByRepo []repoPulls, max int) []planEntry {
	ordered := slices.Clone(batch)
	slices.SortStableFunc(ordered, func(a, b planEntry) int {
		if d := stackDepth(a, openPrsByRepo) - stackDepth(b, openPrsByRepo); d != 0 {
			return d
		}
		return jscompat.Compare(a.Ref, b.Ref)
	})
	for i := range ordered {
		ordered[i].Wave = i/max + 1
	}
	return ordered
}
