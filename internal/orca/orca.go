// Package orca holds every call that gadfly makes to Orca's command-line program.
package orca

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/secondshift-labs/gadfly/internal/proc"
)

// Client makes orca calls through a Runner.
type Client struct {
	Run proc.Runner
}

// Status is what `orca status --json` says about the application and its runtime.
type Status struct {
	AppRunning bool
	// Reachable says that the runtime answers calls, which every other Orca command needs.
	Reachable bool
	State     string
}

// Status reads `orca status --json`.
func (c Client) Status(ctx context.Context) (Status, error) {
	var answer struct {
		Result *struct {
			App *struct {
				Running *bool `json:"running"`
			} `json:"app"`
			Runtime *struct {
				State     string `json:"state"`
				Reachable *bool  `json:"reachable"`
			} `json:"runtime"`
		} `json:"result"`
	}
	if err := c.call(ctx, &answer, "status"); err != nil {
		return Status{}, err
	}
	switch {
	case answer.Result == nil:
		return Status{}, missing("status", "result")
	case answer.Result.Runtime == nil:
		return Status{}, missing("status", "result.runtime")
	case answer.Result.Runtime.Reachable == nil:
		return Status{}, missing("status", "result.runtime.reachable")
	}
	s := Status{Reachable: *answer.Result.Runtime.Reachable, State: answer.Result.Runtime.State}
	if app := answer.Result.App; app != nil && app.Running != nil {
		s.AppRunning = *app.Running
	}
	return s, nil
}

// Schema is Orca's own list of its commands, which `orca agent-context --json` prints.
type Schema struct {
	Commands []Command
}

// Command is one entry of the schema. Command holds the full name, such as "automations create".
type Command struct {
	Command string   `json:"command"`
	Flags   []string `json:"flags"`
}

// AgentContext reads `orca agent-context --json`. Orca answers it without a running application.
func (c Client) AgentContext(ctx context.Context) (Schema, error) {
	var answer struct {
		Commands *[]Command `json:"commands"`
	}
	// This command prints the schema itself, with no result wrapper.
	if err := c.call(ctx, &answer, "agent-context"); err != nil {
		return Schema{}, err
	}
	if answer.Commands == nil {
		return Schema{}, missing("agent-context", "commands")
	}
	return Schema{Commands: *answer.Commands}, nil
}

// call runs one orca command with --json and decodes what it printed. Orca prints JSON for a refusal too, so the
// exit status alone is not an error when the output decodes.
func (c Client) call(ctx context.Context, into any, args ...string) error {
	name := "orca " + strings.Join(args, " ")
	res, err := c.Run.Capture(ctx, proc.Cmd{Name: "orca", Args: append(args, "--json")})
	if err != nil {
		return err
	}
	if err := json.Unmarshal(res.Stdout, into); err != nil {
		detail := strings.TrimSpace(string(res.Stderr))
		if detail == "" {
			detail = err.Error()
		}
		return fmt.Errorf("%s exited with status %d and printed no JSON: %s", name, res.Status, firstLine(detail))
	}
	return nil
}

func missing(command, field string) error {
	return fmt.Errorf("the answer of orca %s has no field %s", command, field)
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}
