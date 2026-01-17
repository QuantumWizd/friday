package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sync"
)

// Protocol constants
const (
	ProtocolVersion = "2024-11-05"
	JSONRPCVersion  = "2.0"
)

// JSON-RPC types
type Request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      interface{}     `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type Response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      interface{}     `json:"id,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *RPCError       `json:"error,omitempty"`
}

type Notification struct {
	JSONRPC string          `json:"jsonrpc"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type RPCError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

// Error codes
const (
	ParseError     = -32700
	InvalidRequest = -32600
	MethodNotFound = -32601
	InvalidParams  = -32602
	InternalError  = -32603
)

// MCP types
type Implementation struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type ServerCapabilities struct {
	Tools     *ToolsCapability     `json:"tools,omitempty"`
	Resources *ResourcesCapability `json:"resources,omitempty"`
}

type ToolsCapability struct {
	ListChanged bool `json:"listChanged,omitempty"`
}

type ResourcesCapability struct {
	Subscribe   bool `json:"subscribe,omitempty"`
	ListChanged bool `json:"listChanged,omitempty"`
}

type ClientCapabilities struct {
	Roots *RootsCapability `json:"roots,omitempty"`
}

type RootsCapability struct {
	ListChanged bool `json:"listChanged,omitempty"`
}

type InitializeParams struct {
	ProtocolVersion string             `json:"protocolVersion"`
	Capabilities    ClientCapabilities `json:"capabilities"`
	ClientInfo      Implementation     `json:"clientInfo"`
}

type InitializeResult struct {
	ProtocolVersion string             `json:"protocolVersion"`
	Capabilities    ServerCapabilities `json:"capabilities"`
	ServerInfo      Implementation     `json:"serverInfo"`
	Instructions    string             `json:"instructions,omitempty"`
}

type Tool struct {
	Name        string     `json:"name"`
	Description string     `json:"description,omitempty"`
	InputSchema JSONSchema `json:"inputSchema"`
}

type JSONSchema struct {
	Type        string              `json:"type"`
	Properties  map[string]Property `json:"properties,omitempty"`
	Required    []string            `json:"required,omitempty"`
	Description string              `json:"description,omitempty"`
}

type Property struct {
	Type        string   `json:"type,omitempty"`
	Description string   `json:"description,omitempty"`
	Enum        []string `json:"enum,omitempty"`
	Default     any      `json:"default,omitempty"`
}

type ListToolsResult struct {
	Tools []Tool `json:"tools"`
}

type CallToolParams struct {
	Name      string                 `json:"name"`
	Arguments map[string]interface{} `json:"arguments,omitempty"`
}

type CallToolResult struct {
	Content []Content `json:"content"`
	IsError bool      `json:"isError,omitempty"`
}

type Content struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	MimeType string `json:"mimeType,omitempty"`
	Data     string `json:"data,omitempty"`
}

type Resource struct {
	URI         string `json:"uri"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	MimeType    string `json:"mimeType,omitempty"`
}

type ListResourcesResult struct {
	Resources []Resource `json:"resources"`
}

type ReadResourceParams struct {
	URI string `json:"uri"`
}

type ReadResourceResult struct {
	Contents []ResourceContent `json:"contents"`
}

type ResourceContent struct {
	URI      string `json:"uri"`
	MimeType string `json:"mimeType,omitempty"`
	Text     string `json:"text,omitempty"`
	Blob     string `json:"blob,omitempty"`
}

// ToolHandler is a function that handles a tool call
type ToolHandler func(ctx context.Context, args map[string]interface{}) (*CallToolResult, error)

// ResourceHandler is a function that handles resource reads
type ResourceHandler func(ctx context.Context, uri string) (*ReadResourceResult, error)

// MCPServer represents an MCP server
type MCPServer struct {
	name         string
	version      string
	instructions string

	tools         map[string]Tool
	toolHandlers  map[string]ToolHandler
	resources     []Resource
	resourceHandler ResourceHandler

	reader *bufio.Reader
	writer io.Writer

	mu          sync.RWMutex
	initialized bool
	ctx         context.Context
	cancel      context.CancelFunc
}

