package main

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

// ShellExecutor provides secure command execution
type ShellExecutor struct {
	allowedCommands  []string
	blockedPatterns  []*regexp.Regexp
	workDir          string
	defaultTimeout   time.Duration
	maxOutputSize    int
}

// CommandResult represents the result of a command execution
type CommandResult struct {
	Command    string `json:"command"`
	ExitCode   int    `json:"exit_code"`
	Stdout     string `json:"stdout"`
	Stderr     string `json:"stderr"`
	Duration   string `json:"duration"`
	TimedOut   bool   `json:"timed_out,omitempty"`
	Truncated  bool   `json:"truncated,omitempty"`
}

// NewShellExecutor creates a new ShellExecutor with security settings
func NewShellExecutor(workDir string, timeoutSeconds int) *ShellExecutor {
	// Default allowed command prefixes
	allowedCommands := []string{
		// Build tools
		"go build", "go test", "go fmt", "go vet", "go mod", "go run",
		"npm test", "npm run", "npm install", "npm ci",
		"yarn test", "yarn build", "yarn install",
		"pnpm test", "pnpm build", "pnpm install",
		"cargo build", "cargo test", "cargo fmt", "cargo clippy",
		"make",
		"python -m pytest", "pytest", "python -m unittest",
		"pip install",
		"bundle install", "bundle exec", "rake",
		"mvn", "gradle",

		// Linters
		"eslint", "prettier", "tsc",
		"golangci-lint", "staticcheck",
		"ruff", "black", "flake8", "mypy",
		"rubocop",

		// Git operations (full workflow support)
		"git status", "git diff", "git log", "git show", "git branch",
		"git remote", "git fetch", "git ls-files", "git rev-parse",
		"git clone", "git init", "git add", "git commit", "git checkout",
		"git switch", "git merge", "git pull", "git push", "git stash", "git tag",

		// File operations (safe)
		"ls", "cat", "head", "tail", "wc", "find", "grep",
		"pwd", "echo", "which", "env",
	}

	// Blocked patterns for security
	blockedPatterns := []*regexp.Regexp{
		// Destructive commands
		regexp.MustCompile(`rm\s+-rf\s+/`),
		regexp.MustCompile(`rm\s+-rf\s+\*`),
		regexp.MustCompile(`rm\s+-rf\s+~`),
		regexp.MustCompile(`>\s*/dev/`),
		regexp.MustCompile(`dd\s+if=`),
		regexp.MustCompile(`mkfs`),
		regexp.MustCompile(`fdisk`),

		// Privilege escalation
		regexp.MustCompile(`\bsudo\b`),
		regexp.MustCompile(`\bsu\b`),
		regexp.MustCompile(`chmod\s+[0-7]*777`),
		regexp.MustCompile(`chown\s+root`),

		// Network operations (dangerous)
		regexp.MustCompile(`curl.*\|\s*(ba)?sh`),
		regexp.MustCompile(`wget.*\|\s*(ba)?sh`),
		regexp.MustCompile(`nc\s+-`),
		regexp.MustCompile(`ncat`),
		regexp.MustCompile(`netcat`),

		// Shell execution
		regexp.MustCompile(`\beval\b`),
		regexp.MustCompile(`\bexec\b`),
		regexp.MustCompile(`\$\(`),
		regexp.MustCompile("`"),

		// Sensitive file access
		regexp.MustCompile(`/etc/passwd`),
		regexp.MustCompile(`/etc/shadow`),
		regexp.MustCompile(`\.ssh/`),
		regexp.MustCompile(`\.env`),
		regexp.MustCompile(`\.aws/`),

		// System modification
		regexp.MustCompile(`systemctl`),
		regexp.MustCompile(`service\s+\w+\s+(start|stop|restart)`),
		regexp.MustCompile(`kill\s+-9`),
		regexp.MustCompile(`killall`),
		regexp.MustCompile(`pkill`),

		// Git destructive operations
		regexp.MustCompile(`git\s+push\s+.*--force`),
		regexp.MustCompile(`git\s+push\s+-f`),
		regexp.MustCompile(`git\s+reset\s+--hard`),
		regexp.MustCompile(`git\s+clean\s+-fd`),
	}

	timeout := time.Duration(timeoutSeconds) * time.Second
	if timeout == 0 {
		timeout = 5 * time.Minute
	}

	return &ShellExecutor{
		allowedCommands:  allowedCommands,
		blockedPatterns:  blockedPatterns,
		workDir:          workDir,
		defaultTimeout:   timeout,
		maxOutputSize:    1024 * 1024, // 1MB max output
	}
}

