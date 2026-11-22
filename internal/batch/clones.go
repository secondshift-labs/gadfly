package batch

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// The lookup of a pull request's local clone, which `plan` and `sweep` share. Orca's own list of repositories
// comes first. The folders of the setting cloneRoots and the working folder come after it.

// orcaRepo is one repository as `orca repo list` gives it.
type orcaRepo struct {
	ID string `json:"id"`
	// Path is the clone's folder, in Orca's own spelling. A repository on another host has none.
	Path string `json:"path"`
}

// exists reports whether a path is there, as Node's existsSync does: a link that leads nowhere is not.
func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// realpathOr returns a path with its links followed, or the path as it is when that fails. Orca and git can
// spell one folder in two ways, and /tmp is a link on macOS.
//
// No path stays no path. Go would make the working folder of it, and a repository of Orca that is on another
// host, which has no path, would then pass for the clone that a plan is run from.
func realpathOr(path string) string {
	if path == "" {
		return ""
	}
	if abs, err := filepath.Abs(path); err == nil {
		if real, err := filepath.EvalSymlinks(abs); err == nil {
			return real
		}
	}
	return path
}

// parseRefOrDie reads one reference to a pull request, and stops the verb on one that cannot be read. The
// working folder's repository completes a bare number, and a clone's owner completes a bare repo#N.
func (r *run) parseRefOrDie(raw, cwdRepo string) (prRef, error) {
	var lookupErr error
	got, err := parseRef(raw, cwdRepo, func(name string) string {
		owner, err := r.ownerOfClone(name)
		if err != nil {
			lookupErr = err
		}
		return owner
	})
	if lookupErr != nil {
		return prRef{}, lookupErr
	}
	if err != nil {
		return prRef{}, failure(err)
	}
	return got, nil
}

// ownerOfClone returns the owner/name that a bare repo#N means, when it is typed from a folder that is no
// clone: a parent folder that holds many clones, which is where a batch is usually launched from. Only a
// clone that is named exactly as the repository counts, so this touches two files for each root, and does
// not walk every checkout.
func (r *run) ownerOfClone(name string) (string, error) {
	tracked, err := r.orcaRepoClones()
	if err != nil {
		return "", err
	}
	if inOrca := clonesNamed(tracked, name); len(inOrca) > 0 {
		return ownerFromClones(inOrca), nil
	}
	roots, err := r.cloneRoots()
	if err != nil {
		return "", err
	}
	var found []clone
	for _, root := range roots {
		dir := filepath.Join(root, name)
		if !exists(filepath.Join(dir, ".git")) {
			continue
		}
		found = append(found, clone{Dir: dir, Slug: r.originSlugOf(dir)})
	}
	return ownerFromClones(found), nil
}

// cloneRoots returns the folders to search for a clone, for this run's settings and working folder.
func (r *run) cloneRoots() ([]string, error) {
	roots, err := cloneRoots(r.settings, r.e.Dir, r.repoRootFrom)
	return roots, failure(err)
}

// cwdRepoSlug returns owner/name for the working folder's repository, or no text when gh cannot tell.
func (r *run) cwdRepoSlug() string {
	return r.gh().RepoSlug(r.ctx, r.e.Dir)
}

// repoRootFrom returns the root of the repository that holds a folder, or no text. `--show-toplevel` inside
// a worktree returns the worktree, which would take a review's own worktree for the repository's root, and
// nest its worktrees and branches inside a review of a review. The common folder is shared by a clone and
// all of its worktrees, so it names the one true root from either.
func (r *run) repoRootFrom(dir string) string {
	common, ok := r.tryGit("-C", dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if !ok || common == "" {
		return ""
	}
	if basename(common) == ".git" {
		return dirname(common)
	}
	return common
}

// originSlugOf returns owner/name as the `origin` remote of a clone spells it, or no text.
func (r *run) originSlugOf(dir string) string {
	url, _ := r.tryGit("-C", dir, "remote", "get-url", "origin")
	return originSlug(url)
}

// findClone returns the local clone of a repository, or no text when there is none. The answer is kept for
// the run, because a sweep asks once for each pull request of the queue, and every miss starts a git for
// each folder under every root.
func (r *run) findClone(repo string) (string, error) {
	if root, known := r.clones[repo]; known {
		return root, nil
	}
	root, err := r.scanForClone(repo)
	if err != nil {
		return "", err
	}
	r.clones[repo] = root
	return root, nil
}

// scanForClone looks for the clone. Orca's list of repositories comes first: a plan needs every repository
// to be in Orca anyway, and a clone that is two levels down, as <root>/<group>/<repo>, is one that the scan
// of the roots never reaches.
//
// The folders under a root are read in the order of their names. The script read them in the order that the
// file system gave, which matters only where two clones under one root share an origin.
func (r *run) scanForClone(repo string) (string, error) {
	tracked, err := r.orcaRepoClones()
	if err != nil {
		return "", err
	}
	inOrca := clonesOf(tracked, repo)
	if len(inOrca) > 1 {
		return "", fail("Orca tracks %s clones of %s (%s) — keep one of them in Orca so the review knows which to use",
			strconv.Itoa(len(inOrca)), repo, strings.Join(inOrca, ", "))
	}
	if len(inOrca) == 1 {
		return inOrca[0], nil
	}
	roots, err := r.cloneRoots()
	if err != nil {
		return "", err
	}
	_, name, _ := strings.Cut(repo, "/")
	seen := map[string]bool{}
	for _, root := range roots {
		for _, dir := range append([]string{filepath.Join(root, name)}, safeChildren(root)...) {
			if seen[dir] || !exists(filepath.Join(dir, ".git")) {
				continue
			}
			seen[dir] = true
			if r.originSlugOf(dir) != repo {
				continue
			}
			if top := r.repoRootFrom(dir); top != "" {
				return top, nil
			}
			return dir, nil
		}
	}
	return "", nil
}

// orcaRepos asks Orca for its repositories, and stops the verb when Orca gives no answer.
func (r *run) orcaRepos() ([]orcaRepo, error) {
	result, err := r.orcaOrDie("repo list")
	if err != nil {
		return nil, err
	}
	var listed struct {
		Repos []orcaRepo `json:"repos"`
	}
	decoded(result, &listed)
	return listed.Repos, nil
}

// orcaRepoClones returns each repository of Orca that has a clone on this machine, with the folder in Orca's
// own spelling, which is what its worktree selectors match. Orca is asked once for the run.
func (r *run) orcaRepoClones() ([]clone, error) {
	if r.orcaClonesRead {
		return r.orcaClones, nil
	}
	repos, err := r.orcaRepos()
	if err != nil {
		return nil, err
	}
	clones := []clone{}
	for _, repo := range repos {
		if repo.Path == "" || !exists(filepath.Join(repo.Path, ".git")) {
			continue
		}
		clones = append(clones, clone{Dir: repo.Path, Slug: r.originSlugOf(repo.Path)})
	}
	r.orcaClones, r.orcaClonesRead = clones, true
	return clones, nil
}

// safeChildren returns the folders directly under a root, without the hidden ones. A root that cannot be
// read has none.
func safeChildren(root string) []string {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	var dirs []string
	for _, entry := range entries {
		if entry.IsDir() && !strings.HasPrefix(entry.Name(), ".") {
			dirs = append(dirs, filepath.Join(root, entry.Name()))
		}
	}
	return dirs
}
