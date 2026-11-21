package doctor

import (
	"slices"
	"testing"
)

func TestEveryRowIsWhole(t *testing.T) {
	seen := map[string]int{}
	for i, c := range Checks {
		if c.ID == "" || c.Summary == "" || c.Probe == nil || len(c.Needs) == 0 {
			t.Errorf("row %d (%q) lacks an id, a summary, a probe or who needs it", i, c.ID)
		}
		if _, dup := seen[c.ID]; dup {
			t.Errorf("the id %s is on two rows", c.ID)
		}
		seen[c.ID] = i
		for _, n := range c.Needs {
			if !slices.Contains(Targets, n) {
				t.Errorf("%s names %q, which --for does not take", c.ID, n)
			}
		}
	}
}

func TestARowComesAfterTheRowItDependsOn(t *testing.T) {
	index := map[string]int{}
	for i, c := range Checks {
		index[c.ID] = i
	}
	for i, c := range Checks {
		if c.After == "" {
			continue
		}
		j, ok := index[c.After]
		if !ok || j >= i {
			t.Errorf("%s depends on %q, which is not an earlier row", c.ID, c.After)
			continue
		}
		// --for must select the row that this one depends on whenever it selects this one.
		for _, n := range c.Needs {
			if !slices.Contains(Checks[j].Needs, n) {
				t.Errorf("%s is needed by %s, and the row it depends on, %s, is not", c.ID, n, c.After)
			}
		}
	}
}

func TestEveryTargetHasARow(t *testing.T) {
	for _, target := range Targets {
		if !slices.ContainsFunc(Checks, func(c Check) bool { return slices.Contains(c.Needs, target) }) {
			t.Errorf("no row names %s", target)
		}
	}
}
