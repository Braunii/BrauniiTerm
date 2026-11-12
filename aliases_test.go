package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBashrcAliasesAreLoadedAndExpanded(t *testing.T) {
	home := t.TempDir()
	bashrc := `case $- in *i*) ;; *) return;; esac
echo BASHRC_NOISE
alias brauniialias='echo ALIAS_OK'
alias brauniigreet='echo GREETING'
`
	if err := os.WriteFile(filepath.Join(home, ".bashrc"), []byte(bashrc), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv(aliasEnvName, "")

	loadUserAliases()
	loaded := os.Getenv(aliasEnvName)
	if !strings.Contains(loaded, "brauniialias") {
		t.Fatalf("alias was not extracted from guarded .bashrc: %q", loaded)
	}
	if strings.Contains(loaded, "BASHRC_NOISE") {
		t.Fatalf("startup noise leaked into alias definitions: %q", loaded)
	}

	output, _, exitCode, errText := runPTYForTest(t, "brauniialias", t.TempDir())
	if exitCode != 0 || errText != "" {
		t.Fatalf("exit = %d, err = %q", exitCode, errText)
	}
	if !strings.Contains(output, "ALIAS_OK") || strings.Contains(output, "BASHRC_NOISE") {
		t.Fatalf("alias did not expand cleanly: %q", output)
	}

	output, _, _, _ = runPTYForTest(t, "brauniigreet hello", t.TempDir())
	if !strings.Contains(output, "GREETING hello") {
		t.Fatalf("alias with arguments did not expand: %q", output)
	}
}

func TestWrappedCommandInjectsAliasesBeforeUserCommand(t *testing.T) {
	t.Setenv(aliasEnvName, "alias foo='echo foo'")
	wrapped := wrappedCommand("foo")
	aliasPos := strings.Index(wrapped, "alias foo='echo foo'")
	userPos := strings.Index(wrapped, "\nfoo\n")
	if aliasPos < 0 || userPos < 0 || aliasPos > userPos {
		t.Fatalf("alias definition must precede the user command:\n%s", wrapped)
	}
	for _, want := range []string{"shopt -s expand_aliases", `\command pwd -P`, `\builtin exit`} {
		if !strings.Contains(wrapped, want) {
			t.Fatalf("wrapped command missing %q:\n%s", want, wrapped)
		}
	}
}
