package main

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/term"
	"github.com/creack/pty"
)

// The interactive handoff runs in this same binary via a hidden subcommand.
// Bubble Tea uses tea.ExecProcess to release the terminal and start the helper;
// the helper then creates the actual PTY for the user's shell command.
const ptyHelperFlag = "__brauniiterm_pty_helper__"

type ptyRunSpec struct {
	Input      string `json:"input"`
	Dir        string `json:"dir"`
	PwdFile    string `json:"pwd_file"`
	ResultFile string `json:"result_file"`
}

type ptyRunResult struct {
	ExitCode int    `json:"exit_code"`
	Cwd      string `json:"cwd,omitempty"`
	Error    string `json:"error,omitempty"`
}

type ptyFinishedMsg struct {
	tabID    int
	runID    uint64
	exitCode int
	cwd      string
	errText  string
	duration time.Duration
}

func newPTYShellCommand(input, dir, pwdFile string) (*exec.Cmd, error) {
	if _, err := os.Stat(shellPath); err != nil {
		return nil, fmt.Errorf("%s is not available: %w", shellPath, err)
	}
	cmd := exec.Command(shellPath, "-c", wrappedCommand(input))
	cmd.Dir = dir

	// Interactive tools such as fastfetch need an explicitly capable terminal
	// description to emit 24-bit colors. The PTY is a real terminal, so tell the
	// child what it supports instead of inheriting a parent TERM=dumb.
	env := os.Environ()
	env = setEnv(env, "TERM", "xterm-256color")
	env = setEnv(env, "COLORTERM", "truecolor")
	env = setEnv(env, pwdEnvName, pwdFile)
	cmd.Env = env
	return cmd, nil
}

func setEnv(env []string, key, value string) []string {
	prefix := key + "="
	out := make([]string, 0, len(env)+1)
	for _, entry := range env {
		if strings.HasPrefix(entry, prefix) {
			continue
		}
		out = append(out, entry)
	}
	return append(out, prefix+value)
}

func ptyWinsize(width, height int) *pty.Winsize {
	return &pty.Winsize{
		Rows: uint16(max(1, height)),
		Cols: uint16(max(1, width)),
	}
}

func currentPTYWinsize() *pty.Winsize {
	width, height, err := term.GetSize(os.Stdout.Fd())
	if err != nil {
		return ptyWinsize(100, 30)
	}
	return ptyWinsize(width, height)
}

// startCapturedPTY runs non-interactive commands under a PTY too, but keeps the
// master side and streams its output into the viewport. This means `isatty`
// works, programs line-buffer properly, and stderr/stdout are merged just like a
// real terminal.
func (m *model) startCapturedPTY(s *session, raw, pwdPath string) tea.Cmd {
	started := time.Now()
	runID := s.runID

	cmd, err := newPTYShellCommand(raw, s.cwd, pwdPath)
	if err != nil {
		m.failCommandStart(s, err)
		_ = os.Remove(pwdPath)
		return nil
	}

	// StartWithSize is creack/pty's sized variant of pty.Start.
	ptmx, err := pty.StartWithSize(cmd, ptyWinsize(s.width, s.height))
	if err != nil {
		m.failCommandStart(s, err)
		_ = os.Remove(pwdPath)
		return nil
	}

	s.pty = ptmx
	s.pid = cmd.Process.Pid
	program := m.program

	return func() tea.Msg {
		readDone := make(chan struct{})
		go func() {
			defer close(readDone)
			buf := make([]byte, 32*1024)
			for {
				n, readErr := ptmx.Read(buf)
				if n > 0 && program != nil {
					program.Send(outputMsg{
						tabID: s.id,
						runID: runID,
						text:  string(buf[:n]),
					})
				}
				if readErr != nil {
					return
				}
			}
		}()

		waitErr := cmd.Wait()
		select {
		case <-readDone:
		case <-time.After(250 * time.Millisecond):
			// A background process may still hold the PTY slave open. The
			// command itself is done, so stop waiting for more output.
			_ = ptmx.Close()
			<-readDone
		}
		_ = ptmx.Close()

		exitCode, errText := exitCodeFromError(waitErr)
		cwd := readPWD(pwdPath)
		_ = os.Remove(pwdPath)

		return commandDoneMsg{
			tabID:    s.id,
			runID:    runID,
			exitCode: exitCode,
			errText:  errText,
			cwd:      cwd,
			duration: time.Since(started),
		}
	}
}

