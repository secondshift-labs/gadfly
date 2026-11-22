package cli

import (
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/secondshift-labs/gadfly/internal/skills"
	"github.com/secondshift-labs/gadfly/internal/testutil/standin"
)

func TestSkillsListPrintsEachGuidesNameAndWhatItsSkillDoes(t *testing.T) {
	out, errOut, status := gadfly(t, Deps{}, "skills", "list")
	if errOut != "" || status != 0 {
		t.Fatalf("status %d, stderr %q", status, errOut)
	}
	guides, err := skills.All()
	if err != nil {
		t.Fatal(err)
	}
	// One line for each guide, in the order of the names, with the descriptions in one column. The list is
	// worked out from the guides, so that a new skill needs no change here.
	width := 0
	for _, g := range guides {
		width = max(width, len(g.Name))
	}
	var want strings.Builder
	for _, g := range guides {
		want.WriteString(g.Name + strings.Repeat(" ", width-len(g.Name)+2) + g.Description + "\n")
	}
	if out != want.String() || len(guides) < 7 {
		t.Errorf("output:\n%s\nwant:\n%s", out, want.String())
	}
	for _, line := range []string{
		"gadfly-pr-queue        Show the pull requests that wait on your review, and your own that need you\n",
		"gadfly-review-local    Review the changes in the working tree or on the branch\n",
	} {
		if width == len("gadfly-pr-description") && !strings.Contains(out, line) {
			t.Errorf("the list does not hold the line %q:\n%s", line, out)
		}
	}
}

func TestSkillsGetPrintsTheGuideOfTheRepositoryBetweenItsTwoLines(t *testing.T) {
	for _, name := range []string{"gadfly-pr-queue", "gadfly-review-pr"} {
		file, err := os.ReadFile("../../skills/" + name + "/guide.md")
		if err != nil {
			t.Fatal(err)
		}
		// What is printed is the file after its frontmatter, between a line that starts the guide and says how
		// many lines the output has, and a line that ends it and names this gadfly.
		_, guide, _ := strings.Cut(strings.TrimPrefix(string(file), "---\n"), "\n---\n")
		body := strings.Trim(guide, "\n") + "\n"
		want := "<!-- start of the guide " + name + ", " + strconv.Itoa(strings.Count(body, "\n")+4) + " lines -->\n\n" +
			body + "\n<!-- end of the guide " + name + ", from gadfly 3.4.0 -->\n"
		out, errOut, status := gadfly(t, Deps{Version: "3.4.0"}, "skills", "get", name)
		if out != want || errOut != "" || status != 0 {
			t.Errorf("%s: status %d, stderr %q, and the output is %d bytes where the guide is %d", name, status, errOut, len(out), len(want))
		}
		if strings.Contains(out, "\nname: "+name+"\n") || strings.HasPrefix(out, "---") {
			t.Errorf("%s: the output holds the file's frontmatter", name)
		}
		if lines := strings.Count(out, "\n"); !strings.HasPrefix(out, "<!-- start of the guide "+name+", "+strconv.Itoa(lines)+" lines -->\n") {
			t.Errorf("%s: the first line does not give the output's %d lines: %q", name, lines, out[:min(len(out), 80)])
		}
	}
}

