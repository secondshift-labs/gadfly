package cli

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/secondshift-labs/gadfly/internal/testutil/standin"
)

// The installer is an sh script at the repository's root. These tests run it against a stand-in gh that
// serves a release from a folder, a stand-in curl that answers as GitHub does for a release it will not serve, and a
// stand-in uname, so that the archive's name is the same on every machine that runs them. No test reaches the
// network: both programs that could are stood in for.

type installFixture struct {
	t       *testing.T
	d       *standin.Dir
	release string
	home    string
	dir     string
	marker  string
	env     []string
}

// newInstallFixture publishes one release, whose binary prints its version and leaves a marker when it is
// asked to set up the plugins. sum replaces the archive's real checksum when it is given.
func newInstallFixture(t *testing.T, version, sum string) *installFixture {
	t.Helper()
	return newInstallFixtureOn(t, version, sum, "Linux")
}

// newInstallFixtureOn does the same on a machine whose uname names another system.
func newInstallFixtureOn(t *testing.T, version, sum, system string) *installFixture {
	t.Helper()
	f := &installFixture{t: t, d: standin.New(t), release: t.TempDir(), home: t.TempDir()}
	f.dir = filepath.Join(f.home, "bin")
	f.marker = filepath.Join(f.home, "plugins-ran")
	f.publish(version, "#!/bin/sh\ncase \"$1 $2\" in\n\"--version \") echo 'gadfly "+version+"' ;;\n\"update --plugins\") echo ran > '"+f.marker+"' ;;\nesac\n", sum)
	// gh copies the file that --pattern names from the release's folder into the folder that --dir names. A
	// tag picks a folder of its own when one exists, so that a test can tell a pin from the latest release.
	f.d.Add("gh", standin.Answer{When: []string{"release", "download"}, Run: `
tag=; dir=; pat=
shift 2
case "$1" in --*) ;; *) tag=$1; shift ;; esac
while [ $# -gt 0 ]; do
	case "$1" in
	--dir) dir=$2; shift ;;
	--pattern) pat=$2; shift ;;
	esac
	shift
done
from='` + f.release + `'
# The latest release is in the folder itself, and any other tag in a folder of its own.
if [ -n "$tag" ] && [ "$tag" != 'v` + version + `' ]; then
	[ -d "$from/$tag" ] || { echo "release not found" >&2; exit 1; }
	from="$from/$tag"
fi
[ -f "$from/$pat" ] || { echo "no assets match the file pattern" >&2; exit 1; }
/bin/cp "$from/$pat" "$dir/"
`})
	f.d.Add("uname", standin.Answer{When: []string{"-s"}, Stdout: system + "\n"}, standin.Answer{When: []string{"-m"}, Stdout: "x86_64\n"})
	// curl gets a 404, as from a private copy of the repository, which it reports with status 22.
	f.d.Add("curl", standin.Answer{Status: 22})
	// The script's own environment: no CI variable, whatever the machine that runs the test has.
	f.env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + f.home, "GADFLY_INSTALL_DIR=" + f.dir, "TMPDIR=" + t.TempDir()}
	return f
}

// publish adds a release's archive and checksums to the folder that gh serves, under a folder for its tag
// when tagged is set.
func (f *installFixture) publish(version, text, sum string, tagged ...bool) {
	f.t.Helper()
	var archive bytes.Buffer
	gz := gzip.NewWriter(&archive)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: "gadfly", Mode: 0o755, Size: int64(len(text)), Typeflag: tar.TypeReg}); err != nil {
		f.t.Fatal(err)
	}
	if _, err := tw.Write([]byte(text)); err != nil {
		f.t.Fatal(err)
	}
	_ = tw.Close()
	_ = gz.Close()
	if sum == "" {
		h := sha256.Sum256(archive.Bytes())
		sum = hex.EncodeToString(h[:])
	}
	dir := f.release
	if len(tagged) > 0 && tagged[0] {
		dir = filepath.Join(f.release, "v"+version)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			f.t.Fatal(err)
		}
	}
	name := "gadfly_" + version + "_linux_amd64.tar.gz"
	files := map[string][]byte{
		name:            archive.Bytes(),
		"checksums.txt": []byte("0000  gadfly_" + version + "_darwin_arm64.tar.gz\n" + sum + "  " + name + "\n" + "1111  install.sh\n"),
	}
	for file, body := range files {
		if err := os.WriteFile(filepath.Join(dir, file), body, 0o644); err != nil {
			f.t.Fatal(err)
		}
	}
}