// NewMCPServer creates a new MCP server
func NewMCPServer(name, version string) *MCPServer {
	return &MCPServer{
		name:         name,
		version:      version,
		tools:        make(map[string]Tool),
		toolHandlers: make(map[string]ToolHandler),
		resources:    make([]Resource, 0),
	}
}

// SetInstructions sets the server instructions
func (s *MCPServer) SetInstructions(instructions string) {
	s.instructions = instructions
}

// RegisterTool registers a tool with the server
func (s *MCPServer) RegisterTool(tool Tool, handler ToolHandler) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tools[tool.Name] = tool
	s.toolHandlers[tool.Name] = handler
}

// RegisterResource registers a resource
func (s *MCPServer) RegisterResource(resource Resource) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.resources = append(s.resources, resource)
}

// SetResourceHandler sets the handler for resource reads
func (s *MCPServer) SetResourceHandler(handler ResourceHandler) {
	s.resourceHandler = handler
}

// Run starts the server and processes messages from stdin
func (s *MCPServer) Run(ctx context.Context) error {
	s.ctx, s.cancel = context.WithCancel(ctx)
	s.reader = bufio.NewReader(os.Stdin)
	s.writer = os.Stdout

	for {
		select {
		case <-s.ctx.Done():
			return s.ctx.Err()
		default:
		}

		line, err := s.reader.ReadBytes('\n')
		if err != nil {
			if err == io.EOF {
				return nil
			}
			return fmt.Errorf("read error: %w", err)
		}

		if len(line) == 0 {
			continue
		}

		// Trim newline
		line = line[:len(line)-1]
		if len(line) > 0 && line[len(line)-1] == '\r' {
			line = line[:len(line)-1]
		}

		if len(line) == 0 {
			continue
		}

		s.handleMessage(line)
	}
}

// handleMessage processes a single JSON-RPC message
func (s *MCPServer) handleMessage(data []byte) {
	// Parse the message
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		s.sendError(nil, ParseError, "Parse error")
		return
	}

	// Check if it's a notification (no ID)
	_, hasID := raw["id"]
	if !hasID {
		// It's a notification
		var notif Notification
		if err := json.Unmarshal(data, &notif); err != nil {
			return // Ignore malformed notifications
		}
		s.handleNotification(&notif)
		return
	}

	// It's a request
	var req Request
	if err := json.Unmarshal(data, &req); err != nil {
		s.sendError(nil, InvalidRequest, "Invalid request")
		return
	}

	s.handleRequest(&req)
}

// handleRequest processes a JSON-RPC request
func (s *MCPServer) handleRequest(req *Request) {
	switch req.Method {
	case "initialize":
		s.handleInitialize(req)
	case "ping":
		s.handlePing(req)
	case "tools/list":
		s.handleListTools(req)
	case "tools/call":
		s.handleCallTool(req)
	case "resources/list":
		s.handleListResources(req)
	case "resources/read":
		s.handleReadResource(req)
	default:
		s.sendError(req.ID, MethodNotFound, fmt.Sprintf("Method not found: %s", req.Method))
	}
}

// handleNotification processes a JSON-RPC notification
func (s *MCPServer) handleNotification(notif *Notification) {
	switch notif.Method {
	case "notifications/initialized":
		s.mu.Lock()
		s.initialized = true
		s.mu.Unlock()
	case "notifications/cancelled":
		// Handle cancellation if needed
	}
}

// handleInitialize handles the initialize request
func (s *MCPServer) handleInitialize(req *Request) {
	result := InitializeResult{
		ProtocolVersion: ProtocolVersion,
		Capabilities: ServerCapabilities{
			Tools: &ToolsCapability{},
		},
		ServerInfo: Implementation{
			Name:    s.name,
			Version: s.version,
		},
		Instructions: s.instructions,
	}

	if len(s.resources) > 0 || s.resourceHandler != nil {
		result.Capabilities.Resources = &ResourcesCapability{}
	}

	s.sendResult(req.ID, result)
}

// handlePing handles ping requests
func (s *MCPServer) handlePing(req *Request) {
	s.sendResult(req.ID, map[string]interface{}{})
}

// handleListTools handles tools/list requests
func (s *MCPServer) handleListTools(req *Request) {
	s.mu.RLock()
	tools := make([]Tool, 0, len(s.tools))
	for _, tool := range s.tools {
		tools = append(tools, tool)
	}
	s.mu.RUnlock()

	s.sendResult(req.ID, ListToolsResult{Tools: tools})
}

