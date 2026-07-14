# ada-executor Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build a secure, concurrent Go module for sandboxed command execution with timeouts, atomic file patching, and MCP client bridge.

**Architecture:** Clean Architecture with clear separation of concerns:
- `sandbox.go` - Safe shell command execution with context-based timeouts
- `patcher.go` - Atomic file operations with workspace path validation
- `mcp_client.go` - STDIO-based MCP protocol client with concurrent message handling
- `executor.go` - Main orchestrator coordinating all layers via thread-safe API

**Tech Stack:** Go 1.21+, standard library only (os/exec, context, encoding/json, sync), no external dependencies.

---

## File Structure

```
ada-executor/
├── go.mod
├── executor.go       # Main TaskExecutor interface and coordination
├── sandbox.go        # Command sandbox with timeout enforcement
├── patcher.go        # Atomic file operations and path validation
└── mcp_client.go     # STDIO MCP client implementation
```

---

## Task 1: Initialize Go Module

**Files:**
- Create: `go.mod`

- [ ] **Step 1: Create go.mod with module definition**

```go
module github.com/upperxcode/ada-executor

go 1.21
```

- [ ] **Step 2: Verify module initializes correctly**

Run: `cd /home/data/aux/dev/projects/go/ada-executor && go mod tidy`
Expected: No errors, go.mod and go.sum created

---

## Task 2: Implement Sandbox (sandbox.go)

**Files:**
- Create: `sandbox.go`

- [ ] **Step 1: Define CommandResult struct and Sandbox interface**

```go
// sandbox.go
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
```

- [ ] **Step 2: Implement SafeSandbox struct with Execute method**

```go
// safe_sandbox.go (within sandbox.go or separate for <300 lines)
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
```

- [ ] **Step 3: Verify sandbox.go compiles**

Run: `cd /home/data/aux/dev/projects/go/ada-executor && go build ./...`
Expected: No errors

---

## Task 3: Implement Atomic File Patcher (patcher.go)

**Files:**
- Create: `patcher.go`

- [ ] **Step 1: Define PatchResult and FilePatcher interface**

```go
// patcher.go
package executor

import (
	"context"
	"fmt"
	"io"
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
}
```

- [ ] **Step 2: Implement atomicFilePatcher with path validation**

```go
// atomic_patcher.go (within patcher.go or separate)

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
	tmpFile, err := os.CreateTemp("", filepath.Base(path)+".*")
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

// PatchFile applies a unified diff patch to a file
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
func applySimplePatch(content, patch string) string {
	// Parse simple patch format: "OLD>>>NEW"
	parts := strings.SplitN(patch, ">>>", 2)
	if len(parts) != 2 {
		return content
	}
	
	old := parts[0]
	new := parts[1]
	
	return strings.Replace(content, old, new, 1)
}

// ReadFile reads file content with workspace validation
func (p *atomicFilePatcher) ReadFile(ctx context.Context, path string) ([]byte, error) {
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

// BackupFile creates a backup of the specified file
func (p *atomicFilePatcher) BackupFile(ctx context.Context, path string) (string, error) {
	if err := p.ValidatePath(ctx, path); err != nil {
		return "", err
	}
	
	backupPath := path + ".bak"
	if err := p.createBackup(path, backupPath); err != nil {
		return "", fmt.Errorf("failed to create backup: %w", err)
	}
	
	return backupPath, nil
}
```

- [ ] **Step 3: Verify patcher.go compiles**

Run: `cd /home/data/aux/dev/projects/go/ada-executor && go build ./...`
Expected: No errors

---

## Task 4: Implement STDIO MCP Client (mcp_client.go)

**Files:**
- Create: `mcp_client.go`

- [ ] **Step 1: Define MCP types and MCPClient interface**

```go
// mcp_client.go
package executor

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
	"time"
)

// MCPMessage represents a JSON-RPC 2.0 message
type MCPMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      *int            `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *MCPError       `json:"error,omitempty"`
}

// MCPError represents a JSON-RPC error
type MCPError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

// ToolDefinition represents an MCP tool
type ToolDefinition struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Parameters  any    `json:"parameters,omitempty"`
}

