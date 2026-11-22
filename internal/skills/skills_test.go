package skills

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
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
		// The summary is one line of a list: a sentence with no full stop, short enough to stay on one line
		// beside the longest name.
		if g.Summary == "" || len(g.Summary) > 90 || strings.HasSuffix(g.Summary, ".") {
			t.Errorf("%s: the summary %q is empty, longer than 90 characters, or ends with a full stop", g.Name, g.Summary)
		}
		if !strings.HasPrefix(g.Body, "#") && !strings.HasPrefix(g.Body, "<!-- cap:") {
			t.Errorf("%s: the body starts with neither its heading nor its cap: %q", g.Name, g.Body[:min(len(g.Body), 60)])
		}
		if !strings.HasSuffix(g.Body, "\n") || strings.HasSuffix(g.Body, "\n\n") || strings.Contains(g.Body, "\r") {
			t.Errorf("%s: the body does not end with one newline, or holds a carriage return", g.Name)
		}
	}
}

func TestAPrintedGuideStartsAndEndsWithALineOfItsOwn(t *testing.T) {
	g := Guide{Name: "alpha", Summary: "Do a thing", Body: "# Alpha\n\nDo it.\n"}
	want := "<!-- start of the guide alpha, 7 lines -->\n\n# Alpha\n\nDo it.\n\n<!-- end of the guide alpha, from gadfly 1.2.3 -->\n"
	if got := g.Print("1.2.3"); got != want {
		t.Errorf("printed %q, want %q", got, want)
	}
	guides, err := All()
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range guides {
		printed := g.Print("dev")
		lines := strings.Split(strings.TrimSuffix(printed, "\n"), "\n")
		// The first line says how many lines there are, so a reader can tell that it holds them all.
		if first := lines[0]; first != StartPrefix+" "+g.Name+", "+strconv.Itoa(len(lines))+" lines -->" {
			t.Errorf("%s: the first line is %q, and the output has %d lines", g.Name, first, len(lines))
		}
		if last := lines[len(lines)-1]; last != EndPrefix+" "+g.Name+", from gadfly dev -->" {
			t.Errorf("%s: the last line is %q", g.Name, last)
		}
		// Each of the two is in the output once, so neither can be met in the middle of a guide.
		if strings.Count(printed, StartPrefix) != 1 || strings.Count(printed, EndPrefix) != 1 {
			t.Errorf("%s: the words that start or end a guide are in it more than once", g.Name)
		}
	}
}

func TestNoPrintedGuideIsLargerThanWhatEveryHarnessDeliversWhole(t *testing.T) {
	guides, err := All()
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range guides {
		// The longest version that a build stamps is what git describe prints for a build from a clone.
		if size := len(g.Print("v999.999.999-9999-g0123456789ab-dirty")); size > MaxPrinted {
			t.Errorf("%s prints %d bytes, over the %d that Pi and Codex are known to deliver whole; split the guide, or print it in parts", g.Name, size, MaxPrinted)
		}
	}
}

func TestGetReturnsOneGuideAndNamesTheOthersForANameItDoesNotHave(t *testing.T) {
	g, err := Get("gadfly-pr-queue")
	if err != nil || g.Name != "gadfly-pr-queue" || !strings.Contains(g.Body, "gadfly queue") {
		t.Fatalf("Get(gadfly-pr-queue) = %q, %v", g.Name, err)
	}
	_, err = Get("gadfly-pr-queues")
	var unknown *Unknown
	if !errors.As(err, &unknown) || unknown.Name != "gadfly-pr-queues" || len(unknown.Names) < 7 {
		t.Fatalf("Get of a name that no guide has: %v", err)
	}
	if err.Error() != "gadfly has no guide named 'gadfly-pr-queues'" {
		t.Errorf("the error is %q", err)
	}
}

