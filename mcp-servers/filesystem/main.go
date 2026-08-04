package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
)

const (
	serverName    = "filesystem-mcp-server"
	serverVersion = "0.1.0"
)

func main() {
	// Parse command line flags
	var (
		allowedDirsStr string
		maxFileSizeMB  int
	)

	flag.StringVar(&allowedDirsStr, "allowed-dirs", "", "Comma-separated list of allowed directories (empty = current directory)")
	flag.IntVar(&maxFileSizeMB, "max-file-size", 10, "Maximum file size in MB")
	flag.Parse()

	// Also accept allowed dirs as positional arguments
	if allowedDirsStr == "" && len(flag.Args()) > 0 {
		allowedDirsStr = strings.Join(flag.Args(), ",")
	}

	// Parse allowed directories
	var allowedDirs []string
	if allowedDirsStr != "" {
		for _, dir := range strings.Split(allowedDirsStr, ",") {
			dir = strings.TrimSpace(dir)
			if dir != "" {
				allowedDirs = append(allowedDirs, dir)
			}
		}
	}

	// Also check environment variable
	if len(allowedDirs) == 0 {
		if envDirs := os.Getenv("ALLOWED_DIRS"); envDirs != "" {
			for _, dir := range strings.Split(envDirs, ",") {
				dir = strings.TrimSpace(dir)
				if dir != "" {
					allowedDirs = append(allowedDirs, dir)
				}
			}
		}
	}

	// Default to current directory if nothing specified
	if len(allowedDirs) == 0 {
		cwd, err := os.Getwd()
		if err != nil {
			fmt.Fprintf(os.Stderr, "Failed to get current directory: %v\n", err)
			os.Exit(1)
		}
		allowedDirs = []string{cwd}
	}

	// Create context with signal handling
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigChan
		cancel()
	}()

	// Create filesystem with security settings
	fs := NewFileSystem(allowedDirs, maxFileSizeMB)

	// Create MCP server
	server := NewMCPServer(serverName, serverVersion)

	// Set instructions
	server.SetInstructions(fmt.Sprintf(`Filesystem MCP Server - Secure file operations for AI agents.

Allowed directories: %v
Max file size: %d MB

Available tools:
- read_file: Read file contents
- write_file: Write content to a file
- list_directory: List files in a directory
- get_file_info: Get file/directory information
- create_directory: Create a directory
- delete_file: Delete a file or empty directory
- search_files: Search for files by name pattern
- search_content: Search for files containing text
- move_file: Move or rename a file
- copy_file: Copy a file

Security:
- Operations restricted to allowed directories
- Sensitive files (.env, credentials, SSH keys) are blocked
- Maximum file size limit enforced`, allowedDirs, maxFileSizeMB))

	// Register tools
	RegisterFilesystemTools(server, fs)

	// Run the server
	if err := server.Run(ctx); err != nil && ctx.Err() == nil {
		fmt.Fprintf(os.Stderr, "Server error: %v\n", err)
		os.Exit(1)
	}
}
