package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	"github.com/charmbracelet/x/ansi"
)

// completionState tracks a menu that is currently open. start/end are rune
// indexes into the textinput value and delimit the token being replaced as the
// user presses Tab repeatedly.
type completionState struct {
	active     bool
	start      int
	end        int
	quote      rune
	candidates []completionCandidate
	index      int // -1 means only the longest common prefix has been inserted
}

type completionCandidate struct {
	content string // unescaped token content; directories end in "/"
	label   string // human-facing menu label
	isDir   bool
}

type completionToken struct {
	start int
	end   int
	raw   string
}

func (m *model) clearCompletion() {
	m.completion = completionState{}
}

func (m *model) handleTab() {
	if strings.TrimSpace(m.input.Value()) == "" {
		m.clearCompletion()
		m.switchTab(1)
		return
	}
	if m.completion.active {
		m.cycleCompletion(1)
		return
	}
	m.startCompletion()
}

func (m *model) startCompletion() {
	s := m.activeSession()
	if s == nil {
		return
	}

	value := []rune(m.input.Value())
	cursor := clampInt(m.input.Position(), 0, len(value))
	tok := shellTokenAt(value, cursor)
	content, quote := parseCompletionToken(tok.raw)
	first := isCommandPosition(value, tok.start)

	var candidates []completionCandidate
	switch {
	case first && (strings.ContainsRune(content, '/') || strings.HasPrefix(content, "~")):
		candidates = fileCompletions(s.cwd, content, true)
	case first && !strings.HasPrefix(content, "$"):
		candidates = m.commandCompletions(content)
	default:
		if strings.HasPrefix(content, "$") {
			return
		}
		candidates = fileCompletions(s.cwd, content, false)
	}

	if len(candidates) == 0 {
		m.clearCompletion()
		return
	}

	m.completion = completionState{
		active:     true,
		start:      tok.start,
		end:        tok.end,
		quote:      quote,
		candidates: candidates,
		index:      -1,
	}

	if len(candidates) == 1 {
		rendered := renderCompletion(candidates[0].content, quote, candidates[0].isDir, true)
		m.replaceInputRange(tok.start, tok.end, rendered)
		m.clearCompletion()
		return
	}

	prefix := commonCompletionPrefix(candidates)
	rendered := renderCompletion(prefix, quote, false, false)
	m.replaceInputRange(tok.start, tok.end, rendered)
	m.completion.end = tok.start + len([]rune(rendered))
}

func (m *model) cycleCompletion(delta int) {
	st := &m.completion
	if !st.active || len(st.candidates) == 0 {
		return
	}
	if st.index < 0 {
		if delta > 0 {
			st.index = 0
		} else {
			st.index = len(st.candidates) - 1
		}
	} else {
		st.index = (st.index + delta + len(st.candidates)) % len(st.candidates)
	}

	candidate := st.candidates[st.index]
	rendered := renderCompletion(candidate.content, st.quote, candidate.isDir, false)
	m.replaceInputRange(st.start, st.end, rendered)
	st.end = st.start + len([]rune(rendered))
}

func (m *model) replaceInputRange(start, end int, replacement string) {
	value := []rune(m.input.Value())
	start = clampInt(start, 0, len(value))
	end = clampInt(end, 0, len(value))
	if end < start {
		start, end = end, start
	}

	next := make([]rune, 0, len(value)-(end-start)+len([]rune(replacement)))
	next = append(next, value[:start]...)
	next = append(next, []rune(replacement)...)
	next = append(next, value[end:]...)

	m.input.SetValue(string(next))
	m.input.SetCursor(start + len([]rune(replacement)))
}

func (m *model) commandCompletions(prefix string) []completionCandidate {
	if !m.commandsLoaded {
		m.commands = discoverCommands()
		m.commandsLoaded = true
	}

	var candidates []completionCandidate
	for _, name := range m.commands {
		if strings.HasPrefix(name, prefix) {
			candidates = append(candidates, completionCandidate{content: name, label: name})
		}
	}
	return candidates
}

func discoverCommands() []string {
	seen := make(map[string]struct{})
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if dir == "" {
			dir = "."
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			name := entry.Name()
			if strings.HasPrefix(name, ".") {
				continue
			}
			info, err := os.Stat(filepath.Join(dir, name))
			if err != nil || info.IsDir() || info.Mode().Perm()&0o111 == 0 {
				continue
			}
			seen[name] = struct{}{}
		}
	}
	for _, name := range shellBuiltins {
		seen[name] = struct{}{}
	}

	commands := make([]string, 0, len(seen))
	for name := range seen {
		commands = append(commands, name)
	}
	sort.Strings(commands)
	return commands
}

