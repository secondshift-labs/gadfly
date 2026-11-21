package update

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/secondshift-labs/gadfly/internal/lock"
	"github.com/secondshift-labs/gadfly/internal/proc"
	"github.com/secondshift-labs/gadfly/internal/settings"
	"github.com/secondshift-labs/gadfly/internal/testutil/standin"
)

// machine is a home folder with a gadfly installed in it, a stand-in gh, and a release for gh to serve.
type machine struct {
	t       *testing.T
	env     Env
	gh      *standin.Dir
	target  string
	release string
	marker  string
	out     *bytes.Buffer
	vars    map[string]string
}

// binary is the text of a stand-in gadfly: it prints its version, answers the precheck with a status, and
// leaves a marker when it is asked to finish.
func binary(version, marker string, check int) string {
	return "#!/bin/sh\ncase \"$1 $2\" in\n\"--version \") echo 'gadfly " + version + "' ;;\n\"update --check\") exit " +
		string(rune('0'+check)) + " ;;\n\"update --finish\") echo finished >> '" + marker + "' ;;\nesac\n"
}

func newMachine(t *testing.T, running string) *machine {
	t.Helper()
	home := t.TempDir()
	m := &machine{t: t, out: &bytes.Buffer{}, vars: map[string]string{}, release: t.TempDir(), marker: filepath.Join(home, "finished")}
	m.target = filepath.Join(home, "bin", "gadfly")
	if err := os.MkdirAll(filepath.Dir(m.target), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(m.target, []byte(binary(running, m.marker, 1)), 0o755); err != nil {
		t.Fatal(err)
	}
	m.gh = standin.Only(t)
	m.env = Env{
		Run:      proc.OS{},
		Settings: settings.Env{Home: home, Lookup: func(name string) (string, bool) { v, ok := m.vars[name]; return v, ok }},
		Version:  running,
		GOOS:     "linux", GOARCH: "amd64",
		Executable: func() (string, error) { return m.target, nil },
		Now:        func() time.Time { return time.Date(2026, 11, 21, 9, 0, 0, 0, time.UTC) },
		Out:        m.out,
		Lock:       lock.Options{Pid: 777, Alive: func(int) bool { return false }},
		LockEvery:  10 * time.Millisecond,
	}
	return m
}

// publish makes a release that gh serves: its archive holds a gadfly with the text, and its checksums file
// holds the archive's sum, or sum when that is given. latest says what `gh release view` answers.
func (m *machine) publish(version, text, sum string) {
	m.t.Helper()
	var archive bytes.Buffer
	gz := gzip.NewWriter(&archive)
	tw := tar.NewWriter(gz)
	for _, f := range []struct{ name, body string }{{"README.md", "not the binary"}, {"gadfly", text}} {
		if err := tw.WriteHeader(&tar.Header{Name: f.name, Mode: 0o755, Size: int64(len(f.body)), Typeflag: tar.TypeReg}); err != nil {
			m.t.Fatal(err)
		}
		if _, err := tw.Write([]byte(f.body)); err != nil {
			m.t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		m.t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		m.t.Fatal(err)
	}
	name := archiveName(version, "linux", "amd64")
	if sum == "" {
		h := sha256.Sum256(archive.Bytes())
		sum = hex.EncodeToString(h[:])
	}
	for file, body := range map[string][]byte{name: archive.Bytes(), "checksums.txt": []byte(sum + "  " + name + "\n")} {
		if err := os.WriteFile(filepath.Join(m.release, file), body, 0o644); err != nil {
			m.t.Fatal(err)
		}
	}
	// `gh release download <tag> --repo R --dir D ...`: the folder is the seventh argument.
	m.gh.Add("gh",
		standin.Answer{When: []string{"release", "view"}, Stdout: `{"tagName":"v` + version + `"}`},
		standin.Answer{When: []string{"release", "download"}, Run: `/bin/cp '` + m.release + `'/* "$7"/`},
	)
}

// noAttestation makes gh answer as GitHub does for a digest that has none.
func (m *machine) noAttestation() {
	m.gh.Add("gh", standin.Answer{When: []string{"api"}, Stdout: `{"message":"Not Found"}`, Stderr: "gh: Not Found (HTTP 404)\n", Status: 1})
}

func (m *machine) settings(text string) {
	m.t.Helper()
	path := settings.FilePath(m.env.Settings)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		m.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		m.t.Fatal(err)
	}
}

func (m *machine) installed() string {
	m.t.Helper()
	b, err := os.ReadFile(m.target)
	if err != nil {
		m.t.Fatal(err)
	}
	return string(b)
}

func refusal(t *testing.T, err error) *Refusal {
	t.Helper()
	var r *Refusal
	if !errors.As(err, &r) {
		t.Fatalf("err = %v, want a refusal", err)
	}
	return r
}

func TestInstallPutsANewerReleaseInPlace(t *testing.T) {
	m := newMachine(t, "3.4.0")
	m.publish("3.5.0", binary("3.5.0", m.marker, 1), "")
	m.noAttestation()
	got, err := Install(context.Background(), m.env)
	if err != nil {
		t.Fatal(err)
	}
	if got != (Result{From: "3.4.0", To: "3.5.0", Installed: true}) {
		t.Errorf("result = %+v", got)
	}
	if !strings.Contains(m.installed(), "gadfly 3.5.0") {
		t.Error("the new binary is not in place")
	}
	previous, err := os.ReadFile(filepath.Join(filepath.Dir(m.target), "gadfly.previous"))
	if err != nil || !strings.Contains(string(previous), "gadfly 3.4.0") {
		t.Errorf("gadfly.previous holds %q, %v; want the binary that ran", previous, err)
	}
	// The new binary did the steps that follow, once.
	if b, err := os.ReadFile(m.marker); err != nil || string(b) != "finished\n" {
		t.Errorf("the new binary's finish: %q, %v", b, err)
	}
	// Nothing is left beside the binary, and the lock is free again.
	entries, _ := os.ReadDir(filepath.Dir(m.target))
	if len(entries) != 2 {
		t.Errorf("the install folder holds %d entries, want the binary and the previous one", len(entries))
	}
	if _, err := os.Stat(filepath.Join(settings.BatchStateDir(m.env.Settings), lock.Name)); !os.IsNotExist(err) {
		t.Error("the sweep's lock was left behind")
	}
	for _, want := range []string{"v3.5.0 has no attestation\n", "installed gadfly 3.5.0 over 3.4.0; the previous binary is "} {
		if !strings.Contains(m.out.String(), want) {
			t.Errorf("the output lacks %q:\n%s", want, m.out)
		}
	}
	// The download names the tag, the host and the two files.
	var download []string
	for _, call := range m.gh.Calls("gh") {
		if len(call) > 1 && call[1] == "download" {
			download = call
		}
	}
	joined := strings.Join(download, " ")
	for _, want := range []string{"release download v3.5.0 --repo github.com/secondshift-labs/gadfly --dir ", "--pattern gadfly_3.5.0_linux_amd64.tar.gz --pattern checksums.txt"} {
		if !strings.Contains(joined, want) {
			t.Errorf("the download %q lacks %q", joined, want)
		}
	}
}

func TestInstallDoesNothingWhenNothingIsNewer(t *testing.T) {
	for _, latest := range []string{"3.4.0", "3.3.9"} {
		m := newMachine(t, "3.4.0")
		m.publish(latest, binary(latest, m.marker, 1), "")
		before := m.installed()
		got, err := Install(context.Background(), m.env)
		if err != nil || got.Installed || got.To != "3.4.0" {
			t.Errorf("latest %s: result %+v, err %v", latest, got, err)
		}
		if m.installed() != before {
			t.Errorf("latest %s: the binary changed", latest)
		}
		for _, call := range m.gh.Calls("gh") {
			if len(call) > 1 && call[1] == "download" {
				t.Errorf("latest %s: a release was downloaded", latest)
			}
		}
	}
}

func TestUpdateAndTheCheckObeyThePin(t *testing.T) {
	// The pin names an older release than the one that runs, and update goes back to it.
	m := newMachine(t, "3.5.0")
	m.settings(`{"update": {"version": "v3.4.0"}}`)
	m.publish("3.4.0", binary("3.4.0", m.marker, 1), "")
	m.noAttestation()
	due, err := Check(context.Background(), m.env)
	if err != nil || due != (Due{Tag: "v3.4.0", Pinned: true, Install: true}) {
		t.Fatalf("due = %+v, err %v", due, err)
	}
	// It asks for the pinned tag by name, and never for the latest.
	if calls := m.gh.Calls("gh"); len(calls) != 1 || strings.Join(calls[0][:3], " ") != "release view v3.4.0" {
		t.Errorf("calls = %q", calls)
	}
	if got, err := Install(context.Background(), m.env); err != nil || got.To != "3.4.0" || !got.Installed {
		t.Errorf("result %+v, err %v", got, err)
	}
	// At the pinned release, nothing is due, whatever is newer.
	m.env.Version = "3.4.0"
	if due, err = Check(context.Background(), m.env); err != nil || due.Install {
		t.Errorf("at the pin: due %+v, err %v", due, err)
	}
	// A pin that names no release is an error that says so.
	bad := newMachine(t, "3.5.0")
	bad.settings(`{"update": {"version": "9.9.9"}}`)
	bad.gh.Add("gh", standin.Answer{Stderr: "release not found\n", Status: 1})
	if _, err := Check(context.Background(), bad.env); err == nil || !strings.Contains(err.Error(), "the setting update.version names 9.9.9") {
		t.Errorf("err = %v", err)
	}
}

func TestAnArchiveThatFailsItsChecksumIsRefused(t *testing.T) {
	m := newMachine(t, "3.4.0")
	m.publish("3.5.0", binary("3.5.0", m.marker, 1), strings.Repeat("ab", 32))
	before := m.installed()
	_, err := Install(context.Background(), m.env)
	if r := refusal(t, err); !strings.Contains(r.Msg, "v3.5.0 was not installed") || !strings.Contains(r.Msg, "does not match checksums.txt") {
		t.Errorf("refusal = %+v", r)
	}
	if m.installed() != before {
		t.Error("the binary changed")
	}
	if _, err := os.Stat(m.marker); err == nil {
		t.Error("the new binary ran")
	}
}

func TestANewBinaryThatFailsIsNotInstalled(t *testing.T) {
	for name, text := range map[string]string{
		"--version fails":              "#!/bin/sh\nexit 3\n",
		"--version names another one":  binary("3.5.1", "/dev/null", 1),
		"the precheck fails":           binary("3.5.0", "/dev/null", 3),
		"the binary is not executable": "not a program",
	} {
		t.Run(name, func(t *testing.T) {
			m := newMachine(t, "3.4.0")
			m.publish("3.5.0", text, "")
			m.noAttestation()
			before := m.installed()
			_, err := Install(context.Background(), m.env)
			if r := refusal(t, err); !strings.Contains(r.Msg, "v3.5.0 was not installed") {
				t.Errorf("refusal = %+v", r)
			}
			if m.installed() != before {
				t.Error("the binary changed")
			}
			if _, err := os.Stat(filepath.Join(filepath.Dir(m.target), "gadfly.previous")); err == nil {
				t.Error("a previous binary was kept for an install that did not happen")
			}
		})
	}
}

func TestAnInstalledBinaryThatFailsIsTakenOutAndSkipped(t *testing.T) {
	m := newMachine(t, "3.4.0")
	// It answers --version beside the binary, and fails once it has the binary's own name.
	text := "#!/bin/sh\ncase \"$0\" in\n*.gadfly-update-*/gadfly) ;;\n*) exit 9 ;;\nesac\n" +
		"case \"$1 $2\" in\n\"--version \") echo 'gadfly 3.5.0' ;;\n\"update --check\") exit 1 ;;\nesac\n"
	m.publish("3.5.0", text, "")
	m.noAttestation()
	before := m.installed()
	_, err := Install(context.Background(), m.env)
	if err == nil || !strings.Contains(err.Error(), "v3.5.0 failed where it was installed") || !strings.Contains(err.Error(), "gadfly 3.4.0 is back in its place") {
		t.Fatalf("err = %v", err)
	}
	var r *Refusal
	if errors.As(err, &r) {
		t.Error("a binary that failed in its place is a refusal, want a fault")
	}
	if m.installed() != before {
		t.Error("the previous binary is not back in its place")
	}
	st, err := ReadState(m.env.Settings)
	if err != nil || len(st.BadTags) != 1 || st.BadTags[0] != "v3.5.0" {
		t.Errorf("state = %+v, %v; want the tag recorded as one to skip", st, err)
	}
	// From now on that release is not due, for update and for the notice alike.
	if due, err := Check(context.Background(), m.env); err != nil || due.Install {
		t.Errorf("due = %+v, err %v", due, err)
	}
	if got, err := Install(context.Background(), m.env); err != nil || got.Installed {
		t.Errorf("a second update: %+v, %v", got, err)
	}
	if line := Notice(context.Background(), m.env); line != "" {
		t.Errorf("the notice names a release that is skipped: %q", line)
	}
}

func TestUpdateWaitsForTheSweepsLockAndThenStops(t *testing.T) {
	m := newMachine(t, "3.4.0")
	m.publish("3.5.0", binary("3.5.0", m.marker, 1), "")
	m.noAttestation()
	m.settings(`{"update": {"lockWaitSeconds": 0}}`)
	path := filepath.Join(settings.BatchStateDir(m.env.Settings), lock.Name)
	if _, err := lock.Take(path, lock.Options{Pid: 100, Now: m.env.Now}); err != nil {
		t.Fatal(err)
	}
	// A sweep that is alive keeps update out.
	m.env.Lock.Alive = func(pid int) bool { return pid == 100 }
	before := m.installed()
	_, err := Install(context.Background(), m.env)
	if r := refusal(t, err); !strings.Contains(r.Msg, "a sweep (pid 100, started 2026-11-21T09:00:00.000Z) holds the lock, and update waited 0 seconds") {
		t.Errorf("refusal = %+v", r)
	}
	if m.installed() != before {
		t.Error("the binary changed while a sweep held the lock")
	}
	// A lock that a sweep left behind when it died is taken over, and the update goes on.
	m.env.Lock.Alive = func(int) bool { return false }
	if got, err := Install(context.Background(), m.env); err != nil || !got.Installed {
		t.Errorf("after the holder died: %+v, %v", got, err)
	}
}

func TestAMachineThatHasSeenAnAttestationRefusesAReleaseWithout(t *testing.T) {
	publish := func(t *testing.T, file string) *machine {
		m := newMachine(t, "3.4.0")
		if file != "" {
			m.settings(file)
		}
		m.publish("3.5.0", binary("3.5.0", m.marker, 1), "")
		return m
	}
	t.Run("a pass is recorded, and the next release must have one", func(t *testing.T) {
		m := publish(t, "")
		m.gh.Add("gh",
			standin.Answer{When: []string{"api"}, Stdout: `{"attestations":[{"bundle":{}}]}`},
			standin.Answer{When: []string{"attestation", "verify"}},
		)
		if got, err := Install(context.Background(), m.env); err != nil || !got.Installed {
			t.Fatalf("result %+v, err %v", got, err)
		}
		if st, _ := ReadState(m.env.Settings); !st.Attested {
			t.Error("the pass was not recorded")
		}
		// The next release has none.
		next := publish(t, "")
		next.env.Settings = m.env.Settings
		next.noAttestation()
		before := next.installed()
		_, err := Install(context.Background(), next.env)
		if r := refusal(t, err); !strings.Contains(r.Msg, "v3.5.0 has no attestation, and this machine has installed a release that had one") {
			t.Errorf("refusal = %+v", r)
		}
		if next.installed() != before {
			t.Error("the binary changed")
		}
	})
	t.Run("an attestation that does not pass is refused", func(t *testing.T) {
		m := publish(t, "")
		m.gh.Add("gh",
			standin.Answer{When: []string{"api"}, Stdout: `{"attestations":[{}]}`},
			standin.Answer{When: []string{"attestation", "verify"}, Stderr: "verification failed\n", Status: 1},
		)
		_, err := Install(context.Background(), m.env)
		if r := refusal(t, err); !strings.Contains(r.Msg, "the attestation of v3.5.0 did not pass") {
			t.Errorf("refusal = %+v", r)
		}
	})
	t.Run("the setting can require one from the start", func(t *testing.T) {
		m := publish(t, `{"update": {"attestation": "required"}}`)
		m.noAttestation()
		_, err := Install(context.Background(), m.env)
		if r := refusal(t, err); !strings.Contains(r.Msg, "the setting update.attestation is required") {
			t.Errorf("refusal = %+v", r)
		}
	})
	t.Run("a release that the pin names is never refused for having none", func(t *testing.T) {
		m := publish(t, `{"update": {"version": "3.5.0", "attestation": "required"}}`)
		m.noAttestation()
		if err := WriteState(m.env.Settings, State{Attested: true}); err != nil {
			t.Fatal(err)
		}
		if got, err := Install(context.Background(), m.env); err != nil || !got.Installed {
			t.Errorf("result %+v, err %v", got, err)
		}
	})
	t.Run("a question that cannot be asked counts as none, and says so", func(t *testing.T) {
		m := publish(t, "")
		m.gh.Add("gh", standin.Answer{When: []string{"api"}, Stderr: "gh: Service Unavailable (HTTP 503)\n", Status: 1})
		if got, err := Install(context.Background(), m.env); err != nil || !got.Installed {
			t.Fatalf("result %+v, err %v", got, err)
		}
		if !strings.Contains(m.out.String(), "could not ask GitHub whether v3.5.0 has an attestation, so it counts as having none") {
			t.Errorf("the output does not say so:\n%s", m.out)
		}
	})
}

func TestTheRefusalsNameTheCommandToRun(t *testing.T) {
	m := newMachine(t, "v3.4.0-12-gabc1234")
	_, err := Install(context.Background(), m.env)
	if r := refusal(t, err); !strings.Contains(r.Msg, "a build from a clone") || r.Fix != installCommand {
		t.Errorf("a build from a clone: %+v", r)
	}
	if calls := m.gh.Calls("gh"); len(calls) != 0 {
		t.Errorf("gh was called: %q", calls)
	}
	for path, fix := range map[string]string{
		"mise/installs/gadfly/3.4.0/gadfly":   "mise use -g github:secondshift-labs/gadfly@latest",
		"homebrew/Cellar/gadfly/3.4.0/gadfly": "brew upgrade gadfly",
	} {
		m = newMachine(t, "3.4.0")
		managed := filepath.Join(t.TempDir(), path)
		if err := os.MkdirAll(filepath.Dir(managed), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(managed, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		m.env.Executable = func() (string, error) { return managed, nil }
		_, err = Install(context.Background(), m.env)
		if r := refusal(t, err); r.Fix != fix {
			t.Errorf("%s: %+v, want the fix %q", path, r, fix)
		}
	}
	// A folder that cannot be written.
	m = newMachine(t, "3.4.0")
	if err := os.Chmod(filepath.Dir(m.target), 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(filepath.Dir(m.target), 0o755) })
	if os.Geteuid() != 0 {
		_, err = Install(context.Background(), m.env)
		if r := refusal(t, err); !strings.Contains(r.Msg, "cannot be written") || !strings.Contains(r.Fix, "GADFLY_INSTALL_DIR") {
			t.Errorf("a folder that cannot be written: %+v", r)
		}
	}
}

func TestOnMacOSTheNewBinaryCarriesTheSameDeveloperID(t *testing.T) {
	signedBy := func(team string) standin.Answer {
		return standin.Answer{Stderr: "Executable=/x\nIdentifier=gadfly\nTeamIdentifier=" + team + "\n"}
	}
	for name, c := range map[string]struct {
		running, fresh standin.Answer
		refused        string
	}{
		"the same team":          {signedBy("ABCDE12345"), signedBy("ABCDE12345"), ""},
		"another team":           {signedBy("ABCDE12345"), signedBy("ZZZZZ99999"), "signed by the team ZZZZZ99999, and this gadfly by the team ABCDE12345"},
		"a new binary unsigned":  {signedBy("ABCDE12345"), standin.Answer{Stderr: "code object is not signed at all\n", Status: 1}, "signed by nobody"},
		"a team that is not set": {signedBy("ABCDE12345"), signedBy("not set"), "signed by nobody"},
		// A running binary that names no team asks nothing of the new one.
		"the running one unsigned": {standin.Answer{Stderr: "code object is not signed at all\n", Status: 1}, signedBy("ZZZZZ99999"), ""},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMachine(t, "3.4.0")
			m.env.GOOS, m.env.GOARCH = "darwin", "arm64"
			m.release = t.TempDir()
			// The archive's name follows the platform.
			m.env.GOOS = "linux"
			m.publish("3.5.0", binary("3.5.0", m.marker, 1), "")
			if err := os.Rename(filepath.Join(m.release, archiveName("3.5.0", "linux", "amd64")), filepath.Join(m.release, archiveName("3.5.0", "darwin", "arm64"))); err != nil {
				t.Fatal(err)
			}
			sums, _ := os.ReadFile(filepath.Join(m.release, "checksums.txt"))
			if err := os.WriteFile(filepath.Join(m.release, "checksums.txt"), []byte(strings.ReplaceAll(string(sums), "linux_amd64", "darwin_arm64")), 0o644); err != nil {
				t.Fatal(err)
			}
			m.env.GOOS = "darwin"
			m.noAttestation()
			// The running binary is asked first, then the new one.
			m.gh.Add("codesign", c.running, c.fresh)
			before := m.installed()
			got, err := Install(context.Background(), m.env)
			if c.refused == "" {
				if err != nil || !got.Installed {
					t.Fatalf("result %+v, err %v", got, err)
				}
				return
			}
			if r := refusal(t, err); !strings.Contains(r.Msg, c.refused) {
				t.Errorf("refusal = %+v, want %q", r, c.refused)
			}
			if m.installed() != before {
				t.Error("the binary changed")
			}
		})
	}
}

