// Package skills serves each skill's guide from the binary.
//
// A skill's file in a harness, its SKILL.md, is a stub: it tells the agent to run `gadfly skills get <name>`
// and to follow what that prints. So the guide that an agent reads is the guide of the binary that it runs.
package skills

import (
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	gadfly "github.com/secondshift-labs/gadfly"
)

// Guide is one skill's guide.
type Guide struct {
	// Name is the skill's name, which is the name of the guide's file and of the skill's folder.
	Name string
	// Summary is one line that says what the skill does, for a list.
	Summary string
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

// load reads the guides of a file system that holds them at skill-guides/<name>.md.
func load(fsys fs.FS) ([]Guide, error) {
	files, err := fs.Glob(fsys, "skill-guides/*.md")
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
		g, err := parse(strings.TrimSuffix(path.Base(file), ".md"), string(text))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
		guides = append(guides, g)
	}
	return guides, nil
}

// frontKeys are the keys of a guide's frontmatter. All but the summary are what a harness reads about the skill:
// scripts/skill_stubs.py copies them into the skill's SKILL.md. The summary is for `gadfly skills list` alone.
var frontKeys = []string{"name", "summary", "description", "argument-hint", "allowed-tools"}

var frontKey = regexp.MustCompile(`^([a-z][a-z-]*):(.*)$`)

// parse reads one guide file: a frontmatter, and then the guide. This package uses the name and the summary. It
// holds the rest of the frontmatter to its form, so that this reader and the script that writes the stubs refuse
// the same files. The name must be the file's, so that the name which a stub asks for is the name of the guide.
func parse(name, text string) (Guide, error) {
	const fence = "---\n"
	rest, opened := strings.CutPrefix(text, fence)
	front, body, closed := strings.Cut(rest, "\n"+fence)
	if !opened || !closed {
		return Guide{}, fmt.Errorf("the file does not start with a frontmatter between two lines of ---")
	}
	// Each key's value, and the lines under it that go on with it: a folded text, or the items of a list.
	fields := map[string][]string{}
	key := ""
	for _, line := range strings.Split(front, "\n") {
		if top := frontKey.FindStringSubmatch(line); top != nil {
			key = top[1]
			if !slices.Contains(frontKeys, key) {
				return Guide{}, fmt.Errorf("the frontmatter key %s is not one of %s", key, strings.Join(frontKeys, ", "))
			}
			if _, twice := fields[key]; twice {
				return Guide{}, fmt.Errorf("the frontmatter has %s twice", key)
			}
			fields[key] = []string{strings.TrimSpace(top[2])}
			continue
		}
		if key == "" || !strings.HasPrefix(line, " ") {
			return Guide{}, fmt.Errorf("the frontmatter line %q starts no key and continues none", line)
		}
		fields[key] = append(fields[key], line)
	}
	// The name and the summary are one line each. The description is a line, or a folded text under its key.
	for _, one := range []string{"name", "summary"} {
		if len(fields[one]) > 1 {
			return Guide{}, fmt.Errorf("the frontmatter's %s is more than one line", one)
		}
	}
	if len(fields["name"]) == 0 || fields["name"][0] != name {
		got := ""
		if len(fields["name"]) == 1 {
			got = fields["name"][0]
		}
		return Guide{}, fmt.Errorf("the name %q is not the file's name, %q", got, name)
	}
	if len(fields["summary"]) == 0 || fields["summary"][0] == "" {
		return Guide{}, fmt.Errorf("the frontmatter has no summary")
	}
	if d := fields["description"]; len(d) == 0 || (len(d) == 1 && d[0] == "") {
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
	return Guide{Name: name, Summary: fields["summary"][0], Body: body + "\n"}, nil
}
