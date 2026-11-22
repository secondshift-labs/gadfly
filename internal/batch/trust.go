package batch

import "strings"

// Whether a pull request's code may run unattended. It is a port of the batch script's trust.js.
//
// A batch review runs with nobody watching. For a pull request from a fork or from an outside author, the
// repository's setup script would install that pull request's dependencies, and the agent would load its
// project settings and its hooks. Code that nobody trusts would then run on this machine. Such a pull request
// is reviewed by reading only.

// restPull is the part of GitHub's `GET /repos/{owner}/{repo}/pulls/{n}` that the trust check reads.
type restPull struct {
	// AuthorAssociation is what the author is to the repository, such as MEMBER. It is nil when GitHub gave
	// none.
	AuthorAssociation *string  `json:"author_association"`
	Head              *pullEnd `json:"head"`
	Base              *pullEnd `json:"base"`
}

// pullEnd is the head or the base of a pull request. Repo is nil for a head whose fork was deleted.
type pullEnd struct {
	Repo *struct {
		FullName string `json:"full_name"`
	} `json:"repo"`
}

func (e *pullEnd) fullName() string {
	if e == nil || e.Repo == nil {
		return ""
	}
	return e.Repo.FullName
}

// trust is the answer of the trust check. Reason is unknown, fork, or outside author (<association>), and is
// nil for a pull request that is trusted. It is a pointer because the plan file holds it, as a text or null.
type trust struct {
	Trusted bool
	Reason  *string
}

func untrusted(reason string) trust { return trust{Reason: &reason} }

// trustedAssociation holds what GitHub calls an author who is in the repository's organization or on its
// list of collaborators.
var trustedAssociation = map[string]bool{"OWNER": true, "MEMBER": true, "COLLABORATOR": true}

// prTrust says whether a pull request is trusted. It fails closed: an answer that it cannot read is not
// trusted, and nil stands for one that could not be read at all.
func prTrust(pull *restPull) trust {
	if pull == nil {
		return untrusted("unknown")
	}
	// The two names are put in small letters and then compared, as the script does. strings.EqualFold is
	// not the same test: it also takes the long s for an s, and this check MUST NOT pass a name that the
	// script refuses.
	head, base := strings.ToLower(pull.Head.fullName()), strings.ToLower(pull.Base.fullName())
	if head == "" || base == "" || head != base {
		return untrusted("fork")
	}
	if pull.AuthorAssociation == nil || !trustedAssociation[*pull.AuthorAssociation] {
		return untrusted("outside author (" + shown(pull.AuthorAssociation, "unknown") + ")")
	}
	return trust{Trusted: true}
}

// trustArgs returns the launch's arguments for a plan's entry. Only an entry that the plan marks as trusted
// launches as trusted. A plan that was written before the mark existed carries none, and fails closed.
func trustArgs(pr planEntry) []string {
	if pr.Trusted {
		return []string{}
	}
	return []string{"--untrusted"}
}