func TestPlugins(t *testing.T) {
	claudeOld := []standin.Answer{
		{When: []string{"plugin", "marketplace", "list"}, Stdout: `[{"name":"gadfly","source":"github","repo":"secondshift-labs/gadfly"}]`},
		{When: []string{"plugin", "list"}, Stdout: `[{"id":"gadfly@gadfly","version":"3.4.0","scope":"user"}]`},
		{When: []string{"plugin"}},
	}
	t.Run("each harness on PATH, and one that fails does not stop the others", func(t *testing.T) {
		m := newMachine(t, "3.5.0")
		m.gh.Add("claude", claudeOld...)
		m.gh.Add("codex",
			standin.Answer{When: []string{"plugin", "marketplace", "list"}, Stdout: `{"marketplaces":[]}`},
			standin.Answer{When: []string{"plugin", "list"}, Stdout: `{"installed":[]}`},
			standin.Answer{When: []string{"plugin", "marketplace", "add"}, Stderr: "could not clone\n", Status: 1},
		)
		m.gh.Add("pi", standin.Answer{When: []string{"list"}, Stdout: "  npm:pi-subagents\n  git:github.com/secondshift-labs/gadfly@v3.5.0\n"})
		failed, err := Plugins(context.Background(), m.env)
		if err != nil || failed != 1 {
			t.Fatalf("failed %d, err %v", failed, err)
		}
		want := "claude: installed the plugin at v3.5.0\n" +
			"codex: the plugin was not installed: `codex plugin marketplace add secondshift-labs/gadfly --ref v3.5.0` exited with status 1: could not clone\n" +
			"pi: the plugin is at v3.5.0\n" +
			"restart running sessions to load the plugin\n"
		if m.out.String() != want {
			t.Errorf("output:\n%s\nwant:\n%s", m.out, want)
		}
	})
	t.Run("the setting names the harnesses", func(t *testing.T) {
		m := newMachine(t, "3.5.0")
		m.settings(`{"update": {"harnesses": ["pi", "codex"]}}`)
		m.gh.Add("claude", claudeOld...)
		m.gh.Add("pi", standin.Answer{When: []string{"list"}, Stdout: "  /home/u/gadfly\n"})
		failed, err := Plugins(context.Background(), m.env)
		if err != nil || failed != 1 {
			t.Fatalf("failed %d, err %v", failed, err)
		}
		want := "pi: left alone: the package comes from the folder /home/u/gadfly\ncodex: not on PATH, and the setting update.harnesses names it\n"
		if m.out.String() != want {
			t.Errorf("output:\n%s\nwant:\n%s", m.out, want)
		}
		if calls := m.gh.Calls("claude"); len(calls) != 0 {
			t.Errorf("claude was called, and the setting does not name it: %q", calls)
		}
	})
	t.Run("an empty list installs into none", func(t *testing.T) {
		m := newMachine(t, "3.5.0")
		m.settings(`{"update": {"harnesses": []}}`)
		m.gh.Add("claude", claudeOld...)
		if failed, err := Plugins(context.Background(), m.env); err != nil || failed != 0 || m.out.String() != "no harness to install the plugin into\n" {
			t.Errorf("failed %d, err %v, output %q", failed, err, m.out)
		}
	})
	t.Run("a build from a clone has no tag to install at", func(t *testing.T) {
		m := newMachine(t, "dev")
		_, err := Plugins(context.Background(), m.env)
		if r := refusal(t, err); !strings.Contains(r.Msg, "a build from a clone") {
			t.Errorf("refusal = %+v", r)
		}
	})
}

