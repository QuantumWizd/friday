package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"
)

// Client represents an MCP client that can connect to MCP servers
type Client struct {
	transport Transport
	protocol  *Protocol

	// Server info after initialization
	serverInfo   *Implementation
	capabilities *ServerCapabilities
	instructions string

	// Pending requests waiting for responses
	pending   map[interface{}]chan *Response
	pendingMu sync.RWMutex

	// Cached tools from the server
	tools   []Tool
	toolsMu sync.RWMutex

	// Cached resources from the server
	resources   []Resource
	resourcesMu sync.RWMutex

	// Cached prompts from the server
	prompts   []Prompt
	promptsMu sync.RWMutex

	// Notification handlers
	notificationHandlers map[string]NotificationHandler
	handlersMu           sync.RWMutex

	// Client info
	clientInfo Implementation

	initialized bool
	initMu      sync.RWMutex

	// Context for the client
	ctx    context.Context
	cancel context.CancelFunc
}

// NotificationHandler handles notifications from the server
type NotificationHandler func(method string, params json.RawMessage)

// ClientConfig contains configuration for the MCP client
type ClientConfig struct {
	// Transport to use for communication
	Transport Transport
	// ClientInfo describes this client
	ClientInfo Implementation
}

// NewClient creates a new MCP client
func NewClient(config ClientConfig) *Client {
	return &Client{
		transport:            config.Transport,
		protocol:             NewProtocol(),
		clientInfo:           config.ClientInfo,
		pending:              make(map[interface{}]chan *Response),
		notificationHandlers: make(map[string]NotificationHandler),
	}
}

// Connect starts the transport and initializes the connection
func (c *Client) Connect(ctx context.Context) error {
	c.initMu.Lock()
	if c.initialized {
		c.initMu.Unlock()
		return fmt.Errorf("client already initialized")
	}
	c.initMu.Unlock()

	// Create context for the client
	c.ctx, c.cancel = context.WithCancel(ctx)

	// Start the transport
	if err := c.transport.Start(c.ctx); err != nil {
		return fmt.Errorf("failed to start transport: %w", err)
	}

	// Start message handler
	go c.handleMessages()

	// Initialize the connection
	if err := c.initialize(); err != nil {
		c.Close()
		return fmt.Errorf("failed to initialize: %w", err)
	}

	c.initMu.Lock()
	c.initialized = true
	c.initMu.Unlock()

	return nil
}

// handleMessages processes incoming messages from the transport
func (c *Client) handleMessages() {
	msgChan, errChan := c.transport.Receive(c.ctx)

	for {
		select {
		case <-c.ctx.Done():
			return

		case err, ok := <-errChan:
			if !ok {
				return
			}
			fmt.Printf("[MCP Client] Transport error: %v\n", err)

		case data, ok := <-msgChan:
			if !ok {
				return
			}
			c.processMessage(data)
		}
	}
}

// processMessage handles a single incoming message
func (c *Client) processMessage(data []byte) {
	msg, err := c.protocol.ParseMessage(data)
	if err != nil {
		fmt.Printf("[MCP Client] Failed to parse message: %v\n", err)
		return
	}

	switch m := msg.(type) {
	case *Response:
		c.handleResponse(m)
	case *Request:
		c.handleRequest(m)
	case *Notification:
		c.handleNotification(m)
	}
}

// handleResponse handles response messages
func (c *Client) handleResponse(resp *Response) {
	// Normalize the ID to int64 for comparison
	// JSON unmarshals numbers as float64, but we store as int64
	normalizedID := normalizeID(resp.ID)

	c.pendingMu.RLock()
	ch, ok := c.pending[normalizedID]
	c.pendingMu.RUnlock()

	if ok {
		select {
		case ch <- resp:
		default:
		}
	}
}

// normalizeID converts JSON number IDs to int64 for consistent map key comparison
func normalizeID(id interface{}) interface{} {
	switch v := id.(type) {
	case float64:
		return int64(v)
	case int:
		return int64(v)
	case int64:
		return v
	default:
		return id
	}
}

// handleRequest handles incoming requests from server
func (c *Client) handleRequest(req *Request) {
	// Handle server-to-client requests
	switch req.Method {
	case MethodListRoots:
		// Return empty roots for now
		result := ListRootsResult{Roots: []Root{}}
		resp, _ := c.protocol.CreateResponse(req.ID, result)
		c.transport.Send(c.ctx, resp)

	default:
		// Unknown method
		resp, _ := c.protocol.CreateErrorResponse(req.ID, MethodNotFound, "Method not found", nil)
		c.transport.Send(c.ctx, resp)
	}
}

// handleNotification handles notification messages
func (c *Client) handleNotification(notif *Notification) {
	c.handlersMu.RLock()
	handler, ok := c.notificationHandlers[notif.Method]
	c.handlersMu.RUnlock()

	if ok {
		handler(notif.Method, notif.Params)
	}

	// Handle built-in notifications
	switch notif.Method {
	case MethodToolListChanged:
		// Refresh tools cache
		go c.refreshTools()
	case MethodResourceListChanged:
		// Refresh resources cache
		go c.refreshResources()
	case MethodPromptListChanged:
		// Refresh prompts cache
		go c.refreshPrompts()
	}
}

