package sftp

import (
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/pkg/sftp"
	"github.com/schollz/progressbar/v3"
	sshpkg "github.com/xd/xds/pkg/ssh"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

// Client wraps SFTP client operations
type Client struct {
	sshClient  *ssh.Client
	sftpClient *sftp.Client
	host       *sshpkg.SSHHost
}

// NewClient creates a new SFTP client
func NewClient(hostName string) (*Client, error) {
	host, err := sshpkg.GetHostByName(hostName)
	if err != nil {
		return nil, err
	}

	// Build SSH configuration
	config := &ssh.ClientConfig{
		User:            host.User,
		HostKeyCallback: ssh.InsecureIgnoreHostKey(), // Note: production should use knownhosts
	}

	// Use IdentityFile if configured
	if host.IdentityFile != "" {
		keyPath := host.IdentityFile
		// Handle ~ path
		if strings.HasPrefix(keyPath, "~") {
			homeDir, _ := os.UserHomeDir()
			keyPath = strings.Replace(keyPath, "~", homeDir, 1)
		}

		key, err := os.ReadFile(keyPath)
		if err != nil {
			return nil, fmt.Errorf("failed to read private key file %s: %w", keyPath, err)
		}

		signer, err := ssh.ParsePrivateKey(key)
		if err != nil {
			return nil, fmt.Errorf("failed to parse private key: %w", err)
		}

		config.Auth = []ssh.AuthMethod{
			ssh.PublicKeys(signer),
		}
	} else {
		// Try to use SSH agent
		agentSock := os.Getenv("SSH_AUTH_SOCK")
		if agentSock == "" {
			return nil, fmt.Errorf("IdentityFile not configured and SSH_AUTH_SOCK environment variable not set, please configure IdentityFile")
		}

		agentConn, err := net.Dial("unix", agentSock)
		if err != nil {
			return nil, fmt.Errorf("failed to connect to SSH agent: %w", err)
		}
		defer agentConn.Close()

		sshAgent := agent.NewClient(agentConn)
		signers, err := sshAgent.Signers()
		if err != nil {
			return nil, fmt.Errorf("failed to get signers from SSH agent: %w", err)
		}

		if len(signers) == 0 {
			return nil, fmt.Errorf("no keys available in SSH agent, please configure IdentityFile")
		}

		config.Auth = []ssh.AuthMethod{
			ssh.PublicKeys(signers...),
		}
	}

	// Connect to server
	address := fmt.Sprintf("%s:%s", host.HostName, host.Port)
	sshClient, err := ssh.Dial("tcp", address, config)
	if err != nil {
		return nil, fmt.Errorf("SSH connection failed: %w", err)
	}

	// Create SFTP client
	sftpClient, err := sftp.NewClient(sshClient)
	if err != nil {
		sshClient.Close()
		return nil, fmt.Errorf("failed to create SFTP client: %w", err)
	}

	return &Client{
		sshClient:  sshClient,
		sftpClient: sftpClient,
		host:       host,
	}, nil
}

// Close closes the connection
func (c *Client) Close() error {
	if c.sftpClient != nil {
		c.sftpClient.Close()
	}
	if c.sshClient != nil {
		return c.sshClient.Close()
	}
	return nil
}

// Stat gets remote file or directory information
func (c *Client) Stat(remotePath string) (os.FileInfo, error) {
	return c.sftpClient.Stat(remotePath)
}

// checkRemotePath checks remote path permissions and existence
func (c *Client) checkRemotePath(path string, needWrite bool) error {
	// Check parent directory
	parentDir := filepath.Dir(path)
	if parentDir == "." || parentDir == "/" {
		return nil
	}

	stat, err := c.sftpClient.Stat(parentDir)
	if err != nil {
		return fmt.Errorf("cannot access remote directory %s: %w", parentDir, err)
	}

	if !stat.IsDir() {
		return fmt.Errorf("%s is not a directory", parentDir)
	}

	return nil
}

// Upload uploads a file to the server
func (c *Client) Upload(localPath, remotePath string) error {
	// Open local file
	localFile, err := os.Open(localPath)
	if err != nil {
		return fmt.Errorf("failed to open local file: %w", err)
	}
	defer localFile.Close()

	// Get file information
	stat, err := localFile.Stat()
	if err != nil {
		return fmt.Errorf("failed to get file info: %w", err)
	}

	// Check remote path
	remoteDir := filepath.Dir(remotePath)
	if err := c.checkRemotePath(remotePath, true); err != nil {
		// If directory doesn't exist, try to create it
		if _, statErr := c.sftpClient.Stat(remoteDir); statErr != nil {
			fmt.Printf("Info: Remote directory %s does not exist, attempting to create...\n", remoteDir)
			if mkdirErr := c.sftpClient.MkdirAll(remoteDir); mkdirErr != nil {
				return fmt.Errorf("failed to create remote directory (%s): %w\nOriginal error: %v\nHint: Please check if the directory path is correct and you have permission to create it", remoteDir, mkdirErr, err)
			}
			fmt.Printf("✓ Created remote directory: %s\n", remoteDir)
		} else {
			return err
		}
	}

	// Create remote file
	remoteFile, err := c.sftpClient.Create(remotePath)
	if err != nil {
		// Provide detailed error information
		var dirInfo string
		if stat, statErr := c.sftpClient.Stat(remoteDir); statErr == nil {
			dirInfo = fmt.Sprintf("\nDirectory info: %s (mode: %s, is_dir: %v)", remoteDir, stat.Mode(), stat.IsDir())
		} else {
			dirInfo = fmt.Sprintf("\nCannot get directory %s info: %v", remoteDir, statErr)
		}
		return fmt.Errorf("failed to create remote file (%s): %w%s\nHint: Please check if the file path is correct and you have write permission", remotePath, err, dirInfo)
	}
	defer remoteFile.Close()

	// Create progress bar
	bar := progressbar.NewOptions64(
		stat.Size(),
		progressbar.OptionSetDescription(fmt.Sprintf("Uploading %s", filepath.Base(localPath))),
		progressbar.OptionSetWriter(os.Stderr),
		progressbar.OptionShowBytes(true),
		progressbar.OptionSetWidth(40),
		progressbar.OptionThrottle(65*time.Millisecond),
		progressbar.OptionShowCount(),
		progressbar.OptionOnCompletion(func() {
			fmt.Fprint(os.Stderr, "\n")
		}),
		progressbar.OptionSpinnerType(14),
		progressbar.OptionFullWidth(),
		progressbar.OptionSetTheme(progressbar.Theme{
			Saucer:        "=",
			SaucerHead:    ">",
			SaucerPadding: " ",
			BarStart:      "[",
			BarEnd:        "]",
		}),
	)

	// Copy file content with progress display
	written, err := io.Copy(io.MultiWriter(remoteFile, bar), localFile)
	if err != nil {
		return fmt.Errorf("failed to upload file: %w", err)
	}

	if written != stat.Size() {
		return fmt.Errorf("file size mismatch: expected %d, got %d", stat.Size(), written)
	}

	fmt.Printf("✓ Upload successful: %s -> %s (%d bytes)\n", localPath, remotePath, written)
	return nil
}

// Download downloads a file from the server
func (c *Client) Download(remotePath, localPath string) error {
	// Open remote file
	remoteFile, err := c.sftpClient.Open(remotePath)
	if err != nil {
		return fmt.Errorf("failed to open remote file: %w", err)
	}
	defer remoteFile.Close()

	// Get file information
	stat, err := remoteFile.Stat()
	if err != nil {
		return fmt.Errorf("failed to get remote file info: %w", err)
	}

	// Ensure local directory exists
	localDir := filepath.Dir(localPath)
	if err := os.MkdirAll(localDir, 0755); err != nil {
		return fmt.Errorf("failed to create local directory: %w", err)
	}

	// Create local file
	localFile, err := os.Create(localPath)
	if err != nil {
		return fmt.Errorf("failed to create local file: %w", err)
	}
	defer localFile.Close()

	// Create progress bar
	bar := progressbar.NewOptions64(
		stat.Size(),
		progressbar.OptionSetDescription(fmt.Sprintf("Downloading %s", filepath.Base(remotePath))),
		progressbar.OptionSetWriter(os.Stderr),
		progressbar.OptionShowBytes(true),
		progressbar.OptionSetWidth(40),
		progressbar.OptionThrottle(65*time.Millisecond),
		progressbar.OptionShowCount(),
		progressbar.OptionOnCompletion(func() {
			fmt.Fprint(os.Stderr, "\n")
		}),
		progressbar.OptionSpinnerType(14),
		progressbar.OptionFullWidth(),
		progressbar.OptionSetTheme(progressbar.Theme{
			Saucer:        "=",
			SaucerHead:    ">",
			SaucerPadding: " ",
			BarStart:      "[",
			BarEnd:        "]",
		}),
	)

	// Copy file content with progress display
	written, err := io.Copy(io.MultiWriter(localFile, bar), remoteFile)
	if err != nil {
		return fmt.Errorf("failed to download file: %w", err)
	}

	if written != stat.Size() {
		return fmt.Errorf("file size mismatch: expected %d, got %d", stat.Size(), written)
	}

	fmt.Printf("✓ Download successful: %s -> %s (%d bytes)\n", remotePath, localPath, written)
	return nil
}
