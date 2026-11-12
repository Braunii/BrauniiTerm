package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestTrueColorSGRIsPreserved(t *testing.T) {
	input := "\x1b[38;2;0;100;255m██████\x1b[0m"
	got := highlightOutput(input, false)
	if !strings.Contains(got, "38;2;0;100;255") {
		t.Fatalf("truecolor sequence was lost: %q", got)
	}
	if plain := ansi.Strip(got); plain != "██████" {
		t.Fatalf("logo characters changed: %q", plain)
	}
}

func TestANSISanitizesCursorControlButKeepsSGR(t *testing.T) {
	input := "\x1b[2J\x1b[H\x1b[31mRED\x1b[0m"
	got := highlightOutput(input, false)
	if strings.Contains(got, "\x1b[2J") || strings.Contains(got, "\x1b[H") {
		t.Fatalf("cursor/screen controls leaked into viewport content: %q", got)
	}
	if !strings.Contains(got, "\x1b[31m") {
		t.Fatalf("color sequence was stripped: %q", got)
	}
	if plain := ansi.Strip(got); plain != "RED" {
		t.Fatalf("text changed: %q", plain)
	}
}

func TestOSCSequencesAreDroppedButTextSurvives(t *testing.T) {
	input := "\x1b]8;;https://example.com\x07Link\x1b]8;;\x07"
	got := highlightOutput(input, false)
	if strings.Contains(got, "]8;;") {
		t.Fatalf("OSC sequence leaked: %q", got)
	}
	if plain := ansi.Strip(got); plain != "Link" {
		t.Fatalf("link text changed: %q", plain)
	}
}

func TestPTYEnvironmentAdvertisesTrueColor(t *testing.T) {
	t.Setenv("TERM", "dumb")
	t.Setenv("COLORTERM", "")
	stateDir := t.TempDir()
	cmd, err := newPTYShellCommand("true", t.TempDir(), filepath.Join(stateDir, "pwd"))
	if err != nil {
		t.Fatal(err)
	}
	env := make(map[string]string)
	for _, entry := range cmd.Env {
		key, value, ok := strings.Cut(entry, "=")
		if ok {
			env[key] = value
		}
	}
	if env["TERM"] != "xterm-256color" {
		t.Fatalf("TERM = %q", env["TERM"])
	}
	if env["COLORTERM"] != "truecolor" {
		t.Fatalf("COLORTERM = %q", env["COLORTERM"])
	}
}