// run runs the installer with more variables, and returns what it printed and its status.
func (f *installFixture) run(more ...string) (stdout, stderr string, status int) {
	f.t.Helper()
	cmd := exec.Command("/bin/sh", filepath.Join("..", "..", "install.sh"))
	cmd.Env = append(append([]string{}, f.env...), more...)
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err := cmd.Run()
	if exit, ok := err.(*exec.ExitError); ok {
		status = exit.ExitCode()
	} else if err != nil {
		f.t.Fatal(err)
	}
	return out.String(), errOut.String(), status
}

func (f *installFixture) installed() string {
	b, err := os.ReadFile(filepath.Join(f.dir, "gadfly"))
	if err != nil {
		return ""
	}
	return string(b)
}

func TestTheInstallerInstallsTheLatestRelease(t *testing.T) {
	f := newInstallFixture(t, "3.5.0", "")
	out, errOut, status := f.run()
	if status != 0 {
		t.Fatalf("status %d, stderr %q", status, errOut)
	}
	if want := "Installed gadfly 3.5.0 at " + f.dir + "/gadfly\n"; out != want {
		t.Errorf("stdout %q, want %q", out, want)
	}
	if !strings.Contains(f.installed(), "gadfly 3.5.0") {
		t.Error("the binary is not in place")
	}
	// The folder is not on PATH here, and the script says how to put it there.
	if !strings.Contains(errOut, "warning: "+f.dir+" is not on your PATH") {
		t.Errorf("stderr %q", errOut)
	}
	// The plugins are set up by the binary, and nothing is left behind.
	if _, err := os.Stat(f.marker); err != nil {
		t.Errorf("gadfly update --plugins did not run: %v", err)
	}
	if entries, _ := os.ReadDir(f.dir); len(entries) != 1 {
		t.Errorf("the install folder holds %d entries", len(entries))
	}
	// curl was tried first for each file, and got nothing.
	if calls := f.d.Calls("curl"); len(calls) != 2 || !strings.HasSuffix(strings.Join(calls[0], " "), "https://github.com/secondshift-labs/gadfly/releases/latest/download/checksums.txt") {
		t.Errorf("curl calls = %q", calls)
	}
	// Then gh: the archive is asked for by its tag, and the release by the host's name.
	var calls []string
	for _, call := range f.d.Calls("gh") {
		calls = append(calls, strings.Join(call, " "))
	}
	if len(calls) != 2 || !strings.HasPrefix(calls[0], "release download --repo github.com/secondshift-labs/gadfly --dir ") ||
		!strings.HasSuffix(calls[0], "--clobber --pattern checksums.txt") ||
		!strings.HasPrefix(calls[1], "release download v3.5.0 --repo github.com/secondshift-labs/gadfly --dir ") ||
		!strings.HasSuffix(calls[1], "--pattern gadfly_3.5.0_linux_amd64.tar.gz") {
		t.Errorf("gh calls = %q", calls)
	}
}

func TestTheInstallerObeysAPin(t *testing.T) {
	f := newInstallFixture(t, "3.5.0", "")
	f.publish("3.4.0", "#!/bin/sh\necho 'gadfly 3.4.0'\n", "", true)
	for _, pin := range []string{"3.4.0", "v3.4.0"} {
		out, errOut, status := f.run("GADFLY_VERSION="+pin, "GADFLY_NO_PLUGINS=1")
		if status != 0 || !strings.HasPrefix(out, "Installed gadfly 3.4.0 at ") {
			t.Errorf("GADFLY_VERSION=%s: out %q, stderr %q, status %d", pin, out, errOut, status)
		}
	}
	// A pin that names no release.
	_, errOut, status := f.run("GADFLY_VERSION=9.9.9")
	if status != 1 || !strings.Contains(errOut, "error: could not download checksums.txt from v9.9.9\nfix: ") {
		t.Errorf("stderr %q, status %d", errOut, status)
	}
}

