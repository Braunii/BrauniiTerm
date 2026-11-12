package main

import (
	"bytes"
	"fmt"
	"os"
	"strings"
	"syscall"
	"time"

	"github.com/charmbracelet/bubbles/viewport"
	"github.com/charmbracelet/x/ansi"
)

const (
	maxHistoryEntries = 500
	maxOutputEntries  = 20000
	shellPath         = "/bin/bash"
	pwdEnvName        = "BRAUNII_TERM_PWD_FILE"
)

type entryKind uint8

const (
	entryBanner entryKind = iota
	entryHint
	entryCommand
	entryOutput
	entryExitOK
	entryExitFail
	entryNotice
)

type outputEntry struct {
	kind   entryKind
	text   string
	prompt string
	stderr bool
}

type session struct {
	id       int
	cwd      string
	width    int
	height   int
	viewport viewport.Model

	entries  []outputEntry
	rendered strings.Builder

	stdoutBuf  []byte
	stderrBuf  []byte
	liveLine   string
	liveStderr bool

	history       []string
	historyCursor int
	historyDraft  string
	pendingInput  string

	running      bool
	pid          int
	pty          *os.File
	runID        uint64
	interrupting bool
	commandName  string

	statusKnown  bool
	lastExit     int
	lastDuration time.Duration
}

func newSession(id int, cwd string, width, height int) *session {
	s := &session{
		id:            id,
		cwd:           cwd,
		width:         width,
		height:        height,
		historyCursor: 0,
	}
	s.viewport = viewport.New(width, height)
	s.viewport.MouseWheelEnabled = true
	s.viewport.MouseWheelDelta = 3

	s.addEntry(outputEntry{
		kind: entryBanner,
		text: fmt.Sprintf("BRAUNIITERM  //  session %d  //  %s", id, cwd),
	})
	s.addEntry(outputEntry{
		kind: entryHint,
		text: "A Bubble Tea shell multiplexer. Type a command, use PgUp/PgDn or the mouse wheel to scroll.",
	})
	s.addEntry(outputEntry{
		kind: entryHint,
		text: "Tab completes commands and paths while typing. Tab on an empty prompt switches tabs; Alt+←/→ always switches.",
	})
	s.addEntry(outputEntry{
		kind: entryHint,
		text: "Ctrl+T opens a tab, Ctrl+W closes it. Built-ins: exit, clear.",
	})
	s.addEntry(outputEntry{kind: entryHint, text: ""})
	s.refresh(true)
	return s
}

func (s *session) resize(width, height int) {
	follow := s.viewport.AtBottom()
	s.width = width
	s.height = height
	s.viewport.Width = width
	s.viewport.Height = height
	s.rebuild()
	s.viewport.SetContent(s.viewportContent())
	if follow {
		s.viewport.GotoBottom()
	}
}

func (s *session) addEntry(e outputEntry) {
	s.entries = append(s.entries, e)
	if len(s.entries) > maxOutputEntries {
		drop := len(s.entries) - maxOutputEntries
		s.entries = append([]outputEntry(nil), s.entries[drop:]...)
		s.rebuild()
		return
	}
	s.renderEntry(e)
}

// refresh pushes the current rendered transcript into the viewport. The
// viewport's content is kept as already-highlighted ANSI text so scrolling
// remains cheap in the common case.
func (s *session) refresh(forceBottom bool) {
	follow := forceBottom || s.viewport.AtBottom()
	s.viewport.SetContent(s.viewportContent())
	if follow {
		s.viewport.GotoBottom()
	}
}

// viewportContent combines the committed transcript with the current partial
// output line. Prompts such as "Password:" or "[y/N]" usually have no trailing
// newline, so rendering the partial line is what makes them visible while the
// command is waiting for input.
func (s *session) viewportContent() string {
	content := s.rendered.String()
	if s.liveLine == "" {
		return content
	}
	live := highlightOutput(s.liveLine, s.liveStderr)
	if live == "" {
		return content
	}
	return content + wrapBlock(live, s.width)
}