var shellBuiltins = []string{
	"alias", "bg", "bind", "break", "builtin", "caller", "cd", "clear",
	"command", "compgen", "complete", "compopt", "continue", "declare",
	"dirs", "disown", "echo", "enable", "eval", "exec", "exit", "export",
	"false", "fc", "fg", "getopts", "hash", "help", "history", "jobs",
	"kill", "let", "local", "logout", "mapfile", "popd", "printf", "pushd",
	"pwd", "read", "readarray", "readonly", "return", "set", "shift",
	"shopt", "source", "suspend", "test", "times", "trap", "true", "type",
	"typeset", "ulimit", "umask", "unalias", "unset", "wait",
}

func fileCompletions(cwd, content string, executableOnly bool) []completionCandidate {
	if content == "~" {
		return []completionCandidate{{content: "~/", label: "~/", isDir: true}}
	}

	searchDir, displayPrefix, base := splitCompletionPath(content, cwd)
	entries, err := os.ReadDir(searchDir)
	if err != nil {
		return nil
	}

	showHidden := strings.HasPrefix(base, ".")
	candidates := make([]completionCandidate, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasPrefix(name, base) {
			continue
		}
		if strings.HasPrefix(name, ".") && !showHidden {
			continue
		}

		fullPath := filepath.Join(searchDir, name)
		info, err := os.Stat(fullPath)
		if err != nil {
			continue
		}
		isDir := info.IsDir()
		if executableOnly && !isDir && (!info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0) {
			continue
		}

		candidateContent := displayPrefix + name
		if isDir {
			candidateContent += "/"
		}
		candidates = append(candidates, completionCandidate{
			content: candidateContent,
			label:   candidateContent,
			isDir:   isDir,
		})
	}

	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].isDir != candidates[j].isDir {
			return candidates[i].isDir
		}
		return candidates[i].content < candidates[j].content
	})
	return candidates
}

func splitCompletionPath(content, cwd string) (searchDir, displayPrefix, base string) {
	if strings.HasPrefix(content, "~/") {
		rest := content[2:]
		home, _ := os.UserHomeDir()
		if home == "" {
			home = os.Getenv("HOME")
		}
		idx := strings.LastIndex(rest, "/")
		if idx < 0 {
			return home, "~/", rest
		}
		dirPart := rest[:idx]
		return filepath.Join(home, dirPart), "~/" + dirPart + "/", rest[idx+1:]
	}

	idx := strings.LastIndex(content, "/")
	if idx < 0 {
		return cwd, "", content
	}

	displayPrefix = content[:idx+1]
	base = content[idx+1:]
	dirPart := content[:idx]
	switch {
	case dirPart == "":
		searchDir = string(filepath.Separator)
	case filepath.IsAbs(dirPart):
		searchDir = dirPart
	default:
		searchDir = filepath.Join(cwd, dirPart)
	}
	return searchDir, displayPrefix, base
}

func commonCompletionPrefix(candidates []completionCandidate) string {
	if len(candidates) == 0 {
		return ""
	}
	prefix := []rune(candidates[0].content)
	for _, candidate := range candidates[1:] {
		other := []rune(candidate.content)
		n := 0
		for n < len(prefix) && n < len(other) && prefix[n] == other[n] {
			n++
		}
		prefix = prefix[:n]
		if len(prefix) == 0 {
			break
		}
	}
	return string(prefix)
}

// shellTokenAt finds the whitespace-delimited shell token containing the
// cursor. Quotes and backslash escapes are respected, so paths with spaces are
// treated as a single token.
func shellTokenAt(value []rune, cursor int) completionToken {
	cursor = clampInt(cursor, 0, len(value))
	for _, tok := range scanShellTokens(value) {
		if cursor >= tok.start && cursor <= tok.end {
			return tok
		}
	}
	return completionToken{start: cursor, end: cursor}
}

