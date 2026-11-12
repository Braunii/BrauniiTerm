package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// The palette is deliberately loud: BrauniiTerm is a cyberpunk-flavoured
// wrapper, not a terminal emulator trying to hide in the background.
const (
	colorBackground = "#09030F"
	colorPanel      = "#150A2E"
	colorPanelAlt   = "#1E0F3D"
	colorPink       = "#FF2A6D"
	colorCyan       = "#05D9E8"
	colorYellow     = "#FFE66D"
	colorLavender   = "#C9B6FF"
	colorText       = "#F4EEFF"
	colorMuted      = "#8A79A8"
	colorRed        = "#FF4D6D"
	colorAmber      = "#FFB86C"
	colorGreen      = "#62FFB0"
)

var (
	topBarBG = lipgloss.NewStyle().Background(lipgloss.Color(colorPanel))
	brandST  = lipgloss.NewStyle().
			Background(lipgloss.Color(colorPanel)).
			Foreground(lipgloss.Color(colorPink)).
			Bold(true)
	tabActiveST = lipgloss.NewStyle().
			Background(lipgloss.Color(colorPink)).
			Foreground(lipgloss.Color(colorBackground)).
			Bold(true)
	tabInactiveST = lipgloss.NewStyle().
			Background(lipgloss.Color(colorPanelAlt)).
			Foreground(lipgloss.Color(colorLavender))
	plusST = lipgloss.NewStyle().
		Background(lipgloss.Color(colorPanel)).
		Foreground(lipgloss.Color(colorCyan)).
		Bold(true)
	settingsST = lipgloss.NewStyle().
			Background(lipgloss.Color(colorPanel)).
			Foreground(lipgloss.Color(colorMuted))
	outputErrorST = lipgloss.NewStyle().
			Foreground(lipgloss.Color(colorRed)).
			Bold(true)
	outputWarnST = lipgloss.NewStyle().
			Foreground(lipgloss.Color(colorAmber))
	outputStderrST = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#FF8FA3"))
	outputDiffAddST = lipgloss.NewStyle().
			Foreground(lipgloss.Color(colorGreen))
	outputDiffDelST = lipgloss.NewStyle().
			Foreground(lipgloss.Color(colorRed))
	outputHunkST = lipgloss.NewStyle().
			Foreground(lipgloss.Color(colorCyan)).
			Bold(true)
	exitOKST = lipgloss.NewStyle().
			Foreground(lipgloss.Color(colorMuted))
	exitFailST = lipgloss.NewStyle().
			Foreground(lipgloss.Color(colorRed)).
			Bold(true)
	statusReadyST = lipgloss.NewStyle().
			Foreground(lipgloss.Color(colorGreen)).
			Bold(true)
	statusBusyST = lipgloss.NewStyle().
			Foreground(lipgloss.Color(colorAmber)).
			Bold(true)
	statusErrST = lipgloss.NewStyle().
			Foreground(lipgloss.Color(colorRed)).
			Bold(true)
	inputMarkerST = lipgloss.NewStyle().
			Foreground(lipgloss.Color(colorCyan)).
			Bold(true)
	helpST = lipgloss.NewStyle().
		Foreground(lipgloss.Color(colorMuted))
	completionHeaderST = lipgloss.NewStyle().
				Foreground(lipgloss.Color(colorCyan)).
				Bold(true)
	completionItemST = lipgloss.NewStyle().
				Foreground(lipgloss.Color(colorLavender))
	completionSelST = lipgloss.NewStyle().
			Background(lipgloss.Color(colorCyan)).
			Foreground(lipgloss.Color(colorBackground)).
			Bold(true)
	bannerST = lipgloss.NewStyle().
			Foreground(lipgloss.Color(colorLavender))
	bannerAccentST = lipgloss.NewStyle().
			Foreground(lipgloss.Color(colorPink)).
			Bold(true)
)

var gradientStops = []string{colorPink, colorCyan, colorYellow}

var gradientColors = func() []rgb {
	colors := make([]rgb, len(gradientStops))
	for i, hex := range gradientStops {
		colors[i] = mustParseHex(hex)
	}
	return colors
}()

type rgb struct {
	r, g, b float64
}

func mustParseHex(s string) rgb {
	c, ok := parseHex(s)
	if !ok {
		return rgb{}
	}
	return c
}

func parseHex(s string) (rgb, bool) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(s) != 6 {
		return rgb{}, false
	}
	var r, g, b uint8
	if _, err := fmt.Sscanf(s, "%02x%02x%02x", &r, &g, &b); err != nil {
		return rgb{}, false
	}
	return rgb{float64(r), float64(g), float64(b)}, true
}

