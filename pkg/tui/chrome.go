package tui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// Shared look of the diff screens: a title bar on top, framed columns whose
// titles say which side is which, and a key-hint footer. The palette is molten
// metal: orange accents on ash.

// frameChrome is the width and height a frame adds around its body.
const frameChrome = 2

var (
	colorMolten = lipgloss.Color("#FFA62B")
	colorAsh    = lipgloss.Color("#5C554F")
	colorRed    = lipgloss.Color("#F47067")
	colorGreen  = lipgloss.Color("#6BC46D")
	colorInk    = lipgloss.Color("#1A1A1A")

	styleBorder      = lipgloss.NewStyle().Foreground(colorAsh)
	styleFocusBorder = lipgloss.NewStyle().Foreground(colorMolten)
	styleBadge       = lipgloss.NewStyle().Bold(true).Foreground(colorInk).Background(colorMolten)
	styleTagA        = lipgloss.NewStyle().Bold(true).Foreground(colorInk).Background(colorRed)
	styleTagB        = lipgloss.NewStyle().Bold(true).Foreground(colorInk).Background(colorGreen)
	styleKey         = lipgloss.NewStyle().Bold(true).Foreground(colorMolten)
	styleHint        = lipgloss.NewStyle().Faint(true)
	stylePlus        = lipgloss.NewStyle().Foreground(colorGreen)
	styleMinus       = lipgloss.NewStyle().Foreground(colorRed)
)

// sideTitles are the column titles: A is the before (removed) side, B the
// after (added) side, each tagged in its diff color.
func sideTitles(a, b string) (string, string) {
	return styleTagA.Render(" − A ") + " " + a, styleTagB.Render(" + B ") + " " + b
}

// frame draws a rounded border around body, w×h inside, with title set into
// the top edge. Body lines are padded or cut to fit. A focused frame (the
// panel the keys drive) gets a molten border.
func frame(title, body string, w, h int, focused bool) string {
	border := styleBorder
	if focused {
		border = styleFocusBorder
	}
	title = ansi.Truncate(" "+title+" ", max(w-1, 0), "…")
	fill := strings.Repeat("─", max(w-1-ansi.StringWidth(title), 0))

	lines := strings.Split(body, "\n")
	out := make([]string, 0, h+2)
	out = append(out, border.Render("╭─")+title+border.Render(fill+"╮"))
	side := border.Render("│")
	for i := range h {
		line := ""
		if i < len(lines) {
			line = ansi.Truncate(lines[i], w, "")
		}
		out = append(out, side+line+strings.Repeat(" ", max(w-ansi.StringWidth(line), 0))+side)
	}
	out = append(out, border.Render("╰"+strings.Repeat("─", w)+"╯"))
	return strings.Join(out, "\n")
}

// titleBar is the top line: the CUPEL badge, the mode and its subject on the
// left, the change counts on the right. A blank line under it keeps the badge
// off the frames below (headerHeight counts both).
func titleBar(width int, mode, subject string, added, removed int) string {
	left := styleBadge.Render(" CUPEL ") + " " + styleHint.Render(mode) + "  " + subject
	right := stylePlus.Render(fmt.Sprintf("+%d", added)) + "  " + styleMinus.Render(fmt.Sprintf("-%d", removed)) + " "
	return spread(width, left, right) + "\n"
}

// spread lays left and right out on one line of width, cutting left first.
func spread(width int, left, right string) string {
	left = ansi.Truncate(left, max(width-ansi.StringWidth(right)-1, 0), "…")
	gap := max(width-ansi.StringWidth(left)-ansi.StringWidth(right), 1)
	return ansi.Truncate(left+strings.Repeat(" ", gap)+right, width, "")
}

// keyHints renders "key what" pairs with the keys highlighted.
func keyHints(pairs ...string) string {
	parts := make([]string, 0, len(pairs)/2)
	for i := 0; i+1 < len(pairs); i += 2 {
		parts = append(parts, styleKey.Render(pairs[i])+" "+styleHint.Render(pairs[i+1]))
	}
	return " " + strings.Join(parts, "  ")
}
