package executor

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestFilePatcher_WriteFile(t *testing.T) {
	tmpDir := t.TempDir()
	patcher := NewFilePatcher(tmpDir)
	ctx := context.Background()

	t.Run("write new file", func(t *testing.T) {
		path := filepath.Join(tmpDir, "test.txt")
		content := []byte("hello world")

		result, err := patcher.WriteFile(ctx, path, content)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !result.Modified {
			t.Error("expected Modified to be true")
		}

		readContent, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("failed to read file: %v", err)
		}
		if string(readContent) != "hello world" {
			t.Errorf("content mismatch: got %q", string(readContent))
		}
	})

	t.Run("overwrite existing file", func(t *testing.T) {
		path := filepath.Join(tmpDir, "overwrite.txt")

		// Write initial content
		_, err := patcher.WriteFile(ctx, path, []byte("original"))
		if err != nil {
			t.Fatalf("failed to write initial file: %v", err)
		}

		// Overwrite with new content
		result, err := patcher.WriteFile(ctx, path, []byte("modified"))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !result.Modified {
			t.Error("expected Modified to be true")
		}

		readContent, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("failed to read file: %v", err)
		}
		if string(readContent) != "modified" {
			t.Errorf("content mismatch: got %q", string(readContent))
		}

		// Check backup exists
		if _, err := os.Stat(path + ".bak"); os.IsNotExist(err) {
			t.Error("expected backup file to exist")
		}
	})

	t.Run("path traversal blocked", func(t *testing.T) {
		patcher := NewFilePatcher(tmpDir)
		path := filepath.Join(tmpDir, "..", "..", "etc", "passwd")

		_, err := patcher.WriteFile(ctx, path, []byte("malicious"))
		if err == nil {
			t.Fatal("expected error for path traversal")
		}
	})

	t.Run("nested path traversal blocked", func(t *testing.T) {
		patcher := NewFilePatcher(tmpDir)
		path := filepath.Join(tmpDir, "subdir", "..", "..", "etc", "passwd")

		_, err := patcher.WriteFile(ctx, path, []byte("malicious"))
		if err == nil {
			t.Fatal("expected error for nested path traversal")
		}
	})
}

func TestFilePatcher_ValidatePath(t *testing.T) {
	tmpDir := t.TempDir()
	patcher := NewFilePatcher(tmpDir)
	ctx := context.Background()

	t.Run("valid path in workspace", func(t *testing.T) {
		path := filepath.Join(tmpDir, "valid.txt")
		err := patcher.ValidatePath(ctx, path)
		if err != nil {
			t.Errorf("expected no error for valid path, got: %v", err)
		}
	})

	t.Run("path outside workspace blocked", func(t *testing.T) {
		path := "/etc/passwd"
		err := patcher.ValidatePath(ctx, path)
		if err == nil {
			t.Fatal("expected error for path outside workspace")
		}
	})

	t.Run("parent directory traversal blocked", func(t *testing.T) {
		path := filepath.Join(tmpDir, "..", "outside.txt")
		err := patcher.ValidatePath(ctx, path)
		if err == nil {
			t.Fatal("expected error for parent directory traversal")
		}
	})
}

func TestFilePatcher_ReadFile(t *testing.T) {
	tmpDir := t.TempDir()
	patcher := NewFilePatcher(tmpDir)
	ctx := context.Background()

	t.Run("read existing file", func(t *testing.T) {
		path := filepath.Join(tmpDir, "read.txt")
		content := []byte("test content")

		_, err := patcher.WriteFile(ctx, path, content)
		if err != nil {
			t.Fatalf("failed to write file: %v", err)
		}

		readContent, err := patcher.ReadFile(ctx, path)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if string(readContent) != "test content" {
			t.Errorf("content mismatch: got %q", string(readContent))
		}
	})

	t.Run("read non-existent file fails", func(t *testing.T) {
		path := filepath.Join(tmpDir, "nonexistent.txt")

		_, err := patcher.ReadFile(ctx, path)
		if err == nil {
			t.Fatal("expected error for non-existent file")
		}
	})
}

func TestFilePatcher_PatchFile(t *testing.T) {
	tmpDir := t.TempDir()
	patcher := NewFilePatcher(tmpDir)
	ctx := context.Background()

	t.Run("simple patch replacement", func(t *testing.T) {
		path := filepath.Join(tmpDir, "patch.txt")
		original := "Hello world, this is a test."
		_, err := patcher.WriteFile(ctx, path, []byte(original))
		if err != nil {
			t.Fatalf("failed to write file: %v", err)
		}

		// Apply patch: replace "test" with "patched"
		patch := "test>>>patched"
		result, err := patcher.PatchFile(ctx, path, patch)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !result.Modified {
			t.Error("expected Modified to be true")
		}

		readContent, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("failed to read file: %v", err)
		}
		expected := "Hello world, this is a patched."
		if string(readContent) != expected {
			t.Errorf("expected %q, got %q", expected, string(readContent))
		}
	})

	t.Run("invalid patch format leaves file unchanged", func(t *testing.T) {
		path := filepath.Join(tmpDir, "invalid-patch.txt")
		original := "Original content"
		_, err := patcher.WriteFile(ctx, path, []byte(original))
		if err != nil {
			t.Fatalf("failed to write file: %v", err)
		}

		// Invalid patch format (no >>>)
		patch := "invalid patch format"
		_, err = patcher.PatchFile(ctx, path, patch)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		readContent, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("failed to read file: %v", err)
		}
		if string(readContent) != original {
			t.Errorf("file should be unchanged, got %q", string(readContent))
		}
	})
}

func TestFilePatcher_BackupFile(t *testing.T) {
	tmpDir := t.TempDir()
	patcher := NewFilePatcher(tmpDir)
	ctx := context.Background()

	t.Run("create backup", func(t *testing.T) {
		path := filepath.Join(tmpDir, "backup.txt")
		content := []byte("original content")

		_, err := patcher.WriteFile(ctx, path, content)
		if err != nil {
			t.Fatalf("failed to write file: %v", err)
		}

		backupPath, err := patcher.BackupFile(ctx, path)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if backupPath != path+".bak" {
			t.Errorf("expected backup path %q, got %q", path+".bak", backupPath)
		}

		backupContent, err := os.ReadFile(backupPath)
		if err != nil {
			t.Fatalf("failed to read backup file: %v", err)
		}
		if string(backupContent) != "original content" {
			t.Errorf("backup content mismatch: got %q", string(backupContent))
		}
	})

	t.Run("backup non-existent file fails", func(t *testing.T) {
		path := filepath.Join(tmpDir, "nonexistent.txt")

		_, err := patcher.BackupFile(ctx, path)
		if err == nil {
			t.Fatal("expected error for non-existent file")
		}
	})
}