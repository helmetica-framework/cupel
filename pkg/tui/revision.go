package tui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/helmetica-framework/cupel/pkg/diff"
	"github.com/helmetica-framework/cupel/pkg/oci"
	"github.com/helmetica-framework/cupel/pkg/revision"
	"github.com/helmetica-framework/cupel/pkg/source"
)

// listColMax caps the revision-list column width, frame included. It is wide
// enough to show a full "approved at: 2006-01-02 15:04" status line without
// truncation.
const listColMax = 34 + frameChrome

// listWidth is the revision list's width, frame included, in a terminal width
// columns wide. Update sizes the diff from it and revContent draws the list
// with it, so both must agree.
func listWidth(width int) int { return min(listColMax, width/3) }

// revDiffMsg carries the outcome of an asynchronous revision render+diff back
// to Update, keyed by revision name so Update can cache it and decide whether
// it is still the selected revision.
type revDiffMsg struct {
	name   string
	result diff.Result
	err    error
}

// approveMsg carries the outcome of an asynchronous approval write back to
// Update; the revision's in-memory state flips only when err is nil.
type approveMsg struct {
	name string
	t    time.Time
	err  error
}

// revModel is the Bubble Tea model for the revision-diff view: a list of
// revisions on the left and the deployed-vs-selected-revision side-by-side diff on
// the right. Diffs are rendered lazily on selection and cached.
type revModel struct {
	claim    revision.Claim
	revs     []revision.Revision
	puller   oci.Puller
	engine   diff.Engine
	selected int
	loading  bool
	err      error
	now      time.Time // model clock; drives approval status and stamps approvals
	// approve writes an approval to the backing store (the cluster); the `a`
	// key fires it as a tea.Cmd and the resulting approveMsg applies the
	// outcome, so the view never shows an approval the server didn't accept.
	approve func(name string, t time.Time) error

	diffCache map[string]diff.Result // rendered diffs, by revision name

	pane          diffPane
	width, height int
	// diffFocused routes j/k/arrows to scrolling the diff instead of picking
	// a revision; tab toggles it.
	diffFocused bool
}

// Footer key hints for each focus.
var (
	listHints = []string{"j/k", "revision", "tab", "diff", "a", "approve"}
	diffHints = []string{"j/k", "scroll", "tab", "revisions"}
)

// toggleFocus switches the keys between the revision list and the diff.
func (m *revModel) toggleFocus() {
	m.diffFocused = !m.diffFocused
	m.pane.focused = m.diffFocused
	m.pane.hints = listHints
	if m.diffFocused {
		m.pane.hints = diffHints
	}
}

// newRevModel creates a revModel for the given claim base and revisions. The
// puller is wrapped in a caching puller so charts shared across the claim and
// its revisions (same oci:version) are pulled once, even across the tea.Cmd
// goroutines that render each revision.
func newRevModel(claim revision.Claim, revs []revision.Revision, puller oci.Puller, engine diff.Engine, approve func(name string, t time.Time) error) revModel {
	return revModel{
		claim:     claim,
		revs:      revs,
		puller:    oci.NewCachingPuller(puller),
		engine:    engine,
		approve:   approve,
		selected:  0,
		diffCache: map[string]diff.Result{},
		pane:      newDiffPane(listHints...),
		now:       time.Now(),
		// Init immediately renders revision 0, so start in the loading state to
		// show the placeholder until that first diff arrives.
		loading: len(revs) > 0,
	}
}

// statusLine renders a revision's approval status line: the text colored by
// state, plus the "(a) approve" affordance when a selected revision is
// unapproved. The caller adds indentation.
func statusLine(state approvalState, text string, selected bool) string {
	if state == approvalNone && selected {
		return styleUnapproved.Render(text + " (a) approve")
	} else if state == approvalNone {
		return styleUnapproved.Render(text)
	}

	if state == approvalApproved {
		return styleApproved.Render(text)
	}

	return styleFuture.Render(text)
}

// deployed returns the revision chrysopoeia deploys: the one with the newest
// approvedAt (a future timestamp counts, as it does in chrysopoeia's
// sortByApprovalNewestFirst), or nil when none is approved yet.
func deployed(revs []revision.Revision) *revision.Revision {
	var newest *revision.Revision
	for i := range revs {
		if at := revs[i].ApprovedAt; at != nil && (newest == nil || at.After(*newest.ApprovedAt)) {
			newest = &revs[i]
		}
	}
	return newest
}

// diffSides orders the deployed revision and the selected one into before and
// after. A pending revision is what approving would change, so it goes after
// the deployed one; an approved revision that has since been superseded came
// first, so it goes before. A nil before means nothing is deployed yet.
func diffSides(deployed *revision.Revision, rev revision.Revision) (before *revision.Revision, after revision.Revision) {
	if deployed != nil && rev.ApprovedAt != nil && rev.Name != deployed.Name {
		return &rev, *deployed
	}
	return deployed, rev
}

