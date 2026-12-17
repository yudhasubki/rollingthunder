package database

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// SSHConfigHost describes a non-wildcard Host entry parsed from ~/.ssh/config.
type SSHConfigHost struct {
	Alias          string `json:"alias"`
	HostName       string `json:"hostName"`
	Port           string `json:"port"`
	User           string `json:"user"`
	IdentityFile   string `json:"identityFile"`
	KnownHostsFile string `json:"knownHostsFile"`
}

// ParseSSHConfigHosts parses concrete Host aliases from OpenSSH client config text.
func ParseSSHConfigHosts(content string) []SSHConfigHost {
	scanner := bufio.NewScanner(strings.NewReader(content))
	var hosts []SSHConfigHost
	seen := make(map[string]int)
	var currentIndices []int

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if idx := strings.IndexByte(line, '#'); idx >= 0 {
			line = strings.TrimSpace(line[:idx])
			if line == "" {
				continue
			}
		}

		key, value, ok := splitSSHConfigDirective(line)
		if !ok {
			continue
		}
		key = strings.ToLower(key)

		switch key {
		case "match":
			currentIndices = nil
		case "host":
			currentIndices = currentIndices[:0]
			for _, pattern := range strings.Fields(value) {
				if isWildcardSSHHostPattern(pattern) {
					continue
				}
				if existing, exists := seen[pattern]; exists {
					currentIndices = append(currentIndices, existing)
					continue
				}
				index := len(hosts)
				seen[pattern] = index
				hosts = append(hosts, SSHConfigHost{
					Alias:    pattern,
					HostName: pattern,
					Port:     DefaultSSHPort,
				})
				currentIndices = append(currentIndices, index)
			}
		case "hostname":
			val := trimSSHConfigValue(value)
			if val == "" {
				continue
			}
			for _, idx := range currentIndices {
				if hosts[idx].HostName == hosts[idx].Alias {
					hosts[idx].HostName = val
				}
			}
		case "port":
			val := trimSSHConfigValue(value)
			if val == "" {
				continue
			}
			for _, idx := range currentIndices {
				if hosts[idx].Port == DefaultSSHPort {
					hosts[idx].Port = val
				}
			}
		case "user":
			val := trimSSHConfigValue(value)
			if val == "" {
				continue
			}
			for _, idx := range currentIndices {
				if hosts[idx].User == "" {
					hosts[idx].User = val
				}
			}
		case "identityfile":
			val := trimSSHConfigValue(value)
			if val == "" {
				continue
			}
			for _, idx := range currentIndices {
				if hosts[idx].IdentityFile == "" {
					hosts[idx].IdentityFile = val
				}
			}
		case "userknownhostsfile":
			val := trimSSHConfigValue(value)
			if val == "" {
				continue
			}
			fields := strings.Fields(val)
			if len(fields) == 0 {
				continue
			}
			for _, idx := range currentIndices {
				if hosts[idx].KnownHostsFile == "" {
					hosts[idx].KnownHostsFile = fields[0]
				}
			}
		}
	}

	return hosts
}

// LoadSSHConfigHosts reads and parses an OpenSSH config file. Missing files return an empty list.
func LoadSSHConfigHosts(path string) ([]SSHConfigHost, error) {
	resolved := strings.TrimSpace(path)
	if resolved == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, fmt.Errorf("locate home directory for SSH config: %w", err)
		}
		resolved = filepath.Join(home, ".ssh", "config")
	}
	info, err := os.Stat(resolved)
	if err != nil {
		if os.IsNotExist(err) {
			return []SSHConfigHost{}, nil
		}
		return nil, fmt.Errorf("stat SSH config %q: %w", resolved, err)
	}
	if !info.Mode().IsRegular() {
		return []SSHConfigHost{}, nil
	}
	data, err := os.ReadFile(resolved)
	if err != nil {
		return nil, fmt.Errorf("read SSH config %q: %w", resolved, err)
	}
	return ParseSSHConfigHosts(string(data)), nil
}

func splitSSHConfigDirective(line string) (string, string, bool) {
	if eq := strings.IndexByte(line, '='); eq > 0 {
		left := strings.TrimSpace(line[:eq])
		if !strings.ContainsAny(left, " \t") {
			return left, strings.TrimSpace(line[eq+1:]), true
		}
	}
	idx := strings.IndexAny(line, " \t")
	if idx <= 0 {
		return "", "", false
	}
	return strings.TrimSpace(line[:idx]), strings.TrimSpace(line[idx+1:]), true
}

func trimSSHConfigValue(value string) string {
	value = strings.TrimSpace(value)
	if len(value) >= 2 &&
		((value[0] == '"' && value[len(value)-1] == '"') ||
			(value[0] == '\'' && value[len(value)-1] == '\'')) {
		return value[1 : len(value)-1]
	}
	return value
}

func isWildcardSSHHostPattern(pattern string) bool {
	return pattern == "" ||
		strings.HasPrefix(pattern, "!") ||
		strings.ContainsAny(pattern, "*?")
}
