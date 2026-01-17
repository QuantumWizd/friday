# Filesystem MCP Server

A secure Model Context Protocol (MCP) server that provides filesystem operations for AI agents with built-in security controls.

## Features

### Tools

| Tool | Description |
|------|-------------|
| `read_file` | Read file contents |
| `write_file` | Write content to a file |
| `list_directory` | List files in a directory |
| `get_file_info` | Get file/directory metadata |
| `create_directory` | Create directories |
| `delete_file` | Delete files or empty directories |
| `search_files` | Search for files by name pattern |
| `search_content` | Search for files containing text |
| `move_file` | Move or rename files |
| `copy_file` | Copy files |

### Security Features

- **Directory Restriction**: Operations restricted to allowed directories only
- **Blocked Files**: Sensitive files are automatically blocked:
  - `.env`, `.env.local`, `.env.production`
  - `credentials.json`, `secrets.json`
  - SSH keys (`id_rsa`, `id_ed25519`)
  - AWS credentials (`.aws/credentials`)
- **Blocked Patterns**: Pattern-based blocking for sensitive paths
- **File Size Limits**: Maximum file size enforcement

## Installation

```bash
cd mcp-servers/filesystem
go build -o filesystem-mcp-server .
```

## Usage

### Basic Usage

```bash
# Allow access to current directory only
./filesystem-mcp-server

# Allow access to specific directories
./filesystem-mcp-server --allowed-dirs "/home/user/projects,/tmp"

# Or as positional arguments
./filesystem-mcp-server /home/user/projects /tmp

# Set max file size (in MB)
./filesystem-mcp-server --max-file-size 20
```

### Environment Variables

| Variable | Description |
|----------|-------------|
| `ALLOWED_DIRS` | Comma-separated list of allowed directories |

### With the Friday Agent

```json
{
  "servers": {
    "filesystem": {
      "command": "./mcp-servers/filesystem/filesystem-mcp-server",
      "args": ["/path/to/project"],
      "env": {}
    }
  }
}
```

### With Claude Desktop

```json
{
  "mcpServers": {
    "filesystem": {
      "command": "/path/to/filesystem-mcp-server",
      "args": ["/path/to/allowed/dir"]
    }
  }
}
```

## Tool Examples

### Read a File

```json
{
  "name": "read_file",
  "arguments": {
    "path": "/home/user/project/src/main.go"
  }
}
```

### Write a File

```json
{
  "name": "write_file",
  "arguments": {
    "path": "/home/user/project/src/new_file.go",
    "content": "package main\n\nfunc main() {\n    // ...\n}"
  }
}
```

### Search for Files

```json
{
  "name": "search_files",
  "arguments": {
    "path": "/home/user/project",
    "pattern": "*.go"
  }
}
```

### Search Content

```json
{
  "name": "search_content",
  "arguments": {
    "path": "/home/user/project",
    "query": "func main",
    "max_results": 10
  }
}
```

## Security

### Blocked Files

The following file patterns are automatically blocked:

- `.env*` - Environment files
- `.ssh/*` - SSH keys
- `.aws/*` - AWS credentials
- `.gnupg/*` - GPG keys
- `*password*.json`, `*secret*.json`, etc.

### Path Restrictions

All operations are restricted to the allowed directories. Attempts to access files outside these directories will be rejected.

### File Size Limits

By default, files larger than 10MB cannot be read or written. This can be configured with the `--max-file-size` flag.

## Testing

```bash
go test -v ./...
```

## License

MIT