// revisionDiff renders two revisions through the source abstraction and diffs
// base (before) against rev (after); a nil base
// (nothing approved yet) diffs against an empty manifest. puller is the
// model's caching puller, so shared charts are pulled once; it is safe to run
// inside a tea.Cmd goroutine.
func revisionDiff(puller oci.Puller, engine diff.Engine, base *revision.Revision, rev revision.Revision) (diff.Result, error) {
	before := diff.Rendered{Ref: "nothing deployed"}
	if base != nil {
		man, label, err := source.Revision(*base).Render(puller)
		if err != nil {
			return diff.Result{}, fmt.Errorf("revision %s: %w", base.Name, err)
		}
		before = diff.Rendered{Ref: label, Manifest: man}
	}

	revMan, revLabel, err := source.Revision(rev).Render(puller)
	if err != nil {
		return diff.Result{}, fmt.Errorf("revision %s: %w", rev.Name, err)
	}

	return engine.Diff(before, diff.Rendered{
		Ref:      revLabel,
		Manifest: revMan,
	})
}

// selectCmd returns the command that computes the diff for the revision at
// index, or nil if it is already cached (the caller renders the cached result
// directly). The returned command captures everything it needs by value, so it
// never touches model state from its goroutine; Update caches the result when
// the resulting revDiffMsg arrives.
func (m revModel) selectCmd(index int) tea.Cmd {
	rev := m.revs[index]
	if _, ok := m.diffCache[rev.Name]; ok {
		return nil
	}

	puller, engine := m.puller, m.engine
	base, after := diffSides(deployed(m.revs), rev)
	if base != nil {
		b := *base // copy: the goroutine must not read model state
		base = &b
	}
	return func() tea.Msg {
		res, err := revisionDiff(puller, engine, base, after)
		return revDiffMsg{name: rev.Name, result: res, err: err}
	}
}

// Init auto-selects the first revision so its diff renders as the view opens,
// or does nothing when there are no revisions.
func (m revModel) Init() tea.Cmd {
	if len(m.revs) == 0 {
		return nil
	}
	return m.selectCmd(0)
}

// applySelection moves the selection to index and returns the command that
// renders it, or nil when the result is already cached (repainted immediately)
// or when index is out of range or unchanged. An out-of-range index (list
// boundary) or a no-op reselection does nothing, avoiding a duplicate render.
func (m *revModel) applySelection(index int) tea.Cmd {
	if index < 0 || index >= len(m.revs) || index == m.selected {
		return nil
	}
	m.selected = index

	if cmd := m.selectCmd(index); cmd != nil {
		m.loading = true
		return cmd
	}
	// Already cached: repaint now and clear any prior revision's error.
	m.loading = false
	m.err = nil
	m.repaintSelected()
	return nil
}

// repaintSelected refills the diff columns from the selected revision's cached
// result, if one exists and the viewports are sized.
func (m *revModel) repaintSelected() {
	if len(m.revs) == 0 {
		return
	}
	if cached, ok := m.diffCache[m.revs[m.selected].Name]; ok {
		m.pane.setRows(cached.Rows)
	}
}

// Update handles resize, key navigation over the revision list, and incoming
// revDiffMsg/approveMsg results. Selecting a revision renders it (or repaints
// from cache); scroll keys drive both diff viewports in lockstep; `a` fires
// the approve callback for the selected unapproved revision, and the view
// flips only when the resulting approveMsg confirms the write.
func (m revModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		listW := listWidth(msg.Width)
		m.pane.resize(max((msg.Width-listW-2)/2-frameChrome, 1), max(msg.Height-headerHeight-footerHeight-frameChrome, 1))
		m.repaintSelected()
		return m, nil

	case tea.KeyPressMsg:
		if cmd, ok := m.pane.handleKey(msg); ok {
			return m, cmd
		}
		switch msg.String() {
		case "q", "esc", "ctrl+c":
			return m, tea.Quit
		case "tab":
			m.toggleFocus()
			return m, nil
		case "up", "k":
			if m.diffFocused {
				return m, m.pane.scroll(msg)
			}
			return m, (&m).applySelection(m.selected - 1)
		case "down", "j":
			if m.diffFocused {
				return m, m.pane.scroll(msg)
			}
			return m, (&m).applySelection(m.selected + 1)
		case "a":
			if len(m.revs) > 0 {
				if state, _ := approval(m.revs[m.selected], m.now); state == approvalNone {
					rev, now, approve := m.revs[m.selected], m.now, m.approve

					return m, func() tea.Msg {
						return approveMsg{name: rev.Name, t: now, err: approve(rev.Name, now)}
					}
				}
			}
			return m, nil
		default:
			return m, m.pane.scroll(msg)
		}

	case approveMsg:
		if msg.err != nil {
			m.err = msg.err
			return m, nil
		}

		for i := range m.revs {
			if m.revs[i].Name == msg.name {
				at := msg.t
				m.revs[i].ApprovedAt = &at
			}
		}

		// The deployed base moved, so every cached diff is stale.
		clear(m.diffCache)
		m.loading = true
		return m, m.selectCmd(m.selected)

	case revDiffMsg:
		m.diffCache[msg.name] = msg.result
		// Repaint only when this diff is for the currently selected revision.
		if len(m.revs) > 0 && msg.name == m.revs[m.selected].Name {
			m.err = msg.err
			m.loading = false
			if msg.err == nil {
				m.repaintSelected()
			}
		}
		return m, nil
	}

	return m, nil
}

