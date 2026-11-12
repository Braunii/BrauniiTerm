# BrauniiTerm

A full-screen, cyberpunk-flavoured terminal wrapper for `/bin/bash`, built with
[Bubble Tea](https://github.com/charmbracelet/bubbletea),
[Lip Gloss](https://github.com/charmbracelet/lipgloss),
[Bubbles](https://github.com/charmbracelet/bubbles),
[Chroma](https://github.com/alecthomas/chroma), and
[creack/pty](https://github.com/creack/pty).

![Go](https://img.shields.io/badge/Go-1.25%2B-00ADD8)
![Platform](https://img.shields.io/badge/platform-Linux%20%7C%20macOS-FF2A6D)

```
 ◆ BRAUNIITERM  [ TAB 1 ] [ TAB 2 ] [ + ]          [ Theme: Cyberpunk | Font: Mono ]
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
◆ BRAUNIITERM  session 1  //  /home/you/projects/demo
  A Bubble Tea shell multiplexer. Type a command, use PgUp/PgDn or the mouse wheel to scroll.

[you@Local/…/projects/demo] → ls -la
total 24
drwxr-xr-x  4 you  user   128 Nov 12 18:26 .
-rw-r--r--  1 you  user  1392 Nov 12 18:25 go.mod

[you@Local/…/projects/demo] →                                      ● READY  4ms
❯ type a command…  (Tab completes)
Tab complete · Alt+←/→ tabs · Ctrl+T new · Ctrl+W close · PgUp/PgDn scroll · exit quit
```

The prompt, divider, and active-tab badges are rendered with per-character
Lip Gloss gradients. Every command runs inside a real PTY. Normal command output
is streamed into a `bubbles/viewport`; programs that emit their own ANSI colors
(such as `fastfetch`) keep their original 24-bit SGR sequences, while plain
output is highlighted with Chroma. Interactive full-screen programs such as
`nano`, `vim`, `htop`, and `less` temporarily take over the terminal through
`tea.ExecProcess` and return to the TUI when they exit.

## Features

- Full-screen alternate-screen TUI with a custom tab bar and fake settings menu.
- Independent tabs, each with its own working directory, transcript, history,
  input draft, scroll position, and running process.
- Every command runs under a PTY (`github.com/creack/pty`), so programs that
  require a terminal see one.
- Line-based prompts such as `sudo` passwords, package-manager `[y/N]`
  confirmations, and `read -p` stay inside the TUI. Keystrokes are forwarded to
  the live PTY and partial prompt lines are rendered immediately in the viewport.
- Full-screen programs such as `nano`, `vim`, and `htop` suspend the TUI via
  `tea.ExecProcess`, receive the real terminal, and restore the TUI afterward.
- Real streamed PTY output; processes can be long-running and scroll while they
  run.
- Loads aliases from `~/.bashrc` once at startup and injects them before each
  command, so aliases such as `deepseek` work without re-running nvm or other
  heavy `.bashrc` setup for every command.
- Shell-style Tab completion for commands from `PATH`, files, directories,
  `~` paths, quoted paths, and escaped spaces.
- Longest-common-prefix insertion and a match menu that cycles with repeated Tab.
- Mouse-wheel and `PgUp`/`PgDn` scrolling.
- ANSI-aware output rendering: existing SGR/TrueColor sequences (including
  fastfetch logos) are preserved, unsafe cursor/screen controls are stripped,
  and plain output falls back to Chroma highlighting.
- Child PTYs are initialized with `TERM=xterm-256color` and
  `COLORTERM=truecolor`.
- Persistent working directory across commands via a per-command `pwd` snapshot,
  so `cd` behaves the way you expect.
- Built-ins: `exit` and `clear`.
- Cross-command history with `↑`/`↓`.

## Requirements

- Go **1.25 or newer**.
- Linux or macOS. The app uses Unix process groups for reliable `Ctrl+C`.
- `/bin/bash`.
- A truecolor terminal is recommended for the gradients and for colored command
  output. Child PTYs advertise `TERM=xterm-256color` and `COLORTERM=truecolor`.
- If `NO_COLOR` is set, styling is intentionally disabled; unset it to see the
  full theme. Chroma highlighting is disabled at the same time.

This project was verified with Go 1.25.0 on Linux.

## Run it

From this checkout:

```bash
cd /home/braunii/Dokumenty/deepseek-harness/default-workspace/BrauniiTerm
go mod download
go run .
```

Build a standalone binary instead:

```bash
cd /home/braunii/Dokumenty/deepseek-harness/default-workspace/BrauniiTerm
go build -trimpath -o brauniiterm .
./brauniiterm
```

If `NO_COLOR` is exported in your shell and you want the full theme:

```bash
env -u NO_COLOR ./brauniiterm
```

## Exact setup commands (from a fresh directory)

The repository already contains `go.mod` and `go.sum`. If you are rebuilding the
dependency setup from scratch, create the source files first, then run:

```bash
mkdir -p BrauniiTerm
cd BrauniiTerm
go mod init brauniiterm

go get github.com/charmbracelet/bubbletea@v1.3.10
go get github.com/charmbracelet/bubbles@v1.0.0
go get github.com/charmbracelet/lipgloss@v1.1.0
go get github.com/alecthomas/chroma/v2@v2.27.0
go get github.com/charmbracelet/x/ansi@v0.11.6
go get github.com/charmbracelet/x/term@v0.2.2
go get github.com/creack/pty@v1.1.24

go mod tidy
go run .
```

For the checkout that already exists:

```bash
cd /home/braunii/Dokumenty/deepseek-harness/default-workspace/BrauniiTerm
go mod download
go run .
```

There was no system-wide `go` on this machine, so the build was verified with a
local Go 1.25 toolchain. Install Go 1.25+ from <https://go.dev/dl/> if
`go version` does not already report a suitable version.

## Keybindings

| Key | Action |
| --- | --- |
| `Enter` | Run the command in the active tab |
| `Tab` | Complete the current command/path; on an empty prompt, switch to the next tab |
| `Shift+Tab` | Previous tab; cycles backwards while the completion menu is open |
| `Alt+←` / `Alt+→` | Previous / next tab, even while typing |
| `Ctrl+T` | Open a new tab |
| `Ctrl+W` | Close the current tab (quits when it was the last one) |
| `Ctrl+C` | Interrupt the running process (press twice for `SIGKILL`) |
| `PgUp` / `PgDn` | Scroll the viewport |
| Mouse wheel | Scroll the viewport |
| `↑` / `↓` | Command history |
| `Ctrl+L` | Clear the current tab's viewport |
| `Ctrl+Q` | Quit |
| `exit` | Built-in: quit |
| `clear` | Built-in: wipe the viewport |

## How it works

- `model.go` owns the tab bar, layout, input, keyboard routing, and tab lifecycle.
- `session.go` owns one tab's transcript, scroll viewport, history, streaming
  command process, and `pwd` snapshot.
- `aliases.go` reads `~/.bashrc` once in an interactive Bash subprocess, extracts
  the resulting alias definitions, and stores them for every command shell. This
  handles the usual `case $- in *i*)` guard without paying interactive startup
  cost on every command.
- `completion.go` implements command and path completion, token parsing, quoting,
  escaping, longest-common-prefix insertion, and the match menu.
- `highlight.go` parses ANSI output with `x/ansi.DecodeSequence`. It preserves
  SGR/TrueColor sequences and printable Unicode, drops unsafe terminal controls,
  and only applies Chroma highlighting to lines without their own ANSI styling.
- `theme.go` contains the palette, Lip Gloss styles, gradient renderer, toolbar,
  prompt, and footer.
- `pty.go` decides whether a command is interactive, starts captured commands
  with `pty.StartWithSize`, and implements the `tea.ExecProcess` terminal handoff
  for interactive programs.

  Each command is still a one-shot shell invocation:

  ```go
  exec.Command("/bin/bash", "-c", wrappedCommand(input))
  ```

  For captured commands, the PTY master is read in the background and its output
  is sent to the viewport. While such a command is running, keyboard input is
  translated back into terminal bytes and written to the PTY master. Partial
  output lines (prompts without a trailing newline) are rendered live at the end
  of the viewport, so `sudo` password prompts and `dnf`'s `[y/N]` appear directly
  in BrauniiTerm.

  For full-screen interactive programs, a helper copy of the BrauniiTerm binary
  runs after Bubble Tea releases the terminal via `tea.ExecProcess`. It starts
  the command with `pty.StartWithSize`, puts the real terminal in raw mode,
  copies `os.Stdin` to the PTY master and the PTY master to `os.Stdout`, proxies
  `SIGWINCH` resizes, and writes a JSON result. The UI is restored and the prompt
  returns as soon as that helper exits.

  `wrappedCommand` appends a status-preserving `pwd -P` snapshot and exits with
  the original status. That snapshot is what makes `cd` survive between
  individual `bash -c` invocations.

## Tests

```bash
go test ./...
go vet ./...
```

## Limitations

- Full-terminal handoff is automatic for a built-in list of common full-screen
  programs (editors, pagers, monitors, file managers, multiplexers, SSH, and
  common REPLs). Unknown full-screen programs still run under a PTY but may not
  render correctly; use a normal terminal for those.
- Interactive program output is drawn directly on the terminal while the TUI is
  suspended, rather than being saved in the viewport transcript. The command
  line and exit status are still recorded when the program exits.
- Because each command is a fresh `bash -c`, exported environment variables,
  aliases, and shell functions do not persist between commands. Working
  directory, history, transcript, and scroll state do persist per tab.
- Completion covers `PATH` commands, Bash built-ins, and filesystem paths. It does
  not load programmable Bash completion definitions, so command-specific flags
  and subcommands (for example `git checkout`) are not offered.
- Aliases are snapshotted when BrauniiTerm starts. Restart the app after editing
  `~/.bashrc`. Only aliases are copied; shell functions defined there are not.
- Shell processes are killed as a process group on `Ctrl+C`, tab close, and app
  exit.
- The fake `[ Theme: Cyberpunk | Font: Mono ]` text is display-only, as requested.
