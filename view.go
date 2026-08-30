package main

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

type aboutTickMsg struct{}

func aboutTick() tea.Cmd {
	return tea.Tick(150*time.Millisecond, func(_ time.Time) tea.Msg {
		return aboutTickMsg{}
	})
}

type headerTickMsg struct{}

func headerTick() tea.Cmd {
	return tea.Tick(150*time.Millisecond, func(_ time.Time) tea.Msg {
		return headerTickMsg{}
	})
}

type dockerRefreshTickMsg struct{}

func dockerRefreshTick() tea.Cmd {
	return tea.Tick(30*time.Second, func(_ time.Time) tea.Msg {
		return dockerRefreshTickMsg{}
	})
}

func (m model) View() string {
	if m.quitting {
		return ""
	}
	if m.helpOpen {
		return m.renderHelpView()
	}
	if m.about.open {
		return m.renderAboutView()
	}
	switch m.state {
	case stateList:
		return m.renderListView()
	case stateFilePicker:
		return m.renderFilePickerView()
	case stateHistory:
		return m.renderHistoryView()
	case stateGroupPrompt:
		return m.renderGroupPromptView()
	case stateForm:
		return m.renderFormView()
	}
	return ""
}

func (m model) renderListView() string {
	header := renderHeader(m.headerFrame, len(m.rawHosts), countContainers(m.rawHosts))

	var scanStatus string
	if m.scanning {
		scanStatus = "\n " + m.spinner.View() + " " +
			lipgloss.NewStyle().Foreground(colorSecondary).Render("Scanning containers...") + "\n"
	}
	var deleteStatus string
	if m.listDelete.armed {
		deleteStatus = "\n " + testFailStyle.Render("Press again to confirm delete "+m.listDelete.kind+": "+m.listDelete.label+" (Esc to cancel)") + "\n"
	}

	var importStatus string
	if m.status.message != "" {
		style := testSuccessStyle
		marker := "✔"
		if m.status.isError {
			style = testFailStyle
			marker = "✘"
		}
		importStatus = "\n " + style.Render(marker+" "+m.status.message) + "\n"
	}

	content := header + m.list.View() + scanStatus + deleteStatus + importStatus
	if m.err != nil {
		content += "\n" + testFailStyle.Render(" Config warning: "+m.err.Error())
	}
	help := "\n" + renderListHelp(m.list.SelectedItem())
	return appStyle.Render(content + help)
}

func (m model) renderAboutView() string {
	base := dimBase(m.renderListView())
	modal := renderAboutModal(m.about.frame)
	return overlayCenter(base, modal, m.width, m.height)
}

func (m model) renderHelpView() string {
	var base string
	if m.state == stateForm {
		base = dimBase(m.renderFormView())
	} else {
		base = dimBase(m.renderListView())
	}
	modal := renderHelpModal()
	return overlayCenter(base, modal, m.width, m.height)
}

