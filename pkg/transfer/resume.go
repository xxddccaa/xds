package transfer

import (
	"crypto/md5"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

// TransferState represents the state of a file transfer
type TransferState struct {
	RemotePath   string    `json:"remote_path"`
	LocalPath    string    `json:"local_path"`
	TotalSize    int64     `json:"total_size"`
	Transferred  int64     `json:"transferred"`
	Checksum     string    `json:"checksum"`
	LastModified time.Time `json:"last_modified"`
	StartTime    time.Time `json:"start_time"`
	UpdateTime   time.Time `json:"update_time"`
}

// StateManager manages transfer state persistence
type StateManager struct {
	stateDir string
}

// NewStateManager creates a new state manager
func NewStateManager() (*StateManager, error) {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("failed to get home directory: %w", err)
	}

	stateDir := filepath.Join(homeDir, ".xds", "transfers")
	if err := os.MkdirAll(stateDir, 0755); err != nil {
		return nil, fmt.Errorf("failed to create state directory: %w", err)
	}

	return &StateManager{stateDir: stateDir}, nil
}

// getStateFile returns the state file path for a transfer
func (sm *StateManager) getStateFile(remotePath, localPath string) string {
	// Create a unique filename based on paths
	hash := md5.Sum([]byte(remotePath + localPath))
	return filepath.Join(sm.stateDir, fmt.Sprintf("%x.json", hash))
}

// SaveState saves the transfer state
func (sm *StateManager) SaveState(state *TransferState) error {
	stateFile := sm.getStateFile(state.RemotePath, state.LocalPath)
	
	state.UpdateTime = time.Now()
	
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal state: %w", err)
	}

	if err := os.WriteFile(stateFile, data, 0644); err != nil {
		return fmt.Errorf("failed to write state file: %w", err)
	}

	return nil
}

// LoadState loads the transfer state
func (sm *StateManager) LoadState(remotePath, localPath string) (*TransferState, error) {
	stateFile := sm.getStateFile(remotePath, localPath)
	
	data, err := os.ReadFile(stateFile)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil // No state file exists
		}
		return nil, fmt.Errorf("failed to read state file: %w", err)
	}

	var state TransferState
	if err := json.Unmarshal(data, &state); err != nil {
		return nil, fmt.Errorf("failed to unmarshal state: %w", err)
	}

	return &state, nil
}

// ClearState removes the transfer state
func (sm *StateManager) ClearState(remotePath, localPath string) error {
	stateFile := sm.getStateFile(remotePath, localPath)
	err := os.Remove(stateFile)
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("failed to remove state file: %w", err)
	}
	return nil
}

// CalculateChecksum calculates MD5 checksum of a file
func CalculateChecksum(filePath string) (string, error) {
	file, err := os.Open(filePath)
	if err != nil {
		return "", err
	}
	defer file.Close()

	hash := md5.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}

	return fmt.Sprintf("%x", hash.Sum(nil)), nil
}

// ShouldResume determines if a transfer should be resumed
func ShouldResume(state *TransferState, currentSize int64) bool {
	if state == nil {
		return false
	}

	// Don't resume if file size changed
	if state.TotalSize != currentSize {
		return false
	}

	// Don't resume if it's been too long (24 hours)
	if time.Since(state.UpdateTime) > 24*time.Hour {
		return false
	}

	// Don't resume if already complete
	if state.Transferred >= state.TotalSize {
		return false
	}

	return true
}