func (s *session) rebuild() {
	s.rendered.Reset()
	for _, entry := range s.entries {
		s.renderEntry(entry)
	}
}

func (s *session) renderEntry(e outputEntry) {
	var line string
	switch e.kind {
	case entryBanner:
		line = gradientText("◆ BRAUNIITERM") + "  " + bannerST.Render(strings.TrimPrefix(e.text, "BRAUNIITERM  //  "))
	case entryHint:
		if e.text == "" {
			line = ""
		} else {
			line = bannerST.Render("  " + e.text)
		}
	case entryCommand:
		line = gradientText(e.prompt) + " " + highlightShell(e.text)
	case entryOutput:
		line = highlightOutput(e.text, e.stderr)
	case entryExitOK:
		line = exitOKST.Render("  ↳ " + e.text)
	case entryExitFail:
		line = exitFailST.Render("  ↳ " + e.text)
	case entryNotice:
		line = bannerAccentST.Render("  " + e.text)
	}
	s.rendered.WriteString(wrapBlock(line, s.width))
	s.rendered.WriteByte('\n')
}

func (s *session) addCommand(prompt, command string) {
	s.addEntry(outputEntry{kind: entryCommand, prompt: prompt, text: command})
	s.refresh(true)
}

func (s *session) addNotice(text string) {
	s.addEntry(outputEntry{kind: entryNotice, text: text})
	s.refresh(false)
}

func (s *session) addExit(exitCode int, elapsed time.Duration, errText string) {
	text := ""
	switch {
	case errText != "":
		text = errText
		s.addEntry(outputEntry{kind: entryExitFail, text: text})
	case exitCode == 130:
		text = "interrupted"
		s.addEntry(outputEntry{kind: entryExitFail, text: text})
	case exitCode != 0:
		text = fmt.Sprintf("exit %d · %s", exitCode, shortDuration(elapsed))
		s.addEntry(outputEntry{kind: entryExitFail, text: text})
	default:
		text = fmt.Sprintf("exit 0 · %s", shortDuration(elapsed))
		s.addEntry(outputEntry{kind: entryExitOK, text: text})
	}
	s.refresh(false)
}

func shortDuration(d time.Duration) string {
	if d < time.Millisecond {
		return "<1ms"
	}
	if d < time.Second {
		return fmt.Sprintf("%dms", d.Milliseconds())
	}
	return fmt.Sprintf("%.2fs", d.Seconds())
}

func (s *session) handleOutput(text string, stderr bool) {
	buf := &s.stdoutBuf
	if stderr {
		buf = &s.stderrBuf
	}
	*buf = append(*buf, text...)

	var lines []string
	for {
		idx := bytes.IndexByte(*buf, '\n')
		if idx < 0 {
			break
		}
		line := string((*buf)[:idx])
		line = strings.TrimSuffix(line, "\r")
		lines = append(lines, line)
		*buf = (*buf)[idx+1:]
	}
	// Keep only the text after the last carriage return for live progress
	// updates, but do not trim a trailing CR: some programs emit a new partial
	// line immediately afterward and we want to display it on the next update.
	if len(*buf) > 0 {
		if idx := bytes.LastIndexByte(*buf, '\r'); idx >= 0 && idx+1 < len(*buf) {
			*buf = (*buf)[idx+1:]
		}
		if len(*buf) > 1<<20 {
			*buf = (*buf)[len(*buf)-(1<<19):]
		}
	}

	for _, line := range lines {
		s.addEntry(outputEntry{kind: entryOutput, text: line, stderr: stderr})
	}
	s.liveLine = string(*buf)
	s.liveStderr = stderr
	if len(lines) == 0 && s.liveLine == "" {
		return
	}
	s.refresh(false)
}

