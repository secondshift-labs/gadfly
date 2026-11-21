package loupe

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/secondshift-labs/gadfly/internal/proc"
	"github.com/secondshift-labs/gadfly/internal/testutil/standin"
)

func client() Client { return Client{Run: proc.OS{}} }

func TestVersion(t *testing.T) {
	d := standin.New(t)
	d.Add("loupe", standin.Answer{When: []string{"--version", "--json"}, Stdout: `{"loupe":1,"ok":true,"result":{},"loupeVersion":"0.26.0"}`})
	got, err := client().Version(context.Background())
	if err != nil || got != "0.26.0" {
		t.Fatalf("version = %q, err = %v", got, err)
	}
	if calls := d.Calls("loupe"); !reflect.DeepEqual(calls, [][]string{{"--version", "--json"}}) {
		t.Errorf("calls = %q", calls)
	}
}

func TestVersionOfABrokenOrMissingLoupe(t *testing.T) {
	for name, a := range map[string]standin.Answer{
		"prints nothing": {Status: 1},
		"prints text":    {Stdout: "loupe 0.26.0\n"},
		"no version key": {Stdout: `{"loupe":1}`},
	} {
		t.Run(name, func(t *testing.T) {
			d := standin.New(t)
			d.Add("loupe", a)
			_, err := client().Version(context.Background())
			if err == nil || !strings.Contains(err.Error(), "printed no version") {
				t.Errorf("err = %v", err)
			}
		})
	}
	// A version that came with a failing status still counts, as the batch script reads it.
	d := standin.New(t)
	d.Add("loupe", standin.Answer{Stdout: `{"loupeVersion":"dev"}`, Status: 1})
	if got, err := client().Version(context.Background()); err != nil || got != Dev {
		t.Errorf("version = %q, err = %v", got, err)
	}

	standin.Only(t)
	if _, err := client().Version(context.Background()); !errors.Is(err, proc.ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}

func TestAtLeast(t *testing.T) {
	for _, c := range []struct {
		version string
		want    bool
	}{
		{"0.26.0", true},
		{"v0.26.0", true},
		{"0.26.1", true},
		{"0.27.0", true},
		{"1.0.0", true},
		{"0.25.9", false},
		{"0.12.0", false},
		{"0.6.0", false},
		{"0.26.0-rc1", true},
		{Dev, true},
	} {
		got, err := AtLeast(c.version, MinVersion)
		if err != nil {
			t.Errorf("%s: %v", c.version, err)
		}
		if got != c.want {
			t.Errorf("AtLeast(%s) = %v, want %v", c.version, got, c.want)
		}
	}
	for _, bad := range []string{"", "0.26", "latest", "x.y.z"} {
		if _, err := AtLeast(bad, MinVersion); err == nil {
			t.Errorf("%q: no error", bad)
		}
	}
}

func TestMinVersionIsThreeNumbers(t *testing.T) {
	if _, err := numbers(MinVersion); err != nil {
		t.Fatal(err)
	}
}

func TestManaged(t *testing.T) {
	d := standin.New(t)
	d.Add("loupe", standin.Answer{})
	for _, c := range []struct {
		resolved string
		managed  bool
		command  string
	}{
		{"/home/u/.local/bin/loupe", false, ""},
		{"/home/u/.local/share/mise/installs/github-secondshift-labs-loupe/0.26.0/loupe", true, "mise use -g github:secondshift-labs/loupe@latest"},
		{"/data/tools/github-secondshift-labs-loupe/0.26.0/loupe", true, "mise use -g github:secondshift-labs/loupe@latest"},
		{"/data/tools/github-eriksaulnier-loupe/0.5.0/loupe", true, "mise unuse -g github:eriksaulnier/loupe, then mise use -g github:secondshift-labs/loupe@latest"},
		// A mise shim is a link to mise itself.
		{"/home/u/.local/bin/mise", true, "mise use -g github:secondshift-labs/loupe@latest"},
		{"/home/u/.local/bin/promise", false, ""},
	} {
		cl := Client{Run: proc.OS{}, EvalSymlinks: func(string) (string, error) { return c.resolved, nil }}
		managed, path, command, err := cl.Managed()
		if err != nil {
			t.Fatal(err)
		}
		if managed != c.managed || path != c.resolved || command != c.command {
			t.Errorf("%s: managed %v, path %q, command %q", c.resolved, managed, path, command)
		}
	}
}

func TestManagedResolvesALink(t *testing.T) {
	// The loupe on PATH is a link into a folder that mise would own.
	real := filepath.Join(t.TempDir(), "mise", "installs", "loupe", "0.26.0")
	if err := os.MkdirAll(real, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(real, "loupe"), []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	d := standin.Only(t)
	if err := os.Symlink(filepath.Join(real, "loupe"), filepath.Join(d.Path(), "loupe")); err != nil {
		t.Fatal(err)
	}
	managed, _, _, err := client().Managed()
	if err != nil {
		t.Fatal(err)
	}
	if !managed {
		t.Error("a loupe linked from mise's installs folder is not reported as managed")
	}

	standin.Only(t)
	if _, _, _, err := client().Managed(); !errors.Is(err, proc.ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}
