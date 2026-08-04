package mcp

import (
	"encoding/json"
	"fmt"
	"sync/atomic"
)

// Protocol handles JSON-RPC message creation and parsing
type Protocol struct {
	requestID atomic.Int64
}

// NewProtocol creates a new Protocol instance
func NewProtocol() *Protocol {
	return &Protocol{}
}

// NextID returns the next request ID
func (p *Protocol) NextID() int64 {
	return p.requestID.Add(1)
}

// CreateRequest creates a JSON-RPC request
func (p *Protocol) CreateRequest(method string, params interface{}) (*Request, error) {
	var paramsJSON json.RawMessage
	if params != nil {
		data, err := json.Marshal(params)
		if err != nil {
			return nil, fmt.Errorf("failed to marshal params: %w", err)
		}
		paramsJSON = data
	}

	return &Request{
		JSONRPC: JSONRPCVersion,
		ID:      p.NextID(),
		Method:  method,
		Params:  paramsJSON,
	}, nil
}

// CreateNotification creates a JSON-RPC notification (no ID)
func (p *Protocol) CreateNotification(method string, params interface{}) (*Notification, error) {
	var paramsJSON json.RawMessage
	if params != nil {
		data, err := json.Marshal(params)
		if err != nil {
			return nil, fmt.Errorf("failed to marshal params: %w", err)
		}
		paramsJSON = data
	}

	return &Notification{
		JSONRPC: JSONRPCVersion,
		Method:  method,
		Params:  paramsJSON,
	}, nil
}

// CreateResponse creates a JSON-RPC response
func (p *Protocol) CreateResponse(id interface{}, result interface{}) (*Response, error) {
	var resultJSON json.RawMessage
	if result != nil {
		data, err := json.Marshal(result)
		if err != nil {
			return nil, fmt.Errorf("failed to marshal result: %w", err)
		}
		resultJSON = data
	}

	return &Response{
		JSONRPC: JSONRPCVersion,
		ID:      id,
		Result:  resultJSON,
	}, nil
}

// CreateErrorResponse creates a JSON-RPC error response
func (p *Protocol) CreateErrorResponse(id interface{}, code int, message string, data interface{}) (*Response, error) {
	rpcErr := &RPCError{
		Code:    code,
		Message: message,
	}

	if data != nil {
		dataJSON, err := json.Marshal(data)
		if err != nil {
			return nil, fmt.Errorf("failed to marshal error data: %w", err)
		}
		rpcErr.Data = dataJSON
	}

	return &Response{
		JSONRPC: JSONRPCVersion,
		ID:      id,
		Error:   rpcErr,
	}, nil
}

// ParseMessage parses a JSON-RPC message and returns the appropriate type
func (p *Protocol) ParseMessage(data []byte) (interface{}, error) {
	// Try to parse as a generic map first to determine message type
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("failed to parse JSON-RPC message: %w", err)
	}

	// Check if it's a response (has result or error)
	if _, hasResult := raw["result"]; hasResult {
		var resp Response
		if err := json.Unmarshal(data, &resp); err != nil {
			return nil, fmt.Errorf("failed to parse response: %w", err)
		}
		return &resp, nil
	}

	if _, hasError := raw["error"]; hasError {
		var resp Response
		if err := json.Unmarshal(data, &resp); err != nil {
			return nil, fmt.Errorf("failed to parse error response: %w", err)
		}
		return &resp, nil
	}

	// Check if it has an ID (request vs notification)
	if _, hasID := raw["id"]; hasID {
		var req Request
		if err := json.Unmarshal(data, &req); err != nil {
			return nil, fmt.Errorf("failed to parse request: %w", err)
		}
		return &req, nil
	}

	// Must be a notification
	var notif Notification
	if err := json.Unmarshal(data, &notif); err != nil {
		return nil, fmt.Errorf("failed to parse notification: %w", err)
	}
	return &notif, nil
}

// ParseResult parses the result field of a response into the given type
func ParseResult[T any](resp *Response) (*T, error) {
	if resp.Error != nil {
		return nil, fmt.Errorf("RPC error %d: %s", resp.Error.Code, resp.Error.Message)
	}

	var result T
	if err := json.Unmarshal(resp.Result, &result); err != nil {
		return nil, fmt.Errorf("failed to parse result: %w", err)
	}
	return &result, nil
}

// ParseParams parses the params field of a request into the given type
func ParseParams[T any](req *Request) (*T, error) {
	var params T
	if err := json.Unmarshal(req.Params, &params); err != nil {
		return nil, fmt.Errorf("failed to parse params: %w", err)
	}
	return &params, nil
}

// MCP method constants
const (
	// Lifecycle methods
	MethodInitialize  = "initialize"
	MethodInitialized = "notifications/initialized"
	MethodPing        = "ping"

	// Tool methods
	MethodListTools = "tools/list"
	MethodCallTool  = "tools/call"

	// Resource methods
	MethodListResources = "resources/list"
	MethodReadResource  = "resources/read"
	MethodSubscribe     = "resources/subscribe"
	MethodUnsubscribe   = "resources/unsubscribe"

	// Prompt methods
	MethodListPrompts = "prompts/list"
	MethodGetPrompt   = "prompts/get"

	// Logging methods
	MethodSetLogLevel     = "logging/setLevel"
	MethodLoggingMessage  = "notifications/message"

	// Progress and cancellation
	MethodProgress  = "notifications/progress"
	MethodCancelled = "notifications/cancelled"

	// Roots
	MethodListRoots     = "roots/list"
	MethodRootsChanged  = "notifications/roots/list_changed"

	// Resource notifications
	MethodResourceUpdated   = "notifications/resources/updated"
	MethodResourceListChanged = "notifications/resources/list_changed"

	// Tool notifications
	MethodToolListChanged = "notifications/tools/list_changed"

	// Prompt notifications
	MethodPromptListChanged = "notifications/prompts/list_changed"
)

// Error creates an RPCError
func Error(code int, message string) *RPCError {
	return &RPCError{
		Code:    code,
		Message: message,
	}
}

// Common errors
var (
	ErrParseError     = Error(ParseError, "Parse error")
	ErrInvalidRequest = Error(InvalidRequest, "Invalid request")
	ErrMethodNotFound = Error(MethodNotFound, "Method not found")
	ErrInvalidParams  = Error(InvalidParams, "Invalid params")
	ErrInternalError  = Error(InternalError, "Internal error")
)
