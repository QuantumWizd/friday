package main

import (
	"context"
	"fmt"
)

// RegisterFilesystemTools registers all filesystem tools
func RegisterFilesystemTools(server *MCPServer, fs *FileSystem) {
	// read_file - Read a file's contents
	server.RegisterTool(
		Tool{
			Name:        "read_file",
			Description: "Read the contents of a file",
			InputSchema: JSONSchema{
				Type: "object",
				Properties: map[string]Property{
					"path": {
						Type:        "string",
						Description: "Path to the file to read",
					},
				},
				Required: []string{"path"},
			},
		},
		func(ctx context.Context, args map[string]interface{}) (*CallToolResult, error) {
			path := GetString(args, "path")
			if path == "" {
				return nil, fmt.Errorf("path is required")
			}

			content, err := fs.ReadFile(ctx, path)
			if err != nil {
				return ErrorResult(err), nil
			}

			return TextResult(content), nil
		},
	)

	// write_file - Write content to a file
	server.RegisterTool(
		Tool{
			Name:        "write_file",
			Description: "Write content to a file (creates parent directories if needed)",
			InputSchema: JSONSchema{
				Type: "object",
				Properties: map[string]Property{
					"path": {
						Type:        "string",
						Description: "Path to the file to write",
					},
					"content": {
						Type:        "string",
						Description: "Content to write to the file",
					},
				},
				Required: []string{"path", "content"},
			},
		},
		func(ctx context.Context, args map[string]interface{}) (*CallToolResult, error) {
			path := GetString(args, "path")
			content := GetString(args, "content")

			if path == "" {
				return nil, fmt.Errorf("path is required")
			}

			err := fs.WriteFile(ctx, path, content)
			if err != nil {
				return ErrorResult(err), nil
			}

			return TextResult(fmt.Sprintf("Successfully wrote %d bytes to %s", len(content), path)), nil
		},
	)

	// list_directory - List files in a directory
	server.RegisterTool(
		Tool{
			Name:        "list_directory",
			Description: "List files and directories in a path",
			InputSchema: JSONSchema{
				Type: "object",
				Properties: map[string]Property{
					"path": {
						Type:        "string",
						Description: "Path to the directory to list",
					},
				},
				Required: []string{"path"},
			},
		},
		func(ctx context.Context, args map[string]interface{}) (*CallToolResult, error) {
			path := GetString(args, "path")
			if path == "" {
				return nil, fmt.Errorf("path is required")
			}

			files, err := fs.ListDirectory(ctx, path)
			if err != nil {
				return ErrorResult(err), nil
			}

			return JSONResult(files), nil
		},
	)

	// get_file_info - Get information about a file
	server.RegisterTool(
		Tool{
			Name:        "get_file_info",
			Description: "Get information about a file or directory (size, permissions, modification time)",
			InputSchema: JSONSchema{
				Type: "object",
				Properties: map[string]Property{
					"path": {
						Type:        "string",
						Description: "Path to the file or directory",
					},
				},
				Required: []string{"path"},
			},
		},
		func(ctx context.Context, args map[string]interface{}) (*CallToolResult, error) {
			path := GetString(args, "path")
			if path == "" {
				return nil, fmt.Errorf("path is required")
			}

			info, err := fs.GetFileInfo(ctx, path)
			if err != nil {
				return ErrorResult(err), nil
			}

			return JSONResult(info), nil
		},
	)

	// create_directory - Create a directory
	server.RegisterTool(
		Tool{
			Name:        "create_directory",
			Description: "Create a directory (and parent directories if needed)",
			InputSchema: JSONSchema{
				Type: "object",
				Properties: map[string]Property{
					"path": {
						Type:        "string",
						Description: "Path of the directory to create",
					},
				},
				Required: []string{"path"},
			},
		},
		func(ctx context.Context, args map[string]interface{}) (*CallToolResult, error) {
			path := GetString(args, "path")
			if path == "" {
				return nil, fmt.Errorf("path is required")
			}

			err := fs.CreateDirectory(ctx, path)
			if err != nil {
				return ErrorResult(err), nil
			}

			return TextResult(fmt.Sprintf("Created directory: %s", path)), nil
		},
	)

	// delete_file - Delete a file or empty directory
	server.RegisterTool(
		Tool{
			Name:        "delete_file",
			Description: "Delete a file or empty directory",
			InputSchema: JSONSchema{
				Type: "object",
				Properties: map[string]Property{
					"path": {
						Type:        "string",
						Description: "Path to delete",
					},
				},
				Required: []string{"path"},
			},
		},
		func(ctx context.Context, args map[string]interface{}) (*CallToolResult, error) {
			path := GetString(args, "path")
			if path == "" {
				return nil, fmt.Errorf("path is required")
			}

			err := fs.DeleteFile(ctx, path)
			if err != nil {
				return ErrorResult(err), nil
			}

			return TextResult(fmt.Sprintf("Deleted: %s", path)), nil
		},
	)

	// search_files - Search for files by name pattern
	server.RegisterTool(
		Tool{
			Name:        "search_files",
			Description: "Search for files matching a glob pattern (e.g., '*.go', 'test_*.py')",
			InputSchema: JSONSchema{
				Type: "object",
				Properties: map[string]Property{
					"path": {
						Type:        "string",
						Description: "Base directory to search in",
					},
					"pattern": {
						Type:        "string",
						Description: "Glob pattern to match file names (e.g., '*.go', 'test_*')",
					},
				},
				Required: []string{"path", "pattern"},
			},
		},
		func(ctx context.Context, args map[string]interface{}) (*CallToolResult, error) {
			path := GetString(args, "path")
			pattern := GetString(args, "pattern")

			if path == "" {
				return nil, fmt.Errorf("path is required")
			}
			if pattern == "" {
				return nil, fmt.Errorf("pattern is required")
			}

			files, err := fs.SearchFiles(ctx, path, pattern)
			if err != nil {
				return ErrorResult(err), nil
			}

			return JSONResult(files), nil
		},
	)

	// search_content - Search for files containing text
	server.RegisterTool(
		Tool{
			Name:        "search_content",
			Description: "Search for files containing specific text",
			InputSchema: JSONSchema{
				Type: "object",
				Properties: map[string]Property{
					"path": {
						Type:        "string",
						Description: "Base directory to search in",
					},
					"query": {
						Type:        "string",
						Description: "Text to search for (case-insensitive)",
					},
					"max_results": {
						Type:        "integer",
						Description: "Maximum number of files to return",
						Default:     20,
					},
				},
				Required: []string{"path", "query"},
			},
		},
		func(ctx context.Context, args map[string]interface{}) (*CallToolResult, error) {
			path := GetString(args, "path")
			query := GetString(args, "query")
			maxResults := GetInt(args, "max_results")

			if path == "" {
				return nil, fmt.Errorf("path is required")
			}
			if query == "" {
				return nil, fmt.Errorf("query is required")
			}
			if maxResults == 0 {
				maxResults = 20
			}

			results, err := fs.SearchContent(ctx, path, query, maxResults)
			if err != nil {
				return ErrorResult(err), nil
			}

			return JSONResult(results), nil
		},
	)

	// move_file - Move or rename a file
	server.RegisterTool(
		Tool{
			Name:        "move_file",
			Description: "Move or rename a file or directory",
			InputSchema: JSONSchema{
				Type: "object",
				Properties: map[string]Property{
					"source": {
						Type:        "string",
						Description: "Source path",
					},
					"destination": {
						Type:        "string",
						Description: "Destination path",
					},
				},
				Required: []string{"source", "destination"},
			},
		},
		func(ctx context.Context, args map[string]interface{}) (*CallToolResult, error) {
			source := GetString(args, "source")
			destination := GetString(args, "destination")

			if source == "" {
				return nil, fmt.Errorf("source is required")
			}
			if destination == "" {
				return nil, fmt.Errorf("destination is required")
			}

			err := fs.MoveFile(ctx, source, destination)
			if err != nil {
				return ErrorResult(err), nil
			}

			return TextResult(fmt.Sprintf("Moved %s to %s", source, destination)), nil
		},
	)

	// copy_file - Copy a file
	server.RegisterTool(
		Tool{
			Name:        "copy_file",
			Description: "Copy a file to a new location",
			InputSchema: JSONSchema{
				Type: "object",
				Properties: map[string]Property{
					"source": {
						Type:        "string",
						Description: "Source file path",
					},
					"destination": {
						Type:        "string",
						Description: "Destination file path",
					},
				},
				Required: []string{"source", "destination"},
			},
		},
		func(ctx context.Context, args map[string]interface{}) (*CallToolResult, error) {
			source := GetString(args, "source")
			destination := GetString(args, "destination")

			if source == "" {
				return nil, fmt.Errorf("source is required")
			}
			if destination == "" {
				return nil, fmt.Errorf("destination is required")
			}

			err := fs.CopyFile(ctx, source, destination)
			if err != nil {
				return ErrorResult(err), nil
			}

			return TextResult(fmt.Sprintf("Copied %s to %s", source, destination)), nil
		},
	)
}