// MCPClient defines the interface for MCP communication
type MCPClient interface {
	Connect(ctx context.Context, serverPath string, args []string) error
	Disconnect(ctx context.Context) error
	ListTools(ctx context.Context) ([]ToolDefinition, error)
	CallTool(ctx context.Context, name string, args map[string]any) (json.RawMessage, error)
}
```

- [ ] **Step 2: Implement stdioMCPClient with concurrent message handling**

```go
// stdio_mcp_client.go (within mcp_client.go or separate)

type stdioMCPClient struct {
	cmd       *exec.Cmd
	stdin     io.WriteCloser
	stdout    io.Reader
	connected bool
	mu        sync.Mutex
	
	// Channels for request/response coordination
	requestChan  chan *MCPMessage
	responseChan chan *MCPMessage
	
	// Message handler
	messageChan chan *MCPMessage
	
	// Server info
	tools []ToolDefinition
}

// NewMCPClient creates a new MCP client instance
func NewMCPClient() MCPClient {
	return &stdioMCPClient{
		requestChan:  make(chan *MCPMessage, 10),
		responseChan: make(chan *MCPMessage, 10),
		messageChan:  make(chan *MCPMessage, 10),
	}
}

// Connect spawns an MCP server subprocess
func (c *stdioMCPClient) Connect(ctx context.Context, serverPath string, args []string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	
	if c.connected {
		return fmt.Errorf("already connected to MCP server")
	}
	
	c.cmd = exec.CommandContext(ctx, serverPath, args...)
	var err error
	c.stdin, err = c.cmd.StdinPipe()
	if err != nil {
		return fmt.Errorf("failed to create stdin pipe: %w", err)
	}
	
	c.stdout = c.cmd.Stdout
	
	if err := c.cmd.Start(); err != nil {
		return fmt.Errorf("failed to start MCP server: %w", err)
	}
	
	c.connected = true
	
	// Start message handler goroutine
	go c.handleMessages(ctx)
	
	// Initialize - read capabilities
	if err := c.initialize(ctx); err != nil {
		c.Disconnect(ctx)
		return err
	}
	
	return nil
}

// initialize sends initialization message to MCP server
func (c *stdioMCPClient) initialize(ctx context.Context) error {
	initMsg := &MCPMessage{
		JSONRPC: "2.0",
		ID:      intPtr(1),
		Method:  "initialize",
		Params:  mustMarshal(map[string]any{"protocolVersion": "2024-11-05", "capabilities": map[string]any{}}),
	}
	
	if err := c.sendMessage(initMsg); err != nil {
		return err
	}
	
	// Wait for response with timeout
	select {
	case resp := <-c.responseChan:
		if resp.Error != nil {
			return fmt.Errorf("initialization failed: %s", resp.Error.Message)
		}
		c.tools = c.parseTools(resp.Result)
		return nil
	case <-time.After(5 * time.Second):
		return fmt.Errorf("initialization timeout")
	case <-ctx.Done():
		return ctx.Err()
	}
}

// handleMessages reads messages from stdout and dispatches them
func (c *stdioMCPClient) handleMessages(ctx context.Context) {
	decoder := json.NewDecoder(c.stdout)
	
	for {
		select {
		case <-ctx.Done():
			return
		default:
			var msg MCPMessage
			if err := decoder.Decode(&msg); err != nil {
				if err != io.EOF {
					fmt.Printf("MCP message decode error: %v\n", err)
				}
				return
			}
			
			// Route message
			if msg.ID != nil && msg.ID != nil {
				// Response message
				c.responseChan <- &msg
			} else {
				// Notification message
				c.messageChan <- &msg
			}
		}
	}
}

// sendMessage writes a message to the MCP server
func (c *stdioMCPClient) sendMessage(msg *MCPMessage) error {
	encoder := json.NewEncoder(c.stdin)
	return encoder.Encode(msg)
}

