package executor

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"
)

// ExecutorConfig holds configuration for the task executor
type ExecutorConfig struct {
	AllowedWorkspaceDir string
	DefaultTimeout      time.Duration
}

// TaskExecutor coordinates all execution layers with thread-safe access
type TaskExecutor struct {
	cfg           ExecutorConfig
	sandbox       Sandbox
	patcher       FilePatcher
	mcpClient     MCPClient
	mu            sync.RWMutex
	connectedMCP  bool
}

// NewTaskExecutor creates a new TaskExecutor with the given configuration
func NewTaskExecutor(cfg ExecutorConfig) (*TaskExecutor, error) {
	if cfg.AllowedWorkspaceDir == "" {
		return nil, fmt.Errorf("allowed workspace directory is required")
	}

	if cfg.DefaultTimeout <= 0 {
		cfg.DefaultTimeout = 30 * time.Second
	}

	return &TaskExecutor{
		cfg:       cfg,
		sandbox:   NewSandbox(),
		patcher:   NewFilePatcher(cfg.AllowedWorkspaceDir),
		mcpClient: NewMCPClient(),
	}, nil
}

// ExecuteCommand runs a shell command with the configured timeout
func (e *TaskExecutor) ExecuteCommand(ctx context.Context, dir string, name string, args []string) (*CommandResult, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()

	// Create context with timeout if not already set
	var timeoutCtx context.Context
	var cancel context.CancelFunc

	if _, ok := ctx.Deadline(); !ok {
		timeoutCtx, cancel = context.WithTimeout(ctx, e.cfg.DefaultTimeout)
		defer cancel()
	} else {
		timeoutCtx = ctx
	}

	return e.sandbox.Execute(timeoutCtx, dir, name, args)
}

// ExecuteCommandWithTimeout runs a shell command with a custom timeout
func (e *TaskExecutor) ExecuteCommandWithTimeout(ctx context.Context, dir string, name string, args []string, timeout time.Duration) (*CommandResult, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()

	// Create context with custom timeout
	var timeoutCtx context.Context
	var cancel context.CancelFunc

	if _, ok := ctx.Deadline(); !ok {
		timeoutCtx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	} else {
		timeoutCtx = ctx
	}

	return e.sandbox.Execute(timeoutCtx, dir, name, args)
}

// WriteFile atomically writes content to a file within workspace
func (e *TaskExecutor) WriteFile(ctx context.Context, path string, content []byte) (*PatchResult, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()

	return e.patcher.WriteFile(ctx, path, content)
}

// ReadFile reads file content with workspace validation
func (e *TaskExecutor) ReadFile(ctx context.Context, path string) ([]byte, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()

	return e.patcher.ReadFile(ctx, path)
}

// PatchFile applies a patch to a file within workspace
func (e *TaskExecutor) PatchFile(ctx context.Context, path string, patch string) (*PatchResult, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()

	return e.patcher.PatchFile(ctx, path, patch)
}

// PatchFileWithDiff applies a unified diff patch to a file within workspace
func (e *TaskExecutor) PatchFileWithDiff(ctx context.Context, path string, diff string) (*PatchResult, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()

	return e.patcher.(interface {
		PatchFileWithDiff(ctx context.Context, path string, diff string) (*PatchResult, error)
	}).PatchFileWithDiff(ctx, path, diff)
}

// BackupFile creates a backup of the specified file
func (e *TaskExecutor) BackupFile(ctx context.Context, path string) (string, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()

	return e.patcher.BackupFile(ctx, path)
}

// ConnectMCP spawns an MCP server subprocess
func (e *TaskExecutor) ConnectMCP(ctx context.Context, serverPath string, args []string) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	if e.connectedMCP {
		return fmt.Errorf("already connected to MCP server")
	}

	if err := e.mcpClient.Connect(ctx, serverPath, args); err != nil {
		return fmt.Errorf("failed to connect to MCP server: %w", err)
	}

	e.connectedMCP = true
	return nil
}

// DisconnectMCP terminates the MCP server connection
func (e *TaskExecutor) DisconnectMCP(ctx context.Context) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	if !e.connectedMCP {
		return nil
	}

	if err := e.mcpClient.Disconnect(ctx); err != nil {
		return fmt.Errorf("failed to disconnect MCP server: %w", err)
	}

	e.connectedMCP = false
	return nil
}

// ListTools returns available tools from the MCP server
func (e *TaskExecutor) ListTools(ctx context.Context) ([]ToolDefinition, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()

	if !e.connectedMCP {
		return nil, fmt.Errorf("not connected to MCP server")
	}

	return e.mcpClient.ListTools(ctx)
}

// CallTool invokes a tool on the MCP server
func (e *TaskExecutor) CallTool(ctx context.Context, name string, args map[string]any) (json.RawMessage, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()

	if !e.connectedMCP {
		return nil, fmt.Errorf("not connected to MCP server")
	}

	return e.mcpClient.CallTool(ctx, name, args)
}

// ExecuteTool is a convenience method that combines MCP connection and tool execution
func (e *TaskExecutor) ExecuteTool(ctx context.Context, serverPath string, serverArgs []string, toolName string, toolArgs map[string]any) (json.RawMessage, error) {
	// Connect if not already connected
	if !e.connectedMCP {
		if err := e.ConnectMCP(ctx, serverPath, serverArgs); err != nil {
			return nil, err
		}
		defer e.DisconnectMCP(ctx)
	}

	return e.CallTool(ctx, toolName, toolArgs)
}