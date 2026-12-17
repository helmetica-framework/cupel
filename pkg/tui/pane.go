package tui

import (
	"fmt"
	"strings"

	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/helmetica-framework/cupel/pkg/diff"
)

var (
	styleMatch    = lipgloss.NewStyle().Reverse(true)
	styleMatchCur = lipgloss.NewStyle().Background(lipgloss.Color("#FFA62B")).Foreground(lipgloss.Color("0"))
)

// diffPane is the side-by-side diff area shared by the weigh and ledger
// screens: two viewports scrolled in lockstep plus vim-style navigation —
// gg/G jump to top/bottom, / searches both columns, n/N cycle the matches.
type diffPane struct {
	left, right viewport.Model
	rows        []diff.Row
	colW        int
	ready       bool

	prompt    textinput.Model // the / search prompt
	searching bool            // prompt open: every key goes to it
	query     string          // committed search; "" means none
	matches   []int           // row indexes containing query
	cur       int             // index into matches of the current match
	pendingG  bool            // first g of gg seen

	hints   []string // the screen's own key/description pairs for the footer
	focused bool     // frames drawn as the focused panel
}

// newDiffPane builds a pane; hints are the screen's own key/description pairs,
// shown in the footer ahead of the pane's.
func newDiffPane(hints ...string) diffPane {
	p := textinput.New()
	p.Prompt = "/"
	return diffPane{prompt: p, hints: hints}
}

// resize sizes both columns to colW×h, creating them on first use.
func (p *diffPane) resize(colW, h int) {
	p.colW = colW
	if !p.ready {
		p.left = viewport.New(viewport.WithWidth(colW), viewport.WithHeight(h))
		p.right = viewport.New(viewport.WithWidth(colW), viewport.WithHeight(h))
		p.ready = true
	} else {
		p.left.SetWidth(colW)
		p.left.SetHeight(h)
		p.right.SetWidth(colW)
		p.right.SetHeight(h)
	}
	p.prompt.SetWidth(max(2*colW, 1))
	p.repaint()
}

// setRows shows a new diff, keeping the search so n/N work across diffs.
func (p *diffPane) setRows(rows []diff.Row) {
	p.rows = rows
	p.findMatches()
	p.repaint()
}

func (p *diffPane) repaint() {
	if !p.ready {
		return
	}
	cur := -1
	if len(p.matches) > 0 {
		cur = p.matches[p.cur]
	}
	l, r := buildColumns(p.rows, p.colW, p.query, cur)
	p.left.SetContent(l)
	p.right.SetContent(r)
}

// findMatches lists the rows whose left or right text contains the query,
// case-insensitively.
func (p *diffPane) findMatches() {
	p.matches, p.cur = nil, 0
	if p.query == "" {
		return
	}
	q := strings.ToLower(p.query)
	for i, row := range p.rows {
		if strings.Contains(strings.ToLower(row.Left.Text), q) || strings.Contains(strings.ToLower(row.Right.Text), q) {
			p.matches = append(p.matches, i)
		}
	}
}

// capturesEsc reports whether esc belongs to the pane (closing the prompt or
// clearing a search) rather than to the screen around it.
func (p diffPane) capturesEsc() bool { return p.searching || p.query != "" }

// handleKey runs the pane's own keys and reports whether it consumed msg.
// Keys it leaves (q, the ledger's j/k, plain scrolling) are the caller's.
func (p *diffPane) handleKey(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	k := msg.String()

	if p.searching {
		switch k {
		case "ctrl+c":
			return nil, false
		case "enter":
			p.searching = false
			p.query = p.prompt.Value()
			p.findMatches()
			p.jumpToFirstFromView()
			return nil, true
		case "esc":
			p.searching = false
			return nil, true
		}
		var cmd tea.Cmd
		p.prompt, cmd = p.prompt.Update(msg)
		return cmd, true
	}

	wasG := p.pendingG
	p.pendingG = false

	switch k {
	case "/":
		p.searching = true
		p.prompt.SetValue("")
		return p.prompt.Focus(), true
	case "g":
		if wasG {
			p.left.GotoTop()
			p.right.GotoTop()
		} else {
			p.pendingG = true
		}
		return nil, true
	case "G":
		p.left.GotoBottom()
		p.right.GotoBottom()
		return nil, true
	case "n", "N":
		if len(p.matches) > 0 {
			step := 1
			if k == "N" {
				step = len(p.matches) - 1
			}
			p.cur = (p.cur + step) % len(p.matches)
			p.showCurrent()
		}
		return nil, true
	case "esc":
		if p.query != "" {
			p.query = ""
			p.findMatches()
			p.repaint()
			return nil, true
		}
	}
	return nil, false
}

// scroll forwards a key to both viewports so they move in lockstep.
func (p *diffPane) scroll(msg tea.Msg) tea.Cmd {
	var cmdL, cmdR tea.Cmd
	p.left, cmdL = p.left.Update(msg)
	p.right, cmdR = p.right.Update(msg)
	return tea.Batch(cmdL, cmdR)
}

// jumpToFirstFromView picks the first match at or below the top of the view,
// like vim searching forward from the cursor, wrapping to the first match.
func (p *diffPane) jumpToFirstFromView() {
	if len(p.matches) > 0 {
		top := p.left.YOffset()
		for i, row := range p.matches {
			if row >= top {
				p.cur = i
				break
			}
		}
		p.showCurrent()
		return
	}
	p.repaint()
}

// showCurrent repaints the highlight and scrolls the current match into view,
// centring it when it is off screen.
func (p *diffPane) showCurrent() {
	p.repaint()
	row, top, h := p.matches[p.cur], p.left.YOffset(), p.left.Height()
	if row < top || row >= top+h {
		p.left.SetYOffset(row - h/2)
		p.right.SetYOffset(row - h/2)
	}
}

// view renders the two columns side by side, each framed under its title.
func (p diffPane) view(titleA, titleB string) string {
	h := p.left.Height()
	return lipgloss.JoinHorizontal(lipgloss.Top,
		frame(titleA, p.left.View(), p.colW, h, p.focused), " ", frame(titleB, p.right.View(), p.colW, h, p.focused))
}

// footer is the bottom line, width wide: the open prompt, the search state,
// or key hints, with the scroll position on the right.
func (p diffPane) footer(width int) string {
	var left string
	switch {
	case p.searching:
		left = " " + p.prompt.View()
	case p.query != "" && len(p.matches) == 0:
		left = " " + styleMinus.Render("no match: "+p.query) + keyHints("esc", "clear")
	case p.query != "":
		left = fmt.Sprintf(" /%s  [%d/%d]", p.query, p.cur+1, len(p.matches)) + keyHints("n/N", "next/prev", "esc", "clear")
	default:
		left = keyHints(append(p.hints, "/", "search", "gg/G", "top/bottom", "^d/^u", "page", "q", "quit")...)
	}
	return spread(width, left, styleHint.Render(fmt.Sprintf("%3.0f%% ", p.left.ScrollPercent()*100)))
}
