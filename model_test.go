package main

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

func TestParseHex(t *testing.T) {
	got := mustParseHex("#FF2A6D")
	if got.r != 255 || got.g != 42 || got.b != 109 {
		t.Fatalf("unexpected rgb: %+v", got)
	}
	if got.hex() != "#FF2A6D" {
		t.Fatalf("unexpected round trip: %s", got.hex())
	}
}

func TestPromptPathHasNoDoubleSlash(t *testing.T) {
	t.Setenv("USER", "braunii")
	got := promptPlain("/tmp", 100)
	if !strings.Contains(got, "@Local/tmp]") {
		t.Fatalf("expected single slash before absolute path, got %q", got)
	}
	if strings.Contains(got, "@Local//") {
		t.Fatalf("prompt contains a double slash: %q", got)
	}
}

func TestCompactPathUsesEllipsis(t *testing.T) {
	t.Setenv("HOME", "/home/tester")
	got := compactPath("/home/tester/projects/braunii/term", 100)
	if !strings.HasPrefix(got, "…/") {
		t.Fatalf("expected compact path, got %q", got)
	}
	if !strings.HasSuffix(got, "braunii/term") {
		t.Fatalf("expected last components, got %q", got)
	}
}

func TestCleanOutputLine(t *testing.T) {
	if got := cleanOutputLine("progress 10%\rprogress 90%\r_done"); got != "_done" {
		t.Fatalf("cleanOutputLine = %q, want final progress state", got)
	}
	if got := cleanOutputLine("a\x00b\x07c\td"); got != "abc    d" {
		t.Fatalf("cleanOutputLine did not remove controls: %q", got)
	}
}

func TestWrapBlockFitsWidth(t *testing.T) {
	plain := strings.Repeat("cyberpunk ", 30)
	wrapped := wrapBlock(plain, 24)
	for _, line := range strings.Split(wrapped, "\n") {
		if w := ansi.StringWidth(line); w > 24 {
			t.Fatalf("line is %d cells wide, want <= 24: %q", w, line)
		}
	}
}

func TestHighlightOutput(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	t.Setenv("TERM", "xterm-256color")
	oldProfile := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(oldProfile) })

	got := highlightOutput("fatal: something broke", false)
	if !strings.Contains(got, "\x1b[") {
		t.Fatalf("expected ANSI styling, got %q", got)
	}
	if plain := ansi.Strip(got); plain != "fatal: something broke" {
		t.Fatalf("highlighting changed the content: %q", plain)
	}
	if !strings.Contains(got, "255;77;109") {
		t.Fatalf("expected the error red, got %q", got)
	}

	shell := highlightShell(`echo "hello"`)
	if !strings.Contains(shell, "\x1b[") {
		t.Fatalf("expected Chroma ANSI styling, got %q", shell)
	}
	if plain := ansi.Strip(shell); plain != `echo "hello"` {
		t.Fatalf("Chroma changed the content: %q", plain)
	}
}

func TestHighlightRespectsNoColor(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	t.Setenv("TERM", "dumb")
	oldProfile := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.Ascii)
	t.Cleanup(func() { lipgloss.SetColorProfile(oldProfile) })

	got := highlightOutput("error: nope", false)
	if strings.Contains(got, "\x1b[") {
		t.Fatalf("expected plain output with NO_COLOR, got %q", got)
	}
}

func TestViewModelContainsChrome(t *testing.T) {
	t.Setenv("USER", "braunii")
	t.Setenv("NO_COLOR", "1")
	m := newModel()
	m.width, m.height = 100, 30
	for _, s := range m.tabs {
		s.resize(100, m.bodyHeight())
	}

	view := ansi.Strip(m.View())
	for _, want := range []string{
		"[ TAB 1 ]",
		"[ + ]",
		"[ Theme: Cyberpunk | Font: Mono ]",
		"@Local/",
		"→",
		"❯",
		"exit quit",
	} {
		if !strings.Contains(view, want) {
			t.Fatalf("view missing %q:\n%s", want, view)
		}
	}
}

func TestNewTabAndSwitch(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	m := newModel()
	first := m.activeSession()
	first.pendingInput = "draft in tab one"

	m.addTab(first.cwd, false)
	if len(m.tabs) != 2 {
		t.Fatalf("expected 2 tabs, got %d", len(m.tabs))
	}
	if m.activeSession().id == first.id {
		t.Fatal("new tab did not become active")
	}
	m.input.SetValue("tab two draft")

	m.switchTab(-1)
	if m.activeSession().id != first.id {
		t.Fatal("Tab did not switch back to the first session")
	}
	if got := m.input.Value(); got != "draft in tab one" {
		t.Fatalf("draft was not restored, got %q", got)
	}
}
