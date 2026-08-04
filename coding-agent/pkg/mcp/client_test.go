package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"testing"
	"time"
)

// MockTransport is a test transport that doesn't spawn a process
type MockTransport struct {
	responses [][]byte
	sent      [][]byte
	msgChan   chan []byte
	errChan   chan error
	closed    bool
}

func NewMockTransport() *MockTransport {
	return &MockTransport{
		responses: make([][]byte, 0),
		sent:      make([][]byte, 0),
		msgChan:   make(chan []byte, 100),
		errChan:   make(chan error, 10),
	}
}

func (t *MockTransport) Start(ctx context.Context) error {
	return nil
}

func (t *MockTransport) Close() error {
	if !t.closed {
		t.closed = true
		close(t.msgChan)
		close(t.errChan)
	}
	return nil
}

func (t *MockTransport) Send(ctx context.Context, message interface{}) error {
	data, _ := json.Marshal(message)
	t.sent = append(t.sent, data)
	return nil
}

func (t *MockTransport) Receive(ctx context.Context) (<-chan []byte, <-chan error) {
	return t.msgChan, t.errChan
}

func (t *MockTransport) SimulateResponse(data []byte) {
	t.msgChan <- data
}

func TestClientToolCall(t *testing.T) {
	transport := NewMockTransport()

	client := NewClient(ClientConfig{
		Transport: transport,
		ClientInfo: Implementation{
			Name:    "test-client",
			Version: "1.0.0",
		},
	})

	// Start the transport (no actual process)
	ctx := context.Background()
	client.ctx, client.cancel = context.WithCancel(ctx)
	go client.handleMessages()

	// Simulate an initialize response first
	initResp := Response{
		JSONRPC: JSONRPCVersion,
		ID:      int64(1),
		Result: mustMarshal(InitializeResult{
			ProtocolVersion: ProtocolVersion,
			Capabilities: ServerCapabilities{
				Tools: &ToolsCapability{},
			},
			ServerInfo: Implementation{
				Name:    "test-server",
				Version: "1.0.0",
			},
		}),
	}
	transport.SimulateResponse(mustMarshal(initResp))

	// Simulate a tool call response
	toolResp := Response{
		JSONRPC: JSONRPCVersion,
		ID:      int64(2),
		Result: mustMarshal(CallToolResult{
			Content: []Content{
				{Type: ContentTypeText, Text: "Hello, World!"},
			},
		}),
	}

	// Start the call in a goroutine
	resultChan := make(chan *CallToolResult)
	errChan := make(chan error)

	go func() {
		result, err := client.CallTool(ctx, "greet", map[string]interface{}{"name": "World"})
		if err != nil {
			errChan <- err
			return
		}
		resultChan <- result
	}()

	// Wait a bit and send the response
	time.Sleep(10 * time.Millisecond)
	transport.SimulateResponse(mustMarshal(toolResp))

	// Wait for result
	select {
	case result := <-resultChan:
		if len(result.Content) != 1 {
			t.Fatalf("Expected 1 content, got %d", len(result.Content))
		}
		if result.Content[0].Text != "Hello, World!" {
			t.Errorf("Expected 'Hello, World!', got '%s'", result.Content[0].Text)
		}
	case err := <-errChan:
		t.Fatalf("CallTool failed: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("Timeout waiting for result")
	}

	client.Close()
}

func TestMultiClient(t *testing.T) {
	mc := NewMultiClient()

	servers := mc.ListServers()
	if len(servers) != 0 {
		t.Errorf("Expected 0 servers, got %d", len(servers))
	}

	err := mc.Close()
	if err != nil {
		t.Errorf("Close failed: %v", err)
	}
}

func TestDirectTransport(t *testing.T) {
	reader := bytes.NewBufferString(`{"jsonrpc":"2.0","id":1,"result":{}}` + "\n")
	writer := &bytes.Buffer{}

	transport := NewDirectTransport(reader, writer)

	ctx := context.Background()
	err := transport.Start(ctx)
	if err != nil {
		t.Fatalf("Start failed: %v", err)
	}

	// Wait for the message to be read
	time.Sleep(50 * time.Millisecond)

	msgChan, _ := transport.Receive(ctx)

	select {
	case msg := <-msgChan:
		if !bytes.Contains(msg, []byte(`"id":1`)) {
			t.Errorf("Unexpected message: %s", string(msg))
		}
	case <-time.After(1 * time.Second):
		t.Fatal("Timeout waiting for message")
	}

	transport.Close()
}

func TestServerConfigToTransport(t *testing.T) {
	config := ServerConfig{
		Name:    "test-server",
		Command: "node",
		Args:    []string{"server.js"},
		Env:     map[string]string{"DEBUG": "true"},
		WorkDir: "/tmp",
	}

	transport := config.ToTransport()

	if transport.command != "node" {
		t.Errorf("Expected command 'node', got '%s'", transport.command)
	}

	if len(transport.args) != 1 || transport.args[0] != "server.js" {
		t.Errorf("Expected args ['server.js'], got %v", transport.args)
	}

	if transport.workDir != "/tmp" {
		t.Errorf("Expected workDir '/tmp', got '%s'", transport.workDir)
	}
}

func mustMarshal(v interface{}) json.RawMessage {
	data, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return data
}

// PipeTransport uses io.Pipe for testing
type PipeTransport struct {
	reader  *io.PipeReader
	writer  *io.PipeWriter
	msgChan chan []byte
	errChan chan error
}

func NewPipeTransport() (*PipeTransport, *io.PipeWriter, *io.PipeReader) {
	clientReader, serverWriter := io.Pipe()
	serverReader, clientWriter := io.Pipe()

	return &PipeTransport{
		reader:  clientReader,
		writer:  clientWriter,
		msgChan: make(chan []byte, 100),
		errChan: make(chan error, 10),
	}, serverWriter, serverReader
}

func TestToolTypeSerialization(t *testing.T) {
	tool := Tool{
		Name:        "get_file",
		Description: "Read a file from the filesystem",
		InputSchema: JSONSchema{
			Type: "object",
			Properties: map[string]Property{
				"path": {
					Type:        "string",
					Description: "Path to the file",
				},
			},
			Required: []string{"path"},
		},
	}

	data, err := json.Marshal(tool)
	if err != nil {
		t.Fatalf("Marshal failed: %v", err)
	}

	var parsed Tool
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("Unmarshal failed: %v", err)
	}

	if parsed.Name != "get_file" {
		t.Errorf("Expected name 'get_file', got '%s'", parsed.Name)
	}

	if parsed.InputSchema.Type != "object" {
		t.Errorf("Expected schema type 'object', got '%s'", parsed.InputSchema.Type)
	}

	pathProp, ok := parsed.InputSchema.Properties["path"]
	if !ok {
		t.Fatal("Expected 'path' property")
	}

	if pathProp.Type != "string" {
		t.Errorf("Expected path type 'string', got '%s'", pathProp.Type)
	}
}

func TestCallToolResultSerialization(t *testing.T) {
	result := CallToolResult{
		Content: []Content{
			{Type: ContentTypeText, Text: "File content here"},
			{Type: ContentTypeImage, MimeType: "image/png", Data: "base64data"},
		},
		IsError: false,
	}

	data, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("Marshal failed: %v", err)
	}

	var parsed CallToolResult
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("Unmarshal failed: %v", err)
	}

	if len(parsed.Content) != 2 {
		t.Fatalf("Expected 2 content items, got %d", len(parsed.Content))
	}

	if parsed.Content[0].Type != ContentTypeText {
		t.Errorf("Expected type 'text', got '%s'", parsed.Content[0].Type)
	}

	if parsed.Content[0].Text != "File content here" {
		t.Errorf("Expected text 'File content here', got '%s'", parsed.Content[0].Text)
	}
}
