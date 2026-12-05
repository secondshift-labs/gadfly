// Package ghcli holds gadfly's calls to GitHub, each made through the gh command.
package ghcli

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/secondshift-labs/gadfly/internal/proc"
)

// Client makes gh calls through a Runner.
type Client struct {
	Run proc.Runner
}

// Auth is the answer of AuthStatus.
type Auth struct {
	// LoggedIn is false when gh holds no working login on Host. That is an answer, and not an error.
	LoggedIn bool
	// Host is the host that gh uses for a call that names none. It is set also when LoggedIn is false.
	Host  string
	Login string
	// Scopes lists the token's scopes. It is empty for a token that reports none, such as a fine-grained one.
	Scopes []string
}

// HasScope reports whether the token carries the scope, or a wider one that GitHub counts as holding it.
func (a Auth) HasScope(scope string) bool {
	wider := map[string][]string{
		"read:org": {"write:org", "admin:org"},
	}
	for _, s := range a.Scopes {
		if s == scope {
			return true
		}
		for _, w := range wider[scope] {
			if s == w {
				return true
			}
		}
	}
	return false
}

// AuthStatus reads the login that gh uses, and its scopes, from `gh auth status --json hosts`. gh can hold a
// login on more than one host, and the answer is the login on the host that gh itself takes for a call that
// names none, which defaultHost gives. A login on another host is not the answer, because no call of gadfly
// goes there.
func (c Client) AuthStatus(ctx context.Context) (Auth, error) {
	res, err := c.Run.Capture(ctx, proc.Cmd{Name: "gh", Args: []string{"auth", "status", "--json", "hosts"}})
	if err != nil {
		return Auth{}, err
	}
	if res.Status != 0 {
		return Auth{}, failed("gh auth status --json hosts", res)
	}
	var answer struct {
		Hosts map[string][]struct {
			State  string `json:"state"`
			Active bool   `json:"active"`
			Host   string `json:"host"`
			Login  string `json:"login"`
			Scopes string `json:"scopes"`
		} `json:"hosts"`
	}
	if err := json.Unmarshal(res.Stdout, &answer); err != nil {
		return Auth{}, fmt.Errorf("gh auth status --json hosts printed no JSON: %w", err)
	}
	names := make([]string, 0, len(answer.Hosts))
	for name := range answer.Hosts {
		names = append(names, name)
	}
	host := defaultHost(os.Getenv("GH_HOST"), names)
	for name, accounts := range answer.Hosts {
		// gh takes a host's name in any case.
		if !strings.EqualFold(name, host) {
			continue
		}
		for _, a := range accounts {
			if !a.Active || a.State != "success" {
				continue
			}
			auth := Auth{LoggedIn: true, Host: name, Login: a.Login}
			for _, s := range strings.Split(a.Scopes, ",") {
				if s = strings.TrimSpace(s); s != "" {
					auth.Scopes = append(auth.Scopes, s)
				}
			}
			return auth, nil
		}
	}
	return Auth{Host: host}, nil
}

// defaultHost returns the host that gh takes for a call that names none, by gh's own rule: the variable
// GH_HOST when it is set, the only host when gh knows exactly one, and github.com otherwise. The variable is
// read from this process, because gh is started with this process's environment and reads it from there.
func defaultHost(fromEnv string, known []string) string {
	if fromEnv != "" {
		return fromEnv
	}
	if len(known) == 1 {
		return known[0]
	}
	return "github.com"
}

// LoggedIn runs `gh auth status` and reports whether it succeeded, which is the queue script's test for a
// login. AuthStatus says more, and is what doctor reads.
func (c Client) LoggedIn(ctx context.Context) (bool, error) {
	res, err := c.Run.Capture(ctx, proc.Cmd{Name: "gh", Args: []string{"auth", "status"}})
	if err != nil {
		return false, err
	}
	return res.Status == 0, nil
}

// Viewer returns the login that GitHub gives for the token, or no text when GitHub gave none. It sends what
// the queue script sent: the query, and a filter that leaves the login alone.
func (c Client) Viewer(ctx context.Context) (string, error) {
	out, err := c.GraphQL(ctx, []Field{{"query", "{viewer{login}}"}}, ".data.viewer.login")
	if err != nil {
		return "", err
	}
	login := strings.TrimSpace(string(out))
	// gh's filter prints an empty line for a login that is not there. The word null is read the same way,
	// for a gh that prints it.
	if login == "null" {
		return "", nil
	}
	return login, nil
}

