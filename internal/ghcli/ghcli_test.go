package ghcli

import (
	"context"
	"errors"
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
	d.Add("gh", standin.Answer{When: []string{"api", "graphql"}, Stdout: `{"data":{"viewer":{"login":"octo"}}}`})
	login, err := client().Viewer(context.Background())
	if err != nil || login != "octo" {
		t.Fatalf("login = %q, err = %v", login, err)
	}
	if got := d.Calls("gh"); !reflect.DeepEqual(got, [][]string{{"api", "graphql", "-f", "query={viewer{login}}"}}) {
		t.Errorf("calls = %q", got)
	}

	d = standin.New(t)
	d.Add("gh", standin.Answer{Stdout: `{"data":{"viewer":null}}`})
	if _, err := client().Viewer(context.Background()); err == nil {
		t.Error("no error for an answer with no login")
	}
	d = standin.New(t)
	d.Add("gh", standin.Answer{Stderr: "HTTP 401\n", Status: 1})
	if _, err := client().Viewer(context.Background()); err == nil || !strings.Contains(err.Error(), "HTTP 401") {
		t.Errorf("err = %v", err)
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
