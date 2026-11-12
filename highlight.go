package main

import (
	"os"
	"regexp"
	"strings"

	"github.com/alecthomas/chroma/v2/formatters"
	"github.com/alecthomas/chroma/v2/lexers"
	chromastyles "github.com/alecthomas/chroma/v2/styles"
	"github.com/charmbracelet/x/ansi"
)

var (
	errPattern  = regexp.MustCompile(`(?i)(^|[^a-z])(error|fatal|panic|failed|failure|denied|not found|no such file|command not found|permission denied|traceback|exception|cannot|can't)([^a-z]|$)`)
	warnPattern = regexp.MustCompile(`(?i)(^|[^a-z])(warning|warn|deprecated|caution)([^a-z]|$)`)
)

var (
	shellLexer     = lexers.Get("bash")
	shellFormatter = formatters.Get("terminal16m")
	shellStyle     = chromastyles.Get("dracula")
)

// highlightShell ANSI-highlights shell source (commands, snippets, etc.) with
// Chroma. Output that happens to look like shell syntax gets the same
// treatment, which is what makes things like shell keywords, strings and
// comments in command output pop.
func highlightShell(src string) string {
	src = ansi.Strip(src)
	if colorDisabled() || shellLexer == nil || shellFormatter == nil || shellStyle == nil {
		return src
	}
	iterator, err := shellLexer.Tokenise(nil, src)
	if err != nil {
		return src
	}
	var b strings.Builder
	if err := shellFormatter.Format(&b, shellStyle, iterator); err != nil {
		return src
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// highlightOutput applies semantic colours first (errors, warnings, stderr,
// diff lines), then falls back to Chroma for ordinary stdout. This is
// deliberately line-oriented: compiler/test output is not a valid shell
// program, but Chroma's bash lexer still gives useful colour to command-like
// snippets and keywords without requiring the user to run a linter first.
func highlightOutput(line string, stderr bool) string {
	// Programs such as fastfetch emit their own TrueColor SGR sequences. Those
	// must survive intact: stripping and re-highlighting them destroys logos and
	// per-character colours. Sanitize everything except SGR so cursor/screen
	// control sequences cannot corrupt the TUI, then pass the result straight to
	// the viewport.
	if strings.ContainsRune(line, '\x1b') {
		if colored, ok := preserveANSIColors(line); ok {
			return colored
		}
	}

	plain := cleanOutputLine(ansi.Strip(line))
	if plain == "" {
		return ""
	}

	switch {
	case errPattern.MatchString(plain):
		return outputErrorST.Render(plain)
	case warnPattern.MatchString(plain):
		return outputWarnST.Render(plain)
	case isDiffAdd(plain):
		return outputDiffAddST.Render(plain)
	case isDiffDel(plain):
		return outputDiffDelST.Render(plain)
	case strings.HasPrefix(plain, "@@"):
		return outputHunkST.Render(plain)
	case stderr:
		return outputStderrST.Render(plain)
	default:
		return highlightShell(plain)
	}
}

// preserveANSIColors walks the output with x/ansi's DEC parser, keeping
// printable grapheme clusters and SGR (Select Graphic Rendition) color/style
// sequences. All other escape sequences are discarded. A trailing reset is
// added when styling was present so output cannot leak colors into the rest of
// the TUI.
func preserveANSIColors(line string) (string, bool) {
	var b strings.Builder
	var state byte
	parser := ansi.NewParser()
	remaining := line
	sawEscape := false
	sawSGR := false

	for len(remaining) > 0 {
		seq, _, n, newState := ansi.DecodeSequence(remaining, state, parser)
		state = newState
		if n <= 0 {
			break
		}
		remaining = remaining[n:]
		if len(seq) == 0 {
			continue
		}

		switch {
		case seq[0] == 0x1b:
			sawEscape = true
			cmd := ansi.Cmd(parser.Command())
			if cmd.Final() == 'm' && cmd.Prefix() == 0 && cmd.Intermediate() == 0 {
				b.WriteString(seq)
				sawSGR = true
			}
		case seq[0] == '\t':
			b.WriteString("    ")
		case seq[0] < 0x20 || seq[0] == 0x7f:
			// Drop other C0 control characters; newlines are handled before
			// this function is called.
		default:
			b.WriteString(seq)
		}
	}

	if !sawEscape {
		return "", false
	}
	if sawSGR {
		b.WriteString("\x1b[0m")
	}
	return b.String(), true
}

// cleanOutputLine keeps terminal output from moving the TUI cursor around.
// CR-overwritten progress text is reduced to its final visible state, tabs are
// expanded for stable wrapping, and other C0 control bytes are dropped.
func cleanOutputLine(line string) string {
	if i := strings.LastIndexByte(line, '\r'); i >= 0 {
		line = line[i+1:]
	}
	line = strings.Map(func(r rune) rune {
		switch {
		case r == '\t':
			return r
		case r < 0x20 || r == 0x7f:
			return -1
		default:
			return r
		}
	}, line)
	return strings.ReplaceAll(line, "\t", "    ")
}

func isDiffAdd(line string) bool {
	return strings.HasPrefix(line, "+++") || strings.HasPrefix(line, "+ ")
}

func isDiffDel(line string) bool {
	return strings.HasPrefix(line, "---") || strings.HasPrefix(line, "- ")
}

func colorDisabled() bool {
	return os.Getenv("NO_COLOR") != "" || strings.EqualFold(os.Getenv("TERM"), "dumb")
}
