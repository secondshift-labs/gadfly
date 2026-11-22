package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/secondshift-labs/gadfly/internal/skills"
	"github.com/secondshift-labs/gadfly/internal/testutil/standin"
)

const (
	loggedIn = `{"hosts":{"github.com":[{"state":"success","active":true,"host":"github.com","login":"octo","scopes":"read:org, repo"}]}}`
	current  = `{"loupeVersion":"0.26.0"}`
)

// feedbackMachine has what `--for gadfly-pr-feedback` asks for. git is the real one.
func feedbackMachine(t *testing.T) *standin.Dir {
	t.Helper()
	d := standin.Only(t, "git", "sh")
	d.Add("gh",
		standin.Answer{When: []string{"--version"}, Stdout: "gh version 2.86.0\n"},
		standin.Answer{When: []string{"auth", "status"}, Stdout: loggedIn},
	)
	return d
}

// prMachine has what `--for gadfly-review-pr` asks for, except loupe.
func prMachine(t *testing.T) *standin.Dir {
	t.Helper()
	d := feedbackMachine(t)
	d.Add("python3", standin.Answer{Stdout: "Python 3.14.0\n"})
	d.Add("jq", standin.Answer{Stdout: "jq-1.8\n"})
	d.Add("bash", standin.Answer{Stdout: "GNU bash, version 5.2\n"})
	return d
}

// doctorExample is the recorded example of the command's output. The guide of the skill gadfly-cli shows the
// same text.
const doctorExample = `ok    git             git runs
ok    python3         python3 runs
ok    jq              jq runs
ok    bash            bash runs
ok    gh              the GitHub CLI runs
ok    gh-login        gh is logged in with the repo and read:org scopes (octo)
gap   loupe           loupe is 0.26.0 or later
error: loupe is not on PATH
fix: gadfly doctor --fix
skip  plugin-version  the gadfly plugin in each harness is at this binary's version (this build is not a release)
ok    settings        the settings can be read and every key is known (no file)
ok    flavor          the flavor in effect can be used (default)
`

func TestDoctorPrintsItsRowsAndExitsOneForAGap(t *testing.T) {
	prMachine(t)
	out, errOut, status := gadfly(t, Deps{}, "doctor", "--for", "gadfly-review-pr")
	if out != doctorExample {
		t.Errorf("output:\n%s\nwant:\n%s", out, doctorExample)
	}
	if status != 1 || errOut != "" {
		t.Errorf("status %d, stderr %q; want 1 and nothing, because the gap is printed with its row", status, errOut)
	}
}

func TestTheGuideShowsTheRecordedExample(t *testing.T) {
	guide, err := skills.Get("gadfly-cli")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(guide.Body, doctorExample) {
		t.Error("the guide gadfly-cli does not hold the recorded example of `gadfly doctor`; change the two together")
	}
}

func TestDoctorExitsZeroWithNoGap(t *testing.T) {
	feedbackMachine(t)
	out, errOut, status := gadfly(t, Deps{}, "doctor", "--for", "gadfly-pr-feedback")
	if status != 0 || errOut != "" {
		t.Errorf("status %d, stderr %q\n%s", status, errOut, out)
	}
	if strings.Contains(out, "loupe") || strings.Contains(out, "orca") {
		t.Errorf("--for gadfly-pr-feedback ran another skill's rows:\n%s", out)
	}
}

func TestDoctorExitsThreeForAProgramThatFails(t *testing.T) {
	d := standin.Only(t, "git", "sh")
	d.Add("gh", standin.Answer{When: []string{"--version"}, Stderr: "dyld: missing library\n", Status: 134})
	_, errOut, status := gadfly(t, Deps{}, "doctor", "--for", "gadfly-pr-feedback")
	if status != 3 || errOut != "error: the check gh failed: `gh --version` exited with status 134\n" {
		t.Errorf("status %d, stderr %q", status, errOut)
	}
}