// sendRequest sends a request and waits for response
func (c *Client) sendRequest(ctx context.Context, method string, params interface{}) (*Response, error) {
	req, err := c.protocol.CreateRequest(method, params)
	if err != nil {
		return nil, err
	}

	// Create response channel
	respChan := make(chan *Response, 1)
	c.pendingMu.Lock()
	c.pending[req.ID] = respChan
	c.pendingMu.Unlock()

	defer func() {
		c.pendingMu.Lock()
		delete(c.pending, req.ID)
		c.pendingMu.Unlock()
	}()

	// Send the request
	if err := c.transport.Send(ctx, req); err != nil {
		return nil, err
	}

	// Wait for response (increased timeout to 30 seconds for MCP servers to initialize)
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case resp := <-respChan:
		return resp, nil
	case <-time.After(30 * time.Second):
		return nil, fmt.Errorf("request timeout after 30 seconds waiting for %s", method)
	}
}

// sendNotification sends a notification (no response expected)
func (c *Client) sendNotification(ctx context.Context, method string, params interface{}) error {
	notif, err := c.protocol.CreateNotification(method, params)
	if err != nil {
		return err
	}
	return c.transport.Send(ctx, notif)
}

// initialize performs the MCP initialization handshake
func (c *Client) initialize() error {
	params := InitializeParams{
		ProtocolVersion: ProtocolVersion,
		Capabilities: ClientCapabilities{
			Roots: &RootsCapability{
				ListChanged: true,
			},
		},
		ClientInfo: c.clientInfo,
	}

	resp, err := c.sendRequest(c.ctx, MethodInitialize, params)
	if err != nil {
		return fmt.Errorf("initialize request failed: %w", err)
	}

	result, err := ParseResult[InitializeResult](resp)
	if err != nil {
		return fmt.Errorf("failed to parse initialize result: %w", err)
	}

	c.serverInfo = &result.ServerInfo
	c.capabilities = &result.Capabilities
	c.instructions = result.Instructions

	// Send initialized notification
	if err := c.sendNotification(c.ctx, MethodInitialized, nil); err != nil {
		return fmt.Errorf("failed to send initialized notification: %w", err)
	}

	return nil
}

// Close closes the client connection
func (c *Client) Close() error {
	if c.cancel != nil {
		c.cancel()
	}
	return c.transport.Close()
}

// ServerInfo returns the server implementation info
func (c *Client) ServerInfo() *Implementation {
	return c.serverInfo
}

// Capabilities returns the server capabilities
func (c *Client) Capabilities() *ServerCapabilities {
	return c.capabilities
}

// Instructions returns any instructions from the server
func (c *Client) Instructions() string {
	return c.instructions
}

// OnNotification registers a handler for notifications
func (c *Client) OnNotification(method string, handler NotificationHandler) {
	c.handlersMu.Lock()
	c.notificationHandlers[method] = handler
	c.handlersMu.Unlock()
}

// Tools

// ListTools returns all available tools from the server
func (c *Client) ListTools(ctx context.Context) ([]Tool, error) {
	// Check if tools capability is available
	if c.capabilities != nil && c.capabilities.Tools == nil {
		return nil, fmt.Errorf("server does not support tools")
	}

	resp, err := c.sendRequest(ctx, MethodListTools, nil)
	if err != nil {
		return nil, err
	}

	result, err := ParseResult[ListToolsResult](resp)
	if err != nil {
		return nil, err
	}

	// Cache the tools
	c.toolsMu.Lock()
	c.tools = result.Tools
	c.toolsMu.Unlock()

	return result.Tools, nil
}

// CallTool calls a tool on the server
func (c *Client) CallTool(ctx context.Context, name string, arguments map[string]interface{}) (*CallToolResult, error) {
	params := CallToolParams{
		Name:      name,
		Arguments: arguments,
	}

	resp, err := c.sendRequest(ctx, MethodCallTool, params)
	if err != nil {
		return nil, err
	}

	return ParseResult[CallToolResult](resp)
}

// refreshTools refreshes the tools cache
func (c *Client) refreshTools() {
	ctx, cancel := context.WithTimeout(c.ctx, 30*time.Second)
	defer cancel()
	c.ListTools(ctx)
}

// GetTool returns a cached tool by name
func (c *Client) GetTool(name string) *Tool {
	c.toolsMu.RLock()
	defer c.toolsMu.RUnlock()

	for _, t := range c.tools {
		if t.Name == name {
			return &t
		}
	}
	return nil
}

// Resources

// ListResources returns all available resources from the server
func (c *Client) ListResources(ctx context.Context) ([]Resource, error) {
	if c.capabilities != nil && c.capabilities.Resources == nil {
		return nil, fmt.Errorf("server does not support resources")
	}

	resp, err := c.sendRequest(ctx, MethodListResources, nil)
	if err != nil {
		return nil, err
	}

	result, err := ParseResult[ListResourcesResult](resp)
	if err != nil {
		return nil, err
	}

	c.resourcesMu.Lock()
	c.resources = result.Resources
	c.resourcesMu.Unlock()

	return result.Resources, nil
}

