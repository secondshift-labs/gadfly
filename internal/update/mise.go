package update

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/secondshift-labs/gadfly/internal/proc"
)

// miseName is mise's name for gadfly where no marker gives another one.
const miseName = "github:secondshift-labs/gadfly"

// miseRepo is the repository that the backend of gadfly's mise install names, whatever the backend: github,
// aqua or ubi. GitHub reads a repository's name in any case, and so does the comparison.
const miseRepo = "secondshift-labs/gadfly"

// miseMarkers are the files that mise writes into the folder of each tool that it installs, as mise's guide
// for tools that update themselves names them: .mise.backend.toml in the tool's folder of the default layout,
// and .mise-install.toml in each install's folder of the identity layout. name is the key that holds the
// name which mise's config gives the tool, an alias too, and backend the key that holds its backend.
var miseMarkers = []struct{ file, name, backend string }{
	{".mise.backend.toml", "short", "full"},
	{".mise-install.toml", "requested_as", "backend"},
}

// markerMax is the most of a marker that readMarker reads. mise writes a few lines.
const markerMax = 64 << 10

// toolName is what a name from a marker or from mise must look like to go into a command that a person runs,
// so that a marker which somebody else wrote puts no shell syntax in it.
var toolName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9@:/._+-]*$`)

// miseLimit is how long one call of mise may take. `mise outdated` asks the network for the latest versions.
const miseLimit = 10 * time.Second

// miseCopy is what gadfly knows of a binary that mise installed: the name that mise's config gives gadfly,
// and its backend, each checked to hold a tool's name and nothing more.
type miseCopy struct {
	name, backend string
}

// The marker that miseInstall found above a binary.
const (
	noMarker = iota
	// gadflyMarker: a marker of gadfly's own install.
	gadflyMarker
	// otherMarker: a marker of another tool's install, in which somebody put gadfly.
	otherMarker
)

// installedBy names the tool that installed the binary at a resolved path, mise or Homebrew, or gives no
// text, and for mise what its marker says. Such a binary is the tool's to replace, and the tool puts its own
// back.
//
// mise is recognized by its markers, which it writes wherever MISE_DATA_DIR or MISE_INSTALLS_DIR puts the
// install, in either layout. A binary below another tool's marker is nobody's but its owner's. Without any
// marker, as from a mise that writes none, a path under mise's installs folder, or in the folder that mise
// names after gadfly's backend and repository, counts.
func installedBy(path string) (string, miseCopy) {
	mc, found := miseInstall(path)
	switch found {
	case gadflyMarker:
		return "mise", mc
	case otherMarker:
		return "", miseCopy{}
	}
	switch {
	case strings.Contains(path, "/mise/installs/"), strings.Contains(path, "/installs/github-secondshift-labs-gadfly/"):
		return "mise", miseCopy{name: miseName, backend: miseName}
	// Homebrew keeps what it installs in its Cellar, and the path is resolved through the link in its bin
	// folder. A binary that somebody put into Homebrew's bin folder by hand is not Homebrew's.
	case strings.Contains(path, "/Cellar/"):
		return "Homebrew", miseCopy{}
	}
	return "", miseCopy{}
}

// miseInstall looks for one of mise's markers in each folder above the binary at path, up to the root, as
// mise's guide says. The first marker found decides. It is gadfly's when its backend names gadfly's
// repository. The name and the backend that it records stand where they hold a tool's name, and mise's own
// name for gadfly stands where they do not.
func miseInstall(path string) (miseCopy, int) {
	for dir := filepath.Dir(path); ; dir = filepath.Dir(dir) {
		for _, m := range miseMarkers {
			data, ok := readMarker(filepath.Join(dir, m.file))
			if !ok {
				continue
			}
			backend := markerValue(data, m.backend)
			if !namesGadfly(backend) {
				return miseCopy{}, otherMarker
			}
			mc := miseCopy{name: miseName, backend: miseName}
			if name := markerValue(data, m.name); toolName.MatchString(name) {
				mc.name = name
			}
			if toolName.MatchString(backend) {
				mc.backend = backend
			}
			return mc, gadflyMarker
		}
		if filepath.Dir(dir) == dir {
			return miseCopy{}, noMarker
		}
	}
}

// namesGadfly reports whether a backend of mise's, such as github:secondshift-labs/gadfly, aqua:… or
// ubi:…[exe=gadfly], names gadfly's repository and no other.
func namesGadfly(backend string) bool {
	_, repo, ok := strings.Cut(backend, ":")
	if !ok {
		return false
	}
	repo, _, _ = strings.Cut(repo, "[")
	repo, _, _ = strings.Cut(repo, "@")
	return strings.EqualFold(strings.TrimSpace(repo), miseRepo)
}

// readMarker reads a marker that is a regular file, up to markerMax. It opens the file without blocking, so
// that a pipe or a device in a marker's place cannot hold the command that looked.
func readMarker(path string) ([]byte, bool) {
	f, err := os.OpenFile(path, os.O_RDONLY|unix.O_NONBLOCK, 0) //nolint:gosec // G304: a fixed name in the binary's own folders.
	if err != nil {
		return nil, false
	}
	defer func() { _ = f.Close() }()
	if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() {
		return nil, false
	}
	data, err := io.ReadAll(io.LimitReader(f, markerMax))
	if err != nil {
		return nil, false
	}
	return data, true
}

// markerValue reads one string of mise's marker, which mise writes as key = "value" lines.
func markerValue(data []byte, key string) string {
	for line := range strings.Lines(string(data)) {
		k, v, ok := strings.Cut(line, "=")
		if !ok || strings.TrimSpace(k) != key {
			continue
		}
		if s, err := strconv.Unquote(strings.TrimSpace(v)); err == nil {
			return s
		}
	}
	return ""
}

// miseAdvice is how to install the latest release over gadfly's mise install.
type miseAdvice struct {
	// command installs it. It has no text where mise has nothing to install: no newer release, or one that
	// mise's minimum_release_age still holds back, which mise's guide says not to install another way.
	command string
	// config is the mise config that command edits, where it is a project's.
	config string
	// version is the release that command installs, as mise reports it: minimum_release_age can make it an
	// earlier one than the latest.
	version string
	// otherwise is the command for an install that no mise config names, where mise could not be asked.
	otherwise string
}

// which says what the command does beyond its name: the release that it installs and the config that it edits.
func (a miseAdvice) which() string {
	var does []string
	if a.version != "" {
		does = append(does, "installs "+a.version)
	}
	if a.config != "" {
		does = append(does, "edits "+a.config)
	}
	if len(does) == 0 {
		return ""
	}
	return ", which " + strings.Join(does, " and ")
}

// notice is the advice as the end of the notice that a release is out: what to run, in backticks.
func (a miseAdvice) notice() string {
	s := "run `" + a.command + "`" + a.which()
	if a.otherwise != "" {
		s += ", or `" + a.otherwise + "` where no mise config names gadfly"
	}
	return s
}

// fix is the advice as a refusal's fix.
func (a miseAdvice) fix() string {
	if a.command == "" {
		return "mise has no newer gadfly to install yet; its minimum_release_age may still hold the release back"
	}
	s := a.command + a.which()
	if a.otherwise != "" {
		s += ", or " + a.otherwise + " where no mise config names gadfly"
	}
	return s
}

// guess is the advice where mise cannot be asked: an upgrade that edits the config which names gadfly where
// it runs, or a first config entry where none names it.
func (mc miseCopy) guess() miseAdvice {
	return miseAdvice{command: "mise upgrade --bump " + mc.name, otherwise: "mise use -g " + mc.backend + "@latest"}
}

// lsEntry is one version that `mise ls --json` lists.
type lsEntry struct {
	InstallPath string `json:"install_path"`
	Source      struct {
		Path string `json:"path"`
	} `json:"source"`
}

// uncheckedLine is how mise says, on stderr, that it could not look a tool up. It still prints {} and exits 0,
// which would read as nothing to install.
const uncheckedLine = "Could not check "

// outdatedEntry is one tool that `mise outdated --json` lists. Bump is the release that `mise upgrade --bump`
// would install.
type outdatedEntry struct {
	Bump   string `json:"bump"`
	Source struct {
		Path string `json:"path"`
	} `json:"source"`
}

// askMise asks mise which of its configs asks for the binary at path, and what upgrading it there would
// install, as mise's guide for tools that update themselves says. It looks first as from the home folder,
// where only the global config counts, then as from the working folder, where a project's config counts
// too: a global gadfly run by its path inside a project that pins gadfly is the global config's. It returns
// false where mise cannot be asked, and the caller guesses.
func (e Env) askMise(ctx context.Context, mc miseCopy, path string) (miseAdvice, bool) {
	mise, err := e.Run.LookPath("mise")
	if err != nil {
		return miseAdvice{}, false
	}
	views := []struct {
		dir    string
		global bool
	}{{e.Settings.Home, true}, {"", false}}
	for _, v := range views {
		config, ok := e.miseConfig(ctx, mise, v.dir, mc.name, path)
		if !ok {
			return miseAdvice{}, false
		}
		if config == "" {
			continue
		}
		args := []string{"outdated", "--bump", "--json"}
		if v.global {
			args = append(args, "--global")
		}
		res, err := e.Run.Capture(ctx, proc.Cmd{Name: mise, Args: append(args, mc.name), Dir: v.dir, Limit: miseLimit, MaxOutput: 1 << 20})
		if err != nil || res.Status != 0 || strings.Contains(string(res.Stderr), uncheckedLine) {
			return miseAdvice{}, false
		}
		var outdated map[string]outdatedEntry
		if err := json.Unmarshal(res.Stdout, &outdated); err != nil {
			return miseAdvice{}, false
		}
		for _, o := range outdated {
			if o.Source.Path != config {
				continue
			}
			version := ""
			if toolName.MatchString(o.Bump) {
				version = o.Bump
			}
			if v.global {
				return miseAdvice{command: "mise upgrade --global --bump " + mc.name, version: version}, true
			}
			return miseAdvice{command: "mise upgrade --bump " + mc.name, config: config, version: version}, true
		}
		return miseAdvice{}, true
	}
	return miseAdvice{command: "mise use -g " + mc.backend + "@latest"}, true
}

// miseConfig returns the config that asks for the install which holds the binary at path, as mise sees it
// from dir, or no text where none does. It returns false where mise could not be asked.
func (e Env) miseConfig(ctx context.Context, mise, dir, name, path string) (string, bool) {
	res, err := e.Run.Capture(ctx, proc.Cmd{Name: mise, Args: []string{"ls", "--json", name}, Dir: dir, Limit: miseLimit, MaxOutput: 1 << 20})
	if err != nil || res.Status != 0 {
		return "", false
	}
	var entries []lsEntry
	if err := json.Unmarshal(res.Stdout, &entries); err != nil {
		return "", false
	}
	for _, entry := range entries {
		install := entry.InstallPath
		if resolved, err := filepath.EvalSymlinks(install); err == nil {
			install = resolved
		}
		if install != "" && strings.HasPrefix(path, install+string(filepath.Separator)) {
			return entry.Source.Path, true
		}
	}
	return "", true
}

// advice says what installs the latest release over the binary at path that tool installed: Homebrew's
// command, or mise's as mise itself answers, or as gadfly guesses where mise cannot be asked.
func (e Env) advice(ctx context.Context, tool string, mc miseCopy, path string) miseAdvice {
	if tool == "Homebrew" {
		return miseAdvice{command: "brew upgrade gadfly"}
	}
	if a, ok := e.askMise(ctx, mc, path); ok {
		return a
	}
	return mc.guess()
}
