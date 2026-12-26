package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func mockSSH(t *testing.T, script string) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("PATH", dir)
	t.Setenv("SSH_AUTH_SOCK", "")
	if err := os.WriteFile(filepath.Join(dir, "ssh"), []byte("#!/bin/sh\necho \"$@\" >> \"$HOME/calls\"\n"+script), 0700); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestRotationRollbackFailureAdvancesAndPersists(t *testing.T) {
	dir := mockSSH(t, "echo denied >&2; exit 1")
	pub := writeTestKey(t, dir, "new.pub")
	m := initialModel()
	m.rawHosts = []Host{{ID: "one", Hostname: "one.invalid", IdentityFile: "old"}, {ID: "two", Hostname: "two.invalid"}}
	run := &rotationRun{ID: "rollback", NewPublicKey: pub, NewIdentity: "new", Hosts: []rotationHostResult{{HostID: "one", Stage: stageInstall}, {HostID: "two"}}}
	m.rotation.run = run
	next, cmd := m.finishRotationStep(rotationStepMsg{stage: stageInstall, err: errors.New("install interrupted")})
	if cmd == nil {
		t.Fatal("missing rollback")
	}
	next, cmd = next.(model).finishRotationStep(cmd().(rotationStepMsg))
	if cmd == nil || next.(model).rawHosts[0].IdentityFile != "old" {
		t.Fatal("failed host changed config or blocked the next host")
	}
	saved, err := newestIncompleteRotation()
	if err != nil || saved == nil || saved.Current != 1 || saved.Hosts[1].Stage != stagePreflight {
		t.Fatalf("checkpoint %+v, %v", saved, err)
	}
	failed := saved.Hosts[0]
	if failed.Status != rotationCleanupRequired || !strings.Contains(failed.Error, "denied") || !strings.Contains(failed.Error, "install interrupted") {
		t.Fatalf("lost failure details %+v", failed)
	}
}

func TestRotationResumeAroundConfigWrite(t *testing.T) {
	for _, tc := range []struct {
		identity string
		want     rotationStage
	}{{"old", stageVerify}, {"new", stageRemove}} {
		t.Run(tc.identity, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			m := initialModel()
			m.rawHosts = []Host{{ID: "one", Hostname: "one.invalid", IdentityFile: tc.identity}}
			run := &rotationRun{ID: "resume", NewIdentity: "new", Hosts: []rotationHostResult{{HostID: "one", OldIdentity: "old", Target: "one.invalid", Status: rotationWorking, Stage: stageUpdate}}}
			if err := saveRotationRun(run); err != nil {
				t.Fatal(err)
			}
			next, _ := m.openRotation()
			next, cmd := next.(model).updateRotation(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("r")})
			if cmd == nil || next.(model).rotation.run.Hosts[0].Stage != tc.want {
				t.Fatalf("wrong resume stage, expected %s", tc.want)
			}
		})
	}
}

func TestRotationPreservesPreexistingReplacement(t *testing.T) {
	dir := mockSSH(t, "exit 1")
	h := Host{Hostname: "one.invalid", IdentityFile: "old"}
	run := &rotationRun{ID: "verify", NewIdentity: "new", NewPublicKey: writeTestKey(t, dir, "new.pub"), Hosts: []rotationHostResult{{NewPreexisting: true}}}
	msg := executeRotationStage(h, run, 0, stageVerify)
	calls, err := os.ReadFile(filepath.Join(dir, "calls"))
	if err != nil || msg.err == nil || msg.rollbackTried || strings.Count(string(calls), "\n") != 1 {
		t.Fatal("unexpected rollback", string(calls), err)
	}
}

func TestContainerParentSearch(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	m := initialModel()
	m.rawGroups = []Group{{ID: "g"}}
	m.rawHosts = nil
	for _, alias := range []string{"east", "west"} {
		m.rawHosts = append(m.rawHosts, Host{ID: alias, GroupID: "g", Alias: alias, Hostname: alias + ".invalid", Containers: []Host{{IsContainer: true, ID: "web-" + alias, Alias: "web", Hostname: "web"}}})
	}
	m.refreshList()
	for _, r := range "/web west" {
		next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		m = next.(model)
	}
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(model)
	h, ok := m.list.SelectedItem().(Host)
	if !ok || !h.IsContainer || h.ParentID != "west" || !strings.Contains(h.FilterValue(), "west.invalid") {
		t.Fatalf("wrong result %+v", h)
	}
}

