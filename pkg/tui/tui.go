// Package tui provides a Bubble Tea side-by-side diff viewer for cupel.
package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/helmetica-framework/cupel/pkg/diff"
)

// headerHeight is the vertical space reserved for the header line; it is
// subtracted from the terminal height when sizing the viewports.
const headerHeight = 1

// footerHeight is the line under the diff for the search prompt and key hints.
const footerHeight = 1

var (
	styleRemoved = lipgloss.NewStyle().Foreground(lipgloss.Color("9"))
	styleAdded   = lipgloss.NewStyle().Foreground(lipgloss.Color("10"))
	styleSame    = lipgloss.NewStyle().Faint(true)
	stylePlus    = lipgloss.NewStyle().Foreground(lipgloss.Color("10"))
	styleMinus   = lipgloss.NewStyle().Foreground(lipgloss.Color("9"))

	styleApproved   = lipgloss.NewStyle().Foreground(lipgloss.Color("10")) // green
	styleUnapproved = lipgloss.NewStyle().Foreground(lipgloss.Color("9"))  // red
	styleFuture     = lipgloss.NewStyle().Foreground(lipgloss.Color("8"))  // gray
)

// Model is the Bubble Tea model for the side-by-side diff viewer.
type Model struct {
	refA, refB string
	result     diff.Result
	pane       diffPane
	width      int
}

// New creates a new Model for the given chart references and diff result.
func New(refA, refB string, result diff.Result) Model {
	m := Model{
		refA:   refA,
		refB:   refB,
		result: result,
		pane:   newDiffPane(),
	}
	m.pane.rows = result.Rows
	return m
}

// Init satisfies tea.Model; it returns nil because no initial command is needed.
func (m Model) Init() tea.Cmd {
	return nil
}

// Update handles incoming messages: resizing, the pane's vim keys (search,
// gg/G), and scrolling both columns in lockstep.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.pane.resize(max((msg.Width-3)/2, 1), max(msg.Height-headerHeight-footerHeight, 1))
		return m, nil

	case tea.KeyPressMsg:
		if cmd, ok := m.pane.handleKey(msg); ok {
			return m, cmd
		}
		switch msg.String() {
		case "q", "esc", "ctrl+c":
			return m, tea.Quit
		}
		return m, m.pane.scroll(msg)
	}

	return m, nil
}

// capturesEsc lets the home screen leave esc to an open search.
func (m Model) capturesEsc() bool { return m.pane.capturesEsc() }

// buildColumns builds the left and right column content strings from the diff
// rows, applying Lip Gloss styles and truncating long lines. Occurrences of
// query are highlighted, those in row cur (the current match) distinctly.
func buildColumns(rows []diff.Row, colW int, query string, cur int) (left, right string) {
	var leftLines, rightLines []string
	for i, row := range rows {
		leftLines = append(leftLines, styledCell(row.Left, colW, query, i == cur))
		rightLines = append(rightLines, styledCell(row.Right, colW, query, i == cur))
	}
	return strings.Join(leftLines, "\n"), strings.Join(rightLines, "\n")
}

// styledCell renders a single cell with the appropriate Lip Gloss style and
// truncates the text to fit within the column width, highlighting query.
func styledCell(c diff.Cell, colW int, query string, cur bool) string {
	if c.Kind == diff.Pad {
		return ""
	}
	var marker string
	var st lipgloss.Style
	switch c.Kind {
	case diff.Removed:
		marker = "-"
		st = styleRemoved
	case diff.Added:
		marker = "+"
		st = styleAdded
	default:
		marker = " "
		st = styleSame
	}
	// Hard-clamp the whole line (gutter marker + space + text) to the column
	// width in display cells, appending an ellipsis when truncated. ansi.Truncate
	// is width-aware, so wide/multibyte runes never overflow the column.
	line := ansi.Truncate(marker+" "+c.Text, colW, "…")
	if query == "" {
		return st.Render(line)
	}

	hi := styleMatch
	if cur {
		hi = styleMatchCur
	}
	// ponytail: byte offsets from the lowercased line, exact for ASCII YAML;
	// a rune whose case changes length would skew the highlight, not the match.
	lower, q := strings.ToLower(line), strings.ToLower(query)
	var b strings.Builder
	for {
		i := strings.Index(lower, q)
		if i < 0 || len(lower) != len(line) {
			b.WriteString(st.Render(line))
			return b.String()
		}
		b.WriteString(st.Render(line[:i]) + hi.Render(line[i:i+len(q)]))
		line, lower = line[i+len(q):], lower[i+len(q):]
	}
}

// View renders the full TUI as an alt-screen Bubble Tea view. In v2 the
// alt-screen buffer is requested on the View rather than as a program option.
func (m Model) View() tea.View {
	v := tea.NewView(m.content())
	v.AltScreen = true
	return v
}

// content builds the rendered screen text, showing "initializing…" until the
// first WindowSizeMsg has been processed.
func (m Model) content() string {
	if !m.pane.ready {
		return "initializing…"
	}

	added, removed := m.result.Counts()

	header := fmt.Sprintf("%s → %s  %s %s",
		m.refA,
		m.refB,
		stylePlus.Render(fmt.Sprintf("+%d", added)),
		styleMinus.Render(fmt.Sprintf("-%d", removed)),
	)
	// Keep the header on one line so it can't wrap and desync the columns.
	header = ansi.Truncate(header, m.width, "…")

	if added == 0 && removed == 0 {
		identical := lipgloss.Place(
			m.width, m.pane.left.Height(),
			lipgloss.Center, lipgloss.Center,
			"charts are identical",
		)
		return lipgloss.JoinVertical(lipgloss.Left, header, identical)
	}

	return lipgloss.JoinVertical(lipgloss.Left, header, m.pane.view(), m.pane.footer())
}

// Run starts a new Bubble Tea program and blocks until the user quits. The
// alt-screen buffer is enabled via the model's View.
func Run(refA, refB string, result diff.Result) error {
	p := tea.NewProgram(New(refA, refB, result))
	_, err := p.Run()
	return err
}
