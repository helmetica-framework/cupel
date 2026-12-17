package tui

import (
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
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
	molten = [...]string{"#FFF6C8", "#FFE27A", "#FFC940", "#FFA62B", "#FF861A", "#F2620A"}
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
		word := lipgloss.NewStyle().Width(wordmarkW).Foreground(lipgloss.Color(molten[i])).Render(w)
		rows = append(rows, styleAsh.Render(rimL[i])+word+styleAsh.Render(rimR[i]))
	}
	return strings.Join(append(rows, styleAsh.Render(cupelBase)), "\n")
}

// Home form layout: each field is a bordered box (boxChrome columns of border
// and padding, plus the input's cursor cell) holding labelW columns of label,
// then an input that grows with
// the longest value between minInputW (the box is as wide as the logo) and
// maxInputW.
const (
	labelW    = 6
	boxChrome = 5
	minInputW = 2 + wordmarkW + 2 - labelW - boxChrome
	maxInputW = 90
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
	styleFocus = lipgloss.NewStyle().Width(labelW).Bold(true).Foreground(lipgloss.Color("#FFA62B"))
	styleBox   = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color("#8A8178")).Padding(0, 1)
	styleBoxOn = styleBox.BorderForeground(lipgloss.Color("#FFA62B"))
	styleHint  = lipgloss.NewStyle().Faint(true)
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
}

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
	child         tea.Model
	width, height int
}

func newHomeModel(cfg Home) homeModel {
	m := homeModel{cfg: cfg, status: cfg.Status}
	placeholders := [fieldCount]string{"oci://… or ./chart or kind/name", "oci://… or ./chart or kind/name", "<resource>[.<group>]/<name>"}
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
	if m.cfg.Auto {
		return m.weighCmd()
	}
	return nil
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
		case "tab", "down":
			return m, m.setFocus((m.focus + 1) % fieldCount)
		case "shift+tab", "up":
			return m, m.setFocus((m.focus + fieldCount - 1) % fieldCount)
		case "enter":
			return m.submit()
		}
	}

	var cmd tea.Cmd
	m.inputs[m.focus], cmd = m.inputs[m.focus].Update(msg)
	m.fitInputs()
	return m, cmd
}

// fitInputs sizes all inputs to the longest value, within bounds and the
// terminal, so the form hugs its content and centres under the logo instead
// of trailing empty columns.
func (m *homeModel) fitInputs() {
	w := minInputW
	for _, in := range m.inputs {
		w = max(w, lipgloss.Width(in.Value())+1) // +1 for the cursor
	}
	w = min(w, maxInputW)
	if m.width > 0 {
		w = max(min(w, m.width-labelW-boxChrome), 1)
	}
	for i := range m.inputs {
		m.inputs[i].SetWidth(w)
	}
}

// capturesEsc reports whether screen wants esc for itself right now, such as
// to close an open search, instead of the home screen taking it to go back.
func capturesEsc(screen tea.Model) bool {
	c, ok := screen.(interface{ capturesEsc() bool })
	return ok && c.capturesEsc()
}

func (m *homeModel) setFocus(i int) tea.Cmd {
	m.inputs[m.focus].Blur()
	m.focus = i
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
	labels := [fieldCount]string{"A", "B", "claim"}
	field := func(i int) string {
		label, box := styleLabel, styleBox
		if i == m.focus {
			label, box = styleFocus, styleBoxOn
		}
		return box.Render(label.Render(labels[i]) + m.inputs[i].View())
	}

	// Every block is centred on its own: the logo rows and the field boxes
	// each share one width, so centring never shifts their lines apart.
	boxW := labelW + m.inputs[0].Width() + boxChrome
	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, lipgloss.JoinVertical(lipgloss.Center,
		renderLogo(),
		"",
		styleHint.Render("weigh one chart against another"),
		field(fieldA),
		field(fieldB),
		"",
		styleHint.Render("or leaf through a claim's revisions"),
		field(fieldClaim),
		"",
		lipgloss.NewStyle().Width(boxW).Align(lipgloss.Center).Render(m.status),
		"",
		styleHint.Render("enter open · tab next field · esc back/quit"),
	))
}

// RunHome starts the home screen and blocks until the user quits.
func RunHome(cfg Home) error {
	_, err := tea.NewProgram(newHomeModel(cfg)).Run()
	return err
}