func scanShellTokens(value []rune) []completionToken {
	var tokens []completionToken
	i := 0
	for i < len(value) {
		for i < len(value) && unicode.IsSpace(value[i]) {
			i++
		}
		if i >= len(value) {
			break
		}
		start := i
		quote := rune(0)
		for i < len(value) {
			ch := value[i]
			if quote != 0 {
				if ch == quote {
					quote = 0
				}
				i++
				continue
			}
			if ch == '\\' && i+1 < len(value) {
				i += 2
				continue
			}
			if ch == '\'' || ch == '"' {
				quote = ch
				i++
				continue
			}
			if unicode.IsSpace(ch) || strings.ContainsRune("|&;<>()", ch) {
				break
			}
			i++
		}
		if i > start {
			tokens = append(tokens, completionToken{start: start, end: i, raw: string(value[start:i])})
		}
		if i < len(value) {
			i++
		}
	}
	return tokens
}

func isCommandPosition(value []rune, tokenStart int) bool {
	for i := tokenStart - 1; i >= 0; i-- {
		if unicode.IsSpace(value[i]) {
			continue
		}
		return strings.ContainsRune("|&;(", value[i])
	}
	return true
}

func parseCompletionToken(raw string) (content string, quote rune) {
	runes := []rune(raw)
	if len(runes) == 0 {
		return "", 0
	}

	if runes[0] == '\'' || runes[0] == '"' {
		quote = runes[0]
		inner := runes[1:]
		if len(inner) > 0 && inner[len(inner)-1] == quote {
			inner = inner[:len(inner)-1]
		}
		content = string(inner)
		if quote == '"' {
			content = unescapeDoubleQuoted(content)
		}
		return content, quote
	}

	var b strings.Builder
	escaped := false
	for _, ch := range runes {
		if escaped {
			b.WriteRune(ch)
			escaped = false
			continue
		}
		if ch == '\\' {
			escaped = true
			continue
		}
		b.WriteRune(ch)
	}
	if escaped {
		b.WriteByte('\\')
	}
	return b.String(), 0
}

func unescapeDoubleQuoted(s string) string {
	var b strings.Builder
	escaped := false
	for _, ch := range s {
		if escaped {
			b.WriteRune(ch)
			escaped = false
			continue
		}
		if ch == '\\' {
			escaped = true
			continue
		}
		b.WriteRune(ch)
	}
	if escaped {
		b.WriteByte('\\')
	}
	return b.String()
}

func renderCompletion(content string, quote rune, isDir, final bool) string {
	switch quote {
	case '\'':
		rendered := "'" + strings.ReplaceAll(content, "'", `'\''`)
		if final && !isDir {
			rendered += "' "
		}
		return rendered
	case '"':
		rendered := `"` + escapeDoubleQuoted(content)
		if final && !isDir {
			rendered += `" `
		}
		return rendered
	default:
		rendered := escapeUnquoted(content)
		if final && !isDir {
			rendered += " "
		}
		return rendered
	}
}

func escapeUnquoted(s string) string {
	const special = " \t\n\\'\"`$&|;<>()*?[]{}!#"
	var b strings.Builder
	for _, ch := range s {
		if strings.ContainsRune(special, ch) {
			b.WriteByte('\\')
		}
		b.WriteRune(ch)
	}
	return b.String()
}

func escapeDoubleQuoted(s string) string {
	var b strings.Builder
	for _, ch := range s {
		switch ch {
		case '\\', '"', '$', '`':
			b.WriteByte('\\')
		}
		b.WriteRune(ch)
	}
	return b.String()
}

func (m *model) completionLine() string {
	if !m.completion.active || len(m.completion.candidates) == 0 {
		return ""
	}
	width := max(1, m.width)
	total := len(m.completion.candidates)
	selected := m.completion.index

	start := 0
	if selected >= 0 {
		start = max(0, selected-2)
	}
	header := fmt.Sprintf("↹ %d matches", total)
	if selected >= 0 {
		header = fmt.Sprintf("↹ %d matches · %d/%d", total, selected+1, total)
	}
	line := completionHeaderST.Render(header)
	if start > 0 {
		line += helpST.Render("  …")
	}

	shown := 0
	for i := start; i < total; i++ {
		label := m.completion.candidates[i].label
		style := completionItemST
		if i == selected {
			style = completionSelST
		}
		segment := "  " + style.Render(" "+label+" ")
		if ansi.StringWidth(line)+ansi.StringWidth(segment)+8 > width && shown > 0 {
			break
		}
		line += segment
		shown++
	}
	if start+shown < total {
		line += helpST.Render(fmt.Sprintf("  +%d", total-start-shown))
	}
	return ansi.Truncate(line, width, "…")
}

func clampInt(v, low, high int) int {
	if high < low {
		low, high = high, low
	}
	return min(high, max(low, v))
}
