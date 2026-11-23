package doctor

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"time"

	"github.com/secondshift-labs/gadfly/internal/extension"
	"github.com/secondshift-labs/gadfly/internal/settings"
)

// The rows of the registered extensions, which follow gadfly's own. For each extension: whether it answers,
// each of its own checks, a refresh of its flavor that failed or that is old, and a shortcut that a command
// of gadfly has taken.

// extensionRows asks each registered extension to describe itself and for its checks, and returns one row
// for each thing to say. The calls are made here, before the first row is printed, so that the rows line up
// with gadfly's own. Each row is needed by every target: an organization's checks are for whoever runs
// doctor.
func extensionRows(ctx context.Context, env Env) []Check {
	fixed := func(id, summary string, res Result) Check {
		return Check{ID: id, Summary: summary, Needs: Targets, Probe: func(context.Context, Env) (Result, error) { return res, nil }}
	}
	// The extensions are read without a flavor that cannot be read, as the extension commands read them:
	// the flavor row says what is wrong with a flavor.
	lenient := env.Settings.Lenient(nil)
	entries, err := extension.List(lenient)
	var bad *extension.Fault
	switch {
	case errors.As(err, &bad):
		return []Check{fixed("extensions", "the registered extensions can be read", Result{Outcome: Gap, Error: bad.Msg, Fix: orElse(bad.Fix, "mend "+extension.FilePath(lenient))})}
	case err != nil:
		return []Check{fixed("extensions", "the registered extensions can be read", Result{Outcome: Gap, Error: err.Error(), Fix: "mend " + extension.FilePath(lenient)})}
	case len(entries) == 0:
		return nil
	}
	caller := extension.NewCaller(env.Run, lenient, env.PluginVersion)
	warnDays := 7
	if s, err := settings.Load(lenient); err == nil {
		if limits, err := extension.LimitsFrom(s); err == nil {
			caller.Limits = limits
		}
		if days, err := s.Int("extensions.syncWarnDays"); err == nil {
			warnDays = days
		}
	}
	now := time.Now()
	if env.Now != nil {
		now = env.Now()
	}
	var rows []Check
	for _, e := range entries {
		id, answers := "ext:"+e.Name, "the extension "+e.Name+" answers"
		// silent says that the extension did not describe itself, so a sync would fail as this did.
		silent := false
		checks, described, err := caller.Checks(ctx, e)
		var failed *extension.Failed
		var fault *extension.Fault
		switch {
		case errors.As(err, &fault):
			silent = true
			rows = append(rows, fixed(id, answers, Result{Outcome: Gap, Error: fault.Msg, Fix: orElse(fault.Fix, "gadfly extension remove "+e.Name)}))
		case errors.As(err, &failed) && failed.Call == "describe":
			silent = true
			fix := "run `" + e.Command() + " describe` to see why, or remove it with `gadfly extension remove " + e.Name + "`"
			if failed.Gone {
				// The program moved, as with a new version of its runtime. Nothing that runs it can mend that.
				fix = failed.Fix() + ", or remove it with `gadfly extension remove " + e.Name + "`"
			}
			rows = append(rows, fixed(id, answers, Result{Outcome: Gap, Error: failed.Error(), Fix: fix}))
		case err != nil:
			// It describes itself, and its checks did not come.
			rows = append(rows, fixed(id, answers, Result{Outcome: OK, Detail: described.Version}),
				fixed(id+":checks", "the checks of the extension "+e.Name, Result{Outcome: Gap, Error: err.Error(), Fix: "run `" + e.Command() + " checks` to see why"}))
		default:
			rows = append(rows, fixed(id, answers, Result{Outcome: OK, Detail: described.Version}))
			for _, check := range checks {
				res := Result{Outcome: OK}
				if !check.OK {
					res = Result{Outcome: Gap, Error: orElse(check.Error, "the check did not pass"), Fix: orElse(check.Fix, "ask whoever gave you the extension "+e.Name)}
				}
				rows = append(rows, fixed(e.Name+":"+check.ID, check.Summary, res))
			}
		}
		// The flavor's last sync, from the record. No program is started for it.
		if rec, found, err := extension.ReadRecord(lenient, e.Name); err == nil && found {
			switch {
			case rec.LastError != "":
				kept := "it has given no folder yet"
				if rec.Folder != "" {
					kept = "the folder of " + rec.SyncedAt + " is in use"
				}
				again := "gadfly extension sync"
				if silent {
					again = "mend " + id + " first, then run `gadfly extension sync`"
				}
				rows = append(rows, fixed(id+":flavor", "the flavor of the extension "+e.Name+" is fresh",
					Result{Outcome: Gap, Error: "the refresh of " + rec.TriedAt + " failed: " + rec.LastError + "; " + kept, Fix: again}))
			case rec.Folder != "" && rec.OlderThan(time.Duration(warnDays)*24*time.Hour, now):
				rows = append(rows, fixed(id+":flavor", "the flavor of the extension "+e.Name+" is fresh",
					Result{Outcome: Note, Detail: "last synced " + rec.SyncedAt + ", more than " + strconv.Itoa(warnDays) + " days ago; `gadfly extension sync` asks again"}))
			}
		}
		if slices.Contains(env.Builtins, e.Name) {
			rows = append(rows, fixed(id+":shortcut", "gadfly "+e.Name+" runs the extension",
				Result{Outcome: Note, Detail: "gadfly has a command of that name, so use `gadfly extension run " + e.Name + " <command>`"}))
		}
	}
	return rows
}

// orElse returns a text, or another one where the first has none.
func orElse(text, other string) string {
	if text == "" {
		return other
	}
	return text
}
