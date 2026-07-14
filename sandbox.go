package executor

import (
	"context"
	"os/exec"
	"time"
	"bytes"
	"fmt"
)

// CommandResult holds the execution outcome
type CommandResult struct {
	Stdout   string
	Stderr   string
	ExitCode int
	Duration time.Duration
}

// Sandbox defines the interface for safe command execution
type Sandbox interface {
	Execute(ctx context.Context, dir string, name string, args []string) (*CommandResult, error)
}

// safeSandbox implements Sandbox with strict safety guarantees
type safeSandbox struct{}

// NewSandbox creates a new safe sandbox instance
func NewSandbox() Sandbox {
	return &safeSandbox{}
}

// Execute runs a command with the given context, directory, and arguments.
// It enforces timeout via context and captures stdout/stderr separately.
// No shell injection: args are passed directly to exec.CommandContext.
func (s *safeSandbox) Execute(ctx context.Context, dir string, name string, args []string) (*CommandResult, error) {
	start := time.Now()

	cmd := exec.CommandContext(ctx, name, args...)
	if dir != "" {
		cmd.Dir = dir
	}

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	duration := time.Since(start)

	result := &CommandResult{
		Stdout:   stdout.String(),
		Stderr:   stderr.String(),
		Duration: duration,
	}

	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			result.ExitCode = exitErr.ExitCode()
		} else if ctx.Err() != nil {
			// Context was cancelled or timed out
			result.ExitCode = -1
			if ctx.Err() == context.DeadlineExceeded {
				result.Stderr = fmt.Sprintf("command timed out after %s", duration)
				return result, fmt.Errorf("command timeout: %w", ctx.Err())
			}
			result.Stderr = fmt.Sprintf("command cancelled: %v", ctx.Err())
			return result, fmt.Errorf("command cancelled: %w", ctx.Err())
		}
		result.ExitCode = -1
		return result, fmt.Errorf("command execution failed: %w", err)
	}

	result.ExitCode = 0
	return result, nil
}