func renderHelpModal() string {
	const modalBg = lipgloss.Color("#0D0D0D")

	sp := lipgloss.NewStyle().Background(modalBg)
	titleStyle := lipgloss.NewStyle().Foreground(colorText).Background(modalBg).Bold(true)
	keyStyle := helpKeyStyle.Background(modalBg)
	descStyle := helpDescStyle.Background(modalBg)
	sectionStyle := lipgloss.NewStyle().Foreground(colorSecondary).Bold(true).Background(modalBg)
	divStyle := lipgloss.NewStyle().Foreground(colorSubtle).Background(modalBg)

	sep := divStyle.Render("  ")
	entrySep := divStyle.Render("   ")

	row := func(key, desc string) string {
		return keyStyle.Render(key) + sp.Render(" ") + descStyle.Render(desc)
	}

	div := divStyle.Render(strings.Repeat("─", 52))

	var b strings.Builder

	b.WriteString(titleStyle.Render("Keyboard Reference") + "\n")
	b.WriteString(div + "\n\n")

	// Dashboard section
	b.WriteString(sectionStyle.Render("DASHBOARD") + "\n")
	b.WriteString(row("enter", "connect") + sep + row("n", "new host") + sep + row("e", "edit") + "\n")
	b.WriteString(row("c", "duplicate") + sep + row("d/d", "delete") + sep + row("p", "pin/unpin") + "\n")
	b.WriteString(row("space/→", "expand") + sep + row("←", "collapse") + sep + row("ctrl+d", "force scan") + "\n")
	b.WriteString(row("/", "filter") + sep + row("h", "history") + sep + row("i", "import SSH config") + "\n")
	b.WriteString(row("g", "new group") + sep + row("r", "rename group") + sep + row("⇧↑↓", "reorder") + "\n")
	b.WriteString(row("a", "about") + sep + row("?", "help") + sep + row("q", "quit") + "\n")
	b.WriteString("\n")

	// Form section
	b.WriteString(sectionStyle.Render("FORM (add / edit)") + "\n")
	b.WriteString(row("tab/↓", "next field") + entrySep + row("⇧tab/↑", "prev field") + "\n")
	b.WriteString(row("enter", "advance / save") + entrySep + row("←→", "cycle group") + "\n")
	b.WriteString(row("ctrl+t", "test connection") + entrySep + row("esc", "cancel") + "\n")
	b.WriteString("\n")

	// History section
	b.WriteString(sectionStyle.Render("HISTORY") + "\n")
	b.WriteString(row("enter", "connect") + sep + row("e", "edit") + sep + row("h/esc/q", "back") + "\n")
	b.WriteString("\n")

	// Field reference (for narrow terminals where the sidebar isn't shown)
	b.WriteString(sectionStyle.Render("FIELD REFERENCE") + "\n")
	fieldRef := []struct{ name, desc string }{
		{"Key File", "Path to SSH private key (e.g. ~/.ssh/id_rsa)"},
		{"Password", "Stored in OS keychain, not written to disk"},
		{"Fwd. Agent", `"yes" to forward local SSH keys to the remote (-A)`},
		{"ProxyJump", "Jump/bastion host: user@host:port — SSH tunnels through it"},
		{"LocalFwd", "Port tunnel: local_port:remote_host:remote_port"},
		{"Group", "Collapsible group; use ← → in form to cycle"},
	}
	for _, f := range fieldRef {
		b.WriteString(keyStyle.Render(fmt.Sprintf("%-12s", f.name)) + sp.Render(" ") + descStyle.Render(f.desc) + "\n")
	}
	b.WriteString("\n")

	b.WriteString(div + "\n")
	b.WriteString(keyStyle.Render("?") + sp.Render(" ") + descStyle.Render("close") + sp.Render("   ") + keyStyle.Render("esc") + sp.Render(" ") + descStyle.Render("close"))

	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(colorPrimary).
		Padding(1, 3).
		Background(modalBg).
		Render(b.String())
}

// dimBase strips existing ANSI styling from each line and re-renders it in a
// muted gray, producing a scrim effect for modal overlays.
func dimBase(s string) string {
	dim := lipgloss.NewStyle().Foreground(colorMuted)
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = dim.Render(ansi.Strip(l))
	}
	return strings.Join(lines, "\n")
}

// overlayCenter composites modal lines centered over base lines. Base lines
// that fall outside the modal's bounding box pass through unchanged, so the
// list view remains visible around the edges instead of being blacked out.
func overlayCenter(base, modal string, width, height int) string {
	baseLines := strings.Split(base, "\n")
	modalLines := strings.Split(modal, "\n")

	modalH := len(modalLines)
	modalW := 0
	for _, l := range modalLines {
		if w := lipgloss.Width(l); w > modalW {
			modalW = w
		}
	}

	baseH := len(baseLines)
	if height > baseH {
		baseH = height
	}
	baseW := width
	for _, l := range baseLines {
		if w := lipgloss.Width(l); w > baseW {
			baseW = w
		}
	}

	top := (baseH - modalH) / 2
	if top < 0 {
		top = 0
	}
	left := (baseW - modalW) / 2
	if left < 0 {
		left = 0
	}

	out := make([]string, baseH)
	for i := 0; i < baseH; i++ {
		if i < len(baseLines) {
			out[i] = baseLines[i]
		}
		mi := i - top
		if mi < 0 || mi >= modalH {
			continue
		}
		// Truncate or pad base line to exactly `left` cells so the modal
		// starts at the centered column regardless of base line width.
		baseW := lipgloss.Width(out[i])
		switch {
		case baseW > left:
			out[i] = ansi.Truncate(out[i], left, "")
		case baseW < left:
			out[i] += strings.Repeat(" ", left-baseW)
		}
		out[i] += modalLines[mi]
	}
	return strings.Join(out, "\n")
}

