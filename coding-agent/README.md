# Friday - AI Coding Agent

An autonomous AI coding agent that uses MCP (Model Context Protocol) to interact with GitHub, filesystem, and shell to fix issues, write code, and create PRs.

## Overview

```
"Fix issue #42"
      ↓
┌─────────────────────────────────────────────────────────┐
│              FRIDAY AI CODING AGENT                      │
│            (Your Fine-tuned Local LLM)                   │
└─────────────────────────────────────────────────────────┘
      ↓
┌─────────────────────────────────────────────────────────┐
│                    MCP LAYER                             │
│  ┌─────────┬─────────┬─────────┬─────────┐             │
│  │ GitHub  │Filesystem│ Shell  │ Memory  │             │
│  │ Server  │ Server   │ Server │ Server  │             │
│  └─────────┴─────────┴─────────┴─────────┘             │
└─────────────────────────────────────────────────────────┘
      ↓
Code Changes → Tests Pass → PR Created
```

## Current Status

**Phase 1: MCP Foundation** ✅ Complete

- [x] MCP protocol types (`pkg/mcp/types.go`)
- [x] JSON-RPC message handling (`pkg/mcp/protocol.go`)
- [x] Transport layer for stdio (`pkg/mcp/transport.go`)
- [x] MCP client with tool discovery and execution (`pkg/mcp/client.go`)
- [x] Multi-client for managing multiple MCP servers

**Phase 2: GitHub MCP Server** ✅ Complete

- [x] GitHub API client wrapper (`mcp-servers/github/github.go`)
- [x] 7 issue tools: get, list, create, update, comment, list comments, search
- [x] 4 code tools: get file, list files, get tree, search
- [x] 7 PR tools: get, list, create, get files, diff, merge, list reviews
- [x] 7 branch tools: list, get, create, delete, get commit, compare, create commit

**Phase 3: Filesystem + Shell Servers** ✅ Complete

- [x] Filesystem MCP server with 10 secure tools
- [x] Shell executor with allowlist/blocklist security
- [x] 7 shell tools: run command, tests, build, lint, git, list, validate

**Phase 4: Agent Core** ✅ Complete

- [x] Ollama LLM integration (`internal/llm/ollama.go`)
- [x] Task planner with LLM-based analysis (`internal/agent/planner.go`)
- [x] Action executor with MCP integration (`internal/agent/executor.go`)
- [x] Result reviewer with validation (`internal/agent/reviewer.go`)
- [x] Memory manager for context tracking (`internal/agent/memory.go`)
- [x] Agent orchestrator for 3-phase cycle (`internal/agent/orchestrator.go`)
- [x] Full CLI with event handling (`cmd/agent/main.go`)

**Next Phases:**

- Phase 5: Training Data Collection
- Phase 6: Fine-Tuning

## Quick Start

### Prerequisites

- Go 1.22+
- Ollama with mistral:7b or codellama:7b
- Docker (for shell sandbox)
- PostgreSQL 15+ with pgvector

### Installation

```bash
# Clone the repo
git clone https://github.com/raghulr/friday
cd friday/coding-agent

# Copy environment config
cp .env.example .env
# Edit .env with your GitHub token and settings

# Build
go build -o bin/friday ./cmd/agent

# Run
./bin/friday "Fix issue #42 in my-repo"
```

## Project Structure

```
coding-agent/
├── cmd/
│   └── agent/           # Main CLI entry point
│
├── internal/
│   ├── agent/           # Agent core (TODO)
│   │   ├── orchestrator.go
│   │   ├── planner.go
│   │   ├── executor.go
│   │   └── reviewer.go
│   │
│   ├── llm/             # LLM client (TODO)
│   │   └── ollama.go
│   │
│   └── collector/       # Training data (TODO)
│       └── github.go
│
├── pkg/
│   └── mcp/             # MCP client library ✅
│       ├── types.go     # Protocol types
│       ├── protocol.go  # JSON-RPC handling
│       ├── transport.go # Transport layer
│       └── client.go    # Client implementation
│
└── finetuning/
    └── coding/          # Coding model training (TODO)
```

## MCP Client Usage

```go
package main

import (
    "context"
    "fmt"
    "github.com/raghulr/friday/coding-agent/pkg/mcp"
)

func main() {
    // Create transport for an MCP server
    transport := mcp.NewStdioTransport(mcp.StdioTransportConfig{
        Command: "npx",
        Args:    []string{"-y", "@modelcontextprotocol/server-github"},
        Env:     []string{"GITHUB_TOKEN=ghp_xxx"},
    })

    // Create client
    client := mcp.NewClient(mcp.ClientConfig{
        Transport: transport,
        ClientInfo: mcp.Implementation{
            Name:    "my-app",
            Version: "1.0.0",
        },
    })

    // Connect
    ctx := context.Background()
    if err := client.Connect(ctx); err != nil {
        panic(err)
    }
    defer client.Close()

    // List available tools
    tools, _ := client.ListTools(ctx)
    for _, tool := range tools {
        fmt.Printf("Tool: %s - %s\n", tool.Name, tool.Description)
    }

    // Call a tool
    result, _ := client.CallTool(ctx, "get_issue", map[string]interface{}{
        "repo":   "owner/repo",
        "number": 42,
    })

    fmt.Println(result.Content[0].Text)
}
```

## Multi-Client for Multiple Servers

```go
// Create multi-client
mc := mcp.NewMultiClient()

// Add servers
mc.AddServer(ctx, "github", mcp.ServerConfig{
    Command: "npx",
    Args:    []string{"-y", "@modelcontextprotocol/server-github"},
    Env:     map[string]string{"GITHUB_TOKEN": os.Getenv("GITHUB_TOKEN")},
})

mc.AddServer(ctx, "filesystem", mcp.ServerConfig{
    Command: "npx",
    Args:    []string{"-y", "@modelcontextprotocol/server-filesystem", "./"},
})

// Get all tools from all servers
allTools, _ := mc.AllTools(ctx)

// Call tool on specific server
result, _ := mc.CallToolOnServer(ctx, "github", "get_issue", args)
```

## Configuration

See [.env.example](.env.example) for all configuration options.

Key settings:

| Variable          | Description                             |
| ----------------- | --------------------------------------- |
| `GITHUB_TOKEN`    | GitHub Personal Access Token            |
| `OLLAMA_BASE_URL` | Ollama server URL                       |
| `LLM_MODEL`       | Model to use (mistral:7b, codellama:7b) |
| `MCP_*_ENABLED`   | Enable/disable MCP servers              |

## Related

- [Voice Research Assistant](../voice-research-assistant/) - Research assistant for training data collection
- [CODING_AGENT_ROADMAP.md](../voice-research-assistant/CODING_AGENT_ROADMAP.md) - Full implementation roadmap
- [MCP Documentation](https://modelcontextprotocol.io/) - Official MCP docs
