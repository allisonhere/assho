package main

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestFormQuestionMarkInput(t *testing.T) {
	for _, control := range []formControl{controlPassword, controlNotes} {
		m := model{form: formState{inputs: newFormInputs()}}
		m.resetForm()
		m.form.focus = control
		m.focusInputs()
		result, _ := m.updateForm(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
		got := result.(model)
		field, _ := fieldForFormControl(control)
		if got.helpOpen || got.form.inputs[field].Value() != "?" {
			t.Fatalf("question mark not entered for control %v", control)
		}
	}
}

func TestFormDiscardAndHistoryReturn(t *testing.T) {
	m := model{state: stateForm, form: formState{inputs: newFormInputs()}, historyList: newTestHistoryListModel()}
	m.resetForm()
	m.form.returnState = stateHistory
	m.form.inputs[fieldAlias].SetValue("changed")
	result, _ := m.updateForm(tea.KeyMsg{Type: tea.KeyEsc})
	m = result.(model)
	if m.state != stateForm || !m.form.discardArmed {
		t.Fatal("changed form exited without confirmation")
	}
	result, _ = m.updateForm(tea.KeyMsg{Type: tea.KeyEsc})
	m = result.(model)
	if m.state != stateForm || m.form.discardArmed || m.form.inputs[fieldAlias].Value() != "changed" {
		t.Fatal("cancelling discard did not preserve edits")
	}
	result, _ = m.updateForm(tea.KeyMsg{Type: tea.KeyEsc})
	m = result.(model)
	result, _ = m.updateForm(tea.KeyMsg{Type: tea.KeyEnter})
	if result.(model).state != stateHistory {
		t.Fatal("discard did not return to history")
	}
}

func TestHistoryEditSaveAndCancel(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("ASSHO_STORE_PASSWORD", "0")
	for _, save := range []bool{false, true} {
		h := Host{ID: "host", Alias: "web", Hostname: "example.com", Port: "22"}
		m := model{
			state: stateHistory, rawHosts: []Host{h},
			history: []HistoryEntry{{HostID: h.ID, Alias: h.Alias}},
			form:    formState{inputs: newFormInputs()},
			list:    newTestListModel(nil, []Host{h}), historyList: newTestHistoryListModel(),
		}
		m.rebuildHistoryList()
		result, _ := m.updateHistory(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'e'}})
		m = result.(model)
		key := tea.KeyMsg{Type: tea.KeyEsc}
		if save {
			m.form.inputs[fieldAlias].SetValue("renamed")
			key = tea.KeyMsg{Type: tea.KeyCtrlS}
		}
		result, _ = m.updateForm(key)
		m = result.(model)
		if m.state != stateHistory {
			t.Fatalf("save=%v: did not return to history: %s", save, m.form.formError)
		}
		if save && m.historyList.SelectedItem().(Host).Alias != "renamed" {
			t.Fatal("history did not show saved edit")
		}
	}
}

func TestDockerResultPreservesHostAndCollapse(t *testing.T) {
	m := model{rawHosts: []Host{{ID: "other"}, {ID: "target"}}, list: newTestListModel(nil, nil)}
	result, _ := m.Update(scanDockerMsg{hostID: "target", hostIndex: 0, containers: []Host{{ID: "container"}}, background: true})
	m = result.(model)
	if len(m.rawHosts[0].Containers) != 0 || len(m.rawHosts[1].Containers) != 1 || m.rawHosts[1].Expanded {
		t.Fatal("scan changed the wrong host or reopened a collapsed host")
	}
	result, _ = m.Update(scanDockerMsg{hostID: "deleted", hostIndex: 0, containers: []Host{{ID: "stale"}}})
	if len(result.(model).rawHosts[0].Containers) != 0 {
		t.Fatal("deleted host scan applied to another host")
	}
}

func TestDashboardSpaceExpandsAndScans(t *testing.T) {
	m := model{rawHosts: []Host{{ID: "host"}}, list: newTestListModel(nil, nil)}
	m.list.SetItems(flattenHosts(nil, m.rawHosts))
	result, cmd := m.updateList(tea.KeyMsg{Type: tea.KeySpace})
	got := result.(model)
	if !got.rawHosts[0].Expanded || !got.scanning || cmd == nil {
		t.Fatal("space did not expand host and start discovery")
	}
}
