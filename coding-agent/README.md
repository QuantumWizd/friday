# Friday — Coding Agent

Autonomous coding agent that takes a GitHub issue, plans a fix using an LLM, writes the code through MCP servers, runs tests, and opens a PR. All activity is saved to PostgreSQL for future model training.

## What It Does

1. You give it a GitHub issue number or a task description
2. The planner reads the issue, the repo structure, and relevant files
3. The executor writes code changes through the filesystem MCP server
4. The shell MCP server runs tests and builds
5. The reviewer checks the result — if it passes, a PR is opened via the GitHub MCP server
6. Every LLM call, MCP tool call, and fix is saved to the database

## LLM Fallback Chain

Claude → OpenAI → Llama (local, via LM Studio / llama.cpp)

If Claude has no API credits it falls back to OpenAI. If OpenAI fails it falls back to the local Llama server. With no cloud keys configured, Llama is used directly.

## MCP Servers

Three servers run as local binaries:

| Server | Binary | What it does |
|--------|--------|--------------|
| GitHub | `mcp-servers/github/github-mcp-server` | Read issues, files, branches; open PRs |
| Filesystem | `mcp-servers/filesystem/filesystem-mcp-server` | Read and write local files |
| Shell | `mcp-servers/shell/shell-mcp-server` | Run tests, builds, git commands |

## How to Build and Run

### Prerequisites

- Go 1.22+
- LM Studio (or another llama.cpp-based server) running locally with a Llama-family instruct model loaded
- The three MCP server binaries already built in `../mcp-servers/`

### Step 1 — Start LM Studio

Load a model (a coding-focused instruct model like Qwen2.5-Coder or Llama-3.1-8B-Instruct works well) and start the local server on port 1234.

Verify it's running:
```bash
curl http://localhost:1234/v1/models
```

### Step 2 — Configure

Edit `config.json` with your keys:

```json
{
  "llm_provider": "llama",
  "claude_api_key": "sk-ant-...",
  "claude_model": "claude-sonnet-4-6",
  "openai_api_key": "sk-proj-...",
  "llama_base_url": "http://localhost:1234/v1",
  "llama_api_key": "lm-studio",
  "llama_model": "qwen2.5-coder-7b-instruct",
  "database_url": "postgres://...",
  "work_dir": "/Users/you/your-repo",
  "mcp_servers": {
    "github": {
      "command": "/path/to/friday/mcp-servers/github/github-mcp-server",
      "env": { "GITHUB_TOKEN": "ghp_..." }
    },
    "filesystem": {
      "command": "/path/to/friday/mcp-servers/filesystem/filesystem-mcp-server"
    },
    "shell": {
      "command": "/path/to/friday/mcp-servers/shell/shell-mcp-server"
    }
  }
}
```

The `llm_provider` field sets the primary LLM (`"claude"`, `"openai"`, or `"llama"`). Claude and OpenAI both fall back to the local Llama server automatically if the primary fails. `llama_model` must exactly match the model id LM Studio reports at `GET /v1/models`.

### Step 3 — Build the MCP Servers (first time only)

```bash
# From the repo root
go build -o mcp-servers/github/github-mcp-server ./mcp-servers/github
go build -o mcp-servers/filesystem/filesystem-mcp-server ./mcp-servers/filesystem
go build -o mcp-servers/shell/shell-mcp-server ./mcp-servers/shell
```

### Step 4 — Build the Agent

```bash
cd coding-agent
go build -o agent ./cmd/agent
```

### Step 5 — Run

```bash
# Give it a GitHub issue
./agent "fix issue #42 in owner/repo"

# Give it a plain task
./agent "add input validation to the login form in internal/api/handlers.go"

# Quick test (runs 2 simple prompts)
./test_agent.sh
```

The agent prints its plan, each MCP tool call, and the final result. If it opens a PR you'll see the URL at the end.

## Database Tables

All data is saved to Aiven PostgreSQL:

| Table | What's stored |
|-------|---------------|
| `agent_tasks` | Each run — issue, status, result |
| `agent_fixes` | Each file changed — diff, before/after |
| `agent_mcp_calls` | Every MCP tool call — input, output, duration |
| `agent_llm_interactions` | Every LLM prompt and response |

## Project Structure

```
coding-agent/
├── cmd/agent/              — CLI entry point
├── internal/
│   ├── agent/              — Orchestrator, planner, executor, reviewer, memory
│   ├── db/                 — PostgreSQL store for training data
│   └── llm/                — Claude, OpenAI, and local Llama (LM Studio) clients
└── pkg/
    └── mcp/                — MCP protocol client (types, transport, client)
```
