package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/creack/pty"
)

func runPTYForTest(t *testing.T, input, dir string) (string, string, int, string) {
	t.Helper()
	stateDir := t.TempDir()
	pwdFile := filepath.Join(stateDir, "pwd")
	cmd, err := newPTYShellCommand(input, dir, pwdFile)
	if err != nil {
		t.Fatalf("newPTYShellCommand: %v", err)
	}
	ptmx, err := pty.StartWithSize(cmd, ptyWinsize(100, 30))
	if err != nil {
		t.Fatalf("pty start: %v", err)
	}
	data, _ := io.ReadAll(ptmx)
	_ = ptmx.Close()
	waitErr := cmd.Wait()
	exitCode, errText := exitCodeFromError(waitErr)
	pwd := readPWD(pwdFile)
	_ = os.Remove(pwdFile)
	return string(data), pwd, exitCode, errText
}

func TestPTYCommandSeesATerminalAndPersistsWorkingDirectory(t *testing.T) {
	startDir := t.TempDir()
	output, pwd, exitCode, errText := runPTYForTest(t,
		`if [ -t 1 ]; then printf 'pty=yes\n'; else printf 'pty=no\n'; fi; cd /tmp`,
		startDir,
	)
	if exitCode != 0 || errText != "" {
		t.Fatalf("exit = %d, err = %q", exitCode, errText)
	}
	if !strings.Contains(output, "pty=yes") {
		t.Fatalf("command did not see a TTY: %q", output)
	}
	if pwd != "/tmp" {
		t.Fatalf("pwd snapshot = %q, want /tmp", pwd)
	}
}

func TestPTYCommandPreservesFailureExitCode(t *testing.T) {
	output, _, exitCode, errText := runPTYForTest(t, `printf 'bad\n' >&2; exit 7`, t.TempDir())
	if exitCode != 7 {
		t.Fatalf("exit code = %d, want 7 (err=%q)", exitCode, errText)
	}
	if !strings.Contains(output, "bad") {
		t.Fatalf("missing stderr: %q", output)
	}
}

func TestWrappedCommandContainsStatusAndPwdSnapshot(t *testing.T) {
	wrapped := wrappedCommand("echo hi")
	for _, want := range []string{"echo hi", "__brauniiterm_status=$?", "pwd -P", pwdEnvName} {
		if !strings.Contains(wrapped, want) {
			t.Fatalf("wrapped command missing %q:\n%s", want, wrapped)
		}
	}
}

func TestPTYForwardsInputToChild(t *testing.T) {
	stateDir := t.TempDir()
	pwdFile := filepath.Join(stateDir, "pwd")
	cmd, err := newPTYShellCommand(`read -p 'PTY-PROMPT: ' answer; echo "PTY-GOT:$answer"`, t.TempDir(), pwdFile)
	if err != nil {
		t.Fatal(err)
	}
	ptmx, err := pty.StartWithSize(cmd, ptyWinsize(100, 30))
	if err != nil {
		t.Fatal(err)
	}
	readDone := make(chan string, 1)
	go func() {
		data, _ := io.ReadAll(ptmx)
		readDone <- string(data)
	}()
	if _, err := ptmx.Write([]byte("Alice\n")); err != nil {
		t.Fatalf("write to pty: %v", err)
	}
	output := <-readDone
	_ = ptmx.Close()
	if err := cmd.Wait(); err != nil {
		t.Fatalf("wait: %v", err)
	}
	if !strings.Contains(output, "PTY-PROMPT:") || !strings.Contains(output, "PTY-GOT:Alice") {
		t.Fatalf("input did not reach the PTY child: %q", output)
	}
	_ = os.Remove(pwdFile)
}
