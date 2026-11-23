package cli

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/secondshift-labs/gadfly/internal/settings"
	"github.com/secondshift-labs/gadfly/internal/testutil/standin"
)

// updateMachine is a home folder with a gadfly of one version installed, and a stand-in gh whose latest
// release is another.
func updateMachine(t *testing.T, running, latest string) (Deps, *standin.Dir, string) {
	t.Helper()
	d := standin.Only(t)
	deps := settingsMachine(t, "", nil)
	target := filepath.Join(deps.Home, "bin", "gadfly")
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("#!/bin/sh\necho 'gadfly "+running+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	deps.Version, deps.GOOS, deps.GOARCH = running, "linux", "amd64"
	deps.Executable = func() (string, error) { return target, nil }
	if latest != "" {
		d.Add("gh", standin.Answer{When: []string{"release", "view"}, Stdout: `{"tagName":"v` + latest + `"}`})
	}
	return deps, d, target
}

// publishRelease gives the stand-in gh a release to download, whose binary prints its version, answers the
// precheck with 1, and leaves a marker and exits with the status finish when it is started to finish.
func publishRelease(t *testing.T, d *standin.Dir, version, marker string, finish int) {
	t.Helper()
	text := "#!/bin/sh\ncase \"$1 $2\" in\n\"--version \") echo 'gadfly " + version + "' ;;\n\"update --check\") exit 1 ;;\n\"update --finish\") echo 'pi: installed the plugin at v" + version + "'; echo done > '" + marker + "'; exit " + strconv.Itoa(finish) + " ;;\nesac\n"
	var archive bytes.Buffer
	gz := gzip.NewWriter(&archive)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: "gadfly", Mode: 0o755, Size: int64(len(text)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write([]byte(text)); err != nil {
		t.Fatal(err)
	}
	_ = tw.Close()
	_ = gz.Close()
	files := t.TempDir()
	name := "gadfly_" + version + "_linux_amd64.tar.gz"
	sum := sha256.Sum256(archive.Bytes())
	for file, body := range map[string][]byte{name: archive.Bytes(), "checksums.txt": []byte(hex.EncodeToString(sum[:]) + "  " + name + "\n")} {
		if err := os.WriteFile(filepath.Join(files, file), body, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	d.Add("gh",
		standin.Answer{When: []string{"release", "download"}, Run: `/bin/cp '` + files + `'/* "$7"/`},
		standin.Answer{When: []string{"api"}, Stderr: "gh: Not Found (HTTP 404)\n", Status: 1},
	)
}

func TestUpdateCheckIsThePrecheck(t *testing.T) {
	// A newer release: the run goes ahead.
	deps, _, _ := updateMachine(t, "3.4.0", "3.5.0")
	if out, errOut, status := gadfly(t, deps, "update", "--check"); status != 0 || out != "" || errOut != "" {
		t.Errorf("a newer release: out %q, stderr %q, status %d", out, errOut, status)
	}
	// Nothing newer: the run is skipped, with no line.
	deps, _, _ = updateMachine(t, "3.5.0", "3.5.0")
	if out, errOut, status := gadfly(t, deps, "update", "--check"); status != 1 || out != "" || errOut != "" {
		t.Errorf("nothing newer: out %q, stderr %q, status %d", out, errOut, status)
	}
	// A build from a clone has no release to install over.
	deps, d, _ := updateMachine(t, "v3.4.0-3-gabc1234", "3.5.0")
	if _, _, status := gadfly(t, deps, "update", "--check"); status != 1 {
		t.Errorf("a build from a clone: status %d", status)
	}
	if calls := d.Calls("gh"); len(calls) != 0 {
		t.Errorf("gh was called for a build from a clone: %q", calls)
	}
}

func TestUpdateCheckNeverSkipsARunOnAnError(t *testing.T) {
	// A settings file that cannot be read.
	deps, _, _ := updateMachine(t, "3.4.0", "3.5.0")
	path := settings.FilePath(deps.settingsEnv())
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"update": `), 0o644); err != nil {
		t.Fatal(err)
	}
	out, errOut, status := gadfly(t, deps, "update", "--check")
	if status != 0 || out != "" || !strings.HasPrefix(errOut, "error: the settings file ") {
		t.Errorf("out %q, stderr %q, status %d; want the error and status 0", out, errOut, status)
	}
	// A call to GitHub that fails.
	deps, d, _ := updateMachine(t, "3.4.0", "")
	d.Add("gh", standin.Answer{Stderr: "HTTP 503\n", Status: 1})
	if _, errOut, status = gadfly(t, deps, "update", "--check"); status != 0 || !strings.Contains(errOut, "HTTP 503") {
		t.Errorf("stderr %q, status %d", errOut, status)
	}
	// A call to GitHub that hangs. The precheck gives up after the seconds that the setting gives, well
	// inside the time that Orca gives a precheck, and lets the run go ahead.
	deps, d, _ = updateMachine(t, "3.4.0", "")
	path = settings.FilePath(deps.settingsEnv())
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"update": {"checkSeconds": 1}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	d.Add("gh", standin.Answer{Run: "/bin/sleep 20"})
	started := time.Now()
	if _, errOut, status = gadfly(t, deps, "update", "--check"); status != 0 || !strings.HasPrefix(errOut, "error: ") {
		t.Errorf("a gh that hangs: stderr %q, status %d", errOut, status)
	}
	if took := time.Since(started); took > 10*time.Second {
		t.Errorf("the precheck took %s, and the setting gives it one second", took)
	}
}

func TestUpdateInstallsARelease(t *testing.T) {
	deps, d, target := updateMachine(t, "3.4.0", "3.5.0")
	marker := filepath.Join(deps.Home, "finished")
	publishRelease(t, d, "3.5.0", marker, 0)
	out, errOut, status := gadfly(t, deps, "update")
	if status != 0 || errOut != "" {
		t.Fatalf("status %d, stderr %q\n%s", status, errOut, out)
	}
	for _, want := range []string{"v3.5.0 has no attestation\n", "installed gadfly 3.5.0 over 3.4.0", "updated gadfly from 3.4.0 to 3.5.0\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("the output lacks %q:\n%s", want, out)
		}
	}
	if b, _ := os.ReadFile(target); !strings.Contains(string(b), "gadfly 3.5.0") {
		t.Error("the new binary is not in place")
	}
	// The new binary did the steps that follow.
	if _, err := os.Stat(marker); err != nil {
		t.Errorf("the new binary was not started to finish: %v", err)
	}
}

func TestUpdateKeepsTheBinaryWhenTheStepsThatFollowFail(t *testing.T) {
	// The new binary is started to finish, and a harness's plugin fails there: status 1. A fault there is a
	// fault here. The binary stays in both cases.
	// A status above 128 is the one of a binary that a signal ended, such as an interrupt from the keyboard.
	// That binary said nothing of it, so this one does, and names the command that does the steps again.
	stopped := "error: the new binary was stopped by a signal (status 130) before it finished the steps that follow: run `gadfly update` again, which does them\n"
	for finish, want := range map[int]int{1: 1, 3: 3, 130: 3} {
		deps, d, target := updateMachine(t, "3.4.0", "3.5.0")
		marker := filepath.Join(deps.Home, "finished")
		publishRelease(t, d, "3.5.0", marker, finish)
		out, errOut, status := gadfly(t, deps, "update")
		said := ""
		if finish > 128 {
			said = stopped
		}
		if status != want || errOut != said {
			t.Errorf("the new binary's finish exits %d: status %d, want %d; stderr %q, want %q\n%s", finish, status, want, errOut, said, out)
		}
		if !strings.Contains(out, "installed gadfly 3.5.0 over 3.4.0") {
			t.Errorf("the output does not say that the binary was installed:\n%s", out)
		}
		if b, _ := os.ReadFile(target); !strings.Contains(string(b), "gadfly 3.5.0") {
			t.Error("the new binary is not in place")
		}
		if _, err := os.Stat(marker); err != nil {
			t.Errorf("the new binary was not started to finish: %v", err)
		}
	}
}

func TestUpdateLeavesThePluginsToAnUpdateThatGotThereFirst(t *testing.T) {
	// This process is 3.4.0, and the binary at its path already says 3.5.0: another update replaced it.
	deps, d, target := updateMachine(t, "3.4.0", "3.5.0")
	if err := os.WriteFile(target, []byte("#!/bin/sh\necho 'gadfly 3.5.0'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	d.Add("pi", standin.Answer{When: []string{"list"}, Stdout: "  npm:pi-subagents\n  git:github.com/secondshift-labs/gadfly@v3.5.0\n"}, standin.Answer{})
	out, errOut, status := gadfly(t, deps, "update")
	if out != "another update replaced gadfly while this one waited for the lock; nothing was installed\n" || errOut != "" || status != 0 {
		t.Errorf("out %q, stderr %q, status %d", out, errOut, status)
	}
	// The older binary does not put the plugin back at its own version.
	if calls := d.Calls("pi"); len(calls) != 0 {
		t.Errorf("pi was called: %q", calls)
	}
	for _, call := range d.Calls("gh") {
		if len(call) > 1 && call[1] == "download" {
			t.Error("the release was downloaded")
		}
	}
}

func TestUpdateWithNothingNewerBringsThePluginUpToDate(t *testing.T) {
	deps, d, target := updateMachine(t, "3.5.0", "3.5.0")
	d.Add("pi", standin.Answer{When: []string{"list"}, Stdout: "  npm:pi-subagents\n  git:github.com/secondshift-labs/gadfly@v3.4.0\n"}, standin.Answer{})
	before, _ := os.ReadFile(target)
	out, errOut, status := gadfly(t, deps, "update")
	want := "pi: installed the plugin at v3.5.0\nrestart running sessions to load the plugin\ngadfly 3.5.0 is the release for this machine; no binary was installed\n"
	if out != want || errOut != "" || status != 0 {
		t.Errorf("out %q, stderr %q, status %d", out, errOut, status)
	}
	if after, _ := os.ReadFile(target); string(after) != string(before) {
		t.Error("the binary changed")
	}
}

func TestUpdatePluginsExitsOneForAHarnessThatFails(t *testing.T) {
	deps, d, target := updateMachine(t, "3.5.0", "")
	d.Add("pi",
		standin.Answer{When: []string{"list"}, Stdout: "  npm:pi-subagents\n"},
		standin.Answer{When: []string{"install"}, Stderr: "could not clone\n", Status: 1},
	)
	before, _ := os.ReadFile(target)
	for _, flag := range []string{"--plugins", "--finish"} {
		out, errOut, status := gadfly(t, deps, "update", flag)
		want := "pi: the plugin was not installed: `pi install git:github.com/secondshift-labs/gadfly@v3.5.0` exited with status 1: could not clone\n"
		if out != want || errOut != "" || status != 1 {
			t.Errorf("%s: out %q, stderr %q, status %d", flag, out, errOut, status)
		}
	}
	// It downloads no binary, and the binary stays.
	for _, call := range d.Calls("gh") {
		t.Errorf("gh was called: %q", call)
	}
	if after, _ := os.ReadFile(target); string(after) != string(before) {
		t.Error("the binary changed")
	}
}

func TestUpdateRefusesABuildFromAClone(t *testing.T) {
	deps, _, _ := updateMachine(t, "v3.4.0-3-gabc1234", "3.5.0")
	for _, args := range [][]string{{"update"}, {"update", "--plugins"}} {
		out, errOut, status := gadfly(t, deps, args...)
		if status != 1 || out != "" || !strings.Contains(errOut, "is a build from a clone") ||
			!strings.Contains(errOut, "fix: gh release download --repo github.com/secondshift-labs/gadfly --pattern install.sh --output - | sh\n") {
			t.Errorf("gadfly %s: out %q, stderr %q, status %d", strings.Join(args, " "), out, errOut, status)
		}
	}
}

func TestUpdateFlags(t *testing.T) {
	deps, _, _ := updateMachine(t, "3.5.0", "3.5.0")
	if _, errOut, status := gadfly(t, deps, "update", "--check", "--plugins"); status != 2 || errOut != "error: --check and --plugins are each used alone\n" {
		t.Errorf("stderr %q, status %d", errOut, status)
	}
	// The flag that the new binary is started with is not for a person.
	help, _, _ := gadfly(t, deps, "update", "--help")
	if strings.Contains(help, "--finish") || !strings.Contains(help, "--plugins") || !strings.Contains(help, "--check") {
		t.Errorf("the help:\n%s", help)
	}
}

func TestANoticeFollowsACommandOnATerminal(t *testing.T) {
	deps, _, _ := updateMachine(t, "3.4.0", "3.5.0")
	deps.StderrIsTerminal = onTerminal
	// After a command's own output, on stderr.
	out, errOut, status := gadfly(t, deps, "settings", "--format", "json")
	if status != 0 || !strings.HasPrefix(out, "{") || errOut != "notice: gadfly 3.5.0 is out, and this is 3.4.0; run `gadfly update`\n" {
		t.Errorf("out starts %q, stderr %q, status %d", out[:1], errOut, status)
	}
	// At most once in the hours: the next command has none.
	if _, errOut, _ = gadfly(t, deps, "settings", "--format", "json"); errOut != "" {
		t.Errorf("a second notice: %q", errOut)
	}
	// Never after update, and never when stderr is not a terminal.
	deps, _, _ = updateMachine(t, "3.4.0", "3.5.0")
	deps.StderrIsTerminal = onTerminal
	if _, errOut, _ = gadfly(t, deps, "update", "--check"); errOut != "" {
		t.Errorf("a notice after update: %q", errOut)
	}
	deps, _, _ = updateMachine(t, "3.4.0", "3.5.0")
	if _, errOut, _ = gadfly(t, deps, "settings", "--format", "json"); errOut != "" {
		t.Errorf("a notice with no terminal: %q", errOut)
	}
}
