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
// their keys differ or are in another order, when a row names other variables than the key has or names them in
// another order, which is the order that they are tried in, and when a row gives another default.

var (
	codeSpan = regexp.MustCompile("`([^`]+)`")
	varName  = regexp.MustCompile("^[A-Z][A-Z0-9_]+$")
)

// guideRows returns the cells of each row of the keys table whose first cell holds a key in a code span.
func guideRows(t *testing.T) [][]string {
	t.Helper()
	guide, err := os.ReadFile(filepath.Join("..", "..", "docs", "install.md"))
	if err != nil {
		t.Fatal(err)
	}
	_, table, found := strings.Cut(string(guide), "\n### The keys\n")
	if !found {
		t.Fatal("docs/install.md has no section \"### The keys\"")
	}
	var rows [][]string
	for _, line := range strings.Split(table, "\n") {
		cells := strings.Split(line, "|")
		// A row is an empty cell, four cells of text and an empty cell.
		if len(cells) != 6 || !strings.HasPrefix(strings.TrimSpace(cells[1]), "`") {
			continue
		}
		for i := range cells {
			cells[i] = strings.TrimSpace(cells[i])
		}
		rows = append(rows, cells[1:5])
	}
	return rows
}

// spans returns the text of each code span of a cell.
func spans(cell string) []string {
	var out []string
	for _, m := range codeSpan.FindAllStringSubmatch(cell, -1) {
		out = append(out, m[1])
	}
	return out
}

func TestTheGuideListsTheSameKeys(t *testing.T) {
	var documented []string
	for _, row := range guideRows(t) {
		path := strings.Trim(row[0], "`")
		documented = append(documented, path)
		key, ok := Find(path)
		if !ok {
			t.Errorf("the guide has %s, which is not a setting", path)
			continue
		}

		// The variables, in the order that they are tried.
		var named, want []string
		for _, span := range spans(row[2]) {
			if varName.MatchString(span) {
				named = append(named, span)
			}
		}
		for _, v := range key.Vars {
			want = append(want, v.Name)
		}
		if !slices.Equal(named, want) {
			t.Errorf("the guide's row for %s names the variables %q, and the key has %q in that order", path, named, want)
		}
		if len(want) == 0 && row[2] != "none" {
			t.Errorf("the guide's row for %s names a variable, and the key has none", path)
		}

		// The default: each of its values in a code span, or none.
		var defaults []string
		switch d := key.Default.(type) {
		case nil:
			if !strings.HasPrefix(row[3], "none") {
				t.Errorf("the guide's row for %s gives the default %q, and the key has none", path, row[3])
			}
			continue
		case []string:
			defaults = d
		default:
			defaults = []string{Format(d)}
		}
		if got := spans(row[3]); !slices.Equal(got, defaults) {
			t.Errorf("the guide's row for %s gives the default %q, and the key has %q", path, got, defaults)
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
