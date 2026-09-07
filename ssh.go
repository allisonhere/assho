package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

type scanDockerMsg struct {
	hostID     string
	hostIndex  int
	containers []Host
	err        error
	background bool // true for automatic refresh scans
}

type testConnectionMsg struct {
	err error
}

func testConnection(h Host) tea.Cmd {
	if allowInsecureTest() {
		return testConnectionTrusted(h)
	}
	return checkHostTrustCmd(pendingSSHAction{kind: sshActionTest, host: h, trustHost: h})
}

func testConnectionTrusted(h Host) tea.Cmd {
	return func() tea.Msg { return testConnectionMsg{err: runSSHTest(h, "exit")} }
}

func runSSHTest(h Host, remoteCmd string) error {
	if h.Hostname == "" {
		return fmt.Errorf("hostname required")
	}
	port := h.Port
	if port == "" {
		port = "22"
	}
	user := h.User
	if user == "" {
		user = os.Getenv("USER")
		if user == "" {
			return fmt.Errorf("user required")
		}
	}

	args := []string{
		"-o", "ConnectTimeout=5",
		"-o", "NumberOfPasswordPrompts=1",
		"-o", "PreferredAuthentications=publickey,password,keyboard-interactive",
	}
	if allowInsecureTest() {
		args = append(args, "-o", "StrictHostKeyChecking=no", "-o", "UserKnownHostsFile=/dev/null")
	} else {
		args = append(args, "-o", "StrictHostKeyChecking=yes")
	}
	if user != "" {
		args = append(args, "-l", user)
	}
	if port != "" {
		args = append(args, "-p", port)
	}
	if h.IdentityFile != "" {
		args = append(args, "-i", expandPath(h.IdentityFile))
	}
	if h.ProxyJump != "" {
		args = append(args, "-J", h.ProxyJump)
	}
	args = append(args, h.Hostname, remoteCmd)

	binary := "ssh"
	cmdArgs := args
	// Prefer key-based auth when an identity file is configured.
	// Only use sshpass when password is set and no key file is provided.
	if h.Password != "" && strings.TrimSpace(h.IdentityFile) == "" {
		sshpassPath, err := exec.LookPath("sshpass")
		if err != nil {
			return fmt.Errorf("password provided but sshpass not installed")
		}
		binary = sshpassPath
		cmdArgs = append([]string{"-e", "ssh"}, args...)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, cmdArgs...)
	if h.Password != "" && binary != "ssh" {
		cmd.Env = append(os.Environ(), "SSHPASS="+h.Password)
	}
	output, err := cmd.CombinedOutput()
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return fmt.Errorf("connection test timed out")
		}
		out := strings.TrimSpace(string(output))
		if out == "" {
			out = err.Error()
		}
		return fmt.Errorf("%s", out)
	}
	return nil
}

func scanDockerContainers(h Host, index int, background bool) tea.Cmd {
	return checkHostTrustCmd(pendingSSHAction{kind: sshActionScan, host: h, trustHost: h, hostIndex: index, background: background})
}

