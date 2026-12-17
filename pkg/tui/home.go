package tui

import (
	"fmt"
	"image/color"
	"sort"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/helmetica-framework/cupel/pkg/revision"
)

// The home screen banner: the wordmark as molten metal resting in a cupel,
// the porous dish an assayer weighs precious metal in. Each wordmark row gets
// its own shade, white-hot on top cooling to orange.
var (
	wordmark = [...]string{
		" ██████╗██╗   ██╗██████╗ ███████╗██╗",
		"██╔════╝██║   ██║██╔══██╗██╔════╝██║",
		"██║     ██║   ██║██████╔╝█████╗  ██║",
		"██║     ██║   ██║██╔═══╝ ██╔══╝  ██║",
		"╚██████╗╚██████╔╝██║     ███████╗███████╗",
		" ╚═════╝ ╚═════╝ ╚═╝     ╚══════╝╚══════╝",
	}
	molten = [...]color.Color{lipgloss.Color("#FFF6C8"), lipgloss.Color("#FFE27A"), lipgloss.Color("#FFC940"), colorMolten, lipgloss.Color("#FF861A"), lipgloss.Color("#F2620A")}
	// A cupel is a shallow dish: its rim only rises beside the two bottom
	// rows, the only ones the wordmark fills edge to edge, so the bowl sits
	// centred under the letters.
	rimL = [...]string{"  ", "  ", "  ", "  ", "▄ ", "█ "}
	rimR = [...]string{"  ", "  ", "  ", "  ", " ▄", " █"}
)

const (
	wordmarkW = 41
	cupelBase = "▀▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▀"
)

var styleAsh = lipgloss.NewStyle().Foreground(lipgloss.Color("#8A8178"))

// renderLogo draws the banner row by row: rim, molten wordmark row, rim.
func renderLogo() string {
	rows := make([]string, 0, len(wordmark)+1)
	for i, w := range wordmark {
		word := lipgloss.NewStyle().Width(wordmarkW).Foreground(molten[i]).Render(w)
		rows = append(rows, styleAsh.Render(rimL[i])+word+styleAsh.Render(rimR[i]))
	}
	return strings.Join(append(rows, styleAsh.Render(cupelBase)), "\n")
}

// Home layout: two framed panes under the logo, weigh (A and B) beside claims
// (a filter over the cluster's claims). Each pane row is a space, labelW
// columns of label, the input and its cursor cell, and a space (rowChrome).
// The weigh inputs grow with the longest value between minInputW and
// maxInputW; the claims pane is claimsW wide. Both are paneH rows tall.
const (
	labelW    = 6
	rowChrome = 3
	minInputW = 34
	maxInputW = 90
	claimsW   = 44
	paneH     = 8
	maxPicks  = paneH - 3 // claim suggestions shown under A and B
)

// Field indexes into homeModel.inputs, in focus order.
const (
	fieldA = iota
	fieldB
	fieldClaim
	fieldCount
)

var (
	styleLabel = lipgloss.NewStyle().Width(labelW).Faint(true)
	styleFocus = lipgloss.NewStyle().Width(labelW).Bold(true).Foreground(colorMolten)
)

// Home configures the home screen. Weigh and Ledger build the screen to open
// for the given operands; they run off the UI goroutine and may be slow
// (cluster lookups, chart pulls).
type Home struct {
	A, B   string // prefilled weigh operands
	Status string // message shown under the inputs at start, such as an error
	// Auto weighs A against B as soon as the app opens, so a reagent lands
	// straight on its diff; esc still leads home.
	Auto   bool
	Weigh  func(a, b string) (tea.Model, error)
	Ledger func(claim string) (tea.Model, error)
	// Claims lists the cluster's claims to pick from; nil or an error (no
	// cluster) just means no suggestions.
	Claims func() ([]revision.ClaimRef, error)
}

// claimsMsg carries the claims Home.Claims found.
type claimsMsg []revision.ClaimRef

// openedMsg carries the screen a Weigh or Ledger call built, or its error.
type openedMsg struct {
	screen tea.Model
	err    error
}

