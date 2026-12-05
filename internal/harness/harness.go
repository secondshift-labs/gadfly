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
	// oldMarketplace is the name that releases up to 3.1.0 gave the marketplace, and oldPluginID is the plugin
	// that was installed from it.
	oldMarketplace = "gadfly-bench"
	oldPluginID    = "gadfly@" + oldMarketplace
	// Repo is gadfly's repository, as the harnesses' commands take it.
	Repo = "secondshift-labs/gadfly"
	// subagents is the Pi package that gadfly's skills need.
	subagents = "npm:pi-subagents"
)

// installLimit is how long one command of an install may take. An install clones a repository.
const installLimit = 5 * time.Minute

// listLimit is how long a harness may take to list its plugins. Codex can fetch its catalog of remote plugins
// before it lists. Measured once, with Codex 0.171.0: one list took 68 seconds and left Codex a copy of the
// catalog of 125 MB, and the lists after it took 1 second. The list before that one had been stopped at the
// default limit of 30 seconds, and had left no copy. So under a limit that is shorter than the fetch, running
// the command again does not help. The list of the marketplaces ran in that install too, was not stopped, and
// keeps the default limit.
const listLimit = 5 * time.Minute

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
	out, err := h.call(ctx, run, listLimit, h.list...)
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
	version, _, err := claudePlugin(stdout, PluginID)
	return version, err
}

// claudePlugin reads the plugin with an id from what `claude plugin list --json` prints: its version, and
// whether the user has it.
func claudePlugin(stdout []byte, id string) (version string, found bool, err error) {
	var plugins []struct {
		ID      string `json:"id"`
		Version string `json:"version"`
		Scope   string `json:"scope"`
	}
	if err := json.Unmarshal(stdout, &plugins); err != nil {
		return "", false, fmt.Errorf("printed no JSON list: %w", err)
	}
	// Claude Code also lists a plugin once for each project that has it.
	for _, p := range plugins {
		if p.ID == id && (p.Scope == "" || p.Scope == "user") {
			return p.Version, true, nil
		}
	}
	return "", false, nil
}

func codexVersion(stdout []byte) (string, error) {
	version, _, err := codexPlugin(stdout, PluginID)
	return version, err
}

// codexPlugin reads the plugin with an id from what `codex plugin list --json` prints.
func codexPlugin(stdout []byte, id string) (version string, found bool, err error) {
	var answer struct {
		Installed []struct {
			PluginID string `json:"pluginId"`
			Version  string `json:"version"`
		} `json:"installed"`
	}
	if err := json.Unmarshal(stdout, &answer); err != nil {
		return "", false, fmt.Errorf("printed no JSON object: %w", err)
	}
	for _, p := range answer.Installed {
		if p.PluginID == id {
			return p.Version, true, nil
		}
	}
	return "", false, nil
}

// repoURL matches gadfly's repository as a harness records the source of a marketplace: the short form, or
// a URL of GitHub's over HTTPS or SSH.
var repoURL = regexp.MustCompile(`(?i)^(?:(?:git:|https://|ssh://)?(?:git@)?github\.com[/:])?secondshift-labs/gadfly(?:\.git)?/?$`)

// piGadfly matches the whole source of gadfly's package in `pi list`, in each form that `pi install` takes
// for a repository of GitHub's, and captures the ref after the @.
var piGadfly = regexp.MustCompile(`(?i)^(?:git:|https://|ssh://)(?:git@)?github\.com[/:]secondshift-labs/gadfly(?:\.git)?(?:@(\S+))?$`)

// piSubagents matches the source of the package that gadfly's skills need, from npm or from a repository.
var piSubagents = regexp.MustCompile(`(?:^npm:|[/:])pi-subagents(?:\.git)?(?:@\S+)?$`)

var (
	piTag    = regexp.MustCompile(`^v?(\d+\.\d+\.\d+)$`)
	piScheme = regexp.MustCompile(`^[a-z+]+:`)
	// piNamedGadfly matches a source whose last part is gadfly: a folder, or a repository of any owner.
	piNamedGadfly = regexp.MustCompile(`(?i)[/:]gadfly(?:\.git)?(?:@\S+)?$`)
)

// piUser is the part of `pi list` that holds the user's own packages. The packages of the working folder's
// project come after them, under their own heading, and are left out, as loupe's installer leaves them out.
func piUser(stdout []byte) []byte {
	user, _, _ := bytes.Cut(stdout, []byte("Project packages:"))
	return user
}

// piSources returns the sources of the user's own packages. `pi list` prints each source on a line of its
// own, below a heading that starts at the margin, and the folder that holds the package on the line after
// it, further in. Only the lines at the least indent are sources.
func piSources(stdout []byte) []string {
	lines := strings.Split(string(piUser(stdout)), "\n")
	indent := -1
	for _, line := range lines {
		text := strings.TrimLeft(line, " \t")
		if n := len(line) - len(text); text != "" && n > 0 && (indent < 0 || n < indent) {
			indent = n
		}
	}
	var sources []string
	for _, line := range lines {
		text := strings.TrimLeft(line, " \t")
		if text != "" && len(line)-len(text) == indent {
			sources = append(sources, strings.TrimSpace(text))
		}
	}
	return sources
}

