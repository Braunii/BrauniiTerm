package main

import (
	"syscall"

	tea "github.com/charmbracelet/bubbletea"
)

// handleRunningKey routes keyboard input to a live captured PTY while leaving a
// few Bubble Tea-level controls available. This is what makes `sudo`, package
// manager confirmations, and `read -p` work inside the TUI instead of requiring
// a full terminal handoff.
func (m *model) handleRunningKey(s *session, msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "ctrl+q":
		m.shutdown()
		return tea.Quit
	case "ctrl+c":
		if s.interrupting {
			killGroup(s.pid, syscall.SIGKILL)
			s.addNotice("SIGKILL sent")
		} else {
			killGroup(s.pid, syscall.SIGINT)
			s.interrupting = true
			s.addNotice("SIGINT sent · press Ctrl+C again to force-kill")
		}
		return nil
	case "pgup":
		s.scrollPageUp()
		return nil
	case "pgdown":
		s.scrollPageDown()
		return nil
	}

	if data := keyMsgToPTY(msg); len(data) > 0 && s.pty != nil {
		_, _ = s.pty.Write(data)
	}
	return nil
}

func keyMsgToPTY(msg tea.KeyMsg) []byte {
	if msg.Type == tea.KeyRunes || msg.Type == tea.KeySpace {
		if len(msg.Runes) == 0 {
			if msg.Type == tea.KeySpace {
				return []byte{' '}
			}
			return nil
		}
		data := []byte(string(msg.Runes))
		if msg.Alt {
			return append([]byte{0x1b}, data...)
		}
		return data
	}

	switch msg.Type {
	case tea.KeyNull:
		return []byte{0x00}
	case tea.KeyEnter:
		return []byte{'\r'}
	case tea.KeyTab:
		return []byte{'\t'}
	case tea.KeyBackspace:
		return []byte{0x7f}
	case tea.KeyEsc:
		return []byte{0x1b}
	case tea.KeyShiftTab:
		return []byte("\x1b[Z")
	case tea.KeyUp:
		return []byte("\x1b[A")
	case tea.KeyDown:
		return []byte("\x1b[B")
	case tea.KeyRight:
		return []byte("\x1b[C")
	case tea.KeyLeft:
		return []byte("\x1b[D")
	case tea.KeyHome:
		return []byte("\x1b[H")
	case tea.KeyEnd:
		return []byte("\x1b[F")
	case tea.KeyDelete:
		return []byte("\x1b[3~")
	case tea.KeyInsert:
		return []byte("\x1b[2~")
	case tea.KeyF1:
		return []byte("\x1bOP")
	case tea.KeyF2:
		return []byte("\x1bOQ")
	case tea.KeyF3:
		return []byte("\x1bOR")
	case tea.KeyF4:
		return []byte("\x1bOS")
	case tea.KeyF5:
		return []byte("\x1b[15~")
	case tea.KeyF6:
		return []byte("\x1b[17~")
	case tea.KeyF7:
		return []byte("\x1b[18~")
	case tea.KeyF8:
		return []byte("\x1b[19~")
	case tea.KeyF9:
		return []byte("\x1b[20~")
	case tea.KeyF10:
		return []byte("\x1b[21~")
	case tea.KeyF11:
		return []byte("\x1b[23~")
	case tea.KeyF12:
		return []byte("\x1b[24~")
	}

	// Control characters are their own ASCII values in Bubble Tea.
	if msg.Type >= tea.KeyCtrlA && msg.Type <= tea.KeyCtrlZ {
		return []byte{byte(msg.Type)}
	}
	switch msg.Type {
	case tea.KeyCtrlBackslash:
		return []byte{0x1c}
	case tea.KeyCtrlCloseBracket:
		return []byte{0x1d}
	case tea.KeyCtrlCaret:
		return []byte{0x1e}
	case tea.KeyCtrlUnderscore:
		return []byte{0x1f}
	}
	return nil
}