// startInteractivePTY uses tea.ExecProcess to suspend Bubble Tea, hand the real
// terminal to a helper, and restore the TUI when the helper exits. The helper
// starts the shell command with pty.StartWithSize.
func (m *model) startInteractivePTY(s *session, raw, pwdPath string) tea.Cmd {
	resultFile, err := os.CreateTemp("", "brauniiterm-pty-result-*")
	if err != nil {
		m.failCommandStart(s, err)
		_ = os.Remove(pwdPath)
		return nil
	}
	resultPath := resultFile.Name()
	_ = resultFile.Close()

	spec := ptyRunSpec{
		Input:      raw,
		Dir:        s.cwd,
		PwdFile:    pwdPath,
		ResultFile: resultPath,
	}
	specJSON, err := json.Marshal(spec)
	if err != nil {
		m.failCommandStart(s, err)
		_ = os.Remove(pwdPath)
		_ = os.Remove(resultPath)
		return nil
	}
	encoded := base64.StdEncoding.EncodeToString(specJSON)

	exe, err := os.Executable()
	if err != nil {
		m.failCommandStart(s, err)
		_ = os.Remove(pwdPath)
		_ = os.Remove(resultPath)
		return nil
	}

	helper := exec.Command(exe, ptyHelperFlag, encoded)
	started := time.Now()
	runID := s.runID
	s.pty = nil

	return tea.ExecProcess(helper, func(execErr error) tea.Msg {
		result, readErr := readPTYResult(resultPath)
		_ = os.Remove(resultPath)
		_ = os.Remove(pwdPath)

		errText := result.Error
		exitCode := result.ExitCode
		switch {
		case execErr != nil && errText == "":
			exitCode, errText = exitCodeFromError(execErr)
		case readErr != nil && errText == "":
			exitCode = -1
			errText = "interactive helper returned no result: " + readErr.Error()
		}

		return ptyFinishedMsg{
			tabID:    s.id,
			runID:    runID,
			exitCode: exitCode,
			cwd:      result.Cwd,
			errText:  errText,
			duration: time.Since(started),
		}
	})
}

func (m *model) failCommandStart(s *session, err error) {
	s.running = false
	s.pid = 0
	s.pty = nil
	s.statusKnown = true
	s.lastExit = -1
	s.addNotice("cannot start command: " + err.Error())
}

func (s *session) resizePTY(width, height int) {
	if s.pty == nil {
		return
	}
	_ = pty.Setsize(s.pty, ptyWinsize(width, height))
}

func exitCodeFromError(err error) (int, string) {
	if err == nil {
		return 0, ""
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		exitCode := exitErr.ExitCode()
		if ws, ok := exitErr.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			exitCode = 128 + int(ws.Signal())
		}
		return exitCode, ""
	}
	return -1, err.Error()
}

func readPWD(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	candidate := strings.TrimSpace(string(data))
	if info, err := os.Stat(candidate); err == nil && info.IsDir() {
		return candidate
	}
	return ""
}

func readPTYResult(path string) (ptyRunResult, error) {
	var result ptyRunResult
	data, err := os.ReadFile(path)
	if err != nil {
		return result, err
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return result, err
	}
	return result, nil
}