func TestSkillsReadsTheBinaryAlone(t *testing.T) {
	// Every program is a stand-in that records its calls, and the settings file cannot be read. A guide is in
	// the binary, so neither matters: an agent can load its guide on a machine where everything else is broken.
	d := standin.Only(t)
	for _, program := range []string{"gh", "orca", "loupe"} {
		d.Add(program, standin.Answer{})
	}
	broken := settingsMachine(t, `{"batch": {`, nil)
	broken.Version = "3.4.0"
	for _, args := range [][]string{{"skills", "list"}, {"skills", "get", "gadfly-pr-feedback"}, {"skills"}} {
		out, errOut, status := gadfly(t, broken, args...)
		if out == "" || errOut != "" || status != 0 {
			t.Errorf("gadfly %q: status %d, stderr %q, %d bytes", args, status, errOut, len(out))
		}
	}

	// A release at a terminal is when a command ends with the notice of a newer release, which reads the
	// settings, asks gh and writes a file. These commands end with no notice.
	release := settingsMachine(t, "", nil)
	release.Version, release.PluginVersion = "3.4.0", "3.4.0"
	release.StderrIsTerminal = func() bool { return true }
	written := func() []string {
		var files []string
		_ = filepath.WalkDir(release.Home, func(path string, entry fs.DirEntry, err error) error {
			if err == nil && !entry.IsDir() {
				files = append(files, path)
			}
			return nil
		})
		return files
	}
	for _, args := range [][]string{{"skills", "list"}, {"skills", "get", "gadfly-pr-feedback"}, {"skills"}} {
		if out, errOut, status := gadfly(t, release, args...); out == "" || errOut != "" || status != 0 {
			t.Errorf("gadfly %q: status %d, stderr %q, %d bytes", args, status, errOut, len(out))
		}
	}
	for _, program := range []string{"gh", "orca", "loupe"} {
		if calls := d.Calls(program); len(calls) != 0 {
			t.Errorf("%s was called: %q", program, calls)
		}
	}
	if files := written(); len(files) != 0 {
		t.Errorf("a skills command wrote %q", files)
	}
	// The same machine does give another command its notice, so the checks above can fail.
	if _, _, status := gadfly(t, release, "settings"); status != 0 {
		t.Fatalf("gadfly settings: status %d", status)
	}
	if len(d.Calls("gh")) == 0 && len(written()) == 0 {
		t.Error("gadfly settings asked gh for nothing and wrote nothing, so this test cannot tell a notice from none")
	}
}

func TestSkillsRefusesWrongWords(t *testing.T) {
	for want, args := range map[string][]string{
		"error: gadfly has no guide named 'gadfly-pr-queues'\nfix: gadfly skills list prints the names\n":      {"skills", "get", "gadfly-pr-queues"},
		"error: gadfly has no guide named ''\nfix: gadfly skills list prints the names\n":                      {"skills", "get", ""},
		"error: gadfly has no guide named 'GADFLY-PR-QUEUE'\nfix: gadfly skills list prints the names\n":       {"skills", "get", "GADFLY-PR-QUEUE"},
		"error: gadfly has no guide named '../gadfly-pr-queue'\nfix: gadfly skills list prints the names\n":    {"skills", "get", "../gadfly-pr-queue"},
		"error: skills get takes the name of one skill, and got 0\nfix: gadfly skills list prints the names\n": {"skills", "get"},
		"error: skills get takes the name of one skill, and got 2\nfix: gadfly skills list prints the names\n": {"skills", "get", "gadfly-pr-queue", "gadfly-pr-feedback"},
		"error: unknown command \"show\" for \"gadfly skills\"\n":                                              {"skills", "show"},
		"error: unknown command \"gadfly-pr-queue\" for \"gadfly skills list\"\n":                              {"skills", "list", "gadfly-pr-queue"},
		"error: unknown flag: --json\n": {"skills", "list", "--json"},
		"error: unknown flag: --full\n": {"skills", "get", "gadfly-pr-queue", "--full"},
	} {
		out, errOut, status := gadfly(t, Deps{}, args...)
		if out != "" || errOut != want || status != 2 {
			t.Errorf("gadfly %q: out %q, stderr %q, status %d; want %q and 2", args, out, errOut, status, want)
		}
	}
}

func TestSkillsAloneShowsTheCommandsThatItHolds(t *testing.T) {
	out, errOut, status := gadfly(t, Deps{}, "skills")
	help, _, _ := gadfly(t, Deps{}, "skills", "--help")
	if status != 0 || errOut != "" || out != help {
		t.Fatalf("status %d, stderr %q, and the output is not the help:\n%s", status, errOut, out)
	}
	// It holds commands and does nothing itself, so its usage is the one form, and the first command's help
	// lists the two commands and no line for it alone.
	if !strings.Contains(out, "Usage: gadfly skills <command> [options]\n\n") || strings.Contains(out, "Usage: gadfly skills\n") {
		t.Errorf("the usage is not the one form:\n%s", out)
	}
	root, _, _ := gadfly(t, Deps{}, "--help")
	if !strings.Contains(root, "\nSkills:\n  skills list  ") || strings.Contains(root, "\n  skills  ") || strings.Contains(root, "\n  skills       ") {
		t.Errorf("the first command's help lists skills alone:\n%s", root)
	}
}
