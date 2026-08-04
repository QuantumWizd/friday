package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
)

// Transport defines the interface for MCP communication
type Transport interface {
	// Start starts the transport (e.g., launches the server process)
	Start(ctx context.Context) error
	// Close closes the transport
	Close() error
	// Send sends a message to the server
	Send(ctx context.Context, message interface{}) error
	// Receive receives messages from the server
	Receive(ctx context.Context) (<-chan []byte, <-chan error)
}

// StdioTransport implements Transport using stdin/stdout of a subprocess
type StdioTransport struct {
	command string
	args    []string
	env     []string
	workDir string

	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout io.ReadCloser
	stderr io.ReadCloser

	msgChan chan []byte
	errChan chan error

	mu       sync.Mutex
	started  bool
	closed   bool
	cancelFn context.CancelFunc
}

// StdioTransportConfig contains configuration for StdioTransport
type StdioTransportConfig struct {
	Command string
	Args    []string
	Env     []string
	WorkDir string
}

// NewStdioTransport creates a new stdio transport
func NewStdioTransport(config StdioTransportConfig) *StdioTransport {
	return &StdioTransport{
		command: config.Command,
		args:    config.Args,
		env:     config.Env,
		workDir: config.WorkDir,
		msgChan: make(chan []byte, 100),
		errChan: make(chan error, 10),
	}
}

// Start starts the MCP server process
func (t *StdioTransport) Start(ctx context.Context) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.started {
		return fmt.Errorf("transport already started")
	}
	if t.closed {
		return fmt.Errorf("transport was closed")
	}

	// Create context with cancel for the process
	ctx, cancel := context.WithCancel(ctx)
	t.cancelFn = cancel

	// Create the command
	t.cmd = exec.CommandContext(ctx, t.command, t.args...)

	// Set environment - ALWAYS include parent env, then add our own
	t.cmd.Env = append(os.Environ(), t.env...)

	// Set working directory
	if t.workDir != "" {
		t.cmd.Dir = t.workDir
	}

	// Set up pipes
	var err error
	t.stdin, err = t.cmd.StdinPipe()
	if err != nil {
		return fmt.Errorf("failed to create stdin pipe: %w", err)
	}

	t.stdout, err = t.cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("failed to create stdout pipe: %w", err)
	}

	t.stderr, err = t.cmd.StderrPipe()
	if err != nil {
		return fmt.Errorf("failed to create stderr pipe: %w", err)
	}

	// Start the process
	if err := t.cmd.Start(); err != nil {
		return fmt.Errorf("failed to start MCP server: %w", err)
	}

	t.started = true

	// Start reading stdout in a goroutine
	go t.readMessages(ctx)

	// Start reading stderr in a goroutine (for logging)
	go t.readStderr(ctx)

	// Wait for process to exit in a goroutine
	go func() {
		err := t.cmd.Wait()
		if err != nil && ctx.Err() == nil {
			t.errChan <- fmt.Errorf("MCP server exited: %w", err)
		}
	}()

	return nil
}

// readMessages reads JSON-RPC messages from stdout
func (t *StdioTransport) readMessages(ctx context.Context) {
	reader := bufio.NewReader(t.stdout)

	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		// Read a line (each JSON-RPC message is a single line)
		line, err := reader.ReadBytes('\n')
		if err != nil {
			if err != io.EOF && ctx.Err() == nil {
				t.errChan <- fmt.Errorf("failed to read from stdout: %w", err)
			}
			return
		}

		// Skip empty lines
		if len(line) == 0 || (len(line) == 1 && line[0] == '\n') {
			continue
		}

		// Trim the newline
		line = line[:len(line)-1]
		if len(line) > 0 && line[len(line)-1] == '\r' {
			line = line[:len(line)-1]
		}

		if len(line) == 0 {
			continue
		}

		// Send to channel
		select {
		case t.msgChan <- line:
		case <-ctx.Done():
			return
		}
	}
}

// readStderr reads stderr for logging/debugging
func (t *StdioTransport) readStderr(ctx context.Context) {
	reader := bufio.NewReader(t.stderr)

	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		line, err := reader.ReadBytes('\n')
		if err != nil {
			if err != io.EOF && ctx.Err() == nil {
				// Log stderr errors but don't fail
				fmt.Fprintf(os.Stderr, "[MCP Server stderr error]: %v\n", err)
			}
			return
		}

		// Log stderr output
		if len(line) > 0 {
			fmt.Fprintf(os.Stderr, "[MCP Server]: %s", string(line))
		}
	}
}

