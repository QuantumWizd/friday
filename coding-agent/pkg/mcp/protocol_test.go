package mcp

import (
	"encoding/json"
	"testing"
)

func TestProtocolCreateRequest(t *testing.T) {
	p := NewProtocol()

	params := map[string]string{"key": "value"}
	req, err := p.CreateRequest("test/method", params)
	if err != nil {
		t.Fatalf("CreateRequest failed: %v", err)
	}

	if req.JSONRPC != JSONRPCVersion {
		t.Errorf("Expected JSONRPC %s, got %s", JSONRPCVersion, req.JSONRPC)
	}

	if req.Method != "test/method" {
		t.Errorf("Expected method test/method, got %s", req.Method)
	}

	if req.ID == nil {
		t.Error("Expected ID to be set")
	}

	var parsedParams map[string]string
	if err := json.Unmarshal(req.Params, &parsedParams); err != nil {
		t.Fatalf("Failed to unmarshal params: %v", err)
	}

	if parsedParams["key"] != "value" {
		t.Errorf("Expected params key=value, got %v", parsedParams)
	}
}

func TestProtocolCreateNotification(t *testing.T) {
	p := NewProtocol()

	notif, err := p.CreateNotification("test/notify", nil)
	if err != nil {
		t.Fatalf("CreateNotification failed: %v", err)
	}

	if notif.JSONRPC != JSONRPCVersion {
		t.Errorf("Expected JSONRPC %s, got %s", JSONRPCVersion, notif.JSONRPC)
	}

	if notif.Method != "test/notify" {
		t.Errorf("Expected method test/notify, got %s", notif.Method)
	}
}

func TestProtocolCreateResponse(t *testing.T) {
	p := NewProtocol()

	result := map[string]int{"count": 42}
	resp, err := p.CreateResponse(1, result)
	if err != nil {
		t.Fatalf("CreateResponse failed: %v", err)
	}

	if resp.ID != 1 {
		t.Errorf("Expected ID 1, got %v", resp.ID)
	}

	if resp.Error != nil {
		t.Error("Expected no error")
	}

	var parsedResult map[string]int
	if err := json.Unmarshal(resp.Result, &parsedResult); err != nil {
		t.Fatalf("Failed to unmarshal result: %v", err)
	}

	if parsedResult["count"] != 42 {
		t.Errorf("Expected result count=42, got %v", parsedResult)
	}
}

func TestProtocolCreateErrorResponse(t *testing.T) {
	p := NewProtocol()

	resp, err := p.CreateErrorResponse(1, MethodNotFound, "Method not found", nil)
	if err != nil {
		t.Fatalf("CreateErrorResponse failed: %v", err)
	}

	if resp.Error == nil {
		t.Fatal("Expected error to be set")
	}

	if resp.Error.Code != MethodNotFound {
		t.Errorf("Expected code %d, got %d", MethodNotFound, resp.Error.Code)
	}

	if resp.Error.Message != "Method not found" {
		t.Errorf("Expected message 'Method not found', got '%s'", resp.Error.Message)
	}
}

func TestProtocolParseMessage(t *testing.T) {
	p := NewProtocol()

	tests := []struct {
		name     string
		data     string
		expected string
	}{
		{
			name:     "request",
			data:     `{"jsonrpc":"2.0","id":1,"method":"test","params":{}}`,
			expected: "*mcp.Request",
		},
		{
			name:     "response with result",
			data:     `{"jsonrpc":"2.0","id":1,"result":{"key":"value"}}`,
			expected: "*mcp.Response",
		},
		{
			name:     "response with error",
			data:     `{"jsonrpc":"2.0","id":1,"error":{"code":-32600,"message":"Invalid Request"}}`,
			expected: "*mcp.Response",
		},
		{
			name:     "notification",
			data:     `{"jsonrpc":"2.0","method":"notify","params":{}}`,
			expected: "*mcp.Notification",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			msg, err := p.ParseMessage([]byte(tt.data))
			if err != nil {
				t.Fatalf("ParseMessage failed: %v", err)
			}

			typeName := ""
			switch msg.(type) {
			case *Request:
				typeName = "*mcp.Request"
			case *Response:
				typeName = "*mcp.Response"
			case *Notification:
				typeName = "*mcp.Notification"
			}

			if typeName != tt.expected {
				t.Errorf("Expected type %s, got %s", tt.expected, typeName)
			}
		})
	}
}

func TestParseResult(t *testing.T) {
	resp := &Response{
		JSONRPC: JSONRPCVersion,
		ID:      1,
		Result:  json.RawMessage(`{"name":"test-server","version":"1.0.0"}`),
	}

	result, err := ParseResult[Implementation](resp)
	if err != nil {
		t.Fatalf("ParseResult failed: %v", err)
	}

	if result.Name != "test-server" {
		t.Errorf("Expected name 'test-server', got '%s'", result.Name)
	}

	if result.Version != "1.0.0" {
		t.Errorf("Expected version '1.0.0', got '%s'", result.Version)
	}
}

func TestParseResultWithError(t *testing.T) {
	resp := &Response{
		JSONRPC: JSONRPCVersion,
		ID:      1,
		Error: &RPCError{
			Code:    MethodNotFound,
			Message: "Method not found",
		},
	}

	_, err := ParseResult[Implementation](resp)
	if err == nil {
		t.Fatal("Expected error but got nil")
	}
}

func TestIncrementalRequestID(t *testing.T) {
	p := NewProtocol()

	req1, _ := p.CreateRequest("method1", nil)
	req2, _ := p.CreateRequest("method2", nil)
	req3, _ := p.CreateRequest("method3", nil)

	id1 := req1.ID.(int64)
	id2 := req2.ID.(int64)
	id3 := req3.ID.(int64)

	if id2 != id1+1 {
		t.Errorf("Expected ID %d, got %d", id1+1, id2)
	}

	if id3 != id2+1 {
		t.Errorf("Expected ID %d, got %d", id2+1, id3)
	}
}
