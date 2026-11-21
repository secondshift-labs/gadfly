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

func TestCompareNamesACommandAndAFlagThatAreGone(t *testing.T) {
	s := Schema{Commands: []Command{{Command: "status", Flags: []string{"help"}}}}
	want := []string{"orca status --json", "orca agent-context"}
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
