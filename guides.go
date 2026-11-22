// Package gadfly holds the files of this repository that the gadfly binary carries inside it.
//
// Go embeds a file only from the folder of a Go file or from below it, so the one Go file that embeds the
// skills' guides is here, at the root. The code that reads them is in internal/skills.
package gadfly

import "embed"

// Guides holds each skill's guide, at skill-guides/<name>.md. `gadfly skills get` prints one, so that an agent
// reads the guide of the binary that it runs.
//
//go:embed skill-guides/*.md
var Guides embed.FS