// runPTYHelper is executed in a child copy of the BrauniiTerm binary after
// Bubble Tea has released the terminal. It allocates the PTY, puts the real
// terminal in raw mode, and proxies bytes and window-size changes until the
// child exits. It always writes a result file so the parent can distinguish the
// command's status from the helper's own status.
func runPTYHelper(encoded string) int {
	var spec ptyRunSpec
	result := ptyRunResult{ExitCode: -1}

	finish := func() int {
		data, err := json.Marshal(result)
		if err != nil {
			return 1
		}
		if err := os.WriteFile(spec.ResultFile, data, 0o600); err != nil {
			fmt.Fprintf(os.Stderr, "brauniiterm: cannot write PTY result: %v\n", err)
			return 1
		}
		return 0
	}

	payload, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		result.Error = "invalid PTY helper payload: " + err.Error()
		return finish()
	}
	if err := json.Unmarshal(payload, &spec); err != nil {
		result.Error = "invalid PTY helper spec: " + err.Error()
		return finish()
	}

	cmd, err := newPTYShellCommand(spec.Input, spec.Dir, spec.PwdFile)
	if err != nil {
		result.Error = err.Error()
		return finish()
	}

	// The parent has restored the terminal to cooked mode before starting us.
	// The program inside the PTY expects raw input from the real terminal.
	state, err := term.MakeRaw(os.Stdin.Fd())
	if err != nil {
		result.Error = "cannot put terminal in raw mode: " + err.Error()
		return finish()
	}
	defer func() { _ = term.Restore(os.Stdin.Fd(), state) }()

	// StartWithSize is creack/pty's sized variant of pty.Start.
	ptmx, err := pty.StartWithSize(cmd, currentPTYWinsize())
	if err != nil {
		result.Error = "cannot start PTY: " + err.Error()
		return finish()
	}
	defer func() { _ = ptmx.Close() }()

	winch := make(chan os.Signal, 1)
	signal.Notify(winch, syscall.SIGWINCH)
	defer signal.Stop(winch)
	go func() {
		for range winch {
			if err := pty.Setsize(ptmx, currentPTYWinsize()); err == nil {
				_ = cmd.Process.Signal(syscall.SIGWINCH)
			}
		}
	}()

	go func() {
		_, _ = io.Copy(ptmx, os.Stdin)
	}()

	// Drain the PTY until the child closes its side. EIO is the normal Linux
	// result after the slave closes, so it is intentionally ignored.
	_, _ = io.Copy(os.Stdout, ptmx)
	waitErr := cmd.Wait()

	exitCode, errText := exitCodeFromError(waitErr)
	result.ExitCode = exitCode
	result.Error = errText
	result.Cwd = readPWD(spec.PwdFile)
	return finish()
}

var interactivePrograms = map[string]bool{
	"nano": true, "pico": true,
	"vi": true, "vim": true, "nvim": true, "view": true, "vimdiff": true,
	"emacs": true, "micro": true, "hx": true, "helix": true,
	"kak": true, "kakoune": true, "joe": true, "mcedit": true,
	"less": true, "more": true, "most": true, "pg": true,
	"man": true, "info": true,
	"top": true, "htop": true, "btop": true, "btm": true, "atop": true,
	"iotop": true, "nmon": true, "glances": true, "watch": true,
	"mc": true, "ranger": true, "nnn": true, "lf": true, "vifm": true, "broot": true,
	"tig": true, "lazygit": true, "lazydocker": true,
	"ssh": true, "sftp": true, "mosh": true, "telnet": true,
	"tmux": true, "screen": true, "zellij": true,
	"fzf": true, "sk": true, "dialog": true, "whiptail": true,
	"ncdu": true, "ncmpcpp": true, "alsamixer": true, "nmtui": true,
	"gdb": true, "lldb": true, "radare2": true, "r2": true,
	"su": true, "visudo": true,
	"irssi": true, "weechat": true, "mutt": true, "neomutt": true,
	"alpine": true, "pine": true, "newsboat": true,
	"cmatrix": true, "cava": true,
}

var replPrograms = map[string]bool{
	"python": true, "python3": true, "pypy": true, "pypy3": true,
	"ipython": true, "ipython3": true,
	"node": true, "nodejs": true, "deno": true,
	"ruby": true, "irb": true, "php": true, "lua": true, "luajit": true,
	"R": true, "julia": true, "ghci": true, "iex": true, "erl": true,
	"psql": true, "mysql": true, "mariadb": true, "sqlite3": true,
	"redis-cli": true, "mongosh": true, "mongo": true, "sqlplus": true, "cqlsh": true,
}