// AddAllowedCommand adds a command to the allowlist
func (e *ShellExecutor) AddAllowedCommand(cmd string) {
	e.allowedCommands = append(e.allowedCommands, cmd)
}

// isCommandAllowed checks if a command is in the allowlist
func (e *ShellExecutor) isCommandAllowed(command string) bool {
	cmdLower := strings.ToLower(strings.TrimSpace(command))

	for _, allowed := range e.allowedCommands {
		if strings.HasPrefix(cmdLower, strings.ToLower(allowed)) {
			return true
		}
	}

	return false
}

// isCommandBlocked checks if a command matches any blocked patterns
func (e *ShellExecutor) isCommandBlocked(command string) (bool, string) {
	for _, pattern := range e.blockedPatterns {
		if pattern.MatchString(command) {
			return true, pattern.String()
		}
	}
	return false, ""
}

// ValidateCommand checks if a command is allowed to run
func (e *ShellExecutor) ValidateCommand(command string) error {
	// Check if blocked
	if blocked, pattern := e.isCommandBlocked(command); blocked {
		return fmt.Errorf("command blocked for security: matches pattern %s", pattern)
	}

	// Check if allowed
	if !e.isCommandAllowed(command) {
		return fmt.Errorf("command not in allowlist: %s", strings.Split(command, " ")[0])
	}

	return nil
}

// Execute runs a command with security checks and timeout
func (e *ShellExecutor) Execute(ctx context.Context, command string, timeoutSeconds int) (*CommandResult, error) {
	// Validate command
	if err := e.ValidateCommand(command); err != nil {
		return nil, err
	}

	// Set timeout
	timeout := e.defaultTimeout
	if timeoutSeconds > 0 {
		timeout = time.Duration(timeoutSeconds) * time.Second
	}

	// Create context with timeout
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// Create command
	cmd := exec.CommandContext(ctx, "sh", "-c", command)

	if e.workDir != "" {
		cmd.Dir = e.workDir
	}

	// Capture output
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	// Execute
	startTime := time.Now()
	err := cmd.Run()
	duration := time.Since(startTime)

	// Build result
	result := &CommandResult{
		Command:  command,
		Duration: duration.String(),
	}

	// Get output (truncate if too large)
	result.Stdout = e.truncateOutput(stdout.String())
	result.Stderr = e.truncateOutput(stderr.String())

	if len(stdout.String()) > e.maxOutputSize || len(stderr.String()) > e.maxOutputSize {
		result.Truncated = true
	}

	// Handle exit code and timeout
	if ctx.Err() == context.DeadlineExceeded {
		result.TimedOut = true
		result.ExitCode = -1
	} else if err != nil {
		if exitError, ok := err.(*exec.ExitError); ok {
			result.ExitCode = exitError.ExitCode()
		} else {
			result.ExitCode = -1
		}
	} else {
		result.ExitCode = 0
	}

	return result, nil
}

// truncateOutput truncates output if it exceeds max size
func (e *ShellExecutor) truncateOutput(output string) string {
	if len(output) > e.maxOutputSize {
		return output[:e.maxOutputSize] + "\n... (output truncated)"
	}
	return output
}

// RunTest runs a test command
func (e *ShellExecutor) RunTest(ctx context.Context, testCommand string, timeoutSeconds int) (*CommandResult, error) {
	if testCommand == "" {
		// Try to auto-detect test command
		testCommand = e.detectTestCommand()
	}

	if testCommand == "" {
		return nil, fmt.Errorf("no test command specified and could not auto-detect")
	}

	return e.Execute(ctx, testCommand, timeoutSeconds)
}

