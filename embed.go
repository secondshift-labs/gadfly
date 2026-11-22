package gadfly

import (
	"embed"
	"encoding/json"
)

// Core holds the review material of the default flavor: the checklists, the lenses, the recon steps and the
// flow steps under core/. The flavor code reads it for three things: to tell whether an override is behind,
// to show the present text in `gadfly flavor check`, and to write the resolved folder ahead of a review. A
// review never reads this copy. It reads the plugin's files, or a resolved folder whose name was worked out
// from them.
//
//go:embed core/checklists core/lenses core/recon core/references
var Core embed.FS

// manifest is package.json as it was when the binary was built.
//
//go:embed package.json
var manifest []byte

// PluginVersion returns the version of the plugin that the binary was built beside, which is the version of
// the copy in Core. It has no text when the file gives none.
func PluginVersion() string {
	var m struct {
		Version string `json:"version"`
	}
	_ = json.Unmarshal(manifest, &m)
	return m.Version
}
