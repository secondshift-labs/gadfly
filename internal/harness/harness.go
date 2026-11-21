// Package harness knows how each harness holds the gadfly plugin: how to read the version that is installed,
// and how to install the plugin at a release's tag. The harnesses are Claude Code, Codex and Pi, and each has
// commands of its own for this.
package harness

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/secondshift-labs/gadfly/internal/proc"
)

const (
	// PluginID is the name that Claude Code and Codex list the gadfly plugin by.
	PluginID = "gadfly@gadfly"
	// Marketplace is the name of gadfly's marketplace in Claude Code and Codex.
	Marketplace = "gadfly"
	// oldMarketplace is the name that releases up to 3.1.0 gave the marketplace.
	oldMarketplace = "gadfly-bench"
	// Repo is gadfly's repository, as the harnesses' commands take it.
	Repo = "secondshift-labs/gadfly"
	// subagents is the Pi package that gadfly's skills need.
	subagents = "npm:pi-subagents"
)

// installLimit is how long one command of an install may take. An install clones a repository.
const installLimit = 5 * time.Minute

// Harness is one program that runs gadfly's skills.
type Harness struct {
	// Name is the harness's name, which is also its program's.
	Name string
	// list is the call that lists the installed plugins, and version reads gadfly's from what it prints.
	list    []string
	version func(stdout []byte) (string, error)
	install func(ctx context.Context, run proc.Runner, h Harness, want string) (Outcome, error)
}

// All lists the harnesses, in the order that the guide names them.
var All = []Harness{
	{Name: "claude", list: []string{"plugin", "list", "--json"}, version: claudeVersion, install: installClaude},
	{Name: "codex", list: []string{"plugin", "list", "--json"}, version: codexVersion, install: installCodex},
	{Name: "pi", list: []string{"list"}, version: piVersion, install: installPi},
}

// Named returns the harness with a name.
func Named(name string) (Harness, bool) {
	for _, h := range All {
		if h.Name == name {
			return h, true
		}
	}
	return Harness{}, false
}

// PluginVersion returns the version of the gadfly plugin that the user installed in the harness, or no text
// when the harness does not have it. Only the user's own plugins count: an entry that belongs to a project
// depends on a folder.
func (h Harness) PluginVersion(ctx context.Context, run proc.Runner) (string, error) {
	out, err := h.call(ctx, run, proc.DefaultLimit, h.list...)
	if err != nil {
		return "", err
	}
	version, err := h.version(out)
	if err != nil {
		return "", fmt.Errorf("`%s %s`: %w", h.Name, strings.Join(h.list, " "), err)
	}
	return version, nil
}

// call runs one command of the harness and returns what it printed. A status other than 0 is an error that
// names the command.
func (h Harness) call(ctx context.Context, run proc.Runner, limit time.Duration, args ...string) ([]byte, error) {
	command := h.Name + " " + strings.Join(args, " ")
	res, err := run.Capture(ctx, proc.Cmd{Name: h.Name, Args: args, Limit: limit})
	if err != nil {
		return nil, fmt.Errorf("`%s` failed: %w", command, err)
	}
	if res.Status != 0 {
		detail := strings.TrimSpace(string(res.Stderr))
		if i := strings.IndexByte(detail, '\n'); i >= 0 {
			detail = detail[:i]
		}
		if detail != "" {
			return nil, fmt.Errorf("`%s` exited with status %d: %s", command, res.Status, detail)
		}
		return nil, fmt.Errorf("`%s` exited with status %d", command, res.Status)
	}
	return res.Stdout, nil
}

func claudeVersion(stdout []byte) (string, error) {
	var plugins []struct {
		ID      string `json:"id"`
		Version string `json:"version"`
		Scope   string `json:"scope"`
	}
	if err := json.Unmarshal(stdout, &plugins); err != nil {
		return "", fmt.Errorf("printed no JSON list: %w", err)
	}
	// Claude Code also lists a plugin once for each project that has it.
	for _, p := range plugins {
		if p.ID == PluginID && (p.Scope == "" || p.Scope == "user") {
			return p.Version, nil
		}
	}
	return "", nil
}