var commandWrappers = map[string]bool{
	"sudo": true, "doas": true, "env": true, "command": true, "builtin": true,
	"nohup": true, "nice": true, "ionice": true, "time": true, "timeout": true,
	"stdbuf": true, "taskset": true, "chrt": true,
}

// isInteractiveCommand decides which commands need a full terminal handoff.
// Commands not in this list still run under a PTY, but their output is captured
// in the viewport.
func isInteractiveCommand(input string) bool {
	fields := strings.Fields(input)
	if len(fields) == 0 {
		return false
	}

	idx := 0
	for idx < len(fields) && isEnvAssignment(fields[idx]) {
		idx++
	}
	if idx >= len(fields) {
		return false
	}

	name := filepath.Base(fields[idx])
	args := fields[idx+1:]

	if commandAvailable(fields[idx]) && (interactivePrograms[name] || (replPrograms[name] && replIsInteractive(name, args))) {
		return true
	}

	if !commandWrappers[name] {
		return false
	}
	for i, arg := range args {
		if i >= 12 {
			break
		}
		if strings.HasPrefix(arg, "-") || strings.Contains(arg, "=") {
			continue
		}
		if !commandAvailable(arg) {
			continue
		}
		base := filepath.Base(arg)
		rest := args[i+1:]
		if interactivePrograms[base] || (replPrograms[base] && replIsInteractive(base, rest)) {
			return true
		}
	}
	return false
}

func isEnvAssignment(field string) bool {
	idx := strings.IndexByte(field, '=')
	if idx <= 0 {
		return false
	}
	for i, r := range field[:idx] {
		if i == 0 && !(r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')) {
			return false
		}
		if !(r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')) {
			return false
		}
	}
	return true
}

func commandAvailable(name string) bool {
	if name == "" {
		return false
	}
	_, err := exec.LookPath(name)
	return err == nil
}

func replIsInteractive(name string, args []string) bool {
	switch name {
	case "python", "python3", "pypy", "pypy3":
		for _, arg := range args {
			if arg == "-c" || arg == "-m" || isHelpOrVersion(arg) {
				return false
			}
			if arg == "-i" || arg == "--interactive" {
				return true
			}
			if !strings.HasPrefix(arg, "-") {
				return false
			}
		}
		return true
	case "node", "nodejs", "deno":
		for _, arg := range args {
			if arg == "-e" || arg == "--eval" || isHelpOrVersion(arg) {
				return false
			}
			if arg == "-i" || arg == "--interactive" {
				return true
			}
			if !strings.HasPrefix(arg, "-") {
				return false
			}
		}
		return true
	case "bash", "sh", "zsh", "fish", "dash", "ksh":
		for _, arg := range args {
			if arg == "-c" || isHelpOrVersion(arg) {
				return false
			}
			if !strings.HasPrefix(arg, "-") {
				return false
			}
		}
		return true
	case "sqlite3":
		nonFlags := 0
		for _, arg := range args {
			if isHelpOrVersion(arg) {
				return false
			}
			if !strings.HasPrefix(arg, "-") {
				nonFlags++
			}
		}
		return nonFlags <= 1
	case "psql", "mysql", "mariadb":
		for _, arg := range args {
			switch arg {
			case "-c", "--command", "-f", "--file", "-e", "--execute", "-V", "--version", "-?", "--help":
				return false
			}
		}
		return true
	case "redis-cli":
		for _, arg := range args {
			if arg == "--version" || arg == "--help" {
				return false
			}
			if !strings.HasPrefix(arg, "-") {
				return false
			}
		}
		return true
	default:
		return len(args) == 0
	}
}

func isHelpOrVersion(arg string) bool {
	switch arg {
	case "-h", "--help", "-V", "--version":
		return true
	default:
		return false
	}
}
