package flavor

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/secondshift-labs/gadfly/internal/settings"
)

// Request is one resolve of the flavor in effect.
type Request struct {
	Settings settings.Env
	// Version is the version of the gadfly that runs, and PluginVersion the version of the plugin that it
	// was built with.
	Version       string
	PluginVersion string
	// Root is the plugin's folder at a review. It has no text ahead of a review, where the default flavor's
	// files are read from Core, the binary's own copy.
	Root string
	Core fs.FS
	// Now is the time of the resolve.
	Now time.Time
	// Refresh, when it is not nil, is asked about each extension that the chain names. A review's first
	// step sets it where the settings say that a review refreshes a flavor.
	Refresh Refresh
}

// Result is what a resolve found.
type Result struct {
	Chain Chain
	// Tree is the tree in effect, and nil for the default flavor alone, which needs none.
	Tree *Tree
	// Dir is the resolved folder, and CoreDir the folder that holds the review material: the plugin's own
	// core folder for the default flavor alone, and the core folder of Dir with a flavor on top. Dir has no
	// text for the default flavor alone.
	Dir     string
	CoreDir string
	// Coverage holds the lines that a review copies.
	Coverage []string
	// PluginVersion is the version of the plugin whose files were read: the one at Root, or the one that
	// the binary was built with.
	PluginVersion string
}

// MajorMismatch is a plugin whose major version is another than the binary's. The two are installed
// together, so this is an install that went half way.
type MajorMismatch struct {
	Plugin, Binary string
}

func (e *MajorMismatch) Error() string {
	return "the plugin is at " + e.Plugin + " and gadfly is at " + e.Binary + ", which are two major versions"
}

// pluginVersionAt reads the version of the plugin at a folder, from its package.json.
func pluginVersionAt(root string) (string, error) {
	file := filepath.Join(root, "package.json")
	b, err := os.ReadFile(file)
	if err != nil {
		return "", fault(file, "cannot be read, so the plugin's version is not known: "+err.Error())
	}
	var manifest struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(b, &manifest); err != nil || manifest.Version == "" {
		return "", fault(file, "gives the plugin no version")
	}
	return manifest.Version, nil
}

// Resolve finds the flavor in effect and, with a flavor on top of the default one, writes the resolved
// folder. With the default flavor alone it writes nothing, and the review material is the plugin's own.
//
// At a review, Root names the plugin's folder: the default flavor's files are read from it, and each flavor
// has to support the plugin's major version. Ahead of a review the files come from the binary's own copy,
// and each flavor has to support the version of the plugin that the binary was built with. Both give the
// same folder when the two copies hold the same files.
func Resolve(req Request) (*Result, error) {
	chosen, err := Chosen(req.Settings)
	if err != nil {
		return nil, err
	}
	out := &Result{PluginVersion: req.PluginVersion}
	source := req.Core
	if req.Root != "" {
		if out.PluginVersion, err = pluginVersionAt(req.Root); err != nil {
			return nil, err
		}
		if Major(out.PluginVersion) != Major(req.PluginVersion) {
			return nil, &MajorMismatch{Plugin: out.PluginVersion, Binary: req.PluginVersion}
		}
		source = os.DirFS(req.Root)
		out.CoreDir = filepath.Join(req.Root, "core")
	}
	if out.Chain, err = load(chosen, Major(out.PluginVersion), req.Settings, req.Refresh); err != nil {
		return nil, err
	}
	// A defaults file with a fault stops a review like any other fault of a flavor, also where the review
	// reads no setting that the file could give.
	if _, err = Defaults(out.Chain); err != nil {
		return nil, err
	}
	if len(out.Chain) == 0 {
		out.Coverage = Coverage(out.Chain, nil, req.Version, out.PluginVersion)
		return out, nil
	}
	if out.Tree, err = Build(source, out.Chain); err != nil {
		return nil, err
	}
	if out.Dir, err = out.Tree.Write(req.Settings.Home, req.Now); err != nil {
		// The folder's name came from the files at Root, so the command that writes it ahead of time has
		// to read those files too.
		var notWritten *NotWritten
		if errors.As(err, &notWritten) {
			notWritten.Root = req.Root
		}
		return nil, err
	}
	out.CoreDir = filepath.Join(out.Dir, "core")
	out.Coverage = Coverage(out.Chain, out.Tree.Records, req.Version, out.PluginVersion)
	keep := 7
	if s, err := settings.Load(req.Settings); err == nil {
		if days, err := s.Int("flavors.keepDays"); err == nil {
			keep = days
		}
	}
	Sweep(req.Settings.Home, out.Dir, time.Duration(keep)*24*time.Hour, req.Now)
	return out, nil
}