func TestDoctorRefusesAnotherNameBeforeItFixes(t *testing.T) {
	d := feedbackMachine(t)
	_, errOut, status := gadfly(t, Deps{IsTerminal: func() bool { return true }}, "doctor", "--fix", "--for", "nobody")
	if status != 2 || !strings.HasPrefix(errOut, `error: unknown name "nobody" for --for`) {
		t.Errorf("status %d, stderr %q", status, errOut)
	}
	if calls := d.Calls("gh"); len(calls) != 0 {
		t.Errorf("gh was called before the name was refused: %q", calls)
	}
}

func TestDoctorFixRefusesWithNoTerminal(t *testing.T) {
	feedbackMachine(t)
	out, errOut, status := gadfly(t, Deps{}, "doctor", "--fix")
	want := "error: `gadfly doctor --fix` runs only with a terminal on its input and output\nfix: run `gadfly doctor --fix` yourself in a terminal\n"
	if status != 1 || errOut != want || out != "" {
		t.Errorf("out %q, stderr %q, status %d", out, errOut, status)
	}
}

func TestDoctorFixInstallsLoupeAndRunsTheChecks(t *testing.T) {
	d := prMachine(t)
	// The installer puts a working loupe on PATH, as loupe's own does.
	built := filepath.Join(t.TempDir(), "loupe")
	if err := os.WriteFile(built, []byte("#!/bin/sh\necho '"+current+"'\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	script := "/bin/cp '" + built + "' '" + filepath.Join(d.Path(), "loupe") + "'\n"
	sum := sha256.Sum256([]byte(script))
	files := t.TempDir()
	for name, text := range map[string]string{
		"install.sh":    script,
		"checksums.txt": hex.EncodeToString(sum[:]) + "  install.sh\n",
	} {
		if err := os.WriteFile(filepath.Join(files, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// The sixth argument is the folder after --dir.
	d.Add("gh", standin.Answer{When: []string{"release", "download"}, Run: `/bin/cp '` + files + `'/* "$6"/`})

	out, errOut, status := gadfly(t, Deps{IsTerminal: func() bool { return true }}, "doctor", "--fix", "--for", "gadfly-review-pr")
	want := "running loupe's installer\n" + strings.Replace(doctorExample,
		"gap   loupe           loupe is 0.26.0 or later\nerror: loupe is not on PATH\nfix: gadfly doctor --fix\n",
		"ok    loupe           loupe is 0.26.0 or later (0.26.0)\n", 1)
	if out != want {
		t.Errorf("output:\n%s\nwant:\n%s", out, want)
	}
	if status != 0 || errOut != "" {
		t.Errorf("status %d, stderr %q", status, errOut)
	}
}

func TestDoctorFixKeepsTheFixLineOfABrokenLoupe(t *testing.T) {
	d := feedbackMachine(t)
	// A stale entry on PATH: it runs and names no version.
	d.Add("loupe", standin.Answer{Stdout: "", Status: 1})
	_, errOut, status := gadfly(t, Deps{IsTerminal: func() bool { return true }}, "doctor", "--fix")
	want := "error: `loupe --version --json` printed no version (status 1)\nfix: run `which -a loupe` and remove the stale entry ahead of loupe 0.26.0 or later on PATH\n"
	if status != 3 || errOut != want {
		t.Errorf("status %d, stderr %q, want 3 and %q", status, errOut, want)
	}
}

func TestDoctorFixReportsARefusal(t *testing.T) {
	d := feedbackMachine(t)
	d.Add("loupe", standin.Answer{Stdout: `{"loupeVersion":"0.12.0"}`})
	_, errOut, status := gadfly(t, Deps{IsTerminal: func() bool { return true }}, "doctor", "--fix")
	if status != 1 || errOut != "error: loupe 0.12.0 is older than 0.26.0\nfix: loupe update\n" {
		t.Errorf("status %d, stderr %q", status, errOut)
	}
}
