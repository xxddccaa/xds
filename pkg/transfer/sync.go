package transfer

import (
	"fmt"
	"os"
	"time"
)

// FileInfo represents basic file information
type FileInfo struct {
	Path    string
	Size    int64
	ModTime time.Time
	IsDir   bool
}

// CompareResult represents the result of comparing files
type CompareResult struct {
	Action   string // "upload", "download", "skip", "conflict"
	Reason   string
	Local    *FileInfo
	Remote   *FileInfo
}

// CompareFiles compares local and remote files to determine sync action
func CompareFiles(local *FileInfo, remote *FileInfo) *CompareResult {
	result := &CompareResult{
		Local:  local,
		Remote: remote,
	}

	// Both don't exist - shouldn't happen
	if local == nil && remote == nil {
		result.Action = "skip"
		result.Reason = "neither file exists"
		return result
	}

	// Only local exists
	if local != nil && remote == nil {
		result.Action = "upload"
		result.Reason = "remote file does not exist"
		return result
	}

	// Only remote exists
	if local == nil && remote != nil {
		result.Action = "download"
		result.Reason = "local file does not exist"
		return result
	}

	// Both exist - compare
	if local.Size != remote.Size {
		// Different sizes - use newer file
		if local.ModTime.After(remote.ModTime) {
			result.Action = "upload"
			result.Reason = fmt.Sprintf("local is newer (size: %d vs %d)", local.Size, remote.Size)
		} else {
			result.Action = "download"
			result.Reason = fmt.Sprintf("remote is newer (size: %d vs %d)", remote.Size, local.Size)
		}
		return result
	}

	// Same size, check modification time
	timeDiff := local.ModTime.Sub(remote.ModTime).Abs()
	if timeDiff < time.Second {
		result.Action = "skip"
		result.Reason = "files are identical"
		return result
	}

	if local.ModTime.After(remote.ModTime) {
		result.Action = "upload"
		result.Reason = "local is newer"
	} else {
		result.Action = "download"
		result.Reason = "remote is newer"
	}

	return result
}

// NeedsTransfer checks if a file needs to be transferred
func NeedsTransfer(localPath string, remoteSize int64, remoteModTime time.Time) bool {
	stat, err := os.Stat(localPath)
	if err != nil {
		// File doesn't exist locally, needs transfer
		return true
	}

	// Check size
	if stat.Size() != remoteSize {
		return true
	}

	// Check modification time (allow 1 second difference for clock skew)
	timeDiff := stat.ModTime().Sub(remoteModTime).Abs()
	if timeDiff > time.Second {
		return true
	}

	return false
}
