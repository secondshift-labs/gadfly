// Package ghcli holds gadfly's calls to GitHub, each made through the gh command.
package ghcli

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/secondshift-labs/gadfly/internal/proc"
)

// Client makes gh calls through a Runner.
type Client struct {
	Run proc.Runner
}

// Auth is the answer of AuthStatus.
type Auth struct {
	// LoggedIn is false when gh holds no working login. That is an answer, and not an error.
	LoggedIn bool
	Host     string
	Login    string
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

// AuthStatus reads the active login and its scopes from `gh auth status --json hosts`. It prefers github.com
// when gh knows more than one host.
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
	var found *Auth
	for host, accounts := range answer.Hosts {
		for _, a := range accounts {
			if !a.Active || a.State != "success" {
				continue
			}
			auth := Auth{LoggedIn: true, Host: host, Login: a.Login}
			for _, s := range strings.Split(a.Scopes, ",") {
				if s = strings.TrimSpace(s); s != "" {
					auth.Scopes = append(auth.Scopes, s)
				}
			}
			if found == nil || host == "github.com" {
				found = &auth
			}
		}
	}
	if found == nil {
		return Auth{}, nil
	}
	return *found, nil
}

// Viewer returns the login that GitHub gives for the token.
func (c Client) Viewer(ctx context.Context) (string, error) {
	res, err := c.Run.Capture(ctx, proc.Cmd{Name: "gh", Args: []string{"api", "graphql", "-f", "query={viewer{login}}"}})
	if err != nil {
		return "", err
	}
	if res.Status != 0 {
		return "", failed("gh api graphql", res)
	}
	var answer struct {
		Data struct {
			Viewer struct {
				Login string `json:"login"`
			} `json:"viewer"`
		} `json:"data"`
	}
	if err := json.Unmarshal(res.Stdout, &answer); err != nil {
		return "", fmt.Errorf("gh api graphql printed no JSON: %w", err)
	}
	if answer.Data.Viewer.Login == "" {
		return "", fmt.Errorf("gh api graphql gave no data.viewer.login")
	}
	return answer.Data.Viewer.Login, nil
}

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
	res, err := c.Run.Capture(ctx, proc.Cmd{Name: "gh", Args: args})
	if err != nil {
		return err
	}
	if res.Status != 0 {
		return failed("gh release download from "+repo, res)
	}
	return nil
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
