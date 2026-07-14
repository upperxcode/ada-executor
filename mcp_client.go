package executor

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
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

// stdioMCPClient implements MCPClient over stdin/stdout
type stdioMCPClient struct {
	cmd       *exec.Cmd
	stdin     io.WriteCloser
	stdout    io.Reader
	connected bool
	mu        sync.Mutex
	responseChan chan *MCPMessage
	tools []ToolDefinition
}

// NewMCPClient creates a new MCP client instance
func NewMCPClient() MCPClient {
	return &stdioMCPClient{
		responseChan: make(chan *MCPMessage, 10),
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

	stdoutPipe, err := c.cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("failed to create stdout pipe: %w", err)
	}
	c.stdout = stdoutPipe

	if err := c.cmd.Start(); err != nil {
		return fmt.Errorf("failed to start MCP server: %w", err)
	}

	c.connected = true
	go c.handleMessages(ctx)

	if err := c.initialize(ctx); err != nil {
		c.Disconnect(ctx)
		return err
	}
	return nil
}

func (c *stdioMCPClient) initialize(ctx context.Context) error {
	initMsg := &MCPMessage{
		JSONRPC: "2.0",
		ID:      intPtr(1),
		Method:  "initialize",
		Params:  json.RawMessage(`{"protocolVersion":"2024-11-05","capabilities":{}}`),
	}

	encoder := json.NewEncoder(c.stdin)
	if err := encoder.Encode(initMsg); err != nil {
		return err
	}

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
			if msg.ID != nil {
				select {
				case c.responseChan <- &msg:
				case <-ctx.Done():
					return
				}
			}
		}
	}
}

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

	encoder := json.NewEncoder(c.stdin)
	if err := encoder.Encode(listMsg); err != nil {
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

func (c *stdioMCPClient) CallTool(ctx context.Context, name string, args map[string]any) (json.RawMessage, error) {
	c.mu.Lock()
	if !c.connected {
		c.mu.Unlock()
		return nil, fmt.Errorf("not connected to MCP server")
	}
	c.mu.Unlock()

	args["name"] = name
	params, _ := json.Marshal(args)

	reqID := 3
	callMsg := &MCPMessage{
		JSONRPC: "2.0",
		ID:      &reqID,
		Method:  "tools/call",
		Params:  params,
	}

	encoder := json.NewEncoder(c.stdin)
	if err := encoder.Encode(callMsg); err != nil {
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

func (c *stdioMCPClient) Disconnect(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if !c.connected {
		return nil
	}

	c.connected = false
	if c.cmd != nil && c.cmd.Process != nil {
		if err := c.cmd.Process.Kill(); err != nil {
			return fmt.Errorf("failed to kill MCP server: %w", err)
		}
		c.cmd.Process.Wait()
	}
	return nil
}

func (c *stdioMCPClient) parseTools(result json.RawMessage) []ToolDefinition {
	var resp struct{ Tools []ToolDefinition `json:"tools"` }
	if err := json.Unmarshal(result, &resp); err != nil {
		return nil
	}
	return resp.Tools
}

func intPtr(i int) *int { return &i }