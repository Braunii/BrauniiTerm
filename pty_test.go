package main

import (
	"os"
	"path/filepath"
	"testing"
)

func makeFakeCommand(t *testing.T, dir, name string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestIsInteractiveCommand(t *testing.T) {
	bin := t.TempDir()
	for _, name := range []string{
		"nano", "htop", "vim", "less", "man", "ssh", "python", "python3", "node",
		"sqlite3", "psql", "sudo", "timeout", "dnf", "apt-get", "flatpak",
	} {
		makeFakeCommand(t, bin, name)
	}
	t.Setenv("PATH", bin)
	vimPath := filepath.Join(bin, "vim")

	tests := []struct {
		input string
		want  bool
	}{
		{"nano test.txt", true},
		{"htop", true},
		{vimPath + " notes.md", true},
		{"less README.md", true},
		{"man bash", true},
		{"ssh example.com", true},
		{"python", true},
		{"python3 -i", true},
		{"python3 -c 'print(1)'", false},
		{"node --version", false},
		{"sqlite3 app.db", true},
		{"psql -c 'select 1'", false},
		{"echo nano", false},
		{"ls -la", false},
		{"sudo nano /etc/hosts", true},
		{"timeout 10 htop", true},
		{"FOO=1 htop", true},
		{"read -p 'Name: ' name", false},
		{"dnf install htop", false},
		{"sudo ls -la", false},
		{"sudo nano notes.txt", true},
	}
	for _, tt := range tests {
		if got := isInteractiveCommand(tt.input); got != tt.want {
			t.Errorf("isInteractiveCommand(%q) = %v, want %v", tt.input, got, tt.want)
		}
	}
}
