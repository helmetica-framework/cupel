package tui

import (
	"fmt"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/helmetica-framework/cupel/pkg/diff"
)

// keys feeds each key to the pane the way a screen would: pane first, the
// rest scrolls.
func keys(p *diffPane, ks ...string) {
	for _, k := range ks {
		msg := tea.KeyPressMsg{Text: k, Code: []rune(k)[0]}
		switch k {
		case "enter":
			msg = tea.KeyPressMsg{Code: tea.KeyEnter}
		case "esc":
			msg = tea.KeyPressMsg{Code: tea.KeyEscape}
		}
		if _, ok := p.handleKey(msg); !ok {
			p.scroll(msg)
		}
	}
}

func TestDiffPaneVimKeys(t *testing.T) {
	rows := make([]diff.Row, 100)
	for i := range rows {
		rows[i] = diff.Row{Left: diff.Cell{Text: fmt.Sprintf("line %d", i)}, Right: diff.Cell{Text: fmt.Sprintf("line %d", i)}}
	}
	rows[40].Right.Text = "image: Needle"
	rows[80].Left.Text = "needle again"

	p := newDiffPane()
	p.resize(30, 10)
	p.setRows(rows)

	keys(&p, "G")
	if p.left.YOffset() != 90 || p.right.YOffset() != 90 {
		t.Fatalf("G: offsets %d/%d, want 90", p.left.YOffset(), p.right.YOffset())
	}
	keys(&p, "g", "g")
	if p.left.YOffset() != 0 || p.right.YOffset() != 0 {
		t.Fatalf("gg: offsets %d/%d, want 0", p.left.YOffset(), p.right.YOffset())
	}

	keys(&p, "/", "n", "e", "e", "d", "l", "e", "enter")
	if p.query != "needle" || len(p.matches) != 2 || p.matches[p.cur] != 40 {
		t.Fatalf("search: query %q matches %v cur %d", p.query, p.matches, p.cur)
	}
	if top := p.left.YOffset(); 40 < top || 40 >= top+10 || p.right.YOffset() != top {
		t.Errorf("match row 40 not in view, offsets %d/%d", top, p.right.YOffset())
	}

	keys(&p, "n")
	if p.matches[p.cur] != 80 {
		t.Errorf("n: at row %d, want 80", p.matches[p.cur])
	}
	keys(&p, "N")
	if p.matches[p.cur] != 40 {
		t.Errorf("N: at row %d, want 40", p.matches[p.cur])
	}

	if !p.capturesEsc() {
		t.Error("active search should capture esc")
	}
	keys(&p, "esc")
	if p.query != "" || p.capturesEsc() {
		t.Error("esc should clear the search and release esc")
	}
}
