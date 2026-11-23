package flavor

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/secondshift-labs/gadfly/internal/extension"
	"github.com/secondshift-labs/gadfly/internal/settings"
)

// Keep records that an override was compared with the file that it replaces now, and stays as it is. It
// rewrites the override's record: `replaces` to the file's path, `replaces-sha256` to the hash of the file
// that it replaces now, and `replaces-version` to the version of that file, which is pluginVersion for a
// file of the default flavor and no text for a file of another flavor, which carries no version. Nothing
// else in the file changes. It also writes the record of a new override, which has none yet.
//
// file is the override's own file, in the flavor's source. The flavor is the folder above its overrides
// folder, whatever flavor the settings name, so that a maintainer can run this in a flavor that is not in
// use on the machine. core holds the default flavor's files of this version.
func Keep(file, pluginVersion string, env settings.Env, core fs.FS) (Record, error) {
	abs, err := filepath.Abs(file)
	if err != nil {
		return Record{}, fault(file, err.Error())
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		abs = real
	}
	// The flavor's folder is the one that holds the overrides folder which the file is under.
	dir := filepath.Dir(abs)
	for filepath.Base(dir) != overridesDir {
		parent := filepath.Dir(dir)
		if parent == dir {
			return Record{}, fault(file, "is not under a flavor's "+overridesDir+" folder, so it is no override")
		}
		dir = parent
	}
	flavorDir := filepath.Dir(dir)
	// A flavor that an extension supplies is a copy that the extension brings up to date. A record that
	// was written there would be gone at the next sync, so the override is kept in the extension's source.
	// A registry that cannot be read names no extension, and stops nothing here: no flavor of an extension
	// is in use then, and a flavor that names one is a fault of the chain below.
	entries, _ := extension.List(env)
	for _, e := range entries {
		if rec, _, err := extension.ReadRecord(env, e.Name); err == nil && rec.Folder != "" && sameFolder(rec.Folder, flavorDir) {
			return Record{}, fault(file, "is in the flavor that the extension "+e.Name+" supplies, which that extension writes: keep the override in the extension's own source")
		}
	}
	chain, err := Load(flavorDir, Major(pluginVersion), env)
	if err != nil {
		return Record{}, err
	}
	// The build refuses an override whose frontmatter the reader cannot read, such as one with Windows line
	// endings. It would pass for a file with no frontmatter here, and get a second block in front of its own.
	tree, err := build(core, chain, true)
	if err != nil {
		return Record{}, err
	}
	for _, r := range tree.Records {
		recorded := r.File
		if real, err := filepath.EvalSymlinks(recorded); err == nil {
			recorded = real
		}
		if recorded != abs {
			continue
		}
		version := `""`
		if r.Below == DefaultName {
			version = pluginVersion
		}
		text, err := os.ReadFile(abs)
		if err != nil {
			return Record{}, fault(file, "cannot be read: "+err.Error())
		}
		out, ok := setFrontmatter(string(text), map[string]string{"replaces": r.Path, "replaces-sha256": r.NowSum, "replaces-version": version})
		if !ok {
			// A file with no frontmatter gets one, which holds the record alone.
			out = "---\nreplaces: " + r.Path + "\nreplaces-sha256: " + r.NowSum + "\nreplaces-version: " + version + "\n---\n" + string(text)
		}
		if err := os.WriteFile(abs, []byte(out), 0o644); err != nil {
			return Record{}, fault(file, "cannot be written: "+err.Error())
		}
		r.ReplacesSum, r.ReplacesVersion, r.Behind = r.NowSum, strings.Trim(version, `"`), false
		return r, nil
	}
	return Record{}, fault(file, "is not an override of the flavor at "+flavorDir)
}

// sameFolder reports whether two paths name one folder, through any links.
func sameFolder(a, b string) bool {
	if real, err := filepath.EvalSymlinks(a); err == nil {
		a = real
	}
	if real, err := filepath.EvalSymlinks(b); err == nil {
		b = real
	}
	return filepath.Clean(a) == filepath.Clean(b)
}
