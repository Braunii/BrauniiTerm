package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func newCompletionTestModel(t *testing.T, dir string) *model {
	t.Helper()
	t.Setenv("NO_COLOR", "1")
	m := newModel()
	m.width, m.height = 100, 30
	m.activeSession().cwd = dir
	m.input.SetValue("")
	m.input.CursorEnd()
	return m
}

func pressTab(m *model) {
	m.handleKey(tea.KeyMsg{Type: tea.KeyTab})
}

func TestTabCompletesAndCyclesPathCandidates(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "alpina"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "alpha.txt"), []byte("alpha"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "beta.txt"), []byte("beta"), 0o644); err != nil {
		t.Fatal(err)
	}

	m := newCompletionTestModel(t, dir)
	m.input.SetValue("cd al")
	m.input.CursorEnd()

	pressTab(m)
	if got := m.input.Value(); got != "cd alp" {
		t.Fatalf("common-prefix completion = %q, want %q", got, "cd alp")
	}
	if !m.completion.active {
		t.Fatal("completion menu should be open for multiple matches")
	}
	if line := ansi.Strip(m.completionLine()); !strings.Contains(line, "2 matches") {
		t.Fatalf("completion line missing match count: %q", line)
	}

	pressTab(m)
	if got := m.input.Value(); got != "cd alpina/" {
		t.Fatalf("first cycled candidate = %q, want %q", got, "cd alpina/")
	}
	pressTab(m)
	if got := m.input.Value(); got != "cd alpha.txt" {
		t.Fatalf("second cycled candidate = %q, want %q", got, "cd alpha.txt")
	}

	// Typing after a completion dismisses the menu but keeps the inserted text.
	m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'x'}})
	if m.completion.active {
		t.Fatal("completion menu should close after typing")
	}
	if got := m.input.Value(); got != "cd alpha.txtx" {
		t.Fatalf("input after typing = %q", got)
	}

	// A unique match gets a trailing space.
	m.input.SetValue("cd bet")
	m.input.CursorEnd()
	m.clearCompletion()
	pressTab(m)
	if got := m.input.Value(); got != "cd beta.txt " {
		t.Fatalf("unique file completion = %q, want %q", got, "cd beta.txt ")
	}
	if m.completion.active {
		t.Fatal("single-match completion should not leave a menu open")
	}
}

func TestTabCompletesCommandsFromPath(t *testing.T) {
	binDir := t.TempDir()
	command := filepath.Join(binDir, "braunii-command")
	if err := os.WriteFile(command, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir)

	m := newCompletionTestModel(t, t.TempDir())
	m.commands = nil
	m.commandsLoaded = false
	m.input.SetValue("braunii-c")
	m.input.CursorEnd()

	pressTab(m)
	if got := m.input.Value(); got != "braunii-command " {
		t.Fatalf("command completion = %q, want %q", got, "braunii-command ")
	}
}

func TestTabCompletesQuotedPathWithSpaces(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "my file.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	m := newCompletionTestModel(t, dir)
	m.input.SetValue(`cat "my f`)
	m.input.CursorEnd()

	pressTab(m)
	if got := m.input.Value(); got != `cat "my file.txt" ` {
		t.Fatalf("quoted completion = %q", got)
	}
}

func TestTabCompletesEscapedPathWithSpaces(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "my folder"), 0o755); err != nil {
		t.Fatal(err)
	}

	m := newCompletionTestModel(t, dir)
	m.input.SetValue(`cd my\ f`)
	m.input.CursorEnd()

	pressTab(m)
	if got := m.input.Value(); got != `cd my\ folder/` {
		t.Fatalf("escaped completion = %q", got)
	}
}

func TestTabOnEmptyPromptSwitchesTabsAndAltArrowsAlwaysSwitch(t *testing.T) {
	m := newCompletionTestModel(t, t.TempDir())
	first := m.activeSession()
	m.addTab(first.cwd, false)
	second := m.activeSession()

	m.input.SetValue("")
	m.input.CursorEnd()
	pressTab(m)
	if m.activeSession().id != first.id {
		t.Fatal("Tab on an empty prompt did not switch tabs")
	}

	m.input.SetValue("echo typed")
	m.input.CursorEnd()
	m.handleKey(tea.KeyMsg{Type: tea.KeyRight, Alt: true})
	if m.activeSession().id != second.id {
		t.Fatal("Alt+Right did not switch tabs while text was present")
	}
	if got := m.input.Value(); got != "" {
		t.Fatalf("second tab should have its own empty input, got %q", got)
	}
}

func TestTabWithTextDoesNotSwitchTabs(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "alpha.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := newCompletionTestModel(t, dir)
	first := m.activeSession()
	m.addTab(first.cwd, false)
	active := m.activeSession()
	m.input.SetValue("cd al")
	m.input.CursorEnd()
	pressTab(m)
	if m.activeSession().id != active.id {
		t.Fatal("Tab with text should complete, not switch tabs")
	}
	if got := m.input.Value(); got != "cd alpha.txt " {
		t.Fatalf("expected completion, got %q", got)
	}
}
