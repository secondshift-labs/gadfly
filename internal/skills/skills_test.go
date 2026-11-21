package skills

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"testing/fstest"
)

// stubs reads each skill's SKILL.md from the repository, by the name of its folder.
func stubs(t *testing.T) map[string]string {
	t.Helper()
	files, err := filepath.Glob("../../skills/*/SKILL.md")
	if err != nil || len(files) == 0 {
		t.Fatalf("no skill found from %s: %v", "../../skills", err)
	}
	found := map[string]string{}
	for _, file := range files {
		text, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		found[filepath.Base(filepath.Dir(file))] = string(text)
	}
	return found
}

func TestTheBinaryCarriesAGuideForEverySkill(t *testing.T) {
	guides, err := All()
	if err != nil {
		t.Fatal(err)
	}
	var names, folders []string
	for _, g := range guides {
		names = append(names, g.Name)
	}
	for folder := range stubs(t) {
		folders = append(folders, folder)
	}
	sort.Strings(folders)
	if strings.Join(names, " ") != strings.Join(folders, " ") {
		t.Errorf("the guides are %q, and the skills are %q", names, folders)
	}
	for _, g := range guides {
		// Pi and Codex keep every skill in one list, so the prefix is what marks a skill as gadfly's.
		if !strings.HasPrefix(g.Name, "gadfly-") {
			t.Errorf("%s: a skill's name starts with gadfly-", g.Name)
		}
		// The description is one line of a list: a sentence with no full stop, short enough to stay on one line
		// beside the longest name.
		if g.Description == "" || len(g.Description) > 90 || strings.HasSuffix(g.Description, ".") {
			t.Errorf("%s: the description %q is empty, longer than 90 characters, or ends with a full stop", g.Name, g.Description)
		}
		if !strings.HasPrefix(g.Body, "#") && !strings.HasPrefix(g.Body, "<!-- cap:") {
			t.Errorf("%s: the body starts with neither its heading nor its cap: %q", g.Name, g.Body[:min(len(g.Body), 60)])
		}
		if !strings.HasSuffix(g.Body, "\n") || strings.HasSuffix(g.Body, "\n\n") || strings.Contains(g.Body, "\r") {
			t.Errorf("%s: the body does not end with one newline, or holds a carriage return", g.Name)
		}
	}
}

func TestAPrintedGuideEndsWithTheLineThatNamesItAndItsGadfly(t *testing.T) {
	g := Guide{Name: "alpha", Description: "Do a thing", Body: "# Alpha\n\nDo it.\n"}
	if got, want := g.Print("1.2.3"), "# Alpha\n\nDo it.\n\n<!-- end of the guide alpha, from gadfly 1.2.3 -->\n"; got != want {
		t.Errorf("printed %q, want %q", got, want)
	}
	// The last line of every guide starts with the words that a stub tells its reader to look for.
	guides, err := All()
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range guides {
		lines := strings.Split(strings.TrimSuffix(g.Print("dev"), "\n"), "\n")
		if last := lines[len(lines)-1]; !strings.HasPrefix(last, EndPrefix+" "+g.Name+",") {
			t.Errorf("%s: the last line is %q", g.Name, last)
		}
		if strings.Count(g.Print("dev"), EndPrefix) != 1 {
			t.Errorf("%s: the words that end a guide are in it more than once", g.Name)
		}
	}
}

func TestGetReturnsOneGuideAndNamesTheOthersForANameItDoesNotHave(t *testing.T) {
	g, err := Get("gadfly-pr-queue")
	if err != nil || g.Name != "gadfly-pr-queue" || !strings.Contains(g.Body, "gadfly queue") {
		t.Fatalf("Get(gadfly-pr-queue) = %q, %v", g.Name, err)
	}
	_, err = Get("pr-queues")
	var unknown *Unknown
	if !errors.As(err, &unknown) || unknown.Name != "pr-queues" || len(unknown.Names) < 7 {
		t.Fatalf("Get of a name that no guide has: %v", err)
	}
	if err.Error() != "gadfly has no guide named 'pr-queues'" {
		t.Errorf("the error is %q", err)
	}
}

