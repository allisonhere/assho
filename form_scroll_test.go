package main

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

func newFormTestModel(width, height int) model {
	m := initialModel()
	m.state = stateForm
	m.width = width
	m.height = height
	m.form.inputs = newFormInputs()
	m.resetForm()
	m.buildGroupOptions("")
	m.focusInputs()
	return m
}

func typeForm(t *testing.T, m model, text string) model {
	t.Helper()
	for _, r := range text {
		next, _ := m.updateForm(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		m = next.(model)
	}
	return m
}

// Every form field is a text input, so letters must reach it rather than
// being swallowed by view-level key handling.
func TestFormAcceptsAllLettersAsInput(t *testing.T) {
	m := newFormTestModel(120, 40)
	m.form.focusIndex = fieldHostname
	m.focusInputs()

	const want = "jump-k8s.example.com"
	m = typeForm(t, m, want)

	if got := m.form.inputs[fieldHostname].Value(); got != want {
		t.Fatalf("hostname = %q, want %q", got, want)
	}
}

func TestFormScrollStopsAtBottom(t *testing.T) {
	m := newFormTestModel(120, 12)

	// Page down far past the end of the form.
	for i := 0; i < 40; i++ {
		next, _ := m.updateForm(tea.KeyMsg{Type: tea.KeyPgDown})
		m = next.(model)
		m.clampFormScroll()
	}

	maxScroll := lipgloss.Height(m.renderFormBody()) - m.formViewportHeight()
	if maxScroll <= 0 {
		t.Fatal("form is not taller than the viewport; test cannot check clamping")
	}
	if m.formScroll != maxScroll {
		t.Fatalf("formScroll = %d after paging past the end, want %d", m.formScroll, maxScroll)
	}

	// A single page up must move the view immediately, not burn off a
	// runaway offset accumulated past the bottom.
	before := m.formScroll
	next, _ := m.updateForm(tea.KeyMsg{Type: tea.KeyPgUp})
	m = next.(model)
	m.clampFormScroll()
	if m.formScroll >= before {
		t.Fatalf("pgup did not scroll: %d -> %d", before, m.formScroll)
	}
}

func TestFormScrollFollowsFocusedField(t *testing.T) {
	m := newFormTestModel(120, 12)

	// Tab down to the last field.
	for m.form.focusIndex < fieldNotes {
		next, _ := m.updateForm(tea.KeyMsg{Type: tea.KeyTab})
		m = next.(model)
		m.clampFormScroll()
	}
	if m.form.focusIndex != fieldNotes {
		t.Fatalf("focusIndex = %d, want %d", m.form.focusIndex, fieldNotes)
	}

	line := m.formFieldLine(fieldNotes)
	if vp := m.formViewportHeight(); line < m.formScroll || line >= m.formScroll+vp {
		t.Fatalf("focused field on line %d outside viewport [%d,%d)", line, m.formScroll, m.formScroll+vp)
	}
}

// formFieldLine is computed arithmetically; check it against the real render.
func TestFormFieldLineMatchesRender(t *testing.T) {
	// Cover both densities and both layouts: a tall terminal renders roomy,
	// a short one renders compact, and each has its own line arithmetic.
	for _, size := range [][2]int{{120, 60}, {120, 20}, {60, 60}, {60, 18}} {
		width, height := size[0], size[1]
		m := newFormTestModel(width, height)
		m.form.inputs[fieldAlias].SetValue("ALIASMARKER")
		m.form.inputs[fieldNotes].SetValue("NOTESMARKER")
		lines := strings.Split(m.renderFormBody(), "\n")

		for _, tc := range []struct {
			field  int
			marker string
		}{
			{fieldAlias, "ALIASMARKER"},
			{fieldNotes, "NOTESMARKER"},
		} {
			want := -1
			for i, l := range lines {
				if strings.Contains(l, tc.marker) {
					want = i
					break
				}
			}
			if want == -1 {
				t.Fatalf("%dx%d: marker %q not found in render", width, height, tc.marker)
			}
			if got := m.formFieldLine(tc.field); got != want {
				t.Errorf("%dx%d (compact=%v): formFieldLine(%d) = %d, want %d",
					width, height, m.formCompact(), tc.field, got, want)
			}
		}
	}
}

func TestFormScrollResetsWhenFormOpens(t *testing.T) {
	m := newFormTestModel(120, 12)
	m.formScroll = 7
	m.populateForm(Host{ID: "h1", Alias: "web"})
	if m.formScroll != 0 {
		t.Fatalf("formScroll = %d after opening a form, want 0", m.formScroll)
	}
}

func TestFormViewNeverExceedsTerminalHeight(t *testing.T) {
	m := newFormTestModel(120, 12)
	m.formScroll = 9999 // out of range; View must cope without panicking
	if h := lipgloss.Height(m.renderFormView()); h != m.height {
		t.Fatalf("rendered height = %d, want %d", h, m.height)
	}
}

// Manual scrolling must survive typing, and tabbing must then pull the
// viewport back to the newly focused field.
func TestFormManualScrollSurvivesTypingButNotFocusChange(t *testing.T) {
	m := newFormTestModel(120, 12)
	m.form.focusIndex = fieldAlias
	m.focusInputs()

	next, _ := m.updateForm(tea.KeyMsg{Type: tea.KeyPgDown})
	m = next.(model)
	m.clampFormScroll()
	scrolled := m.formScroll
	if scrolled == 0 {
		t.Fatal("pgdown did not scroll")
	}

	m = typeForm(t, m, "web")
	m.clampFormScroll()
	if m.formScroll != scrolled {
		t.Fatalf("typing moved the viewport: %d -> %d", scrolled, m.formScroll)
	}
	if got := m.form.inputs[fieldAlias].Value(); got != "web" {
		t.Fatalf("alias = %q, want %q", got, "web")
	}

	next, _ = m.updateForm(tea.KeyMsg{Type: tea.KeyTab})
	m = next.(model)
	m.clampFormScroll()
	line := m.formFieldLine(m.form.focusIndex)
	if vp := m.formViewportHeight(); line < m.formScroll || line >= m.formScroll+vp {
		t.Fatalf("after tab, field line %d outside viewport [%d,%d)", line, m.formScroll, m.formScroll+vp)
	}
}

// The pinned help bar must stay visible however far the body is scrolled,
// and the whole view must fit the terminal exactly.
func TestFormHelpBarStaysPinned(t *testing.T) {
	for _, size := range [][2]int{{120, 40}, {100, 30}, {80, 24}, {60, 20}, {50, 15}, {40, 12}} {
		w, h := size[0], size[1]
		m := newFormTestModel(w, h)

		for i := 0; i < 30; i++ {
			next, _ := m.updateForm(tea.KeyMsg{Type: tea.KeyPgDown})
			m = next.(model)
			m.clampFormScroll()
		}

		view := m.renderFormView()
		// A form shorter than the terminal is not padded out, but it must
		// never exceed the terminal height.
		fits := lipgloss.Height(m.renderFormBody()) <= m.formViewportHeight()
		switch got := lipgloss.Height(view); {
		case got > h:
			t.Errorf("%dx%d: view height = %d, exceeds terminal", w, h, got)
		case !fits && got != h:
			t.Errorf("%dx%d: scrolling view height = %d, want %d", w, h, got, h)
		}
		if got := lipgloss.Width(view); got > w {
			t.Errorf("%dx%d: view width = %d, overflows terminal", w, h, got)
		}
		if !strings.Contains(view, "cancel") {
			t.Errorf("%dx%d: help bar scrolled out of view", w, h)
		}
	}
}

// No part of the form may be wider than the terminal; overflow makes the
// terminal hard-wrap and corrupts the line-based scroll math.
func TestFormNeverOverflowsTerminalWidth(t *testing.T) {
	for _, w := range []int{160, 120, 104, 100, 80, 60, 50, 40, 30} {
		m := newFormTestModel(w, 24)
		for _, part := range []struct {
			name string
			s    string
		}{
			{"body", m.renderFormBody()},
			{"help", m.renderFormHelpBar()},
			{"view", m.renderFormView()},
		} {
			for i, line := range strings.Split(part.s, "\n") {
				if n := lipgloss.Width(line); n > w {
					t.Errorf("width %d: %s line %d is %d cols", w, part.name, i, n)
					break
				}
			}
		}
	}
}

// Tabbing onto the delete button must bring it into view, so a delete can
// never be armed off-screen.
func TestFormScrollsToDeleteButton(t *testing.T) {
	m := newFormTestModel(80, 24)
	m.populateForm(Host{ID: "h1", Alias: "web-01"})
	m.form.selectedHost = &Host{ID: "h1", Alias: "web-01"}
	m.focusInputs()
	m.clampFormScroll()

	for i := 0; i < fieldCount+2 && !m.form.deleteFocus; i++ {
		next, _ := m.updateForm(tea.KeyMsg{Type: tea.KeyTab})
		m = next.(model)
		m.clampFormScroll()
	}
	if !m.form.deleteFocus {
		t.Fatal("never reached the delete button")
	}

	if !strings.Contains(m.renderFormView(), "Delete Host") {
		t.Fatalf("delete button not visible (scroll=%d)", m.formScroll)
	}
}

// The two-column layout is much shorter than stacking, so it should be used
// wherever it fits — not just on very wide terminals.
func TestFormUsesTwoColumnLayoutWhereItFits(t *testing.T) {
	for _, w := range []int{120, 100, 80, 76} {
		m := newFormTestModel(w, 24)
		mainW, sideW, wide := m.formLayout()
		if !wide {
			t.Errorf("width %d: stacked layout used where two columns fit", w)
			continue
		}
		body := m.renderFormBody()
		if got := lipgloss.Width(body); got > w {
			t.Errorf("width %d: two-column body is %d cols (main=%d side=%d)", w, got, mainW, sideW)
		}
	}
}

// Compact mode is a fallback, not the default: it must engage only when the
// roomy layout would overflow, and must actually recover height.
func TestFormCompactEngagesOnlyWhenNeeded(t *testing.T) {
	tall := newFormTestModel(120, 60)
	if tall.formCompact() {
		t.Error("compact mode engaged on a terminal with room to spare")
	}

	for _, size := range [][2]int{{100, 30}, {80, 24}, {60, 20}, {40, 12}} {
		w, h := size[0], size[1]
		m := newFormTestModel(w, h)
		if !m.formCompact() {
			continue // roomy layout already fits; nothing to recover
		}
		roomy := lipgloss.Height(m.renderFormLayout(false))
		compact := lipgloss.Height(m.renderFormLayout(true))
		if compact >= roomy {
			t.Errorf("%dx%d: compact layout is %d lines, no shorter than roomy %d", w, h, compact, roomy)
		}
	}
}

// On a standard 80x24 terminal the whole form should be visible at once.
func TestFormFitsStandardTerminalWithoutScrolling(t *testing.T) {
	m := newFormTestModel(80, 24)
	m.populateForm(Host{ID: "h1", Alias: "web-01"})
	m.form.selectedHost = &Host{ID: "h1", Alias: "web-01"}
	m.focusInputs()
	m.clampFormScroll()

	if got, vp := lipgloss.Height(m.renderFormBody()), m.formViewportHeight(); got > vp {
		t.Fatalf("form is %d lines, viewport only %d", got, vp)
	}
	view := m.renderFormView()
	for _, want := range []string{"ENDPOINT", "AUTH", "ADVANCED", "ORGANIZATION", "METADATA", "Delete Host", "esc"} {
		if !strings.Contains(view, want) {
			t.Errorf("80x24: %q not visible without scrolling", want)
		}
	}
}