// RunBuild runs a build command
func (e *ShellExecutor) RunBuild(ctx context.Context, buildCommand string, timeoutSeconds int) (*CommandResult, error) {
	if buildCommand == "" {
		// Try to auto-detect build command
		buildCommand = e.detectBuildCommand()
	}

	if buildCommand == "" {
		return nil, fmt.Errorf("no build command specified and could not auto-detect")
	}

	return e.Execute(ctx, buildCommand, timeoutSeconds)
}

// RunLint runs a lint command
func (e *ShellExecutor) RunLint(ctx context.Context, lintCommand string, timeoutSeconds int) (*CommandResult, error) {
	if lintCommand == "" {
		// Try to auto-detect lint command
		lintCommand = e.detectLintCommand()
	}

	if lintCommand == "" {
		return nil, fmt.Errorf("no lint command specified and could not auto-detect")
	}

	return e.Execute(ctx, lintCommand, timeoutSeconds)
}

// detectTestCommand tries to detect the appropriate test command
func (e *ShellExecutor) detectTestCommand() string {
	// Check for common project files
	if e.fileExists("go.mod") {
		return "go test ./..."
	}
	if e.fileExists("package.json") {
		return "npm test"
	}
	if e.fileExists("Cargo.toml") {
		return "cargo test"
	}
	if e.fileExists("requirements.txt") || e.fileExists("setup.py") || e.fileExists("pyproject.toml") {
		return "python -m pytest"
	}
	if e.fileExists("Gemfile") {
		return "bundle exec rake test"
	}
	if e.fileExists("pom.xml") {
		return "mvn test"
	}
	if e.fileExists("build.gradle") {
		return "gradle test"
	}
	return ""
}

// detectBuildCommand tries to detect the appropriate build command
func (e *ShellExecutor) detectBuildCommand() string {
	if e.fileExists("go.mod") {
		return "go build ./..."
	}
	if e.fileExists("package.json") {
		return "npm run build"
	}
	if e.fileExists("Cargo.toml") {
		return "cargo build"
	}
	if e.fileExists("Makefile") {
		return "make"
	}
	if e.fileExists("pom.xml") {
		return "mvn compile"
	}
	if e.fileExists("build.gradle") {
		return "gradle build"
	}
	return ""
}

// detectLintCommand tries to detect the appropriate lint command
func (e *ShellExecutor) detectLintCommand() string {
	if e.fileExists("go.mod") {
		return "go vet ./..."
	}
	if e.fileExists("package.json") {
		// Check for eslint in package.json
		return "npm run lint"
	}
	if e.fileExists("Cargo.toml") {
		return "cargo clippy"
	}
	if e.fileExists("requirements.txt") || e.fileExists("pyproject.toml") {
		return "ruff check ."
	}
	return ""
}

// fileExists checks if a file exists in the work directory
func (e *ShellExecutor) fileExists(filename string) bool {
	path := filename
	if e.workDir != "" {
		path = e.workDir + "/" + filename
	}
	_, err := exec.Command("test", "-f", path).Output()
	return err == nil
}

// GitOperation runs a git operation (with restrictions)
func (e *ShellExecutor) GitOperation(ctx context.Context, operation string) (*CommandResult, error) {
	// Allow specific git operations (expanded for full workflow support)
	allowedGitOps := map[string]bool{
		// Read operations
		"status":    true,
		"diff":      true,
		"log":       true,
		"show":      true,
		"branch":    true,
		"remote":    true,
		"fetch":     true,
		"ls-files":  true,
		"rev-parse": true,
		// Write operations (for coding agent workflow)
		"clone":     true,
		"init":      true,
		"add":       true,
		"commit":    true,
		"checkout":  true,
		"switch":    true,
		"merge":     true,
		"pull":      true,
		"push":      true,
		"stash":     true,
		"tag":       true,
	}

	// Parse the operation
	parts := strings.Fields(operation)
	if len(parts) == 0 {
		return nil, fmt.Errorf("empty git operation")
	}

	gitCmd := parts[0]
	if !allowedGitOps[gitCmd] {
		return nil, fmt.Errorf("git operation not allowed: %s", gitCmd)
	}

	// Block dangerous git operations
	fullCommand := "git " + operation
	if blocked, _ := e.isCommandBlocked(fullCommand); blocked {
		return nil, fmt.Errorf("git operation blocked for security")
	}

	return e.Execute(ctx, fullCommand, 60)
}
