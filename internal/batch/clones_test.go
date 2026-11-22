package batch

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/secondshift-labs/gadfly/internal/testutil/standin"
)

// clonesOrca gives the box an Orca that tracks the clones at these folders, with the ids r1, r2 and so on.
func clonesOrca(b *box, paths ...string) {
	repos := make([]string, len(paths))
	for i, path := range paths {
		repos[i] = `{"id":"r` + itoa(i+1) + `","path":"` + path + `"}`
	}
	b.Stand.Add("orca", standin.Answer{When: []string{"repo", "list"}, Stdout: orcaOK(`{"repos":[` + strings.Join(repos, ",") + `]}`)})
}

func TestACloneIsFoundInOrcaFirstAndThenUnderTheRoots(t *testing.T) {
	b := newBox(t)
	root := t.TempDir()
	// Orca tracks a clone that is two levels down, which a scan of the roots never reaches. Its list also
	// holds a repository on another host, which has no path, and a path that is no clone.
	deep := gitRepo(t, filepath.Join(root, "group"), "widget", "git@github.com:acme/widget.git")
	clonesOrca(b, deep, "", filepath.Join(root, "gone"))
	// Under a root: a clone in a folder of the repository's name, and one in a folder of another name.
	roots := t.TempDir()
	gizmo := gitRepo(t, roots, "gizmo", "https://github.com/acme/gizmo.git")
	tools := gitRepo(t, roots, "tools-checkout", "https://github.com/acme/tools")
	// A hidden folder is never searched, and a fork is not the repository.
	gitRepo(t, roots, ".hidden", "https://github.com/acme/secret.git")
	gitRepo(t, roots, "fork", "https://github.com/fork-acme/gizmo.git")
	b.Vars["GADFLY_CLONE_ROOT"] = roots
	r := b.verbs()

	for repo, want := range map[string]string{
		"acme/widget": deep, "acme/gizmo": gizmo, "acme/tools": tools, "acme/secret": "", "acme/none": "",
	} {
		got, err := r.findClone(repo)
		if err != nil || realpathOr(got) != want && (got != "" || want != "") {
			t.Errorf("findClone(%s) = %q, %v, want %q", repo, got, err, want)
		}
	}
	// Orca was asked once for the run, and a second question for one repository starts nothing.
	if _, err := r.findClone("acme/gizmo"); err != nil {
		t.Fatal(err)
	}
	if calls := b.Stand.Calls("orca"); len(calls) != 1 || strings.Join(calls[0], " ") != "repo list --json" {
		t.Errorf("orca was called %q", calls)
	}
}

func TestACloneIsNamedByItsRootFromInsideOneOfItsWorktrees(t *testing.T) {
	b := newBox(t)
	clonesOrca(b)
	roots := t.TempDir()
	clone := gitRepo(t, roots, "widget", "git@github.com:acme/widget.git")
	// A review's worktree sits beside the clone. From there the repository's root is the clone, and not the
	// worktree, or a review of a review would nest inside it.
	tree := filepath.Join(roots, "review-w-12")
	git(t, clone, "worktree", "add", "-q", "-b", "review-w-12", tree)
	b.Vars["GADFLY_CLONE_ROOT"] = filepath.Join(roots, "none")
	b.Env.Dir = tree
	r := b.verbs()
	if got := r.repoRootFrom(tree); got != clone {
		t.Errorf("repoRootFrom = %q, want %q", got, clone)
	}
	// The working folder's repository and its parent are searched after the roots of the setting.
	if got, err := r.findClone("acme/widget"); err != nil || got != clone {
		t.Errorf("findClone = %q, %v, want %q", got, err, clone)
	}
	// A folder that is in no repository.
	if got := r.repoRootFrom(t.TempDir()); got != "" {
		t.Errorf("repoRootFrom outside a repository = %q", got)
	}
}

func TestTwoClonesOfOneRepositoryInOrcaStopThePlan(t *testing.T) {
	b := newBox(t)
	one := gitRepo(t, t.TempDir(), "widget", "git@github.com:acme/widget.git")
	two := gitRepo(t, t.TempDir(), "widget", "https://github.com/acme/widget")
	clonesOrca(b, one, two)
	_, err := b.verbs().findClone("acme/widget")
	want := "Orca tracks 2 clones of acme/widget (" + one + ", " + two + ") — keep one of them in Orca so the review knows which to use"
	if got := failureOf(t, err); got != want {
		t.Errorf("line = %q, want %q", got, want)
	}
}

func TestAnOrcaThatGivesNoRepositoriesStopsTheLookup(t *testing.T) {
	b := newBox(t)
	b.Stand.Add("orca", standin.Answer{When: []string{"repo", "list"}, Stdout: orcaRefusal("runtime_unavailable", "the runtime is down"), Status: 1})
	_, err := b.verbs().findClone("acme/widget")
	if got, want := failureOf(t, err), "orca repo list failed (the runtime is down) — check `orca status`, and start Orca with `orca open`"; got != want {
		t.Errorf("line = %q, want %q", got, want)
	}
}