// piPackage finds gadfly's package among the user's sources: the source as `pi list` prints it, which is
// what `pi remove` takes, and the release that it names. A package from a branch names no release.
func piPackage(sources []string) (source, version string) {
	for _, s := range sources {
		// A source can be followed by a note on the same line.
		token, _, _ := strings.Cut(s, " ")
		m := piGadfly.FindStringSubmatch(token)
		if m == nil {
			continue
		}
		if tag := piTag.FindStringSubmatch(m[1]); tag != nil {
			return token, tag[1]
		}
		return token, ""
	}
	return "", ""
}

// piVersion reads the tag from the source that `pi list` prints for the package. A package that was installed
// from a folder, or from a branch, names no release, and counts as not there.
func piVersion(stdout []byte) (string, error) {
	_, version := piPackage(piSources(stdout))
	return version, nil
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
		URL    string `json:"url"`
		Path   string `json:"path"`
	}
	if err := json.Unmarshal(out, &markets); err != nil {
		return Outcome{}, fmt.Errorf("`claude plugin marketplace list --json` printed no JSON list: %w", err)
	}
	have := false
	for _, m := range markets {
		if m.Name != Marketplace {
			continue
		}
		// A marketplace that was added by its short name has a repo, and one that was added by a URL has a url.
		ours := (m.Source == "github" && repoURL.MatchString(m.Repo)) || (m.Source == "git" && repoURL.MatchString(m.URL))
		if !ours {
			return Outcome{LeftAlone: "the marketplace " + Marketplace + " points at " + firstOf(m.Path, m.Repo, m.URL, m.Source) + ", and not at " + Repo}, nil
		}
		have = true
	}
	// Claude Code keeps a marketplace in the settings of the user, of a project or of one checkout. With no
	// scope its remove takes the marketplace out of all three, and a project's settings are a file of that
	// project's repository. So the remove and the add name the user's scope, and no other is changed.
	return installFrom(ctx, run, h, want, have, true, claudePlugin,
		[]string{"plugin", "marketplace", "remove", Marketplace, "--scope", "user"},
		[]string{"plugin", "marketplace", "add", Repo + "#v" + want, "--scope", "user"},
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
		if m.Source == nil || m.Source.Type != "git" || !repoURL.MatchString(m.Source.Source) {
			at := m.Root
			if m.Source != nil && m.Source.Source != "" {
				at = m.Source.Source
			}
			return Outcome{LeftAlone: "the marketplace " + Marketplace + " points at " + at + ", and not at " + Repo}, nil
		}
		have = true
	}
	return installFrom(ctx, run, h, want, have, false, codexPlugin,
		[]string{"plugin", "marketplace", "remove", Marketplace},
		[]string{"plugin", "marketplace", "add", Repo, "--ref", "v" + want},
		[]string{"plugin", "add", PluginID})
}

// installFrom is the part that Claude Code and Codex share: read the version, and then remove the
// marketplace, add it at the tag and install the plugin from it. have says that the marketplace is there, and
// plugin reads one plugin from the harness's list.
//
// scoped says that the remove names one scope. Such a remove fails when the marketplace is declared in
// another scope only, as where a project's settings declare it and the user's do not. Nothing of that scope
// is in the way of the add then, so the install goes on, and the remove's failure is reported only when the
// add fails after it.
func installFrom(ctx context.Context, run proc.Runner, h Harness, want string, have, scoped bool,
	plugin func(stdout []byte, id string) (version string, found bool, err error), remove, add, install []string) (Outcome, error) {
	out, err := h.call(ctx, run, listLimit, h.list...)
	if err != nil {
		return Outcome{}, err
	}
	version, _, err := plugin(out, PluginID)
	if err != nil {
		return Outcome{}, fmt.Errorf("`%s %s`: %w", h.Name, strings.Join(h.list, " "), err)
	}
	if version == want {
		return Outcome{Already: true}, nil
	}
	// The older plugin is told by the plugin itself. Its marketplace can be left over with nothing from it.
	if _, old, _ := plugin(out, oldPluginID); old {
		return Outcome{LeftAlone: "the plugin comes from the older marketplace " + oldMarketplace + "; remove that one, and run this again"}, nil
	}
	var notRemoved error
	if have {
		if _, err := h.call(ctx, run, installLimit, remove...); err != nil {
			if !scoped {
				return Outcome{}, err
			}
			notRemoved = err
		}
	}
	if _, err := h.call(ctx, run, installLimit, add...); err != nil {
		if notRemoved != nil {
			return Outcome{}, fmt.Errorf("%w, after %w", err, notRemoved)
		}
		return Outcome{}, err
	}
	if _, err := h.call(ctx, run, installLimit, install...); err != nil {
		return Outcome{}, err
	}
	return Outcome{Installed: true}, nil
}

func installPi(ctx context.Context, run proc.Runner, h Harness, want string) (Outcome, error) {
	out, err := h.call(ctx, run, listLimit, h.list...)
	if err != nil {
		return Outcome{}, err
	}
	sources := piSources(out)
	old, version := piPackage(sources)
	needed := false
	for _, source := range sources {
		token, _, _ := strings.Cut(source, " ")
		needed = needed || piSubagents.MatchString(token)
		if old != "" || !piNamedGadfly.MatchString(token) {
			continue
		}
		// A gadfly that is not this repository's was put there by hand: a folder, which has a path for its
		// source and no scheme before it, or another owner's repository.
		if !piScheme.MatchString(token) {
			return Outcome{LeftAlone: "the package comes from the folder " + source}, nil
		}
		return Outcome{LeftAlone: "the package comes from " + token + ", and not from " + Repo}, nil
	}
	if version == want {
		return Outcome{Already: true}, nil
	}
	if !needed {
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
