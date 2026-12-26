package main

import (
	"fmt"

	"github.com/charmbracelet/bubbles/list"
	tea "github.com/charmbracelet/bubbletea"
)

func (m model) updateList(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if g, ok := m.list.SelectedItem().(groupItem); ok && g.ID == "__pinned__" && m.list.FilterState() != list.Filtering {
		switch msg.String() {
		case "d", "x", "r", "shift+up", "shift+down":
			return m, nil
		}
	}
	if m.list.FilterState() == list.Filtering {
		before := m.list.FilterValue()
		var cmd tea.Cmd
		m.list, cmd = m.list.Update(msg)
		if m.list.FilterState() == list.Filtering && before != m.list.FilterValue() {
			m.list.ResetSelected()
			m.refreshList()
		}
		// Filter cancelled — restore actual expansion state.
		if m.list.FilterState() == list.Unfiltered {
			m.refreshList()
		}
		return m, cmd
	}
	if m.listDelete.armed && msg.String() != "d" && msg.String() != "x" && msg.String() != "esc" {
		m.clearListDeleteConfirm()
	}
	// Reveal the search result in its group so new children are visible
	// even when their names do not match the host query.
	if m.list.FilterState() == list.FilterApplied && !m.listDelete.armed {
		switch msg.String() {
		case "esc", " ", "right", "ctrl+d":
			selected := m.list.SelectedItem()
			switch item := selected.(type) {
			case Host:
				if item.IsContainer && msg.String() != "esc" {
					break
				}
				m.revealHost(item)
			case groupItem:
				m.list.ResetFilter()
				m.refreshList()
				m.reselectItem(item.ID, true)
			}
			if msg.String() == "esc" && selected != nil {
				return m, nil
			}
		}
	}
	switch msg.String() {
	case "ctrl+c":
		m.quitting = true
		return m, tea.Quit
	case "esc":
		if m.listDelete.armed {
			m.clearListDeleteConfirm()
			return m, nil
		}
	case "q":
		m.quitting = true
		return m, tea.Quit
	case "n":
		m.clearListDeleteConfirm()
		m.state = stateForm
		m.form.selectedHost = nil
		m.form.inputs = newFormInputs()
		m.resetForm()
		m.buildGroupOptions("")
		m.captureFormValues()
		return m, m.focusInputs()
	case "enter", " ":
		switch i := m.list.SelectedItem().(type) {
		case groupItem:
			for idx := range m.rawGroups {
				if m.rawGroups[idx].ID == i.ID {
					m.rawGroups[idx].Expanded = !m.rawGroups[idx].Expanded
					m.refreshList()
					return m, nil
				}
			}
		case Host:
			if i.IsContainer {
				return m.connectToHost(i)
			}
			if msg.String() == " " {
				for idx, h := range m.rawHosts {
					if h.ID == i.ID {
						m.rawHosts[idx].Expanded = !m.rawHosts[idx].Expanded
						if m.rawHosts[idx].Expanded && len(h.Containers) == 0 {
							m.refreshList()
							cmd := m.startScan(idx, false)
							return m, cmd
						}
						m.refreshList()
						return m, nil
					}
				}
			}
			if msg.String() == "enter" {
				return m.connectToHost(i)
			}
		}
	case "right":
		if g, ok := m.list.SelectedItem().(groupItem); ok {
			for idx := range m.rawGroups {
				if m.rawGroups[idx].ID == g.ID {
					if !m.rawGroups[idx].Expanded {
						m.rawGroups[idx].Expanded = true
						m.refreshList()
					}
					return m, nil
				}
			}
		}
		if i, ok := m.list.SelectedItem().(Host); ok && !i.IsContainer {
			for idx, h := range m.rawHosts {
				if h.ID == i.ID {
					if !h.Expanded {
						m.rawHosts[idx].Expanded = true
						if len(h.Containers) == 0 {
							m.refreshList()
							cmd := m.startScan(idx, false)
							return m, cmd
						}
						m.refreshList()
					}
					return m, nil
				}
			}
		}
	case "left":
		if g, ok := m.list.SelectedItem().(groupItem); ok {
			for idx := range m.rawGroups {
				if m.rawGroups[idx].ID == g.ID {
					if m.rawGroups[idx].Expanded {
						m.rawGroups[idx].Expanded = false
						m.refreshList()
					}
					return m, nil
				}
			}
		}
		if i, ok := m.list.SelectedItem().(Host); ok && !i.IsContainer {
			for idx, h := range m.rawHosts {
				if h.ID == i.ID {
					if h.Expanded {
						m.rawHosts[idx].Expanded = false
						m.refreshList()
					}
					return m, nil
				}
			}
		}
	case "ctrl+d":
		if i, ok := m.list.SelectedItem().(Host); ok && !i.IsContainer {
			idx := findHostIndexByID(m.rawHosts, i.ID)
			if idx != -1 {
				m.rawHosts[idx].Expanded = true
				m.refreshList()
				cmd := m.startScan(idx, false)
				return m, cmd
			}
		}
	case "e":
		if i, ok := m.list.SelectedItem().(Host); ok && !i.IsContainer {
			m.clearListDeleteConfirm()
			m.state = stateForm
			m.form.selectedHost = &i
			m.form.inputs = newFormInputs()
			m.populateForm(i)
			return m, m.focusInputs()
		}
	case "c":
		if i, ok := m.list.SelectedItem().(Host); ok && !i.IsContainer {
			m.clearListDeleteConfirm()
			clone := i
			clone.Alias = "Copy of " + i.Alias
			clone.Containers = nil
			clone.Expanded = false
			m.state = stateForm
			m.form.selectedHost = nil
			m.form.inputs = newFormInputs()
			m.populateForm(clone)
			return m, m.focusInputs()
		}
	case "d":
		if index := m.list.Index(); index >= 0 && len(m.list.Items()) > 0 {
			if g, ok := m.list.SelectedItem().(groupItem); ok {
				if !m.listDelete.armed || m.listDelete.id != g.ID || m.listDelete.kind != "group" {
					m.listDelete = listDeleteState{armed: true, id: g.ID, kind: "group", label: g.Name}
					return m, nil
				}
				if err := m.deleteGroupByID(g.ID); err != nil {
					m.status.message = fmt.Sprintf("Failed to save group deletion: %v", err)
					m.status.isError = true
					m.status.version++
					return m, statusClearCmd(m.status.version)
				}
				m.clearListDeleteConfirm()
				return m, nil
			}
			if i, ok := m.list.SelectedItem().(Host); ok && !i.IsContainer {
				if !m.listDelete.armed || m.listDelete.id != i.ID || m.listDelete.kind != "host" {
					m.listDelete = listDeleteState{armed: true, id: i.ID, kind: "host", label: i.Alias}
					return m, nil
				}
				snapshot := m.snapshot()
				for idx, h := range m.rawHosts {
					if h.ID == i.ID {
						m.rawHosts = append(m.rawHosts[:idx], m.rawHosts[idx+1:]...)
						break
					}
				}
				m.refreshList()
				if err := m.save(); err != nil {
					m.restoreSnapshot(snapshot)
					m.status.message = fmt.Sprintf("Failed to save host deletion: %v", err)
					m.status.isError = true
					m.status.version++
					return m, statusClearCmd(m.status.version)
				}
				m.clearListDeleteConfirm()
			}
		}
	case "p":
		if i, ok := m.list.SelectedItem().(Host); ok && !i.IsContainer {
			idx := findHostIndexByID(m.rawHosts, i.ID)
			if idx != -1 {
				snapshot := m.snapshot()
				m.rawHosts[idx].Pinned = !m.rawHosts[idx].Pinned
				if i.Pinned && m.list.FilterState() == list.Unfiltered {
					m.revealHost(m.rawHosts[idx])
				} else {
					m.refreshList()
				}
				if err := m.save(); err != nil {
					m.restoreSnapshot(snapshot)
					m.status.message = fmt.Sprintf("Failed to save: %v", err)
					m.status.isError = true
					m.status.version++
					return m, statusClearCmd(m.status.version)
				}
			}
		}
	case "i":
		imported, skipped, err := importSSHConfig(m.rawHosts)
		if err != nil {
			m.status.message = err.Error()
			m.status.isError = true
			m.status.version++
			return m, statusClearCmd(m.status.version)
		}
		snapshot := m.snapshot()
		m.rawHosts = append(m.rawHosts, imported...)
		m.refreshList()
		if err := m.save(); err != nil {
			m.restoreSnapshot(snapshot)
			m.status.message = fmt.Sprintf("Imported %d hosts but failed to save: %v", len(imported), err)
			m.status.isError = true
			m.status.version++
			return m, statusClearCmd(m.status.version)
		}
		m.status.message = fmt.Sprintf("Imported %d hosts (%d skipped)", len(imported), skipped)
		m.status.isError = false
		m.status.version++
		return m, statusClearCmd(m.status.version)
	case "ctrl+t":
		if h, ok := m.list.SelectedItem().(Host); ok && !h.IsContainer && m.checkingHost == "" {
			m.checkingHost = h.Alias
			return m, checkAvailability(h)
		}
		return m, nil
	case "h":
		m.rebuildHistoryList()
		m.state = stateHistory
		return m, nil
	case "K":
		return m.openRotation()
	case "?":
		m.helpOpen = true
		return m, nil
	case "a":
		m.about.open = true
		m.about.frame = 0
		return m, aboutTick()
	case "g":
		m.openGroupPrompt("create", "", "")
		return m, nil
	case "r":
		if g, ok := m.list.SelectedItem().(groupItem); ok {
			m.openGroupPrompt("rename", g.ID, g.Name)
			return m, nil
		}
	case "shift+up":
		if msg := m.moveItem(-1); msg != "" {
			m.status.message = msg
			m.status.isError = true
		}
		m.status.version++
		var clearCmd tea.Cmd
		if m.status.message != "" {
			clearCmd = statusClearCmd(m.status.version)
		}
		return m, clearCmd
	case "shift+down":
		if msg := m.moveItem(+1); msg != "" {
			m.status.message = msg
			m.status.isError = true
		}
		m.status.version++
		var clearCmd tea.Cmd
		if m.status.message != "" {
			clearCmd = statusClearCmd(m.status.version)
		}
		return m, clearCmd
	case "x":
		if g, ok := m.list.SelectedItem().(groupItem); ok {
			if !m.listDelete.armed || m.listDelete.id != g.ID || m.listDelete.kind != "group" {
				m.listDelete = listDeleteState{armed: true, id: g.ID, kind: "group", label: g.Name}
				return m, nil
			}
			if err := m.deleteGroupByID(g.ID); err != nil {
				m.status.message = fmt.Sprintf("Failed to save group deletion: %v", err)
				m.status.isError = true
				m.status.version++
				return m, statusClearCmd(m.status.version)
			}
			m.clearListDeleteConfirm()
			return m, nil
		}
	}
	// Unhandled key — forward to the list widget (navigation, search, etc.)
	prevFilterState := m.list.FilterState()
	// Entering filter mode: pre-load all hosts so collapsed groups are searchable.
	if prevFilterState == list.Unfiltered && msg.String() == "/" {
		m.list.SetItems(flattenAll(m.rawGroups, m.rawHosts))
	}
	var cmd tea.Cmd
	m.list, cmd = m.list.Update(msg)
	// Filter cleared from FilterApplied state — restore actual expansion.
	if prevFilterState != list.Unfiltered && m.list.FilterState() == list.Unfiltered {
		m.refreshList()
	}
	return m, cmd
}