func TestTheNoticeAppearsAtMostOnceInTheSetHours(t *testing.T) {
	m := newMachine(t, "3.4.0")
	m.gh.Add("gh", standin.Answer{When: []string{"release", "view"}, Stdout: `{"tagName":"v3.5.0"}`})
	now := m.env.Now()
	m.env.Now = func() time.Time { return now }
	if got := Notice(context.Background(), m.env); got != "gadfly 3.5.0 is out, and this is 3.4.0; run `gadfly update`" {
		t.Errorf("the first notice = %q", got)
	}
	// Within the hours, there is no second look and no second line.
	now = now.Add(23 * time.Hour)
	if got := Notice(context.Background(), m.env); got != "" {
		t.Errorf("a notice within the hours = %q", got)
	}
	if calls := m.gh.Calls("gh"); len(calls) != 1 {
		t.Errorf("gh was called %d times, want once", len(calls))
	}
	now = now.Add(2 * time.Hour)
	if got := Notice(context.Background(), m.env); got == "" {
		t.Error("no notice after the hours")
	}
	st, _ := ReadState(m.env.Settings)
	if st.Latest != "v3.5.0" || st.CheckedAt != now.UTC().Format(time.RFC3339) {
		t.Errorf("state = %+v", st)
	}
}

func TestTheNoticeIsSilent(t *testing.T) {
	for name, c := range map[string]struct {
		running, file string
		gh            standin.Answer
	}{
		"nothing newer":                {"3.5.0", "", standin.Answer{Stdout: `{"tagName":"v3.5.0"}`}},
		"a failure":                    {"3.4.0", "", standin.Answer{Stderr: "no network\n", Status: 1}},
		"turned off":                   {"3.4.0", `{"update": {"notice": false}}`, standin.Answer{Stdout: `{"tagName":"v3.5.0"}`}},
		"a machine at a pin":           {"3.4.0", `{"update": {"version": "3.4.0"}}`, standin.Answer{Stdout: `{"tagName":"v3.5.0"}`}},
		"a build from a clone":         {"dev", "", standin.Answer{Stdout: `{"tagName":"v3.5.0"}`}},
		"settings that cannot be read": {"3.4.0", `{"update": `, standin.Answer{Stdout: `{"tagName":"v3.5.0"}`}},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMachine(t, c.running)
			if c.file != "" {
				m.settings(c.file)
			}
			m.gh.Add("gh", c.gh)
			if got := Notice(context.Background(), m.env); got != "" {
				t.Errorf("notice = %q", got)
			}
		})
	}
	// A look that failed is recorded too, so that a machine with no network does not wait at every command.
	m := newMachine(t, "3.4.0")
	m.gh.Add("gh", standin.Answer{Stderr: "no network\n", Status: 1})
	Notice(context.Background(), m.env)
	Notice(context.Background(), m.env)
	if calls := m.gh.Calls("gh"); len(calls) != 1 {
		t.Errorf("gh was called %d times after a failure, want once", len(calls))
	}
}

