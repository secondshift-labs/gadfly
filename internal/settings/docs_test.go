package settings

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The keys table and the table under "### The keys" in docs/install.md are one list. This test fails when
// their keys differ, or when the guide gives a variable that the table does not.

var guideRow = regexp.MustCompile("^\\|\\s*`([A-Za-z.]+)`\\s*\\|[^|]*\\|([^|]*)\\|")

func TestTheGuideListsTheSameKeys(t *testing.T) {
	guide, err := os.ReadFile(filepath.Join("..", "..", "docs", "install.md"))
	if err != nil {
		t.Fatal(err)
	}
	_, table, found := strings.Cut(string(guide), "\n### The keys\n")
	if !found {
		t.Fatal("docs/install.md has no section \"### The keys\"")
	}
	var documented []string
	for _, line := range strings.Split(table, "\n") {
		m := guideRow.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		documented = append(documented, m[1])
		key, ok := Find(m[1])
		if !ok {
			t.Errorf("the guide has %s, which is not a setting", m[1])
			continue
		}
		for _, v := range key.Vars {
			if !strings.Contains(m[2], "`"+v.Name+"`") {
				t.Errorf("the guide's row for %s does not name the variable %s", key.Path, v.Name)
			}
		}
		if len(key.Vars) == 0 && strings.TrimSpace(m[2]) != "none" {
			t.Errorf("the guide's row for %s names a variable, and the key has none", key.Path)
		}
	}
	var keys []string
	for _, k := range Keys {
		keys = append(keys, k.Path)
	}
	if !slices.Equal(documented, keys) {
		t.Errorf("the guide's keys differ from the table's, or are in another order:\nguide: %q\ntable: %q", documented, keys)
	}
}
