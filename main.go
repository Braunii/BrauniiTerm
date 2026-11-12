package main

import (
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"
)

func main() {
	// Hidden mode used by tea.ExecProcess to run an interactive command inside
	// a real PTY after the TUI has released the terminal.
	if len(os.Args) == 3 && os.Args[1] == ptyHelperFlag {
		os.Exit(runPTYHelper(os.Args[2]))
	}

	loadUserAliases()

	m := newModel()
	p := tea.NewProgram(
		m,
		tea.WithAltScreen(),
		tea.WithMouseCellMotion(),
	)
	m.program = p

	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "brauniiterm: %v\n", err)
		os.Exit(1)
	}
	m.shutdown()
}