func scanDockerContainersTrusted(h Host, index int, background bool) tea.Cmd {
	return func() tea.Msg {
		// Run ssh command to get docker containers
		// docker ps --format "{{.ID}}\t{{.Names}}\t{{.Image}}"
		cmdStr := `docker ps --format "{{.ID}}` + "\t" + `{{.Names}}` + "\t" + `{{.Image}}"`

		args := []string{
			"-o", "BatchMode=yes",
			"-o", "ConnectTimeout=5",
			"-o", "StrictHostKeyChecking=yes",
		}
		args = append(args, h.Hostname)
		if h.User != "" {
			args = append([]string{"-l", h.User}, args...)
		}
		if h.Port != "" {
			args = append([]string{"-p", h.Port}, args...)
		}
		if h.IdentityFile != "" {
			args = append([]string{"-i", expandPath(h.IdentityFile)}, args...)
		}
		if h.ProxyJump != "" {
			args = append([]string{"-J", h.ProxyJump}, args...)
		}
		finalCmd := "ssh"
		sshArgs := append(args, cmdStr)

		if h.Password != "" {
			sshpassPath, err := exec.LookPath("sshpass")
			if err == nil {
				sshArgs = append([]string{"-e", "ssh"}, sshArgs...)
				finalCmd = sshpassPath
			}
		}

		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, finalCmd, sshArgs...)
		if h.Password != "" && finalCmd != "ssh" {
			cmd.Env = append(os.Environ(), "SSHPASS="+h.Password)
		}
		output, err := cmd.CombinedOutput()
		if err != nil {
			if ctx.Err() == context.DeadlineExceeded {
				return scanDockerMsg{hostID: h.ID, hostIndex: index, err: fmt.Errorf("scan timed out"), background: background}
			}
			return scanDockerMsg{hostID: h.ID, hostIndex: index, err: fmt.Errorf("scan failed: %v", err), background: background}
		}

		var containers []Host
		lines := strings.Split(string(output), "\n")
		for _, line := range lines {
			if strings.TrimSpace(line) == "" {
				continue
			}
			parts := strings.Split(line, "\t")
			if len(parts) >= 2 {
				name := parts[1]
				containers = append(containers, Host{
					ID:          newHostID(),
					Alias:       name,
					Hostname:    name,
					User:        "root",
					IsContainer: true,
					ParentID:    h.ID,
				})
			}
		}
		return scanDockerMsg{hostID: h.ID, hostIndex: index, containers: containers, background: background}
	}
}

func buildSSHArgs(h Host, forceTTY bool, remoteCmd string) []string {
	return buildSSHArgsWithTrust(h, forceTTY, remoteCmd, false)
}

func buildTrustedSSHArgs(h Host, forceTTY bool, remoteCmd string) []string {
	return buildSSHArgsWithTrust(h, forceTTY, remoteCmd, true)
}

func buildSSHArgsWithTrust(h Host, forceTTY bool, remoteCmd string, strictHostKey bool) []string {
	args := []string{}
	if strictHostKey {
		args = append(args, "-o", "StrictHostKeyChecking=yes")
	}
	if forceTTY {
		args = append(args, "-t")
	}
	if h.ForwardAgent {
		args = append(args, "-A")
	}
	if h.User != "" {
		args = append(args, "-l", h.User)
	}
	if h.Port != "" {
		args = append(args, "-p", h.Port)
	}
	if h.IdentityFile != "" {
		args = append(args, "-i", expandPath(h.IdentityFile))
	}
	if h.ProxyJump != "" {
		args = append(args, "-J", h.ProxyJump)
	}
	if h.LocalForward != "" {
		args = append(args, "-L", h.LocalForward)
	}
	args = append(args, h.Hostname)
	if remoteCmd != "" {
		args = append(args, remoteCmd)
	}
	return args
}

func buildSSHCommand(password string, sshArgs []string) (string, []string, []string, bool) {
	if password == "" {
		return "ssh", sshArgs, nil, true
	}
	sshpassPath, err := exec.LookPath("sshpass")
	if err != nil {
		return "ssh", sshArgs, nil, false
	}
	return sshpassPath, append([]string{"-e", "ssh"}, sshArgs...), []string{"SSHPASS=" + password}, true
}

func formatTestStatus(err error) (string, bool) {
	if err == nil {
		return "Connection successful", true
	}
	msg := err.Error()
	if strings.Contains(msg, "REMOTE HOST IDENTIFICATION HAS CHANGED") {
		return "Host key mismatch in ~/.ssh/known_hosts. Refusing to connect.", false
	}
	if strings.Contains(msg, "REVOKED HOST KEY") {
		return "Host key is revoked in ~/.ssh/known_hosts.", false
	}
	if strings.Contains(msg, "Host key verification failed") ||
		strings.Contains(msg, "authenticity of host") ||
		strings.Contains(msg, "No RSA host key is known") {
		return "Host key is unknown. Retry the action to review its fingerprint.", false
	}
	return msg, false
}