// Close closes the transport and kills the server process
func (t *StdioTransport) Close() error {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.closed {
		return nil
	}
	t.closed = true

	// Cancel the context
	if t.cancelFn != nil {
		t.cancelFn()
	}

	// Close stdin to signal the server
	if t.stdin != nil {
		t.stdin.Close()
	}

	// Kill the process if still running
	if t.cmd != nil && t.cmd.Process != nil {
		t.cmd.Process.Kill()
	}

	close(t.msgChan)
	close(t.errChan)

	return nil
}

// Send sends a message to the MCP server
func (t *StdioTransport) Send(ctx context.Context, message interface{}) error {
	t.mu.Lock()
	if !t.started || t.closed {
		t.mu.Unlock()
		return fmt.Errorf("transport not ready")
	}
	t.mu.Unlock()

	data, err := json.Marshal(message)
	if err != nil {
		return fmt.Errorf("failed to marshal message: %w", err)
	}

	// Append newline
	data = append(data, '\n')

	// Write to stdin
	_, err = t.stdin.Write(data)
	if err != nil {
		return fmt.Errorf("failed to write message: %w", err)
	}

	return nil
}

// Receive returns channels for receiving messages and errors
func (t *StdioTransport) Receive(ctx context.Context) (<-chan []byte, <-chan error) {
	return t.msgChan, t.errChan
}

// ServerConfig represents configuration for an MCP server
type ServerConfig struct {
	// Name is a human-readable name for the server
	Name string `json:"name"`
	// Command is the command to run (e.g., "npx", "node", "go")
	Command string `json:"command"`
	// Args are the arguments to pass to the command
	Args []string `json:"args"`
	// Env are additional environment variables
	Env map[string]string `json:"env,omitempty"`
	// WorkDir is the working directory for the server
	WorkDir string `json:"workDir,omitempty"`
}

// ToTransport creates a StdioTransport from the config
func (c *ServerConfig) ToTransport() *StdioTransport {
	var env []string
	for k, v := range c.Env {
		env = append(env, fmt.Sprintf("%s=%s", k, v))
	}

	return NewStdioTransport(StdioTransportConfig{
		Command: c.Command,
		Args:    c.Args,
		Env:     env,
		WorkDir: c.WorkDir,
	})
}

// DirectTransport wraps existing stdin/stdout for testing
type DirectTransport struct {
	reader  *bufio.Reader
	writer  io.Writer
	msgChan chan []byte
	errChan chan error
	closed  bool
	mu      sync.Mutex
}

// NewDirectTransport creates a transport from existing reader/writer
func NewDirectTransport(reader io.Reader, writer io.Writer) *DirectTransport {
	return &DirectTransport{
		reader:  bufio.NewReader(reader),
		writer:  writer,
		msgChan: make(chan []byte, 100),
		errChan: make(chan error, 10),
	}
}

// Start starts reading from the reader
func (t *DirectTransport) Start(ctx context.Context) error {
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			default:
			}

			line, err := t.reader.ReadBytes('\n')
			if err != nil {
				if err != io.EOF && ctx.Err() == nil {
					t.errChan <- err
				}
				return
			}

			if len(line) > 0 {
				// Trim newline
				line = line[:len(line)-1]
				if len(line) > 0 && line[len(line)-1] == '\r' {
					line = line[:len(line)-1]
				}
				if len(line) > 0 {
					select {
					case t.msgChan <- line:
					case <-ctx.Done():
						return
					}
				}
			}
		}
	}()
	return nil
}

// Close closes the transport
func (t *DirectTransport) Close() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.closed {
		t.closed = true
		close(t.msgChan)
		close(t.errChan)
	}
	return nil
}

// Send sends a message
func (t *DirectTransport) Send(ctx context.Context, message interface{}) error {
	data, err := json.Marshal(message)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	_, err = t.writer.Write(data)
	return err
}

// Receive returns message and error channels
func (t *DirectTransport) Receive(ctx context.Context) (<-chan []byte, <-chan error) {
	return t.msgChan, t.errChan
}
