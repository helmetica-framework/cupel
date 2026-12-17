package tui

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"charm.land/bubbles/v2/cursor"
	tea "charm.land/bubbletea/v2"

	"github.com/helmetica-framework/cupel/pkg/diff"
	"github.com/helmetica-framework/cupel/pkg/revision"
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
	case "down":
		k = tea.KeyPressMsg{Code: tea.KeyDown}
	case "up":
		k = tea.KeyPressMsg{Code: tea.KeyUp}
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
	if got := m.View().Content; !strings.Contains(got, "find") {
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

func TestHomeClaimPickerFiltersAndOpensLedger(t *testing.T) {
	var opened string
	m := tea.Model(newHomeModel(Home{
		Claims: func() ([]revision.ClaimRef, error) {
			return []revision.ClaimRef{
				{Operand: "podinfo.bundles.io/api", Revisions: 3, Pending: 1},
				{Operand: "podinfo.bundles.io/web", Revisions: 2},
				{Operand: "redis.bundles.io/cache", Revisions: 1},
			}, nil
		},
		Ledger: func(c string) (tea.Model, error) {
			opened = c
			return nil, errors.New("stop")
		},
	}))
	m, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 50})
	m, _ = m.Update(m.Init()())

	m, _ = press(m, "tab")
	m, _ = press(m, "tab")
	if got := m.View().Content; !strings.Contains(got, "cache") || !strings.Contains(got, "1 pending") {
		t.Errorf("picker missing claims or pending count:\n%s", got)
	}

	for _, r := range "pod" {
		m, _ = press(m, string(r))
	}
	if got := m.View().Content; strings.Contains(got, "cache") {
		t.Errorf("typing pod should filter redis out:\n%s", got)
	}

	m, _ = press(m, "down")
	m, _ = press(m, "down")
	_, cmd := press(m, "enter")
	if cmd == nil {
		t.Fatal("enter on a picked claim should open its ledger")
	}
	cmd()
	if opened != "podinfo.bundles.io/web" {
		t.Errorf("opened %q, want podinfo.bundles.io/web", opened)
	}
}

func TestHomeClaimPickerFillsWeighField(t *testing.T) {
	m := tea.Model(newHomeModel(Home{
		Claims: func() ([]revision.ClaimRef, error) {
			return []revision.ClaimRef{{Operand: "podinfo.bundles.io/api", Revisions: 1}}, nil
		},
	}))
	m, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 50})
	m, _ = m.Update(m.Init()())
	m, _ = press(m, "tab") // to B
	for _, r := range "pod" {
		m, _ = press(m, string(r))
	}
	m, _ = press(m, "down")
	m, _ = press(m, "enter")
	if got := m.(homeModel).inputs[fieldB].Value(); got != "podinfo.bundles.io/api" {
		t.Errorf("B = %q, want the picked claim", got)
	}
}

// TestHomeArrowsDoNotWrap: with no suggestions to move into (claims still
// loading, no match, or a claim already filled in), down on the claim field
// must stay put, not wrap back up to A.
func TestHomeArrowsDoNotWrap(t *testing.T) {
	m := tea.Model(newHomeModel(Home{}))
	m, _ = press(m, "tab")
	m, _ = press(m, "tab")
	m, _ = press(m, "down")
	if f := m.(homeModel).focus; f != fieldClaim {
		t.Errorf("down on claim moved focus to %d, want it to stay on claim", f)
	}
	m, _ = press(m, "tab") // tab still wraps to A
	m, _ = press(m, "up")
	if f := m.(homeModel).focus; f != fieldA {
		t.Errorf("up on A moved focus to %d, want it to stay on A", f)
	}
}

// TestHomeDownPastLastSuggestionMovesOn: the list under A must not trap the
// cursor; down from its last entry continues to B.
func TestHomeDownPastLastSuggestionMovesOn(t *testing.T) {
	m := tea.Model(newHomeModel(Home{
		Claims: func() ([]revision.ClaimRef, error) {
			return []revision.ClaimRef{{Operand: "a.x/one"}, {Operand: "b.x/two"}}, nil
		},
	}))
	m, _ = m.Update(m.Init()())
	m, _ = press(m, "x")
	for range 3 { // two entries, then on to B
		m, _ = press(m, "down")
	}
	if f := m.(homeModel).focus; f != fieldB {
		t.Errorf("focus = %d after walking past the list, want B", f)
	}
}

// TestHomeBlinkKeepsPick: cursor blink messages arrive between key presses;
// they must not reset the highlighted suggestion.
func TestHomeBlinkKeepsPick(t *testing.T) {
	m := tea.Model(newHomeModel(Home{
		Claims: func() ([]revision.ClaimRef, error) {
			return []revision.ClaimRef{{Operand: "a.x/one"}, {Operand: "b.x/two"}}, nil
		},
	}))
	m, _ = m.Update(m.Init()())
	m, _ = press(m, "x")
	m, _ = press(m, "down")
	m, _ = m.Update(cursor.BlinkMsg{})
	if p := m.(homeModel).pick; p != 0 {
		t.Errorf("pick = %d after a blink, want 0", p)
	}
}

// TestHomeClaimsPaneScrollsAllClaims: the claims pane lists every claim,
// pending ones first, and scrolls to keep the highlighted one in view.
func TestHomeClaimsPaneScrollsAllClaims(t *testing.T) {
	var refs []revision.ClaimRef
	for i := range 40 {
		refs = append(refs, revision.ClaimRef{Operand: fmt.Sprintf("app.x/c%02d", i), Revisions: 1})
	}
	refs[30].Pending = 1
	var opened string
	m := tea.Model(newHomeModel(Home{
		Claims: func() ([]revision.ClaimRef, error) { return refs, nil },
		Ledger: func(c string) (tea.Model, error) { opened = c; return nil, errors.New("stop") },
	}))
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m, _ = m.Update(m.Init()())
	m, _ = press(m, "tab")
	m, _ = press(m, "tab")

	if got := m.View().Content; !strings.Contains(got, "▸ c30") || !strings.Contains(got, "claims 40/40") {
		t.Errorf("pending claim not first, or count missing:\n%s", got)
	}
	for range 20 {
		m, _ = press(m, "down")
	}
	if got := m.View().Content; !strings.Contains(got, "▸ c19") {
		t.Errorf("list did not scroll to the 21st claim:\n%s", got)
	}
	_, cmd := press(m, "enter")
	cmd()
	if opened != "app.x/c19" {
		t.Errorf("opened %q, want app.x/c19", opened)
	}
}