func TestOnDemandAvailability(t *testing.T) {
	dir := mockSSH(t, "exit 0")
	t.Setenv("ASSHO_INSECURE_TEST", "1")
	m := initialModel()
	next, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m = next.(model)
	if !strings.Contains(m.View(), "import SSH config") || !strings.Contains(m.View(), "new host") {
		t.Fatal(m.View())
	}
	m.rawHosts[0].ProxyJump = "relay"
	m.rawHosts[0].LocalForward = "8000:localhost:80"
	m.rawHosts[0].Password = "private"
	m.refreshList()
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlT})
	if cmd == nil || next.(model).checkingHost == "" {
		t.Fatal("no pending indicator")
	}
	next, _ = next.(model).Update(cmd())
	if !strings.Contains(next.(model).status.message, "SSH reachable") {
		t.Fatal(next.(model).status.message)
	}
	calls, err := os.ReadFile(filepath.Join(dir, "calls"))
	args := string(calls)
	if err != nil || !strings.Contains(args, "BatchMode=yes") || !strings.Contains(args, "StrictHostKeyChecking=yes") || !strings.Contains(args, "-J relay") || strings.Contains(args, "private") || strings.Contains(args, "-L ") {
		t.Fatal(args, err)
	}
}

func TestConnectionHints(t *testing.T) {
	for raw, hint := range map[string]string{"Connection refused": "port", "Permission denied (publickey)": "key", "Could not resolve hostname demo": "DNS", "connection timed out": "VPN", "permission denied on Docker socket": "Docker permissions"} {
		detail, ok := formatTestStatus(errors.New(raw))
		if ok || !strings.Contains(detail, hint) || !strings.Contains(detail, raw) {
			t.Errorf("%q: %s", raw, detail)
		}
	}
}

func TestRotationRemovalReplayKeepsOriginalBackup(t *testing.T) {
	dir := mockSSH(t, `case "$*" in
 *"sh -s") PATH=/usr/bin:/bin exec /bin/sh -s ;;
 *"true") exit 0 ;;
 *) exit 1 ;;
 esac`)
	if err := os.Mkdir(filepath.Join(dir, ".ssh"), 0700); err != nil {
		t.Fatal(err)
	}
	auth := filepath.Join(dir, ".ssh", "authorized_keys")
	remaining := "ssh-ed25519 AAAAReplacement test\n"
	before := testPublicKey + remaining
	if err := os.WriteFile(auth, []byte(before), 0600); err != nil {
		t.Fatal(err)
	}
	old := strings.TrimSuffix(writeTestKey(t, dir, "old.pub"), ".pub")
	run := &rotationRun{ID: "replay", NewIdentity: "new", Hosts: []rotationHostResult{{OldIdentity: old}}}
	for range 2 {
		msg := executeRotationStage(Host{Hostname: "demo.invalid", IdentityFile: "new"}, run, 0, stageRemove)
		if msg.err != nil {
			t.Fatal(msg.err)
		}
		for path, want := range map[string]string{auth: remaining, msg.backupPath: before} {
			got, err := os.ReadFile(path)
			if err != nil || string(got) != want {
				t.Fatal(path, err, string(got))
			}
		}
	}
}

func TestResumeCannotRemoveAfterFailedFreshLogin(t *testing.T) {
	dir := mockSSH(t, "exit 1")
	run := &rotationRun{ID: "retry", NewIdentity: "new", Hosts: []rotationHostResult{{OldIdentity: "old"}}}
	msg := executeRotationStage(Host{Hostname: "demo.invalid", IdentityFile: "new"}, run, 0, stageRemove)
	calls, err := os.ReadFile(filepath.Join(dir, "calls"))
	if err != nil || msg.err == nil || !strings.Contains(string(calls), "ControlPath=none") || strings.Contains(string(calls), "sh -s") {
		t.Fatal(msg.err, err, string(calls))
	}
}
