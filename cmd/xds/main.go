package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/alecthomas/kingpin/v2"
	"github.com/xd/xds/pkg/config"
	"github.com/xd/xds/pkg/rsync"
	"github.com/xd/xds/pkg/sftp"
	sshpkg "github.com/xd/xds/pkg/ssh"
)

var version string

func main() {
	app := kingpin.New("xds", "XDS - Convenient SSH Server Management Tool")
	app.UsageTemplate(kingpin.CompactUsageTemplate)
	app.Version(version)

	// list command
	listCmd := app.Command("list", "List all configured servers")

	// set command
	setCmd := app.Command("set", "Set default server")
	setServer := setCmd.Arg("server", "Server name").Required().String()

	// upload command
	uploadCmd := app.Command("upload", "Upload file to server")
	uploadLocalPath := uploadCmd.Arg("local", "Local file path").Required().String()
	uploadRemotePath := uploadCmd.Arg("remote", "Remote file path").Required().String()
	uploadServer := uploadCmd.Flag("server", "Server name (optional, uses default if not specified)").Short('s').String()

	// download command
	downloadCmd := app.Command("download", "Download file from server")
	downloadRemotePath := downloadCmd.Arg("remote", "Remote file path").Required().String()
	downloadLocalPath := downloadCmd.Arg("local", "Local file path").Required().String()
	downloadServer := downloadCmd.Flag("server", "Server name (optional, uses default if not specified)").Short('s').String()

	// sync command (using rsync)
	syncCmd := app.Command("sync", "Sync files with server using rsync")
	syncLocalPath := syncCmd.Arg("local", "Local path").Required().String()
	syncRemotePath := syncCmd.Arg("remote", "Remote path").Required().String()
	syncServer := syncCmd.Flag("server", "Server name (optional, uses default if not specified)").Short('s').String()
	syncDelete := syncCmd.Flag("delete", "Delete extraneous files from destination").Bool()
	syncDryRun := syncCmd.Flag("dry-run", "Perform a trial run with no changes made").Short('n').Bool()
	syncVerbose := syncCmd.Flag("verbose", "Verbose output").Short('v').Bool()
	syncExclude := syncCmd.Flag("exclude", "Exclude files matching PATTERN").Strings()
	syncLimit := syncCmd.Flag("limit", "Bandwidth limit (e.g., 1m for 1 MB/s)").String()

	command := kingpin.MustParse(app.Parse(os.Args[1:]))

	switch command {
	case listCmd.FullCommand():
		handleList()
	case setCmd.FullCommand():
		handleSet(*setServer)
	case uploadCmd.FullCommand():
		handleUpload(*uploadLocalPath, *uploadRemotePath, *uploadServer)
	case downloadCmd.FullCommand():
		handleDownload(*downloadRemotePath, *downloadLocalPath, *downloadServer)
	case syncCmd.FullCommand():
		handleSync(*syncLocalPath, *syncRemotePath, *syncServer, &rsync.SyncOptions{
			Archive:        true,
			Compress:       true,
			Progress:       true,
			Delete:         *syncDelete,
			DryRun:         *syncDryRun,
			Verbose:        *syncVerbose,
			Exclude:        *syncExclude,
			BandwidthLimit: *syncLimit,
		})
	}
}

// handleList handles the list command
func handleList() {
	hosts, err := sshpkg.ParseSSHConfig()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	if len(hosts) == 0 {
		fmt.Println("No server configurations found")
		fmt.Println("\nHint: Please configure servers in ~/.ssh/config, for example:")
		fmt.Println("  Host aliyun_DSW3")
		fmt.Println("    HostName example.com")
		fmt.Println("    User root")
		fmt.Println("    Port 22")
		fmt.Println("    IdentityFile ~/.ssh/id_rsa")
		return
	}

	// Get default server
	defaultServer, _ := config.GetDefaultServer()

	fmt.Println("Configured servers:")
	fmt.Println()
	for i, host := range hosts {
		marker := " "
		if host.Name == defaultServer {
			marker = "*"
		}
		fmt.Printf("%s [%d] %s\n", marker, i+1, host.Name)
		if host.HostName != "" {
			fmt.Printf("     Address: %s\n", host.HostName)
		}
		if host.User != "" {
			fmt.Printf("     User: %s\n", host.User)
		}
		if host.Port != "" && host.Port != "22" {
			fmt.Printf("     Port: %s\n", host.Port)
		}
		if host.IdentityFile != "" {
			fmt.Printf("     Key: %s\n", host.IdentityFile)
		}
		fmt.Println()
	}

	if defaultServer != "" {
		fmt.Printf("Default server: %s (use 'xds set <server>' to change)\n", defaultServer)
	} else {
		fmt.Println("Hint: Use 'xds set <server>' to set a default server")
	}
}