// homeModel is the root model: the home screen's inputs, or the diff/ledger
// screen opened from them while child is set.
type homeModel struct {
	cfg           Home
	inputs        [fieldCount]textinput.Model
	focus         int
	status        string
	busy          bool
	claims        []revision.ClaimRef
	claimsLoaded  bool
	pick          int // highlighted suggestion; -1 for none, as under A and B while typing
	child         tea.Model
	width, height int
}

func newHomeModel(cfg Home) homeModel {
	m := homeModel{cfg: cfg, status: cfg.Status, pick: -1}
	placeholders := [fieldCount]string{"oci://… or ./chart or kind/name", "oci://… or ./chart or kind/name", "type to filter, or kind/name"}
	values := [fieldCount]string{cfg.A, cfg.B, ""}
	for i := range m.inputs {
		m.inputs[i] = textinput.New()
		m.inputs[i].Prompt = ""
		m.inputs[i].Placeholder = placeholders[i]
		m.inputs[i].SetValue(values[i])
	}
	m.inputs[fieldA].Focus()
	m.fitInputs()

	if cfg.Auto {
		m.busy, m.status = true, "weighing…"
	}
	return m
}

func (m homeModel) weighCmd() tea.Cmd {
	a, b, weigh := m.inputs[fieldA].Value(), m.inputs[fieldB].Value(), m.cfg.Weigh
	return func() tea.Msg {
		s, err := weigh(a, b)
		return openedMsg{screen: s, err: err}
	}
}

func (m homeModel) ledgerCmd() tea.Cmd {
	claim, ledger := m.inputs[fieldClaim].Value(), m.cfg.Ledger
	return func() tea.Msg {
		s, err := ledger(claim)
		return openedMsg{screen: s, err: err}
	}
}

func (m homeModel) Init() tea.Cmd {
	var cmds []tea.Cmd
	if m.cfg.Auto {
		cmds = append(cmds, m.weighCmd())
	}
	if list := m.cfg.Claims; list != nil {
		cmds = append(cmds, func() tea.Msg {
			claims, _ := list() // ponytail: no cluster just means no suggestions
			return claimsMsg(claims)
		})
	}
	return tea.Batch(cmds...)
}

// suggestions are the claims matching the focused field's text: all of them
// in the claims pane, at most maxPicks under A and B, where none show before
// the user types (the claims pane already lists them) or once the field holds
// a claim exactly.
func (m homeModel) suggestions() []revision.ClaimRef { return m.matches(m.focus) }

func (m homeModel) matches(field int) []revision.ClaimRef {
	q := strings.ToLower(strings.TrimSpace(m.inputs[field].Value()))
	if q == "" && field != fieldClaim {
		return nil
	}
	var out []revision.ClaimRef
	for _, c := range m.claims {
		if c.Operand == q && field != fieldClaim {
			return nil
		}
		if strings.Contains(strings.ToLower(c.Operand), q) && (field == fieldClaim || len(out) < maxPicks) {
			out = append(out, c)
		}
	}
	return out
}

// resetPick highlights the first claim in the claims pane, where enter opens
// the highlighted one, and nothing under A and B, where enter weighs.
func (m *homeModel) resetPick() {
	m.pick = -1
	if m.focus == fieldClaim {
		m.pick = 0
	}
}

// accept fills the highlighted suggestion in. On the claim field it opens the
// ledger right away; on A it moves on to B.
func (m homeModel) accept(c revision.ClaimRef) (tea.Model, tea.Cmd) {
	m.inputs[m.focus].SetValue(c.Operand)
	m.pick = -1
	m.fitInputs()
	// Re-place the cursor after the resize so the input recomputes its
	// scroll and shows the value from its start.
	m.inputs[m.focus].CursorStart()
	m.inputs[m.focus].CursorEnd()
	switch m.focus {
	case fieldClaim:
		return m.submit()
	case fieldA:
		return m, m.setFocus(fieldB)
	}
	return m, nil
}

