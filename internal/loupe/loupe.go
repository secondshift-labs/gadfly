// Package loupe holds gadfly's calls to the loupe command.
package loupe

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/secondshift-labs/gadfly/internal/proc"
)

// MinVersion is the oldest loupe that gadfly works with. Every place that states a minimum states this one.
const MinVersion = "0.26.0"

// Dev is the version that a loupe built from source reports. It carries no number to compare.
const Dev = "dev"

// Repo is where loupe's releases are. It names the host, so that gh does not take the repository from another
// host that the user is logged in to, or that GH_HOST names.
const Repo = "github.com/secondshift-labs/loupe"

// The names that mise knows loupe by. The second is the one from before the repository moved.
const (
	miseTool    = "github:secondshift-labs/loupe"
	oldMiseTool = "github:eriksaulnier/loupe"
)

// Client makes loupe calls through a Runner.
type Client struct {
	Run proc.Runner
	// EvalSymlinks resolves a path through its links. Nil means filepath.EvalSymlinks.
	EvalSymlinks func(string) (string, error)
}

// Version returns what `loupe --version --json` reports: three numbers, or Dev. A loupe that is missing gives an
// error that wraps proc.ErrNotFound. One that runs and names no version is an error too: a stale entry on PATH
// ahead of the real one crashes or prints nothing.
func (c Client) Version(ctx context.Context) (string, error) {
	res, err := c.Run.Capture(ctx, proc.Cmd{Name: "loupe", Args: []string{"--version", "--json"}})
	if err != nil {
		return "", err
	}
	var answer struct {
		Version string `json:"loupeVersion"`
	}
	// The output is read whatever the status was, as the batch script reads it.
	_ = json.Unmarshal(res.Stdout, &answer)
	if answer.Version == "" {
		return "", fmt.Errorf("`loupe --version --json` printed no version (status %d)", res.Status)
	}
	return answer.Version, nil
}

var versionPattern = regexp.MustCompile(`^v?(\d+)\.(\d+)\.(\d+)`)

// AtLeast reports whether version is min or later. Dev always is. A version that is not three numbers is an
// error.
func AtLeast(version, min string) (bool, error) {
	if version == Dev {
		return true, nil
	}
	have, err := numbers(version)
	if err != nil {
		return false, err
	}
	want, err := numbers(min)
	if err != nil {
		return false, err
	}
	for i := range have {
		if have[i] != want[i] {
			return have[i] > want[i], nil
		}
	}
	return true, nil
}

func numbers(version string) ([3]int, error) {
	var out [3]int
	m := versionPattern.FindStringSubmatch(version)
	if m == nil {
		return out, fmt.Errorf("loupe reports version %q, which is not x.y.z", version)
	}
	for i := range out {
		n, err := strconv.Atoi(m[i+1])
		if err != nil {
			return out, fmt.Errorf("loupe reports version %q, which is not x.y.z", version)
		}
		out[i] = n
	}
	return out, nil
}

// Managed reports whether another tool installed the loupe on PATH, with the path that it resolved and the
// command of that tool that updates loupe. The rule is loupe's own, from its self-update at v0.26.0: mise keeps
// each version in its own folder and links the active one, so an installer would act on a copy that mise does
// not manage. MISE_DATA_DIR moves mise's root, so the tool's own folder name is checked too. A mise shim is
// one more case, which loupe's rule does not need.
func (c Client) Managed() (managed bool, path, command string, err error) {
	found, err := c.Run.LookPath("loupe")
	if err != nil {
		return false, "", "", err
	}
	eval := c.EvalSymlinks
	if eval == nil {
		eval = filepath.EvalSymlinks
	}
	path, err = eval(found)
	if err != nil {
		return false, "", "", fmt.Errorf("resolve %s: %w", found, err)
	}
	old := strings.Contains(path, "-eriksaulnier-loupe/")
	// loupe's rule reads the path of the running loupe. This one reads the entry on PATH, which for a tool that
	// mise runs through a shim is a link to mise itself.
	shim := filepath.Base(path) == "mise"
	if !strings.Contains(path, "/mise/installs/") && !strings.Contains(path, "-secondshift-labs-loupe/") && !old && !shim {
		return false, path, "", nil
	}
	if old {
		return true, path, "mise unuse -g " + oldMiseTool + ", then mise use -g " + miseTool + "@latest", nil
	}
	return true, path, "mise use -g " + miseTool + "@latest", nil
}