func TestTheState(t *testing.T) {
	env := settings.Env{Home: t.TempDir()}
	if st, err := ReadState(env); err != nil || st.Version != 1 || st.Attested || len(st.BadTags) != 0 {
		t.Errorf("a new state = %+v, %v", st, err)
	}
	if err := WriteState(env, State{Attested: true, BadTags: []string{"v3.5.0"}, Latest: "v3.6.0"}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(statePath(env))
	if err != nil {
		t.Fatal(err)
	}
	want := "{\n  \"version\": 1,\n  \"attested\": true,\n  \"badTags\": [\n    \"v3.5.0\"\n  ],\n  \"latest\": \"v3.6.0\"\n}\n"
	if string(b) != want {
		t.Errorf("update.json:\n%s\nwant:\n%s", b, want)
	}
	if st, err := ReadState(env); err != nil || !st.Attested || !st.bad("v3.5.0") || st.bad("v3.6.0") {
		t.Errorf("state = %+v, %v", st, err)
	}
	// A file that a newer gadfly wrote, with a key that this one does not know, is read.
	if err := os.WriteFile(statePath(env), []byte(`{"version": 2, "attested": true, "later": 1}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if st, err := ReadState(env); err != nil || !st.Attested {
		t.Errorf("state = %+v, %v", st, err)
	}
	if err := os.WriteFile(statePath(env), []byte(`not json`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadState(env); err == nil {
		t.Error("a file that is not JSON gave no error")
	}
}

func TestNewerAndTheNames(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"3.5.0", "3.4.0", true}, {"3.4.1", "3.4.0", true}, {"4.0.0", "3.9.9", true}, {"3.10.0", "3.9.0", true},
		{"3.4.0", "3.4.0", false}, {"3.3.9", "3.4.0", false}, {"dev", "3.4.0", false}, {"3.5.0", "v3.4.0-1-gabc", false},
	} {
		if got := newer(c.a, c.b); got != c.want {
			t.Errorf("newer(%s, %s) = %v", c.a, c.b, got)
		}
	}
	if got := archiveName("3.5.0", "darwin", "arm64"); got != "gadfly_3.5.0_darwin_arm64.tar.gz" {
		t.Errorf("archiveName = %q", got)
	}
	if versionOf("v3.5.0") != "3.5.0" || versionOf("3.5.0") != "3.5.0" || !isRelease("3.5.0") || isRelease("v3.5.0") {
		t.Error("the version helpers are wrong")
	}
}

func TestExtractTakesOnlyTheBinary(t *testing.T) {
	dir := t.TempDir()
	if _, err := extract(filepath.Join(dir, "absent.tar.gz"), dir); err == nil {
		t.Error("an archive that is not there gave no error")
	}
	bad := filepath.Join(dir, "bad.tar.gz")
	if err := os.WriteFile(bad, []byte("not gzip"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := extract(bad, dir); err == nil || !strings.Contains(err.Error(), "is not a gzip archive") {
		t.Errorf("err = %v", err)
	}
	// An archive whose only entries name other paths holds no binary, and nothing is written.
	var archive bytes.Buffer
	gz := gzip.NewWriter(&archive)
	tw := tar.NewWriter(gz)
	for _, name := range []string{"../gadfly", "bin/gadfly", "gadfly.txt"} {
		_ = tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: 1, Typeflag: tar.TypeReg})
		_, _ = tw.Write([]byte("x"))
	}
	_ = tw.Close()
	_ = gz.Close()
	other := filepath.Join(dir, "other.tar.gz")
	if err := os.WriteFile(other, archive.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	if _, err := extract(other, out); err == nil || !strings.Contains(err.Error(), "holds no file named gadfly") {
		t.Errorf("err = %v", err)
	}
	if entries, _ := os.ReadDir(out); len(entries) != 0 {
		t.Errorf("extract wrote %d files", len(entries))
	}
}
