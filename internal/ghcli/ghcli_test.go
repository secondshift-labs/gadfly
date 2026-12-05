package ghcli

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/secondshift-labs/gadfly/internal/proc"
	"github.com/secondshift-labs/gadfly/internal/testutil/standin"
)

func client() Client { return Client{Run: proc.OS{}} }

func TestAuthStatusReadsTheLoginAndTheScopes(t *testing.T) {
	d := standin.New(t)
	d.Add("gh", standin.Answer{When: []string{"auth", "status"}, Stdout: `{"hosts":{
		"ghe.example.test":[{"state":"success","active":true,"host":"ghe.example.test","login":"other","scopes":"repo"}],
		"github.com":[
			{"state":"success","active":false,"host":"github.com","login":"second","scopes":"repo"},
			{"state":"success","active":true,"host":"github.com","login":"octo","scopes":"gist, read:org, repo"}
		]}}`})
	auth, err := client().AuthStatus(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := Auth{LoggedIn: true, Host: "github.com", Login: "octo", Scopes: []string{"gist", "read:org", "repo"}}
	if !reflect.DeepEqual(auth, want) {
		t.Errorf("auth = %+v, want %+v", auth, want)
	}
	if got := d.Calls("gh"); !reflect.DeepEqual(got, [][]string{{"auth", "status", "--json", "hosts"}}) {
		t.Errorf("calls = %q", got)
	}
}

// gh can hold a login on more than one host. The answer is the login on the host that gh itself uses, which
// is not always github.com and is never a matter of the order in which gh lists the hosts.
func TestAuthStatusReadsTheHostThatGhUses(t *testing.T) {
	account := func(host, login string) string {
		return `"` + host + `":[{"state":"success","active":true,"host":"` + host + `","login":"` + login + `","scopes":"repo"}]`
	}
	for name, c := range map[string]struct {
		hosts, ghHost string
		want          Auth
	}{
		"the only host, which is not github.com": {
			hosts: account("ghe.example.test", "solo"),
			want:  Auth{LoggedIn: true, Host: "ghe.example.test", Login: "solo", Scopes: []string{"repo"}}},
		"two hosts and neither is github.com": {
			hosts: account("ghe.example.test", "one") + "," + account("git.example.test", "two"),
			want:  Auth{Host: "github.com"}},
		"GH_HOST names one of two hosts": {
			hosts: account("github.com", "octo") + "," + account("ghe.example.test", "other"), ghHost: "ghe.example.test",
			want: Auth{LoggedIn: true, Host: "ghe.example.test", Login: "other", Scopes: []string{"repo"}}},
		"GH_HOST in another case": {
			hosts: account("github.com", "octo") + "," + account("ghe.example.test", "other"), ghHost: "GHE.example.test",
			want: Auth{LoggedIn: true, Host: "ghe.example.test", Login: "other", Scopes: []string{"repo"}}},
		"GH_HOST names a host with no login": {
			hosts: account("github.com", "octo"), ghHost: "ghe.example.test",
			want: Auth{Host: "ghe.example.test"}},
	} {
		t.Run(name, func(t *testing.T) {
			d := standin.New(t)
			d.Add("gh", standin.Answer{Stdout: `{"hosts":{` + c.hosts + `}}`})
			// The stand-ins empty the variable, so it is set after them.
			t.Setenv("GH_HOST", c.ghHost)
			// The answer must not depend on the order of a map, so each case is asked many times.
			for range 20 {
				auth, err := client().AuthStatus(context.Background())
				if err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(auth, c.want) {
					t.Fatalf("auth = %+v, want %+v", auth, c.want)
				}
			}
		})
	}
}

func TestNotLoggedInIsAnAnswer(t *testing.T) {
	for name, stdout := range map[string]string{
		"no host":       `{"hosts":{}}`,
		"a bad token":   `{"hosts":{"github.com":[{"state":"error","active":true,"host":"github.com","login":"octo","scopes":""}]}}`,
		"none active":   `{"hosts":{"github.com":[{"state":"success","active":false,"host":"github.com","login":"octo","scopes":"repo"}]}}`,
		"hosts is null": `{"hosts":null}`,
	} {
		t.Run(name, func(t *testing.T) {
			d := standin.New(t)
			d.Add("gh", standin.Answer{Stdout: stdout})
			auth, err := client().AuthStatus(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if auth.LoggedIn {
				t.Errorf("auth = %+v, want not logged in", auth)
			}
		})
	}
}

func TestAuthStatusFaults(t *testing.T) {
	t.Run("gh is missing", func(t *testing.T) {
		standin.Only(t)
		if _, err := client().AuthStatus(context.Background()); !errors.Is(err, proc.ErrNotFound) {
			t.Errorf("err = %v, want ErrNotFound", err)
		}
	})
	t.Run("gh fails", func(t *testing.T) {
		d := standin.New(t)
		d.Add("gh", standin.Answer{Stderr: "unknown flag: --json\nusage\n", Status: 1})
		_, err := client().AuthStatus(context.Background())
		if err == nil || !strings.Contains(err.Error(), "status 1: unknown flag: --json") {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("gh prints no JSON", func(t *testing.T) {
		d := standin.New(t)
		d.Add("gh", standin.Answer{Stdout: "Logged in\n"})
		if _, err := client().AuthStatus(context.Background()); err == nil {
			t.Error("no error for output that is not JSON")
		}
	})
}

func TestHasScope(t *testing.T) {
	a := Auth{Scopes: []string{"repo", "admin:org"}}
	if !a.HasScope("repo") || !a.HasScope("read:org") {
		t.Errorf("%v lacks repo or read:org", a.Scopes)
	}
	if a.HasScope("workflow") {
		t.Error("has workflow")
	}
	if (Auth{}).HasScope("repo") {
		t.Error("a token with no scopes has repo")
	}
}

func TestViewer(t *testing.T) {
	d := standin.New(t)
	d.Add("gh", standin.Answer{When: []string{"api", "graphql"}, Stdout: "octo\n"})
	login, err := client().Viewer(context.Background())
	if err != nil || login != "octo" {
		t.Fatalf("login = %q, err = %v", login, err)
	}
	// What the queue script sent: the query, and gh's own filter for the login.
	if got := d.Calls("gh"); !reflect.DeepEqual(got, [][]string{{"api", "graphql", "-f", "query={viewer{login}}", "--jq", ".data.viewer.login"}}) {
		t.Errorf("calls = %q", got)
	}

	// No login is an answer, which the caller reads. gh's filter prints the word null for it.
	for _, stdout := range []string{"null\n", "", "\n"} {
		d = standin.New(t)
		d.Add("gh", standin.Answer{Stdout: stdout})
		if login, err := client().Viewer(context.Background()); err != nil || login != "" {
			t.Errorf("an answer of %q: login %q, err %v", stdout, login, err)
		}
	}
	d = standin.New(t)
	d.Add("gh", standin.Answer{Stderr: "HTTP 401\n", Status: 1})
	if _, err := client().Viewer(context.Background()); err == nil || !strings.Contains(err.Error(), "HTTP 401") {
		t.Errorf("err = %v", err)
	}
}

func TestGraphQL(t *testing.T) {
	d := standin.New(t)
	d.Add("gh", standin.Answer{When: []string{"api", "graphql"}, Stdout: `[1]`})
	out, err := client().GraphQL(context.Background(), []Field{{"query", "query { a }"}, {"q", "is:pr -author:@me"}}, "[.data[]]")
	if err != nil || string(out) != "[1]" {
		t.Fatalf("out %q, err %v", out, err)
	}
	if _, err := client().GraphQL(context.Background(), []Field{{"query", "{ b }"}}, ""); err != nil {
		t.Fatal(err)
	}
	// One -f for each field, in their order, and --jq only with a filter. A value is one argument, whatever
	// it holds.
	want := [][]string{
		{"api", "graphql", "-f", "query=query { a }", "-f", "q=is:pr -author:@me", "--jq", "[.data[]]"},
		{"api", "graphql", "-f", "query={ b }"},
	}
	if got := d.Calls("gh"); !reflect.DeepEqual(got, want) {
		t.Errorf("calls = %q, want %q", got, want)
	}
	// gh exits with a status for an answer that holds errors.
	d = standin.New(t)
	d.Add("gh", standin.Answer{Stdout: `{"errors":[{"message":"Could not resolve to a Repository"}]}`, Stderr: "gh: Could not resolve to a Repository\n", Status: 1})
	if _, err := client().GraphQL(context.Background(), nil, ""); err == nil || !strings.Contains(err.Error(), "Could not resolve to a Repository") {
		t.Errorf("err = %v", err)
	}
}

func TestSearch(t *testing.T) {
	d := standin.New(t)
	d.Add("gh", standin.Answer{When: []string{"api", "graphql"}, Stdout: `{"data":{"search":{"issueCount":140,"nodes":[
		{"number":12,"repository":{"nameWithOwner":"acme/alpha"}},
		{},
		null,
		{"number":7,"repository":{"nameWithOwner":"acme/beta-platform"}}]}}}`})
	found, err := client().Search(context.Background(), "is:pr org:acme review-requested:@me")
	if err != nil {
		t.Fatal(err)
	}
	// The count is of every result, and the keys are of the pull requests on this page. A result that is no
	// pull request is left out.
	if found.Count != 140 || !reflect.DeepEqual(found.Keys, []string{"acme/alpha#12", "acme/beta-platform#7"}) {
		t.Errorf("found = %+v", found)
	}
	want := [][]string{{"api", "graphql", "-f", "query=" + searchDocument, "-f", "q=is:pr org:acme review-requested:@me"}}
	if got := d.Calls("gh"); !reflect.DeepEqual(got, want) {
		t.Errorf("calls = %q, want %q", got, want)
	}
	for name, stdout := range map[string]string{"no JSON": "not json", "no search": `{"data":{}}`} {
		d = standin.New(t)
		d.Add("gh", standin.Answer{Stdout: stdout})
		if _, err := client().Search(context.Background(), "q"); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestReleaseDownload(t *testing.T) {
	d := standin.New(t)
	d.Add("gh", standin.Answer{When: []string{"release", "download"}})
	if err := client().ReleaseDownload(context.Background(), "owner/repo", "", []string{"install.sh", "checksums.txt"}, "/tmp/x"); err != nil {
		t.Fatal(err)
	}
	if err := client().ReleaseDownload(context.Background(), "owner/repo", "v1.2.3", []string{"a"}, "/tmp/y"); err != nil {
		t.Fatal(err)
	}
	want := [][]string{
		{"release", "download", "--repo", "owner/repo", "--dir", "/tmp/x", "--clobber", "--pattern", "install.sh", "--pattern", "checksums.txt"},
		{"release", "download", "v1.2.3", "--repo", "owner/repo", "--dir", "/tmp/y", "--clobber", "--pattern", "a"},
	}
	if got := d.Calls("gh"); !reflect.DeepEqual(got, want) {
		t.Errorf("calls = %q, want %q", got, want)
	}

	d = standin.New(t)
	d.Add("gh", standin.Answer{Stderr: "release not found\n", Status: 1})
	err := client().ReleaseDownload(context.Background(), "owner/repo", "", nil, "/tmp/x")
	if err == nil || !strings.Contains(err.Error(), "release not found") {
		t.Errorf("err = %v", err)
	}
}

func TestRelease(t *testing.T) {
	d := standin.New(t)
	d.Add("gh", standin.Answer{When: []string{"release", "view"}, Stdout: `{"tagName":"v3.4.0"}`})
	for _, tag := range []string{"", "v3.4.0"} {
		got, err := client().Release(context.Background(), "github.com/acme/tool", tag)
		if err != nil || got != "v3.4.0" {
			t.Errorf("Release(%q) = %q, %v", tag, got, err)
		}
	}
	want := [][]string{
		{"release", "view", "--repo", "github.com/acme/tool", "--json", "tagName"},
		{"release", "view", "v3.4.0", "--repo", "github.com/acme/tool", "--json", "tagName"},
	}
	if got := d.Calls("gh"); !reflect.DeepEqual(got, want) {
		t.Errorf("calls = %q, want %q", got, want)
	}

	// "Not found" is a missing release only when the login can read the repository.
	d = standin.New(t)
	d.Add("gh",
		standin.Answer{When: []string{"release", "view"}, Stderr: "release not found\n", Status: 1},
		standin.Answer{When: []string{"api"}, Stdout: "acme/tool\n"},
	)
	if _, err := client().Release(context.Background(), "github.com/acme/tool", ""); !errors.Is(err, ErrNoRelease) {
		t.Errorf("err = %v, want ErrNoRelease", err)
	}
	want = [][]string{
		{"release", "view", "--repo", "github.com/acme/tool", "--json", "tagName"},
		{"api", "--hostname", "github.com", "repos/acme/tool", "--jq", ".full_name"},
	}
	if got := d.Calls("gh"); !reflect.DeepEqual(got, want) {
		t.Errorf("calls = %q, want %q", got, want)
	}
	// GitHub says the same for a private repository that the login cannot see, which is not a missing release.
	d = standin.New(t)
	d.Add("gh",
		standin.Answer{When: []string{"release", "view"}, Stderr: "release not found\n", Status: 1},
		standin.Answer{When: []string{"api"}, Stderr: "gh: Not Found (HTTP 404)\n", Status: 1},
	)
	_, err := client().Release(context.Background(), "github.com/acme/tool", "")
	if err == nil || errors.Is(err, ErrNoRelease) || !strings.Contains(err.Error(), "gh cannot read github.com/acme/tool") || !strings.Contains(err.Error(), "gh auth status") {
		t.Errorf("err = %v, want one that says that the repository cannot be read", err)
	}
	d = standin.New(t)
	d.Add("gh", standin.Answer{Stderr: "HTTP 401: Bad credentials\n", Status: 1})
	if _, err := client().Release(context.Background(), "github.com/acme/tool", ""); err == nil || errors.Is(err, ErrNoRelease) {
		t.Errorf("err = %v, want a failure that is not a missing release", err)
	}
	d = standin.New(t)
	d.Add("gh", standin.Answer{Stdout: `{}`})
	if _, err := client().Release(context.Background(), "github.com/acme/tool", ""); err == nil {
		t.Error("an answer with no tag gave no error")
	}
}

func TestAttested(t *testing.T) {
	digest := strings.Repeat("ab", 32)
	d := standin.New(t)
	d.Add("gh", standin.Answer{When: []string{"api"}, Stdout: `{"attestations":[{"bundle":{}}]}`})
	has, err := client().Attested(context.Background(), "github.com/acme/tool", digest)
	if err != nil || !has {
		t.Errorf("has %v, err %v", has, err)
	}
	// The question names the kind. GitHub lists an attestation of its own for each file of an immutable
	// release, which `gh attestation verify` does not count as provenance.
	if got := d.Calls("gh"); !reflect.DeepEqual(got, [][]string{{"api", "--hostname", "github.com", "-X", "GET",
		"repos/acme/tool/attestations/sha256:" + digest, "-f", "predicate_type=https://slsa.dev/provenance/v1"}}) {
		t.Errorf("calls = %q", got)
	}
	// 404 is GitHub's answer for a digest that has none.
	d = standin.New(t)
	d.Add("gh", standin.Answer{Stdout: `{"message":"Not Found","status":"404"}`, Stderr: "gh: Not Found (HTTP 404)\n", Status: 1})
	if has, err = client().Attested(context.Background(), "github.com/acme/tool", digest); err != nil || has {
		t.Errorf("a 404: has %v, err %v", has, err)
	}
	d = standin.New(t)
	d.Add("gh", standin.Answer{Stdout: `{"attestations":[]}`})
	if has, err = client().Attested(context.Background(), "github.com/acme/tool", digest); err != nil || has {
		t.Errorf("an empty list: has %v, err %v", has, err)
	}
	// Any other failure is an error, and the caller decides what it means.
	d = standin.New(t)
	d.Add("gh", standin.Answer{Stderr: "gh: Service Unavailable (HTTP 503)\n", Status: 1})
	if _, err = client().Attested(context.Background(), "github.com/acme/tool", digest); err == nil {
		t.Error("a 503 gave no error")
	}
	if _, err = client().Attested(context.Background(), "acme/tool", digest); err == nil {
		t.Error("a repository with no host gave no error")
	}
}

func TestAttestationVerify(t *testing.T) {
	d := standin.New(t)
	d.Add("gh", standin.Answer{When: []string{"attestation", "verify"}})
	if err := client().AttestationVerify(context.Background(), "github.com/acme/tool", "/tmp/a.tar.gz"); err != nil {
		t.Fatal(err)
	}
	// The host goes with the call, so that gh does not ask another one that GH_HOST names.
	if got := d.Calls("gh"); !reflect.DeepEqual(got, [][]string{{"attestation", "verify", "/tmp/a.tar.gz", "--repo", "acme/tool", "--predicate-type", "https://slsa.dev/provenance/v1", "--hostname", "github.com"}}) {
		t.Errorf("calls = %q", got)
	}
	d = standin.New(t)
	d.Add("gh", standin.Answer{Stderr: "verification failed\n", Status: 1})
	if err := client().AttestationVerify(context.Background(), "github.com/acme/tool", "/tmp/a.tar.gz"); err == nil || !strings.Contains(err.Error(), "verification failed") {
		t.Errorf("err = %v", err)
	}
}

func TestVerifyChecksum(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "install.sh")
	if err := os.WriteFile(file, []byte("echo hi\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h := sha256.Sum256([]byte("echo hi\n"))
	sum := hex.EncodeToString(h[:])
	list := filepath.Join(dir, "checksums.txt")
	write := func(text string) {
		t.Helper()
		if err := os.WriteFile(list, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("0000  other.tar.gz\n" + sum + "  install.sh\n")
	if got, err := Checksum(file, list); err != nil || got != sum {
		t.Errorf("a matching sum: %q, %v", got, err)
	}
	write(strings.ToUpper(sum) + " *install.sh\n")
	if err := VerifyChecksum(file, list); err != nil {
		t.Errorf("an upper-case sum with a binary mark: %v", err)
	}
	write(strings.Repeat("ab", 32) + "  install.sh\n")
	if err := VerifyChecksum(file, list); err == nil || !strings.Contains(err.Error(), "does not match checksums.txt") {
		t.Errorf("a sum that differs: %v", err)
	}
	write(sum + "  other.sh\n")
	if err := VerifyChecksum(file, list); err == nil || !strings.Contains(err.Error(), "no line for install.sh") {
		t.Errorf("no line: %v", err)
	}
	write(sum + "  absent.sh\n")
	if err := VerifyChecksum(filepath.Join(dir, "absent.sh"), list); err == nil || !strings.Contains(err.Error(), "has no absent.sh") {
		t.Errorf("a file that is not there: %v", err)
	}
	if err := VerifyChecksum(file, filepath.Join(dir, "absent.txt")); err == nil || !strings.Contains(err.Error(), "no checksums.txt") {
		t.Errorf("no list: %v", err)
	}
}

func TestSearchCount(t *testing.T) {
	d := standin.New(t)
	d.Add("gh", standin.Answer{When: []string{"api", "graphql"}, Stdout: `{"data":{"search":{"issueCount":3}}}`})
	n, err := client().SearchCount(context.Background(), "is:pr org:acme updated:>=2026-08-28T11:00:00Z")
	if n != 3 || err != nil {
		t.Errorf("count = %d, %v", n, err)
	}
	// One result is asked for, and none is read.
	want := [][]string{{"api", "graphql", "-f", "query=" + countDocument, "-f", "q=is:pr org:acme updated:>=2026-08-28T11:00:00Z"}}
	if got := d.Calls("gh"); !reflect.DeepEqual(got, want) || !strings.Contains(countDocument, "first: 1)") {
		t.Errorf("calls = %q, want %q", got, want)
	}
	// An answer with no count is an error, and never a count of none: a caller reads none as "nothing changed".
	for name, answer := range map[string]standin.Answer{
		"no JSON":   {Stdout: "not json"},
		"no search": {Stdout: `{"data":{}}`},
		"no count":  {Stdout: `{"data":{"search":{}}}`},
		"a failure": {Stderr: "gh: rate limited\n", Status: 1},
	} {
		d = standin.New(t)
		d.Add("gh", answer)
		if n, err := client().SearchCount(context.Background(), "q"); err == nil {
			t.Errorf("%s: no error, count %d", name, n)
		}
	}
}
