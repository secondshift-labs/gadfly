package update

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/secondshift-labs/gadfly/internal/ghcli"
	"github.com/secondshift-labs/gadfly/internal/proc"
)

var teamIdentifier = regexp.MustCompile(`(?m)^TeamIdentifier=(\S+)`)

// teamID returns the Developer ID team that signed a binary on macOS, or no text for a binary that is not
// signed or that names no team.
func teamID(ctx context.Context, run proc.Runner, path string) (string, error) {
	res, err := run.Capture(ctx, proc.Cmd{Name: "codesign", Args: []string{"-dv", "--verbose=4", path}})
	if err != nil {
		return "", err
	}
	// codesign prints its answer on stderr, and exits 1 for a file that is not signed at all.
	text := string(res.Stderr) + string(res.Stdout)
	if res.Status != 0 {
		if strings.Contains(text, "not signed") {
			return "", nil
		}
		return "", fmt.Errorf("`codesign -dv --verbose=4 %s` exited with status %d", path, res.Status)
	}
	m := teamIdentifier.FindStringSubmatch(text)
	if m == nil || m[1] == "not" {
		return "", nil
	}
	return m[1], nil
}

// sameSigner holds the second check: on macOS, the new binary carries the same Developer ID as the one that
// runs. A running binary that names no team asks nothing of the new one.
func sameSigner(ctx context.Context, e Env, fresh, running string) error {
	if e.GOOS != "darwin" {
		return nil
	}
	have, err := teamID(ctx, e.Run, running)
	if err != nil {
		return err
	}
	if have == "" {
		return nil
	}
	got, err := teamID(ctx, e.Run, fresh)
	if err != nil {
		return err
	}
	if got != have {
		by := "by the team " + got
		if got == "" {
			by = "by nobody"
		}
		return &Refusal{Msg: "the new binary is signed " + by + ", and this gadfly by the team " + have,
			Fix: "report it at https://" + Repo + "/issues, and do not install that release"}
	}
	return nil
}

// attestation holds the third check. A release whose archive has an attestation MUST pass it, on every
// machine, and the pass is recorded. A release with none is refused once this machine has recorded a pass, or
// when the setting asks for one. A release that the pin names is never refused for having none, so that a pin
// can go back past the first attestation.
func attestation(ctx context.Context, e Env, gh ghcli.Client, st *State, mode string, pinned bool, tag, archive, digest string) error {
	has, err := gh.Attested(ctx, Repo, digest)
	if err != nil {
		e.say("could not ask GitHub whether %s has an attestation, so it counts as having none: %v", tag, err)
		has = false
	}
	if has {
		if err := gh.AttestationVerify(ctx, Repo, archive); err != nil {
			return &Refusal{Msg: "the attestation of " + tag + " did not pass: " + err.Error(),
				Fix: "report it at https://" + Repo + "/issues, and do not install that release"}
		}
		st.Attested = true
		return nil
	}
	switch {
	case pinned:
	case st.Attested:
		return &Refusal{Msg: tag + " has no attestation, and this machine has installed a release that had one",
			Fix: "gadfly settings set update.version " + versionOf(tag) + ", to install it on purpose"}
	case mode == "required":
		return &Refusal{Msg: tag + " has no attestation, and the setting update.attestation is required",
			Fix: "gadfly settings set update.attestation when-present"}
	}
	e.say("%s has no attestation", tag)
	return nil
}