// handleSet handles the set command
func handleSet(serverName string) {
	// Verify server exists
	_, err := sshpkg.GetHostByName(serverName)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		fmt.Println("\nHint: Use 'xds list' to see all available servers")
		os.Exit(1)
	}

	err = config.SetDefaultServer(serverName)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: Failed to set default server: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("✓ Default server set to: %s\n", serverName)
}

// handleUpload handles the upload command
func handleUpload(localPath, remotePath string, serverName string) {
	// Determine which server to use
	if serverName == "" {
		var err error
		serverName, err = config.GetDefaultServer()
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: Failed to get default server: %v\n", err)
			os.Exit(1)
		}
		if serverName == "" {
			fmt.Fprintf(os.Stderr, "Error: No server specified and no default server configured\n")
			fmt.Println("Hint: Use 'xds set <server>' to set a default server, or use -s flag to specify one")
			os.Exit(1)
		}
	}

	// Check if local file exists
	absLocalPath, err := filepath.Abs(localPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: Failed to resolve local path: %v\n", err)
		os.Exit(1)
	}

	if _, err := os.Stat(absLocalPath); os.IsNotExist(err) {
		fmt.Fprintf(os.Stderr, "Error: Local file does not exist: %s\n", absLocalPath)
		os.Exit(1)
	}

	// Create SFTP client
	client, err := sftp.NewClient(serverName)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
	defer client.Close()

	// Smart path handling (similar to scp behavior)
	finalRemotePath := remotePath
	
	// 1. If remote path ends with /, it's definitely a directory, add filename
	if strings.HasSuffix(remotePath, "/") {
		localFileName := filepath.Base(absLocalPath)
		finalRemotePath = filepath.Join(remotePath, localFileName)
		finalRemotePath = strings.ReplaceAll(finalRemotePath, "\\", "/")
	} else {
		// 2. Check if remote path exists and is a directory
		if remoteStat, err := client.Stat(remotePath); err == nil {
			if remoteStat.IsDir() {
				// Remote path exists and is a directory, add filename
				localFileName := filepath.Base(absLocalPath)
				finalRemotePath = filepath.Join(remotePath, localFileName)
				finalRemotePath = strings.ReplaceAll(finalRemotePath, "\\", "/")
				fmt.Printf("Info: %s is a directory, uploading to %s\n", remotePath, finalRemotePath)
			}
			// If it's a file, it will be overwritten (user explicitly specified filename)
		}
		// If remote path doesn't exist, treat as is (create new file)
	}

	// Upload file
	err = client.Upload(absLocalPath, finalRemotePath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

// handleDownload handles the download command
func handleDownload(remotePath, localPath string, serverName string) {
	// Determine which server to use
	if serverName == "" {
		var err error
		serverName, err = config.GetDefaultServer()
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: Failed to get default server: %v\n", err)
			os.Exit(1)
		}
		if serverName == "" {
			fmt.Fprintf(os.Stderr, "Error: No server specified and no default server configured\n")
			fmt.Println("Hint: Use 'xds set <server>' to set a default server, or use -s flag to specify one")
			os.Exit(1)
		}
	}

	// Create SFTP client
	client, err := sftp.NewClient(serverName)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
	defer client.Close()

	// Resolve local path
	absLocalPath, err := filepath.Abs(localPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: Failed to resolve local path: %v\n", err)
		os.Exit(1)
	}

	// Smart path handling (similar to scp behavior)
	finalLocalPath := absLocalPath
	
	// If local path exists and is a directory, add remote filename
	if stat, err := os.Stat(absLocalPath); err == nil {
		if stat.IsDir() {
			remoteFileName := filepath.Base(remotePath)
			finalLocalPath = filepath.Join(absLocalPath, remoteFileName)
			fmt.Printf("Info: %s is a directory, downloading to %s\n", localPath, finalLocalPath)
		}
		// If it's a file, it will be overwritten (user explicitly specified filename)
	}
	// If local path doesn't exist, treat as is (create new file)

	// Download file
	err = client.Download(remotePath, finalLocalPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

// handleSync handles the sync command using rsync
func handleSync(localPath, remotePath, serverName string, opts *rsync.SyncOptions) {
	// Check if rsync is available
	if err := rsync.CheckRsyncAvailable(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	// Determine which server to use
	if serverName == "" {
		var err error
		serverName, err = config.GetDefaultServer()
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: Failed to get default server: %v\n", err)
			os.Exit(1)
		}
		if serverName == "" {
			fmt.Fprintf(os.Stderr, "Error: No server specified and no default server configured\n")
			fmt.Println("Hint: Use 'xds set <server>' to set a default server, or use -s flag to specify one")
			os.Exit(1)
		}
	}

	// Execute sync
	err := rsync.Sync(localPath, remotePath, serverName, opts)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}
