package update

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/sys/unix"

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
	// sum is the SHA-256 of the archive that was published last.
	sum string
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
	h := sha256.Sum256(archive.Bytes())
	m.sum = hex.EncodeToString(h[:])
	if sum == "" {
		sum = m.sum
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

// called returns the calls to gh that start with the words.
func (m *machine) called(words ...string) [][]string {
	var calls [][]string
	for _, call := range m.gh.Calls("gh") {
		if len(call) >= len(words) && strings.Join(call[:len(words)], " ") == strings.Join(words, " ") {
			calls = append(calls, call)
		}
	}
	return calls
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

// recorder is a runner that records each start in the background, and starts nothing for it.
type recorder struct {
	proc.OS
	mu      sync.Mutex
	started []proc.Cmd
	logs    []string
	fail    error
	// before runs at each start, before it is recorded.
	before func()
}

func (r *recorder) Detach(c proc.Cmd, logPath string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.before != nil {
		r.before()
	}
	if r.fail != nil {
		return r.fail
	}
	r.started, r.logs = append(r.started, c), append(r.logs, logPath)
	return nil
}

// background gives the machine a recorder as its runner.
func (m *machine) background() *recorder {
	r := &recorder{}
	m.env.Run = r
	return r
}

// after runs AfterCommand as a command at a terminal does, and joins its lines.
func after(m *machine) string {
	return strings.Join(AfterCommand(context.Background(), m.env, true), "\n")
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
	// GitHub is asked about the archive's own digest, on the host that the repository names.
	if asked := m.called("api"); len(asked) != 1 || strings.Join(asked[0], " ") != "api --hostname github.com -X GET repos/secondshift-labs/gadfly/attestations/sha256:"+m.sum+" -f predicate_type=https://slsa.dev/provenance/v1" {
		t.Errorf("the question about the attestation = %q, want the digest %s", asked, m.sum)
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
	bad.gh.Add("gh",
		standin.Answer{When: []string{"release", "view"}, Stderr: "release not found\n", Status: 1},
		standin.Answer{When: []string{"api"}, Stdout: "secondshift-labs/gadfly\n"},
	)
	if _, err := Check(context.Background(), bad.env); err == nil || !strings.Contains(err.Error(), "the setting update.version names 9.9.9") {
		t.Errorf("err = %v", err)
	}
	// A login that cannot read the repository gets the same answer from GitHub, and is told the difference.
	blind := newMachine(t, "3.5.0")
	blind.gh.Add("gh",
		standin.Answer{When: []string{"release", "view"}, Stderr: "release not found\n", Status: 1},
		standin.Answer{When: []string{"api"}, Stderr: "gh: Not Found (HTTP 404)\n", Status: 1},
	)
	if _, err := Check(context.Background(), blind.env); err == nil || !strings.Contains(err.Error(), "gh cannot read github.com/secondshift-labs/gadfly") {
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
	// Each case names the step that has to refuse it, so that one step cannot stand in for another.
	for name, c := range map[string]struct{ text, step string }{
		"--version fails":              {"#!/bin/sh\nexit 3\n", "`gadfly --version` exited with status 3"},
		"--version names another one":  {binary("3.5.1", "/dev/null", 1), "`gadfly --version` printed \"gadfly 3.5.1\", want \"gadfly 3.5.0\""},
		"the precheck fails":           {binary("3.5.0", "/dev/null", 3), "its `update --check` failed"},
		"the binary is not executable": {"not a program", "`gadfly --version` failed"},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMachine(t, "3.4.0")
			m.publish("3.5.0", c.text, "")
			m.noAttestation()
			before := m.installed()
			_, err := Install(context.Background(), m.env)
			if r := refusal(t, err); !strings.Contains(r.Msg, "v3.5.0 was not installed") || !strings.Contains(r.Msg, c.step) {
				t.Errorf("refusal = %+v, want the step %q", r, c.step)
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
	back := m.background()
	if line := after(m); line != "" || len(back.started) != 0 {
		t.Errorf("a command after it: %q, and %d updates started; want none for a release that is skipped", line, len(back.started))
	}
	// Only that release is skipped. The next one is due again.
	m.publish("3.6.0", binary("3.6.0", m.marker, 1), "")
	if due, err := Check(context.Background(), m.env); err != nil || due != (Due{Tag: "v3.6.0", Install: true}) {
		t.Errorf("after a later release: due = %+v, err %v", due, err)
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
	if r := refusal(t, err); !strings.Contains(r.Msg, "a sweep or another update (pid 100, started 2026-11-21T09:00:00.000Z) holds the lock, and this one waited 0 seconds") ||
		r.Fix != "run `gadfly update` again when that one has ended" {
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

func TestUpdateWaitsAsLongAsTheSettingGives(t *testing.T) {
	m := newMachine(t, "3.4.0")
	m.publish("3.5.0", binary("3.5.0", m.marker, 1), "")
	m.noAttestation()
	m.settings(`{"update": {"lockWaitSeconds": 5}}`)
	path := filepath.Join(settings.BatchStateDir(m.env.Settings), lock.Name)
	if _, err := lock.Take(path, lock.Options{Pid: 100, Now: m.env.Now}); err != nil {
		t.Fatal(err)
	}
	// The sweep is alive for the first three looks, and has ended at the fourth.
	looks := 0
	m.env.Lock.Alive = func(pid int) bool { looks++; return pid == 100 && looks <= 3 }
	got, err := Install(context.Background(), m.env)
	if err != nil || !got.Installed {
		t.Fatalf("result %+v, err %v; want the install after the sweep ended", got, err)
	}
	if looks != 4 {
		t.Errorf("update looked %d times at the holder, want 4", looks)
	}
}

func TestAnUpdateThatWaitedLooksAgain(t *testing.T) {
	// Another update holds the lock. What it does while this one waits is done here in the test for whether
	// the holder is alive, which runs once the wait is over.
	waited := func(t *testing.T, meanwhile func(m *machine)) (*machine, Result, error) {
		m := newMachine(t, "3.4.0")
		m.publish("3.5.0", binary("3.5.0", m.marker, 1), "")
		m.noAttestation()
		path := filepath.Join(settings.BatchStateDir(m.env.Settings), lock.Name)
		if _, err := lock.Take(path, lock.Options{Pid: 100, Now: m.env.Now}); err != nil {
			t.Fatal(err)
		}
		m.env.Lock.Alive = func(int) bool { meanwhile(m); return false }
		got, err := Install(context.Background(), m.env)
		return m, got, err
	}
	t.Run("the other update replaced the binary", func(t *testing.T) {
		m, got, err := waited(t, func(m *machine) {
			if err := os.WriteFile(m.target, []byte(binary("3.5.0", m.marker, 1)), 0o755); err != nil {
				t.Fatal(err)
			}
		})
		if err != nil || got != (Result{From: "3.4.0", To: "3.4.0", Replaced: true}) {
			t.Fatalf("result %+v, err %v", got, err)
		}
		if len(m.called("release", "download")) != 0 {
			t.Error("the release was downloaded a second time")
		}
		// The way back still leads to what was there before the other update, and not to the new release.
		if _, err := os.Stat(filepath.Join(filepath.Dir(m.target), "gadfly.previous")); err == nil {
			t.Error("this update wrote gadfly.previous over the other one's")
		}
		if _, err := os.Stat(m.marker); err == nil {
			t.Error("this update started the steps that follow a second time")
		}
	})
	t.Run("the other update took the release out again", func(t *testing.T) {
		m, got, err := waited(t, func(m *machine) {
			if err := WriteState(m.env.Settings, State{BadTags: []string{"v3.5.0"}}); err != nil {
				t.Fatal(err)
			}
		})
		if err != nil || got != (Result{From: "3.4.0", To: "3.4.0"}) {
			t.Fatalf("result %+v, err %v", got, err)
		}
		if len(m.called("release", "download")) != 0 {
			t.Error("a release that was just recorded as one to skip was downloaded")
		}
		if st, _ := ReadState(m.env.Settings); len(st.BadTags) != 1 {
			t.Errorf("the tags to skip = %q, want the one", st.BadTags)
		}
	})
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
	attested := []standin.Answer{
		{When: []string{"api"}, Stdout: `{"attestations":[{"bundle":{}}]}`},
		{When: []string{"attestation", "verify"}},
	}
	// seen makes a machine that has installed 3.5.0 with an attestation, and now meets another release.
	seen := func(t *testing.T, running, file, release string) *machine {
		m := newMachine(t, running)
		if file != "" {
			m.settings(file)
		}
		if err := WriteState(m.env.Settings, State{AttestedFrom: "3.5.0"}); err != nil {
			t.Fatal(err)
		}
		m.publish(release, binary(release, m.marker, 1), "")
		return m
	}
	t.Run("a pass is recorded, and the next release must have one", func(t *testing.T) {
		m := publish(t, "")
		m.gh.Add("gh", attested...)
		if got, err := Install(context.Background(), m.env); err != nil || !got.Installed {
			t.Fatalf("result %+v, err %v", got, err)
		}
		if st, _ := ReadState(m.env.Settings); st.AttestedFrom != "3.5.0" {
			t.Errorf("the pass was recorded as %q, want the version", st.AttestedFrom)
		}
		// The check is given the archive that was downloaded, on the host that the repository names.
		verified := m.called("attestation", "verify")
		if len(verified) != 1 || len(verified[0]) != 9 || !strings.HasSuffix(verified[0][2], "/gadfly_3.5.0_linux_amd64.tar.gz") ||
			!strings.Contains(verified[0][2], "/.gadfly-update-") ||
			strings.Join(verified[0][3:], " ") != "--repo secondshift-labs/gadfly --predicate-type https://slsa.dev/provenance/v1 --hostname github.com" {
			t.Errorf("the check of the attestation = %q", verified)
		}
		// The next release has none.
		next := seen(t, "3.5.0", "", "3.6.0")
		next.noAttestation()
		before := next.installed()
		_, err := Install(context.Background(), next.env)
		r := refusal(t, err)
		if r.Msg != "v3.6.0 has no attestation, and this machine has installed a release that had one (3.5.0)" {
			t.Errorf("refusal = %+v", r)
		}
		// The way past the rule is not what the refusal offers.
		if strings.Contains(r.Fix, "update.version") || strings.Contains(r.Fix, "settings set") || !strings.Contains(r.Fix, "do not install that release") {
			t.Errorf("the fix = %q", r.Fix)
		}
		if next.installed() != before {
			t.Error("the binary changed")
		}
	})
	t.Run("a later pass does not move the first one", func(t *testing.T) {
		m := seen(t, "3.5.0", "", "3.6.0")
		m.gh.Add("gh", attested...)
		if got, err := Install(context.Background(), m.env); err != nil || !got.Installed {
			t.Fatalf("result %+v, err %v", got, err)
		}
		if st, _ := ReadState(m.env.Settings); st.AttestedFrom != "3.5.0" {
			t.Errorf("the first pass is now %q", st.AttestedFrom)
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
		if st, _ := ReadState(m.env.Settings); st.AttestedFrom != "" {
			t.Errorf("a pass was recorded for an attestation that did not pass: %q", st.AttestedFrom)
		}
	})
	t.Run("the setting can require one from the start", func(t *testing.T) {
		m := publish(t, `{"update": {"attestation": "required"}}`)
		m.noAttestation()
		_, err := Install(context.Background(), m.env)
		if r := refusal(t, err); r.Msg != "v3.5.0 has no attestation, and the setting update.attestation is required" || r.Fix != "gadfly settings set update.attestation when-present" {
			t.Errorf("refusal = %+v", r)
		}
	})
	t.Run("a flavor's word that this gadfly does not know counts as required, and the refusal names it", func(t *testing.T) {
		// Nobody set the mode by its name: a flavor gave a word of a later gadfly, or one with a typing
		// mistake. The refusal has to say so, or the person looks for a setting that nobody made.
		m := publish(t, "")
		m.noAttestation()
		m.env.Settings.Flavor = func(settings.Env, string) (func(string) (any, string, bool), error) {
			return func(key string) (any, string, bool) { return "mandatory", "acme", key == "update.attestation" }, nil
		}
		m.vars["GADFLY_FLAVOR"] = m.release
		_, err := Install(context.Background(), m.env)
		want := `v3.5.0 has no attestation, and the setting update.attestation is required, which stands for "mandatory" of the flavor acme, a word that this gadfly does not know`
		if r := refusal(t, err); r.Msg != want || r.Fix != "mend that word in the flavor's defaults.json, or run `gadfly settings set update.attestation when-present` on this machine" {
			t.Errorf("refusal = %+v, want the message %q", r, want)
		}
	})
	t.Run("the pin goes back past the first attestation", func(t *testing.T) {
		m := seen(t, "3.5.0", `{"update": {"version": "3.4.0", "attestation": "required"}}`, "3.4.0")
		m.noAttestation()
		if got, err := Install(context.Background(), m.env); err != nil || !got.Installed {
			t.Errorf("result %+v, err %v", got, err)
		}
	})
	t.Run("the pin does not go past the rule for a release from after it", func(t *testing.T) {
		for _, release := range []string{"3.5.0", "3.6.0"} {
			m := seen(t, "3.4.0", `{"update": {"version": "`+release+`"}}`, release)
			m.noAttestation()
			before := m.installed()
			_, err := Install(context.Background(), m.env)
			if r := refusal(t, err); !strings.Contains(r.Msg, "v"+release+" has no attestation, and this machine has installed a release that had one") {
				t.Errorf("pinned to %s: refusal = %+v", release, r)
			}
			if m.installed() != before {
				t.Errorf("pinned to %s: the binary changed", release)
			}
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
	t.Run("on a machine that needs one, a question that cannot be asked is refused as that", func(t *testing.T) {
		m := seen(t, "3.5.0", "", "3.6.0")
		m.gh.Add("gh", standin.Answer{When: []string{"api"}, Stderr: "gh: Service Unavailable (HTTP 503)\n", Status: 1})
		_, err := Install(context.Background(), m.env)
		r := refusal(t, err)
		if !strings.Contains(r.Msg, "could not ask GitHub whether v3.6.0 has an attestation, and this machine has installed a release that had one (3.5.0)") ||
			!strings.Contains(r.Msg, "HTTP 503") || r.Fix != "check `gh auth status` and the network, and run `gadfly update` again" {
			t.Errorf("refusal = %+v", r)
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
		"mise/installs/gadfly/3.4.0/gadfly":                         "mise upgrade --bump github:secondshift-labs/gadfly, or mise use -g github:secondshift-labs/gadfly@latest where no mise config names gadfly",
		"data/installs/github-secondshift-labs-gadfly/3.4.0/gadfly": "mise upgrade --bump github:secondshift-labs/gadfly, or mise use -g github:secondshift-labs/gadfly@latest where no mise config names gadfly",
		"usr/local/Cellar/gadfly/3.4.0/bin/gadfly":                  "brew upgrade gadfly",
		"opt/homebrew/Cellar/gadfly/3.4.0/bin/gadfly":               "brew upgrade gadfly",
		"linuxbrew/.linuxbrew/Cellar/gadfly/3.4.0/bin":              "brew upgrade gadfly",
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
		if r := refusal(t, err); r.Fix != fix+", then "+finish {
			t.Errorf("%s: %+v, want the fix %q", path, r, fix)
		}
	}
	// mise's marker in the tool's folder makes any layout and any folder mise's, and names gadfly as mise's
	// config does: an alias, or another backend. A marker that names no tool, or a name that is no tool's,
	// leaves mise's own name.
	for _, c := range []struct{ tool, bin, marker, fix string }{
		{"opt/tools/gadfly-1a2b3c", "4.1.0/gadfly", "short = \"gadfly\"\nfull = \"github:secondshift-labs/gadfly\"\n", "mise upgrade --bump gadfly, or mise use -g github:secondshift-labs/gadfly@latest where no mise config names gadfly"},
		{"x/installs/aqua-secondshift-labs-gadfly", "4.1.0/bin/gadfly", "short = \"aqua:secondshift-labs/gadfly\"\nfull = \"aqua:secondshift-labs/gadfly\"\n", "mise upgrade --bump aqua:secondshift-labs/gadfly, or mise use -g aqua:secondshift-labs/gadfly@latest where no mise config names gadfly"},
		{"y/gadfly", "4.1.0/gadfly", "full = \"github:secondshift-labs/gadfly\"\n", "mise upgrade --bump github:secondshift-labs/gadfly, or mise use -g github:secondshift-labs/gadfly@latest where no mise config names gadfly"},
		{"w/gadfly", "4.1.0/gadfly", "short = \"gadfly; touch pwned\"\nfull = \"github:secondshift-labs/gadfly\"\n", "mise upgrade --bump github:secondshift-labs/gadfly, or mise use -g github:secondshift-labs/gadfly@latest where no mise config names gadfly"},
		// GitHub reads a repository's name in any case, and mise keeps the case it was given.
		{"v/gadfly", "4.1.0/gadfly", "short = \"gadfly\"\nfull = \"github:SecondShift-Labs/Gadfly\"\n", "mise upgrade --bump gadfly, or mise use -g github:SecondShift-Labs/Gadfly@latest where no mise config names gadfly"},
		// A marker with no backend, or one that identifies no tool, says nothing, and the path, which says mise,
		// decides: a GitHub backend with no repository, an empty one, a name with a space, or no backend's kind.
		{"u/mise/installs/gadfly", "3.4.0/gadfly", "short = \"gadfly\"\n", "mise upgrade --bump github:secondshift-labs/gadfly, or mise use -g github:secondshift-labs/gadfly@latest where no mise config names gadfly"},
		{"t/mise/installs/gadfly", "3.4.0/gadfly", "short = \"gadfly\"\nfull = \"github:nobody\"\n", "mise upgrade --bump github:secondshift-labs/gadfly, or mise use -g github:secondshift-labs/gadfly@latest where no mise config names gadfly"},
		{"s/mise/installs/gadfly", "3.4.0/gadfly", "short = \"gadfly\"\nfull = \"github:\"\n", "mise upgrade --bump github:secondshift-labs/gadfly, or mise use -g github:secondshift-labs/gadfly@latest where no mise config names gadfly"},
		{"r/mise/installs/gadfly", "3.4.0/gadfly", "short = \"gadfly\"\nfull = \"core:no de\"\n", "mise upgrade --bump github:secondshift-labs/gadfly, or mise use -g github:secondshift-labs/gadfly@latest where no mise config names gadfly"},
		{"q/mise/installs/gadfly", "3.4.0/gadfly", "short = \"gadfly\"\nfull = \"Git Hub:secondshift-labs/node\"\n", "mise upgrade --bump github:secondshift-labs/gadfly, or mise use -g github:secondshift-labs/gadfly@latest where no mise config names gadfly"},
		// The identity layout keeps the name in .mise-install.toml, in the install's own folder, which below
		// is the tool's.
		{"z/installs/gadfly-hlencrst", "gadfly", "", "mise upgrade --bump gadfly, or mise use -g github:secondshift-labs/gadfly@latest where no mise config names gadfly"},
	} {
		m = newMachine(t, "3.4.0")
		root := filepath.Join(t.TempDir(), c.tool)
		managed := filepath.Join(root, c.bin)
		if err := os.MkdirAll(filepath.Dir(managed), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(managed, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		marker, data := ".mise.backend.toml", c.marker
		if c.marker == "" {
			marker, data = ".mise-install.toml", "digest = \"hlencrst\"\ndir = \"gadfly-hlencrst\"\nrequested_as = \"gadfly\"\n\n[identity]\nbackend = \"github:secondshift-labs/gadfly\"\nversion = \"4.1.0\"\n"
		}
		if err := os.WriteFile(filepath.Join(root, marker), []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
		m.env.Executable = func() (string, error) { return managed, nil }
		_, err = Install(context.Background(), m.env)
		if r := refusal(t, err); r.Fix != c.fix+", then "+finish || !strings.Contains(r.Msg, "was installed by mise") {
			t.Errorf("%s with a marker: %+v, want the fix %q", c.tool, r, c.fix)
		}
	}
	// Another tool's marker never lifts the refusal of a path that says mise: one inside another tool's mise
	// install, or one that somebody put in a shared folder above mise's installs folder, whose own tool folder
	// holds no marker.
	for _, c := range []struct{ path, marker string }{
		{"mise/installs/node/22.1.0/bin/gadfly", "mise/installs/node/.mise.backend.toml"},
		{"shared/mise/installs/gadfly/3.4.0/gadfly", "shared/.mise.backend.toml"},
	} {
		m = newMachine(t, "3.4.0")
		top := t.TempDir()
		managed := filepath.Join(top, c.path)
		if err := os.MkdirAll(filepath.Dir(managed), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(managed, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(top, c.marker), []byte("short = \"node\"\nfull = \"core:node\"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		m.env.Executable = func() (string, error) { return managed, nil }
		_, err = Install(context.Background(), m.env)
		if r := refusal(t, err); r.Fix != "mise upgrade --bump github:secondshift-labs/gadfly, or mise use -g github:secondshift-labs/gadfly@latest where no mise config names gadfly, then gadfly update" {
			t.Errorf("%s below another tool's marker: %+v", c.path, r)
		}
	}
	// Homebrew's Cellar is Homebrew's whatever marker sits above it.
	m = newMachine(t, "3.4.0")
	cellarTop := t.TempDir()
	cellar := filepath.Join(cellarTop, "opt/homebrew/Cellar/gadfly/3.4.0/bin/gadfly")
	if err := os.MkdirAll(filepath.Dir(cellar), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cellar, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cellarTop, "opt/homebrew/.mise.backend.toml"), []byte("full = \"core:node\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m.env.Executable = func() (string, error) { return cellar, nil }
	_, err = Install(context.Background(), m.env)
	if r := refusal(t, err); r.Fix != "brew upgrade gadfly, then gadfly update" {
		t.Errorf("Homebrew's Cellar below another tool's marker: %+v", r)
	}
	// A binary that somebody put into Homebrew's bin folder is not Homebrew's, and is updated like any other.
	// So is one in a folder of one's own whose name ends as mise's folder for gadfly does, one below another
	// tool's marker away from mise's installs folder, and one below a pipe in a marker's place, which the look
	// must not wait on.
	for _, path := range []string{"opt/homebrew/bin/gadfly", "bin/vendor-secondshift-labs-gadfly/gadfly", "tools/gadfly-helper/1.0.0/gadfly", "piped/4.1.0/gadfly"} {
		m = newMachine(t, "3.4.0")
		top := t.TempDir()
		byHand := filepath.Join(top, path)
		if err := os.MkdirAll(filepath.Dir(byHand), 0o755); err != nil {
			t.Fatal(err)
		}
		switch {
		case strings.HasPrefix(path, "tools/gadfly-helper/"):
			// A repository whose name starts as gadfly's is another tool.
			if err := os.WriteFile(filepath.Join(top, "tools/gadfly-helper/.mise.backend.toml"), []byte("full = \"github:secondshift-labs/gadfly-helper\"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		case strings.HasPrefix(path, "piped/"):
			if err := unix.Mkfifo(filepath.Join(top, "piped/.mise.backend.toml"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(byHand, []byte(binary("3.4.0", m.marker, 1)), 0o755); err != nil {
			t.Fatal(err)
		}
		m.env.Executable = func() (string, error) { return byHand, nil }
		m.publish("3.5.0", binary("3.5.0", m.marker, 1), "")
		m.noAttestation()
		if got, err := Install(context.Background(), m.env); err != nil || !got.Installed {
			t.Errorf("a binary in %s: %+v, %v", path, got, err)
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

// signature is what the stand-in codesign knows about one binary.
type signature struct {
	// shown is what `codesign -dv` prints for it, and status is that call's exit status.
	shown  string
	status int
	// team is the Developer ID team whose requirement the binary meets. With no text it meets none.
	team string
}

// developerID is a binary that a Developer ID of the team signed.
func developerID(team string) signature {
	return signature{shown: "Executable=/x\nIdentifier=gadfly\nTeamIdentifier=" + team + "\n", team: team}
}

// forged is a binary with an ad-hoc signature whose text names the team. codesign shows the team, and the
// binary meets no team's requirement.
func forged(team string) signature {
	return signature{shown: "Executable=/x\nIdentifier=x\nTeamIdentifier=" + team + "\nSignature=adhoc\nTeamIdentifier=not set\n"}
}

var unsigned = signature{shown: "code object is not signed at all\n", status: 1}

// codesign makes a stand-in that tells the two binaries apart by their path, as the real one reads the file
// that it is given: the new binary is in the folder that update makes beside the running one.
func (m *machine) codesign(running, fresh signature) {
	quote := func(s string) string { return "'" + s + "'" }
	set := func(s signature) string {
		return "shown=" + quote(s.shown) + "; status=" + string(rune('0'+s.status)) + "; team=" + quote(s.team)
	}
	m.gh.Add("codesign", standin.Answer{Run: `for path in "$@"; do :; done
case "$path" in
*/.gadfly-update-*/gadfly) ` + set(fresh) + ` ;;
*) ` + set(running) + ` ;;
esac
case "$1" in
-dv)
  printf '%s' "$shown" >&2
  exit "$status" ;;
--verify)
  if [ -n "$team" ]; then
    case "$3" in
    *'certificate leaf[subject.OU] = "'"$team"'"') exit 0 ;;
    esac
  fi
  echo 'test-requirement: code failed to satisfy specified code requirement(s)' >&2
  exit 3 ;;
esac
exit 64
`})
}

func TestOnMacOSTheNewBinaryCarriesTheSameDeveloperID(t *testing.T) {
	const team, other = "ABCDE12345", "ZZZZZ99999"
	refused := "the new binary carries no valid signature of the Developer ID team " + team + ", which signed this gadfly"
	skipped := "this gadfly carries no Developer ID signature, so the signer of the new binary is not checked\n"
	for name, c := range map[string]struct {
		running, fresh signature
		refused, says  string
	}{
		"the same team":         {developerID(team), developerID(team), "", ""},
		"another team":          {developerID(team), developerID(other), refused, ""},
		"a new binary unsigned": {developerID(team), unsigned, refused, ""},
		// What codesign shows for the new binary is never read. Only its signature counts.
		"a new binary that only names the team": {developerID(team), forged(team), refused, ""},
		// A running binary that no Developer ID signed asks nothing of the new one, and the output says so.
		"the running one unsigned":            {unsigned, developerID(other), "", skipped},
		"the running one only names the team": {forged(team), developerID(other), "", skipped},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMachine(t, "3.4.0")
			// publish names the archive for Linux, and this machine is a Mac.
			m.publish("3.5.0", binary("3.5.0", m.marker, 1), "")
			if err := os.Rename(filepath.Join(m.release, archiveName("3.5.0", "linux", "amd64")), filepath.Join(m.release, archiveName("3.5.0", "darwin", "arm64"))); err != nil {
				t.Fatal(err)
			}
			sums, _ := os.ReadFile(filepath.Join(m.release, "checksums.txt"))
			if err := os.WriteFile(filepath.Join(m.release, "checksums.txt"), []byte(strings.ReplaceAll(string(sums), "linux_amd64", "darwin_arm64")), 0o644); err != nil {
				t.Fatal(err)
			}
			m.env.GOOS, m.env.GOARCH = "darwin", "arm64"
			m.noAttestation()
			m.codesign(c.running, c.fresh)
			before := m.installed()
			got, err := Install(context.Background(), m.env)
			if c.refused == "" {
				if err != nil || !got.Installed {
					t.Fatalf("result %+v, err %v", got, err)
				}
			} else {
				if r := refusal(t, err); r.Msg != c.refused {
					t.Errorf("refusal = %+v, want %q", r, c.refused)
				}
				if m.installed() != before {
					t.Error("the binary changed")
				}
				if _, err := os.Stat(m.marker); err == nil {
					t.Error("the new binary ran")
				}
			}
			if c.says != "" && !strings.Contains(m.out.String(), c.says) {
				t.Errorf("the output lacks %q:\n%s", c.says, m.out)
			}
		})
	}
}

func TestTheSignerCheckAsksAboutEachBinaryByItsPath(t *testing.T) {
	m := newMachine(t, "3.4.0")
	m.env.GOOS = "darwin"
	m.codesign(developerID("ABCDE12345"), developerID("ABCDE12345"))
	fresh := filepath.Join(filepath.Dir(m.target), ".gadfly-update-1", "gadfly")
	if err := sameSigner(context.Background(), m.env, fresh, m.target); err != nil {
		t.Fatal(err)
	}
	// The team is read from the running binary and checked there, and then the new binary is held to it.
	must := "-R=" + requirement("ABCDE12345")
	want := [][]string{
		{"-dv", "--verbose=4", m.target},
		{"--verify", "--strict", must, m.target},
		{"--verify", "--strict", must, fresh},
	}
	got := m.gh.Calls("codesign")
	if len(got) != len(want) {
		t.Fatalf("calls = %q, want %q", got, want)
	}
	for i := range want {
		if strings.Join(got[i], "\x00") != strings.Join(want[i], "\x00") {
			t.Errorf("call %d = %q, want %q", i+1, got[i], want[i])
		}
	}
	// The requirement asks for Apple's root, the Developer ID certificates and the team, and not for the
	// team alone.
	for _, part := range []string{"anchor apple generic", "certificate 1[field.1.2.840.113635.100.6.2.6] exists", "certificate leaf[field.1.2.840.113635.100.6.1.13] exists", `certificate leaf[subject.OU] = "ABCDE12345"`} {
		if !strings.Contains(must, part) {
			t.Errorf("the requirement lacks %q", part)
		}
	}
	// On another system nothing is asked.
	m.env.GOOS = "linux"
	if err := sameSigner(context.Background(), m.env, fresh, m.target); err != nil || len(m.gh.Calls("codesign")) != len(want) {
		t.Errorf("on Linux: err %v, calls %q", err, m.gh.Calls("codesign"))
	}
	// A codesign that fails for a reason of its own is a fault, and not a binary that is not signed.
	broken := newMachine(t, "3.4.0")
	broken.env.GOOS = "darwin"
	broken.gh.Add("codesign", standin.Answer{Stderr: "/x: No such file or directory\n", Status: 1})
	err := sameSigner(context.Background(), broken.env, fresh, broken.target)
	var r *Refusal
	if err == nil || errors.As(err, &r) || !strings.Contains(err.Error(), "exited with status 1") {
		t.Errorf("err = %v, want a fault", err)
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
	t.Run("what a failed command printed after its first line goes below the harness's line", func(t *testing.T) {
		// A program that died prints the place in its code first. In the background the log is the one
		// place that keeps the rest.
		m := newMachine(t, "3.5.0")
		m.gh.Add("pi", standin.Answer{When: []string{"list"}, Status: 1,
			Stderr: "file:///opt/pi/chunk.js:47\n\nError: the registry answered 503\n    at list (file:///opt/pi/chunk.js:47:9)\n"})
		failed, err := Plugins(context.Background(), m.env)
		if err != nil || failed != 1 {
			t.Fatalf("failed %d, err %v", failed, err)
		}
		want := "pi: the plugin was not installed: `pi list` exited with status 1: file:///opt/pi/chunk.js:47\n" +
			"  Error: the registry answered 503\n" +
			"      at list (file:///opt/pi/chunk.js:47:9)\n"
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
	t.Run("a flavor that names only harnesses of a later gadfly installs into none, and the line says why", func(t *testing.T) {
		// The second line says what installs the plugin all the same. It names the harnesses that this
		// machine has on PATH, and none where it has none.
		for _, here := range []string{"claude", ""} {
			m := newMachine(t, "3.5.0")
			named := "<harness>"
			if here != "" {
				m.gh.Add(here, claudeOld...)
				named = here
			}
			m.env.Settings.Flavor = func(settings.Env, string) (func(string) (any, string, bool), error) {
				return func(key string) (any, string, bool) {
					return []any{"cluade", "a-later-harness"}, "acme", key == "update.harnesses"
				}, nil
			}
			m.vars["GADFLY_FLAVOR"] = m.release
			want := "no harness to install the plugin into: the flavor acme gives update.harnesses \"cluade\", \"a-later-harness\", which this gadfly does not know\n" +
				"to install it, mend those words in the flavor's defaults.json, or run `gadfly settings set update.harnesses " + named + "` on this machine\n"
			if failed, err := Plugins(context.Background(), m.env); err != nil || failed != 0 || m.out.String() != want {
				t.Errorf("with %q on PATH: failed %d, err %v, output %q, want %q", here, failed, err, m.out, want)
			}
			if calls := m.gh.Calls("claude"); len(calls) != 0 {
				t.Errorf("claude was called, and the flavor named no harness that this gadfly knows: %q", calls)
			}
		}
	})
	t.Run("the sweep's lock is held while a harness is changed", func(t *testing.T) {
		m := newMachine(t, "3.5.0")
		m.settings(`{"update": {"lockWaitSeconds": 0}}`)
		path := filepath.Join(settings.BatchStateDir(m.env.Settings), lock.Name)
		// The harness sees the lock while its command runs. The add is the one that is asked, because an
		// install into Claude Code goes on after a remove that failed.
		m.gh.Add("claude", claudeOld[0], claudeOld[1],
			standin.Answer{When: []string{"plugin", "marketplace", "add"}, Run: `[ -f '` + path + `' ] || { echo 'no lock is held' >&2; exit 1; }`},
			standin.Answer{When: []string{"plugin"}},
		)
		if failed, err := Plugins(context.Background(), m.env); err != nil || failed != 0 {
			t.Fatalf("failed %d, err %v, output:\n%s", failed, err, m.out)
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Error("the sweep's lock was left behind")
		}
		// A sweep that runs keeps the plugins as they are.
		if _, err := lock.Take(path, lock.Options{Pid: 100, Now: m.env.Now}); err != nil {
			t.Fatal(err)
		}
		m.env.Lock.Alive = func(pid int) bool { return pid == 100 }
		calls := len(m.gh.Calls("claude"))
		_, err := Plugins(context.Background(), m.env)
		if r := refusal(t, err); !strings.Contains(r.Msg, "a sweep or another update (pid 100, ") || r.Fix != "run `gadfly update --plugins` again when that one has ended" {
			t.Errorf("refusal = %+v", r)
		}
		if len(m.gh.Calls("claude")) != calls {
			t.Error("a harness was called while a sweep held the lock")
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
	m.settings(`{"update": {"auto": false}}`)
	m.gh.Add("gh", standin.Answer{When: []string{"release", "view"}, Stdout: `{"tagName":"v3.5.0"}`})
	now := m.env.Now()
	m.env.Now = func() time.Time { return now }
	if got := after(m); got != "gadfly 3.5.0 is out, and this is 3.4.0; run `gadfly update`" {
		t.Errorf("the first notice = %q", got)
	}
	// Within the hours, there is no second look and no second line.
	now = now.Add(23 * time.Hour)
	if got := after(m); got != "" {
		t.Errorf("a notice within the hours = %q", got)
	}
	if calls := m.gh.Calls("gh"); len(calls) != 1 {
		t.Errorf("gh was called %d times, want once", len(calls))
	}
	now = now.Add(2 * time.Hour)
	if got := after(m); got == "" {
		t.Error("no notice after the hours")
	}
	st, _ := ReadState(m.env.Settings)
	if st.Latest != "v3.5.0" || st.CheckedAt != now.UTC().Format(time.RFC3339) || st.Auto != nil {
		t.Errorf("state = %+v", st)
	}
}

func TestTheNoticeObeysItsSettings(t *testing.T) {
	// The hours between two looks.
	m := newMachine(t, "3.4.0")
	m.settings(`{"update": {"auto": false, "noticeHours": 2}}`)
	m.gh.Add("gh", standin.Answer{When: []string{"release", "view"}, Stdout: `{"tagName":"v3.5.0"}`})
	now := m.env.Now()
	m.env.Now = func() time.Time { return now }
	if got := after(m); got == "" {
		t.Fatal("no first notice")
	}
	now = now.Add(time.Hour)
	if got := after(m); got != "" {
		t.Errorf("a notice after one hour of two = %q", got)
	}
	now = now.Add(2 * time.Hour)
	if got := after(m); got == "" {
		t.Error("no notice after the two hours")
	}

	// The seconds that a look may take. A gh that hangs is given up on, and the look is recorded.
	slow := newMachine(t, "3.4.0")
	slow.settings(`{"update": {"noticeSeconds": 1}}`)
	slow.gh.Add("gh", standin.Answer{When: []string{"release", "view"}, Run: "/bin/sleep 20"})
	back := slow.background()
	started := time.Now()
	if got := after(slow); got != "" || len(back.started) != 0 {
		t.Errorf("from a gh that hangs: %q, and %d updates started", got, len(back.started))
	}
	if took := time.Since(started); took > 10*time.Second {
		t.Errorf("the look took %s, and the setting gives it one second", took)
	}
	if st, _ := ReadState(slow.env.Settings); st.CheckedAt == "" {
		t.Error("a look that was given up on was not recorded")
	}
}

func TestACommandIsSilentAndStartsNoUpdate(t *testing.T) {
	for name, c := range map[string]struct {
		running, file string
		gh            standin.Answer
		// looks is how often gh is asked.
		looks int
	}{
		"nothing newer":                       {"3.5.0", "", standin.Answer{Stdout: `{"tagName":"v3.5.0"}`}, 1},
		"a failure":                           {"3.4.0", "", standin.Answer{Stderr: "no network\n", Status: 1}, 1},
		"both turned off":                     {"3.4.0", `{"update": {"auto": false, "notice": false}}`, standin.Answer{Stdout: `{"tagName":"v3.5.0"}`}, 0},
		"a machine at its pin":                {"3.4.0", `{"update": {"version": "3.4.0"}}`, standin.Answer{Stdout: `{"tagName":"v3.4.0"}`}, 1},
		"a pin, and no update of its own":     {"3.4.0", `{"update": {"auto": false, "version": "3.3.0"}}`, standin.Answer{Stdout: `{"tagName":"v3.3.0"}`}, 0},
		"a build from a clone":                {"dev", "", standin.Answer{Stdout: `{"tagName":"v3.5.0"}`}, 0},
		"settings that cannot be read":        {"3.4.0", `{"update": `, standin.Answer{Stdout: `{"tagName":"v3.5.0"}`}, 0},
		"a setting of the wrong kind":         {"3.4.0", `{"update": {"auto": "yes"}}`, standin.Answer{Stdout: `{"tagName":"v3.5.0"}`}, 0},
		"a release that names no tag":         {"3.4.0", "", standin.Answer{Stdout: `{}`}, 1},
		"a release that is not three numbers": {"3.4.0", "", standin.Answer{Stdout: `{"tagName":"v3.5.0-rc.1"}`}, 1},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMachine(t, c.running)
			if c.file != "" {
				m.settings(c.file)
			}
			m.gh.Add("gh", c.gh)
			back := m.background()
			if got := after(m); got != "" || len(back.started) != 0 {
				t.Errorf("lines %q, and %d updates started", got, len(back.started))
			}
			if calls := m.gh.Calls("gh"); len(calls) != c.looks {
				t.Errorf("gh was asked %d times, want %d: %q", len(calls), c.looks, calls)
			}
			if st, _ := ReadState(m.env.Settings); st.Auto != nil {
				t.Errorf("the state records an update: %+v", st.Auto)
			}
		})
	}
	// A look that failed is recorded too, so that a machine with no network does not wait at every command.
	m := newMachine(t, "3.4.0")
	m.gh.Add("gh", standin.Answer{Stderr: "no network\n", Status: 1})
	m.background()
	after(m)
	after(m)
	if calls := m.gh.Calls("gh"); len(calls) != 1 {
		t.Errorf("gh was called %d times after a failure, want once", len(calls))
	}
}

func TestAMachineThatCannotRecordALookMakesNone(t *testing.T) {
	// A harness's sandbox can keep the state folder from being written. The look is recorded before it is
	// made, so such a machine asks GitHub nothing, at this command and at every later one.
	m := newMachine(t, "3.4.0")
	m.gh.Add("gh", standin.Answer{When: []string{"release", "view"}, Stdout: `{"tagName":"v3.5.0"}`})
	back := m.background()
	// The folder above the state folder takes no new entry, so the state reads as new and cannot be written.
	above := filepath.Dir(settings.StateDir(m.env.Settings))
	if err := os.MkdirAll(above, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(above, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(above, 0o755) })
	if os.Geteuid() == 0 {
		t.Skip("the superuser writes into a folder of any mode")
	}
	if _, err := ReadState(m.env.Settings); err != nil {
		t.Fatalf("the state does not read as new: %v", err)
	}
	for range 2 {
		if got := after(m); got != "" || len(back.started) != 0 || len(m.gh.Calls("gh")) != 0 {
			t.Errorf("lines %q, %d updates started, gh asked %d times", got, len(back.started), len(m.gh.Calls("gh")))
		}
	}
}

func TestACommandStartsTheUpdateInTheBackground(t *testing.T) {
	m := newMachine(t, "3.4.0")
	m.gh.Add("gh", standin.Answer{When: []string{"release", "view"}, Stdout: `{"tagName":"v3.5.0"}`})
	back := m.background()
	now := m.env.Now()
	m.env.Now = func() time.Time { return now }
	// The update reads the state and writes it again, so the record is in the file before the process starts.
	onRecord := false
	back.before = func() {
		st, err := ReadState(m.env.Settings)
		onRecord = err == nil && st.Auto != nil && st.Auto.Tag == "v3.5.0"
	}
	if got := after(m); got != "gadfly 3.5.0 is out, and this is 3.4.0; it is being installed in the background" {
		t.Errorf("the line = %q", got)
	}
	if !onRecord {
		t.Error("the update was started before the state recorded it")
	}
	// It starts the binary that runs, by its real path, with the one word, in the state folder, and with
	// its output in the log.
	target, err := filepath.EvalSymlinks(m.target)
	if err != nil {
		t.Fatal(err)
	}
	state := settings.StateDir(m.env.Settings)
	if len(back.started) != 1 || back.started[0].Name != target || strings.Join(back.started[0].Args, " ") != "update" ||
		back.started[0].Dir != state || back.started[0].Env != nil || back.logs[0] != filepath.Join(state, "update.log") {
		t.Fatalf("started %+v, with the logs %q", back.started, back.logs)
	}
	st, _ := ReadState(m.env.Settings)
	at := now.UTC().Format(time.RFC3339)
	if st.Auto == nil || *st.Auto != (Auto{StartedAt: at, From: "3.4.0", Tag: "v3.5.0"}) || st.CheckedAt != at {
		t.Errorf("state = %+v, auto %+v", st, st.Auto)
	}
	// The log's first line says when, by which version and for which release.
	if text, _ := os.ReadFile(LogPath(m.env.Settings)); string(text) != at+" gadfly 3.4.0 starts `gadfly update` for v3.5.0\n" {
		t.Errorf("the log = %q", text)
	}
	// Within the hours no command looks again, so none starts a second update.
	now = now.Add(23 * time.Hour)
	if got := AfterCommand(context.Background(), m.env, false); len(got) != 0 || len(back.started) != 1 || len(m.gh.Calls("gh")) != 1 {
		t.Errorf("within the hours: lines %q, %d updates, %d looks", got, len(back.started), len(m.gh.Calls("gh")))
	}

	// With nobody to read stderr, the update starts all the same, and no line is returned.
	quiet := newMachine(t, "3.4.0")
	quiet.gh.Add("gh", standin.Answer{When: []string{"release", "view"}, Stdout: `{"tagName":"v3.5.0"}`})
	back = quiet.background()
	if got := AfterCommand(context.Background(), quiet.env, false); len(got) != 0 || len(back.started) != 1 {
		t.Errorf("with no terminal: lines %q, %d updates started", got, len(back.started))
	}

	// An update that an earlier command started may still be at work. No second one starts beside it, and
	// nothing is said, although the look is due.
	busy := newMachine(t, "3.4.0")
	busy.gh.Add("gh", standin.Answer{When: []string{"release", "view"}, Stdout: `{"tagName":"v3.5.0"}`})
	back = busy.background()
	earlier := Auto{StartedAt: busy.env.Now().Add(-29 * time.Minute).UTC().Format(time.RFC3339), From: "3.4.0", Tag: "v3.5.0"}
	if err := WriteState(busy.env.Settings, State{Auto: &earlier}); err != nil {
		t.Fatal(err)
	}
	if got := after(busy); got != "" || len(back.started) != 0 {
		t.Errorf("beside an update at work: %q, %d updates started", got, len(back.started))
	}
	if st, _ := ReadState(busy.env.Settings); st.Auto == nil || *st.Auto != earlier {
		t.Errorf("the record of the update at work = %+v", st.Auto)
	}
}

func TestCommandsThatEndAtOneTimeStartOneUpdate(t *testing.T) {
	// Reviews that start together each run a command at the same moment. One of them makes the look, so gh
	// is asked once and one update starts.
	for round := range 10 {
		m := newMachine(t, "3.4.0")
		m.gh.Add("gh", standin.Answer{When: []string{"release", "view"}, Stdout: `{"tagName":"v3.5.0"}`})
		back := m.background()
		// The lock of the real process: a holder that is this process counts as alive.
		m.env.Lock = lock.Options{}
		var wg sync.WaitGroup
		gate := make(chan struct{})
		for range 8 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-gate
				AfterCommand(context.Background(), m.env, false)
			}()
		}
		close(gate)
		wg.Wait()
		if len(back.started) != 1 || len(m.gh.Calls("gh")) != 1 {
			t.Fatalf("round %d: %d updates started and gh asked %d times, want one of each", round, len(back.started), len(m.gh.Calls("gh")))
		}
		// The lock is gone once the commands have ended.
		if _, err := os.Stat(filepath.Join(settings.StateDir(m.env.Settings), "update.lock")); err == nil {
			t.Fatalf("round %d: the lock of the look was left behind", round)
		}
	}
}

func TestALockOfTheLookThatWasLeftBehindIsTakenOver(t *testing.T) {
	// The lock is held for one read and one write. One that a command left as it died would stop every later
	// look, and no line would say so. After a minute it is cleared, whatever it holds.
	alive := `{"pid":` + strconv.Itoa(os.Getpid()) + `,"started_at":"2026-11-21T08:00:00.000Z"}` + "\n"
	scene := func(t *testing.T, lockText string, age time.Duration, takeover bool) (*machine, *recorder, string) {
		m := newMachine(t, "3.4.0")
		m.gh.Add("gh", standin.Answer{When: []string{"release", "view"}, Stdout: `{"tagName":"v3.5.0"}`})
		back := m.background()
		// The lock of the real process, so that a holder with this process's id counts as alive.
		m.env.Lock = lock.Options{}
		state := settings.StateDir(m.env.Settings)
		if err := os.MkdirAll(state, 0o755); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(state, "update.lock")
		if err := os.WriteFile(path, []byte(lockText), 0o644); err != nil {
			t.Fatal(err)
		}
		old := time.Now().Add(-age)
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
		if takeover {
			if err := os.Mkdir(path+".takeover", 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(path+".takeover", old, old); err != nil {
				t.Fatal(err)
			}
		}
		return m, back, path
	}
	for name, c := range map[string]struct {
		text     string
		takeover bool
		age      time.Duration
	}{
		"an empty file":               {"", false, 2 * time.Minute},
		"a file that names no holder": {"not a lock\n", false, 2 * time.Minute},
		// A file from a clock that ran ahead is nobody's either.
		"an empty file from an hour ahead":            {"", false, -time.Hour},
		"a live holder from an hour ahead":            {alive, false, -time.Hour},
		"a holder whose id a live process has":        {alive, false, 2 * time.Minute},
		"a holder that is gone, and a takeover":       {`{"pid":999999,"started_at":"2026-11-21T08:00:00.000Z"}` + "\n", true, 2 * time.Minute},
		"a file that names no holder, and a takeover": {"", true, 2 * time.Minute},
	} {
		t.Run(name, func(t *testing.T) {
			m, back, path := scene(t, c.text, c.age, c.takeover)
			AfterCommand(context.Background(), m.env, false)
			if len(back.started) != 1 || len(m.gh.Calls("gh")) != 1 {
				t.Errorf("%d updates started and gh asked %d times, want one of each", len(back.started), len(m.gh.Calls("gh")))
			}
			for _, left := range []string{path, path + ".takeover"} {
				if _, err := os.Stat(left); err == nil {
					t.Errorf("%s is still there", left)
				}
			}
		})
	}

	// A lock that another command holds at this moment is left alone. This command makes no look and records
	// none, so the next command makes it.
	m, back, path := scene(t, alive, 0, false)
	AfterCommand(context.Background(), m.env, false)
	if st, _ := ReadState(m.env.Settings); len(back.started) != 0 || len(m.gh.Calls("gh")) != 0 || st.CheckedAt != "" {
		t.Errorf("beside a held lock: %d updates started, gh asked %d times, a look on record at %q", len(back.started), len(m.gh.Calls("gh")), st.CheckedAt)
	}
	if text, err := os.ReadFile(path); err != nil || string(text) != alive {
		t.Errorf("the held lock: %q, %v", text, err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	AfterCommand(context.Background(), m.env, false)
	if len(back.started) != 1 || len(m.gh.Calls("gh")) != 1 {
		t.Errorf("once the lock is free: %d updates started and gh asked %d times, want one of each", len(back.started), len(m.gh.Calls("gh")))
	}

	// The folder of a takeover that never ended, beside a lock that a command holds at this moment. The
	// folder goes, and the lock stays its holder's: the second try distrusts only a holder that it found in
	// an old file.
	m, back, path = scene(t, alive, 0, false)
	if err := os.Mkdir(path+".takeover", 0o755); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-2 * time.Minute)
	if err := os.Chtimes(path+".takeover", old, old); err != nil {
		t.Fatal(err)
	}
	AfterCommand(context.Background(), m.env, false)
	if len(back.started) != 0 || len(m.gh.Calls("gh")) != 0 {
		t.Errorf("beside a held lock and an old takeover: %d updates started, gh asked %d times", len(back.started), len(m.gh.Calls("gh")))
	}
	if text, err := os.ReadFile(path); err != nil || string(text) != alive {
		t.Errorf("the held lock, beside an old takeover: %q, %v", text, err)
	}
	if _, err := os.Stat(path + ".takeover"); err == nil {
		t.Error("the old takeover's folder is still there")
	}
}

func TestCommandsThatFindOneLockLeftBehindStartOneUpdate(t *testing.T) {
	// Each of the commands that end at one time finds the same old lock. One of them ends with the lock.
	for round := range 10 {
		m := newMachine(t, "3.4.0")
		m.gh.Add("gh", standin.Answer{When: []string{"release", "view"}, Stdout: `{"tagName":"v3.5.0"}`})
		back := m.background()
		m.env.Lock = lock.Options{}
		state := settings.StateDir(m.env.Settings)
		if err := os.MkdirAll(state, 0o755); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(state, "update.lock")
		if err := os.WriteFile(path, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		old := time.Now().Add(-2 * time.Minute)
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		gate := make(chan struct{})
		for range 8 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-gate
				AfterCommand(context.Background(), m.env, false)
			}()
		}
		close(gate)
		wg.Wait()
		if len(back.started) > 1 || len(m.gh.Calls("gh")) > 1 {
			t.Fatalf("round %d: %d updates started and gh asked %d times, want one of each at most", round, len(back.started), len(m.gh.Calls("gh")))
		}
	}
}

func TestACommandWithNothingToDoTakesNoLock(t *testing.T) {
	// An update is on record and may still be at work, and the look is not due. A command at a terminal has
	// no word to say yet. It takes no lock, which a folder that takes no new entry shows, and it changes
	// nothing.
	m := newMachine(t, "3.4.0")
	m.background()
	at := m.env.Now().Add(-time.Minute).UTC().Format(time.RFC3339)
	if err := WriteState(m.env.Settings, State{CheckedAt: at, Auto: &Auto{StartedAt: at, From: "3.4.0", Tag: "v3.5.0"}}); err != nil {
		t.Fatal(err)
	}
	state := settings.StateDir(m.env.Settings)
	before, err := os.ReadFile(filepath.Join(state, "update.json"))
	if err != nil {
		t.Fatal(err)
	}
	locks := 0
	m.env.Lock = lock.Options{Now: func() time.Time { locks++; return time.Now() }}
	if got := after(m); got != "" || locks != 0 {
		t.Errorf("lines %q, and the lock was taken %d times", got, locks)
	}
	if now, _ := os.ReadFile(filepath.Join(state, "update.json")); string(now) != string(before) {
		t.Errorf("update.json changed:\n%s", now)
	}
}

func TestTheUpdateInTheBackgroundObeysItsSettings(t *testing.T) {
	latest := standin.Answer{When: []string{"release", "view"}, Stdout: `{"tagName":"v3.5.0"}`}
	// Turned off, a command says that a release is out, and starts nothing.
	off := newMachine(t, "3.4.0")
	off.settings(`{"update": {"auto": false}}`)
	off.gh.Add("gh", latest)
	back := off.background()
	if got := after(off); got != "gadfly 3.5.0 is out, and this is 3.4.0; run `gadfly update`" || len(back.started) != 0 {
		t.Errorf("turned off: %q, %d updates started", got, len(back.started))
	}
	// With the notice turned off, the update starts with no line that would follow it elsewhere.
	silent := newMachine(t, "3.4.0")
	silent.settings(`{"update": {"notice": false}}`)
	silent.gh.Add("gh", latest)
	back = silent.background()
	if got := after(silent); got != "gadfly 3.5.0 is out, and this is 3.4.0; it is being installed in the background" || len(back.started) != 1 {
		t.Errorf("with the notice off: %q, %d updates started", got, len(back.started))
	}

	// A pin that names another release than the one that runs is installed too, an earlier one as well. gh
	// is asked for that release, and the line does not call it out.
	pinned := newMachine(t, "3.4.0")
	pinned.settings(`{"update": {"version": "3.3.0"}}`)
	pinned.gh.Add("gh", standin.Answer{When: []string{"release", "view", "v3.3.0"}, Stdout: `{"tagName":"v3.3.0"}`})
	back = pinned.background()
	if got := after(pinned); got != "the setting update.version names 3.3.0, and this is 3.4.0; it is being installed in the background" || len(back.started) != 1 {
		t.Errorf("a pin: %q, %d updates started", got, len(back.started))
	}
	if st, _ := ReadState(pinned.env.Settings); st.Latest != "" || st.Auto == nil || st.Auto.Tag != "v3.3.0" {
		t.Errorf("a pin: state = %+v, auto %+v; the pinned release is not the latest one", st, st.Auto)
	}

	// Where update would refuse the binary's place, a command starts none, and names what a person can run:
	// the command of the tool that installed the binary, which update would name too. A MISE_DATA_DIR of
	// one's own keeps mise's name for gadfly's folder.
	for tool, run := range map[string]string{
		"mise/installs/gadfly/3.4.0":                         "run `mise upgrade --bump github:secondshift-labs/gadfly`, or `mise use -g github:secondshift-labs/gadfly@latest` where no mise config names gadfly",
		"data/installs/github-secondshift-labs-gadfly/3.4.0": "run `mise upgrade --bump github:secondshift-labs/gadfly`, or `mise use -g github:secondshift-labs/gadfly@latest` where no mise config names gadfly",
		"Cellar/gadfly/3.4.0/bin":                            "run `brew upgrade gadfly`",
		"tools/aliased/3.4.0":                                "run `mise upgrade --bump gadfly`, or `mise use -g github:secondshift-labs/gadfly@latest` where no mise config names gadfly",
	} {
		kept := newMachine(t, "3.4.0")
		kept.gh.Add("gh", latest)
		back = kept.background()
		dir := filepath.Join(filepath.Dir(kept.target), tool)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if strings.HasPrefix(tool, "tools/aliased/") {
			// mise's marker, in the tool's folder, names gadfly by the config's alias.
			if err := os.WriteFile(filepath.Join(filepath.Dir(dir), ".mise.backend.toml"), []byte("short = \"gadfly\"\nfull = \"github:secondshift-labs/gadfly\"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		elsewhere := filepath.Join(dir, "gadfly")
		if err := os.WriteFile(elsewhere, []byte(binary("3.4.0", kept.marker, 1)), 0o755); err != nil {
			t.Fatal(err)
		}
		kept.env.Executable = func() (string, error) { return elsewhere, nil }
		if got := after(kept); got != "gadfly 3.5.0 is out, and this is 3.4.0; "+run+", then `"+finish+"`" || len(back.started) != 0 {
			t.Errorf("under %s: %q, %d updates started", tool, got, len(back.started))
		}
		if st, _ := ReadState(kept.env.Settings); st.Auto != nil {
			t.Errorf("under %s: the state records an update: %+v", tool, st.Auto)
		}
	}

	// A process that cannot be started leaves no record behind, and the line is the notice.
	broken := newMachine(t, "3.4.0")
	broken.gh.Add("gh", latest)
	back = broken.background()
	back.fail = errors.New("no more processes")
	if got := after(broken); got != "gadfly 3.5.0 is out, and this is 3.4.0; run `gadfly update`" {
		t.Errorf("a start that failed: %q", got)
	}
	if st, _ := ReadState(broken.env.Settings); st.Auto != nil || st.CheckedAt == "" {
		t.Errorf("a start that failed: state = %+v, auto %+v", st, st.Auto)
	}
}

// For its own install, mise answers which config asks for the running gadfly, from the home folder for the
// global config and from the working folder for a project's, and whether it has a newer release for it. The
// notice and update's refusal say what mise answers, and the notice says nothing where mise holds the release
// back, as mise's guide for tools that update themselves says.
func TestAMiseInstallIsToldWhatMiseAnswers(t *testing.T) {
	latest := standin.Answer{When: []string{"release", "view"}, Stdout: `{"tagName":"v3.5.0"}`}
	for name, c := range map[string]struct {
		// global, project and home are the config that mise ls names from each view, or no text: the home
		// folder with --global, the working folder, and the home folder without it, which finds its own
		// mise.toml.
		global, project, home string
		// outdated says whether mise outdated lists the tool, bump is the release that it would install, and
		// stderr is what mise says beside its answer.
		outdated     bool
		bump, stderr string
		notice, fix  string
	}{
		"the global config":  {"/home/u/.config/mise/config.toml", "", "", true, "3.5.0", "", "run `mise upgrade --global --bump gadfly`, which installs 3.5.0", "mise upgrade --global --bump gadfly, which installs 3.5.0"},
		"a project's config": {"", "/proj/mise.toml", "", true, "3.4.2", "", "run `mise upgrade --bump gadfly`, which installs 3.4.2 and edits /proj/mise.toml", "mise upgrade --bump gadfly, which installs 3.4.2 and edits /proj/mise.toml"},
		// A held release gets no notice, and update is not refused: mise has nothing newer to install, and update
		// does its last step, as for a current binary.
		"a held release": {"/home/u/.config/mise/config.toml", "", "", false, "", "", "", ""},
		"no config":      {"", "", "", false, "", "", "run `mise use -g github:secondshift-labs/gadfly@latest`", "mise use -g github:secondshift-labs/gadfly@latest"},
		// bump is the request at the config's precision, and latest the release, which the line names.
		"a request of a minor": {"/home/u/.config/mise/config.toml", "", "", true, "3.5", "", "run `mise upgrade --global --bump gadfly`, which installs 3.5.2", "mise upgrade --global --bump gadfly, which installs 3.5.2"},
		// A request of latest has no bump, and mise names the release in latest.
		"a request of latest": {"/home/u/.config/mise/config.toml", "", "", true, "", "", "run `mise upgrade --global --bump gadfly`, which installs 3.4.7", "mise upgrade --global --bump gadfly, which installs 3.4.7"},
		// mise prints {} and exits 0 when it could not look the tool up, and says so on stderr, in either of
		// two ways. The config that it named still stands, with no release.
		"a lookup that mise could not make": {"/home/u/.config/mise/config.toml", "", "", false, "", "mise WARN  Could not check 1 tool for updates: gadfly\n",
			"run `mise upgrade --global --bump gadfly`", "mise upgrade --global --bump gadfly"},
		"a lookup that failed for the latest version": {"/home/u/.config/mise/config.toml", "", "", false, "", "mise WARN  Error getting latest version for gadfly: offline\n",
			"run `mise upgrade --global --bump gadfly`", "mise upgrade --global --bump gadfly"},
		// The home folder's own mise.toml, for a working folder outside the home folder, is upgraded there.
		"a mise.toml in the home folder": {"", "", "HOME/mise.toml", true, "3.5.0", "", "run `mise -C HOME upgrade --bump gadfly`, which installs 3.5.0 and edits HOME/mise.toml", "mise -C HOME upgrade --bump gadfly, which installs 3.5.0 and edits HOME/mise.toml"},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMachine(t, "3.4.0")
			m.gh.Add("gh", latest)
			tool, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			install := filepath.Join(tool, "installs", "gadfly", "3.4.0")
			if err := os.MkdirAll(install, 0o755); err != nil {
				t.Fatal(err)
			}
			binaryPath := filepath.Join(install, "gadfly")
			if err := os.WriteFile(binaryPath, []byte(binary("3.4.0", m.marker, 1)), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(filepath.Dir(install), ".mise.backend.toml"), []byte("short = \"gadfly\"\nfull = \"github:secondshift-labs/gadfly\"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			m.env.Executable = func() (string, error) { return binaryPath, nil }
			home, err := filepath.EvalSymlinks(m.env.Settings.Home)
			if err != nil {
				t.Fatal(err)
			}
			c.home = strings.ReplaceAll(c.home, "HOME", m.env.Settings.Home)
			c.notice = strings.ReplaceAll(c.notice, "HOME", m.env.Settings.Home)
			c.fix = strings.ReplaceAll(c.fix, "HOME", m.env.Settings.Home)
			ls := func(source string) string {
				if source == "" {
					return `[{"version":"3.4.0","install_path":"` + install + `"}]`
				}
				return `[{"version":"3.4.0","install_path":"` + install + `","source":{"path":"` + source + `"}}]`
			}
			outdated := `{}`
			if c.outdated {
				bump := `"` + c.bump + `"`
				switch c.bump {
				case "":
					bump = `null,"latest":"3.4.7"`
				case "3.5":
					bump = `"3.5","latest":"3.5.2"`
				}
				outdated = `{"node":{"source":{"path":"/other/mise.toml"}},"gadfly":{"bump":` + bump + `,"source":{"path":"` + c.global + c.project + c.home + `"}}}`
			}
			m.gh.Add("mise",
				standin.Answer{When: []string{"ls"}, Run: `case " $* " in *" --global "*) g=1;; *) g=0;; esac; ` +
					`if [ $g = 1 ]; then printf '%s' '` + ls(c.global) + `'; ` +
					`elif [ "$(pwd -P)" != "` + home + `" ]; then printf '%s' '` + ls(c.project) + `'; else printf '%s' '` + ls(c.home) + `'; fi`},
				standin.Answer{When: []string{"outdated"}, Stdout: outdated, Stderr: c.stderr},
			)
			back := m.background()
			want := ""
			if c.notice != "" {
				want = "gadfly 3.5.0 is out, and this is 3.4.0; " + c.notice + ", then `" + finish + "`"
			}
			if got := after(m); got != want || len(back.started) != 0 {
				t.Errorf("the notice = %q, with %d updates started; want %q", got, len(back.started), want)
			}
			m.env.Run = proc.OS{}
			_, err = Install(context.Background(), m.env)
			if c.fix == "" {
				if err != nil {
					t.Errorf("update = %v, want no refusal where mise has nothing newer", err)
				}
			} else if r := refusal(t, err); r.Fix != c.fix+", then "+finish {
				t.Errorf("update's refusal: %+v, want the fix %q", r, c.fix)
			}
		})
	}
}

// mise is asked within the look's own deadline, update.noticeSeconds, so a mise that hangs holds a command no
// longer than the look does, and the notice names the command that gadfly guesses.
func TestAMiseThatHangsHoldsTheCommandNoLongerThanTheLook(t *testing.T) {
	m := newMachine(t, "3.4.0")
	m.settings(`{"update": {"noticeSeconds": 1}}`)
	m.gh.Add("gh", standin.Answer{When: []string{"release", "view"}, Stdout: `{"tagName":"v3.5.0"}`})
	m.gh.Add("mise", standin.Answer{Run: "/bin/sleep 30"})
	install := filepath.Join(t.TempDir(), "installs", "gadfly", "3.4.0")
	if err := os.MkdirAll(install, 0o755); err != nil {
		t.Fatal(err)
	}
	binaryPath := filepath.Join(install, "gadfly")
	if err := os.WriteFile(binaryPath, []byte(binary("3.4.0", m.marker, 1)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(install), ".mise.backend.toml"), []byte("short = \"gadfly\"\nfull = \"github:secondshift-labs/gadfly\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m.env.Executable = func() (string, error) { return binaryPath, nil }
	m.background()
	start := time.Now()
	got := after(m)
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("the command waited %v for mise, want about the look's second", took)
	}
	if want := "gadfly 3.5.0 is out, and this is 3.4.0; run `mise upgrade --bump gadfly`, or `mise use -g github:secondshift-labs/gadfly@latest` where no mise config names gadfly, then `gadfly update`"; got != want {
		t.Errorf("the notice = %q, want %q", got, want)
	}
}

func TestALaterCommandSaysHowTheUpdateEnded(t *testing.T) {
	// started is how long ago the earlier command started the update.
	scene := func(running string, started time.Duration) (*machine, *recorder) {
		m := newMachine(t, running)
		m.gh.Add("gh", standin.Answer{When: []string{"release", "view"}, Stdout: `{"tagName":"v3.5.0"}`})
		back := m.background()
		at := m.env.Now().Add(-started).UTC().Format(time.RFC3339)
		// The look is not due, so the command only reports.
		st := State{CheckedAt: at, Latest: "v3.5.0", Auto: &Auto{StartedAt: at, From: "3.4.0", Tag: "v3.5.0"}}
		if err := WriteState(m.env.Settings, st); err != nil {
			t.Fatal(err)
		}
		return m, back
	}
	pending := func(m *machine) bool {
		st, err := ReadState(m.env.Settings)
		if err != nil {
			t.Fatal(err)
		}
		return st.Auto != nil
	}

	// step records how the update's plugin step ended.
	step := func(m *machine, how PluginStep) *machine {
		st, err := ReadState(m.env.Settings)
		if err != nil {
			t.Fatal(err)
		}
		st.Auto.Plugins = &how
		if err := WriteState(m.env.Settings, st); err != nil {
			t.Fatal(err)
		}
		return m
	}

	// The new release runs, and its plugin step left no harness behind: the update went through. It is
	// said once.
	m, _ := scene("3.5.0", time.Minute)
	step(m, PluginStep{})
	if got := after(m); got != "gadfly updated itself from 3.4.0 to 3.5.0" || pending(m) {
		t.Errorf("after the update: %q, still on record: %v", got, pending(m))
	}
	if got := after(m); got != "" {
		t.Errorf("a second time: %q", got)
	}
	// The new release runs, and its plugin step has not said how it ended. It can be at work still, on a
	// harness that is slow, so nothing is said yet, and the word is not spent.
	m, _ = scene("3.5.0", time.Minute)
	if got := after(m); got != "" || !pending(m) {
		t.Errorf("while the plugin step may be at work: %q, still on record: %v", got, pending(m))
	}
	// A step that left a harness behind is said with the update, with what mends it and where its lines are.
	mend := "; run `gadfly update --plugins`, which says why, or read " + LogPath(m.env.Settings)
	step(m, PluginStep{Behind: []string{"pi"}})
	if got := after(m); got != "gadfly updated itself from 3.4.0 to 3.5.0, but the plugin was not installed in pi"+mend || pending(m) {
		t.Errorf("after a step that left pi behind: %q, still on record: %v", got, pending(m))
	}
	m, _ = scene("3.5.0", time.Minute)
	mend = "; run `gadfly update --plugins`, which says why, or read " + LogPath(m.env.Settings)
	step(m, PluginStep{Behind: []string{"codex", "pi"}})
	if got := after(m); got != "gadfly updated itself from 3.4.0 to 3.5.0, but the plugin was not installed in codex, pi"+mend {
		t.Errorf("after a step that left two behind: %q", got)
	}
	// A step that ended before it came to the harnesses installed the plugin in none.
	m, _ = scene("3.5.0", time.Minute)
	mend = "; run `gadfly update --plugins`, which says why, or read " + LogPath(m.env.Settings)
	step(m, PluginStep{Stopped: true})
	if got := after(m); got != "gadfly updated itself from 3.4.0 to 3.5.0, but did not install the plugin"+mend || pending(m) {
		t.Errorf("after a step that was stopped: %q, still on record: %v", got, pending(m))
	}
	// A step that never says how it ended is waited for as long as an update is, and no longer. The binary
	// is in its place, so the update is said, and so is that a harness may be behind.
	m, _ = scene("3.5.0", 31*time.Minute)
	want := "gadfly updated itself from 3.4.0 to 3.5.0, but its plugin step did not say how it ended; run `gadfly update --plugins`, which does that step again, or read " + LogPath(m.env.Settings)
	if got := after(m); got != want || pending(m) {
		t.Errorf("after a step that never said how it ended: %q, still on record: %v", got, pending(m))
	}
	// With nobody to read it, the word waits for a command that can say it.
	m, _ = scene("3.5.0", time.Minute)
	step(m, PluginStep{})
	if got := AfterCommand(context.Background(), m.env, false); len(got) != 0 || !pending(m) {
		t.Errorf("with no terminal: %q, still on record: %v", got, pending(m))
	}
	if got := after(m); got != "gadfly updated itself from 3.4.0 to 3.5.0" {
		t.Errorf("at the next terminal: %q", got)
	}

	// The old release still runs. While the update may be at work, nothing is said.
	m, _ = scene("3.4.0", 29*time.Minute)
	if got := after(m); got != "" || !pending(m) {
		t.Errorf("while the update may be at work: %q, still on record: %v", got, pending(m))
	}
	// After that, it did not go through. The line names the command that says why, and the log.
	m, back := scene("3.4.0", 31*time.Minute)
	want = "gadfly could not update itself to 3.5.0; run `gadfly update`, which says why, or read " + LogPath(m.env.Settings)
	if got := after(m); got != want || pending(m) {
		t.Errorf("after an update that did not finish: %q, still on record: %v", got, pending(m))
	}
	if len(back.started) != 0 || len(m.gh.Calls("gh")) != 0 {
		t.Errorf("the report started %d updates and asked gh %d times; the next look does that", len(back.started), len(m.gh.Calls("gh")))
	}
	// The next look, a day later, starts the update again.
	day := m.env.Now().Add(24 * time.Hour)
	m.env.Now = func() time.Time { return day }
	if got := after(m); got != "gadfly 3.5.0 is out, and this is 3.4.0; it is being installed in the background" || len(back.started) != 1 {
		t.Errorf("a day later: %q, %d updates started", got, len(back.started))
	}

	// The update put the release in place and took it out again, and recorded it as one to skip. `gadfly
	// update` now finds nothing to install, so the line names the log alone, and it does not wait for the
	// 30 minutes: the record of the release says that the update is over.
	m, _ = scene("3.4.0", time.Minute)
	st, _ := ReadState(m.env.Settings)
	st.BadTags = []string{"v3.5.0"}
	if err := WriteState(m.env.Settings, st); err != nil {
		t.Fatal(err)
	}
	want = "gadfly could not update itself to 3.5.0: that release failed where it was installed, and is skipped from now on; read " + LogPath(m.env.Settings)
	if got := after(m); got != want || pending(m) {
		t.Errorf("after a release that failed in its place: %q, still on record: %v", got, pending(m))
	}

	// Another release runs than the two that the record names: a person or the daily automation installed
	// it. Nothing is left to say, and the record goes.
	m, _ = scene("3.6.0", time.Minute)
	if got := after(m); got != "" || pending(m) {
		t.Errorf("after another release was installed: %q, still on record: %v", got, pending(m))
	}
}

// The lines of an update in the background go to update.log, where nobody looks. So the plugin step records
// how it ended, and the command that says that gadfly updated itself says what was left behind.
func TestThePluginStepRecordsHowItEndedForAnUpdateInTheBackground(t *testing.T) {
	// The new release runs its plugin step. recorded says that a command started an update to it.
	scene := func(recorded *Auto) *machine {
		m := newMachine(t, "3.5.0")
		m.gh.Add("claude",
			standin.Answer{When: []string{"plugin", "marketplace", "list"}, Stdout: `[{"name":"gadfly","source":"github","repo":"secondshift-labs/gadfly"}]`},
			standin.Answer{When: []string{"plugin", "list"}, Stdout: `[{"id":"gadfly@gadfly","version":"3.5.0","scope":"user"}]`},
		)
		if recorded != nil {
			at := m.env.Now().Add(-time.Minute).UTC().Format(time.RFC3339)
			recorded.StartedAt = at
			if err := WriteState(m.env.Settings, State{CheckedAt: at, Latest: "v3.5.0", Auto: recorded}); err != nil {
				t.Fatal(err)
			}
		}
		return m
	}
	state := func(m *machine) State {
		st, err := ReadState(m.env.Settings)
		if err != nil {
			t.Fatal(err)
		}
		return st
	}
	dies := standin.Answer{When: []string{"list"}, Stderr: "file:///opt/pi/chunk.js:47\n\nError: the registry answered 503\n", Status: 1}

	// One harness fails. The record names it, and the later command says it.
	m := scene(&Auto{From: "3.4.0", Tag: "v3.5.0"})
	m.gh.Add("pi", dies)
	if failed, err := Plugins(context.Background(), m.env); err != nil || failed != 1 {
		t.Fatalf("failed %d, err %v", failed, err)
	}
	if got := state(m).Auto.Plugins; got == nil || !reflect.DeepEqual(got.Behind, []string{"pi"}) || got.Stopped {
		t.Fatalf("the record of the step = %+v, want pi behind", got)
	}
	want := "gadfly updated itself from 3.4.0 to 3.5.0, but the plugin was not installed in pi; run `gadfly update --plugins`, which says why, or read " + LogPath(m.env.Settings)
	if got := after(m); got != want {
		t.Errorf("the later command: %q, want %q", got, want)
	}

	// No harness fails. The record says that the step ended, so the later command need not wait.
	m = scene(&Auto{From: "3.4.0", Tag: "v3.5.0"})
	if failed, err := Plugins(context.Background(), m.env); err != nil || failed != 0 {
		t.Fatalf("failed %d, err %v", failed, err)
	}
	if got := state(m).Auto.Plugins; got == nil || len(got.Behind) != 0 || got.Stopped {
		t.Fatalf("the record of the step = %+v, want none behind", got)
	}
	if got := after(m); got != "gadfly updated itself from 3.4.0 to 3.5.0" {
		t.Errorf("the later command: %q", got)
	}

	// The step ends before it comes to a harness: the settings cannot be read. The record says so.
	m = scene(&Auto{From: "3.4.0", Tag: "v3.5.0"})
	m.settings(`{"update": {"harnesses": 7}}`)
	if _, err := Plugins(context.Background(), m.env); err == nil {
		t.Fatal("the step went through with settings that it cannot read")
	}
	if got := state(m).Auto.Plugins; got == nil || !got.Stopped || len(got.Behind) != 0 {
		t.Fatalf("the record of the step = %+v, want stopped", got)
	}

	// A person runs the step, with no update on record. They read its lines, and nothing is recorded:
	// not even the file of the state is made.
	m = scene(nil)
	m.gh.Add("pi", dies)
	if failed, err := Plugins(context.Background(), m.env); err != nil || failed != 1 {
		t.Fatalf("failed %d, err %v", failed, err)
	}
	if _, err := os.Stat(statePath(m.env.Settings)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the step of a person wrote the state: %v", err)
	}

	// An update to another release is on record. This step is not that update's, and leaves it alone.
	m = scene(&Auto{From: "3.5.0", Tag: "v3.6.0"})
	m.gh.Add("pi", dies)
	if _, err := Plugins(context.Background(), m.env); err != nil {
		t.Fatal(err)
	}
	if got := state(m).Auto; got == nil || got.Plugins != nil || got.Tag != "v3.6.0" {
		t.Errorf("the record of another update = %+v, want it as it was", got)
	}

	// Another command holds the look's lock, which guards the state. The step tries again, and records
	// once that command has let go: here its process ends after the second question about it.
	holder := func(m *machine, alive func() bool) {
		path := filepath.Join(settings.StateDir(m.env.Settings), lookLock)
		if _, err := lock.Take(path, lock.Options{Pid: 4242}); err != nil {
			t.Fatal(err)
		}
		m.env.Lock.Alive = func(pid int) bool { return pid == 4242 && alive() }
	}
	m = scene(&Auto{From: "3.4.0", Tag: "v3.5.0"})
	asked := 0
	holder(m, func() bool { asked++; return asked <= 2 })
	if _, err := Plugins(context.Background(), m.env); err != nil {
		t.Fatal(err)
	}
	if got := state(m).Auto.Plugins; got == nil || asked <= 2 {
		t.Errorf("the record of the step = %+v after %d questions, want it written once the lock was free", got, asked)
	}
	// A command that holds the lock for all of the step's tries keeps the state to itself: the step
	// writes nothing, and the update is waited for as one whose step never ended.
	m = scene(&Auto{From: "3.4.0", Tag: "v3.5.0"})
	holder(m, func() bool { return true })
	if _, err := Plugins(context.Background(), m.env); err != nil {
		t.Fatal(err)
	}
	if got := state(m).Auto; got == nil || got.Plugins != nil {
		t.Errorf("the record = %+v, want no word of the step under another command's lock", got)
	}
	if got := after(m); got != "" {
		t.Errorf("the later command: %q, want nothing while the update may be at work", got)
	}
}

func TestTheState(t *testing.T) {
	env := settings.Env{Home: t.TempDir()}
	if st, err := ReadState(env); err != nil || st.Version != 1 || st.AttestedFrom != "" || len(st.BadTags) != 0 {
		t.Errorf("a new state = %+v, %v", st, err)
	}
	if err := WriteState(env, State{AttestedFrom: "3.5.0", BadTags: []string{"v3.5.0"}, Latest: "v3.6.0"}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(statePath(env))
	if err != nil {
		t.Fatal(err)
	}
	want := "{\n  \"version\": 1,\n  \"attestedFrom\": \"3.5.0\",\n  \"badTags\": [\n    \"v3.5.0\"\n  ],\n  \"latest\": \"v3.6.0\"\n}\n"
	if string(b) != want {
		t.Errorf("update.json:\n%s\nwant:\n%s", b, want)
	}
	if st, err := ReadState(env); err != nil || st.AttestedFrom != "3.5.0" || !st.bad("v3.5.0") || st.bad("v3.6.0") || st.Auto != nil {
		t.Errorf("state = %+v, %v", st, err)
	}
	// An update that a command started is kept, and read back.
	started := Auto{StartedAt: "2026-11-21T09:00:00Z", From: "3.5.0", Tag: "v3.6.0"}
	if err := WriteState(env, State{Auto: &started}); err != nil {
		t.Fatal(err)
	}
	if st, err := ReadState(env); err != nil || st.Auto == nil || *st.Auto != started {
		t.Errorf("state = %+v, %v", st, err)
	}
	// A file that a newer gadfly wrote, with a key that this one does not know, is read.
	if err := os.WriteFile(statePath(env), []byte(`{"version": 2, "attestedFrom": "3.5.0", "later": 1}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if st, err := ReadState(env); err != nil || st.AttestedFrom != "3.5.0" {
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

func TestTheWordThatAnUpdatePutThisReleaseInPlaceCarriesTheHandover(t *testing.T) {
	// A machine whose Orca bot waits for orca-bots hears of it where an update that nobody watched is said.
	const handover = "gadfly bot moved to orca-bots, and run this"
	look := func(m *machine) {
		t.Helper()
		// The look is not due, so the command only reports.
		st, err := ReadState(m.env.Settings)
		if err != nil {
			t.Fatal(err)
		}
		st.CheckedAt, st.Latest = m.env.Now().UTC().Format(time.RFC3339), "v3.5.0"
		if err := WriteState(m.env.Settings, st); err != nil {
			t.Fatal(err)
		}
	}
	background := func(running string, started time.Duration, step *PluginStep) *machine {
		m := newMachine(t, running)
		at := m.env.Now().Add(-started).UTC().Format(time.RFC3339)
		st := State{CheckedAt: at, Latest: "v3.5.0", Auto: &Auto{StartedAt: at, From: "3.4.0", Tag: "v3.5.0", Plugins: step}}
		if err := WriteState(m.env.Settings, st); err != nil {
			t.Fatal(err)
		}
		m.env.Handover = func() string { return handover }
		return m
	}

	// An update in the background that put the release in place: its line, then the handover, once.
	m := background("3.5.0", time.Minute, &PluginStep{})
	if got := after(m); got != "gadfly updated itself from 3.4.0 to 3.5.0\n"+handover {
		t.Errorf("after the update: %q", got)
	}
	if got := after(m); got != "" {
		t.Errorf("a second time: %q", got)
	}
	// One that did not put it in place says nothing of the bot: this binary is the one that ran before.
	m = background("3.4.0", 31*time.Minute, nil)
	if got := after(m); strings.Contains(got, handover) || !strings.HasPrefix(got, "gadfly could not update itself to 3.5.0") {
		t.Errorf("after an update that did not go through: %q", got)
	}
	// No machine whose bot waits: the update's line alone.
	m = background("3.5.0", time.Minute, &PluginStep{})
	m.env.Handover = func() string { return "" }
	if got := after(m); got != "gadfly updated itself from 3.4.0 to 3.5.0" {
		t.Errorf("with nothing to hand over: %q", got)
	}

	// An update that nobody watched, such as the daily automation's, is said at the next terminal, once, with
	// the handover.
	m = newMachine(t, "3.5.0")
	look(m)
	m.env.Handover = func() string { return handover }
	m.env.RecordUnwatched()()
	if got := AfterCommand(context.Background(), m.env, false); len(got) != 0 {
		t.Errorf("with no terminal: %q", got)
	}
	if got := after(m); got != "gadfly updated itself to 3.5.0\n"+handover {
		t.Errorf("at the next terminal: %q", got)
	}
	if st, _ := ReadState(m.env.Settings); st.Unwatched != nil || after(m) != "" {
		t.Errorf("the record stays: %+v", st.Unwatched)
	}
	// A person installed another release since: nothing is said, and the record goes.
	m = newMachine(t, "3.5.0")
	look(m)
	m.env.RecordUnwatched()()
	m.env.Version = "3.6.0"
	if got := after(m); got != "" {
		t.Errorf("after another release: %q", got)
	}
	if st, _ := ReadState(m.env.Settings); st.Unwatched != nil {
		t.Errorf("the record stays: %+v", st.Unwatched)
	}
	// An update that a command started in the background has its own record, and gets no second one.
	m = background("3.5.0", time.Minute, &PluginStep{})
	m.env.RecordUnwatched()()
	if st, _ := ReadState(m.env.Settings); st.Unwatched != nil {
		t.Errorf("a second record of an update in the background: %+v", st.Unwatched)
	}
	// Nor when a command at a terminal says that update while its steps still run, and clears its record:
	// its plugin step records its end before the rest of the steps are done. The record is read first.
	m = background("3.5.0", time.Minute, &PluginStep{})
	record := m.env.RecordUnwatched()
	if got := after(m); got != "gadfly updated itself from 3.4.0 to 3.5.0\n"+handover {
		t.Fatalf("the update, said during its steps: %q", got)
	}
	record()
	if st, _ := ReadState(m.env.Settings); st.Unwatched != nil || after(m) != "" {
		t.Errorf("the update is said a second time: %+v", st.Unwatched)
	}
	// A build from a clone is put in place by no update.
	m = newMachine(t, "v3.5.0-2-gabc1234")
	m.env.RecordUnwatched()()
	if st, _ := ReadState(m.env.Settings); st.Unwatched != nil {
		t.Errorf("a record for a build from a clone: %+v", st.Unwatched)
	}
}

// miseAt is a Runner whose one program is a mise that answers from what it is asked and the folder that it runs
// in.
type miseAt func(dir string, args []string) string

func (miseAt) LookPath(name string) (string, error) {
	if name != "mise" {
		return "", proc.ErrNotFound
	}
	// A program that root owns, which trustedProgram lets run.
	return "/bin/sh", nil
}

func (f miseAt) Capture(_ context.Context, c proc.Cmd) (proc.Result, error) {
	return proc.Result{Stdout: []byte(f(c.Dir, c.Args))}, nil
}

func (miseAt) Pass(context.Context, proc.Cmd) (int, error) {
	return 0, errors.New("mise is only asked")
}

func (miseAt) Detach(proc.Cmd, string) error { return errors.New("mise is only asked") }

// The home folder's own mise.toml, for a working folder outside the home folder, is upgraded with mise -C and the
// home folder as one word that a shell reads whole. Where no word carries it, mise is still asked there, and a
// config that it names there is advice that askMise cannot give, so gadfly guesses.
func TestTheHomeFolderGoesIntoMisesCommandAsOneWord(t *testing.T) {
	for name, c := range map[string]struct {
		home, command string
		ok            bool
	}{
		"a plain home folder":    {"/home/u", "mise -C /home/u upgrade --bump gadfly", true},
		"a space":                {"/home/A B", "mise -C '/home/A B' upgrade --bump gadfly", true},
		"a letter outside ASCII": {"/home/Zo\u00eb", "mise -C '/home/Zo\u00eb' upgrade --bump gadfly", true},
		"a quote":                {"/home/it's", "", false},
		"a backslash":            {`/home/a\b`, "", false},
		"a format character":     {"/home/a\u202eb", "", false},
	} {
		t.Run(name, func(t *testing.T) {
			const install = "/data/mise/installs/gadfly/3.4.0"
			config := strconv.Quote(c.home + "/mise.toml")
			e := Env{Settings: settings.Env{Home: c.home}, Run: miseAt(func(dir string, args []string) string {
				own := dir == c.home && !slices.Contains(args, "--global")
				switch {
				case own && args[0] == "ls":
					return `[{"version":"3.4.0","install_path":"` + install + `","source":{"path":` + config + `}}]`
				case args[0] == "ls":
					return `[]`
				case own && args[0] == "outdated":
					return `{"gadfly":{"latest":"3.5.0","source":{"path":` + config + `}}}`
				}
				return ""
			})}

			a, ok := e.askMise(context.Background(), miseCopy{name: "gadfly", backend: miseName}, install+"/gadfly")
			if ok != c.ok || a.command != c.command {
				t.Errorf("askMise = %+v, %v; want the command %q, %v", a, ok, c.command, c.ok)
			}
		})
	}
}

// mise lists gadfly from another config than the one that ls named, as where the config changed between the two
// calls. That is no answer: the command for the config that ls named stands, with no release, and the release is
// not taken for held.
func TestAnotherConfigInMiseOutdatedIsNoAnswer(t *testing.T) {
	const install = "/data/mise/installs/gadfly/3.4.0"
	e := Env{Settings: settings.Env{Home: "/home/u"}, Run: miseAt(func(dir string, args []string) string {
		switch {
		case args[0] == "ls" && slices.Contains(args, "--global"):
			return `[{"version":"3.4.0","install_path":"` + install + `","source":{"path":"/home/u/.config/mise/config.toml"}}]`
		case args[0] == "outdated":
			return `{"gadfly":{"latest":"3.5.0","source":{"path":"/proj/mise.toml"}}}`
		}
		return `[]`
	})}

	a, ok := e.askMise(context.Background(), miseCopy{name: "gadfly", backend: miseName}, install+"/gadfly")
	if want := (miseAdvice{command: "mise upgrade --global --bump gadfly"}); !ok || a != want {
		t.Errorf("askMise = %+v, %v; want %+v, true", a, ok, want)
	}
}

// A session's MISE_<NAME>_VERSION takes the place of every config in mise's answers, so mise cannot name the
// config that asks for gadfly, and gadfly guesses. So it does where a config asks for gadfly, and for another copy
// than the one that runs: that no config asks for gadfly would not be so.
func TestAMiseAnswerThatCannotNameTheConfigLeavesTheGuess(t *testing.T) {
	const install = "/data/mise/installs/gadfly/3.4.0"
	for name, c := range map[string]struct {
		variable, installed string
		ok                  bool
	}{
		"mise's answer":                  {"", install, true},
		"the session's version":          {"MISE_GADFLY_VERSION", install, false},
		"the session's version, dashed":  {"MISE_GADFLY_VERSION", install, false},
		"a config that asks for another": {"", "/data/mise/installs/gadfly/3.5.0", false},
		// The copy that runs, which no config asks for, listed before one that a config asks for.
		"a config that asks for another, listed second": {"", "", false},
	} {
		t.Run(name, func(t *testing.T) {
			lookup := func(v string) (string, bool) {
				if v != c.variable {
					return "", false
				}
				return "3.4.0", true
			}
			e := Env{Settings: settings.Env{Home: "/home/u", Lookup: lookup}, Run: miseAt(func(dir string, args []string) string {
				switch {
				case args[0] == "ls" && slices.Contains(args, "--global") && c.installed == "":
					return `[{"version":"3.4.0","install_path":"` + install + `"},` +
						`{"version":"3.5.0","install_path":"/data/mise/installs/gadfly/3.5.0","source":{"path":"/home/u/.config/mise/config.toml"}}]`
				case args[0] == "ls" && slices.Contains(args, "--global"):
					return `[{"version":"3.4.0","install_path":"` + c.installed + `","source":{"path":"/home/u/.config/mise/config.toml"}}]`
				case args[0] == "outdated":
					return `{"gadfly":{"latest":"3.5.0","source":{"path":"/home/u/.config/mise/config.toml"}}}`
				}
				return `[]`
			})}

			_, ok := e.askMise(context.Background(), miseCopy{name: "gadfly", backend: miseName}, install+"/gadfly")
			if ok != c.ok {
				t.Errorf("askMise answered %v, want %v", ok, c.ok)
			}
		})
	}
}

// A marker counts only where the binary's owner, or root, owns it: another user who can write a shared folder
// above the binary cannot stop gadfly from updating it.
func TestReadMarkerReadsOnlyTheOwnersMarker(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root owns every marker that it writes, and root's markers count")
	}
	path := filepath.Join(t.TempDir(), ".mise.backend.toml")
	if err := os.WriteFile(path, []byte("full = \"github:secondshift-labs/gadfly\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	me := uint32(os.Getuid()) //nolint:gosec // G115: a user id fits.
	if _, ok := readMarker(path, me); !ok {
		t.Error("readMarker skipped a marker that the binary's owner owns")
	}
	if _, ok := readMarker(path, me+1); ok {
		t.Error("readMarker read a marker that another user owns")
	}
	// A link to the owner's own marker, which anybody who can write a shared folder above the binary can put
	// there, is not read.
	link := filepath.Join(t.TempDir(), ".mise.backend.toml")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	if _, ok := readMarker(link, me); ok {
		t.Error("readMarker read a marker through a link")
	}
	// Nor is one that a group can write, whose owner says nothing of who changed it.
	if err := os.Chmod(path, 0o664); err != nil {
		t.Fatal(err)
	}
	if _, ok := readMarker(path, me); ok {
		t.Error("readMarker read a marker that a group can write")
	}
}

// gadfly runs only a mise that this user or root owns, and that no group and nobody else can write, nor its folder.
func TestOnlyATrustedMiseIsRun(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	mise := filepath.Join(dir, "mise")
	if err := os.WriteFile(mise, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "mise")
	if err := os.Symlink(mise, link); err != nil {
		t.Fatal(err)
	}
	resolved, err := filepath.EvalSymlinks(mise)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := trustedProgram(link); !ok || got != resolved {
		t.Errorf("trustedProgram(a link to the user's mise) = %q, %v; want the resolved %q, which the caller runs", got, ok, resolved)
	}
	if _, ok := trustedProgram("/bin/sh"); !ok {
		t.Error("trustedProgram refused root's /bin/sh")
	}
	if err := os.Chmod(mise, 0o775); err != nil {
		t.Fatal(err)
	}
	if _, ok := trustedProgram(mise); ok {
		t.Error("trustedProgram took a mise that a group can write")
	}
	if err := os.Chmod(mise, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o777); err != nil {
		t.Fatal(err)
	}
	if _, ok := trustedProgram(mise); ok {
		t.Error("trustedProgram took a mise in a folder that anybody can write")
	}
	// Nor one below a folder that anybody can write, higher up, which could rename the one that holds mise. A sticky
	// one lets nobody rename what another user owns.
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	above := t.TempDir()
	inner := filepath.Join(above, "bin")
	if err := os.Mkdir(inner, 0o755); err != nil {
		t.Fatal(err)
	}
	high := filepath.Join(inner, "mise")
	if err := os.WriteFile(high, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(above, 0o777); err != nil {
		t.Fatal(err)
	}
	if _, ok := trustedProgram(high); ok {
		t.Error("trustedProgram took a mise below a folder that anybody can write")
	}
	if err := os.Chmod(above, 0o777|os.ModeSticky); err != nil {
		t.Fatal(err)
	}
	if _, ok := trustedProgram(high); !ok {
		t.Error("trustedProgram refused a mise below a sticky folder")
	}
	if err := os.Chmod(dir, 0o777); err != nil {
		t.Fatal(err)
	}
	// A folder that is a link where the check reads it, as after the resolve, is refused, and not followed to a
	// folder that would pass.
	resolvedDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	linkedDir := filepath.Join(t.TempDir(), "linked")
	if err := os.Symlink(resolvedDir, linkedDir); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if !trustedChain(filepath.Join(resolvedDir, "mise")) || trustedChain(filepath.Join(linkedDir, "mise")) {
		t.Error("trustedChain followed a link in the path, or refused the path that it points to")
	}
	if err := os.Chmod(dir, 0o777); err != nil {
		t.Fatal(err)
	}
	if _, ok := trustedProgram(filepath.Join(dir, "missing")); ok {
		t.Error("trustedProgram took a mise that is not there")
	}
	// askMise runs the mise that it checked by its resolved path, so that a link changed after the check runs
	// nothing else.
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(mise, 0o755); err != nil {
		t.Fatal(err)
	}
	ran := &linkedMise{path: link}
	e := Env{Settings: settings.Env{Home: "/home/u"}, Run: ran}
	e.askMise(context.Background(), miseCopy{name: "gadfly", backend: miseName}, "/data/mise/installs/gadfly/3.4.0/gadfly")
	if len(ran.names) == 0 || slices.IndexFunc(ran.names, func(n string) bool { return n != resolved }) >= 0 {
		t.Errorf("askMise ran %q, want only the resolved %q", ran.names, resolved)
	}
	if err := os.Chmod(dir, 0o777); err != nil {
		t.Fatal(err)
	}
	// askMise asks no mise that it does not trust, and the caller guesses.
	e = Env{Settings: settings.Env{Home: "/home/u"}, Run: untrustedMise{path: mise}}
	if a, ok := e.askMise(context.Background(), miseCopy{name: "gadfly", backend: miseName}, "/data/mise/installs/gadfly/3.4.0/gadfly"); ok {
		t.Errorf("askMise = %+v, true; want no answer from a mise that it does not trust", a)
	}
}

// untrustedMise is a Runner whose mise is at path, and which answers every call with a config that asks for gadfly.
type untrustedMise struct {
	miseAt
	path string
}

func (u untrustedMise) LookPath(string) (string, error) { return u.path, nil }

func (untrustedMise) Capture(context.Context, proc.Cmd) (proc.Result, error) {
	return proc.Result{Stdout: []byte(`[{"version":"3.4.0","install_path":"/data/mise/installs/gadfly/3.4.0","source":{"path":"/home/u/.config/mise/config.toml"}}]`)}, nil
}

// A marker of a kind that is none of mise's backends identifies no tool, and the look goes on above it to gadfly'
// own marker.
func TestAMarkerOfNoBackendsKindSaysNothing(t *testing.T) {
	top := t.TempDir()
	binary := filepath.Join(top, "sub", "4.1.0", "gadfly")
	if err := os.MkdirAll(filepath.Dir(binary), 0o755); err != nil {
		t.Fatal(err)
	}
	for path, marker := range map[string]string{
		filepath.Join(top, ".mise.backend.toml"):        "short = \"gadfly\"\nfull = \"github:secondshift-labs/gadfly\"\n",
		filepath.Join(top, "sub", ".mise.backend.toml"): "full = \"nonsense:node\"\n",
		binary: "#!/bin/sh\n",
	} {
		if err := os.WriteFile(path, []byte(marker), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if mc, found := miseInstall(binary); found != gadflyMarker || mc.name != "gadfly" {
		t.Errorf("miseInstall = %+v, %d; want gadfly's own marker above the other kind's", mc, found)
	}
}

// Where mise outdated lists gadfly from another config than the one that mise ls named for a project, the advice
// names neither a release nor the config that ls named, which the command may not edit.
func TestAnotherConfigInMiseOutdatedNamesNoConfig(t *testing.T) {
	const install = "/data/mise/installs/gadfly/3.4.0"
	e := Env{Settings: settings.Env{Home: "/home/u"}, Run: miseAt(func(dir string, args []string) string {
		switch {
		case args[0] == "ls" && dir == "":
			return `[{"version":"3.4.0","install_path":"` + install + `","source":{"path":"/proj/mise.toml"}}]`
		case args[0] == "outdated" && dir == "":
			return `{"gadfly":{"latest":"3.5.0","source":{"path":"/other/mise.toml"}}}`
		}
		return `[]`
	})}

	a, ok := e.askMise(context.Background(), miseCopy{name: "gadfly", backend: miseName}, install+"/gadfly")
	if want := (miseAdvice{command: "mise upgrade --bump gadfly"}); !ok || a != want {
		t.Errorf("askMise = %+v, %v; want %+v, true", a, ok, want)
	}
}

// Where the global config and a project's config both ask for the copy that runs, gadfly does not say which config
// the command should edit, and guesses. Where the working folder sees the global config itself, the global command
// stands.
func TestTheSameCopyInTwoConfigsLeavesTheGuess(t *testing.T) {
	const install = "/data/mise/installs/gadfly/3.4.0"
	const global = "/home/u/.config/mise/config.toml"
	for name, c := range map[string]struct {
		here string
		ok   bool
	}{
		"the global config, seen from the working folder": {global, true},
		"no config, seen from the working folder":         {"", true},
		"a project's config for the same copy":            {"/proj/mise.toml", false},
	} {
		t.Run(name, func(t *testing.T) {
			e := Env{Settings: settings.Env{Home: "/home/u"}, Run: miseAt(func(dir string, args []string) string {
				switch {
				case args[0] == "ls" && slices.Contains(args, "--global"):
					return `[{"version":"3.4.0","install_path":"` + install + `","source":{"path":"` + global + `"}}]`
				case args[0] == "ls" && dir == "" && c.here != "":
					return `[{"version":"3.4.0","install_path":"` + install + `","source":{"path":"` + c.here + `"}}]`
				case args[0] == "outdated":
					return `{"gadfly":{"latest":"3.5.0","source":{"path":"` + global + `"}}}`
				}
				return `[]`
			})}

			a, ok := e.askMise(context.Background(), miseCopy{name: "gadfly", backend: miseName}, install+"/gadfly")
			if ok != c.ok || (ok && a.command != "mise upgrade --global --bump gadfly") {
				t.Errorf("askMise = %+v, %v; want %v", a, ok, c.ok)
			}
		})
	}
}

// linkedMise is a Runner whose mise is a link at path, and which records the program that each call runs.
type linkedMise struct {
	miseAt
	path  string
	names []string
}

func (l *linkedMise) LookPath(string) (string, error) { return l.path, nil }

func (l *linkedMise) Capture(_ context.Context, c proc.Cmd) (proc.Result, error) {
	l.names = append(l.names, c.Name)
	return proc.Result{Stdout: []byte(`[]`)}, nil
}

// A binary that mise or Homebrew installed, with nothing newer than it, as after that tool installed the release, is
// not refused: update does its last step, which brings the plugin to this release. With a newer release, update
// refuses and names the tool's command, then update.
func TestAManagedCopyWithNothingNewerIsNotRefused(t *testing.T) {
	for latest, refused := range map[string]bool{"v3.5.0": false, "v3.6.0": true} {
		m := newMachine(t, "3.5.0")
		m.gh.Add("gh", standin.Answer{When: []string{"release", "view"}, Stdout: `{"tagName":"` + latest + `"}`})
		cellar := filepath.Join(t.TempDir(), "opt/homebrew/Cellar/gadfly/3.5.0/bin/gadfly")
		if err := os.MkdirAll(filepath.Dir(cellar), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(cellar, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		m.env.Executable = func() (string, error) { return cellar, nil }
		got, err := Install(context.Background(), m.env)
		if refused {
			if r := refusal(t, err); r.Fix != "brew upgrade gadfly, then gadfly update" || !r.Managed {
				t.Errorf("with %s out: %+v, want Homebrew's command, then update", latest, r)
			}
			continue
		}
		if err != nil || got.Installed || got.From != "3.5.0" || got.To != "3.5.0" {
			t.Errorf("with %s out: %+v, %v; want nothing installed and no refusal", latest, got, err)
		}
	}
}

// The global config is read from an empty folder of its own, never from the home folder, where mise also loads
// ~/mise.toml and lets its request for gadfly hide the global config's.
func TestTheGlobalConfigIsReadFromAnEmptyFolder(t *testing.T) {
	const install = "/data/mise/installs/gadfly/3.4.0"
	home := t.TempDir()
	var dirs []string
	e := Env{Settings: settings.Env{Home: home}, Run: miseAt(func(dir string, args []string) string {
		if slices.Contains(args, "--global") {
			entries, err := os.ReadDir(dir)
			if dir == "" || dir == home || err != nil || len(entries) != 0 {
				t.Errorf("mise %q ran in %q, holding %v, %v; want an empty folder of its own", args, dir, entries, err)
			}
			dirs = append(dirs, dir)
			if args[0] == "ls" {
				return `[{"version":"3.4.0","install_path":"` + install + `","source":{"path":"/home/u/.config/mise/config.toml"}}]`
			}
			return `{"gadfly":{"latest":"3.5.0","source":{"path":"/home/u/.config/mise/config.toml"}}}`
		}
		return `[]`
	})}

	a, ok := e.askMise(context.Background(), miseCopy{name: "gadfly", backend: miseName}, install+"/gadfly")
	if !ok || a.command != "mise upgrade --global --bump gadfly" || len(dirs) != 2 {
		t.Fatalf("askMise = %+v, %v, from %q; want the global command from mise ls and mise outdated", a, ok, dirs)
	}
	if _, err := os.Stat(dirs[0]); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the folder %s is still there after askMise: %v", dirs[0], err)
	}
}

// A hold answers for mise's release, not for the setting update.version. With no pin, the hold decides, with no
// lookup. Where the pin names another release than the one that runs, update refuses, and says that mise's config
// has to ask for it, and so it does where the lookup of the pin fails.
func TestAMiseHoldDoesNotAnswerForAPin(t *testing.T) {
	for name, c := range map[string]struct {
		pin     string
		lookup  standin.Answer
		refused string
	}{
		"no pin":                   {"", standin.Answer{When: []string{"release", "view"}, Stdout: `{"tagName":"v3.5.0"}`}, ""},
		"a pin to another release": {"3.5.0", standin.Answer{When: []string{"release", "view"}, Stdout: `{"tagName":"v3.5.0"}`}, "the setting update.version names 3.5.0"},
		"a pin whose lookup fails": {"3.5.0", standin.Answer{When: []string{"release", "view"}, Stderr: "HTTP 503", Status: 1}, "was installed by mise"},
	} {
		m := newMachine(t, "3.4.0")
		if c.pin != "" {
			m.settings(`{"update": {"version": "` + c.pin + `"}}`)
		}
		m.gh.Add("gh", c.lookup)
		tool, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		install := filepath.Join(tool, "installs", "gadfly", "3.4.0")
		if err := os.MkdirAll(install, 0o755); err != nil {
			t.Fatal(err)
		}
		binaryPath := filepath.Join(install, "gadfly")
		if err := os.WriteFile(binaryPath, []byte(binary("3.4.0", m.marker, 1)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(filepath.Dir(install), ".mise.backend.toml"), []byte("short = \"gadfly\"\nfull = \"github:secondshift-labs/gadfly\"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		m.env.Executable = func() (string, error) { return binaryPath, nil }
		m.gh.Add("mise",
			standin.Answer{When: []string{"ls"}, Run: `case " $* " in *" --global "*) printf '%s' '[{"version":"3.4.0","install_path":"` + install + `","source":{"path":"/home/u/.config/mise/config.toml"}}]';; *) printf '[]';; esac`},
			standin.Answer{When: []string{"outdated"}, Stdout: `{}`},
		)
		m.env.Run = proc.OS{}
		_, err = Install(context.Background(), m.env)
		if c.refused == "" {
			if err != nil || len(m.gh.Calls("gh")) != 0 {
				t.Errorf("%s: %v, after %d lookups; want the held release taken as current, with no lookup", name, err, len(m.gh.Calls("gh")))
			}
			continue
		}
		if r := refusal(t, err); !strings.Contains(r.Msg, c.refused) {
			t.Errorf("%s: %+v, want a refusal that says %q", name, r, c.refused)
		}
	}
}

// A binary that mise or Homebrew installed never starts an update in the background, so the update on record is
// another copy's, at the same release maybe, and the managed one's plugin step does not say that it has ended.
func TestAManagedCopyLeavesTheBackgroundRecordAlone(t *testing.T) {
	for name, managed := range map[string]bool{"a copy of Homebrew's": true, "a copy of gadfly's own": false} {
		m := newMachine(t, "3.5.0")
		if managed {
			cellar := filepath.Join(t.TempDir(), "opt/homebrew/Cellar/gadfly/3.5.0/bin/gadfly")
			if err := os.MkdirAll(filepath.Dir(cellar), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(cellar, []byte("#!/bin/sh\n"), 0o755); err != nil {
				t.Fatal(err)
			}
			m.env.Executable = func() (string, error) { return cellar, nil }
		}
		if err := WriteState(m.env.Settings, State{Auto: &Auto{StartedAt: time.Now().UTC().Format(time.RFC3339), From: "3.4.0", Tag: "v3.5.0"}}); err != nil {
			t.Fatal(err)
		}
		m.env.pluginsEnded(context.Background(), nil, false)
		st, err := ReadState(m.env.Settings)
		if err != nil {
			t.Fatal(err)
		}
		if ended := st.Auto != nil && st.Auto.Plugins != nil; ended == managed {
			t.Errorf("%s: the plugin step on record ended = %v, want %v", name, ended, !managed)
		}
	}
}
