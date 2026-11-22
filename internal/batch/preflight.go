package batch

import "encoding/json"

// The verb `preflight`: whether a batch can run on this machine at all. It is a port of the script's
// orcaRunning and preflight.

// orcaRunning returns the version of the Orca that runs, or no text when none does. An exit status of 0 from
// `status` alone would call a runtime that is still starting ready, so the answer has to say that the runtime
// is reachable. An Orca that says so and names no version runs as `unknown`.
//
// The error is the one of a call that outlived its limit, which stops the verb as it stopped the script.
func (r *run) orcaRunning() (string, error) {
	result, err := r.orca("status")
	if err != nil {
		return "", err
	}
	var status struct {
		Runtime *struct {
			Reachable  bool    `json:"reachable"`
			AppVersion *string `json:"appVersion"`
		} `json:"runtime"`
	}
	if !decoded(result, &status) || status.Runtime == nil || !status.Runtime.Reachable {
		return "", nil
	}
	return shown(status.Runtime.AppVersion, "unknown"), nil
}

// preflight checks that gh is logged in, that Orca runs, and that loupe is there when the review command
// writes loupe runs. It prints the script's two lines, with gadfly's version where the script had Node's.
func (r *run) preflight(o options) error {
	me, err := r.gh().User(r.ctx)
	if err != nil {
		return failure(err)
	}
	// Orca hosts every worktree and every terminal, so nothing past this check works without it.
	up, err := r.orcaRunning()
	if err != nil {
		return err
	}
	// A version with no text reads as no Orca here, as it did in the script.
	if up == "" {
		return fail("Orca is NOT running or its CLI is not on PATH — install Orca, start it with `orca open`, and check `orca status`. Each repo in a batch also has to be an Orca repo: `orca repo add --path <clone>`")
	}
	version, err := r.loupeMode(o.reviewCmd)
	if err != nil {
		return err
	}
	loupeIs := "not used"
	mode := "no loupe (" + o.reviewCmd + " writes no loupe runs) — skips come from your GitHub reviews and review worktrees at the PR head"
	if version != "" {
		// The list is read only to learn that loupe's store can be read. What it holds is not looked at.
		var runs json.RawMessage
		if err := r.loupeList(&runs); err != nil {
			return err
		}
		loupeIs, mode = version, "loupe ("+o.reviewCmd+")"
	}
	r.say("ok: gh authed as %s, gadfly %s, orca: running %s, loupe: %s\nmode: %s\n", me, r.e.Version, up, loupeIs, mode)
	return nil
}