func (m homeModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if size, ok := msg.(tea.WindowSizeMsg); ok {
		m.width, m.height = size.Width, size.Height
		m.fitInputs()
	}

	if m.child != nil {
		if key, ok := msg.(tea.KeyPressMsg); ok && key.String() == "esc" && !capturesEsc(m.child) {
			m.child = nil
			return m, nil
		}
		var cmd tea.Cmd
		m.child, cmd = m.child.Update(msg)
		return m, cmd
	}

	switch msg := msg.(type) {
	case claimsMsg:
		// Claims waiting on approval first: those are the ones to look at.
		m.claims, m.claimsLoaded = msg, true
		sort.SliceStable(m.claims, func(i, j int) bool { return m.claims[i].Pending > 0 && m.claims[j].Pending == 0 })
		return m, nil

	case openedMsg:
		m.busy = false
		if msg.err != nil {
			m.status = msg.err.Error()
			return m, nil
		}
		m.status = ""
		// The child has never seen a size; hand it the current one so it
		// lays out before its first paint.
		child, sizeCmd := msg.screen.Update(tea.WindowSizeMsg{Width: m.width, Height: m.height})
		m.child = child
		return m, tea.Batch(msg.screen.Init(), sizeCmd)

	case tea.KeyPressMsg:
		switch msg.String() {
		case "ctrl+c", "esc":
			return m, tea.Quit
		// Arrows walk the suggestions, then on to the next field, but never
		// wrap: a down on the last field must not land back on A. Only
		// tab/shift+tab cycle round.
		case "down":
			if n := len(m.suggestions()); m.pick < n-1 && !m.busy {
				m.pick++
				return m, nil
			}
			if m.focus == fieldCount-1 {
				return m, nil
			}
			return m, m.setFocus(m.focus + 1)
		case "up":
			if m.pick > 0 || (m.pick == 0 && m.focus != fieldClaim) {
				m.pick--
				return m, nil
			}
			if m.focus == 0 {
				return m, nil
			}
			return m, m.setFocus(m.focus - 1)
		case "tab":
			return m, m.setFocus((m.focus + 1) % fieldCount)
		case "shift+tab":
			return m, m.setFocus((m.focus + fieldCount - 1) % fieldCount)
		case "enter":
			if picks := m.suggestions(); m.pick >= 0 && m.pick < len(picks) {
				return m.accept(picks[m.pick])
			}
			return m.submit()
		}
	}

	before := m.inputs[m.focus].Value()
	var cmd tea.Cmd
	m.inputs[m.focus], cmd = m.inputs[m.focus].Update(msg)
	// Only an edit refilters the list; cursor blinks and other messages pass
	// through here too and must keep the highlighted pick.
	if m.inputs[m.focus].Value() != before {
		m.resetPick()
		m.fitInputs()
	}
	return m, cmd
}

// fitInputs sizes all inputs to the longest value, within bounds and the
// terminal, so the form hugs its content and centres under the logo instead
// of trailing empty columns.
func (m *homeModel) fitInputs() {
	w := minInputW
	for _, in := range m.inputs[:fieldClaim] {
		w = max(w, lipgloss.Width(in.Value())+1) // +1 for the cursor
	}
	w = min(w, maxInputW)
	if m.width > 0 {
		w = max(min(w, m.width-labelW-rowChrome-frameChrome), 1)
	}
	m.inputs[fieldA].SetWidth(w)
	m.inputs[fieldB].SetWidth(w)
	m.inputs[fieldClaim].SetWidth(claimsW - labelW - rowChrome)
}

// escCapturer is a screen that sometimes wants esc for itself, such as to
// close an open search, instead of the home screen taking it to go back.
type escCapturer interface{ capturesEsc() bool }

// Every screen home opens must implement escCapturer; these fail the build
// instead of esc silently leaving a search.
var (
	_ escCapturer = Model{}
	_ escCapturer = revModel{}
)

// capturesEsc reports whether screen wants esc for itself right now.
func capturesEsc(screen tea.Model) bool {
	c, ok := screen.(escCapturer)
	return ok && c.capturesEsc()
}

func (m *homeModel) setFocus(i int) tea.Cmd {
	m.inputs[m.focus].Blur()
	m.focus = i
	m.resetPick()
	return m.inputs[i].Focus()
}

// submit opens the claim's ledger from the claim field, otherwise weighs A
// against B; it ignores enter while a screen is still being built.
func (m homeModel) submit() (tea.Model, tea.Cmd) {
	if m.busy {
		return m, nil
	}

	if m.focus == fieldClaim {
		if strings.TrimSpace(m.inputs[fieldClaim].Value()) == "" {
			m.status = "enter a claim, e.g. instance/my-app"
			return m, nil
		}
		m.busy, m.status = true, "loading ledger…"
		return m, m.ledgerCmd()
	}

	if strings.TrimSpace(m.inputs[fieldA].Value()) == "" || strings.TrimSpace(m.inputs[fieldB].Value()) == "" {
		m.status = "enter both A and B"
		return m, nil
	}
	m.busy, m.status = true, "weighing…"
	return m, m.weighCmd()
}

