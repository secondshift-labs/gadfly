package doctor

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The checks table and the Requirements table of docs/install.md are one list. This test fails when their ids
// differ, so a change to one is a change to both.

var requirementID = regexp.MustCompile("^\\|\\s*`([^`]+)`\\s*\\|")

// requirementIDs returns the code span in the first column of each row of the table under "## Requirements".
func requirementIDs(guide string) []string {
	var ids []string
	in := false
	for _, line := range strings.Split(guide, "\n") {
		if strings.HasPrefix(line, "## ") {
			in = strings.TrimSpace(line) == "## Requirements"
			continue
		}
		if !in {
			continue
		}
		if m := requirementID.FindStringSubmatch(line); m != nil {
			ids = append(ids, m[1])
		}
	}
	return ids
}

func TestTheGuideListsTheSameChecks(t *testing.T) {
	guide, err := os.ReadFile(filepath.Join("..", "..", "docs", "install.md"))
	if err != nil {
		t.Fatal(err)
	}
	documented := requirementIDs(string(guide))
	if len(documented) == 0 {
		t.Fatal("docs/install.md has no table under ## Requirements whose first column holds an id in a code span")
	}
	var checked []string
	for _, c := range Checks {
		checked = append(checked, c.ID)
	}
	for _, id := range checked {
		if !slices.Contains(documented, id) {
			t.Errorf("the check %s is not in the Requirements table of docs/install.md", id)
		}
	}
	for _, id := range documented {
		if !slices.Contains(checked, id) {
			t.Errorf("the Requirements table of docs/install.md has %s, which is not a check", id)
		}
	}
	if len(documented) != len(checked) {
		t.Errorf("the guide has %d rows and the table has %d checks; a row is there twice", len(documented), len(checked))
	}
}

func TestRequirementIDsReadsOnlyTheRequirementsTable(t *testing.T) {
	guide := strings.Join([]string{
		"# Install",
		"## Requirements",
		"| Check | What it needs |",
		"|---|---|",
		"| `git` | git |",
		"|  `gh-login`  | a login |",
		"| not an id | text |",
		"## Settings",
		"| `GADFLY_OVERLAY` | a variable |",
	}, "\n")
	if got := requirementIDs(guide); !slices.Equal(got, []string{"git", "gh-login"}) {
		t.Errorf("ids = %q", got)
	}
}
