package main

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/list"
	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
)

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case list.FilterMatchesMsg:
		// Dashboard matches are applied synchronously. Late results can contain
		// rows from an earlier query or Docker snapshot.
		return m, nil
	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd
	case aboutTickMsg:
		if m.about.open {
			m.about.frame++
			return m, aboutTick()
		}
		return m, nil
	case headerTickMsg:
		if m.state == stateList && !m.about.open {
			m.headerFrame++
		}
		return m, headerTick()
	case availabilityMsg:
		m.checkingHost = ""
		idx := findHostIndexByID(m.rawHosts, msg.id)
		if idx < 0 || m.rawHosts[idx].Alias != msg.alias {
			return m, nil
		}
		m.status.message = msg.alias + " · SSH reachable"
		m.status.isError = msg.err != nil
		if msg.err != nil {
			detail, _ := formatTestStatus(msg.err)
			m.status.message = msg.alias + " · " + strings.Join(strings.Fields(detail), " ")
		}
		m.status.version++
		return m, statusClearCmd(m.status.version)
	case testConnectionMsg:
		m.form.testStatus, m.form.testResult = formatTestStatus(msg.err)
		m.form.testing = false
		return m, nil
	case keyInstallFinishedMsg:
		return m.finishKeyInstall(msg)
	case rotationStepMsg:
		return m.finishRotationStep(msg)
	case rotationKeyReadyMsg:
		return m.finishRotationKey(msg)
	case hostTrustCheckMsg:
		return m.handleHostTrustCheck(msg)
	case hostTrustFinishedMsg:
		return m.finishHostTrust(msg)
	case hostTrustActionFailedMsg:
		m.status.message = msg.err.Error()
		m.status.isError = true
		m.status.version++
		return m, statusClearCmd(m.status.version)
	case scanDockerMsg:
		idx := findHostIndexByID(m.rawHosts, msg.hostID)
		m.endScan(msg.hostID)
		if idx < 0 {
			return m, nil
		}
		h := &m.rawHosts[idx]
		if msg.err != nil {
			detail, _ := formatTestStatus(msg.err)
			m.status.message = fmt.Sprintf("Ctrl+D retry · %s: %s", h.Alias, detail)
			m.status.isError = true
			m.status.version++
			return m, statusClearCmd(m.status.version)
		}
		ids := make(map[string]string, len(h.Containers))
		for _, c := range h.Containers {
			ids[c.Alias] = c.ID
		}
		for j, c := range msg.containers {
			if id := ids[c.Alias]; id != "" {
				msg.containers[j].ID = id
			}
		}
		h.Containers = msg.containers
		m.refreshList()
		if !msg.background && len(h.Containers) == 0 {
			m.status.message = "No running containers on " + h.Alias
			m.status.isError = false
			m.status.version++
			return m, statusClearCmd(m.status.version)
		}
		return m, nil
	case dockerRefreshTickMsg:
		var cmds []tea.Cmd
		cmds = append(cmds, dockerRefreshTick())
		for idx, h := range m.rawHosts {
			if h.Expanded && !h.IsContainer {
				cmds = append(cmds, m.startScan(idx, true))
			}
		}
		return m, tea.Batch(cmds...)
	case statusClearMsg:
		if msg.version == m.status.version {
			m.status.message = ""
			m.status.isError = false
		}
		return m, nil
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.list.SetWidth(max(1, msg.Width-4))
		listHeight := msg.Height - 13 // Room for header + two-row help bar
		if msg.Width < 52 || msg.Height < 19 {
			listHeight = msg.Height - 7
		}
		if listHeight < 4 {
			listHeight = 4
		}
		m.list.SetHeight(listHeight)
		m.historyList.SetWidth(max(1, msg.Width-4))
		m.historyList.SetHeight(max(1, msg.Height-8))
		m.filepicker.SetHeight(max(1, msg.Height-8))
		return m, nil
	case tea.KeyMsg:
		if m.hostTrust.open {
			return m.updateHostTrust(msg)
		}
		if m.helpOpen {
			return m.updateHelp(msg)
		}
		if m.about.open {
			return m.updateAbout(msg)
		}
		switch m.state {
		case stateList:
			return m.updateList(msg)
		case stateFilePicker:
			return m.updateFilePicker(msg)
		case stateForm:
			return m.updateForm(msg)
		case stateGroupPrompt:
			return m.updateGroupPrompt(msg)
		case stateHistory:
			return m.updateHistory(msg)
		case stateKeyInstall:
			return m.updateKeyInstall(msg)
		case stateRotation:
			return m.updateRotation(msg)
		}
	}
	// Forward non-key messages to the active sub-component (cursor blink, etc.)
	return m.forwardMsg(msg)
}

func (m model) updateHelp(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "ctrl+c":
		m.quitting = true
		return m, tea.Quit
	case "?", "esc", "q":
		m.helpOpen = false
	}
	return m, nil
}

func (m model) updateAbout(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "ctrl+c":
		m.quitting = true
		return m, tea.Quit
	case "a", "esc", "q":
		m.about.open = false
	}
	return m, nil
}

// forwardMsg routes non-key messages to the active sub-component so that
// cursor blink, scroll, and other widget-internal ticks are handled correctly.
func (m model) forwardMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	switch m.state {
	case stateList:
		before := m.list.FilterValue()
		m.list, cmd = m.list.Update(msg)
		if m.list.SettingFilter() && before != m.list.FilterValue() {
			m.list.ResetSelected()
			m.refreshList()
		}
	case stateFilePicker:
		m.filepicker, cmd = m.filepicker.Update(msg)
	case stateForm:
		if field, ok := fieldForFormControl(m.form.focus); ok && m.formControlAcceptsText(m.form.focus) {
			m.form.inputs[field], cmd = m.form.inputs[field].Update(msg)
		}
	case stateGroupPrompt:
		m.groupPrompt.input, cmd = m.groupPrompt.input.Update(msg)
	case stateHistory:
		m.historyList, cmd = m.historyList.Update(msg)
	case stateRotation:
		if m.rotation.phase == rotationGenerateKey {
			m.rotation.pathInput, cmd = m.rotation.pathInput.Update(msg)
		}
	}
	return m, cmd
}

// Only one scan per host may be waiting for trust or running over SSH.
func (m *model) startScan(idx int, background bool) tea.Cmd {
	h := m.rawHosts[idx]
	if m.scanPending == nil {
		m.scanPending = make(map[string]bool)
	}
	if _, busy := m.scanPending[h.ID]; busy {
		return nil
	}
	m.scanPending[h.ID] = !background
	m.scanning = m.scanning || !background
	return scanDockerContainers(h, idx, background)
}
func (m *model) endScan(id string) {
	delete(m.scanPending, id)
	m.scanning = false
	for _, foreground := range m.scanPending {
		m.scanning = m.scanning || foreground
	}
}