func TestAGuideFileThatIsNotWellFormedIsRefused(t *testing.T) {
	good := "---\nname: alpha\ndescription: Do a thing\n---\n\n# Alpha\n\nDo it.\n"
	guides, err := load(fstest.MapFS{
		"skills/beta/guide.md":  {Data: []byte(strings.ReplaceAll(good, "alpha", "beta"))},
		"skills/alpha/guide.md": {Data: []byte(good)},
		// Only a guide is read: a skill's other files are not.
		"skills/alpha/SKILL.md":            {Data: []byte("not a guide")},
		"skills/alpha/references/notes.md": {Data: []byte("not a guide")},
	})
	if err != nil || len(guides) != 2 || guides[0].Name != "alpha" || guides[1].Name != "beta" {
		t.Fatalf("load = %v, %v", guides, err)
	}
	if guides[0].Description != "Do a thing" || guides[0].Body != "# Alpha\n\nDo it.\n" {
		t.Errorf("the guide is %+v", guides[0])
	}
	for name, c := range map[string]struct{ text, want string }{
		"no frontmatter":            {"# Alpha\n", "does not start with a frontmatter"},
		"a frontmatter never shut":  {"---\nname: alpha\ndescription: Do a thing\n# Alpha\n", "does not start with a frontmatter"},
		"another folder's name":     {strings.Replace(good, "name: alpha", "name: gamma", 1), `the name "gamma" is not the folder's name, "alpha"`},
		"no name":                   {"---\ndescription: Do a thing\n---\n# Alpha\n", `the name "" is not the folder's name`},
		"no description":            {"---\nname: alpha\n---\n# Alpha\n", "has no description"},
		"a description of spaces":   {"---\nname: alpha\ndescription:   \n---\n# Alpha\n", "has no description"},
		"a key that is not known":   {"---\nname: alpha\ndescription: Do a thing\nversion: 1.0.0\n---\n# Alpha\n", `the frontmatter line "version: 1.0.0"`},
		"a folded description":      {"---\nname: alpha\ndescription: >-\n  Do a thing\n---\n# Alpha\n", `the frontmatter line "  Do a thing"`},
		"a key twice":               {"---\nname: alpha\nname: alpha\ndescription: Do a thing\n---\n# Alpha\n", "has name twice"},
		"no guide":                  {"---\nname: alpha\ndescription: Do a thing\n---\n\n\n", "the guide is empty"},
		"a line that ends a guide":  {good + "\n" + EndPrefix + " alpha -->\n", "which is how the printed guide ends"},
		"a list item in the header": {"---\nname: alpha\ndescription: Do a thing\nallowed-tools:\n  - Bash(ls)\n---\n# Alpha\n", `the frontmatter line "allowed-tools:"`},
	} {
		_, err := load(fstest.MapFS{"skills/alpha/guide.md": {Data: []byte(c.text)}})
		if err == nil || !strings.Contains(err.Error(), c.want) || !strings.HasPrefix(err.Error(), "skills/alpha/guide.md: ") {
			t.Errorf("%s: the error is %v, want one that holds %q and names the file", name, err, c.want)
		}
	}
}

// A stub holds what only a file in a harness can give, and nothing of the skill's steps. These are the rules
// that tie each stub to its guide.
func TestEachStubSendsItsReaderToItsGuideAndBindsWhatTheGuideNames(t *testing.T) {
	relative := regexp.MustCompile("\\]\\((references|scripts)/|`(references|scripts)/")
	for name, stub := range stubs(t) {
		guide, err := Get(name)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		front, body, found := strings.Cut(strings.TrimPrefix(stub, "---\n"), "\n---\n")
		if !found || !strings.Contains(front, "name: "+name+"\n") {
			t.Errorf("%s: the stub has no frontmatter with its folder's name", name)
			continue
		}
		command := "gadfly skills get " + name
		// The command is in the stub once as a line to run, and the harness is told to allow it.
		if !strings.Contains(body, "```sh\n"+command+"\n```") {
			t.Errorf("%s: the stub does not give `%s` as a command to run", name, command)
		}
		if !strings.Contains(front+"\n", "allowed-tools:\n  - Bash("+command+")\n") {
			t.Errorf("%s: the first line of allowed-tools does not grant `%s`", name, command)
		}
		if !strings.Contains(body, "`"+EndPrefix+"`") {
			t.Errorf("%s: the stub does not name the line that ends a guide, %q", name, EndPrefix)
		}
		// A machine with no gadfly gets one of two answers, and the stub says which.
		alone := strings.Contains(body, "read `guide.md` beside this SKILL.md instead")
		stops := strings.Contains(body, "stop, and print the command that installs it")
		if alone == stops {
			t.Errorf("%s: the stub must say one thing for a machine with no gadfly: read the copy beside it, or stop", name)
		}
		if strings.Contains(guide.Body, "gadfly queue") && !stops {
			t.Errorf("%s: its guide calls gadfly, so the stub must stop on a machine that has none", name)
		}
		// What the harness fills in is filled in only in the stub. The guide is printed by a program, which
		// cannot know these values, so each one that the guide names is bound in the stub.
		variable := strings.Contains(guide.Body, "${CLAUDE_SKILL_DIR}")
		paths := relative.MatchString(guide.Body)
		for what, c := range map[string]struct {
			named bool
			text  string
		}{
			"the arguments":                         {strings.Contains(guide.Body, "$ARGUMENTS"), "between these brackets, and can be empty: [$ARGUMENTS]"},
			"the root":                              {strings.Contains(guide.Body, "<root>"), "In Claude Code it is `${CLAUDE_PLUGIN_ROOT}`. Elsewhere, run `realpath \"<folder of this SKILL.md>/../..\"`"},
			"the skill's folder":                    {variable || paths, "It is the folder of this SKILL.md, which in Claude Code is `${CLAUDE_SKILL_DIR}`."},
			"the skill's folder as a variable":      {variable, "The guide also writes it as `CLAUDE_SKILL_DIR` in braces after a dollar sign."},
			"a relative path in the skill's folder": {paths, "A path in the guide that starts with `references/` or `scripts/` is in it."},
		} {
			if c.named != strings.Contains(body, c.text) {
				t.Errorf("%s: the guide names %s: %v, and the stub binds it: %v", name, what, c.named, !c.named)
			}
		}
		if strings.Contains(guide.Body, "${CLAUDE_PLUGIN_ROOT}") {
			t.Errorf("%s: the guide names the plugin root as a variable, which nothing fills in for a guide", name)
		}
		// The stub holds no step of the skill: it is short, and the skill's words are in the guide.
		if words := len(strings.Fields(body)); words > 280 {
			t.Errorf("%s: the stub is %d words, and a stub holds no more than how to load the guide", name, words)
		}
		if strings.Contains(body, "## Step") {
			t.Errorf("%s: the stub holds a step of the skill", name)
		}
	}
}