// Field is one field of a GraphQL call: a name and its text, which gh sends with -f.
type Field struct {
	Name  string
	Value string
}

// graphqlLimit is how long one GraphQL call may take. A call for the details of 25 pull requests, with up
// to a hundred commits each, takes several seconds on a good day.
const graphqlLimit = 2 * time.Minute

// GraphQL runs `gh api graphql` with one -f for each field, in their order, and with --jq when filter has
// text. It returns what gh printed. gh exits with a status other than 0 for an answer that holds errors,
// which is an error here too.
func (c Client) GraphQL(ctx context.Context, fields []Field, filter string) ([]byte, error) {
	args := []string{"api", "graphql"}
	for _, f := range fields {
		args = append(args, "-f", f.Name+"="+f.Value)
	}
	if filter != "" {
		args = append(args, "--jq", filter)
	}
	res, err := c.Run.Capture(ctx, proc.Cmd{Name: "gh", Args: args, Limit: graphqlLimit})
	if err != nil {
		return nil, err
	}
	if res.Status != 0 {
		return nil, failed("gh api graphql", res)
	}
	return res.Stdout, nil
}

// searchDocument is the search that the queue script sent. It asks for the first hundred results and for
// the count of all of them, so that a caller can tell when there are more.
const searchDocument = `query($q: String!) { search(query: $q, type: ISSUE, first: 100) { issueCount nodes { ... on PullRequest { number repository { nameWithOwner } } } } }`

// Found is the answer of a search for pull requests.
type Found struct {
	// Count is how many results the search has in all, of which Keys holds at most the first hundred.
	Count int
	// Keys names each pull request as owner/name#number, in the order that GitHub gave them.
	Keys []string
}

// Search runs one search for pull requests. A parenthesized OR in a search silently finds nothing, so a
// caller that wants two searches joined runs both.
func (c Client) Search(ctx context.Context, query string) (Found, error) {
	out, err := c.GraphQL(ctx, []Field{{"query", searchDocument}, {"q", query}}, "")
	if err != nil {
		return Found{}, err
	}
	var answer struct {
		Data struct {
			Search *struct {
				IssueCount int `json:"issueCount"`
				Nodes      []*struct {
					Number     int `json:"number"`
					Repository *struct {
						NameWithOwner string `json:"nameWithOwner"`
					} `json:"repository"`
				} `json:"nodes"`
			} `json:"search"`
		} `json:"data"`
	}
	if err := json.Unmarshal(out, &answer); err != nil {
		return Found{}, fmt.Errorf("gh api graphql printed no JSON for a search: %w", err)
	}
	if answer.Data.Search == nil {
		return Found{}, fmt.Errorf("gh api graphql gave no data.search")
	}
	found := Found{Count: answer.Data.Search.IssueCount}
	for _, n := range answer.Data.Search.Nodes {
		// A result that is no pull request has no number and no repository.
		if n == nil || n.Repository == nil {
			continue
		}
		found.Keys = append(found.Keys, n.Repository.NameWithOwner+"#"+strconv.Itoa(n.Number))
	}
	return found, nil
}

// countDocument is a search that is read for its count alone. GitHub's search needs a page size, and one
// result is the smallest page.
const countDocument = `query($q: String!) { search(query: $q, type: ISSUE, first: 1) { issueCount } }`

// SearchCount returns how many results a search has, and reads none of them. It is for a caller that asks
// whether anything matches, which is one small call where Search reads a hundred results.
func (c Client) SearchCount(ctx context.Context, query string) (int, error) {
	out, err := c.GraphQL(ctx, []Field{{"query", countDocument}, {"q", query}}, "")
	if err != nil {
		return 0, err
	}
	var answer struct {
		Data struct {
			Search *struct {
				IssueCount *int `json:"issueCount"`
			} `json:"search"`
		} `json:"data"`
	}
	if err := json.Unmarshal(out, &answer); err != nil {
		return 0, fmt.Errorf("gh api graphql printed no JSON for a search: %w", err)
	}
	if answer.Data.Search == nil || answer.Data.Search.IssueCount == nil {
		return 0, fmt.Errorf("gh api graphql gave no data.search.issueCount")
	}
	return *answer.Data.Search.IssueCount, nil
}

