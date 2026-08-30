package main

import (
	"fmt"

	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
)

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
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
	case testConnectionMsg:
		m.form.testStatus, m.form.testResult = formatTestStatus(msg.err)
		m.form.testing = false
		return m, nil
	case scanDockerMsg:
		if !msg.background {
			m.scanning = false
		}
		if msg.err != nil {
			m.status.message = fmt.Sprintf("Scan failed: %v", msg.err)
			m.status.isError = true
			m.status.version++
			return m, statusClearCmd(m.status.version)
		} else {
			if msg.hostIndex >= 0 && msg.hostIndex < len(m.rawHosts) {
				m.rawHosts[msg.hostIndex].Containers = msg.containers
				m.rawHosts[msg.hostIndex].Expanded = true
				m.list.SetItems(flattenHosts(m.rawGroups, m.rawHosts))
			}
		}
		return m, nil
	case dockerRefreshTickMsg:
		var cmds []tea.Cmd
		cmds = append(cmds, dockerRefreshTick())
		for idx, h := range m.rawHosts {
			if h.Expanded && !h.IsContainer {
				cmds = append(cmds, scanDockerContainers(m.rawHosts[idx], idx, true))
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
		m.list.SetWidth(msg.Width)
		listHeight := msg.Height - 13 // Room for header + two-row help bar
		if listHeight < 4 {
			listHeight = 4
		}
		m.list.SetHeight(listHeight)
		m.historyList.SetWidth(msg.Width)
		m.historyList.SetHeight(msg.Height - 8)
		m.filepicker.Height = msg.Height - 8
		if m.state == stateForm {
			m.clampFormScroll()
		}
		return m, nil
	case tea.KeyMsg:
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
			next, cmd := m.updateForm(msg)
			// Clamp here rather than in View so scroll and focus changes from
			// any handler above settle on the real model.
			if fm, ok := next.(model); ok {
				fm.clampFormScroll()
				return fm, cmd
			}
			return next, cmd
		case stateGroupPrompt:
			return m.updateGroupPrompt(msg)
		case stateHistory:
			return m.updateHistory(msg)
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
		m.list, cmd = m.list.Update(msg)
	case stateFilePicker:
		m.filepicker, cmd = m.filepicker.Update(msg)
	case stateForm:
		if m.form.focusIndex >= 0 && m.form.focusIndex < len(m.form.inputs) {
			if !(m.form.focusIndex == fieldKeyFile && m.form.keyPickFocus) {
				m.form.inputs[m.form.focusIndex], cmd = m.form.inputs[m.form.focusIndex].Update(msg)
			}
		}
	case stateGroupPrompt:
		m.groupPrompt.input, cmd = m.groupPrompt.input.Update(msg)
	case stateHistory:
		m.historyList, cmd = m.historyList.Update(msg)
	}
	return m, cmd
}
