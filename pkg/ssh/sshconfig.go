package ssh

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// SSHHost represents a host in SSH configuration
type SSHHost struct {
	Name         string
	HostName     string
	User         string
	Port         string
	IdentityFile string
}

// ParseSSHConfig parses the ~/.ssh/config file
func ParseSSHConfig() ([]SSHHost, error) {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("failed to get user home directory: %w", err)
	}

	configPath := filepath.Join(homeDir, ".ssh", "config")
	
	// If config file doesn't exist, return empty list
	if _, err := os.Stat(configPath); os.IsNotExist(err) {
		return []SSHHost{}, nil
	}

	file, err := os.Open(configPath)
	if err != nil {
		return nil, fmt.Errorf("failed to open SSH config file: %w", err)
	}
	defer file.Close()

	var hosts []SSHHost
	var currentHost *SSHHost
	scanner := bufio.NewScanner(file)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		
		// Skip empty lines and comments
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		// Handle Host directive
		if strings.HasPrefix(line, "Host ") {
			// Save previous host
			if currentHost != nil {
				hosts = append(hosts, *currentHost)
			}
			
			// Create new host
			hostName := strings.TrimSpace(strings.TrimPrefix(line, "Host "))
			// Support multiple Host names (space-separated)
			names := strings.Fields(hostName)
			if len(names) > 0 {
				currentHost = &SSHHost{
					Name: names[0], // Use first name as primary
					Port: "22",     // Default port
				}
			}
			continue
		}

		// Skip if no current host
		if currentHost == nil {
			continue
		}

		// Parse other configuration items
		parts := strings.Fields(line)
		if len(parts) < 2 {
			continue
		}

		key := strings.ToLower(parts[0])
		value := strings.Join(parts[1:], " ")

		switch key {
		case "hostname":
			currentHost.HostName = value
		case "user":
			currentHost.User = value
		case "port":
			currentHost.Port = value
		case "identityfile":
			currentHost.IdentityFile = value
		}
	}

	// Add last host
	if currentHost != nil {
		hosts = append(hosts, *currentHost)
	}

	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("failed to read SSH config file: %w", err)
	}

	return hosts, nil
}

// GetHostByName retrieves host configuration by name
func GetHostByName(name string) (*SSHHost, error) {
	hosts, err := ParseSSHConfig()
	if err != nil {
		return nil, err
	}

	for _, host := range hosts {
		if host.Name == name {
			return &host, nil
		}
	}

	return nil, fmt.Errorf("server configuration '%s' not found", name)
}