// downloadLimit is how long a download of a release's files may take. The default limit of a call is for an
// answer, and an archive over a slow line needs more.
const downloadLimit = 5 * time.Minute

// ReleaseDownload saves a release's files that match the patterns into dir. An empty tag means the latest
// release.
func (c Client) ReleaseDownload(ctx context.Context, repo, tag string, patterns []string, dir string) error {
	args := []string{"release", "download"}
	if tag != "" {
		args = append(args, tag)
	}
	args = append(args, "--repo", repo, "--dir", dir, "--clobber")
	for _, p := range patterns {
		args = append(args, "--pattern", p)
	}
	res, err := c.Run.Capture(ctx, proc.Cmd{Name: "gh", Args: args, Limit: downloadLimit})
	if err != nil {
		return err
	}
	if res.Status != 0 {
		return failed("gh release download from "+repo, res)
	}
	return nil
}

// split takes a repository apart into its host and its owner/name. A repository that names no host has none.
func split(repo string) (host, path string) {
	if strings.Count(repo, "/") < 2 {
		return "", repo
	}
	host, path, _ = strings.Cut(repo, "/")
	return host, path
}

// canRead reports, as an error, that the login cannot read a repository. GitHub answers "not found" for a
// private repository that the login cannot see, so a missing release and a missing login look alike without
// this question.
func (c Client) canRead(ctx context.Context, repo string) error {
	host, path := split(repo)
	args := []string{"api"}
	if host != "" {
		args = append(args, "--hostname", host)
	}
	args = append(args, "repos/"+path, "--jq", ".full_name")
	res, err := c.Run.Capture(ctx, proc.Cmd{Name: "gh", Args: args})
	if err != nil {
		return err
	}
	if res.Status != 0 {
		return fmt.Errorf("gh cannot read %s, so its releases cannot be seen: check `gh auth status`, and that the account can read the repository: %w", repo, failed("gh api repos/"+path, res))
	}
	return nil
}

// ErrNoRelease reports that the repository has no release, or none with the tag that was asked for.
var ErrNoRelease = errors.New("no such release")

// Release returns the tag of a release of a repository: the latest one for an empty tag, or the one with that
// tag. The error wraps ErrNoRelease when there is none. A repository that the login cannot read is another
// error, which says so.
func (c Client) Release(ctx context.Context, repo, tag string) (string, error) {
	args := []string{"release", "view"}
	if tag != "" {
		args = append(args, tag)
	}
	args = append(args, "--repo", repo, "--json", "tagName")
	res, err := c.Run.Capture(ctx, proc.Cmd{Name: "gh", Args: args})
	if err != nil {
		return "", err
	}
	if res.Status != 0 {
		if strings.Contains(string(res.Stderr), "release not found") {
			if err := c.canRead(ctx, repo); err != nil {
				return "", err
			}
			return "", fmt.Errorf("%s: %w", repo, ErrNoRelease)
		}
		return "", failed("gh release view", res)
	}
	var answer struct {
		TagName string `json:"tagName"`
	}
	if err := json.Unmarshal(res.Stdout, &answer); err != nil {
		return "", fmt.Errorf("gh release view printed no JSON: %w", err)
	}
	if answer.TagName == "" {
		return "", fmt.Errorf("gh release view gave no tagName")
	}
	return answer.TagName, nil
}

// provenance is the kind of attestation that gadfly asks for and verifies: SLSA build provenance, which says
// which workflow built a file. It is the kind that `gh attestation verify` checks when no other is named.
const provenance = "https://slsa.dev/provenance/v1"

