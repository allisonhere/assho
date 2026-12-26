package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func writeUpgradeFixture(t *testing.T, data string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", home)
	t.Setenv("ASSHO_STORE_PASSWORD", "1")
	if err := os.MkdirAll(filepath.Dir(getConfigPath()), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(getConfigPath(), []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestUpgradeLockedKeychainEdit(t *testing.T) {
	writeUpgradeFixture(t, `{"version":2,"groups":[{"id":"g","name":"apps","expanded":true}],"hosts":[{"id":"one","group_id":"g","pinned":true,"hostname":"host.invalid","alias":"apps","password_ref":"existing","containers":[{"id":"c","alias":"web","hostname":"web","is_container":true}]}],"history":[{"host_id":"c","alias":"web","timestamp":123}]}`)
	m := initialModel()
	h := m.rawHosts[0]
	m.form.selectedHost = &h
	m.populateForm(h)
	m.form.inputs[fieldNotes].SetValue("edited")
	if err := m.saveFromForm(); err != nil {
		t.Fatal(err)
	}
	m = initialModel()
	m.rebuildHistoryList()
	saved := m.rawHosts[0]
	if saved.PasswordRef != "existing" || saved.Notes != "edited" || !saved.Pinned || saved.GroupID != "g" || len(m.history) != 1 || m.historyList.SelectedItem().(Host).ParentID != "one" {
		t.Fatal("upgrade lost host settings or history")
	}
}

func TestUnreadableConfigCannotBeOverwritten(t *testing.T) {
	for _, data := range []string{`{"hosts":`, `{"version":999,"hosts":[]}`} {
		writeUpgradeFixture(t, data)
		m := initialModel()
		if m.err == nil || m.save() == nil {
			t.Fatal("unreadable config was writable")
		}
		got, err := os.ReadFile(getConfigPath())
		if err != nil || string(got) != data {
			t.Fatal("original config changed", err)
		}
	}
}

func TestBashCompletionPreservesAlias(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash unavailable")
	}
	cmd := exec.Command(bash, "--noprofile", "--norc", "-c", bashCompletion+"\n"+`
assho() { printf '%s\n' 'Copy of prod' 'other'; }
COMP_WORDS=(assho connect C)
COMP_CWORD=2
_assho_completions
printf '%s\n' "${COMPREPLY[@]}"`)
	cmd.Env = []string{"HOME=" + t.TempDir()}
	if out, err := cmd.CombinedOutput(); err != nil || string(out) != "Copy of prod\n" {
		t.Fatalf("%v: %s", err, out)
	}
}

func TestSSHFailureFixtures(t *testing.T) {
	for _, tc := range []struct{ raw, hint string }{
		{"Network is unreachable", "network"},
		{"Your password has expired.", "Renew"},
		{"Permission denied (publickey).", "agent"},
		{"Connection reset by peer", "network"},
		{"REMOTE HOST IDENTIFICATION HAS CHANGED", "mismatch"},
	} {
		t.Run(tc.hint, func(t *testing.T) {
			mockSSH(t, "echo \"$FIXTURE_FAILURE\" >&2; exit 255")
			t.Setenv("FIXTURE_FAILURE", tc.raw)
			err := runSSHTest(Host{Hostname: "offline.invalid", User: "demo"}, "exit")
			detail, ok := formatTestStatus(err)
			if ok || !strings.Contains(detail, tc.hint) {
				t.Fatal(detail)
			}
		})
	}
}

func TestDockerMissingAndInterrupted(t *testing.T) {
	for _, script := range []string{"echo 'docker: command not found' >&2; exit 127", "kill -TERM $$"} {
		mockSSH(t, script)
		h := Host{ID: "one", Alias: "apps", Hostname: "host.invalid", Expanded: true, Containers: []Host{{ID: "cached", Alias: "web", IsContainer: true}}}
		m := model{rawHosts: []Host{h}, list: newTestListModel(nil, []Host{h})}
		m.startScan(0, false)
		next, _ := m.Update(scanDockerContainersTrusted(h, 0, false)())
		m = next.(model)
		if m.scanning || !m.status.isError || !strings.Contains(m.status.message, "Ctrl+D") || len(m.rawHosts[0].Containers) != 1 || m.startScan(0, false) == nil {
			t.Fatal("scan failed without recovery", m.status.message)
		}
	}
}