func (m model) renderFilePickerView() string {
	title := formTitleStyle.Render("📂 Select Identity File")
	content := fpBoxStyle.Render(m.filepicker.View())
	help := "\n" + renderFilePickerHelp()
	return appStyle.Render(title + "\n\n" + content + help)
}

func (m model) renderHistoryView() string {
	title := formTitleStyle.Render("Recent Connections")
	content := title + "\n\n" + m.historyList.View()
	help := "\n" + renderHistoryHelp()
	return appStyle.Render(content + help)
}

func (m model) renderGroupPromptView() string {
	title := "New Group"
	if m.groupPrompt.action == "rename" {
		title = "Rename Group"
	}
	box := formBoxStyle.Render(formTitleStyle.Render(title) + "\n\n" + m.groupPrompt.input.View())
	help := "\n" + helpBarStyle.Render(helpEntry("enter", "save")+" | "+helpEntry("esc", "cancel"))
	return appStyle.Render(box + help)
}

// Compact mode trades the form's breathing room — divider rules, blank lines
// between sections, and outer vertical padding — for height. It is used only
// when the roomy layout would not fit, so wide terminals look unchanged.

// formAppStyle is the outer padding around the form.
func formAppStyle(compact bool) lipgloss.Style {
	if compact {
		return appStyle.PaddingTop(0).PaddingBottom(0)
	}
	return appStyle
}

// formBoxStyleFor is the bordered box around the panel and sidebar.
func formBoxStyleFor(compact bool) lipgloss.Style {
	if compact {
		return formBoxStyle.PaddingTop(0).PaddingBottom(0)
	}
	return formBoxStyle
}

// formCompact reports whether the form must be rendered compactly to fit.
// It measures the roomy layout, which never consults this, so there is no
// circularity and the choice cannot oscillate.
func (m model) formCompact() bool {
	if m.height <= 0 {
		return false
	}
	return lipgloss.Height(m.renderFormLayout(false)) > m.formViewportHeight()
}

// formWideMinWidth is the content width at which the two-column layout still
// fits; below it the form stacks vertically.
const formWideMinWidth = 68

// formLayout returns the main-panel and sidebar widths for the current
// terminal width, and whether the two-column layout is in use.
func (m model) formLayout() (mainWidth, sidebarWidth int, wide bool) {
	available := 72
	if m.width > 0 {
		available = m.width - 8
	}
	if available < 44 {
		// Prefer a readable minimum, but never wider than the terminal can
		// show: overflow makes the terminal hard-wrap and corrupts the layout.
		available = 44
		if m.width > 0 && available > m.width-8 {
			available = m.width - 8
		}
	}
	if available < 16 {
		available = 16
	}
	// The two-column layout renders in 72 columns and saves ~25 lines of
	// height over stacking, so prefer it wherever it actually fits rather
	// than reserving it for very wide terminals.
	if available < formWideMinWidth {
		return available, available, false
	}
	mainWidth = available - 28
	if mainWidth < 54 {
		mainWidth = 54
	}
	sidebarWidth = available - mainWidth - 2
	if sidebarWidth < 24 {
		sidebarWidth = 24
		mainWidth = available - sidebarWidth - 2
	}
	return mainWidth, sidebarWidth, true
}

// renderFormLayout renders the whole form, unscrolled, at the given density.
func (m model) renderFormLayout(compact bool) string {
	mainWidth, sidebarWidth, wide := m.formLayout()

	var content string
	if wide {
		content = lipgloss.JoinHorizontal(
			lipgloss.Top,
			m.renderFormMainPanel(mainWidth, compact),
			"  ",
			m.renderFormSidebar(sidebarWidth, compact),
		)
	} else {
		content = lipgloss.JoinVertical(
			lipgloss.Left,
			m.renderFormTitle(compact),
			m.renderFormMainPanel(mainWidth, compact),
			m.renderFormSidebar(mainWidth, compact),
		)
	}

	return formAppStyle(compact).Render(content)
}

// renderFormBody renders the whole form, unscrolled, at the density that fits.
func (m model) renderFormBody() string {
	return m.renderFormLayout(m.formCompact())
}

// renderFormHelpBar renders the pinned help bar, indented to line up with the
// body's horizontal padding.
func (m model) renderFormHelpBar() string {
	width := 72
	if m.width > 0 {
		width = m.width
	}
	indent := appStyle.GetPaddingLeft()
	width -= indent + appStyle.GetPaddingRight()
	if width < 8 {
		width = 8
	}
	return lipgloss.NewStyle().PaddingLeft(indent).Render(renderFormHelp(width))
}