func codexVersion(stdout []byte) (string, error) {
	var answer struct {
		Installed []struct {
			PluginID string `json:"pluginId"`
			Version  string `json:"version"`
		} `json:"installed"`
	}
	if err := json.Unmarshal(stdout, &answer); err != nil {
		return "", fmt.Errorf("printed no JSON object: %w", err)
	}
	for _, p := range answer.Installed {
		if p.PluginID == PluginID {
			return p.Version, nil
		}
	}
	return "", nil
}

var piSource = regexp.MustCompile(`git:github\.com/secondshift-labs/gadfly(?:\.git)?(?:@(\S+))?`)
var piTag = regexp.MustCompile(`^v?(\d+\.\d+\.\d+)$`)

// piUser is the part of `pi list` that holds the user's own packages. The packages of the working folder's
// project come after them, under their own heading, and are left out, as loupe's installer leaves them out.
func piUser(stdout []byte) []byte {
	user, _, _ := bytes.Cut(stdout, []byte("Project packages:"))
	return user
}

// piVersion reads the tag from the source that `pi list` prints for the package. A package that was installed
// from a folder, or from a branch, names no release, and counts as not there.
func piVersion(stdout []byte) (string, error) {
	m := piSource.FindSubmatch(piUser(stdout))
	if m == nil {
		return "", nil
	}
	if tag := piTag.FindSubmatch(m[1]); tag != nil {
		return string(tag[1]), nil
	}
	return "", nil
}

// Outcome is what an install did in one harness.
type Outcome struct {
	// Installed says that the plugin is now at the wanted version, and Already that it was there before.
	Installed bool
	Already   bool
	// LeftAlone says why nothing was changed, such as a marketplace that points at a local folder.
	LeftAlone string
}

// Install puts the gadfly plugin at a release's version into the harness: it removes the marketplace, or Pi's
// old source, and adds it again at the release's tag. It does nothing when the plugin is at that version, and
// it leaves alone a plugin that was installed from a local folder or from the older marketplace. Its error
// names the command that failed.
func (h Harness) Install(ctx context.Context, run proc.Runner, want string) (Outcome, error) {
	return h.install(ctx, run, h, want)
}

func installClaude(ctx context.Context, run proc.Runner, h Harness, want string) (Outcome, error) {
	out, err := h.call(ctx, run, proc.DefaultLimit, "plugin", "marketplace", "list", "--json")
	if err != nil {
		return Outcome{}, err
	}
	var markets []struct {
		Name   string `json:"name"`
		Source string `json:"source"`
		Repo   string `json:"repo"`
		Path   string `json:"path"`
	}
	if err := json.Unmarshal(out, &markets); err != nil {
		return Outcome{}, fmt.Errorf("`claude plugin marketplace list --json` printed no JSON list: %w", err)
	}
	have := false
	for _, m := range markets {
		switch {
		case m.Name == Marketplace && (m.Source != "github" || !strings.EqualFold(m.Repo, Repo)):
			return Outcome{LeftAlone: "the marketplace " + Marketplace + " points at " + firstOf(m.Path, m.Repo, m.Source) + ", and not at " + Repo}, nil
		case m.Name == Marketplace:
			have = true
		}
	}
	return installFrom(ctx, run, h, want, have, hasMarket(markets, func(i int) string { return markets[i].Name }),
		[]string{"plugin", "marketplace", "remove", Marketplace},
		[]string{"plugin", "marketplace", "add", Repo + "#v" + want},
		[]string{"plugin", "install", PluginID})
}

