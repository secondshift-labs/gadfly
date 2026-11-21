package settings

import "testing"

// vars makes an Env from a map of variables and a home folder.
func vars(home string, set map[string]string) Env {
	return Env{Home: home, Lookup: func(name string) (string, bool) {
		v, ok := set[name]
		return v, ok
	}}
}

func TestTheFoldersFollowTheXDGVariables(t *testing.T) {
	plain := vars("/home/u", nil)
	if got := ConfigDir(plain); got != "/home/u/.config/gadfly" {
		t.Errorf("ConfigDir = %q", got)
	}
	if got := StateDir(plain); got != "/home/u/.local/state/gadfly" {
		t.Errorf("StateDir = %q", got)
	}
	if got := FilePath(plain); got != "/home/u/.config/gadfly/settings.json" {
		t.Errorf("FilePath = %q", got)
	}

	moved := vars("/home/u", map[string]string{"XDG_CONFIG_HOME": "/cfg", "XDG_STATE_HOME": "/state"})
	if got := FilePath(moved); got != "/cfg/gadfly/settings.json" {
		t.Errorf("FilePath = %q", got)
	}
	if got := StateDir(moved); got != "/state/gadfly" {
		t.Errorf("StateDir = %q", got)
	}

	// A variable that is set and empty counts as not set.
	empty := vars("/home/u", map[string]string{"XDG_CONFIG_HOME": "", "XDG_STATE_HOME": ""})
	if got := ConfigDir(empty); got != "/home/u/.config/gadfly" {
		t.Errorf("ConfigDir with an empty variable = %q", got)
	}
	if got := StateDir(Env{Home: "/home/u"}); got != "/home/u/.local/state/gadfly" {
		t.Errorf("StateDir with no Lookup = %q", got)
	}
}

func TestExpandHome(t *testing.T) {
	for in, want := range map[string]string{
		"~":            "/home/u",
		"~/orca/x":     "/home/u/orca/x",
		"/abs/path":    "/abs/path",
		"relative/dir": "relative/dir",
		"~other/x":     "~other/x",
		"":             "",
	} {
		if got := ExpandHome(in, "/home/u"); got != want {
			t.Errorf("ExpandHome(%q) = %q, want %q", in, got, want)
		}
	}
}