// formViewportHeight is how many lines the scrolling part of the form gets,
// once the pinned help bar has taken its share.
func (m model) formViewportHeight() int {
	if m.height <= 0 {
		return 0
	}
	h := m.height - lipgloss.Height(m.renderFormHelpBar())
	if h < 1 {
		h = 1
	}
	return h
}

func (m model) renderFormView() string {
	body := m.renderFormBody()
	help := m.renderFormHelpBar()
	if m.height <= 0 {
		return body + "\n" + help
	}

	// The help bar is pinned: it stays visible however far the body scrolls,
	// so the scroll keys themselves never scroll out of reach.
	viewport := m.formViewportHeight()
	lines := strings.Split(body, "\n")
	if len(lines) > viewport {
		// m.formScroll is kept in range by clampFormScroll during Update;
		// clamp a local copy so View stays pure and can never slice out of range.
		start := m.formScroll
		if maxScroll := len(lines) - viewport; start > maxScroll {
			start = maxScroll
		}
		if start < 0 {
			start = 0
		}
		lines = lines[start : start+viewport]
	}
	return strings.Join(lines, "\n") + "\n" + help
}

func (m model) renderFormTitle(compact bool) string {
	style := formTitleStyle
	if compact {
		style = style.MarginBottom(0)
	}
	if m.form.selectedHost == nil {
		return style.Render("✨ New Session")
	}
	return style.Render("✎ Edit Session")
}

// formSections describes the form layout: the order of sections and the
// fields in each. Both renderFormMainPanel and formFieldBodyLine walk it, so
// the rendered layout and the scroll math cannot drift apart.
var formSections = []struct {
	title  string
	fields []int
}{
	{"ENDPOINT", []int{fieldAlias, fieldHostname, fieldUser, fieldPort}},
	{"AUTH", []int{fieldKeyFile, fieldPassword, fieldForwardAgent}},
	{"ADVANCED", []int{fieldProxyJump, fieldLocalForward}},
	{"ORGANIZATION", []int{fieldGroup}},
	{"METADATA", []int{fieldNotes}},
}

// formRow renders a single field's row. Every row is exactly one line, which
// is what lets formFieldBodyLine compute offsets without rendering.
func (m model) formRow(field int) string {
	switch field {
	case fieldKeyFile:
		return m.renderKeyFileRow()
	case fieldGroup:
		return m.renderGroupRow()
	default:
		return m.form.inputs[field].View()
	}
}

func (m model) renderFormMainPanel(width int, compact bool) string {
	var b strings.Builder
	for i, sec := range formSections {
		if i > 0 {
			b.WriteString("\n")
			if !compact {
				b.WriteString("\n") // blank line between sections
			}
		}
		rows := make([]string, len(sec.fields))
		for j, field := range sec.fields {
			rows[j] = m.formRow(field)
		}
		b.WriteString(m.renderFormSection(sec.title, width, compact, rows...))
	}
	return formBoxStyleFor(compact).Width(width).Render(b.String())
}

// formSectionChrome is the number of lines a section spends on its header and
// divider before its first field row.
func formSectionChrome(compact bool) int {
	if compact {
		return 1 // header only; the divider rule is dropped
	}
	return 2 // header + divider
}

// formFieldBodyLine returns the 0-indexed line of a field's row within the
// main panel's body, before the box border and padding are applied.
func formFieldBodyLine(field int, compact bool) int {
	line := 0
	for i, sec := range formSections {
		if i > 0 && !compact {
			line++ // blank separator line between sections
		}
		line += formSectionChrome(compact)
		for _, f := range sec.fields {
			if f == field {
				return line
			}
			line++
		}
	}
	return 0
}

// formFieldLine returns the line index of a field's row within the fully
// rendered (unscrolled) form view.
func (m model) formFieldLine(field int) int {
	compact := m.formCompact()
	box := formBoxStyleFor(compact)
	offset := formAppStyle(compact).GetPaddingTop() + box.GetBorderTopSize() + box.GetPaddingTop()
	if _, _, wide := m.formLayout(); !wide {
		offset += lipgloss.Height(m.renderFormTitle(compact))
	}
	return offset + formFieldBodyLine(field, compact)
}

