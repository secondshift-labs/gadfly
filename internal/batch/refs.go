package batch

import (
	"errors"
	"regexp"
	"strconv"
	"strings"

	"github.com/secondshift-labs/gadfly/internal/jscompat"
)

// References to pull requests, and the lookup of a local clone. It is a port of the batch script's refs.js.

// prRef names one pull request: its repository as owner/name, and its number.
type prRef struct {
	Repo   string
	Number int
}

// notLineEnd is the dot of a JavaScript pattern. It stops at four line ends, and Go's dot stops at the
// newline only.
const notLineEnd = `[^\n\r\x{2028}\x{2029}]`

// The four forms of a reference. The `#` is mandatory on the two forms that name a repository. Without it
// `acme/platform-v2` would be pull request 2 of `acme/platform-v`: a repository's name that ends in a digit
// cannot be told from a name and a number, so the separator is written and never guessed.
var (
	urlRef       = regexp.MustCompile(`^(?:https?://)?(?:www\.)?github\.com/([\w.-]+)/([\w.-]+)/pull/(\d+)(?:[/?#]` + notLineEnd + `*)?$`)
	fullRef      = regexp.MustCompile(`^([\w.-]+)/([\w.-]+)#(\d+)$`)
	shorthandRef = regexp.MustCompile(`^([\w.-]+)#(\d+)$`)
	bareRef      = regexp.MustCompile(`^#?(\d+)$`)
)

func unreadable(raw string) error {
	return errors.New("cannot read '" + raw + "' as a PR reference — use owner/repo#123, repo#123, 123, or a PR URL")
}

// parseRef reads a reference to a pull request: a URL, owner/repo#N, repo#N, #N or N. cwdRepo is the
// repository of the working folder as owner/name, or no text outside a clone.
//
// resolveShorthand is for a bare repo#N that is typed outside a clone. It takes the repository's name and
// returns owner/name, or no text. It can be nil, and every other form is read without it.
//
// A number too large for an int is refused as a text that cannot be read. The script makes an inexact number
// of it, which no pull request has.
func parseRef(raw, cwdRepo string, resolveShorthand func(name string) string) (prRef, error) {
	ref := func(repo, digits string) (prRef, error) {
		n, err := strconv.Atoi(digits)
		if err != nil {
			return prRef{}, unreadable(raw)
		}
		return prRef{Repo: repo, Number: n}, nil
	}
	if m := urlRef.FindStringSubmatch(raw); m != nil {
		return ref(m[1]+"/"+m[2], m[3])
	}
	if m := fullRef.FindStringSubmatch(raw); m != nil {
		return ref(m[1]+"/"+m[2], m[3])
	}
	if m := shorthandRef.FindStringSubmatch(raw); m != nil {
		if cwdRepo != "" {
			owner, _, _ := strings.Cut(cwdRepo, "/")
			return ref(owner+"/"+m[1], m[2])
		}
		if resolveShorthand != nil {
			if resolved := resolveShorthand(m[1]); resolved != "" {
				return ref(resolved, m[2])
			}
		}
		return prRef{}, errors.New("'" + raw + "' needs an owner — run from a clone, or write owner/repo#" + m[2])
	}
	if m := bareRef.FindStringSubmatch(raw); m != nil {
		if cwdRepo == "" {
			return prRef{}, errors.New("'" + raw + "' has no repo — run from a clone, or write owner/repo#" + m[1])
		}
		return ref(cwdRepo, m[1])
	}
	return prRef{}, unreadable(raw)
}

var slugPattern = regexp.MustCompile(`[:/]([\w.-]+)/([\w.-]+)$`)

// originSlug returns owner/name from the URL of a git remote, however the remote is spelled: ssh or https,
// with `.git` or without. It returns no text for a URL that names no repository.
//
// A caller compares the result whole. A test of the end would let `fork-acme/tools` pass for `acme/tools`, and
// a fork would be reviewed in place of the repository that was asked for.
func originSlug(url string) string {
	m := slugPattern.FindStringSubmatch(strings.TrimSuffix(jscompat.TrimSpace(url), ".git"))
	if m == nil {
		return ""
	}
	return m[1] + "/" + m[2]
}

// clone is a local clone: its folder, and owner/name as its `origin` spells it. Slug is empty for a clone
// whose origin names no repository.
type clone struct {
	Dir  string
	Slug string
}

// ownerFromClones returns the repository that a bare repo#N means, from the clones of that name under the
// search roots: the one slug that they share, or no text. Two clones of one name under two owners are two
// repositories, so they are refused, and not settled by whichever root came first.
func ownerFromClones(clones []clone) string {
	only := ""
	for _, c := range clones {
		switch {
		case c.Slug == "" || c.Slug == only:
		case only == "":
			only = c.Slug
		default:
			return ""
		}
	}
	return only
}

// clonesOf returns the folder of each clone whose origin is repo, compared whole for the reason that
// originSlug gives.
func clonesOf(clones []clone, repo string) []string {
	dirs := []string{}
	for _, c := range clones {
		if c.Slug != "" && c.Slug == repo {
			dirs = append(dirs, c.Dir)
		}
	}
	return dirs
}

// clonesNamed returns the clones whose repository has this name, under any owner.
func clonesNamed(clones []clone, name string) []clone {
	named := []clone{}
	for _, c := range clones {
		if parts := strings.Split(c.Slug, "/"); len(parts) > 1 && parts[1] == name {
			named = append(named, c)
		}
	}
	return named
}