// ReadResource reads a resource from the server
func (c *Client) ReadResource(ctx context.Context, uri string) (*ReadResourceResult, error) {
	params := ReadResourceParams{URI: uri}

	resp, err := c.sendRequest(ctx, MethodReadResource, params)
	if err != nil {
		return nil, err
	}

	return ParseResult[ReadResourceResult](resp)
}

// refreshResources refreshes the resources cache
func (c *Client) refreshResources() {
	ctx, cancel := context.WithTimeout(c.ctx, 30*time.Second)
	defer cancel()
	c.ListResources(ctx)
}

// Prompts

// ListPrompts returns all available prompts from the server
func (c *Client) ListPrompts(ctx context.Context) ([]Prompt, error) {
	if c.capabilities != nil && c.capabilities.Prompts == nil {
		return nil, fmt.Errorf("server does not support prompts")
	}

	resp, err := c.sendRequest(ctx, MethodListPrompts, nil)
	if err != nil {
		return nil, err
	}

	result, err := ParseResult[ListPromptsResult](resp)
	if err != nil {
		return nil, err
	}

	c.promptsMu.Lock()
	c.prompts = result.Prompts
	c.promptsMu.Unlock()

	return result.Prompts, nil
}

// GetPrompt gets a prompt with arguments
func (c *Client) GetPrompt(ctx context.Context, name string, arguments map[string]string) (*GetPromptResult, error) {
	params := GetPromptParams{
		Name:      name,
		Arguments: arguments,
	}

	resp, err := c.sendRequest(ctx, MethodGetPrompt, params)
	if err != nil {
		return nil, err
	}

	return ParseResult[GetPromptResult](resp)
}

// refreshPrompts refreshes the prompts cache
func (c *Client) refreshPrompts() {
	ctx, cancel := context.WithTimeout(c.ctx, 30*time.Second)
	defer cancel()
	c.ListPrompts(ctx)
}

// Utility methods

// Ping sends a ping request to the server
func (c *Client) Ping(ctx context.Context) error {
	_, err := c.sendRequest(ctx, MethodPing, nil)
	return err
}

// SetLogLevel sets the logging level on the server
func (c *Client) SetLogLevel(ctx context.Context, level LogLevel) error {
	if c.capabilities != nil && c.capabilities.Logging == nil {
		return fmt.Errorf("server does not support logging")
	}

	params := map[string]interface{}{"level": level}
	_, err := c.sendRequest(ctx, MethodSetLogLevel, params)
	return err
}

// MultiClient manages multiple MCP server connections
type MultiClient struct {
	clients map[string]*Client
	mu      sync.RWMutex
}

// NewMultiClient creates a new multi-client
func NewMultiClient() *MultiClient {
	return &MultiClient{
		clients: make(map[string]*Client),
	}
}

// AddServer adds and connects to an MCP server
func (m *MultiClient) AddServer(ctx context.Context, name string, config ServerConfig) error {
	transport := config.ToTransport()

	client := NewClient(ClientConfig{
		Transport: transport,
		ClientInfo: Implementation{
			Name:    "friday-coding-agent",
			Version: "0.1.0",
		},
	})

	if err := client.Connect(ctx); err != nil {
		return fmt.Errorf("failed to connect to %s: %w", name, err)
	}

	m.mu.Lock()
	m.clients[name] = client
	m.mu.Unlock()

	return nil
}

// GetClient returns a client by name
func (m *MultiClient) GetClient(name string) *Client {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.clients[name]
}

// ListServers returns all connected server names
func (m *MultiClient) ListServers() []string {
	m.mu.RLock()
	defer m.mu.RUnlock()

	names := make([]string, 0, len(m.clients))
	for name := range m.clients {
		names = append(names, name)
	}
	return names
}

// AllTools returns tools from all connected servers
func (m *MultiClient) AllTools(ctx context.Context) (map[string][]Tool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	result := make(map[string][]Tool)
	for name, client := range m.clients {
		tools, err := client.ListTools(ctx)
		if err != nil {
			return nil, fmt.Errorf("failed to list tools from %s: %w", name, err)
		}
		result[name] = tools
	}
	return result, nil
}

// CallToolOnServer calls a tool on a specific server
func (m *MultiClient) CallToolOnServer(ctx context.Context, serverName, toolName string, args map[string]interface{}) (*CallToolResult, error) {
	m.mu.RLock()
	client, ok := m.clients[serverName]
	m.mu.RUnlock()

	if !ok {
		return nil, fmt.Errorf("server not found: %s", serverName)
	}

	return client.CallTool(ctx, toolName, args)
}

// Close closes all client connections
func (m *MultiClient) Close() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	for _, client := range m.clients {
		client.Close()
	}
	m.clients = make(map[string]*Client)
	return nil
}
