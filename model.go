package main

import (
	"os"
	"strings"
	"syscall"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

const chromeHeight = 5 // toolbar + rule + prompt + input + help

type model struct {
	tabs   []*session
	active int

	width  int
	height int

	input   textinput.Model
	initCmd tea.Cmd
	program *tea.Program

	completion     completionState
	commands       []string
	commandsLoaded bool

	nextTabID int
}

func newModel() *model {
	width, height := 100, 30
	cwd, err := os.Getwd()
	if err != nil || cwd == "" {
		cwd = "."
	}

	ti := textinput.New()
	ti.Prompt = ""
	ti.Placeholder = "type a command…  (Tab completes)"
	ti.CharLimit = 8192
	ti.TextStyle = lipgloss.NewStyle().Foreground(lipgloss.Color(colorText))
	ti.PlaceholderStyle = lipgloss.NewStyle().Foreground(lipgloss.Color(colorMuted))
	ti.Cursor.Style = lipgloss.NewStyle().
		Foreground(lipgloss.Color(colorBackground)).
		Background(lipgloss.Color(colorCyan))
	ti.Cursor.TextStyle = lipgloss.NewStyle().Foreground(lipgloss.Color(colorText))
	focusCmd := ti.Focus()

	m := &model{
		width:     width,
		height:    height,
		input:     ti,
		initCmd:   focusCmd,
		nextTabID: 1,
	}
	m.addTab(cwd, true)
	return m
}

func (m *model) Init() tea.Cmd {
	return m.initCmd
}

func (m *model) activeSession() *session {
	if len(m.tabs) == 0 || m.active < 0 || m.active >= len(m.tabs) {
		return nil
	}
	return m.tabs[m.active]
}

func (m *model) sessionByID(id int) *session {
	for _, s := range m.tabs {
		if s.id == id {
			return s
		}
	}
	return nil
}

func (m *model) bodyHeight() int {
	return max(1, m.height-chromeHeight)
}

func (m *model) addTab(cwd string, initial bool) {
	m.clearCompletion()
	width := max(1, m.width)
	height := m.bodyHeight()
	id := m.nextTabID
	m.nextTabID++

	s := newSession(id, cwd, width, height)
	m.tabs = append(m.tabs, s)
	m.active = len(m.tabs) - 1
	if !initial {
		m.input.Reset()
		m.input.CursorEnd()
	}
}

func (m *model) switchTab(delta int) {
	m.clearCompletion()
	if len(m.tabs) < 2 {
		return
	}
	if current := m.activeSession(); current != nil {
		current.pendingInput = m.input.Value()
	}
	m.active = (m.active + delta + len(m.tabs)) % len(m.tabs)
	if target := m.activeSession(); target != nil {
		m.input.SetValue(target.pendingInput)
		m.input.CursorEnd()
		target.historyCursor = len(target.history)
	}
}

func (m *model) closeActiveTab() tea.Cmd {
	m.clearCompletion()
	if len(m.tabs) == 0 {
		return tea.Quit
	}
	s := m.activeSession()
	if s != nil && s.running {
		killGroup(s.pid, syscall.SIGKILL)
		if s.pty != nil {
			_ = s.pty.Close()
			s.pty = nil
		}
		s.running = false
	}
	m.tabs = append(m.tabs[:m.active], m.tabs[m.active+1:]...)
	if len(m.tabs) == 0 {
		m.shutdown()
		return tea.Quit
	}
	if m.active >= len(m.tabs) {
		m.active = len(m.tabs) - 1
	}
	if target := m.activeSession(); target != nil {
		m.input.SetValue(target.pendingInput)
		m.input.CursorEnd()
		target.historyCursor = len(target.history)
	}
	return nil
}

func (m *model) shutdown() {
	for _, s := range m.tabs {
		if s.running {
			killGroup(s.pid, syscall.SIGKILL)
			if s.pty != nil {
				_ = s.pty.Close()
				s.pty = nil
			}
			s.running = false
		}
	}
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = max(1, msg.Width)
		m.height = max(1, msg.Height)
		m.input.Width = max(1, m.width-3)
		for _, s := range m.tabs {
			s.resize(max(1, m.width), m.bodyHeight())
			s.resizePTY(max(1, m.width), m.bodyHeight())
		}
		return m, nil

	case tea.KeyMsg:
		return m.handleKey(msg)

	case tea.MouseMsg:
		s := m.activeSession()
		if s == nil {
			return m, nil
		}
		vp, cmd := s.viewport.Update(msg)
		s.viewport = vp
		return m, cmd

	case outputMsg:
		s := m.sessionByID(msg.tabID)
		if s == nil || msg.runID != s.runID {
			return m, nil
		}
		s.handleOutput(msg.text, msg.stderr)
		return m, nil

	case commandDoneMsg:
		s := m.sessionByID(msg.tabID)
		if s == nil || msg.runID != s.runID {
			return m, nil
		}
		s.flushPartialOutput()
		s.running = false
		s.pid = 0
		s.pty = nil
		s.interrupting = false
		s.statusKnown = true
		s.lastExit = msg.exitCode
		s.lastDuration = msg.duration
		if msg.cwd != "" {
			s.cwd = msg.cwd
		}
		s.addExit(msg.exitCode, msg.duration, msg.errText)
		return m, nil

	case ptyFinishedMsg:
		s := m.sessionByID(msg.tabID)
		if s == nil || msg.runID != s.runID {
			return m, nil
		}
		s.running = false
		s.pid = 0
		s.pty = nil
		s.interrupting = false
		s.statusKnown = true
		s.lastExit = msg.exitCode
		s.lastDuration = msg.duration
		if msg.cwd != "" {
			s.cwd = msg.cwd
		}
		s.addExit(msg.exitCode, msg.duration, msg.errText)
		return m, nil

	default:
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(msg)
		return m, cmd
	}
}

