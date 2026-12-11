package loupe

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/secondshift-labs/gadfly/internal/proc"
)

// The calls that the batch commands make: loupe's version, the list of its runs, and one run. The batch scripts
// made these calls, and each message here is the script's, because a person reads it after `review-batch: `.

// runsLimit is the longest that one of these calls may take.
const runsLimit = 2 * time.Minute

// install is the command that installs loupe, as the scripts' messages give it.
const install = "curl -fsSL https://secondshift-labs.github.io/loupe/install.sh | sh"

// Probe returns loupe's version for the batch commands. No loupe on PATH is an answer and no error: the version
// is empty, and the caller decides whether its review command can run without loupe. A loupe that is there and
// broken, or older than MinVersion, is an error, because a store that is half read would launch an agent onto
// a review that is live. The version of a build from source is Dev, which carries no number to compare.
func (c Client) Probe(ctx context.Context) (string, error) {
	return c.probe(ctx, MinVersion)
}

// probe is Probe against a floor that a test can choose.
func (c Client) probe(ctx context.Context, floor string) (string, error) {
	res, err := c.Run.Capture(ctx, proc.Cmd{Name: "loupe", Args: []string{"--version", "--json"}, Limit: runsLimit})
	if errors.Is(err, proc.ErrNotFound) {
		return "", nil
	}
	// The envelope's "loupe": 1 is only its own version, which loupe 0.2.0 shares, so the floor is read from
	// the binary's.
	var answer struct {
		Version string `json:"loupeVersion"`
	}
	if err == nil {
		_ = json.Unmarshal([]byte(strings.TrimSpace(string(res.Stdout))), &answer)
	}
	// An entry on PATH ahead of the real one, such as a dead link to an old build, crashes or prints nothing.
	if answer.Version == "" {
		return "", errors.New("`loupe --version --json` crashed or printed no version — run `which -a loupe` and remove the stale entry ahead of loupe " + floor + " or later on PATH")
	}
	if answer.Version == Dev {
		return Dev, nil
	}
	if !versionPattern.MatchString(answer.Version) {
		return "", errors.New("loupe reports version '" + answer.Version + "', which is not x.y.z — run `which -a loupe` to find which binary answered")
	}
	// AtLeast is doctor's rule too, so the two agree on any floor.
	newEnough, err := AtLeast(answer.Version, floor)
	if err != nil {
		return "", err
	}
	if !newEnough {
		return "", errors.New("loupe " + answer.Version + " is older than " + floor + " — reinstall it with `" + install + "` (if mise installed it, run `mise unuse -g github:eriksaulnier/loupe` first), then `which -a loupe` to check nothing older shadows it")
	}
	return answer.Version, nil
}

// NeedsLoupe is the message for a review command that writes loupe runs on a machine with no loupe.
func NeedsLoupe(reviewCommand string) string {
	return reviewCommand + " needs loupe " + MinVersion + " or later on PATH — install it with `" + install + "`, or pass --review-cmd <cmd> naming a review command that writes no loupe runs"
}

// List reads `loupe list` into the caller's value.
func (c Client) List(ctx context.Context, into any) error {
	return c.decode(ctx, into, "list")
}

// Show reads one run, `loupe show --run <ref>`, into the caller's value.
func (c Client) Show(ctx context.Context, ref string, into any) error {
	return c.decode(ctx, into, "show", "--run", ref)
}

// decode runs one loupe command with --json and reads its answer into the caller's value. Every failure is an
// error. loupe prints JSON for a refusal and exits with a status other than 0, so text on stdout is read
// whatever the status is.
func (c Client) decode(ctx context.Context, into any, args ...string) error {
	call := "loupe " + strings.Join(args, " ")
	res, err := c.Run.Capture(ctx, proc.Cmd{Name: "loupe", Args: append(args, "--json"), Limit: runsLimit})
	if err != nil {
		return errors.New(call + " failed: " + err.Error())
	}
	out := strings.TrimSpace(string(res.Stdout))
	if res.Status != 0 && out == "" {
		detail := strings.TrimSpace(string(res.Stderr))
		if detail == "" {
			detail = "loupe exited with status " + strconv.Itoa(res.Status)
		}
		return errors.New(call + " failed: " + detail)
	}
	var envelope struct {
		Loupe json.RawMessage `json:"loupe"`
		OK    *bool           `json:"ok"`
		Error *struct {
			Message string `json:"message"`
			Fix     string `json:"fix"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(out), &envelope); err != nil {
		return errors.New(call + " returned unparseable JSON: " + err.Error())
	}
	if string(envelope.Loupe) != "1" {
		return errors.New(`the loupe on PATH is not v1 (its result carries no "loupe": 1) — put the v1 binary first on PATH`)
	}
	if envelope.OK != nil && !*envelope.OK {
		message, fix := out, "see loupe --help"
		if envelope.Error != nil {
			if envelope.Error.Message != "" {
				message = envelope.Error.Message
			}
			if envelope.Error.Fix != "" {
				fix = envelope.Error.Fix
			}
		}
		return errors.New(call + " refused: " + message + " — fix: " + fix)
	}
	if err := json.Unmarshal([]byte(out), into); err != nil {
		return errors.New(call + " returned unparseable JSON: " + err.Error())
	}
	return nil
}