func (c rgb) hex() string {
	return fmt.Sprintf("#%02X%02X%02X", int(c.r), int(c.g), int(c.b))
}

func blend(a, b rgb, t float64) rgb {
	return rgb{
		r: a.r + (b.r-a.r)*t,
		g: a.g + (b.g-a.g)*t,
		b: a.b + (b.b-a.b)*t,
	}
}

func gradientAt(t float64) rgb {
	if len(gradientColors) == 0 {
		return rgb{255, 255, 255}
	}
	if len(gradientColors) == 1 {
		return gradientColors[0]
	}
	t = max(0, min(1, t))
	segments := len(gradientColors) - 1
	scaled := t * float64(segments)
	idx := int(scaled)
	if idx >= segments {
		idx = segments - 1
		scaled = float64(segments)
	}
	localT := scaled - float64(idx)
	return blend(gradientColors[idx], gradientColors[idx+1], localT)
}

// gradientText paints every rune with a fresh colour sampled from the
// pink -> cyan -> yellow gradient. It is intentionally ANSI-aware so callers
// can safely measure the result with lipgloss.Width / ansi.StringWidth.
func gradientText(text string) string {
	runes := []rune(text)
	if len(runes) == 0 {
		return ""
	}
	var b strings.Builder
	for i, r := range runes {
		t := 0.0
		if len(runes) > 1 {
			t = float64(i) / float64(len(runes)-1)
		}
		b.WriteString(lipgloss.NewStyle().
			Foreground(lipgloss.Color(gradientAt(t).hex())).
			Bold(true).
			Render(string(r)))
	}
	return b.String()
}

func gradientRule(width int) string {
	if width <= 0 {
		return ""
	}
	return gradientText(strings.Repeat("━", width))
}

// padANSI appends spaces until the visible width reaches width. It never
// truncates long content; callers that need a hard bound use ansi.Truncate.
func padANSI(s string, width int) string {
	w := ansi.StringWidth(s)
	if w >= width {
		return s
	}
	return s + strings.Repeat(" ", width-w)
}

func barSpace(n int) string {
	if n <= 0 {
		return ""
	}
	return topBarBG.Render(strings.Repeat(" ", n))
}

func (m *model) toolbarView() string {
	width := max(1, m.width)
	parts := []string{barSpace(1)}

	if width >= 96 {
		parts = append(parts, brandST.Render("◆ BRAUNIITERM"), barSpace(2))
	}

	tabs := m.tabLabels(width)
	parts = append(parts, tabs, barSpace(1), plusST.Render("[ + ]"))

	right := settingsST.Render("[ Theme: Cyberpunk | Font: Mono ]")
	leftWidth := ansi.StringWidth(strings.Join(parts, ""))
	rightWidth := ansi.StringWidth(right)
	if leftWidth+rightWidth+2 <= width {
		parts = append(parts, barSpace(width-leftWidth-rightWidth-1), right, barSpace(1))
	} else {
		parts = append(parts, barSpace(width-ansi.StringWidth(strings.Join(parts, ""))))
	}

	line := strings.Join(parts, "")
	if ansi.StringWidth(line) > width {
		line = ansi.Truncate(line, width, "")
	}
	if ansi.StringWidth(line) < width {
		line += barSpace(width - ansi.StringWidth(line))
	}
	return line
}

func (m *model) tabLabels(width int) string {
	if len(m.tabs) == 0 {
		return ""
	}

	maxVisible := 4
	switch {
	case width < 42:
		maxVisible = 1
	case width < 56:
		maxVisible = 2
	case width < 72:
		maxVisible = 3
	}
	if len(m.tabs) <= maxVisible {
		start, end := 0, len(m.tabs)
		return m.renderTabRange(start, end, width)
	}

	start := m.active - maxVisible/2
	start = max(0, min(start, len(m.tabs)-maxVisible))
	end := start + maxVisible
	return m.renderTabRange(start, end, width)
}

func (m *model) renderTabRange(start, end, width int) string {
	parts := make([]string, 0, end-start+2)
	if start > 0 {
		parts = append(parts, settingsST.Render("‹"))
	}
	for i := start; i < end; i++ {
		label := fmt.Sprintf("[ TAB %d ]", i+1)
		if i == m.active {
			parts = append(parts, tabActiveST.Render(label))
		} else {
			parts = append(parts, tabInactiveST.Render(label))
		}
	}
	if end < len(m.tabs) {
		parts = append(parts, settingsST.Render("›"))
	}

	// On very narrow terminals, prefer the active tab over decorative
	// indicators and inactive neighbours.
	if width < 28 && len(parts) > 1 {
		activeLabel := tabActiveST.Render(fmt.Sprintf("[ TAB %d ]", m.active+1))
		return activeLabel
	}
	return strings.Join(parts, barSpace(1))
}

