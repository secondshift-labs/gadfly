package bot

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/secondshift-labs/gadfly/internal/settings"
)

// State is what bot.json keeps between runs: which bot gadfly set up, the ids of its two automations, and
// the folder where each program was found.
type State struct {
	// Version is the file's own version, which is 1.
	Version int `json:"version"`
	// Bot is the bot's name.
	Bot string `json:"bot"`
	// Automations holds the id of each automation, under `sweep` and `daily`.
	Automations map[string]string `json:"automations"`
	// Tools holds, for each of orca, gh, git and loupe that was found, the folder that held it. A precheck
	// reads them: the PATH that Orca gives a precheck does not hold every one of these programs.
	Tools map[string]string `json:"tools"`
}

func statePath(env settings.Env) string {
	return filepath.Join(settings.StateDir(env), "bot.json")
}

// ReadState reads bot.json. A file that does not exist gives a new state, and found is false.
func ReadState(env settings.Env) (st State, found bool, err error) {
	st = State{Version: 1, Automations: map[string]string{}, Tools: map[string]string{}}
	b, err := os.ReadFile(statePath(env))
	if errors.Is(err, fs.ErrNotExist) {
		return st, false, nil
	}
	if err != nil {
		return st, false, fmt.Errorf("read %s: %w", statePath(env), err)
	}
	if err := json.Unmarshal(b, &st); err != nil {
		return State{Version: 1, Automations: map[string]string{}, Tools: map[string]string{}}, false,
			fmt.Errorf("%s is not one JSON object: %w", statePath(env), err)
	}
	st.Version = 1
	if st.Automations == nil {
		st.Automations = map[string]string{}
	}
	if st.Tools == nil {
		st.Tools = map[string]string{}
	}
	return st, true, nil
}

// WriteState replaces bot.json through a temporary file, so that a reader never sees half a file.
func WriteState(env settings.Env, st State) error {
	path := statePath(env)
	st.Version = 1
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("make the state folder: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".bot-*.json")
	if err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	_, werr := tmp.Write(append(b, '\n'))
	if cerr := tmp.Close(); werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.Rename(tmp.Name(), path)
	}
	if werr != nil {
		_ = os.Remove(tmp.Name())
		return fmt.Errorf("write %s: %w", path, werr)
	}
	return nil
}
