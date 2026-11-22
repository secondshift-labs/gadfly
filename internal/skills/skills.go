// Package skills serves each skill's guide from the binary.
//
// A skill's file in a harness, its SKILL.md, is a stub: it tells the agent to run `gadfly skills get <name>`
// and to follow what that prints. So the guide that an agent reads is the guide of the binary that it runs.
package skills

import (
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strconv"
	"strings"

	gadfly "github.com/secondshift-labs/gadfly"
)

// Guide is one skill's guide.
type Guide struct {
	// Name is the skill's name, which is the name of its folder.
	Name string
	// Description is one line that says what the skill does, for a list.
	Description string
	// Body is the guide as Markdown, without its frontmatter. It ends with one newline.
	Body string
}

// StartPrefix and EndPrefix start the first and the last line of a printed guide. A harness cuts a long output
// short, and each one keeps a different part: Claude Code keeps the start, Pi keeps the end, and Codex keeps
// both ends. A reader that has met both lines, with no word from the harness between them, has the whole guide.
const (
	StartPrefix = "<!-- start of the guide"
	EndPrefix   = "<!-- end of the guide"
)

// MaxPrinted is the most bytes that a printed guide may have. Pi keeps the last 50 KB of a command's output, and
// Codex 0.171 delivered an output of exactly this size whole, made of the largest guide's own text. So a guide
// of this size arrives whole in both. A guide that outgrows it has to be split, or printed in parts.
const MaxPrinted = 45_000

// Unknown is the error for a name that no guide has. Names holds the names that exist.
type Unknown struct {
	Name  string
	Names []string
}

func (u *Unknown) Error() string { return "gadfly has no guide named '" + u.Name + "'" }

// All returns every guide that the binary carries, in the order of their names.
func All() ([]Guide, error) { return load(gadfly.Guides) }

// Get returns the guide of one skill. The error for a name that no guide has is an *Unknown.
func Get(name string) (Guide, error) {
	all, err := All()
	if err != nil {
		return Guide{}, err
	}
	names := make([]string, 0, len(all))
	for _, g := range all {
		if g.Name == name {
			return g, nil
		}
		names = append(names, g.Name)
	}
	return Guide{}, &Unknown{Name: name, Names: names}
}

// Print returns the guide as `gadfly skills get` writes it: a first line that names the guide and says how many
// lines the output has, an empty line, the body, an empty line, and a last line that names the guide and the
// version of the gadfly that printed it.
func (g Guide) Print(version string) string {
	// The two lines of its own, the two empty lines, and the body's.
	lines := strings.Count(g.Body, "\n") + 4
	return StartPrefix + " " + g.Name + ", " + strconv.Itoa(lines) + " lines -->\n\n" +
		g.Body + "\n" + EndPrefix + " " + g.Name + ", from gadfly " + version + " -->\n"
}

// load reads the guides of a file system that holds them at skills/<name>/guide.md.
func load(fsys fs.FS) ([]Guide, error) {
	files, err := fs.Glob(fsys, "skills/*/guide.md")
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	guides := make([]Guide, 0, len(files))
	for _, file := range files {
		text, err := fs.ReadFile(fsys, file)
		if err != nil {
			return nil, err
		}
		g, err := parse(path.Base(path.Dir(file)), string(text))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
		guides = append(guides, g)
	}
	return guides, nil
}

// parse reads one guide file: a frontmatter of exactly two keys, name and description, each on one line, and
// then the guide. The name must be the folder's, so that the name which a stub asks for is the name of the
// folder that holds the stub.
func parse(folder, text string) (Guide, error) {
	const fence = "---\n"
	rest, opened := strings.CutPrefix(text, fence)
	front, body, closed := strings.Cut(rest, "\n"+fence)
	if !opened || !closed {
		return Guide{}, fmt.Errorf("the file does not start with a frontmatter between two lines of ---")
	}
	fields := map[string]string{}
	for _, line := range strings.Split(front, "\n") {
		key, value, ok := strings.Cut(line, ": ")
		if !ok || (key != "name" && key != "description") {
			return Guide{}, fmt.Errorf("the frontmatter line %q is not `name: <text>` or `description: <text>`", line)
		}
		if _, twice := fields[key]; twice {
			return Guide{}, fmt.Errorf("the frontmatter has %s twice", key)
		}
		fields[key] = strings.TrimSpace(value)
	}
	if fields["name"] != folder {
		return Guide{}, fmt.Errorf("the name %q is not the folder's name, %q", fields["name"], folder)
	}
	if fields["description"] == "" {
		return Guide{}, fmt.Errorf("the frontmatter has no description")
	}
	body = strings.Trim(body, "\n")
	if body == "" {
		return Guide{}, fmt.Errorf("the guide is empty")
	}
	for _, line := range strings.Split(body, "\n") {
		for _, prefix := range []string{StartPrefix, EndPrefix} {
			if strings.HasPrefix(line, prefix) {
				return Guide{}, fmt.Errorf("a line of the guide starts with %q, which is how a printed guide starts or ends", prefix)
			}
		}
	}
	return Guide{Name: folder, Description: fields["description"], Body: body + "\n"}, nil
}