func (s *session) flushPartialOutput() {
	s.liveLine = ""
	s.liveStderr = false
	for _, stream := range []struct {
		buf    *[]byte
		stderr bool
	}{
		{&s.stdoutBuf, false},
		{&s.stderrBuf, true},
	} {
		if len(*stream.buf) == 0 {
			continue
		}
		line := strings.TrimSuffix(string(*stream.buf), "\r")
		*stream.buf = (*stream.buf)[:0]
		s.addEntry(outputEntry{kind: entryOutput, text: line, stderr: stream.stderr})
	}
	s.refresh(false)
}

func (s *session) clear() {
	s.entries = nil
	s.rendered.Reset()
	s.stdoutBuf = s.stdoutBuf[:0]
	s.stderrBuf = s.stderrBuf[:0]
	s.liveLine = ""
	s.liveStderr = false
	s.viewport.SetContent("")
	s.viewport.GotoTop()
}

func (s *session) pushHistory(command string) {
	if strings.TrimSpace(command) == "" {
		return
	}
	if n := len(s.history); n > 0 && s.history[n-1] == command {
		s.historyCursor = len(s.history)
		return
	}
	if len(s.history) >= maxHistoryEntries {
		s.history = append([]string(nil), s.history[1:]...)
	}
	s.history = append(s.history, command)
	s.historyCursor = len(s.history)
	s.historyDraft = ""
}

func (s *session) historyUp(current string) (string, bool) {
	if len(s.history) == 0 {
		return current, false
	}
	if s.historyCursor == len(s.history) {
		s.historyDraft = current
	}
	if s.historyCursor > 0 {
		s.historyCursor--
	}
	return s.history[s.historyCursor], true
}

func (s *session) historyDown(current string) (string, bool) {
	if len(s.history) == 0 {
		return current, false
	}
	if s.historyCursor < len(s.history)-1 {
		s.historyCursor++
		return s.history[s.historyCursor], true
	}
	if s.historyCursor < len(s.history) {
		s.historyCursor = len(s.history)
		return s.historyDraft, true
	}
	return current, false
}

// outputMsg streams one chunk of stdout/stderr back to the Bubble Tea event
// loop. Chunks are split into complete lines there so the viewport never
// flickers with half a line.
type outputMsg struct {
	tabID  int
	runID  uint64
	text   string
	stderr bool
}

type commandDoneMsg struct {
	tabID    int
	runID    uint64
	exitCode int
	errText  string
	cwd      string
	duration time.Duration
}

func wrappedCommand(input string) string {
	// aliases were snapshotted from ~/.bashrc at startup; expand_aliases is
	// required because each command runs in a non-interactive bash -c shell.
	// Keep the definitions on their own lines so bash parses and installs them
	// before it parses the user's command.
	aliases := strings.TrimSpace(os.Getenv(aliasEnvName))

	var b strings.Builder
	b.WriteString("\\builtin unset " + aliasEnvName + "\n")
	b.WriteString("shopt -s expand_aliases\n")
	if aliases != "" {
		b.WriteString(aliases)
		b.WriteByte('\n')
	}
	b.WriteString(input)
	b.WriteString("\n")

	// Backslashes prevent user aliases from expanding inside BrauniiTerm's
	// internal status/snapshot commands.
	b.WriteString("__brauniiterm_status=$?\n")
	b.WriteString("\\command pwd -P >\"$" + pwdEnvName + "\" 2>/dev/null\n")
	b.WriteString("\\builtin exit \"$__brauniiterm_status\"\n")
	return b.String()
}

func killGroup(pid int, sig syscall.Signal) {
	if pid <= 0 {
		return
	}
	_ = syscall.Kill(-pid, sig)
}

func (s *session) scrollPageUp() {
	s.viewport.PageUp()
}

func (s *session) scrollPageDown() {
	s.viewport.PageDown()
}

func wrapBlock(s string, width int) string {
	if width <= 0 {
		return s
	}
	var out []string
	for _, line := range strings.Split(s, "\n") {
		if ansi.StringWidth(line) <= width {
			out = append(out, line)
			continue
		}
		wrapped := ansi.Wrap(line, width, " -/.,:_")
		out = append(out, strings.Split(wrapped, "\n")...)
	}
	return strings.Join(out, "\n")
}
