package main

import (
	"context"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
)

const aliasEnvName = "BRAUNIITERM_SHELL_ALIASES"

// loadUserAliases reads the user's aliases once at startup. Sourcing .bashrc
// for every command would also re-run expensive interactive setup (nvm, prompt
// hooks, completions), so BrauniiTerm extracts alias definitions and injects
// them before each command instead.
//
// Bash is started interactively for this one-time read only, which ensures
// aliases defined behind the usual `case $- in *i*)` guard are included.
func loadUserAliases() {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	script := `shopt -s expand_aliases
if [ -f "$HOME/.bashrc" ]; then
  source "$HOME/.bashrc" >/dev/null 2>&1
fi
alias -p
`
	cmd := exec.CommandContext(ctx, shellPath, "--noprofile", "--norc", "-i", "-c", script)
	cmd.Stderr = io.Discard
	out, _ := cmd.Output()
	_ = os.Setenv(aliasEnvName, extractAliasLines(out))
}

func extractAliasLines(out []byte) string {
	var aliases []string
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.HasPrefix(line, "alias ") {
			aliases = append(aliases, line)
		}
	}
	return strings.Join(aliases, "\n")
}