func TestAReferenceIsCompletedFromTheWorkingFolderAndFromAClone(t *testing.T) {
	b := newBox(t)
	roots := t.TempDir()
	tracked := gitRepo(t, t.TempDir(), "widget", "git@github.com:acme/widget.git")
	gitRepo(t, roots, "gizmo", "https://github.com/acme/gizmo.git")
	clonesOrca(b, tracked)
	b.Vars["GADFLY_CLONE_ROOT"] = roots
	r := b.verbs()
	for raw, want := range map[string]prRef{
		"795":                                   {Repo: "acme/here", Number: 795},
		"#796":                                  {Repo: "acme/here", Number: 796},
		"acme/tools#3":                          {Repo: "acme/tools", Number: 3},
		"https://github.com/acme/tools/pull/41": {Repo: "acme/tools", Number: 41},
		// Inside a clone, a bare name takes the owner of the working folder's repository.
		"other#9": {Repo: "acme/other", Number: 9},
	} {
		got, err := r.parseRefOrDie(raw, "acme/here")
		if err != nil || got != want {
			t.Errorf("parseRefOrDie(%q) = %+v, %v, want %+v", raw, got, err, want)
		}
	}
	// Outside a clone, a bare name is completed by the clone that Orca tracks, and then by a clone under a
	// root. One with no clone is refused.
	for raw, want := range map[string]prRef{
		"widget#12": {Repo: "acme/widget", Number: 12},
		"gizmo#7":   {Repo: "acme/gizmo", Number: 7},
	} {
		got, err := r.parseRefOrDie(raw, "")
		if err != nil || got != want {
			t.Errorf("parseRefOrDie(%q) outside a clone = %+v, %v, want %+v", raw, got, err, want)
		}
	}
	_, err := r.parseRefOrDie("unknown#1", "")
	if got, want := failureOf(t, err), "'unknown#1' needs an owner — run from a clone, or write owner/repo#1"; got != want {
		t.Errorf("line = %q, want %q", got, want)
	}
	// A reference that cannot be read stops the verb, with the line of the decision module.
	_, want := parseRef("no such thing", "acme/here", nil)
	_, err = r.parseRefOrDie("no such thing", "acme/here")
	if got := failureOf(t, err); want == nil || got != want.Error() {
		t.Errorf("line = %q, want %v", got, want)
	}
	// An Orca that is down stops the verb with its own line, and not with a line about the reference.
	b = newBox(t)
	b.Stand.Add("orca", standin.Answer{When: []string{"repo", "list"}, Stdout: orcaRefusal("x", "down"), Status: 1})
	_, err = b.verbs().parseRefOrDie("widget#12", "")
	if got := failureOf(t, err); !strings.HasPrefix(got, "orca repo list failed (down)") {
		t.Errorf("line = %q", got)
	}
}

func TestTheWorkingFoldersRepositoryIsAskedOfGhInThatFolder(t *testing.T) {
	b := newBox(t)
	seen := filepath.Join(t.TempDir(), "cwd")
	b.Stand.Add("gh", standin.Answer{When: []string{"repo", "view"}, Run: "pwd > '" + seen + "'; echo acme/here"})
	if got := b.verbs().cwdRepoSlug(); got != "acme/here" {
		t.Errorf("slug = %q", got)
	}
	cwd, err := os.ReadFile(seen)
	if err != nil || realpathOr(strings.TrimSpace(string(cwd))) != realpathOr(b.Env.Dir) {
		t.Errorf("gh ran in %q, %v, want %q", cwd, err, b.Env.Dir)
	}
	// A gh that cannot tell is no repository, and no failure.
	b = newBox(t)
	b.Stand.Add("gh", standin.Answer{Status: 1, Stderr: "no git remotes found\n"})
	if got := b.verbs().cwdRepoSlug(); got != "" {
		t.Errorf("slug = %q", got)
	}
}

func TestAPathIsComparedWithItsLinksFollowed(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "real")
	if err := os.Mkdir(real, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	if realpathOr(link) != realpathOr(real) {
		t.Errorf("%q and %q resolve apart", realpathOr(link), realpathOr(real))
	}
	// No path is no path, and never the working folder.
	if got := realpathOr(""); got != "" {
		t.Errorf("realpathOr of no path = %q", got)
	}
	// A path that is not there comes back as it is.
	if got := realpathOr(filepath.Join(dir, "none")); got != filepath.Join(dir, "none") {
		t.Errorf("realpathOr of a missing path = %q", got)
	}
	// A link that leads nowhere is not there.
	if err := os.Symlink(filepath.Join(dir, "none"), filepath.Join(dir, "dangling")); err != nil {
		t.Fatal(err)
	}
	if exists(filepath.Join(dir, "dangling")) || !exists(link) {
		t.Error("exists follows no link, or reports a dangling one as there")
	}
}