func (m model) renderFormSection(title string, width int, compact bool, rows ...string) string {
	dividerWidth := width - 6
	if dividerWidth < 8 {
		dividerWidth = 8
	}
	var b strings.Builder
	b.WriteString(formSectionStyle.Render("  "+title) + "\n")
	if !compact {
		b.WriteString(formDividerStyle.Render(strings.Repeat("─", dividerWidth)) + "\n")
	}
	for i, row := range rows {
		b.WriteString(row)
		if i < len(rows)-1 {
			b.WriteString("\n")
		}
	}
	return b.String()
}

func (m model) renderKeyFileRow() string {
	pickStyle := lipgloss.NewStyle().
		Foreground(colorText).
		Background(colorSecondary).
		Bold(true).
		Padding(0, 1)
	if m.form.focusIndex == fieldKeyFile && m.form.keyPickFocus {
		pickStyle = pickStyle.Background(colorPrimary)
	}
	return lipgloss.JoinHorizontal(
		lipgloss.Top,
		m.form.inputs[fieldKeyFile].View(),
		"  ",
		pickStyle.Render("Pick"),
	)
}

func (m model) renderGroupRow() string {
	if m.form.groupCustom {
		return m.form.inputs[fieldGroup].View()
	}
	groupLabelStyle := lipgloss.NewStyle().Foreground(colorMuted)
	groupValueStyle := lipgloss.NewStyle().Foreground(colorDimText)
	if m.form.focusIndex == fieldGroup {
		groupLabelStyle = lipgloss.NewStyle().Foreground(colorPrimary).Bold(true)
		groupValueStyle = lipgloss.NewStyle().Foreground(colorText)
	}
	groupValue := "(none)"
	if len(m.form.groupOptions) > 0 {
		groupValue = m.form.groupOptions[m.form.groupIndex]
	}
	return groupLabelStyle.Render("  Group       ") + groupValueStyle.Render("◀ "+groupValue+" ▶")
}

var formFieldHints = [fieldCount]string{
	fieldAlias:        "Friendly name shown in the host list. Connect directly via `assho connect <alias>`.",
	fieldHostname:     "IP address or domain name of the server (e.g. 192.168.1.50 or db.example.com).",
	fieldUser:         "SSH username to log in as (e.g. root, ubuntu, deploy).",
	fieldPort:         "SSH port. Standard is 22 — only change if the server uses a non-default port.",
	fieldKeyFile:      "Path to your SSH private key file (e.g. ~/.ssh/id_rsa). Key-based auth is preferred over passwords.",
	fieldPassword:     "SSH password — stored securely in your OS keychain, not written to the config file.",
	fieldForwardAgent: `SSH agent forwarding (-A). Type "yes" to let the remote server use your local SSH keys, useful for hopping to other servers from a bastion.`,
	fieldProxyJump:    "A bastion or jump host used to reach this server. SSH tunnels through it transparently. Format: user@host:port",
	fieldLocalForward: "Creates a local port tunnel into the remote network. Format: local_port:remote_host:remote_port — e.g. 5432:localhost:5432 to reach a remote database as if it were local.",
	fieldGroup:        "Assign to a collapsible group (prod, staging, homelab…). Use ← → to cycle through existing groups.",
	fieldNotes:        "Free-text note shown beneath the alias in the host list.",
}

func (m model) renderFormSidebar(width int, compact bool) string {
	var b strings.Builder
	b.WriteString(m.renderFormTitle(compact) + "\n")
	if !compact {
		b.WriteString("\n")
	}
	if m.form.selectedHost == nil {
		b.WriteString(formHintStyle.Render("Create a new SSH session profile.") + "\n")
	} else {
		b.WriteString(formHintStyle.Render("Editing "+m.form.selectedHost.Alias) + "\n")
	}

	spacer := func() {
		if !compact {
			b.WriteString("\n")
		}
	}
	rule := func() {
		if !compact {
			b.WriteString(formDividerStyle.Render(strings.Repeat("─", max(width-6, 8))) + "\n")
		}
	}

	// Per-field description
	if idx := m.form.focusIndex; idx >= 0 && idx < fieldCount {
		hintW := max(width-6, 8)
		hintStyle := lipgloss.NewStyle().Foreground(colorDimText).Italic(true).Width(hintW)
		spacer()
		b.WriteString(formSectionStyle.Render("  FIELD") + "\n")
		rule()
		b.WriteString(hintStyle.Render(formFieldHints[idx]) + "\n")
	}

	if status := m.renderFormStatus(); status != "" {
		spacer()
		b.WriteString(formSectionStyle.Render("  STATUS") + "\n")
		rule()
		b.WriteString(status + "\n")
	}

	if m.form.selectedHost != nil {
		spacer()
		label := "Delete Host"
		if m.form.deleteArmed {
			label = "Press Enter to Confirm Delete"
		}
		deleteStyle := lipgloss.NewStyle().
			Foreground(colorText).
			Background(colorDanger).
			Bold(true).
			Padding(0, 1)
		if !m.form.deleteFocus {
			deleteStyle = lipgloss.NewStyle().
				Foreground(colorDimText).
				Background(colorSubtle).
				Padding(0, 1)
		}
		b.WriteString("  " + deleteStyle.Render(label))
		if m.form.deleteArmed {
			b.WriteString("\n  " + formHintStyle.Render("Esc to cancel"))
		}
	}

	return formBoxStyleFor(compact).Width(width).Render(b.String())
}

