# ada-executor

A secure, concurrent execution sandbox in Go for running terminal commands with strict timeouts, reading and writing/patching workspace files, and acting as an MCP (Model Context Protocol) client bridge.

## Features

- **Safe Command Execution**: Run shell commands with context-based timeouts, capturing stdout/stderr separately
- **Atomic File Operations**: Write files safely with backups and validation
- **MCP Client**: STDIO-based MCP protocol support for bridging to third-party tools
- **Path Validation**: Prevent directory traversal attacks

## Architecture

```
executor/
├── executor.go       # Main TaskExecutor interface and coordination
├── sandbox.go        # Safe shell command execution with timeouts
├── patcher.go        # Atomic file operations and path validation
└── mcp_client.go     # STDIO MCP client implementation
```

## Usage

```go
package main

import (
    "context"
    "fmt"
    "time"
    
    "github.com/upperxcode/ada-executor"
)

func main() {
    cfg := executor.ExecutorConfig{
        AllowedWorkspaceDir: "/workspace",
        DefaultTimeout:      30 * time.Second,
    }

    e, err := executor.NewTaskExecutor(cfg)
    if err != nil {
        panic(err)
    }

    // Execute a command
    result, err := e.ExecuteCommand(context.Background(), "/workspace", "go", []string{"build", "./..."})
    if err != nil {
        fmt.Printf("Command failed: %v\n", result.Stderr)
    }
    fmt.Printf("Output: %s\n", result.Stdout)

    // Read a file
    content, err := e.ReadFile(context.Background(), "/workspace/main.go")
    if err != nil {
        panic(err)
    }
    fmt.Printf("File content: %s\n", string(content))

    // Write a file
    _, err = e.WriteFile(context.Background(), "/workspace/output.txt", []byte("hello"))
    if err != nil {
        panic(err)
    }

    // Connect to an MCP server (e.g., a Node.js or Python MCP tool)
    err = e.ConnectMCP(context.Background(), "node", []string{"server.js"})
    if err != nil {
        panic(err)
    }
    defer e.DisconnectMCP(context.Background())

    // List available tools
    tools, err := e.ListTools(context.Background())
    if err != nil {
        panic(err)
    }
    for _, tool := range tools {
        fmt.Printf("Tool: %s - %s\n", tool.Name, tool.Description)
    }

    // Call a tool
    resultJSON, err := e.CallTool(context.Background(), "example_tool", map[string]any{"param": "value"})
    if err != nil {
        panic(err)
    }
    fmt.Printf("Tool result: %s\n", string(resultJSON))
}
```

## Security

### No Shell Injection

Commands are executed using `exec.CommandContext` with structured arguments:

```go
// SAFE: Arguments passed as separate parameters
result, err := e.ExecuteCommand(ctx, ".", "go", []string{"build", "-o", "app", "main.go"})

// DANGEROUS: Never use shell -c with user input
// DO NOT: exec.CommandContext(ctx, "sh", "-c", userCommand)
```

### Path Validation

All file operations are restricted to the configured workspace directory:

```go
cfg := executor.ExecutorConfig{
    AllowedWorkspaceDir: "/workspace", // Only this directory is accessible
}
```

### Process Cleanup

All spawned processes are properly killed when the context is cancelled:

```go
ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
defer cancel()

result, err := e.ExecuteCommand(ctx, ".", "long-running-command", nil)
// Process is automatically killed on timeout
```

## API Reference

### ExecutorConfig

```go
type ExecutorConfig struct {
    AllowedWorkspaceDir string    // Required: directory for file operations
    DefaultTimeout      time.Duration  // Optional: default command timeout (default 30s)
}
```

### TaskExecutor

```go
// Create a new executor
e, err := executor.NewTaskExecutor(cfg)

// Execute commands
result, err := e.ExecuteCommand(ctx, dir, name, args)
result, err := e.ExecuteCommandWithTimeout(ctx, dir, name, args, timeout)

// File operations
content, err := e.ReadFile(ctx, path)
result, err := e.WriteFile(ctx, path, content)
result, err := e.PatchFile(ctx, path, patch)
backupPath, err := e.BackupFile(ctx, path)

// MCP operations
err := e.ConnectMCP(ctx, serverPath, args)
err := e.DisconnectMCP(ctx)
tools, err := e.ListTools(ctx)
result, err := e.CallTool(ctx, name, args)
result, err := e.ExecuteTool(ctx, serverPath, args, toolName, toolArgs)
```

### CommandResult

```go
type CommandResult struct {
    Stdout   string        // Captured stdout
    Stderr   string        // Captured stderr
    ExitCode int           // Process exit code (-1 for timeout/cancelled)
    Duration time.Duration // Execution duration
}
```

### PatchResult

```go
type PatchResult struct {
    OriginalPath string        // Path to the modified file
    BackupPath   string        // Path to backup file (if created)
    Modified     bool          // Whether the file was modified
    Duration     time.Duration // Operation duration
}
```

## Testing

```bash
# Run tests with race detector
go test -v -race ./...

# Run specific tests
go test -v -run TestSandbox_Execute
go test -v -run TestFilePatcher_WriteFile
```

## Development

```bash
# Build
go build ./...

# Format
gofmt -s -w .

# Run linter
golangci-lint run
```

## License

MIT License