// handleCallTool handles tools/call requests
func (s *MCPServer) handleCallTool(req *Request) {
	var params CallToolParams
	if err := json.Unmarshal(req.Params, &params); err != nil {
		s.sendError(req.ID, InvalidParams, "Invalid params")
		return
	}

	s.mu.RLock()
	handler, ok := s.toolHandlers[params.Name]
	s.mu.RUnlock()

	if !ok {
		s.sendError(req.ID, InvalidParams, fmt.Sprintf("Unknown tool: %s", params.Name))
		return
	}

	result, err := handler(s.ctx, params.Arguments)
	if err != nil {
		s.sendResult(req.ID, CallToolResult{
			Content: []Content{{Type: "text", Text: fmt.Sprintf("Error: %v", err)}},
			IsError: true,
		})
		return
	}

	s.sendResult(req.ID, result)
}

// handleListResources handles resources/list requests
func (s *MCPServer) handleListResources(req *Request) {
	s.mu.RLock()
	resources := s.resources
	s.mu.RUnlock()

	s.sendResult(req.ID, ListResourcesResult{Resources: resources})
}

// handleReadResource handles resources/read requests
func (s *MCPServer) handleReadResource(req *Request) {
	var params ReadResourceParams
	if err := json.Unmarshal(req.Params, &params); err != nil {
		s.sendError(req.ID, InvalidParams, "Invalid params")
		return
	}

	if s.resourceHandler == nil {
		s.sendError(req.ID, InternalError, "Resource handler not configured")
		return
	}

	result, err := s.resourceHandler(s.ctx, params.URI)
	if err != nil {
		s.sendError(req.ID, InternalError, err.Error())
		return
	}

	s.sendResult(req.ID, result)
}

// sendResult sends a successful response
func (s *MCPServer) sendResult(id interface{}, result interface{}) {
	resultJSON, _ := json.Marshal(result)
	resp := Response{
		JSONRPC: JSONRPCVersion,
		ID:      id,
		Result:  resultJSON,
	}
	s.send(resp)
}

// sendError sends an error response
func (s *MCPServer) sendError(id interface{}, code int, message string) {
	resp := Response{
		JSONRPC: JSONRPCVersion,
		ID:      id,
		Error: &RPCError{
			Code:    code,
			Message: message,
		},
	}
	s.send(resp)
}

// send writes a message to stdout
func (s *MCPServer) send(msg interface{}) {
	data, _ := json.Marshal(msg)
	data = append(data, '\n')
	s.writer.Write(data)
}

// Helper functions for tool handlers

// TextResult creates a text result
func TextResult(text string) *CallToolResult {
	return &CallToolResult{
		Content: []Content{{Type: "text", Text: text}},
	}
}

// JSONResult creates a JSON result
func JSONResult(v interface{}) *CallToolResult {
	data, _ := json.MarshalIndent(v, "", "  ")
	return &CallToolResult{
		Content: []Content{{Type: "text", Text: string(data)}},
	}
}

// ErrorResult creates an error result
func ErrorResult(err error) *CallToolResult {
	return &CallToolResult{
		Content: []Content{{Type: "text", Text: err.Error()}},
		IsError: true,
	}
}

// GetString gets a string argument
func GetString(args map[string]interface{}, key string) string {
	if v, ok := args[key]; ok {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return ""
}

// GetInt gets an integer argument
func GetInt(args map[string]interface{}, key string) int {
	if v, ok := args[key]; ok {
		switch n := v.(type) {
		case float64:
			return int(n)
		case int:
			return n
		case int64:
			return int(n)
		}
	}
	return 0
}

// GetBool gets a boolean argument
func GetBool(args map[string]interface{}, key string) bool {
	if v, ok := args[key]; ok {
		if b, ok := v.(bool); ok {
			return b
		}
	}
	return false
}

// GetStringSlice gets a string slice argument
func GetStringSlice(args map[string]interface{}, key string) []string {
	if v, ok := args[key]; ok {
		if arr, ok := v.([]interface{}); ok {
			result := make([]string, 0, len(arr))
			for _, item := range arr {
				if s, ok := item.(string); ok {
					result = append(result, s)
				}
			}
			return result
		}
	}
	return nil
}
