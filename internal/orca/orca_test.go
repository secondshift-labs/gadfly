package orca

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/secondshift-labs/gadfly/internal/proc"
	"github.com/secondshift-labs/gadfly/internal/testutil/standin"
)

func client() Client { return Client{Run: proc.OS{}} }

func TestStatus(t *testing.T) {
	d := standin.New(t)
	d.Add("orca", standin.Answer{When: []string{"status"}, Stdout: `{"id":"local-status","ok":true,"result":{"app":{"running":true},"runtime":{"state":"ready","reachable":true}}}`})
	got, err := client().Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if want := (Status{AppRunning: true, Reachable: true, State: "ready"}); got != want {
		t.Errorf("status = %+v, want %+v", got, want)
	}
	if calls := d.Calls("orca"); !reflect.DeepEqual(calls, [][]string{{"status", "--json"}}) {
		t.Errorf("calls = %q", calls)
	}
}

func TestStatusOfAStoppedRuntimeIsAnAnswer(t *testing.T) {
	d := standin.New(t)
	d.Add("orca", standin.Answer{Stdout: `{"ok":true,"result":{"app":{"running":false},"runtime":{"state":"stopped","reachable":false}}}`, Status: 1})
	got, err := client().Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got.Reachable || got.AppRunning || got.State != "stopped" {
		t.Errorf("status = %+v", got)
	}
}

func TestAMissingFieldIsNamed(t *testing.T) {
	for stdout, field := range map[string]string{
		`{"ok":true}`:                                    "result",
		`{"result":{"app":{"running":true}}}`:            "result.runtime",
		`{"result":{"runtime":{"state":"ready"}}}`:       "result.runtime.reachable",
		`{"result":{"runtime":{"reachable":"sort of"}}}`: "",
	} {
		d := standin.New(t)
		d.Add("orca", standin.Answer{Stdout: stdout})
		_, err := client().Status(context.Background())
		if err == nil {
			t.Errorf("%s: no error", stdout)
			continue
		}
		if field != "" && !strings.HasSuffix(err.Error(), "has no field "+field) {
			t.Errorf("%s: err = %v, want it to name %s", stdout, err, field)
		}
	}
}

func TestACallThatPrintsNoJSONFails(t *testing.T) {
	d := standin.New(t)
	d.Add("orca", standin.Answer{Stderr: "orca: cannot reach the app\nmore\n", Status: 2})
	_, err := client().Status(context.Background())
	if err == nil || !strings.Contains(err.Error(), "orca status exited with status 2 and printed no JSON: orca: cannot reach the app") {
		t.Errorf("err = %v", err)
	}

	standin.Only(t)
	if _, err := client().Status(context.Background()); !errors.Is(err, proc.ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}

func TestAgentContext(t *testing.T) {
	d := standin.New(t)
	d.Add("orca", standin.Answer{When: []string{"agent-context"}, Stdout: `{"schemaVersion":1,"commandCount":2,"commands":[
		{"command":"status","path":["status"],"flags":["help","json"]},
		{"command":"automations create","path":["automations","create"],"flags":["bot","name"]}]}`})
	got, err := client().AgentContext(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := Schema{Commands: []Command{
		{Command: "status", Flags: []string{"help", "json"}},
		{Command: "automations create", Flags: []string{"bot", "name"}},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("schema = %+v, want %+v", got, want)
	}

	d = standin.New(t)
	d.Add("orca", standin.Answer{Stdout: `{"schemaVersion":2}`})
	if _, err := client().AgentContext(context.Background()); err == nil || !strings.HasSuffix(err.Error(), "has no field commands") {
		t.Errorf("err = %v", err)
	}
}
