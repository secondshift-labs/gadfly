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

	shipped "github.com/secondshift-labs/gadfly"
	"github.com/secondshift-labs/gadfly/internal/proc"
	"github.com/secondshift-labs/gadfly/internal/settings"
	"github.com/secondshift-labs/gadfly/internal/testutil/standin"
)

// background is a runner that records each start in the background, and starts nothing for it.
type background struct {
	proc.OS
	started []proc.Cmd
}

func (b *background) Detach(c proc.Cmd, _ string) error {
	b.started = append(b.started, c)
	return nil
}

// lookMachine is updateMachine with a runner that records an update's start. Its look for a release gets
// more seconds than its two, because a stand-in gh on a busy machine has taken longer than that to start.
func lookMachine(t *testing.T, running, latest, more string) (Deps, *standin.Dir, *background) {
	t.Helper()
	deps, d, _ := updateMachine(t, running, latest)
	back := &background{}
	deps.Run = back
	path := settings.FilePath(deps.settingsEnv())
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"update": {"noticeSeconds": 30`+more+`}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	return deps, d, back
}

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
			!strings.Contains(errOut, "fix: curl -fsSL https://secondshift-labs.github.io/gadfly/install.sh | sh\n") {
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

func TestACommandStartsTheUpdateAndALaterOneSaysHowItEnded(t *testing.T) {
	deps, d, back := lookMachine(t, "3.4.0", "3.5.0", "")
	deps.StderrIsTerminal = onTerminal
	// After a command's own output, on stderr.
	out, errOut, status := gadfly(t, deps, "settings", "--format", "json")
	if status != 0 || !strings.HasPrefix(out, "{") || errOut != "notice: gadfly 3.5.0 is out, and this is 3.4.0; it is being installed in the background\n" {
		t.Errorf("out starts %q, stderr %q, status %d", out[:1], errOut, status)
	}
	if len(back.started) != 1 || filepath.Base(back.started[0].Name) != "gadfly" || strings.Join(back.started[0].Args, " ") != "update" {
		t.Fatalf("started in the background: %+v", back.started)
	}
	// At most once in the hours: the next command has no line, and starts nothing.
	if _, errOut, _ = gadfly(t, deps, "settings", "--format", "json"); errOut != "" || len(back.started) != 1 {
		t.Errorf("a second command: stderr %q, %d updates started", errOut, len(back.started))
	}
	// The new release runs. Its plugin step has not said how it ended, so the update is not over, and
	// nothing is said.
	deps.Version = "3.5.0"
	if _, errOut, _ = gadfly(t, deps, "settings", "--format", "json"); errOut != "" {
		t.Errorf("before the plugin step has ended: stderr %q", errOut)
	}
	// The step ends. This machine has no harness, so none is left behind.
	if out, errOut, status := gadfly(t, deps, "update", "--plugins"); status != 0 || out != "no harness to install the plugin into\n" || errOut != "" {
		t.Fatalf("the plugin step: out %q, stderr %q, status %d", out, errOut, status)
	}
	// The next command at a terminal says that gadfly updated itself, and one time only.
	if _, errOut, _ = gadfly(t, deps, "settings", "--format", "json"); errOut != "notice: gadfly updated itself from 3.4.0 to 3.5.0\n" {
		t.Errorf("after the update: stderr %q", errOut)
	}
	if _, errOut, _ = gadfly(t, deps, "settings", "--format", "json"); errOut != "" {
		t.Errorf("a second time: stderr %q", errOut)
	}
	if looks := len(d.Calls("gh")); looks != 1 {
		t.Errorf("gh was asked %d times, want once", looks)
	}

	// With the setting turned off, the line names the command to run, and nothing starts.
	deps, _, back = lookMachine(t, "3.4.0", "3.5.0", `, "auto": false`)
	deps.StderrIsTerminal = onTerminal
	if _, errOut, _ = gadfly(t, deps, "settings", "--format", "json"); errOut != "notice: gadfly 3.5.0 is out, and this is 3.4.0; run `gadfly update`\n" || len(back.started) != 0 {
		t.Errorf("turned off: stderr %q, %d updates started", errOut, len(back.started))
	}
}

func TestWhichCommandsLookForARelease(t *testing.T) {
	// A command that an agent runs has no terminal. It starts the update all the same, and prints nothing
	// about it.
	deps, _, back := lookMachine(t, "3.4.0", "3.5.0", "")
	if _, errOut, status := gadfly(t, deps, "settings", "--format", "json"); status != 0 || errOut != "" || len(back.started) != 1 {
		t.Errorf("with no terminal: status %d, stderr %q, %d updates started", status, errOut, len(back.started))
	}
	// `method resolve` is the command of gadfly's that every review runs. It prints no line at a terminal
	// either, because an agent reads its output, and it does start the update.
	version := shipped.PluginVersion()
	deps, _, back = lookMachine(t, version, "999.0.0", "")
	deps.PluginVersion = version
	deps.StderrIsTerminal = onTerminal
	if out, errOut, status := gadfly(t, deps, "method", "resolve", "--root", repoRoot(t), "--harness", "claude"); status != 0 || errOut != "" ||
		!strings.HasPrefix(out, "flavor: default\n") || len(back.started) != 1 {
		t.Errorf("method resolve: status %d, stderr %q, %d updates started\n%s", status, errOut, len(back.started), out)
	}

	// These never look. Each is a command that a program runs by a rule of its own: the update itself, the
	// hourly check, the commands that read the binary alone, a shell's script, the closer of a tab, and
	// `gadfly bot print sweep`, a command that gadfly does not know, which orca-bots asks before it takes the
	// bot over.
	// gadfly with no command is among them: an update runs the binary with --version, the old one too.
	for _, args := range [][]string{
		{"--version"},
		{"--help"},
		{"update", "--check"},
		{"sweep", "--check"},
		{"batch", "sweep", "--check"},
		{"skills", "list"},
		{"skills", "get", "gadfly-cli"},
		{"completion", "zsh"},
		{"bot", "print", "sweep"},
		{"batch", "close-session-worker"},
	} {
		deps, d, back := lookMachine(t, "3.4.0", "3.5.0", "")
		deps.StderrIsTerminal = onTerminal
		_, errOut, _ := gadfly(t, deps, args...)
		if strings.Contains(errOut, "notice:") || len(back.started) != 0 {
			t.Errorf("gadfly %q: stderr %q, %d updates started", args, errOut, len(back.started))
		}
		// `update --check` asks gh itself, as the daily precheck. No other of them asks at all, and none
		// writes the record of a look.
		if args[0] != "update" && len(d.Calls("gh")) != 0 {
			t.Errorf("gadfly %q asked gh: %q", args, d.Calls("gh"))
		}
		if st, err := os.ReadFile(filepath.Join(deps.Home, ".local", "state", "gadfly", "update.json")); err == nil && strings.Contains(string(st), "checkedAt") {
			t.Errorf("gadfly %q recorded a look: %s", args, st)
		}
	}
}

func TestAnUpdateEndsWithAWarningWhileTheBotWaitsForOrcaBots(t *testing.T) {
	// `gadfly bot` set up an Orca bot on this machine, and recorded it in bot.json in gadfly's state folder.
	// Until orca-bots takes the bot over, and records it in its own state folder, each update ends with one
	// warning that says what to run. doctor's tests hold the rule; these hold where the update says it.
	for name, c := range map[string]struct {
		gadflys, orcaBots, says bool
	}{
		"a machine that never had gadfly bot": {false, false, false},
		"a bot that waits for orca-bots":      {true, false, true},
		"a bot that orca-bots has taken over": {true, true, false},
	} {
		t.Run(name, func(t *testing.T) {
			deps, d, _ := updateMachine(t, "3.5.0", "3.5.0")
			var want string
			if c.says {
				want = "warning: gadfly bot moved to orca-bots, and each automation that gadfly bot set up on this machine fails at every run while it is turned on, until orca-bots takes it over: " +
					"install orca-bots with `curl -fsSL https://secondshift-labs.github.io/orca-bots/install.sh | sh`, then run `orca-bots gadfly-review update`; " +
					"with no such bot left in Orca, remove " + filepath.Join(deps.Home, ".local", "state", "gadfly", "bot.json") + " instead\n"
			}
			d.Add("pi", standin.Answer{When: []string{"list"}, Stdout: "  npm:pi-subagents\n  git:github.com/secondshift-labs/gadfly@v3.5.0\n"})
			state := filepath.Join(deps.Home, ".local", "state")
			for path, there := range map[string]bool{filepath.Join(state, "gadfly", "bot.json"): c.gadflys, filepath.Join(state, "orca-bots", "gadfly-review.json"): c.orcaBots} {
				if !there {
					continue
				}
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte("{}"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			// With nothing newer the update says it after its last line. After a new binary, that binary's
			// --finish says it, and the binary that started it does not.
			out, errOut, status := gadfly(t, deps, "update")
			if status != 0 || errOut != want || !strings.HasSuffix(out, "no binary was installed\n") {
				t.Errorf("update: status %d, stdout %q, stderr %q; want %q", status, out, errOut, want)
			}
			if _, errOut, status = gadfly(t, deps, "update", "--finish"); status != 0 || errOut != want {
				t.Errorf("update --finish: status %d, stderr %q; want %q", status, errOut, want)
			}
			// The plugins alone are no update of gadfly, and say nothing of the bot.
			if _, errOut, _ = gadfly(t, deps, "update", "--plugins"); errOut != "" {
				t.Errorf("update --plugins: stderr %q", errOut)
			}
		})
	}
}

func TestAnUpdateThatNobodyWatchedIsSaidAtTheNextTerminal(t *testing.T) {
	// The daily automation's report holds the update's last line, which the older binary prints after the
	// new one's warning. So the new binary's --finish, with nobody at a terminal, leaves a word for the next
	// command at a terminal: that gadfly updated itself, and the handover where the Orca bot waits for it.
	onTerminal := func() bool { return true }
	for name, c := range map[string]struct {
		watched, bot bool
		want         string
	}{
		"the bot waits for orca-bots": {false, true, "notice: gadfly updated itself to 3.5.0\n" +
			"notice: gadfly bot moved to orca-bots, and each automation that gadfly bot set up on this machine fails at every run while it is turned on, until orca-bots takes it over: " +
			"install orca-bots with `curl -fsSL https://secondshift-labs.github.io/orca-bots/install.sh | sh`, then run `orca-bots gadfly-review update`; " +
			"with no such bot left in Orca, remove @RECORD@ instead\n"},
		"no bot":                        {false, false, "notice: gadfly updated itself to 3.5.0\n"},
		"a person ran it at a terminal": {true, true, ""},
	} {
		t.Run(name, func(t *testing.T) {
			deps, _, _ := updateMachine(t, "3.5.0", "3.5.0")
			record := filepath.Join(deps.Home, ".local", "state", "gadfly", "bot.json")
			if c.bot {
				if err := os.MkdirAll(filepath.Dir(record), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(record, []byte("{}"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			finish := deps
			finish.IsTerminal = func() bool { return c.watched }
			if _, _, status := gadfly(t, finish, "update", "--finish"); status != 0 {
				t.Fatalf("update --finish: status %d", status)
			}
			deps.StderrIsTerminal = onTerminal
			want := strings.ReplaceAll(c.want, "@RECORD@", record)
			if _, errOut, _ := gadfly(t, deps, "settings", "--format", "json"); errOut != want {
				t.Errorf("the next command at a terminal: stderr %q, want %q", errOut, want)
			}
			// It is said once.
			if _, errOut, _ := gadfly(t, deps, "settings", "--format", "json"); errOut != "" {
				t.Errorf("a second time: stderr %q", errOut)
			}
		})
	}
}
