package flavor

import (
	"context"
	"io/fs"
	"os"
	"strings"

	"github.com/secondshift-labs/gadfly/internal/settings"
)

// The check of a flavor at a terminal: every record, parent and `supports` field, and each override that is
// behind. The default flavor's files are the binary's own copy, which is the file that an override of this
// version replaces.

// Verdict is what the check says of one override.
type Verdict struct {
	Record
	// Changed holds, for an override that is behind and that replaces a default file, how that file changed
	// from the recorded version to this binary's: each line with two letters before it, as diffLines
	// writes them. It is nil when the older file could not be fetched, and FetchErr then says why. It is
	// also nil, with no FetchErr, when the older file is the same as the present one: the record's hash is
	// then of some other text.
	Changed  []string
	FetchErr string
	// Against holds, where the older file could not be fetched, the override against the file that it
	// replaces now: `- ` before a line of that file, and `+ ` before a line of the override.
	Against []string
	// Now holds the file that the override replaces now, for one that is behind.
	Now []byte
}

// Report is the result of a check.
type Report struct {
	Chain    Chain
	Verdicts []Verdict
	// Behind counts the overrides that are behind.
	Behind int
	// Unknown holds one line for each default of the chain with a word that this gadfly does not know.
	Unknown []string
}

// Fetch returns a file of the default flavor as it was at a version of gadfly.
type Fetch func(ctx context.Context, version, path string) ([]byte, error)

// Check builds the chain of the chosen flavor and judges each override. chosen is the value of the setting
// `flavor`, and pluginVersion the version of the plugin that the binary was built with, whose files core
// holds. env is the settings' environment, which the chain is read with and the flavors' defaults are
// checked with. A fault in the chain or in a record is returned as it is.
//
// For an override of a default file that is behind, fetch gets that file at the recorded version, and the
// verdict holds how it changed since. An override of another flavor's file is judged by its hash alone: a
// flavor carries no version, so there is no older text to fetch.
func Check(ctx context.Context, chosen, pluginVersion string, env settings.Env, core fs.FS, fetch Fetch) (*Report, error) {
	chain, err := Load(chosen, Major(pluginVersion), env)
	if err != nil {
		return nil, err
	}
	report := &Report{Chain: chain}
	if len(chain) == 0 {
		return report, nil
	}
	if _, err := Defaults(chain); err != nil {
		return nil, chain.supplied(err)
	}
	report.Unknown = Unknown(chain)
	// The files that each override replaces, as the tree had them when the override was applied.
	tree, below, err := buildWith(core, chain, false)
	if err != nil {
		return nil, chain.supplied(err)
	}
	for i, r := range tree.Records {
		v := Verdict{Record: r}
		if r.Behind {
			report.Behind++
			v.Now = below[i]
			switch {
			case r.Below != DefaultName:
				v.FetchErr = "it replaces a file of the flavor " + r.Below + ", which carries no version"
			case r.ReplacesVersion == "":
				v.FetchErr = "its record names no version"
			case fetch == nil:
				v.FetchErr = "no way to fetch the older file was given"
			default:
				old, err := fetch(ctx, r.ReplacesVersion, r.Path)
				if err != nil {
					v.FetchErr = err.Error()
				} else {
					v.Changed = diffLines(lines(old), lines(v.Now))
				}
			}
			if v.FetchErr != "" {
				if own, err := os.ReadFile(r.File); err == nil {
					v.Against = diffLines(lines(v.Now), lines(own))
				}
			}
		}
		report.Verdicts = append(report.Verdicts, v)
	}
	return report, nil
}

// lines splits a file into its lines, without the empty one after a last line break.
func lines(b []byte) []string {
	return strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
}

// diffLines writes how a text changed, line by line: a line that went with `- ` before it, one that came
// with `+ `, and up to two unchanged lines around a change with two spaces. A gap between two groups of
// changes is one line of three dots. Two texts that are the same give no line.
func diffLines(old, new []string) []string {
	// The longest run of lines that both keep, by the table of its lengths.
	n, m := len(old), len(new)
	table := make([][]int, n+1)
	for i := range table {
		table[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if old[i] == new[j] {
				table[i][j] = table[i+1][j+1] + 1
			} else {
				table[i][j] = max(table[i+1][j], table[i][j+1])
			}
		}
	}
	type step struct {
		mark, text string
	}
	var steps []step
	i, j := 0, 0
	for i < n && j < m {
		switch {
		case old[i] == new[j]:
			steps = append(steps, step{"  ", old[i]})
			i, j = i+1, j+1
		case table[i+1][j] >= table[i][j+1]:
			steps = append(steps, step{"- ", old[i]})
			i++
		default:
			steps = append(steps, step{"+ ", new[j]})
			j++
		}
	}
	for ; i < n; i++ {
		steps = append(steps, step{"- ", old[i]})
	}
	for ; j < m; j++ {
		steps = append(steps, step{"+ ", new[j]})
	}
	// Keep each change, and two unchanged lines on each side of it.
	const around = 2
	keep := make([]bool, len(steps))
	changed := false
	for at, s := range steps {
		if s.mark == "  " {
			continue
		}
		changed = true
		for k := max(0, at-around); k <= min(len(steps)-1, at+around); k++ {
			keep[k] = true
		}
	}
	if !changed {
		return nil
	}
	var out []string
	gap := false
	for at, s := range steps {
		if !keep[at] {
			gap = true
			continue
		}
		if gap && len(out) > 0 {
			out = append(out, "...")
		}
		gap = false
		out = append(out, s.mark+s.text)
	}
	return out
}
