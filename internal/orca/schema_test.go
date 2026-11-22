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
	for _, bot := range []bool{false, true} {
		if gone := Compare(s, bot); gone != nil {
			t.Errorf("for the bot %v: gone = %q, want none", bot, gone)
		}
	}
}

func TestCompareKeepsWhatOnlyTheBotUsesApart(t *testing.T) {
	// An Orca from before bots: it has each command that a batch uses, and none that only the bot uses.
	var s Schema
	var bots []string
	for _, u := range Uses {
		if u.Bot {
			bots = append(bots, "orca "+u.Command)
			continue
		}
		s.Commands = append(s.Commands, Command{Command: u.Command, Flags: u.Flags})
	}
	if gone := Compare(s, false); gone != nil {
		t.Errorf("of what a batch uses, gone = %q, want none", gone)
	}
	if gone := Compare(s, true); !reflect.DeepEqual(gone, bots) || len(bots) == 0 {
		t.Errorf("of what the bot uses, gone = %q, want %q", gone, bots)
	}
	// The bot's own commands are the ones that no batch command calls.
	for _, command := range []string{"bot list", "repo add", "automations list", "automations create", "automations edit", "automations runs", "orchestration worker-start"} {
		if use, known := find(command); !known || !use.Bot {
			t.Errorf("%s is not marked as the bot's", command)
		}
	}
	for _, command := range []string{"status", "agent-context", "repo list", "worktree ps", "terminal list"} {
		if use, known := find(command); !known || use.Bot {
			t.Errorf("%s is marked as the bot's, and a batch calls it", command)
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
	if gone := Compare(s, false); !reflect.DeepEqual(gone, want) {
		t.Errorf("gone = %q, want %q", gone, want)
	}
	if gone := Compare(s, true); gone != nil {
		t.Errorf("of what the bot uses, gone = %q, want none", gone)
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