// formFollowTarget identifies what the form scroll should currently track.
func (m model) formFollowTarget() int {
	if m.form.deleteFocus {
		return formFollowDelete
	}
	return m.form.focusIndex
}

// formFollowDelete is the formFollow sentinel for the delete button, which is
// not one of the numbered fields.
const formFollowDelete = -1

// clampFormScroll keeps m.formScroll in range and scrolls the focused field
// into view. It must run from Update, not View: View takes a value receiver,
// so any adjustment made there is discarded with the copy.
func (m *model) clampFormScroll() {
	viewport := m.formViewportHeight()
	if viewport <= 0 {
		m.formScroll, m.formFollow = 0, m.formFollowTarget()
		return
	}
	maxScroll := lipgloss.Height(m.renderFormBody()) - viewport
	if maxScroll <= 0 {
		// Whole form fits; offset 0 already shows the focused field.
		m.formScroll, m.formFollow = 0, m.formFollowTarget()
		return
	}

	// Scroll the focused element into view, but only when focus actually moved.
	// Doing it unconditionally would drag the viewport back on every keypress
	// and make manual pgup/pgdown scrolling impossible.
	//
	// The delete button lives at the very bottom of the sidebar rather than on
	// a field row, so it gets its own target: without this you can arm a
	// delete that is scrolled off-screen.
	target := m.formFollowTarget()
	if target != m.formFollow {
		m.formFollow = target
		switch {
		case target == formFollowDelete:
			m.formScroll = maxScroll
		case target >= 0 && target < fieldCount:
			fieldLine := m.formFieldLine(target)
			if fieldLine < m.formScroll {
				m.formScroll = fieldLine
			}
			if fieldLine >= m.formScroll+viewport {
				m.formScroll = fieldLine - viewport + 1
			}
		}
	}

	if m.formScroll > maxScroll {
		m.formScroll = maxScroll
	}
	if m.formScroll < 0 {
		m.formScroll = 0
	}
}

func (m model) renderFormStatus() string {
	if m.form.testing {
		return " " + m.spinner.View() + " " + testPendingStyle.Render("Testing connection...")
	}
	if m.form.formError != "" {
		return "  " + testFailStyle.Render("✘ "+m.form.formError)
	}
	if m.form.testStatus != "" {
		if m.form.testResult {
			return "  " + testSuccessStyle.Render("✔ "+m.form.testStatus)
		}
		return "  " + testFailStyle.Render("✘ "+m.form.testStatus)
	}
	return ""
}

