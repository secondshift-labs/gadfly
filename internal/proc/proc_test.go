package proc

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCaptureReturnsOutputAndStatus(t *testing.T) {
	res, err := OS{}.Capture(context.Background(), Cmd{Name: "sh", Args: []string{"-c", "echo out; echo err >&2; exit 7"}})
	if err != nil {
		t.Fatal(err)
	}
	if got := string(res.Stdout); got != "out\n" {
		t.Errorf("stdout = %q", got)
	}
	if got := string(res.Stderr); got != "err\n" {
		t.Errorf("stderr = %q", got)
	}
	if res.Status != 7 {
		t.Errorf("status = %d, want 7", res.Status)
	}
}

func TestCaptureReportsAMissingProgram(t *testing.T) {
	_, err := OS{}.Capture(context.Background(), Cmd{Name: "gadfly-no-such-program"})
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func TestCaptureStopsAChildPastItsLimit(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "survived")
	start := time.Now()
	// The grandchild would write the marker if the stop reached only the child.
	script := "(sleep 2; echo late > '" + marker + "') & sleep 30"
	_, err := OS{}.Capture(context.Background(), Cmd{Name: "sh", Args: []string{"-c", script}, Limit: 200 * time.Millisecond})
	if !errors.Is(err, ErrTimeout) {
		t.Fatalf("err = %v, want ErrTimeout", err)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("the call took %s, so the child was not stopped", took)
	}
	time.Sleep(2500 * time.Millisecond)
	if _, err := os.Stat(marker); err == nil {
		t.Error("a process that the child started outlived the stop")
	}
}

func TestHostileArgumentsReachAChildWhole(t *testing.T) {
	hostile := []string{
		"plain",
		"two words",
		"$(touch /tmp/gadfly-proc-test)",
		"`id`",
		"a;b|c&d",
		"quote'single",
		`quote"double`,
		"line\nbreak",
		"*",
		"",
		"--flag=$HOME",
	}
	args := append([]string{"-c", `for a in "$@"; do printf '%s\0' "$a"; done`, "sh"}, hostile...)
	res, err := OS{}.Capture(context.Background(), Cmd{Name: "sh", Args: args})
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Split(strings.TrimSuffix(string(res.Stdout), "\x00"), "\x00")
	if len(got) != len(hostile) {
		t.Fatalf("the child saw %d arguments, want %d: %q", len(got), len(hostile), got)
	}
	for i := range hostile {
		if got[i] != hostile[i] {
			t.Errorf("argument %d = %q, want %q", i, got[i], hostile[i])
		}
	}
}

func TestCaptureAddsEnvAndUsesDir(t *testing.T) {
	dir := t.TempDir()
	res, err := OS{}.Capture(context.Background(), Cmd{Name: "sh", Args: []string{"-c", `echo "$GADFLY_PROC_TEST"; pwd -P`}, Dir: dir, Env: []string{"GADFLY_PROC_TEST=set"}})
	if err != nil {
		t.Fatal(err)
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(res.Stdout), "set\n"+real+"\n"; got != want {
		t.Errorf("stdout = %q, want %q", got, want)
	}
}

func TestPassReturnsTheStatus(t *testing.T) {
	status, err := OS{}.Pass(context.Background(), Cmd{Name: "sh", Args: []string{"-c", "exit 5"}})
	if err != nil {
		t.Fatal(err)
	}
	if status != 5 {
		t.Errorf("status = %d, want 5", status)
	}
	if _, err := (OS{}).Pass(context.Background(), Cmd{Name: "gadfly-no-such-program"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}

func TestADetachedChildOutlivesTheCall(t *testing.T) {
	dir := t.TempDir()
	done := filepath.Join(dir, "done")
	log := filepath.Join(dir, "child.log")
	script := "echo started; sleep 0.5; echo \"$ONLY\" > '" + done + "'"
	err := OS{}.Detach(Cmd{Name: "sh", Args: []string{"-c", script}, Env: []string{"ONLY=mine", "PATH=" + os.Getenv("PATH")}}, log)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(done); err == nil {
		t.Fatal("the child had finished before Detach returned, so the test shows nothing")
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		if b, err := os.ReadFile(done); err == nil && len(b) > 0 {
			if string(b) != "mine\n" {
				t.Errorf("the child's environment gave %q, want its own", b)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the detached child never finished")
		}
		time.Sleep(50 * time.Millisecond)
	}
	b, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != "started\n" {
		t.Errorf("log = %q, want the child's output", b)
	}
}

func TestDetachAddsToAnExistingLog(t *testing.T) {
	log := filepath.Join(t.TempDir(), "child.log")
	if err := os.WriteFile(log, []byte("before\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := (OS{}).Detach(Cmd{Name: "sh", Args: []string{"-c", "echo after"}}, log); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		b, err := os.ReadFile(log)
		if err != nil {
			t.Fatal(err)
		}
		if string(b) == "before\nafter\n" {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("log = %q", b)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
