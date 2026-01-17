# GitHub MCP Server

A Model Context Protocol (MCP) server that provides full GitHub integration for AI agents.

## Features

### Issue Operations
- `get_issue` - Get details of a single issue
- `list_issues` - List issues with filters (state, labels)
- `create_issue` - Create new issues
- `update_issue` - Update existing issues
- `add_issue_comment` - Add comments to issues
- `list_issue_comments` - List comments on an issue
- `search_issues` - Search issues using GitHub search syntax

### Code Operations
- `get_file` - Get file contents from a repository
- `list_files` - List files in a directory
- `get_tree` - Get the complete file tree of a repository
- `search_code` - Search code across repositories

### Pull Request Operations
- `get_pull_request` - Get details of a pull request
- `list_pull_requests` - List pull requests with filters
- `create_pull_request` - Create new pull requests
- `get_pull_request_files` - Get files changed in a PR
- `get_pull_request_diff` - Get the unified diff
- `merge_pull_request` - Merge a pull request
- `list_pull_request_reviews` - List reviews on a PR

### Branch Operations
- `list_branches` - List branches in a repository
- `get_branch` - Get details of a specific branch
- `create_branch` - Create a new branch
- `delete_branch` - Delete a branch
- `get_commit` - Get details of a commit
- `compare_commits` - Compare two commits/branches
- `create_commit` - Create a commit with file changes

## Installation

### Prerequisites

- Go 1.22+
- GitHub Personal Access Token with `repo` scope

### Build

```bash
cd mcp-servers/github
go build -o github-mcp-server .
```

### Configuration

Set your GitHub token as an environment variable:

```bash
export GITHUB_TOKEN=ghp_your_token_here
```

## Usage

### As a Standalone Server

```bash
./github-mcp-server
```

The server communicates via stdin/stdout using JSON-RPC.

### With the Friday Agent

Add to your agent's MCP configuration:

```json
{
  "servers": {
    "github": {
      "command": "./mcp-servers/github/github-mcp-server",
      "env": {
        "GITHUB_TOKEN": "ghp_your_token_here"
      }
    }
  }
}
```

### With Claude Desktop

Add to your `claude_desktop_config.json`:

```json
{
  "mcpServers": {
    "github": {
      "command": "/path/to/github-mcp-server",
      "env": {
        "GITHUB_TOKEN": "ghp_your_token_here"
      }
    }
  }
}
```

## Tool Examples

### Get an Issue

```json
{
  "name": "get_issue",
  "arguments": {
    "repo": "owner/repo",
    "number": 42
  }
}
```

### Search Code

```json
{
  "name": "search_code",
  "arguments": {
    "query": "function handleLogin repo:owner/repo language:typescript",
    "limit": 10
  }
}
```

### Create a Pull Request

```json
{
  "name": "create_pull_request",
  "arguments": {
    "repo": "owner/repo",
    "title": "Fix #42: Login button not working",
    "body": "## Summary\nFixed the onClick handler reference\n\n## Test Plan\n- [x] Manual testing\n- [x] Unit tests pass",
    "head": "fix/issue-42",
    "base": "main"
  }
}
```

### Create a Commit

```json
{
  "name": "create_commit",
  "arguments": {
    "repo": "owner/repo",
    "branch": "fix/issue-42",
    "message": "fix: correct onClick handler reference",
    "files": {
      "src/components/Login.tsx": "// Updated file content here..."
    }
  }
}
```

## API Reference

### Repository Format

All tools use the `owner/repo` format for repository references:
- `octocat/hello-world`
- `my-org/my-project`

### Common Parameters

| Parameter | Type | Description |
|-----------|------|-------------|
| `repo` | string | Repository in `owner/repo` format |
| `number` | integer | Issue or PR number |
| `state` | string | Filter state: `open`, `closed`, `all` |
| `limit` | integer | Maximum results to return |

## Testing

Run the tests:

```bash
go test -v ./...
```

## Error Handling

The server returns errors in the standard MCP format:

```json
{
  "jsonrpc": "2.0",
  "id": 1,
  "error": {
    "code": -32602,
    "message": "repo is required"
  }
}
```

Tool execution errors are returned as results with `isError: true`:

```json
{
  "content": [{"type": "text", "text": "Error: not found"}],
  "isError": true
}
```

## Security

- The server requires a GitHub Personal Access Token
- Token should have minimal required scopes (`repo` for full access)
- Never commit tokens to version control
- Use environment variables for token management

## License

MIT
