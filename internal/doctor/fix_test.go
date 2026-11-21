package doctor

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/secondshift-labs/gadfly/internal/testutil/standin"
)

func fix(t *testing.T, terminal bool) (string, error) {
	t.Helper()
	var out bytes.Buffer
	err := Fix(context.Background(), &out, env(), terminal)
	return out.String(), err
}

// release gives the stand-in gh a release to download: an installer that writes a marker, and a checksums file
// that holds sum for it, or the installer's real sum when sum is empty.
func release(t *testing.T, d *standin.Dir, installer, sum string) (marker string) {
	t.Helper()
	files := t.TempDir()
	marker = filepath.Join(t.TempDir(), "installed")
	script := strings.ReplaceAll(installer, "@MARKER@", marker)
	if sum == "" {
		h := sha256.Sum256([]byte(script))
		sum = hex.EncodeToString(h[:])
	}
	if err := os.WriteFile(filepath.Join(files, "install.sh"), []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
	checksums := "0000  loupe_0.26.0_linux_amd64.tar.gz\n" + sum + "  install.sh\n"
	if err := os.WriteFile(filepath.Join(files, "checksums.txt"), []byte(checksums), 0o600); err != nil {
		t.Fatal(err)
	}
	// The sixth argument is the folder after --dir.
	d.Add("gh", standin.Answer{When: []string{"release", "download"}, Run: `/bin/cp '` + files + `'/* "$6"/`})
	return marker
}

func TestFixRefusesWithNoTerminal(t *testing.T) {
	d := standin.Only(t, "sh")
	marker := release(t, d, "echo ran > '@MARKER@'\n", "")
	_, err := fix(t, false)
	var refusal *Refusal
	if !errors.As(err, &refusal) || !strings.Contains(refusal.Msg, "terminal") || refusal.Fix == "" {
		t.Fatalf("err = %v, want a refusal that names the terminal", err)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("the installer ran with no terminal")
	}
	if calls := d.Calls("gh"); len(calls) != 0 {
		t.Errorf("gh was called: %q", calls)
	}
}

func TestFixInstallsAMissingLoupe(t *testing.T) {
	d := standin.Only(t, "sh")
	marker := release(t, d, "echo ran > '@MARKER@'\n", "")
	out, err := fix(t, true)
	if err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(marker); err != nil || string(b) != "ran\n" {
		t.Errorf("the installer did not run: %q, %v", b, err)
	}
	if out != "running loupe's installer\n" {
		t.Errorf("out = %q", out)
	}
	calls := d.Calls("gh")
	if len(calls) != 1 || strings.Join(calls[0][:4], " ") != "release download --repo github.com/secondshift-labs/loupe" {
		t.Errorf("gh calls = %q", calls)
	}
	if got := strings.Join(calls[0][6:], " "); got != "--clobber --pattern install.sh --pattern checksums.txt" {
		t.Errorf("gh was asked for %q", got)
	}
	// The download folder is removed afterwards.
	if calls[0][4] != "--dir" {
		t.Fatalf("gh calls = %q", calls)
	}
	if _, err := os.Stat(calls[0][5]); !os.IsNotExist(err) {
		t.Errorf("the download folder %s is still there", calls[0][5])
	}
}

func TestFixDoesNotRunAnInstallerThatFailsItsChecksum(t *testing.T) {
	d := standin.Only(t, "sh")
	marker := release(t, d, "echo ran > '@MARKER@'\n", strings.Repeat("ab", 32))
	_, err := fix(t, true)
	if err == nil || !strings.Contains(err.Error(), "does not match checksums.txt") {
		t.Fatalf("err = %v", err)
	}
	var refusal *Refusal
	if errors.As(err, &refusal) {
		t.Error("a failed checksum is a refusal, want a fault")
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("the installer ran")
	}
}

func TestFixReportsAnInstallerThatFails(t *testing.T) {
	d := standin.Only(t, "sh")
	release(t, d, "exit 9\n", "")
	_, err := fix(t, true)
	if err == nil || err.Error() != "loupe's installer exited with status 9" {
		t.Fatalf("err = %v", err)
	}
}

func TestFixReportsADownloadThatFails(t *testing.T) {
	d := standin.Only(t, "sh")
	d.Add("gh", standin.Answer{Stderr: "release not found\n", Status: 1})
	_, err := fix(t, true)
	if err == nil || !strings.Contains(err.Error(), "release not found") {
		t.Fatalf("err = %v", err)
	}
}

func TestFixNeedsGh(t *testing.T) {
	standin.Only(t, "sh")
	_, err := fix(t, true)
	var refusal *Refusal
	if !errors.As(err, &refusal) || !strings.Contains(refusal.Msg, "gh") {
		t.Fatalf("err = %v, want a refusal that names gh", err)
	}
}

func TestFixLeavesAGoodLoupeAlone(t *testing.T) {
	d := standin.Only(t, "sh")
	d.Add("loupe", standin.Answer{Stdout: loupeCurrent})
	marker := release(t, d, "echo ran > '@MARKER@'\n", "")
	out, err := fix(t, true)
	if err != nil {
		t.Fatal(err)
	}
	if out != "loupe 0.26.0 is installed; nothing to fix\n" {
		t.Errorf("out = %q", out)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("the installer ran")
	}
}

func TestFixRefusesAnOldLoupe(t *testing.T) {
	d := standin.Only(t, "sh")
	d.Add("loupe", standin.Answer{Stdout: `{"loupeVersion":"0.12.0"}`})
	marker := release(t, d, "echo ran > '@MARKER@'\n", "")
	_, err := fix(t, true)
	var refusal *Refusal
	if !errors.As(err, &refusal) || refusal.Msg != "loupe 0.12.0 is older than 0.26.0" || refusal.Fix != "loupe update" {
		t.Fatalf("err = %#v", err)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("the installer ran")
	}
}

func TestFixRefusesAManagedLoupe(t *testing.T) {
	// An old loupe that is a link into a folder that mise would own.
	real := filepath.Join(t.TempDir(), "mise", "installs", "github-secondshift-labs-loupe", "0.12.0")
	if err := os.MkdirAll(real, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(real, "loupe"), []byte("#!/bin/sh\necho '{\"loupeVersion\":\"0.12.0\"}'\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	d := standin.Only(t, "sh")
	if err := os.Symlink(filepath.Join(real, "loupe"), filepath.Join(d.Path(), "loupe")); err != nil {
		t.Fatal(err)
	}
	marker := release(t, d, "echo ran > '@MARKER@'\n", "")
	_, err := fix(t, true)
	var refusal *Refusal
	if !errors.As(err, &refusal) {
		t.Fatalf("err = %v, want a refusal", err)
	}
	if !strings.Contains(refusal.Msg, "was installed by mise") || refusal.Fix != "mise use -g github:secondshift-labs/loupe@latest" {
		t.Errorf("refusal = %+v", refusal)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("the installer ran")
	}
}

func TestVerify(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "install.sh")
	if err := os.WriteFile(file, []byte("echo hi\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h := sha256.Sum256([]byte("echo hi\n"))
	sum := hex.EncodeToString(h[:])
	list := filepath.Join(dir, "checksums.txt")
	write := func(text string) {
		t.Helper()
		if err := os.WriteFile(list, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(sum + "  install.sh\n")
	if err := verify(file, list); err != nil {
		t.Errorf("a matching sum: %v", err)
	}
	write(strings.ToUpper(sum) + " *install.sh\n")
	if err := verify(file, list); err != nil {
		t.Errorf("an upper-case sum with a binary mark: %v", err)
	}
	write(sum + "  other.sh\n")
	if err := verify(file, list); err == nil || !strings.Contains(err.Error(), "no line for install.sh") {
		t.Errorf("no line: %v", err)
	}
	write(sum + "  install.sh\n")
	if err := verify(filepath.Join(dir, "absent.sh"), list); err == nil {
		t.Error("a file with no line and no content passed")
	}
	if err := verify(file, filepath.Join(dir, "absent.txt")); err == nil || !strings.Contains(err.Error(), "no checksums.txt") {
		t.Errorf("no list: %v", err)
	}
}
