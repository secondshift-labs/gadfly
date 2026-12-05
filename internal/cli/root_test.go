package cli

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	shipped "github.com/secondshift-labs/gadfly"
	"github.com/secondshift-labs/gadfly/internal/proc"
)

// gadfly runs the command line in a test and returns what it printed and its status.
func gadfly(t *testing.T, deps Deps, args ...string) (stdout, stderr string, status int) {
	t.Helper()
	var out, errOut bytes.Buffer
	deps.Stdin = strings.NewReader("")
	deps.Stdout, deps.Stderr = &out, &errOut
	if deps.Run == nil {
		deps.Run = guarded{t: t}
	}
	if deps.IsTerminal == nil {
		deps.IsTerminal = func() bool { return false }
	}
	if deps.Home == "" {
		// A home folder of its own, so that no test reads the settings of the person who runs it.
		deps.Home = t.TempDir()
	}
	status = Execute(deps, args)
	return out.String(), errOut.String(), status
}

// guarded is the runner of a test that names none. It starts real processes, and none in the background. A
// command that acts as a release and finds a newer one would start the binary that runs with `update`, and
// in a test that binary is the test's own, which would run every test again.
type guarded struct {
	proc.OS
	t *testing.T
}

func (g guarded) Detach(c proc.Cmd, _ string) error {
	g.t.Helper()
	g.t.Errorf("the test started %s %q in the background; give it a runner that records the start", c.Name, c.Args)
	return errors.New("a test starts no process in the background")
}

func TestVersion(t *testing.T) {
	out, errOut, status := gadfly(t, Deps{}, "--version")
	if out != "gadfly dev\n" || errOut != "" || status != 0 {
		t.Errorf("a build that sets no version: out %q, stderr %q, status %d", out, errOut, status)
	}
	out, _, status = gadfly(t, Deps{Version: "3.2.0"}, "--version")
	if out != "gadfly 3.2.0\n" || status != 0 {
		t.Errorf("a release: out %q, status %d", out, status)
	}
}

func TestNoCommandPrintsTheHelp(t *testing.T) {
	out, errOut, status := gadfly(t, Deps{})
	if status != 0 || errOut != "" {
		t.Errorf("status %d, stderr %q", status, errOut)
	}
	for _, want := range []string{"The command-line program of the gadfly review skills", "doctor", "--version"} {
		if !strings.Contains(out, want) {
			t.Errorf("the help lacks %q:\n%s", want, out)
		}
	}
	help, _, _ := gadfly(t, Deps{}, "--help")
	if help != out {
		t.Error("--help prints something other than a bare gadfly does")
	}
}

func TestWrongArgumentsExitTwo(t *testing.T) {
	for args, want := range map[string]string{
		"bogus":         `error: unknown command "bogus" for "gadfly"` + "\n",
		"--nope":        "error: unknown flag: --nope\n",
		"doctor --nope": "error: unknown flag: --nope\n",
		"doctor extra":  `error: unknown command "extra" for "gadfly doctor"` + "\n",
	} {
		out, errOut, status := gadfly(t, Deps{}, strings.Fields(args)...)
		if status != 2 || errOut != want || out != "" {
			t.Errorf("gadfly %s: out %q, stderr %q, status %d", args, out, errOut, status)
		}
	}
}

func TestRunGivesEveryErrorAKind(t *testing.T) {
	plain := run(func(*cobra.Command, []string) error { return errors.New("it broke") })(nil, nil)
	var e *Error
	if !errors.As(plain, &e) || e.Kind != Fault || e.Msg != "it broke" {
		t.Errorf("an error with no kind became %#v, want a fault", plain)
	}
	kept := run(func(*cobra.Command, []string) error { return usage("wrong") })(nil, nil)
	if !errors.As(kept, &e) || e.Kind != Usage {
		t.Errorf("a usage error became %#v", kept)
	}
	if err := run(func(*cobra.Command, []string) error { return nil })(nil, nil); err != nil {
		t.Errorf("no error became %v", err)
	}
}

func TestDepsPreferTheirOwnVersions(t *testing.T) {
	if got := (Deps{}).version(); got != version {
		t.Errorf("version() = %q, want the stamped %q", got, version)
	}
	if got := (Deps{Version: "1.2.3", PluginVersion: "1.2.3"}).pluginVersion(); got != "1.2.3" {
		t.Errorf("pluginVersion() = %q", got)
	}
	// A build that stamped no plugin version reads it from the package.json that the binary carries.
	want := pluginVersion
	if want == "" {
		want = shipped.PluginVersion()
	}
	if got := (Deps{}).pluginVersion(); got != want || got == "" {
		t.Errorf("pluginVersion() = %q, want %q", got, want)
	}
}