func installCodex(ctx context.Context, run proc.Runner, h Harness, want string) (Outcome, error) {
	out, err := h.call(ctx, run, proc.DefaultLimit, "plugin", "marketplace", "list", "--json")
	if err != nil {
		return Outcome{}, err
	}
	var answer struct {
		Marketplaces []struct {
			Name   string `json:"name"`
			Root   string `json:"root"`
			Source *struct {
				Type   string `json:"sourceType"`
				Source string `json:"source"`
			} `json:"marketplaceSource"`
		} `json:"marketplaces"`
	}
	if err := json.Unmarshal(out, &answer); err != nil {
		return Outcome{}, fmt.Errorf("`codex plugin marketplace list --json` printed no JSON object: %w", err)
	}
	have := false
	for _, m := range answer.Marketplaces {
		if m.Name != Marketplace {
			continue
		}
		if m.Source == nil || m.Source.Type != "git" || !strings.Contains(strings.ToLower(m.Source.Source), Repo) {
			at := m.Root
			if m.Source != nil && m.Source.Source != "" {
				at = m.Source.Source
			}
			return Outcome{LeftAlone: "the marketplace " + Marketplace + " points at " + at + ", and not at " + Repo}, nil
		}
		have = true
	}
	return installFrom(ctx, run, h, want, have, hasMarket(answer.Marketplaces, func(i int) string { return answer.Marketplaces[i].Name }),
		[]string{"plugin", "marketplace", "remove", Marketplace},
		[]string{"plugin", "marketplace", "add", Repo, "--ref", "v" + want},
		[]string{"plugin", "add", PluginID})
}

// hasMarket reports whether a list of marketplaces holds the older one.
func hasMarket[T any](markets []T, name func(i int) string) bool {
	for i := range markets {
		if name(i) == oldMarketplace {
			return true
		}
	}
	return false
}

// installFrom is the part that Claude Code and Codex share: read the version, and then remove the
// marketplace, add it at the tag and install the plugin from it.
func installFrom(ctx context.Context, run proc.Runner, h Harness, want string, have, old bool, remove, add, install []string) (Outcome, error) {
	version, err := h.PluginVersion(ctx, run)
	if err != nil {
		return Outcome{}, err
	}
	if version == want {
		return Outcome{Already: true}, nil
	}
	if !have && old {
		return Outcome{LeftAlone: "the plugin comes from the older marketplace " + oldMarketplace + "; remove that one, and run this again"}, nil
	}
	if have {
		if _, err := h.call(ctx, run, installLimit, remove...); err != nil {
			return Outcome{}, err
		}
	}
	for _, args := range [][]string{add, install} {
		if _, err := h.call(ctx, run, installLimit, args...); err != nil {
			return Outcome{}, err
		}
	}
	return Outcome{Installed: true}, nil
}

func installPi(ctx context.Context, run proc.Runner, h Harness, want string) (Outcome, error) {
	out, err := h.call(ctx, run, proc.DefaultLimit, "list")
	if err != nil {
		return Outcome{}, err
	}
	user := piUser(out)
	old := string(piSource.Find(user))
	if old == "" {
		// A package that was installed from a folder has a path for its source.
		for _, line := range strings.Split(string(user), "\n") {
			if source := strings.TrimSpace(line); strings.HasSuffix(source, "/gadfly") && !strings.HasPrefix(source, "git:") {
				return Outcome{LeftAlone: "the package comes from the folder " + source}, nil
			}
		}
	}
	if version, _ := piVersion(out); version == want {
		return Outcome{Already: true}, nil
	}
	if !bytes.Contains(user, []byte("pi-subagents")) {
		if _, err := h.call(ctx, run, installLimit, "install", subagents); err != nil {
			return Outcome{}, err
		}
	}
	if old != "" {
		if _, err := h.call(ctx, run, installLimit, "remove", old); err != nil {
			return Outcome{}, err
		}
	}
	if _, err := h.call(ctx, run, installLimit, "install", "git:github.com/"+Repo+"@v"+want); err != nil {
		return Outcome{}, err
	}
	return Outcome{Installed: true}, nil
}

func firstOf(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return "another source"
}
