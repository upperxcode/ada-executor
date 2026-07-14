package executor

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// PatchResult holds the outcome of a patch operation
type PatchResult struct {
	OriginalPath string
	BackupPath   string
	Modified     bool
	Duration     time.Duration
}

// FilePatcher defines the interface for atomic file operations
type FilePatcher interface {
	WriteFile(ctx context.Context, path string, content []byte) (*PatchResult, error)
	PatchFile(ctx context.Context, path string, patch string) (*PatchResult, error)
	ValidatePath(ctx context.Context, path string) error
	ReadFile(ctx context.Context, path string) ([]byte, error)
	BackupFile(ctx context.Context, path string) (string, error)
}

// atomicFilePatcher implements FilePatcher with workspace restrictions
type atomicFilePatcher struct {
	allowedWorkspace string
}

// NewFilePatcher creates a new patcher with workspace restrictions
func NewFilePatcher(allowedWorkspace string) FilePatcher {
	absWorkspace, _ := filepath.Abs(allowedWorkspace)
	return &atomicFilePatcher{
		allowedWorkspace: absWorkspace,
	}
}

// ValidatePath ensures the file path is within the allowed workspace
func (p *atomicFilePatcher) ValidatePath(ctx context.Context, path string) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	default:
	}

	absPath, err := filepath.Abs(path)
	if err != nil {
		return fmt.Errorf("failed to resolve path: %w", err)
	}

	// Check for directory traversal
	if !strings.HasPrefix(absPath, p.allowedWorkspace) {
		return fmt.Errorf("path traversal detected: %s is outside workspace %s", absPath, p.allowedWorkspace)
	}

	return nil
}

// WriteFile atomically writes content to a file with backup
func (p *atomicFilePatcher) WriteFile(ctx context.Context, path string, content []byte) (*PatchResult, error) {
	start := time.Now()

	// Validate path first
	if err := p.ValidatePath(ctx, path); err != nil {
		return nil, err
	}

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	default:
	}

	// Check if file exists and create backup
	var backupPath string
	if _, err := os.Stat(path); err == nil {
		backupPath = path + ".bak"
		if err := p.createBackup(path, backupPath); err != nil {
			return nil, fmt.Errorf("failed to create backup: %w", err)
		}
	}

	// Write to temp file first
	tmpPath := path + ".tmp"
	if err := p.writeAtomic(tmpPath, content); err != nil {
		return nil, fmt.Errorf("failed to write temp file: %w", err)
	}

	// Rename temp file to target (atomic on POSIX)
	if err := os.Rename(tmpPath, path); err != nil {
		return nil, fmt.Errorf("failed to commit file: %w", err)
	}

	return &PatchResult{
		OriginalPath: path,
		BackupPath:   backupPath,
		Modified:     true,
		Duration:     time.Since(start),
	}, nil
}

// createBackup copies existing file to backup location
func (p *atomicFilePatcher) createBackup(src, dst string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, data, 0644)
}

// writeAtomic writes content to a temp file and syncs
func (p *atomicFilePatcher) writeAtomic(path string, content []byte) error {
	// Create temp file in same directory for atomic rename
	dir := filepath.Dir(path)
	tmpFile, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmpFile.Name())

	if _, err := tmpFile.Write(content); err != nil {
		tmpFile.Close()
		return err
	}

	if err := tmpFile.Sync(); err != nil {
		tmpFile.Close()
		return err
	}

	tmpFile.Close()

	// Rename temp to target
	return os.Rename(tmpFile.Name(), path)
}

// PatchFile applies a patch to a file within workspace
func (p *atomicFilePatcher) PatchFile(ctx context.Context, path string, patch string) (*PatchResult, error) {
	start := time.Now()

	// Validate path
	if err := p.ValidatePath(ctx, path); err != nil {
		return nil, err
	}

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	default:
	}

	// Read original content
	original, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read file: %w", err)
	}

	// Apply patch (simple search-and-replace for now)
	patched := applySimplePatch(string(original), patch)

	// Write atomically
	result, err := p.WriteFile(ctx, path, []byte(patched))
	if err != nil {
		return nil, err
	}

	result.Duration = time.Since(start)
	return result, nil
}

// applySimplePatch applies a simple search-and-replace patch
// Format: "OLD>>>NEW" replaces first occurrence of OLD with NEW
func applySimplePatch(content, patch string) string {
	parts := strings.SplitN(patch, ">>>", 2)
	if len(parts) != 2 {
		return content
	}

	old := parts[0]
	new := parts[1]

	return strings.Replace(content, old, new, 1)
}

// PatchFileWithDiff applies a unified diff patch to a file
func (p *atomicFilePatcher) PatchFileWithDiff(ctx context.Context, path string, diff string) (*PatchResult, error) {
	start := time.Now()

	// Validate path
	if err := p.ValidatePath(ctx, path); err != nil {
		return nil, err
	}

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	default:
	}

	// Read original content
	original, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read file: %w", err)
	}

	// Apply diff - simple line-based patching
	patched, err := applyDiffPatch(string(original), diff)
	if err != nil {
		return nil, fmt.Errorf("failed to apply diff: %w", err)
	}

	// Write atomically
	result, err := p.WriteFile(ctx, path, []byte(patched))
	if err != nil {
		return nil, err
	}

	result.Duration = time.Since(start)
	return result, nil
}

// applyDiffPatch applies a simple unified diff patch
func applyDiffPatch(content, diff string) (string, error) {
	lines := strings.Split(content, "\n")
	diffLines := strings.Split(diff, "\n")

	for _, dl := range diffLines {
		if strings.HasPrefix(dl, "---") || strings.HasPrefix(dl, "+++") || strings.HasPrefix(dl, "@@") {
			continue
		}
		if strings.HasPrefix(dl, "-") {
			// Removal - find and remove line
			line := strings.TrimPrefix(dl, "-")
			for i, l := range lines {
				if l == line {
					lines = append(lines[:i], lines[i+1:]...)
					break
				}
			}
		} else if strings.HasPrefix(dl, "+") {
			// Addition - prepend line
			line := strings.TrimPrefix(dl, "+")
			lines = append(lines, line)
		}
	}

	return strings.Join(lines, "\n"), nil
}

// BackupFile creates a backup of the specified file
func (p *atomicFilePatcher) BackupFile(ctx context.Context, path string) (string, error) {
	// Validate path
	if err := p.ValidatePath(ctx, path); err != nil {
		return "", err
	}

	select {
	case <-ctx.Done():
		return "", ctx.Err()
	default:
	}

	// Check if file exists
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return "", fmt.Errorf("file does not exist: %s", path)
	}

	backupPath := path + ".bak"
	if err := p.createBackup(path, backupPath); err != nil {
		return "", fmt.Errorf("failed to create backup: %w", err)
	}

	return backupPath, nil
}

// ReadFile reads file content with workspace validation
func (p *atomicFilePatcher) ReadFile(ctx context.Context, path string) ([]byte, error) {
	// Validate path
	if err := p.ValidatePath(ctx, path); err != nil {
		return nil, err
	}

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	default:
	}

	return os.ReadFile(path)
}