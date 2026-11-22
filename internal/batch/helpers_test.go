package batch

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/secondshift-labs/gadfly/internal/proc"
	"github.com/secondshift-labs/gadfly/internal/settings"
	"github.com/secondshift-labs/gadfly/internal/testutil/standin"
)

// The helpers that the tests of the verbs share. A test of one verb that needs more writes it in its own file,
// under a name that starts with the verb's name.

// box is the machine of one test: a home folder, a state folder and a plan folder that are all temporary,
// stand-ins as the whole of PATH beside the real programs that the test keeps, a clock that the test moves,
// and what a verb printed.
type box struct {
	t *testing.T
	// Env is what the verb under test is given. A test may change a field before it runs a verb.
	Env Env
	// Stand holds the stand-ins. A program with no stand-in, and that the test did not keep, is missing.
	Stand *standin.Dir
	// Out and Err hold what the verbs printed.
	Out *bytes.Buffer
	Err *bytes.Buffer
	// Vars holds the variables that the verbs and the settings see.
	Vars map[string]string
	// Now is the clock. Sleep moves it, and Slept holds each wait that a verb asked for.
	Now   time.Time
	Slept []time.Duration
}

// newBox makes the machine. git and sh are always real. keep names the other real programs that stay
// reachable, such as zsh or lsof. A program of keep that this machine lacks fails the test: a test that can
// do without one asks have first.
func newBox(t *testing.T, keep ...string) *box {
	t.Helper()
	stand := standin.Only(t, append([]string{"git", "sh"}, keep...)...)
	b := &box{
		t:     t,
		Stand: stand,
		Out:   &bytes.Buffer{},
		Err:   &bytes.Buffer{},
		Vars:  map[string]string{"XDG_STATE_HOME": t.TempDir()},
		Now:   time.Date(2026, 8, 28, 12, 0, 0, 0, time.UTC),
	}
	b.Env = Env{
		Run: proc.OS{},
		Settings: settings.Env{Home: t.TempDir(), Lookup: func(name string) (string, bool) {
			v, set := b.Vars[name]
			return v, set
		}},
		Stdout:        b.Out,
		Stderr:        b.Err,
		Dir:           t.TempDir(),
		Version:       "9.9.9",
		PluginVersion: "9.9.9",
		Executable:    "gadfly",
		Environ: func() []string {
			list := []string{"PATH=" + os.Getenv("PATH")}
			for name, value := range b.Vars {
				list = append(list, name+"="+value)
			}
			return list
		},
		Now: func() time.Time { return b.Now },
		Sleep: func(d time.Duration) {
			b.Slept = append(b.Slept, d)
			b.Now = b.Now.Add(d)
		},
		PlanDir: t.TempDir(),
	}
	return b
}

// have reports whether the real program is on this machine. A test asks before newBox, which replaces PATH.
func have(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

// run runs one verb with its arguments, as `gadfly batch` does, and returns the exit status.
func (b *box) run(args ...string) int {
	b.t.Helper()
	return Main(context.Background(), b.Env, args)
}

// stateDir is the folder of the sweep's state on this machine.
func (b *box) stateDir() string { return settings.BatchStateDir(b.Env.Settings) }

// reset empties what the verbs printed, between two runs of one test.
func (b *box) reset() {
	b.Out.Reset()
	b.Err.Reset()
}

// git runs the real git in a folder and returns what it printed, without the space around it. A git that
// fails stops the test.
func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	// A commit needs a name, and no setting of the person who runs the test may reach it.
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=Octo", "GIT_AUTHOR_EMAIL=octo@example.com",
		"GIT_COMMITTER_NAME=Octo", "GIT_COMMITTER_EMAIL=octo@example.com",
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s in %s: %v\n%s", strings.Join(args, " "), dir, err, out)
	}
	return strings.TrimSpace(string(out))
}

// gitRepo makes a repository in a new folder below dir, with one commit on main and an origin remote at the
// URL. It returns the repository's folder, with its links resolved, which is how git names it.
func gitRepo(t *testing.T, dir, name, origin string) string {
	t.Helper()
	root := filepath.Join(dir, name)
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	git(t, root, "init", "-q", "-b", "main")
	writeFile(t, filepath.Join(root, "README.md"), "# "+name+"\n")
	git(t, root, "add", "README.md")
	git(t, root, "commit", "-q", "-m", "first")
	if origin != "" {
		git(t, root, "remote", "add", "origin", origin)
	}
	real, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	return real
}

// writeFile writes a file, and makes its folder when that is missing.
func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// readFile returns a file's text. A file that cannot be read stops the test.
func readFile(t *testing.T, path string) string {
	t.Helper()
	text, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

// failureOf requires a *Failure and returns its line.
func failureOf(t *testing.T, err error) string {
	t.Helper()
	var f *Failure
	if !errors.As(err, &f) {
		t.Fatalf("err = %v, want a failure of the batch", err)
	}
	return f.Msg
}

// orcaOK is the text of an answer of Orca that holds a result.
func orcaOK(result string) string { return `{"ok":true,"result":` + result + `}` + "\n" }

// orcaRefusal is the text of an answer of Orca that refuses a call, with a code and a message.
func orcaRefusal(code, message string) string {
	return `{"ok":false,"error":{"code":"` + code + `","message":"` + message + `"}}` + "\n"
}

// verbs returns the value that every verb is a method of, for a test that calls one part of a verb.
func (b *box) verbs() *run {
	b.t.Helper()
	s, cfg, err := loadConfig(b.Env.Settings)
	if err != nil {
		b.t.Fatal(err)
	}
	return &run{ctx: context.Background(), e: b.Env, cfg: cfg, settings: s, clones: map[string]string{}}
}

// flavorAt makes a folder a flavor that the box's gadfly can use: it writes the top file, with a name and the
// major version of the box's plugin.
func flavorAt(t *testing.T, dir, name string) string {
	t.Helper()
	writeFile(t, filepath.Join(dir, "gadfly-flavor.md"), "---\nname: "+name+"\nsupports: 9\n---\n\n# "+name+"\n")
	return dir
}