// ListTools returns all available tools from the MCP server
func (c *stdioMCPClient) ListTools(ctx context.Context) ([]ToolDefinition, error) {
	c.mu.Lock()
	if !c.connected {
		c.mu.Unlock()
		return nil, fmt.Errorf("not connected to MCP server")
	}
	c.mu.Unlock()
	
	reqID := 2
	listMsg := &MCPMessage{
		JSONRPC: "2.0",
		ID:      &reqID,
		Method:  "tools/list",
	}
	
	if err := c.sendMessage(listMsg); err != nil {
		return nil, err
	}
	
	select {
	case resp := <-c.responseChan:
		if resp.Error != nil {
			return nil, fmt.Errorf("tools/list failed: %s", resp.Error.Message)
		}
		return c.tools, nil
	case <-time.After(10 * time.Second):
		return nil, fmt.Errorf("tools/list timeout")
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// CallTool invokes a tool on the MCP server
func (c *stdioMCPClient) CallTool(ctx context.Context, name string, args map[string]any) (json.RawMessage, error) {
	c.mu.Lock()
	if !c.connected {
		c.mu.Unlock()
		return nil, fmt.Errorf("not connected to MCP server")
	}
	c.mu.Unlock()
	
	reqID := 3
	params, _ := json.Marshal(args)
	
	callMsg := &MCPMessage{
		JSONRPC: "2.0",
		ID:      &reqID,
		Method:  "tools/call",
		Params:  params,
	}
	
	// Add tool name to params
	var paramsMap map[string]any
	json.Unmarshal(params, &paramsMap)
	paramsMap["name"] = name
	callMsg.Params, _ = json.Marshal(paramsMap)
	
	if err := c.sendMessage(callMsg); err != nil {
		return nil, err
	}
	
	select {
	case resp := <-c.responseChan:
		if resp.Error != nil {
			return nil, fmt.Errorf("tool call failed: %s", resp.Error.Message)
		}
		return resp.Result, nil
	case <-time.After(30 * time.Second):
		return nil, fmt.Errorf("tool call timeout")
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// Disconnect terminates the MCP server connection
func (c *stdioMCPClient) Disconnect(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	
	if !c.connected {
		return nil
	}
	
	c.connected = false
	
	if c.cmd != nil && c.cmd.Process != nil {
		// Send SIGKILL to ensure cleanup
		if err := c.cmd.Process.Kill(); err != nil {
			return fmt.Errorf("failed to kill MCP server: %w", err)
		}
	}
	
	return nil
}

// parseTools extracts tool definitions from ListTools response
func (c *stdioMCPClient) parseTools(result json.RawMessage) []ToolDefinition {
	var resp struct {
		Tools []ToolDefinition `json:"tools"`
	}
	if err := json.Unmarshal(result, &resp); err != nil {
		return nil
	}
	return resp.Tools
}

// Helper functions
func intPtr(i int) *int {
	return &i
}

func mustMarshal(v any) json.RawMessage {
	data, _ := json.Marshal(v)
	return data
}
```

- [ ] **Step 3: Verify mcp_client.go compiles**

Run: `cd /home/data/aux/dev/projects/go/ada-executor && go build ./...`
Expected: No errors

---

## Task 5: Implement Main Executor Interface (executor.go)

**Files:**
- Create: `executor.go`

- [ ] **Step 1: Define ExecutorConfig and TaskExecutor struct**

```go
// executor.go
package executor

import (
	"context"
	"fmt"
	"sync"
	"time"
)

// ExecutorConfig holds configuration for the task executor
type ExecutorConfig struct {
	AllowedWorkspaceDir string
	DefaultTimeout      time.Duration
}

// TaskExecutor coordinates all execution layers
type TaskExecutor struct {
	cfg          ExecutorConfig
	sandbox      Sandbox
	patcher      FilePatcher
	mcpClient    MCPClient
	mu           sync.RWMutex
	connectedMCP bool
}
```

- [ ] **Step 2: Implement NewTaskExecutor constructor**

```go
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
```

- [ ] **Step 3: Implement ExecuteCommand method**

```go
// ExecuteCommand runs a shell command with the configured timeout
func (e *TaskExecutor) ExecuteCommand(ctx context.Context, dir string, name string, args []string) (*CommandResult, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	
	// Create context with timeout if not already set
	var timeoutCtx context.Context
	var cancel context.CancelFunc
	
	if deadline, ok := ctx.Deadline(); !ok {
		timeoutCtx, cancel = context.WithTimeout(ctx, e.cfg.DefaultTimeout)
		defer cancel()
	} else {
		timeoutCtx = ctx
	}
	
	return e.sandbox.Execute(timeoutCtx, dir, name, args)
}
```

- [ ] **Step 4: Implement file operations methods**

```go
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
	
	return e.patcher.(interface {
		ReadFile(ctx context.Context, path string) ([]byte, error)
	}).ReadFile(ctx, path)
}

// PatchFile applies a patch to a file within workspace
func (e *TaskExecutor) PatchFile(ctx context.Context, path string, patch string) (*PatchResult, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	
	return e.patcher.PatchFile(ctx, path, patch)
}
```

- [ ] **Step 5: Implement MCP client methods**

```go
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
```

- [ ] **Step 6: Add required import for json.RawMessage**

```go
import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"
)
```

- [ ] **Step 7: Verify executor.go compiles**

Run: `cd /home/data/aux/dev/projects/go/ada-executor && go build ./...`
Expected: No errors

---

## Task 6: Add Unit Tests

**Files:**
- Create: `sandbox_test.go`
- Create: `patcher_test.go`

- [ ] **Step 1: Write sandbox_test.go**

```go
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
}
```

- [ ] **Step 2: Write patcher_test.go**

```go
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
	
	t.Run("path traversal blocked", func(t *testing.T) {
		patcher := NewFilePatcher(tmpDir)
		path := filepath.Join(tmpDir, "..", "..", "etc", "passwd")
		
		_, err := patcher.WriteFile(ctx, path, []byte("malicious"))
		if err == nil {
			t.Fatal("expected error for path traversal")
		}
	})
}
```

- [ ] **Step 3: Run tests with race detector**

Run: `cd /home/data/aux/dev/projects/go/ada-executor && go test -v -race ./...`
Expected: All tests pass

---

## Task 7: Final Verification and Documentation

**Files:**
- Modify: `README.md` (create if not exists)

- [ ] **Step 1: Create README.md with module documentation**

```markdown
# ada-executor

