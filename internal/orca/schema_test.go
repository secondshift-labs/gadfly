package orca

import (
	"reflect"
	"testing"
)

func TestCompareFindsNothingInASchemaThatHasEveryUse(t *testing.T) {
	var s Schema
	for _, u := range Uses {
		s.Commands = append(s.Commands, Command{Command: u.Command, Flags: append([]string{"help"}, u.Flags...)})
	}
	if gone := Compare(s); gone != nil {
		t.Errorf("gone = %q, want none", gone)
	}
}

func TestUsesHoldsNoCommandOfTheBot(t *testing.T) {
	// The Orca bot that runs the sweep moved to orca-bots, which checks the commands that it uses itself.
	for _, command := range []string{"bot list", "repo add", "automations list", "automations create", "automations edit", "automations runs", "orchestration worker-start"} {
		if _, known := find(command); known {
			t.Errorf("Uses holds %s, which only the bot used", command)
		}
	}
}

func TestCompareNamesACommandAndAFlagThatAreGone(t *testing.T) {
	// A schema that has every use, but for one flag of one command, one command, and one flag of another.
	var s Schema
	for _, u := range Uses {
		flags := append([]string{"help"}, u.Flags...)
		switch u.Command {
		case "status":
			flags = []string{"help"}
		case "agent-context":
			continue
		case "worktree rm":
			flags = []string{"help", "worktree", "json"}
		}
		s.Commands = append(s.Commands, Command{Command: u.Command, Flags: flags})
	}
	want := []string{"orca status --json", "orca agent-context", "orca worktree rm --force"}
	if gone := Compare(s); !reflect.DeepEqual(gone, want) {
		t.Errorf("gone = %q, want %q", gone, want)
	}
}

func TestEveryUseNamesACommand(t *testing.T) {
	seen := map[string]bool{}
	for _, u := range Uses {
		if u.Command == "" {
			t.Error("a use with no command")
		}
		if seen[u.Command] {
			t.Errorf("%s is listed twice", u.Command)
		}
		seen[u.Command] = true
	}
}
