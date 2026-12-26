package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/bubbles/list"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

func TestDashboardRefreshTracksContainerAndHistory(t *testing.T) {
	hosts := []Host{{ID: "a", Expanded: true}, {ID: "b", Expanded: true, Containers: []Host{{ID: "stable", Alias: "web", IsContainer: true}}}}
	m := model{rawHosts: hosts, list: newTestListModel(nil, hosts), historyList: newTestHistoryListModel(), history: []HistoryEntry{{HostID: "stable"}}}
	m.list.Select(2)
	for _, msg := range []scanDockerMsg{
		{hostID: "a", containers: []Host{{ID: "other", Alias: "web", IsContainer: true}}},
		{hostID: "b", containers: []Host{{ID: "db", Alias: "db", IsContainer: true}, {ID: "new", Alias: "web", IsContainer: true}}},
	} {
		next, _ := m.Update(msg)
		m = next.(model)
		if h := m.list.SelectedItem().(Host); h.ID != "stable" || h.ParentID != "b" {
			t.Fatalf("selection moved to %+v", h)
		}
	}
	m.rebuildHistoryList()
	if h := m.historyList.SelectedItem().(Host); h.ParentID != "b" {
		t.Fatal("history lost parent")
	}
}

func TestSearchRevealAndRetry(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	groups := []Group{{ID: "g", Name: "group"}}
	hosts := []Host{{ID: "a", Alias: "other"}, {ID: "b", Alias: "target", GroupID: "g"}}
	m := model{historyList: newTestHistoryListModel(), rawGroups: groups, rawHosts: hosts, list: newTestListModel(groups, hosts)}
	send := func(msg tea.Msg) tea.Cmd { next, cmd := m.Update(msg); m = next.(model); return cmd }
	for _, r := range "/target" {
		send(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	send(tea.KeyMsg{Type: tea.KeyEnter})
	send(scanDockerMsg{hostID: "a", background: true})
	send(list.FilterMatchesMsg{})
	if h, ok := m.list.SelectedItem().(Host); !ok || h.ID != "b" {
		t.Fatalf("filtered selection = %#v", m.list.SelectedItem())
	}
	if send(tea.KeyMsg{Type: tea.KeySpace}) == nil || !m.rawGroups[0].Expanded || !m.scanning {
		t.Fatal("did not reveal and scan result")
	}
	if send(tea.KeyMsg{Type: tea.KeyCtrlD}) != nil {
		t.Fatal("duplicate scan")
	}
	send(tea.WindowSizeMsg{Width: 40, Height: 14})
	send(scanDockerMsg{hostID: "b", err: errors.New("permission denied")})
	if m.scanning || !strings.Contains(m.View(), "Ctrl+D") || lipgloss.Width(m.View()) > 40 || lipgloss.Height(m.View()) > 14 {
		t.Fatal(m.View())
	}
	if send(tea.KeyMsg{Type: tea.KeyCtrlD}) == nil {
		t.Fatal("retry unavailable")
	}
	send(scanDockerMsg{hostID: "b"})
	send(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("p")})
	if h := m.list.SelectedItem().(Host); h.ID != "b" || !h.Pinned {
		t.Fatal("pin changed target")
	}
}

func TestImportedSettingsReachBothShells(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	path := filepath.Join(dir, "config")
	if err := os.WriteFile(path, []byte("Host app\n HostName server.invalid\n IdentityFile \"~/.ssh/test key\"\n ProxyJump jump\n LocalForward 127.0.0.1:8000 localhost:80\n"), 0600); err != nil {
		t.Fatal(err)
	}
	hosts, err := parseSSHConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, build := range []func(Host, bool, string) []string{buildSSHArgs, buildTrustedSSHArgs} {
		args := strings.Join(build(hosts[0], true, "docker exec"), "|")
		if !strings.Contains(args, "-i|"+dir+"/.ssh/test key|-J|jump|-L|127.0.0.1:8000:localhost:80|server.invalid|docker exec") {
			t.Fatal(args)
		}
	}
	var out bytes.Buffer
	fprintSSHConfig(&out, hosts)
	if !strings.Contains(out.String(), "LocalForward 127.0.0.1:8000 localhost:80") {
		t.Fatal(out.String())
	}
}

func TestRotationStopsAtFailedCheckpoint(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	m := initialModel()
	if err := os.MkdirAll(filepath.Dir(rotationDirectory()), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rotationDirectory(), nil, 0600); err != nil {
		t.Fatal(err)
	}
	m.rotation.run = &rotationRun{ID: "run", NewIdentity: "replacement", Hosts: []rotationHostResult{{HostID: m.rawHosts[0].ID, Stage: stageVerify}}}
	next, cmd := m.finishRotationStep(rotationStepMsg{stage: stageVerify})
	got := next.(model)
	if cmd != nil || got.rotation.phase != rotationSummary || !strings.Contains(got.rotation.errorText, "journal") || got.rawHosts[0].IdentityFile != "" {
		t.Fatal("advanced past failed journal write")
	}
}

func TestResumeSkipsFailedHostAndRejectsChangedTarget(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	m := initialModel()
	m.rotation.resumeRun = &rotationRun{ID: "resume", Hosts: []rotationHostResult{
		{Status: rotationFailed},
		{HostID: m.rawHosts[0].ID, Target: "original.invalid", Stage: stageRemove, Status: rotationWorking},
	}}
	next, cmd := m.updateRotation(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("r")})
	m = next.(model)
	if m.rotation.run.Current != 1 || cmd == nil {
		t.Fatal("did not resume second host")
	}
	step, ok := cmd().(rotationStepMsg)
	if !ok || step.err == nil || !strings.Contains(step.err.Error(), "target changed") {
		t.Fatalf("unexpected step %+v", step)
	}
	next, cmd = m.finishRotationStep(step)
	if cmd != nil || next.(model).rotation.run.Hosts[1].Status != rotationCleanupRequired {
		t.Fatal("missing cleanup warning")
	}
}

func TestEmptyDashboardAndResize(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	m := initialModel()
	m.rawHosts = nil
	m.refreshList()
	for _, size := range []tea.WindowSizeMsg{{Width: 80, Height: 24}, {Width: 36, Height: 12}, {Width: 120, Height: 32}} {
		next, _ := m.Update(size)
		m = next.(model)
		v := m.View()
		if !strings.Contains(v, "new host") || !strings.Contains(v, "import") || lipgloss.Width(v) > size.Width || lipgloss.Height(v) > size.Height {
			t.Fatal(v)
		}
	}
}
