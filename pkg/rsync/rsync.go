package rsync

import (
	"fmt"
	"os"
	"os/exec"
	"strings"

	sshpkg "github.com/xd/xds/pkg/ssh"
)

// SyncOptions contains options for rsync
type SyncOptions struct {
	Archive    bool     // -a: archive mode (recursive, preserve permissions, etc.)
	Compress   bool     // -z: compress during transfer
	Verbose    bool     // -v: verbose output
	DryRun     bool     // -n: dry run, no actual transfer
	Delete     bool     // --delete: delete extraneous files from destination
	Progress   bool     // --progress: show progress during transfer
	Exclude    []string // --exclude: exclude patterns
	BandwidthLimit string // --bwlimit: bandwidth limit (e.g., "1m" for 1 MB/s)
}

// DefaultSyncOptions returns default sync options
func DefaultSyncOptions() *SyncOptions {
	return &SyncOptions{
		Archive:  true,
		Compress: true,
		Progress: true,
		Verbose:  false,
		DryRun:   false,
		Delete:   false,
	}
}

// Sync syncs files between local and remote using rsync over SSH
func Sync(localPath, remotePath, serverName string, opts *SyncOptions) error {
	// Get server configuration
	host, err := sshpkg.GetHostByName(serverName)
	if err != nil {
		return err
	}

	if opts == nil {
		opts = DefaultSyncOptions()
	}

	// Build rsync command
	args := []string{}

	// Add options
	if opts.Archive {
		args = append(args, "-a")
	}
	if opts.Compress {
		args = append(args, "-z")
	}
	if opts.Verbose {
		args = append(args, "-v")
	}
	if opts.DryRun {
		args = append(args, "-n")
	}
	if opts.Delete {
		args = append(args, "--delete")
	}
	if opts.Progress {
		args = append(args, "--progress")
	}
	if opts.BandwidthLimit != "" {
		args = append(args, fmt.Sprintf("--bwlimit=%s", opts.BandwidthLimit))
	}

	// Add exclude patterns
	for _, pattern := range opts.Exclude {
		args = append(args, "--exclude", pattern)
	}

	// Build SSH command
	sshCmd := []string{"ssh"}
	if host.Port != "" && host.Port != "22" {
		sshCmd = append(sshCmd, "-p", host.Port)
	}
	if host.IdentityFile != "" {
		keyPath := host.IdentityFile
		if strings.HasPrefix(keyPath, "~") {
			homeDir, _ := os.UserHomeDir()
			keyPath = strings.Replace(keyPath, "~", homeDir, 1)
		}
		sshCmd = append(sshCmd, "-i", keyPath)
	}

	args = append(args, "-e", strings.Join(sshCmd, " "))

	// Determine if we're uploading or downloading
	var source, dest string
	if strings.HasPrefix(remotePath, "/") {
		// Remote path - determine direction
		if _, err := os.Stat(localPath); err == nil {
			// Local path exists - uploading
			source = localPath
			dest = fmt.Sprintf("%s@%s:%s", host.User, host.HostName, remotePath)
		} else {
			// Local path doesn't exist - downloading
			source = fmt.Sprintf("%s@%s:%s", host.User, host.HostName, remotePath)
			dest = localPath
		}
	} else {
		return fmt.Errorf("remote path must be absolute (start with /)")
	}

	args = append(args, source, dest)

	// Execute rsync
	cmd := exec.Command("rsync", args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin

	fmt.Printf("Executing: rsync %s\n", strings.Join(args, " "))
	
	if err := cmd.Run(); err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			return fmt.Errorf("rsync failed with exit code %d", exitErr.ExitCode())
		}
		return fmt.Errorf("failed to execute rsync: %w", err)
	}

	fmt.Println("✓ Sync completed successfully")
	return nil
}

// CheckRsyncAvailable checks if rsync is available in the system
func CheckRsyncAvailable() error {
	_, err := exec.LookPath("rsync")
	if err != nil {
		return fmt.Errorf("rsync not found in PATH. Please install rsync first.\n" +
			"On macOS: brew install rsync\n" +
			"On Ubuntu/Debian: sudo apt-get install rsync\n" +
			"On CentOS/RHEL: sudo yum install rsync")
	}
	return nil
}