func TestTheInstallerSkipsThePlugins(t *testing.T) {
	for _, variable := range []string{"CI=true", "GADFLY_NO_PLUGINS=1"} {
		f := newInstallFixture(t, "3.5.0", "")
		if _, errOut, status := f.run(variable); status != 0 {
			t.Fatalf("%s: status %d, stderr %q", variable, status, errOut)
		}
		if _, err := os.Stat(f.marker); err == nil {
			t.Errorf("%s: the plugins were set up", variable)
		}
		if f.installed() == "" {
			t.Errorf("%s: the binary is not in place", variable)
		}
	}
}

func TestTheInstallerRefusesAnArchiveThatFailsItsChecksum(t *testing.T) {
	f := newInstallFixture(t, "3.5.0", strings.Repeat("ab", 32))
	out, errOut, status := f.run()
	if status != 1 || out != "" || !strings.Contains(errOut, "error: the checksum of gadfly_3.5.0_linux_amd64.tar.gz does not match checksums.txt\nfix: ") {
		t.Errorf("out %q, stderr %q, status %d", out, errOut, status)
	}
	if f.installed() != "" {
		t.Error("a binary was installed")
	}
}

func TestTheInstallerKeepsABinaryThatWorksWhenTheNewOneDoesNot(t *testing.T) {
	for name, text := range map[string]string{
		"it cannot start":           "#!/bin/sh\nexit 3\n",
		"it reports another one":    "#!/bin/sh\necho 'gadfly 9.9.9'\n",
		"it reports nothing at all": "#!/bin/sh\n",
	} {
		t.Run(name, func(t *testing.T) {
			f := newInstallFixture(t, "3.5.0", "")
			if err := os.MkdirAll(f.dir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(f.dir, "gadfly"), []byte("the one that works"), 0o755); err != nil {
				t.Fatal(err)
			}
			f.publish("3.5.0", text, "")
			_, errOut, status := f.run()
			if status != 1 || !strings.Contains(errOut, "error: the new binary ") {
				t.Errorf("stderr %q, status %d", errOut, status)
			}
			if f.installed() != "the one that works" {
				t.Errorf("the binary that worked was replaced: %q", f.installed())
			}
			if entries, _ := os.ReadDir(f.dir); len(entries) != 1 {
				t.Errorf("the staged copy was left behind: %d entries", len(entries))
			}
		})
	}
}

func TestTheInstallerSaysWhatItNeeds(t *testing.T) {
	t.Run("curl gets nothing and gh is not there", func(t *testing.T) {
		// Only what the script runs before its first download, and no gh: on a machine where gh is installed, a
		// PATH that kept it would reach the network.
		d := standin.Only(t, "mktemp", "rm")
		d.Add("uname", standin.Answer{When: []string{"-s"}, Stdout: "Linux\n"}, standin.Answer{When: []string{"-m"}, Stdout: "x86_64\n"})
		d.Add("curl", standin.Answer{Status: 22})
		home := t.TempDir()
		cmd := exec.Command("/bin/sh", filepath.Join("..", "..", "install.sh"))
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + home, "TMPDIR=" + t.TempDir()}
		var errOut bytes.Buffer
		cmd.Stderr = &errOut
		err := cmd.Run()
		if err == nil || !strings.Contains(errOut.String(), "error: could not download checksums.txt with curl, and gh is not on PATH\nfix: Check the network, and check that the release at https://github.com/secondshift-labs/gadfly/releases lists checksums.txt. On a machine without curl, install the GitHub CLI") {
			t.Errorf("%v, stderr %q", err, errOut.String())
		}
		if _, statErr := os.Stat(filepath.Join(home, ".local", "bin", "gadfly")); statErr == nil {
			t.Error("a binary was installed")
		}
	})
	t.Run("a platform with no build", func(t *testing.T) {
		f := newInstallFixtureOn(t, "3.5.0", "", "FreeBSD")
		if _, errOut, status := f.run(); status != 1 || !strings.Contains(errOut, "error: gadfly has no build for FreeBSD\nfix: Run this on Linux or macOS.\n") {
			t.Errorf("stderr %q, status %d", errOut, status)
		}
		if calls := f.d.Calls("gh"); len(calls) != 0 {
			t.Errorf("gh was called: %q", calls)
		}
	})
	t.Run("a plugin step that fails leaves the binary", func(t *testing.T) {
		f := newInstallFixture(t, "3.5.0", "")
		f.publish("3.5.0", "#!/bin/sh\ncase \"$1 $2\" in\n\"--version \") echo 'gadfly 3.5.0' ;;\n\"update --plugins\") echo 'pi: the plugin was not installed'; exit 1 ;;\nesac\n", "")
		out, errOut, status := f.run()
		if status != 1 || !strings.Contains(out, "Installed gadfly 3.5.0") || !strings.Contains(errOut, "error: the gadfly plugin was not set up in every harness\nfix: ") {
			t.Errorf("out %q, stderr %q, status %d", out, errOut, status)
		}
		if f.installed() == "" {
			t.Error("the binary went with the plugins' failure")
		}
	})
}

