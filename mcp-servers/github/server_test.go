package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"testing"
)

func TestMCPServerInitialize(t *testing.T) {
	server := NewMCPServer("test-server", "1.0.0")
	server.SetInstructions("Test instructions")

	// Create request
	initReq := Request{
		JSONRPC: "2.0",
		ID:      1,
		Method:  "initialize",
		Params:  json.RawMessage(`{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"test","version":"1.0.0"}}`),
	}

	// Capture output
	var output bytes.Buffer
	server.writer = &output

	server.handleRequest(&initReq)

	// Parse response
	var resp Response
	if err := json.Unmarshal(output.Bytes(), &resp); err != nil {
		t.Fatalf("Failed to parse response: %v", err)
	}

	if resp.Error != nil {
		t.Fatalf("Got error: %v", resp.Error)
	}

	var result InitializeResult
	if err := json.Unmarshal(resp.Result, &result); err != nil {
		t.Fatalf("Failed to parse result: %v", err)
	}

	if result.ServerInfo.Name != "test-server" {
		t.Errorf("Expected server name 'test-server', got '%s'", result.ServerInfo.Name)
	}

	if result.ServerInfo.Version != "1.0.0" {
		t.Errorf("Expected version '1.0.0', got '%s'", result.ServerInfo.Version)
	}

	if result.Instructions != "Test instructions" {
		t.Errorf("Expected instructions 'Test instructions', got '%s'", result.Instructions)
	}
}

func TestMCPServerListTools(t *testing.T) {
	server := NewMCPServer("test-server", "1.0.0")

	// Register a test tool
	server.RegisterTool(
		Tool{
			Name:        "test_tool",
			Description: "A test tool",
			InputSchema: JSONSchema{
				Type: "object",
				Properties: map[string]Property{
					"arg1": {Type: "string", Description: "First argument"},
				},
				Required: []string{"arg1"},
			},
		},
		func(ctx context.Context, args map[string]interface{}) (*CallToolResult, error) {
			return TextResult("test result"), nil
		},
	)

	// Create request
	listReq := Request{
		JSONRPC: "2.0",
		ID:      1,
		Method:  "tools/list",
	}

	var output bytes.Buffer
	server.writer = &output

	server.handleRequest(&listReq)

	var resp Response
	if err := json.Unmarshal(output.Bytes(), &resp); err != nil {
		t.Fatalf("Failed to parse response: %v", err)
	}

	if resp.Error != nil {
		t.Fatalf("Got error: %v", resp.Error)
	}

	var result ListToolsResult
	if err := json.Unmarshal(resp.Result, &result); err != nil {
		t.Fatalf("Failed to parse result: %v", err)
	}

	if len(result.Tools) != 1 {
		t.Fatalf("Expected 1 tool, got %d", len(result.Tools))
	}

	if result.Tools[0].Name != "test_tool" {
		t.Errorf("Expected tool name 'test_tool', got '%s'", result.Tools[0].Name)
	}
}

func TestMCPServerCallTool(t *testing.T) {
	server := NewMCPServer("test-server", "1.0.0")
	server.ctx = context.Background()

	// Register a test tool
	server.RegisterTool(
		Tool{
			Name:        "greet",
			Description: "Greets a person",
			InputSchema: JSONSchema{
				Type: "object",
				Properties: map[string]Property{
					"name": {Type: "string", Description: "Name to greet"},
				},
				Required: []string{"name"},
			},
		},
		func(ctx context.Context, args map[string]interface{}) (*CallToolResult, error) {
			name := GetString(args, "name")
			return TextResult("Hello, " + name + "!"), nil
		},
	)

	// Create request
	callReq := Request{
		JSONRPC: "2.0",
		ID:      1,
		Method:  "tools/call",
		Params:  json.RawMessage(`{"name":"greet","arguments":{"name":"World"}}`),
	}

	var output bytes.Buffer
	server.writer = &output

	server.handleRequest(&callReq)

	var resp Response
	if err := json.Unmarshal(output.Bytes(), &resp); err != nil {
		t.Fatalf("Failed to parse response: %v", err)
	}

	if resp.Error != nil {
		t.Fatalf("Got error: %v", resp.Error)
	}

	var result CallToolResult
	if err := json.Unmarshal(resp.Result, &result); err != nil {
		t.Fatalf("Failed to parse result: %v", err)
	}

	if len(result.Content) != 1 {
		t.Fatalf("Expected 1 content, got %d", len(result.Content))
	}

	if result.Content[0].Text != "Hello, World!" {
		t.Errorf("Expected 'Hello, World!', got '%s'", result.Content[0].Text)
	}
}

func TestMCPServerUnknownTool(t *testing.T) {
	server := NewMCPServer("test-server", "1.0.0")
	server.ctx = context.Background()

	callReq := Request{
		JSONRPC: "2.0",
		ID:      1,
		Method:  "tools/call",
		Params:  json.RawMessage(`{"name":"unknown_tool","arguments":{}}`),
	}

	var output bytes.Buffer
	server.writer = &output

	server.handleRequest(&callReq)

	var resp Response
	if err := json.Unmarshal(output.Bytes(), &resp); err != nil {
		t.Fatalf("Failed to parse response: %v", err)
	}

	if resp.Error == nil {
		t.Fatal("Expected error for unknown tool")
	}

	if resp.Error.Code != InvalidParams {
		t.Errorf("Expected error code %d, got %d", InvalidParams, resp.Error.Code)
	}
}

