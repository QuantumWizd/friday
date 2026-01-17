# Shell MCP Server

A secure Model Context Protocol (MCP) server that provides shell command execution for AI agents with comprehensive security controls.

## Features

### Tools

| Tool | Description |
|------|-------------|
| `run_command` | Execute a shell command (restricted to allowlist) |
| `run_tests` | Run project tests (auto-detects test framework) |
| `run_build` | Build the project (auto-detects build system) |
| `run_lint` | Run linter (auto-detects linting tool) |
| `git` | Run git commands (safe operations only) |
| `list_allowed_commands` | Show all allowed commands |
| `validate_command` | Check if a command is allowed |

### Security Features

- **Command Allowlist**: Only approved commands can run
- **Dangerous Pattern Blocking**: Prevents destructive operations
- **Timeout Enforcement**: All commands have configurable timeouts
- **Output Size Limits**: Prevents memory exhaustion
- **No Shell Injection**: Commands validated before execution

## Installation

```bash
cd mcp-servers/shell
go build -o shell-mcp-server .
```

## Usage

### Basic Usage

```bash
# Run with default settings (current directory)
./shell-mcp-server

# Specify working directory
./shell-mcp-server --work-dir /path/to/project

# Set default timeout
./shell-mcp-server --timeout 600
```

### Environment Variables

| Variable | Description |
|----------|-------------|
| `WORK_DIR` | Working directory for commands |

### With the Friday Agent

```json
{
  "servers": {
    "shell": {
      "command": "./mcp-servers/shell/shell-mcp-server",
      "args": ["--work-dir", "/path/to/project"],
      "env": {}
    }
  }
}
```

### With Claude Desktop

```json
{
  "mcpServers": {
    "shell": {
      "command": "/path/to/shell-mcp-server",
      "args": ["--work-dir", "/path/to/project"]
    }
  }
}
```

## Tool Examples

### Run Tests

```json
{
  "name": "run_tests",
  "arguments": {
    "timeout": 300
  }
}
```

Auto-detects test command based on project type:
- `go.mod` → `go test ./...`
- `package.json` → `npm test`
- `Cargo.toml` → `cargo test`
- `requirements.txt` → `python -m pytest`

### Run Build

```json
{
  "name": "run_build",
  "arguments": {}
}
```

### Run Custom Command

```json
{
  "name": "run_command",
  "arguments": {
    "command": "go fmt ./...",
    "timeout": 60
  }
}
```

### Git Operations

```json
{
  "name": "git",
  "arguments": {
    "operation": "status"
  }
}
```

```json
{
  "name": "git",
  "arguments": {
    "operation": "diff HEAD~1"
  }
}
```

```json
{
  "name": "git",
  "arguments": {
    "operation": "log --oneline -10"
  }
}
```

### Validate a Command

```json
{
  "name": "validate_command",
  "arguments": {
    "command": "npm run build"
  }
}
```

Response:
```json
{
  "command": "npm run build",
  "allowed": true
}
```

## Security

### Allowed Commands

Commands are allowed based on prefix matching:

**Build Tools:**
- `go build`, `go test`, `go fmt`, `go vet`, `go mod`
- `npm test`, `npm run`, `npm install`
- `yarn test`, `yarn build`, `yarn install`
- `cargo build`, `cargo test`, `cargo fmt`
- `make`
- `python -m pytest`, `pytest`
- `mvn`, `gradle`

**Linters:**
- `eslint`, `prettier`, `tsc`
- `golangci-lint`, `staticcheck`
- `ruff`, `black`, `flake8`, `mypy`

**Git (read operations):**
- `git status`, `git diff`, `git log`, `git show`
- `git branch`, `git remote`, `git fetch`

**File Operations:**
- `ls`, `cat`, `head`, `tail`, `wc`, `find`, `grep`
- `pwd`, `which`, `env`

### Blocked Patterns

The following patterns are blocked for security:

- **Destructive**: `rm -rf /`, `rm -rf *`, `rm -rf ~`
- **Privilege Escalation**: `sudo`, `su`, `chmod 777`
- **Network Injection**: `curl | sh`, `wget | sh`
- **Shell Execution**: `eval`, `exec`, `` ` ``, `$()`
- **Sensitive Files**: `/etc/passwd`, `/etc/shadow`, `.ssh/`, `.env`
- **System Modification**: `systemctl`, `kill -9`, `killall`
- **Dangerous Git**: `git push --force`, `git reset --hard`

### Timeouts

All commands have enforced timeouts (default: 5 minutes). Commands that exceed their timeout are terminated.

### Output Limits

Command output is limited to 1MB. Larger outputs are truncated with a warning.

## Command Result

All commands return a structured result:

```json
{
  "command": "go test ./...",
  "exit_code": 0,
  "stdout": "ok  \tgithub.com/example/pkg\t0.123s\n",
  "stderr": "",
  "duration": "1.234567s",
  "timed_out": false,
  "truncated": false
}
```

## Testing

```bash
go test -v ./...
```

## License

MIT