func (m homeModel) View() tea.View {
	if m.child != nil {
		return m.child.View()
	}
	v := tea.NewView(m.content())
	v.AltScreen = true
	return v
}

func (m homeModel) content() string {
	field := func(i int, label string) string {
		style := styleLabel
		if i == m.focus {
			style = styleFocus
		}
		return " " + style.Render(label) + m.inputs[i].View()
	}

	// weigh: A and B, with the claims matching the focused one under them.
	weighW := labelW + m.inputs[fieldA].Width() + rowChrome
	weigh := []string{field(fieldA, "A"), field(fieldB, "B"), ""}
	if m.focus != fieldClaim && !m.busy {
		weigh = append(weigh, m.claimRows(m.suggestions(), weighW, 0, m.pick)...)
	}

	// claims: a filter over every claim, the list scrolled to keep the
	// highlighted one in view.
	claims := []string{field(fieldClaim, "find"), ""}
	matches := m.matches(fieldClaim)
	rows := paneH - len(claims)
	switch {
	case !m.claimsLoaded && m.cfg.Claims != nil:
		claims = append(claims, styleHint.Render(" looking for claims…"))
	case len(m.claims) == 0:
		claims = append(claims, styleHint.Render(" no claims found; type one in"))
	case len(matches) == 0:
		claims = append(claims, styleHint.Render(" no match; enter opens it as typed"))
	case m.focus == fieldClaim:
		claims = append(claims, m.claimRows(matches, claimsW, max(0, m.pick-rows+1), m.pick)...)
	default:
		claims = append(claims, m.claimRows(matches, claimsW, 0, -1)...)
	}
	claimsTitle := "claims"
	if m.claimsLoaded && len(m.claims) > 0 {
		claimsTitle = fmt.Sprintf("claims %d/%d", len(matches), len(m.claims))
	}

	left := frame("weigh", strings.Join(weigh, "\n"), weighW, paneH, m.focus != fieldClaim)
	right := frame(claimsTitle, strings.Join(claims, "\n"), claimsW, paneH, m.focus == fieldClaim)
	panes := lipgloss.JoinHorizontal(lipgloss.Top, left, " ", right)
	if lipgloss.Width(panes) > m.width && m.width > 0 {
		panes = lipgloss.JoinVertical(lipgloss.Left, left, right)
	}

	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, lipgloss.JoinVertical(lipgloss.Center,
		renderLogo(),
		"",
		panes,
		"",
		lipgloss.NewStyle().Width(lipgloss.Width(panes)).Align(lipgloss.Center).Render(m.status),
		"",
		keyHints("tab", "switch", "↑↓", "pick", "enter", "open", "esc", "back/quit"),
	))
}

// claimRows renders claims from offset on, w wide: each claim's name and
// kind with its pending approvals, the one at index pick marked.
func (m homeModel) claimRows(claims []revision.ClaimRef, w, offset, pick int) []string {
	var rows []string
	for i, c := range claims[min(offset, len(claims)):] {
		i += offset
		plural := "s"
		if c.Revisions == 1 {
			plural = ""
		}
		meta := styleHint.Render(fmt.Sprintf("%d revision%s", c.Revisions, plural))
		if c.Pending > 0 {
			meta = styleMinus.Render(fmt.Sprintf("%d pending", c.Pending))
		}
		// Show the claim's name with its kind; the full operand is what
		// picking fills in.
		kindGroup, name, _ := strings.Cut(c.Operand, "/")
		kind, _, _ := strings.Cut(kindGroup, ".")
		label := "  " + name
		if i == pick {
			label = styleKey.Render("▸ " + name)
		}
		rows = append(rows, spread(w, " "+label+"  "+styleHint.Render(kind), meta+" "))
	}
	return rows
}

// RunHome starts the home screen and blocks until the user quits.
func RunHome(cfg Home) error {
	_, err := tea.NewProgram(newHomeModel(cfg)).Run()
	return err
}