func TestMCPServerMethodNotFound(t *testing.T) {
	server := NewMCPServer("test-server", "1.0.0")

	req := Request{
		JSONRPC: "2.0",
		ID:      1,
		Method:  "unknown/method",
	}

	var output bytes.Buffer
	server.writer = &output

	server.handleRequest(&req)

	var resp Response
	if err := json.Unmarshal(output.Bytes(), &resp); err != nil {
		t.Fatalf("Failed to parse response: %v", err)
	}

	if resp.Error == nil {
		t.Fatal("Expected error for unknown method")
	}

	if resp.Error.Code != MethodNotFound {
		t.Errorf("Expected error code %d, got %d", MethodNotFound, resp.Error.Code)
	}
}

func TestHelperFunctions(t *testing.T) {
	args := map[string]interface{}{
		"string_arg":  "hello",
		"int_arg":     float64(42), // JSON numbers are float64
		"bool_arg":    true,
		"array_arg":   []interface{}{"a", "b", "c"},
	}

	// Test GetString
	if v := GetString(args, "string_arg"); v != "hello" {
		t.Errorf("GetString: expected 'hello', got '%s'", v)
	}
	if v := GetString(args, "missing"); v != "" {
		t.Errorf("GetString missing: expected '', got '%s'", v)
	}

	// Test GetInt
	if v := GetInt(args, "int_arg"); v != 42 {
		t.Errorf("GetInt: expected 42, got %d", v)
	}
	if v := GetInt(args, "missing"); v != 0 {
		t.Errorf("GetInt missing: expected 0, got %d", v)
	}

	// Test GetBool
	if v := GetBool(args, "bool_arg"); v != true {
		t.Errorf("GetBool: expected true, got %v", v)
	}
	if v := GetBool(args, "missing"); v != false {
		t.Errorf("GetBool missing: expected false, got %v", v)
	}

	// Test GetStringSlice
	if v := GetStringSlice(args, "array_arg"); len(v) != 3 || v[0] != "a" {
		t.Errorf("GetStringSlice: unexpected result %v", v)
	}
	if v := GetStringSlice(args, "missing"); v != nil {
		t.Errorf("GetStringSlice missing: expected nil, got %v", v)
	}
}

func TestTextResult(t *testing.T) {
	result := TextResult("Hello, World!")

	if len(result.Content) != 1 {
		t.Fatalf("Expected 1 content, got %d", len(result.Content))
	}

	if result.Content[0].Type != "text" {
		t.Errorf("Expected type 'text', got '%s'", result.Content[0].Type)
	}

	if result.Content[0].Text != "Hello, World!" {
		t.Errorf("Expected 'Hello, World!', got '%s'", result.Content[0].Text)
	}
}

func TestJSONResult(t *testing.T) {
	data := map[string]string{"key": "value"}
	result := JSONResult(data)

	if len(result.Content) != 1 {
		t.Fatalf("Expected 1 content, got %d", len(result.Content))
	}

	if result.Content[0].Type != "text" {
		t.Errorf("Expected type 'text', got '%s'", result.Content[0].Type)
	}

	// Check it's valid JSON
	var parsed map[string]string
	if err := json.Unmarshal([]byte(result.Content[0].Text), &parsed); err != nil {
		t.Fatalf("Result is not valid JSON: %v", err)
	}

	if parsed["key"] != "value" {
		t.Errorf("Expected key='value', got '%s'", parsed["key"])
	}
}

func TestErrorResult(t *testing.T) {
	result := ErrorResult(fmt.Errorf("something went wrong"))

	if !result.IsError {
		t.Error("Expected IsError to be true")
	}

	if len(result.Content) != 1 {
		t.Fatalf("Expected 1 content, got %d", len(result.Content))
	}

	if result.Content[0].Text != "something went wrong" {
		t.Errorf("Expected error message, got '%s'", result.Content[0].Text)
	}
}

func TestParseRepo(t *testing.T) {
	tests := []struct {
		input       string
		wantOwner   string
		wantRepo    string
		wantErr     bool
	}{
		{"owner/repo", "owner", "repo", false},
		{"org/my-repo", "org", "my-repo", false},
		{"invalid", "", "", true},
		{"too/many/slashes", "too", "many/slashes", false},
	}

	for _, tt := range tests {
		owner, repo, err := parseRepo(tt.input)
		if (err != nil) != tt.wantErr {
			t.Errorf("parseRepo(%q): error = %v, wantErr = %v", tt.input, err, tt.wantErr)
			continue
		}
		if owner != tt.wantOwner {
			t.Errorf("parseRepo(%q): owner = %q, want %q", tt.input, owner, tt.wantOwner)
		}
		if repo != tt.wantRepo {
			t.Errorf("parseRepo(%q): repo = %q, want %q", tt.input, repo, tt.wantRepo)
		}
	}
}