// View renders the model as an alt-screen Bubble Tea view.
func (m revModel) View() tea.View {
	v := tea.NewView(m.revContent())
	v.AltScreen = true
	return v
}

// revContent builds the screen text: the revision list column (two lines per
// revision — name plus a color-coded approval status line), a header with the
// claim ref, selected revision, and change counts, and the diff area (a
// "rendering…" or error placeholder, otherwise the two viewports).
func (m revModel) revContent() string {
	if !m.pane.ready {
		return "initializing…"
	}

	listW := listWidth(m.width) - frameChrome
	h := m.pane.left.Height()

	// Build the revision list column.
	var listLines []string
	for i, rev := range m.revs {
		prefix := "  "
		if i == m.selected {
			prefix = "▸ "
		}
		line := ansi.Truncate(prefix+rev.Name, listW, "…")
		if i != m.selected {
			line = lipgloss.NewStyle().Faint(true).Render(line)
		}
		state, text := approval(rev, m.now)
		// Truncate to the column so a long status line can't widen the list
		// column past its budget and shove the diff panes off-screen.
		status := ansi.Truncate("    "+statusLine(state, text, i == m.selected), listW, "…")
		listLines = append(listLines, line, status)
	}
	selName := ""
	var added, removed int
	if len(m.revs) > 0 {
		selName = m.revs[m.selected].Name
		if cached, ok := m.diffCache[selName]; ok {
			added, removed = cached.Counts()
		}
	}
	header := titleBar(m.width, "ledger", m.claim.OCI, added, removed)

	// The diff area: a placeholder while rendering or on error, else the pane.
	var diffArea string
	switch {
	case m.loading:
		diffArea = m.placeholder(styleHint.Render("rendering…"))
	case m.err != nil:
		diffArea = m.placeholder(styleMinus.Render(m.err.Error()))
	case added == 0 && removed == 0:
		diffArea = m.placeholder(styleKey.Render("⚖  revision matches what is deployed") + "\n\n" +
			styleHint.Render("applying "+selName+" would change nothing"))
	default:
		d := deployed(m.revs)
		title := func(r *revision.Revision) string {
			if r == nil {
				return "nothing deployed"
			}
			if d != nil && r.Name == d.Name {
				return "deployed " + r.Name
			}
			return r.Name
		}
		before, after := diffSides(d, m.revs[m.selected])
		titleA, titleB := sideTitles(title(before), title(&after))
		diffArea = m.pane.view(titleA, titleB)
	}

	columns := lipgloss.JoinHorizontal(lipgloss.Top, frame("revisions", strings.Join(listLines, "\n"), listW, h, !m.diffFocused), " ", diffArea)
	return lipgloss.JoinVertical(lipgloss.Left, header, columns, m.pane.footer(m.width))
}

// placeholder centres msg where the two framed diff columns would be.
func (m revModel) placeholder(msg string) string {
	w := 2*(m.pane.colW+frameChrome) + 1
	return lipgloss.Place(w, m.pane.left.Height()+frameChrome, lipgloss.Center, lipgloss.Center,
		lipgloss.NewStyle().Width(max(w-4, 1)).Align(lipgloss.Center).Render(msg))
}

// NewRevisions builds the revision-diff screen. approve is called (off the UI
// goroutine) when the user approves a revision; it should write the approval
// to the cluster.
func NewRevisions(claim revision.Claim, revs []revision.Revision, puller oci.Puller, engine diff.Engine, approve func(name string, t time.Time) error) tea.Model {
	return newRevModel(claim, revs, puller, engine, approve)
}

// RunRevisions starts the revision-diff TUI and blocks until the user quits.
func RunRevisions(claim revision.Claim, revs []revision.Revision, puller oci.Puller, engine diff.Engine, approve func(name string, t time.Time) error) error {
	_, err := tea.NewProgram(NewRevisions(claim, revs, puller, engine, approve)).Run()
	return err
}