func promptPlain(cwd string, width int) string {
	user := os.Getenv("USER")
	if user == "" {
		user = "user"
	}

	pathBudget := max(10, width-18)
	path := compactPath(cwd, pathBudget)
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	prompt := fmt.Sprintf("[%s@Local%s] →", user, path)
	if ansi.StringWidth(prompt) > max(1, width) {
		prompt = ansi.Truncate(prompt, max(1, width), "…")
	}
	return prompt
}

func compactPath(cwd string, budget int) string {
	if cwd == "" {
		return "."
	}
	clean := filepath.Clean(cwd)
	home, _ := os.UserHomeDir()
	display := clean
	if home != "" {
		switch {
		case clean == home:
			display = "~"
		case strings.HasPrefix(clean, home+string(os.PathSeparator)):
			display = "~" + strings.TrimPrefix(clean, home)
		}
	}

	parts := splitPath(display)
	if len(parts) > 3 {
		display = "…/" + strings.Join(parts[len(parts)-2:], "/")
	}
	if budget > 0 && ansi.StringWidth(display) > budget {
		base := parts[len(parts)-1]
		if base == "" {
			base = "/"
		}
		display = "…/" + base
	}
	if budget > 0 && ansi.StringWidth(display) > budget {
		display = ansi.Truncate(display, budget, "…")
	}
	return display
}

func splitPath(path string) []string {
	path = filepath.Clean(path)
	if path == "/" {
		return []string{"/"}
	}
	path = strings.TrimPrefix(path, "/")
	path = strings.TrimSuffix(path, "/")
	if path == "" {
		return []string{"/"}
	}
	return strings.Split(path, "/")
}

func (m *model) promptLine(s *session) string {
	width := max(1, m.width)
	prompt := promptPlain(s.cwd, width)
	left := gradientText(prompt)
	right := statusChip(s)

	if right != "" && ansi.StringWidth(left)+ansi.StringWidth(right)+2 <= width {
		gap := width - ansi.StringWidth(left) - ansi.StringWidth(right) - 1
		left += strings.Repeat(" ", gap) + right + " "
	} else {
		left = padANSI(left, width)
	}
	return ansi.Truncate(left, width, "")
}

func statusChip(s *session) string {
	switch {
	case s.running:
		name := s.commandName
		if name == "" {
			name = "command"
		}
		if ansi.StringWidth(name) > 28 {
			name = ansi.Truncate(name, 28, "…")
		}
		return statusBusyST.Render(" ● RUNNING ") + " " + helpST.Render(name)
	case s.statusKnown && s.lastExit != 0:
		return statusErrST.Render(fmt.Sprintf(" ● EXIT %d ", s.lastExit))
	case s.statusKnown:
		return statusReadyST.Render(" ● READY ") + " " + helpST.Render(fmt.Sprintf("%dms", s.lastDuration.Milliseconds()))
	default:
		return statusReadyST.Render(" ● READY ")
	}
}

func (m *model) inputLine() string {
	width := max(1, m.width)
	if s := m.activeSession(); s != nil && s.running && s.pty != nil {
		line := inputMarkerST.Render("⌨") + " " + helpST.Render("input is forwarded to the running command")
		return ansi.Truncate(line, width, "…")
	}

	widthForInput := max(1, width-3)
	m.input.Width = widthForInput
	line := inputMarkerST.Render("❯") + " " + m.input.View()
	if ansi.StringWidth(line) > width {
		line = ansi.Truncate(line, width, "")
	}
	return line
}

func (m *model) helpLine() string {
	if s := m.activeSession(); s != nil && s.running && s.pty != nil {
		const runningHint = "Input → PTY · Ctrl+C stop · PgUp/PgDn scroll · Ctrl+Q quit"
		return ansi.Truncate(helpST.Render(runningHint), max(1, m.width), "…")
	}
	if m.completion.active {
		if line := m.completionLine(); line != "" {
			return line
		}
	}
	const hint = "Tab complete · Alt+←/→ tabs · Ctrl+T new · Ctrl+W close · PgUp/PgDn scroll · exit quit"
	line := helpST.Render(hint)
	return ansi.Truncate(line, max(1, m.width), "…")
}
