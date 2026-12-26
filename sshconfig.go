package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// parseSSHConfig reads an SSH config file and extracts Host blocks into []Host.
// It skips wildcard patterns (e.g. Host *, Host 192.168.*) and Match blocks.
// Include directives are followed recursively.
func parseSSHConfig(path string) ([]Host, error) {
	return parseSSHConfigDepth(path, 0)
}

func parseSSHConfigDepth(path string, depth int) ([]Host, error) {
	// Bound recursion even when a cycle uses symlinks or different path spellings.
	if depth > 16 {
		return nil, fmt.Errorf("ssh config include nesting exceeds 16 levels: %s", path)
	}
	path = expandPath(path)
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("cannot open ssh config: %w", err)
	}
	defer func() { _ = f.Close() }()

	type hostBlock struct {
		patterns                []string
		hostname                string
		user                    string
		port                    string
		identity                string
		proxyJump, localForward string
	}

	var blocks []hostBlock
	var current *hostBlock
	var included []Host // hosts resolved from Include directives
	inMatch := false

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		// Split into keyword and argument(s).
		keyword, args := splitDirective(line)
		keyword = strings.ToLower(keyword)

		if keyword == "include" {
			// Flush the current host block before following the include.
			if current != nil {
				blocks = append(blocks, *current)
				current = nil
			}
			inMatch = false
			// Resolve path: relative paths are relative to ~/.ssh/.
			pattern := expandPath(args)
			if !filepath.IsAbs(pattern) {
				home, homeErr := os.UserHomeDir()
				if homeErr == nil {
					pattern = filepath.Join(home, ".ssh", pattern)
				}
			}
			matches, _ := filepath.Glob(pattern)
			for _, p := range matches {
				sub, subErr := parseSSHConfigDepth(p, depth+1)
				if subErr != nil {
					return nil, fmt.Errorf("cannot include %s: %w", p, subErr)
				}
				included = append(included, sub...)
			}
			continue
		}

		if keyword == "match" {
			// End any current host block, ignore match blocks.
			if current != nil {
				blocks = append(blocks, *current)
				current = nil
			}
			inMatch = true
			continue
		}

		if keyword == "host" {
			// End previous block.
			if current != nil {
				blocks = append(blocks, *current)
				current = nil
			}
			inMatch = false

			current = &hostBlock{patterns: strings.Fields(args)}
			continue
		}

		if inMatch || current == nil {
			continue
		}

		switch keyword {
		case "hostname":
			if current.hostname == "" {
				current.hostname = args
			}
		case "user":
			if current.user == "" {
				current.user = args
			}
		case "port":
			if current.port == "" {
				current.port = args
			}
		case "proxyjump":
			if current.proxyJump == "" {
				current.proxyJump = args
			}
		case "localforward":
			if fields := strings.Fields(args); len(fields) == 2 && current.localForward == "" {
				current.localForward = strings.Join(fields, ":")
			}
		case "identityfile":
			if current.identity == "" {
				current.identity = strings.Trim(args, `"`)
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("error reading ssh config: %w", err)
	}
	// Flush last block.
	if current != nil {
		blocks = append(blocks, *current)
	}

	// Collect concrete aliases in declaration order, then resolve their values
	// using OpenSSH's first-obtained-value rule across all matching Host blocks.
	var aliases []string
	for _, block := range blocks {
		for _, pattern := range block.patterns {
			if strings.HasPrefix(pattern, "!") || isWildcard(pattern) {
				continue
			}
			aliases = append(aliases, pattern)
		}
	}

	var hosts []Host
	for _, alias := range aliases {
		h := Host{ID: newHostID(), Alias: alias}
		for _, block := range blocks {
			if !hostBlockMatches(block.patterns, alias) {
				continue
			}
			if h.Hostname == "" {
				h.Hostname = block.hostname
			}
			if h.User == "" {
				h.User = block.user
			}
			if h.Port == "" {
				h.Port = block.port
			}
			if h.ProxyJump == "" {
				h.ProxyJump = block.proxyJump
			}
			if h.LocalForward == "" {
				h.LocalForward = block.localForward
			}
			if h.IdentityFile == "" {
				h.IdentityFile = block.identity
			}
		}
		if h.Hostname == "" {
			h.Hostname = alias
		}
		if h.Port == "" {
			h.Port = "22"
		}
		hosts = append(hosts, h)
	}
	return append(included, hosts...), nil
}