func TestAGuideFileThatIsNotWellFormedIsRefused(t *testing.T) {
	// A guide's frontmatter holds what a harness reads about the skill, and the summary for the list.
	good := "---\nname: alpha\nsummary: Do a thing\ndescription: >-\n  Do a thing when someone asks for it. Trigger on: \"do it\".\nargument-hint: \"[what to do]\"\nallowed-tools:\n  - Bash(alpha run)\n  - Bash(alpha check)\n---\n\n# Alpha\n\nDo it.\n"
	plain := "---\nname: alpha\nsummary: Do a thing\ndescription: Do a thing when asked\n---\n# Alpha\n"
	guides, err := load(fstest.MapFS{
		"skill-guides/beta.md":  {Data: []byte(strings.ReplaceAll(good, "alpha", "beta"))},
		"skill-guides/alpha.md": {Data: []byte(good)},
		// Only a file of the guides' folder is a guide: a folder under it, and a skill's own files, are not.
		"skill-guides/alpha/references/notes.md": {Data: []byte("not a guide")},
		"skills/alpha/SKILL.md":                  {Data: []byte("not a guide")},
	})
	if err != nil || len(guides) != 2 || guides[0].Name != "alpha" || guides[1].Name != "beta" {
		t.Fatalf("load = %v, %v", guides, err)
	}
	if guides[0].Summary != "Do a thing" || guides[0].Body != "# Alpha\n\nDo it.\n" {
		t.Errorf("the guide is %+v", guides[0])
	}
	if g, err := load(fstest.MapFS{"skill-guides/alpha.md": {Data: []byte(plain)}}); err != nil || len(g) != 1 || g[0].Body != "# Alpha\n" {
		t.Errorf("a guide with a description on one line: %v, %v", g, err)
	}
	for name, c := range map[string]struct{ text, want string }{
		"no frontmatter":             {"# Alpha\n", "does not start with a frontmatter"},
		"a frontmatter never shut":   {"---\nname: alpha\nsummary: Do a thing\ndescription: x\n# Alpha\n", "does not start with a frontmatter"},
		"another file's name":        {strings.Replace(good, "name: alpha", "name: gamma", 1), `the name "gamma" is not the file's name, "alpha"`},
		"no name":                    {"---\nsummary: Do a thing\ndescription: x\n---\n# Alpha\n", `the name "" is not the file's name`},
		"no summary":                 {"---\nname: alpha\ndescription: x\n---\n# Alpha\n", "has no summary"},
		"a summary of spaces":        {"---\nname: alpha\nsummary:   \ndescription: x\n---\n# Alpha\n", "has no summary"},
		"a summary on two lines":     {"---\nname: alpha\nsummary: >-\n  Do a thing\ndescription: x\n---\n# Alpha\n", "summary is more than one line"},
		"no description":             {"---\nname: alpha\nsummary: Do a thing\n---\n# Alpha\n", "has no description"},
		"a description with no text": {"---\nname: alpha\nsummary: Do a thing\ndescription:\n---\n# Alpha\n", "has no description"},
		"a key that is not known":    {strings.Replace(good, "summary:", "version: 1.0.0\nsummary:", 1), "the frontmatter key version is not one of"},
		"a key twice":                {strings.Replace(good, "summary:", "name: alpha\nsummary:", 1), "has name twice"},
		"a line under no key":        {"---\n  - Bash(ls)\nname: alpha\nsummary: Do a thing\ndescription: x\n---\n# Alpha\n", `the frontmatter line "  - Bash(ls)" starts no key`},
		"a line that is no key":      {strings.Replace(good, "summary:", "Summary line\nsummary:", 1), `the frontmatter line "Summary line" starts no key`},
		"no guide":                   {"---\nname: alpha\nsummary: Do a thing\ndescription: x\n---\n\n\n", "the guide is empty"},
		"a line that ends a guide":   {good + "\n" + EndPrefix + " alpha -->\n", "which is how a printed guide starts or ends"},
		"a line that starts a guide": {good + "\n" + StartPrefix + " alpha -->\n", "which is how a printed guide starts or ends"},
	} {
		_, err := load(fstest.MapFS{"skill-guides/alpha.md": {Data: []byte(c.text)}})
		if err == nil || !strings.Contains(err.Error(), c.want) || !strings.HasPrefix(err.Error(), "skill-guides/alpha.md: ") {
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
		for _, prefix := range []string{StartPrefix, EndPrefix} {
			if !strings.Contains(body, "`"+prefix+"`") {
				t.Errorf("%s: the stub does not name the line of a whole guide that starts with %q", name, prefix)
			}
		}
		if !strings.Contains(body, "If either line is missing, or the harness says that it left part of the output out, you do not have the whole guide. Read the rest before you act") {
			t.Errorf("%s: the stub does not tell the agent to read the rest of a guide that was cut short", name)
		}
		// Every skill needs the binary, so a stub has one answer for a machine where the command fails: stop.
		// It says how to install gadfly when there is none, and gives the command's error for any other failure.
		for _, rule := range []string{
			"- If `gadfly` is not on `PATH`, stop, and print the command that installs it: `gh release download --repo github.com/secondshift-labs/gadfly --pattern install.sh --output - | sh`.",
			"- If the command fails for any other reason, stop, and print its error.",
		} {
			if !strings.Contains(body, rule) {
				t.Errorf("%s: the stub does not hold the rule %q", name, rule)
			}
		}
		// A file that holds the guide can be another version than the binary's. No stub sends the agent to one,
		// and each one says not to work from one.
		if !strings.Contains(body, "You MUST NOT work from memory of an earlier run, or from a copy of the guide in a file.") {
			t.Errorf("%s: the stub does not tell the agent to work from what the program prints alone", name)
		}
		if strings.Contains(body, "guide.md") || strings.Contains(body, "skill-guides") {
			t.Errorf("%s: the stub names a file that holds the guide", name)
		}
		// What the harness fills in is filled in only in the stub. The guide is printed by a program, which
		// cannot know these values, so each one that the guide names is bound in the stub.
		for what, c := range map[string]struct {
			named bool
			text  string
		}{
			"the arguments": {strings.Contains(guide.Body, "$ARGUMENTS"), "In Claude Code they are between these brackets, and can be empty: [$ARGUMENTS]. Elsewhere they are the text that followed this skill's name."},
			"the root":      {strings.Contains(guide.Body, "<root>"), "In Claude Code it is `${CLAUDE_PLUGIN_ROOT}`. Elsewhere, run `realpath \"<folder of this SKILL.md>/../..\"`"},
			"a relative path in the skill's folder": {relative.MatchString(guide.Body),
				"It is the folder of this SKILL.md, which in Claude Code is `${CLAUDE_SKILL_DIR}`. A path in the guide that starts with `references/` or `scripts/` is in it."},
		} {
			if c.named != strings.Contains(body, c.text) {
				t.Errorf("%s: the guide names %s: %v, and the stub binds it: %v", name, what, c.named, !c.named)
			}
		}
		// A guide names the root as `<root>` and a file of its skill by a path under the skill's folder. The two
		// variables that Claude Code fills into a SKILL.md mean nothing in a guide.
		for _, variable := range []string{"${CLAUDE_PLUGIN_ROOT}", "${CLAUDE_SKILL_DIR}"} {
			if strings.Contains(guide.Body, variable) {
				t.Errorf("%s: the guide names %s, which nothing fills in for a guide", name, variable)
			}
		}
		// The stub holds no step of the skill: it is short, and the skill's words are in the guide.
		if words := len(strings.Fields(body)); words > 360 {
			t.Errorf("%s: the stub is %d words, and a stub holds no more than how to load the guide", name, words)
		}
		if strings.Contains(body, "## Step") {
			t.Errorf("%s: the stub holds a step of the skill", name)
		}
	}
}

// A harness fills its values into a SKILL.md and into nothing else. In a guide's prose such a name is a word that
// the stub binds. In a command it would be a shell variable that no shell has, and the command would run with
// nothing in its place.
func TestNoCommandInAGuideHoldsAValueThatOnlyAHarnessFillsIn(t *testing.T) {
	guides, err := All()
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range guides {
		fenced := false
		for n, line := range strings.Split(g.Body, "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "```") {
				fenced = !fenced
				continue
			}
			if !fenced {
				continue
			}
			for _, name := range []string{"$ARGUMENTS", "${CLAUDE_SKILL_DIR}", "${CLAUDE_PLUGIN_ROOT}"} {
				if strings.Contains(line, name) {
					t.Errorf("%s: line %d of the guide's text holds %s in a command: %s", g.Name, n+1, name, strings.TrimSpace(line))
				}
			}
		}
		if fenced {
			t.Errorf("%s: a fenced block of the guide never closes", g.Name)
		}
	}
}
