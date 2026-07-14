package executor

import (
	"context"
	"testing"
	"time"
)

func TestSandbox_Execute(t *testing.T) {
	sandbox := NewSandbox()

	t.Run("successful command", func(t *testing.T) {
		ctx := context.Background()
		result, err := sandbox.Execute(ctx, "", "echo", []string{"hello"})

		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result.ExitCode != 0 {
			t.Errorf("expected exit code 0, got %d", result.ExitCode)
		}
		if result.Stdout != "hello\n" {
			t.Errorf("expected stdout 'hello\\n', got %q", result.Stdout)
		}
	})

	t.Run("command timeout", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		defer cancel()

		result, err := sandbox.Execute(ctx, "", "sleep", []string{"5"})

		if err == nil {
			t.Fatal("expected timeout error")
		}
		if result.ExitCode != -1 {
			t.Errorf("expected exit code -1 for timeout, got %d", result.ExitCode)
		}
	})

	t.Run("failing command", func(t *testing.T) {
		ctx := context.Background()
		result, err := sandbox.Execute(ctx, "", "ls", []string{"/nonexistent"})

		if err == nil {
			t.Fatal("expected error for failing command")
		}
		if result.ExitCode == 0 {
			t.Error("expected non-zero exit code")
		}
	})

	t.Run("command with arguments", func(t *testing.T) {
		ctx := context.Background()
		result, err := sandbox.Execute(ctx, "", "echo", []string{"arg1", "arg2", "arg3"})

		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		expected := "arg1 arg2 arg3\n"
		if result.Stdout != expected {
			t.Errorf("expected stdout %q, got %q", expected, result.Stdout)
		}
	})

	t.Run("command with working directory", func(t *testing.T) {
		ctx := context.Background()
		result, err := sandbox.Execute(ctx, "/tmp", "pwd", []string{})

		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result.ExitCode != 0 {
			t.Errorf("expected exit code 0, got %d", result.ExitCode)
		}
		if result.Stdout != "/tmp\n" {
			t.Errorf("expected stdout '/tmp\\n', got %q", result.Stdout)
		}
	})
}

func TestSandbox_ContextCancellation(t *testing.T) {
	sandbox := NewSandbox()

	t.Run("context cancelled before execution", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel() // Cancel immediately

		result, err := sandbox.Execute(ctx, "", "echo", []string{"hello"})

		if err == nil {
			t.Fatal("expected error for cancelled context")
		}
		if result == nil {
			t.Error("expected non-nil result for cancelled context")
		}
	})
}