// Attested reports whether GitHub lists an attestation of build provenance for the SHA-256 digest of one of
// a repository's files. GitHub answers 404 for a digest that has none, which is an answer and not an error.
// repo names the host, as in github.com/owner/name.
//
// The question names the kind. GitHub lists an attestation of its own for each file of an immutable release,
// which says that the file belongs to the release and nothing about who built it. `gh attestation verify`
// does not count that one, so a file with it alone would read as attested and then fail to verify.
func (c Client) Attested(ctx context.Context, repo, digest string) (bool, error) {
	host, path, ok := strings.Cut(repo, "/")
	if !ok || strings.Count(path, "/") != 1 {
		return false, fmt.Errorf("%q is not host/owner/name", repo)
	}
	call := "repos/" + path + "/attestations/sha256:" + digest
	// A field makes gh send a POST, so the method is named.
	res, err := c.Run.Capture(ctx, proc.Cmd{Name: "gh", Args: []string{"api", "--hostname", host, "-X", "GET", call, "-f", "predicate_type=" + provenance}})
	if err != nil {
		return false, err
	}
	if res.Status != 0 {
		if strings.Contains(string(res.Stderr), "HTTP 404") {
			return false, nil
		}
		return false, failed("gh api "+call, res)
	}
	var answer struct {
		Attestations []json.RawMessage `json:"attestations"`
	}
	if err := json.Unmarshal(res.Stdout, &answer); err != nil {
		return false, fmt.Errorf("gh api %s printed no JSON: %w", call, err)
	}
	return len(answer.Attestations) > 0, nil
}

// AttestationVerify checks a file against its attestation of build provenance, with `gh attestation verify`. A file that does not
// pass is an error. It asks the host that repo names, as Attested does, and not the one that gh would pick.
func (c Client) AttestationVerify(ctx context.Context, repo, file string) error {
	host, path := split(repo)
	// The kind is the one that Attested asks about, so that the two never mean two things.
	args := []string{"attestation", "verify", file, "--repo", path, "--predicate-type", provenance}
	if host != "" {
		args = append(args, "--hostname", host)
	}
	res, err := c.Run.Capture(ctx, proc.Cmd{Name: "gh", Args: args})
	if err != nil {
		return err
	}
	if res.Status != 0 {
		return failed("gh attestation verify", res)
	}
	return nil
}

// VerifyChecksum compares a file's SHA-256 with the line for its name in a checksums file of the form that
// goreleaser writes: the sum, spaces and the name. A file with no line, and a sum that differs, are errors.
func VerifyChecksum(file, checksums string) error {
	_, err := Checksum(file, checksums)
	return err
}

// Checksum does what VerifyChecksum does, and returns the file's SHA-256 in hexadecimal.
func Checksum(file, checksums string) (string, error) {
	name := filepath.Base(file)
	list, err := os.ReadFile(checksums)
	if err != nil {
		return "", fmt.Errorf("the release has no checksums.txt: %w", err)
	}
	want := ""
	scanner := bufio.NewScanner(bytes.NewReader(list))
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) == 2 && strings.TrimPrefix(fields[1], "*") == name {
			want = fields[0]
		}
	}
	if want == "" {
		return "", fmt.Errorf("checksums.txt of the release has no line for %s", name)
	}
	f, err := os.Open(file)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("the release has no %s", name)
		}
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	got := hex.EncodeToString(h.Sum(nil))
	if !strings.EqualFold(got, want) {
		return "", fmt.Errorf("%s of the release does not match checksums.txt: its SHA-256 is %s, and the list has %s", name, got, want)
	}
	return got, nil
}

// failed describes a gh call that exited with a status that the caller did not ask about.
func failed(call string, res proc.Result) error {
	detail := strings.TrimSpace(string(res.Stderr))
	if detail == "" {
		detail = strings.TrimSpace(string(res.Stdout))
	}
	if detail == "" {
		return fmt.Errorf("%s exited with status %d", call, res.Status)
	}
	return fmt.Errorf("%s exited with status %d: %s", call, res.Status, firstLine(detail))
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

// fileLimit is how long the fetch of one file may take.
const fileLimit = 2 * time.Minute

// FileAtTag returns one file of a repository as it is at a tag. repo names the host and the repository, as
// github.com/owner/name, so that gh does not take the repository from another host that the user is logged
// in to. path is the file's path from the repository's root.
func (c Client) FileAtTag(ctx context.Context, repo, tag, path string) ([]byte, error) {
	host, slug, ok := strings.Cut(repo, "/")
	if !ok {
		return nil, fmt.Errorf("%q names no host and repository", repo)
	}
	args := []string{"api", "--hostname", host, "-H", "Accept: application/vnd.github.raw", "repos/" + slug + "/contents/" + path + "?ref=" + url.QueryEscape(tag)}
	res, err := c.Run.Capture(ctx, proc.Cmd{Name: "gh", Args: args, Limit: fileLimit})
	if err != nil {
		return nil, err
	}
	if res.Status != 0 {
		return nil, failed("gh api "+args[len(args)-1], res)
	}
	return res.Stdout, nil
}