func hostBlockMatches(patterns []string, alias string) bool {
	matched := false
	alias = strings.ToLower(alias)
	for _, patternValue := range patterns {
		negated := strings.HasPrefix(patternValue, "!")
		patternValue = strings.TrimPrefix(patternValue, "!")
		ok, err := path.Match(strings.ToLower(patternValue), alias)
		if err != nil || !ok {
			continue
		}
		if negated {
			return false
		}
		matched = true
	}
	return matched
}

// importSSHConfig parses ~/.ssh/config and returns only hosts whose alias
// doesn't already exist in existing (case-insensitive comparison).
func importSSHConfig(existing []Host) (imported []Host, skipped int, err error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, 0, fmt.Errorf("cannot determine home directory: %w", err)
	}
	configPath := filepath.Join(home, ".ssh", "config")

	parsed, err := parseSSHConfig(configPath)
	if err != nil {
		return nil, 0, err
	}

	// Build lookup set of existing aliases.
	existingAliases := make(map[string]bool, len(existing))
	for _, h := range existing {
		existingAliases[strings.ToLower(strings.TrimSpace(h.Alias))] = true
	}

	for _, h := range parsed {
		key := strings.ToLower(strings.TrimSpace(h.Alias))
		if existingAliases[key] {
			skipped++
			continue
		}
		existingAliases[key] = true // prevent dupes within the import itself
		imported = append(imported, h)
	}
	return imported, skipped, nil
}

// splitDirective splits an SSH config line into keyword and the rest.
func splitDirective(line string) (keyword, args string) {
	// SSH config allows = or whitespace as separator.
	line = strings.TrimSpace(line)
	if idx := strings.IndexAny(line, " \t="); idx != -1 {
		keyword = line[:idx]
		args = strings.TrimSpace(line[idx:])
		args = strings.TrimSpace(strings.TrimPrefix(args, "="))
		return
	}
	return line, ""
}

// isWildcard returns true if the alias contains glob characters.
func isWildcard(alias string) bool {
	return strings.ContainsAny(alias, "*?")
}

// fprintSSHConfig writes all non-container hosts as SSH config stanzas.
// Pipe into ~/.ssh/config or redirect with >> to append.
func fprintSSHConfig(w io.Writer, hosts []Host) {
	for _, h := range hosts {
		if h.IsContainer {
			continue
		}
		_, _ = fmt.Fprintf(w, "Host %s\n", h.Alias)
		if h.Hostname != "" {
			_, _ = fmt.Fprintf(w, "    HostName %s\n", h.Hostname)
		}
		if h.User != "" {
			_, _ = fmt.Fprintf(w, "    User %s\n", h.User)
		}
		if h.Port != "" && h.Port != "22" {
			_, _ = fmt.Fprintf(w, "    Port %s\n", h.Port)
		}
		if h.IdentityFile != "" {
			identity := h.IdentityFile
			if strings.ContainsAny(identity, " \t") {
				identity = fmt.Sprintf("%q", identity)
			}
			_, _ = fmt.Fprintf(w, "    IdentityFile %s\n", identity)
		}
		if h.ForwardAgent {
			_, _ = fmt.Fprintf(w, "    ForwardAgent yes\n")
		}
		if h.ProxyJump != "" {
			_, _ = fmt.Fprintf(w, "    ProxyJump %s\n", h.ProxyJump)
		}
		if h.LocalForward != "" {
			// Split -L syntax before the destination, retaining any bind address.
			forward := h.LocalForward
			if end := strings.LastIndex(forward, ":"); end > 0 {
				dest := forward[:end]
				split := strings.LastIndex(dest, ":")
				if strings.HasSuffix(dest, "]") {
					split = strings.LastIndex(dest, ":[")
				}
				if split > 0 {
					forward = forward[:split] + " " + forward[split+1:]
				}
			}
			_, _ = fmt.Fprintf(w, "    LocalForward %s\n", forward)
		}
		_, _ = fmt.Fprintln(w)
	}
}
