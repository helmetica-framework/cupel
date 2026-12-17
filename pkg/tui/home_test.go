package tui

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/helmetica-framework/cupel/pkg/diff"
)

func press(m tea.Model, key string) (tea.Model, tea.Cmd) {
	k := tea.KeyPressMsg{Text: key}
	switch key {
	case "enter":
		k = tea.KeyPressMsg{Code: tea.KeyEnter}
	case "tab":
		k = tea.KeyPressMsg{Code: tea.KeyTab}
	case "esc":
		k = tea.KeyPressMsg{Code: tea.KeyEscape}
	}
	return m.Update(k)
}

// TestHomeWeighOpensDiffAndEscReturns walks the whole loop: enter weighs the
// prefilled operands, the built screen takes over, esc comes back home.
func TestHomeWeighOpensDiffAndEscReturns(t *testing.T) {
	var gotA, gotB string
	m := tea.Model(newHomeModel(Home{
		A: "oci://r/c:1.0.0", B: ".",
		Weigh: func(a, b string) (tea.Model, error) {
			gotA, gotB = a, b
			return New(a, b, diff.Result{}), nil
		},
	}))
	m, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 40})

	m, cmd := press(m, "enter")
	if cmd == nil {
		t.Fatal("enter returned no command")
	}
	m, _ = m.Update(cmd())
	if gotA != "oci://r/c:1.0.0" || gotB != "." {
		t.Errorf("Weigh(%q, %q), want the prefilled operands", gotA, gotB)
	}
	if got := m.View().Content; !strings.Contains(got, "charts are identical") {
		t.Errorf("diff screen not shown, got:\n%s", got)
	}

	m, _ = press(m, "esc")
	if got := m.View().Content; !strings.Contains(got, "weigh one chart against another") {
		t.Errorf("esc did not return home, got:\n%s", got)
	}
}

func TestHomeAutoWeighsOnInit(t *testing.T) {
	called := false
	m := newHomeModel(Home{A: "a", B: "b", Auto: true, Weigh: func(a, b string) (tea.Model, error) {
		called = true
		return New(a, b, diff.Result{}), nil
	}})
	m.Init()()
	if !called {
		t.Error("Auto did not weigh on Init")
	}
}

func TestHomeShowsError(t *testing.T) {
	m := tea.Model(newHomeModel(Home{A: "a", B: "b", Weigh: func(string, string) (tea.Model, error) {
		return nil, errors.New("boom")
	}}))
	m, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	m, cmd := press(m, "enter")
	m, _ = m.Update(cmd())
	if got := m.View().Content; !strings.Contains(got, "boom") {
		t.Errorf("error not shown, got:\n%s", got)
	}
}

func TestHomeClaimFieldOpensLedger(t *testing.T) {
	var got string
	m := tea.Model(newHomeModel(Home{Ledger: func(c string) (tea.Model, error) {
		got = c
		return nil, errors.New("stop")
	}}))
	m, _ = press(m, "tab")
	m, _ = press(m, "tab")
	for _, r := range "instance/x" {
		m, _ = press(m, string(r))
	}
	_, cmd := press(m, "enter")
	if cmd == nil {
		t.Fatal("enter returned no command")
	}
	cmd()
	if got != "instance/x" {
		t.Errorf("Ledger(%q), want instance/x", got)
	}
}

func TestHomeRequiresBothOperands(t *testing.T) {
	m := tea.Model(newHomeModel(Home{A: "a"}))
	m, cmd := press(m, "enter")
	if cmd != nil {
		t.Error("enter with empty B should not weigh")
	}
	if !strings.Contains(m.(homeModel).status, "both") {
		t.Errorf("status = %q", m.(homeModel).status)
	}
}