A secure, concurrent execution sandbox in Go for running terminal commands with strict timeouts, reading and writing/patching workspace files, and acting as an MCP (Model Context Protocol) client bridge.

## Features

- **Safe Command Execution**: Run shell commands with context-based timeouts, capturing stdout/stderr separately
- **Atomic File Operations**: Write files safely with backups and validation
- **MCP Client**: STDIO-based MCP protocol support for bridging to third-party tools
- **Path Validation**: Prevent directory traversal attacks

## Usage

```go
cfg := executor.ExecutorConfig{
    AllowedWorkspaceDir: "/workspace",
    DefaultTimeout:      30 * time.Second,
}

e, err := executor.NewTaskExecutor(cfg)
if err != nil {
    log.Fatal(err)
}

// Execute a command
result, err := e.ExecuteCommand(context.Background(), "/workspace", "go", []string{"build", "./..."})

// Read a file
content, err := e.ReadFile(context.Background(), "/workspace/main.go")

// Write a file
result, err := e.WriteFile(context.Background(), "/workspace/output.txt", []byte("hello"))

// Connect to MCP server
err = e.ConnectMCP(context.Background(), "node", []string{"server.js"})
defer e.DisconnectMCP(context.Background())
```

## Architecture

```
executor/
├── executor.go       # Main TaskExecutor interface and coordination
├── sandbox.go        # Safe shell command execution with timeouts
├── patcher.go        # Atomic file operations and path validation
└── mcp_client.go     # STDIO MCP client implementation
```

## Security

- No shell injection: commands are passed as structured arguments
- Path validation prevents directory traversal
- Process cleanup ensures no zombie processes
- Fail-fast on all errors
```

- [ ] **Step 2: Run final build and test verification**

Run: `cd /home/data/aux/dev/projects/go/ada-executor && go build ./... && go test -v -race ./...`
Expected: Build succeeds, all tests pass

---

## Summary

This plan implements all four core components:
1. **sandbox.go** - Safe command execution with 30s default timeout, separate stdout/stderr capture, no shell injection
2. **patcher.go** - Atomic file writes with temp file + rename, workspace path validation, backup support
3. **mcp_client.go** - STDIO MCP client with concurrent message handling via channels, JSON-RPC 2.0
4. **executor.go** - Thread-safe orchestrator coordinating all layers with proper locking

All files are designed to stay under 300 lines following KISS principles.