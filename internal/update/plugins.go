package update

import (
	"context"

	"github.com/secondshift-labs/gadfly/internal/harness"
	"github.com/secondshift-labs/gadfly/internal/settings"
)

// Plugins installs the gadfly plugin at this binary's version into each harness that the setting
// update.harnesses names, or into each one on PATH when the setting has no value. It prints one line for each
// harness, and that running sessions must be restarted. One harness that fails does not stop the others: it
// is named with the command that failed, and failed counts it.
func Plugins(ctx context.Context, e Env) (failed int, err error) {
	if !isRelease(e.Version) {
		return 0, &Refusal{Msg: "this gadfly is a build from a clone (" + e.Version + "), and the plugin is installed at a release's tag", Fix: installCommand}
	}
	s, err := settings.Load(e.Settings)
	if err != nil {
		return 0, err
	}
	names, chosen, err := s.List("update.harnesses")
	if err != nil {
		return 0, err
	}
	if !chosen {
		for _, h := range harness.All {
			if _, err := e.Run.LookPath(h.Name); err == nil {
				names = append(names, h.Name)
			}
		}
	}
	if len(names) == 0 {
		e.say("no harness to install the plugin into")
		return 0, nil
	}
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
