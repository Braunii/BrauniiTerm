package main

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func TestKeyMsgToPTY(t *testing.T) {
	tests := []struct {
		name string
		msg  tea.KeyMsg
		want string
	}{
		{"rune", tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}}, "y"},
		{"alt rune", tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'x'}, Alt: true}, "\x1bx"},
		{"enter", tea.KeyMsg{Type: tea.KeyEnter}, "\r"},
		{"tab", tea.KeyMsg{Type: tea.KeyTab}, "\t"},
		{"space", tea.KeyMsg{Type: tea.KeySpace}, " "},
		{"backspace", tea.KeyMsg{Type: tea.KeyBackspace}, "\x7f"},
		{"up", tea.KeyMsg{Type: tea.KeyUp}, "\x1b[A"},
		{"delete", tea.KeyMsg{Type: tea.KeyDelete}, "\x1b[3~"},
		{"f5", tea.KeyMsg{Type: tea.KeyF5}, "\x1b[15~"},
		{"ctrl-d", tea.KeyMsg{Type: tea.KeyCtrlD}, "\x04"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := string(keyMsgToPTY(tt.msg)); got != tt.want {
				t.Fatalf("keyMsgToPTY = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestPartialOutputLineIsVisible(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	m := newModel()
	s := m.activeSession()

	s.handleOutput("Password: ", false)
	content := ansi.Strip(s.viewportContent())
	if !strings.Contains(content, "Password:") {
		t.Fatalf("partial prompt was not rendered live: %q", content)
	}

	s.handleOutput("\n", false)
	content = ansi.Strip(s.viewportContent())
	if !strings.Contains(content, "Password:") || s.liveLine != "" {
		t.Fatalf("completed prompt should be committed once: content=%q live=%q", content, s.liveLine)
	}
}
