package update

import (
	"context"
	"errors"
	"strings"

	"github.com/secondshift-labs/gadfly/internal/harness"
	"github.com/secondshift-labs/gadfly/internal/settings"
)

// Plugins installs the gadfly plugin at this binary's version into each harness that the setting
// update.harnesses names, or into each one on PATH when the setting has no value. It prints one line for each
// harness, and that running sessions must be restarted. One harness that fails does not stop the others: it
// is named with the command that failed, and failed counts it.
//
// It holds the sweep's lock while it changes a harness. An install removes the plugin's marketplace before
// it adds it again, and a sweep that started agents in between would start them with no plugin.
func Plugins(ctx context.Context, e Env) (failed int, err error) {
	if !isRelease(e.Version) {
		return 0, &Refusal{Msg: "this gadfly is a build from a clone (" + e.Version + "), and the plugin is installed at a release's tag", Fix: installCommand}
	}
	s, err := settings.Load(e.Settings)
	if err != nil {
		return 0, err
	}
	given, err := s.Resolve("update.harnesses")
	if err != nil {
		return 0, err
	}
	names, _ := given.V.([]string)
	chosen := names != nil
	if !chosen {
		names = e.onPath()
	}
	if len(names) == 0 {
		if given.Unknown != "" {
			// The flavor named harnesses, and this gadfly knows none of them. That is no list of every
			// harness, so nothing is installed. The lines say why, and what installs the plugin all the
			// same: running this command again would only print them again.
			e.say("no harness to install the plugin into: the %s gives update.harnesses %s, which this gadfly does not know", given.Source, given.Unknown)
			here := "<harness>"
			if found := e.onPath(); len(found) > 0 {
				here = strings.Join(found, " ")
			}
			e.say("to install it, mend those words in the flavor's defaults.json, or run `gadfly settings set update.harnesses %s` on this machine", here)
			return 0, nil
		}
		e.say("no harness to install the plugin into")
		return 0, nil
	}
	held, err := e.takeLock(ctx, s, "gadfly update --plugins")
	if err != nil {
		return 0, err
	}
	defer func() { _ = held.Release() }()
	installed := false
	for _, name := range names {
		h, _ := harness.Named(name)
		if _, err := e.Run.LookPath(name); err != nil {
			e.say("%s: not on PATH, and the setting update.harnesses names it", name)
			failed++
			continue
		}
		outcome, err := h.Install(ctx, e.Run, e.Version)
		switch {
		case err != nil:
			e.say("%s: the plugin was not installed: %v", name, err)
			// The rest of what the command printed goes below its line. In the background this log is
			// the one place that keeps it.
			var failure *harness.Failure
			if errors.As(err, &failure) {
				for _, line := range failure.More() {
					e.say("  %s", line)
				}
			}
			failed++
		case outcome.LeftAlone != "":
			e.say("%s: left alone: %s", name, outcome.LeftAlone)
		case outcome.Already:
			e.say("%s: the plugin is at v%s", name, e.Version)
		default:
			e.say("%s: installed the plugin at v%s", name, e.Version)
			installed = true
		}
	}
	if installed {
		e.say("restart running sessions to load the plugin")
	}
	return failed, nil
}

// onPath lists the harnesses that this machine has on PATH.
func (e Env) onPath() []string {
	var names []string
	for _, h := range harness.All {
		if _, err := e.Run.LookPath(h.Name); err == nil {
			names = append(names, h.Name)
		}
	}
	return names
}
