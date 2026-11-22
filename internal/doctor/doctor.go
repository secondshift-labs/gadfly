package doctor

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
)

// ErrUnknownTarget reports a --for value that names no skill and is not the bot.
var ErrUnknownTarget = errors.New("unknown name")

// Run runs the rows that target selects, or every row when target is empty, and prints one line for each: the
// outcome, the id and the summary. A gap is followed by its error and fix lines. It returns how many rows had a
// gap. Its error is a *Fault, which ends the run at the row that met it, or wraps ErrUnknownTarget.
func Run(ctx context.Context, w io.Writer, env Env, target string) (gaps int, err error) {
	return run(ctx, w, env, target, Checks)
}

// CheckTarget returns an error that wraps ErrUnknownTarget for a --for value that is not empty and names
// neither a skill nor the bot.
func CheckTarget(target string) error {
	if target != "" && !slices.Contains(Targets, target) {
		return fmt.Errorf("%w %q for --for; it takes %s", ErrUnknownTarget, target, strings.Join(Targets, ", "))
	}
	return nil
}

// needed reports whether a run for a target holds a row. A run for no target holds every row. The bot runs
// the sweep of the batch skill, so a run for the bot holds each row that the batch skill needs.
func needed(c Check, target string) bool {
	return target == "" || slices.Contains(c.Needs, target) || (target == Bot && slices.Contains(c.Needs, Batch))
}

func run(ctx context.Context, w io.Writer, env Env, target string, checks []Check) (int, error) {
	if err := CheckTarget(target); err != nil {
		return 0, err
	}
	// The registered extensions' rows follow gadfly's own.
	checks = append(slices.Clone(checks), extensionRows(ctx, env)...)
	width := 0
	for _, c := range checks {
		width = max(width, len(c.ID))
	}
	gaps := 0
	env.Target = target
	// held names each row that had a gap or was skipped, so that a row that depends on it is skipped too.
	held := map[string]bool{}
	for _, c := range checks {
		if !needed(c, target) {
			continue
		}
		var res Result
		if c.After != "" && held[c.After] {
			res = Result{Outcome: Skip, Detail: "needs " + c.After}
		} else {
			var err error
			if res, err = c.Probe(ctx, env); err != nil {
				var fault *Fault
				if !errors.As(err, &fault) {
					fault = &Fault{Msg: err.Error()}
				}
				return gaps, &Fault{Msg: "the check " + c.ID + " failed: " + fault.Msg, Fix: fault.Fix}
			}
		}
		summary := c.Summary
		if res.Detail != "" {
			summary += " (" + res.Detail + ")"
		}
		if _, err := fmt.Fprintf(w, "%-4s  %-*s  %s\n", res.Outcome, width, c.ID, summary); err != nil {
			return gaps, err
		}
		switch res.Outcome {
		case Gap:
			gaps++
			held[c.ID] = true
			if _, err := fmt.Fprintf(w, "error: %s\nfix: %s\n", res.Error, res.Fix); err != nil {
				return gaps, err
			}
		case Skip:
			held[c.ID] = true
		}
	}
	return gaps, nil
}
