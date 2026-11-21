package doctor

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/secondshift-labs/gadfly/internal/ghcli"
	"github.com/secondshift-labs/gadfly/internal/loupe"
	"github.com/secondshift-labs/gadfly/internal/proc"
)

// Refusal is a fix that gadfly will not make, with the command that the person can run instead.
type Refusal struct {
	Msg string
	Fix string
}

func (r *Refusal) Error() string { return r.Msg }

// Fix installs loupe with loupe's own installer when loupe is missing, and fixes nothing else. It needs a
// terminal on input and output, because the installer changes plugin settings in each harness and somebody must
// watch it. Its error is a *Refusal for what it will not do, and any other error is a fault.
func Fix(ctx context.Context, w io.Writer, env Env, terminal bool) error {
	if !terminal {
		return &Refusal{Msg: "`gadfly doctor --fix` runs only with a terminal on its input and output", Fix: "run `gadfly doctor --fix` yourself in a terminal"}
	}
	client := loupe.Client{Run: env.Run}
	if _, err := env.Run.LookPath("loupe"); err == nil {
		res, err := probeLoupe(ctx, env)
		if err == nil && res.Outcome == OK {
			_, err := fmt.Fprintf(w, "loupe %s is installed; nothing to fix\n", res.Detail)
			return err
		}
		// A loupe is there and is old or broken. Another install beside it would leave the old one first on PATH.
		managed, path, command, merr := client.Managed()
		if merr != nil {
			return merr
		}
		if managed {
			return &Refusal{Msg: "loupe at " + path + " was installed by mise", Fix: command}
		}
		if err != nil {
			return err
		}
		return &Refusal{Msg: res.Error, Fix: res.Fix}
	}
	if _, err := env.Run.LookPath("gh"); err != nil {
		return &Refusal{Msg: "the download of loupe's installer needs gh, which is not on PATH", Fix: "install the GitHub CLI from https://cli.github.com, then run `gadfly doctor --fix` again"}
	}

	dir, err := os.MkdirTemp("", "gadfly-loupe-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	if err := (ghcli.Client{Run: env.Run}).ReleaseDownload(ctx, loupe.Repo, "", []string{"install.sh", "checksums.txt"}, dir); err != nil {
		return err
	}
	script := filepath.Join(dir, "install.sh")
	if err := verify(script, filepath.Join(dir, "checksums.txt")); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(w, "running loupe's installer"); err != nil {
		return err
	}
	status, err := env.Run.Pass(ctx, proc.Cmd{Name: "sh", Args: []string{script}})
	if err != nil {
		return err
	}
	if status != 0 {
		return fmt.Errorf("loupe's installer exited with status %d", status)
	}
	return nil
}

// verify compares a file's SHA-256 with the line for its name in a checksums file of the form that goreleaser
// writes: the sum, two spaces and the name.
func verify(file, checksums string) error {
	name := filepath.Base(file)
	list, err := os.ReadFile(checksums)
	if err != nil {
		return fmt.Errorf("loupe's release has no checksums.txt: %w", err)
	}
	want := ""
	scanner := bufio.NewScanner(bytes.NewReader(list))
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) == 2 && strings.TrimPrefix(fields[1], "*") == name {
			want = fields[0]
		}
	}
	if want == "" {
		return fmt.Errorf("checksums.txt of loupe's release has no line for %s", name)
	}
	f, err := os.Open(file)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("loupe's release has no %s", name)
		}
		return err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	if got := hex.EncodeToString(h.Sum(nil)); !strings.EqualFold(got, want) {
		return fmt.Errorf("%s of loupe's release does not match checksums.txt: its SHA-256 is %s, and the list has %s", name, got, want)
	}
	return nil
}