func renderLogo(frame int) string {
	var b strings.Builder

	// Gradient colors: hot pink -> violet -> blue -> cyan (from anim.sh)
	c1 := lipgloss.Color("#FF50DC")
	c2 := lipgloss.Color("#DC5AFF")
	c3 := lipgloss.Color("#AA6EFF")
	c4 := lipgloss.Color("#788CFF")
	c5 := lipgloss.Color("#50BEFF")
	c6 := lipgloss.Color("#46EBFF")

	// Eye animation cycle (24 frames total):
	//   0-14: open eye, glow alternating
	//  15-20: open eye, charge alternating
	//     21: half eye
	//     22: closed eye
	//     23: half eye
	cycleFrame := frame % 24
	eye := "<_>"
	var eyeColor lipgloss.Color
	switch {
	case cycleFrame <= 14:
		if cycleFrame%2 == 0 {
			eyeColor = lipgloss.Color("#FFFFFF")
		} else {
			eyeColor = lipgloss.Color("#AAFFFF")
		}
	case cycleFrame <= 20:
		if cycleFrame%2 == 0 {
			eyeColor = lipgloss.Color("#FFFFB4")
		} else {
			eyeColor = lipgloss.Color("#FFFFFF")
		}
	case cycleFrame == 21 || cycleFrame == 23:
		eye = "-_-"
		eyeColor = lipgloss.Color("#F5F5F5")
	case cycleFrame == 22:
		eye = "---"
		eyeColor = lipgloss.Color("#F5F5F5")
	}

	// Logo lines matching anim.sh
	l1 := `   _____                  ___ ___         `
	l2 := `  /  _  \   ______ ______/   |   \  ____  `
	l3 := ` /  /_\  \ /  ___//  ___/    ~    \/  _ \ `
	l4pre := `/     |    \___ \ \___\      Y    `
	l5 := `\____|__  /____  >____  >\___|_  / \____/ `
	l6 := `        \/     \/     \/       \/         `

	eyeStyle := lipgloss.NewStyle().Foreground(eyeColor).Bold(true)
	l4 := l4pre + "(  " + eyeStyle.Render(eye) + lipgloss.NewStyle().Foreground(c4).Bold(true).Render(" )")

	render := func(text string, color lipgloss.Color) string {
		return lipgloss.NewStyle().Foreground(color).Bold(true).Render(text)
	}

	b.WriteString(render(l1, c1) + "\n")
	b.WriteString(render(l2, c2) + "\n")
	b.WriteString(render(l3, c3) + "\n")
	b.WriteString(render(l4, c4) + "\n")
	b.WriteString(render(l5, c5) + "\n")
	b.WriteString(render(l6, c6) + "\n")

	return b.String()
}

func renderAboutModal(frame int) string {
	var b strings.Builder

	const modalBg = lipgloss.Color("#0D0D0D")

	b.WriteString(renderLogo(frame))

	// Tagline
	tagline := lipgloss.NewStyle().Foreground(colorDimText).Italic(true).Background(modalBg).
		Render("          Another SSH Host Organizer")
	b.WriteString("\n" + tagline + "\n")

	// Divider
	divider := lipgloss.NewStyle().Foreground(colorSubtle).Background(modalBg).Render(strings.Repeat("━", 44))
	b.WriteString("\n" + divider + "\n\n")

	// Info rows
	sp := lipgloss.NewStyle().Background(modalBg)
	labelStyle := lipgloss.NewStyle().Foreground(colorSecondary).Bold(true).Width(14).Align(lipgloss.Right).Background(modalBg)
	valueStyle := lipgloss.NewStyle().Foreground(colorText).Background(modalBg)
	mutedStyle := lipgloss.NewStyle().Foreground(colorDimText).Background(modalBg)

	row := func(label, value string) string {
		return labelStyle.Render(label) + sp.Render("  ") + valueStyle.Render(value) + "\n"
	}

	b.WriteString(row("Version", version))
	b.WriteString(row("Author", "Allison"))
	b.WriteString(row("License", "MIT"))
	b.WriteString("\n")

	linkStyle := lipgloss.NewStyle().Foreground(colorHighlight).Underline(true).Background(modalBg)
	b.WriteString(labelStyle.Render("Source") + sp.Render("  ") + linkStyle.Render("github.com/allisonhere/assho") + "\n")
	b.WriteString("\n" + divider + "\n\n")

	// Built with
	b.WriteString(mutedStyle.Render("Built with") + sp.Render(" "))
	techs := []struct {
		name  string
		color lipgloss.Color
	}{
		{"Go", lipgloss.Color("#00ADD8")},
		{"Bubble Tea", colorPrimary},
		{"Lip Gloss", lipgloss.Color("#F472B6")},
	}
	for i, t := range techs {
		b.WriteString(lipgloss.NewStyle().Foreground(t.color).Bold(true).Background(modalBg).Render(t.name))
		if i < len(techs)-1 {
			b.WriteString(mutedStyle.Render(" · "))
		}
	}
	b.WriteString("\n\n")

	help := helpKeyStyle.Background(modalBg).Render("esc") + sp.Render(" ") + helpDescStyle.Background(modalBg).Render("close")
	b.WriteString(help)

	// Wrap in a bordered box
	modalBox := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(colorPrimary).
		Padding(1, 3).
		Background(modalBg).
		Render(b.String())

	return modalBox
}