func (m *model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := msg.String()

	// While a captured PTY command is running, keyboard input belongs to that
	// command. This is what lets in-viewport sudo/package-manager/read prompts
	// accept y/n, passwords, and line input without suspending the TUI.
	if s := m.activeSession(); s != nil && s.running && s.pty != nil {
		if cmd := m.handleRunningKey(s, msg); cmd != nil {
			return m, cmd
		}
		return m, nil
	}

	// Any editing/navigation key invalidates an open completion menu. Tab and
	// Shift+Tab are exempt because they drive the menu itself.
	if key != "tab" && !(key == "shift+tab" && m.completion.active) {
		m.clearCompletion()
	}

	switch key {
	case "ctrl+q":
		m.shutdown()
		return m, tea.Quit
	case "ctrl+t":
		m.saveCurrentInput()
		cwd := "."
		if s := m.activeSession(); s != nil {
			cwd = s.cwd
		}
		m.addTab(cwd, false)
		return m, nil
	case "tab":
		m.handleTab()
		return m, nil
	case "shift+tab":
		if m.completion.active {
			m.cycleCompletion(-1)
		} else {
			m.switchTab(-1)
		}
		return m, nil
	case "alt+left":
		m.switchTab(-1)
		return m, nil
	case "alt+right":
		m.switchTab(1)
		return m, nil
	case "ctrl+w":
		return m, m.closeActiveTab()
	case "ctrl+c":
		s := m.activeSession()
		if s != nil && s.running {
			if s.interrupting {
				killGroup(s.pid, syscall.SIGKILL)
				s.addNotice("SIGKILL sent")
			} else {
				killGroup(s.pid, syscall.SIGINT)
				s.interrupting = true
				s.addNotice("SIGINT sent · press Ctrl+C again to force-kill")
			}
			return m, nil
		}
		m.input.Reset()
		if s != nil {
			s.pendingInput = ""
		}
		return m, nil
	case "ctrl+l":
		if s := m.activeSession(); s != nil {
			s.clear()
		}
		return m, nil
	case "esc":
		return m, nil
	case "enter":
		return m, m.submit()
	case "pgup":
		if s := m.activeSession(); s != nil {
			s.scrollPageUp()
		}
		return m, nil
	case "pgdown":
		if s := m.activeSession(); s != nil {
			s.scrollPageDown()
		}
		return m, nil
	case "up":
		if s := m.activeSession(); s != nil {
			if value, ok := s.historyUp(m.input.Value()); ok {
				m.input.SetValue(value)
				m.input.CursorEnd()
			}
		}
		return m, nil
	case "down":
		if s := m.activeSession(); s != nil {
			if value, ok := s.historyDown(m.input.Value()); ok {
				m.input.SetValue(value)
				m.input.CursorEnd()
			}
		}
		return m, nil
	}

	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

func (m *model) saveCurrentInput() {
	if s := m.activeSession(); s != nil {
		s.pendingInput = m.input.Value()
	}
}

func (m *model) submit() tea.Cmd {
	s := m.activeSession()
	if s == nil {
		return nil
	}
	if s.running {
		return nil
	}

	m.clearCompletion()
	raw := strings.TrimSpace(m.input.Value())
	if raw == "" {
		return nil
	}

	fields := strings.Fields(raw)
	switch fields[0] {
	case "exit":
		m.shutdown()
		return tea.Quit
	case "clear":
		if len(fields) == 1 {
			s.clear()
			m.input.Reset()
			s.pendingInput = ""
			return nil
		}
	}

	s.pushHistory(raw)
	s.pendingInput = ""
	m.input.Reset()

	prompt := promptPlain(s.cwd, m.width)
	s.addCommand(prompt, raw)
	s.running = true
	s.interrupting = false
	s.pty = nil
	s.commandName = fields[0]
	s.statusKnown = false
	s.runID++

	pwdFile, err := os.CreateTemp("", "brauniiterm-pwd-*")
	if err != nil {
		s.running = false
		s.statusKnown = true
		s.lastExit = -1
		s.addNotice("cannot create session state file: " + err.Error())
		return nil
	}
	pwdPath := pwdFile.Name()
	_ = pwdFile.Close()

	if isInteractiveCommand(raw) {
		return m.startInteractivePTY(s, raw, pwdPath)
	}
	return m.startCapturedPTY(s, raw, pwdPath)
}

func (m *model) View() string {
	s := m.activeSession()
	if s == nil {
		return ""
	}
	return strings.Join([]string{
		m.toolbarView(),
		gradientRule(m.width),
		s.viewport.View(),
		m.promptLine(s),
		m.inputLine(),
		m.helpLine(),
	}, "\n")
}
