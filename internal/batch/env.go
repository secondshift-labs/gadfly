package batch

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/secondshift-labs/gadfly/internal/flavor"
	"github.com/secondshift-labs/gadfly/internal/jscompat"
	"github.com/secondshift-labs/gadfly/internal/settings"
)

// What the batch code reads from the machine's configuration. It is a port of the batch script's env.js. The
// script's queueCommand and its line for installing gadfly are not here: the sweep reads the queue through a
// package, and starts no program for it.

// cloneRoots returns the folders to search for a local clone, in the order of the search: the folders of the
// setting cloneRoots, then the parent of the working folder's repository and that repository, or the working
// folder itself when it is in no repository.
//
// The script read GADFLY_CLONE_ROOT, and REVIEW_BATCH_CLONE_ROOT in its place, each a list with colons
// between its folders. Those two are the first sources of the setting, in that order, so a machine with no
// settings file gets the script's list. A file or a flavor can give the list where neither variable does.
//
// repoRootFrom returns the root of the repository that holds a folder, or no text. It is handed in so that
// a test needs no repository.
func cloneRoots(s *settings.Settings, cwd string, repoRootFrom func(dir string) string) ([]string, error) {
	configured, _, err := s.List("cloneRoots")
	if err != nil {
		return nil, err
	}
	roots := slices.Clone(configured)
	if here := repoRootFrom(cwd); here != "" {
		return append(roots, dirname(here), here), nil
	}
	return append(roots, cwd), nil
}

// dirname is the folder of a path, as Node's path.dirname gives it: the path up to the last slash that has a
// name after it. Go's filepath.Dir cuts at the last slash of all, so for `/a/b/` it answers `/a/b`, where
// Node answers `/a`.
func dirname(path string) string {
	if path == "" {
		return "."
	}
	rooted := path[0] == '/'
	end, inName := -1, false
	for i := len(path) - 1; i >= 1 && end < 0; i-- {
		switch {
		case path[i] != '/':
			inName = true
		case inName:
			end = i
		}
	}
	switch {
	case end < 0 && rooted:
		return "/"
	case end < 0:
		return "."
	case rooted && end == 1:
		return "//"
	}
	return path[:end]
}

var labelForm = regexp.MustCompile(`^[a-z0-9]+$`)

// flavorChain returns the flavors in effect, from the chosen one down to the one that sits on the default
// flavor. It is empty with the default flavor alone. A flavor that cannot be used is an error that names
// its file.
func (r *run) flavorChain() (flavor.Chain, error) {
	chosen, err := flavor.Chosen(r.e.Settings)
	if err != nil {
		return nil, err
	}
	return flavor.Load(chosen, flavor.Major(r.e.PluginVersion), r.e.Settings.Home)
}

// labels returns the label table of the flavor in effect.
func (r *run) labels() (map[string]string, error) {
	chain, err := r.flavorChain()
	if err != nil {
		return nil, err
	}
	dirs := make([]string, len(chain))
	for i, layer := range chain {
		dirs[i] = layer.Dir
	}
	return abbrevOverrides(dirs)
}

// labelTable returns the label table that is in effect: batch/abbrev.json of the first flavor that has one.
// With none it returns the place of the chosen flavor's, which is where a first table goes. It returns no
// text for no flavor.
func labelTable(flavors []string) string {
	for _, dir := range flavors {
		path := filepath.Join(dir, "batch", "abbrev.json")
		if _, err := os.Stat(path); err == nil {
			return path
		}
	}
	if len(flavors) == 0 {
		return ""
	}
	return filepath.Join(flavors[0], "batch", "abbrev.json")
}

// abbrevOverrides returns the labels of the repositories whose initials collide, from a flavor's optional
// file batch/abbrev.json, with each repository's name in small letters. flavors holds the folder of each
// flavor in effect, the chosen one first, and the table is the file of the first flavor that has one: a
// team's table takes the place of its organization's. It returns an empty table when no flavor has the
// file.
//
// A file that is there and is malformed is an error, and never a fall back to the initials: a label that is
// dropped renames that repository's review worktrees without a word. A label is what prOfReviewName can read
// back.
func abbrevOverrides(flavors []string) (map[string]string, error) {
	table := map[string]string{}
	var path string
	var text []byte
	for _, dir := range flavors {
		path = filepath.Join(dir, "batch", "abbrev.json")
		var err error
		text, err = os.ReadFile(path)
		if errors.Is(err, fs.ErrNotExist) {
			text = nil
			continue
		}
		if err != nil {
			return nil, errors.New("cannot read " + path + ": " + err.Error())
		}
		break
	}
	if text == nil {
		return table, nil
	}
	// The whole text is checked first, so that the reading below meets no fault.
	var whole json.RawMessage
	if err := json.Unmarshal(text, &whole); err != nil {
		return nil, errors.New(path + " is not valid JSON: " + err.Error())
	}
	parsed, ok := readJSON(text).(jscompat.Object)
	if !ok {
		return nil, errors.New(path + ` must be a JSON object of { "<repo-name>": "<label>" }`)
	}
	for _, m := range parsed {
		label, isText := m.Value.(string)
		if !isText || !labelForm.MatchString(label) {
			return nil, errors.New(path + ": the label for " + m.Key + " must be lowercase letters and digits, got " + string(jscompat.Compact(m.Value)))
		}
		// The script's table is a JavaScript object, and a store under this one name sets no member of it.
		// The label is checked and then lost there, so it is left out here.
		if name := strings.ToLower(m.Key); name != "__proto__" {
			table[name] = label
		}
	}
	return table, nil
}

// readJSON reads a JSON text that is known to be well formed into the values that jscompat writes, as
// JSON.parse reads it: an object keeps the order of its keys, a key that comes twice keeps its first place
// and its last value, and a number is a float64. The order decides which label is refused first, and which
// of two names that differ only in case gives the label.
func readJSON(text []byte) any {
	dec := json.NewDecoder(bytes.NewReader(text))
	dec.UseNumber()
	return readValue(dec)
}

func readValue(dec *json.Decoder) any {
	token, err := dec.Token()
	if err != nil {
		return nil
	}
	switch t := token.(type) {
	case json.Number:
		// A number too large for a float64 is infinite, as it is for JSON.parse.
		n, _ := strconv.ParseFloat(string(t), 64)
		return n
	case json.Delim:
		if t == '[' {
			list := []any{}
			for dec.More() {
				list = append(list, readValue(dec))
			}
			_, _ = dec.Token()
			return list
		}
		object := jscompat.Object{}
		for dec.More() {
			key, _ := dec.Token()
			name, _ := key.(string)
			value := readValue(dec)
			if i := slices.IndexFunc(object, func(m jscompat.Member) bool { return m.Key == name }); i >= 0 {
				object[i].Value = value
			} else {
				object = append(object, jscompat.Member{Key: name, Value: value})
			}
		}
		_, _ = dec.Token()
		return object
	}
	return token
}