func TestTheInstallerUsesCurlAloneForAPublicRelease(t *testing.T) {
	f := newInstallFixture(t, "3.5.0", "")
	// The repository is public: curl is served each file, by the path of its URL after /releases/.
	served := standin.New(t)
	served.Add("curl", standin.Answer{Run: `
out=
while [ $# -gt 1 ]; do
	if [ "$1" = -o ]; then out=$2; fi
	shift
done
path=${1#*/releases/}
case "$path" in
latest/download/*) file='` + f.release + `'/${path#latest/download/} ;;
download/v3.5.0/*) file='` + f.release + `'/${path#download/v3.5.0/} ;;
*) exit 22 ;;
esac
[ -f "$file" ] || exit 22
/bin/cp "$file" "$out"
`})
	served.Add("gh", standin.Answer{Stderr: "gh must not be called\n", Status: 1})
	f.env[0] = "PATH=" + os.Getenv("PATH")
	out, errOut, status := f.run("GADFLY_NO_PLUGINS=1")
	if status != 0 || !strings.HasPrefix(out, "Installed gadfly 3.5.0 at ") {
		t.Fatalf("out %q, stderr %q, status %d", out, errOut, status)
	}
	if calls := served.Calls("gh"); len(calls) != 0 {
		t.Errorf("gh was called for a release that curl could download: %q", calls)
	}
	// The latest checksums first, and then the archive by its tag, over https alone.
	var urls []string
	for _, call := range served.Calls("curl") {
		urls = append(urls, call[len(call)-1])
		if joined := strings.Join(call, " "); !strings.Contains(joined, "--proto =https") || !strings.Contains(joined, "-f") {
			t.Errorf("curl was called as %q", joined)
		}
	}
	want := []string{
		"https://github.com/secondshift-labs/gadfly/releases/latest/download/checksums.txt",
		"https://github.com/secondshift-labs/gadfly/releases/download/v3.5.0/gadfly_3.5.0_linux_amd64.tar.gz",
	}
	if strings.Join(urls, " ") != strings.Join(want, " ") {
		t.Errorf("curl fetched %q, want %q", urls, want)
	}
}

func TestTheInstallerWorksWithNoCurl(t *testing.T) {
	// A machine with gh and no curl: the tools that the script runs, and nothing else.
	sum := "sha256sum"
	if _, err := exec.LookPath(sum); err != nil {
		sum = "shasum"
	}
	d := standin.Only(t, "mktemp", "rm", "awk", "tar", "gzip", "cp", "chmod", "mv", "mkdir", sum)
	release := t.TempDir()
	home := t.TempDir()
	f := &installFixture{t: t, d: d, release: release, home: home, dir: filepath.Join(home, "bin")}
	f.publish("3.5.0", "#!/bin/sh\necho 'gadfly 3.5.0'\n", "")
	d.Add("uname", standin.Answer{When: []string{"-s"}, Stdout: "Linux\n"}, standin.Answer{When: []string{"-m"}, Stdout: "x86_64\n"})
	d.Add("gh", standin.Answer{When: []string{"release", "download"}, Run: `
dir=; pat=
while [ $# -gt 0 ]; do
	case "$1" in
	--dir) dir=$2; shift ;;
	--pattern) pat=$2; shift ;;
	esac
	shift
done
[ -f '` + release + `'/"$pat" ] || exit 1
/bin/cp '` + release + `'/"$pat" "$dir/"
`})
	f.env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + home, "GADFLY_INSTALL_DIR=" + f.dir, "TMPDIR=" + t.TempDir(), "GADFLY_NO_PLUGINS=1"}
	out, errOut, status := f.run()
	if status != 0 || !strings.HasPrefix(out, "Installed gadfly 3.5.0 at ") {
		t.Fatalf("out %q, stderr %q, status %d", out, errOut, status)
	}
}
