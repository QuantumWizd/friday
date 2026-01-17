# Friday - AI Coding Agent with MCP

A comprehensive plan to build an autonomous AI coding agent using **MCP (Model Context Protocol)** with GitHub integration for issues, code, and PRs.

## Vision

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
│  ┌─────────────────────────────────────────────────┐    │
│  │              MCP SERVERS                         │    │
│  ├──────────┬──────────┬──────────┬───────────────┤    │
│  │  GitHub  │Filesystem│ Terminal │   Memory      │    │
│  │  Server  │  Server  │  Server  │   Server      │    │
│  ├──────────┴──────────┴──────────┴───────────────┤    │
│  │  • Issues        • Read      • Run tests       │    │
│  │  • PRs           • Write     • Build           │    │
│  │  • Code          • Search    • Lint            │    │
│  │  • Branches      • Watch     • Git commands    │    │
│  └─────────────────────────────────────────────────┘    │
└─────────────────────────────────────────────────────────┘
      ↓
Code Changes → Tests Pass → PR Created
```

---

## Table of Contents

1. [Why MCP?](#1-why-mcp)
2. [System Architecture](#2-system-architecture)
3. [MCP Servers to Build](#3-mcp-servers-to-build)
4. [Training Data Strategy](#4-training-data-strategy)
5. [Implementation Phases](#5-implementation-phases)
6. [Technology Stack](#6-technology-stack)
7. [Project Structure](#7-project-structure)

---

## 1. Why MCP?

### What is MCP?

**Model Context Protocol (MCP)** is Anthropic's open standard for connecting LLMs to external tools and data sources. It provides:

- **Standardized tool interface** - Tools expose capabilities in a consistent way
- **Context management** - Efficient handling of large contexts
- **Security model** - Controlled access to resources
- **Composability** - Mix and match MCP servers

### Benefits for Your Coding Agent

| Benefit               | Description                                   |
| --------------------- | --------------------------------------------- |
| **Modular**           | Each tool is a separate MCP server            |
| **Reusable**          | Use existing MCP servers (GitHub, filesystem) |
| **Language agnostic** | Servers can be in any language                |
| **Standardized**      | Same protocol for all tools                   |
| **Extensible**        | Add new servers without changing core agent   |

### MCP Architecture

```
┌─────────────────────────────────────────────────────────┐
│                    YOUR AGENT                            │
│                                                          │
│  ┌──────────────────────────────────────────────────┐   │
│  │                 MCP CLIENT                        │   │
│  │  • Discovers servers                              │   │
│  │  • Routes tool calls                              │   │
│  │  • Manages context                                │   │
│  └──────────────────────────────────────────────────┘   │
│                          │                               │
└──────────────────────────┼───────────────────────────────┘
                           │ MCP Protocol (JSON-RPC)
         ┌─────────────────┼─────────────────┐
         │                 │                 │
         ▼                 ▼                 ▼
┌─────────────┐   ┌─────────────┐   ┌─────────────┐
│   GitHub    │   │ Filesystem  │   │  Terminal   │
│   Server    │   │   Server    │   │   Server    │
└─────────────┘   └─────────────┘   └─────────────┘
```

---

## 2. System Architecture

### Full Architecture

```
┌─────────────────────────────────────────────────────────────────┐
│                     FRIDAY CODING AGENT                          │
├─────────────────────────────────────────────────────────────────┤
│                                                                  │
│  ┌──────────────────────────────────────────────────────────┐   │
│  │                    AGENT CORE                             │   │
│  │                                                           │   │
│  │  ┌─────────┐  ┌─────────┐  ┌─────────┐  ┌─────────┐     │   │
│  │  │ Planner │  │Executor │  │Reviewer │  │ Memory  │     │   │
│  │  └─────────┘  └─────────┘  └─────────┘  └─────────┘     │   │
│  │                                                           │   │
│  │  ┌─────────────────────────────────────────────────┐     │   │
│  │  │              LLM ENGINE (Ollama)                 │     │   │
│  │  │          Your Fine-tuned Mistral/CodeLlama      │     │   │
│  │  └─────────────────────────────────────────────────┘     │   │
│  │                                                           │   │
│  └──────────────────────────────────────────────────────────┘   │
│                              │                                   │
│                    ┌─────────▼─────────┐                        │
│                    │    MCP CLIENT     │                        │
│                    └─────────┬─────────┘                        │
│                              │                                   │
├──────────────────────────────┼───────────────────────────────────┤
│                        MCP SERVERS                               │
│                              │                                   │
│    ┌───────────┬────────────┼────────────┬───────────┐         │
│    │           │            │            │           │         │
│    ▼           ▼            ▼            ▼           ▼         │
│ ┌──────┐  ┌──────┐    ┌──────┐    ┌──────┐    ┌──────┐       │
│ │GitHub│  │ File │    │Shell │    │Memory│    │Search│       │
│ │Server│  │Server│    │Server│    │Server│    │Server│       │
│ └──────┘  └──────┘    └──────┘    └──────┘    └──────┘       │
│                                                                  │
├─────────────────────────────────────────────────────────────────┤
│                      EXTERNAL SERVICES                           │
│  ┌──────────┐  ┌──────────┐  ┌──────────┐  ┌──────────┐       │
│  │  GitHub  │  │   File   │  │  Shell   │  │PostgreSQL│       │
│  │   API    │  │  System  │  │ (Docker) │  │(pgvector)│       │
│  └──────────┘  └──────────┘  └──────────┘  └──────────┘       │
└─────────────────────────────────────────────────────────────────┘
```

### Agent Flow with MCP

```
User: "Fix issue #42 in my-repo"

AGENT: [UNDERSTAND]
│
├─▶ MCP Call: github.get_issue(repo="my-repo", number=42)
│   Response: {title: "Login button not working", body: "...", labels: ["bug"]}
│
├─▶ MCP Call: github.search_code(repo="my-repo", query="login button")
│   Response: [{path: "src/components/Login.tsx", ...}]
│
└─▶ MCP Call: filesystem.read_file(path="src/components/Login.tsx")
    Response: {content: "..."}

AGENT: [PLAN]
│
├─▶ Analysis: onClick handler has wrong function reference
├─▶ Plan: Fix handler, add test, create PR
└─▶ Files: src/components/Login.tsx, src/__tests__/Login.test.tsx

AGENT: [EXECUTE]
│
├─▶ MCP Call: github.create_branch(repo="my-repo", branch="fix/issue-42")
│
├─▶ MCP Call: filesystem.write_file(path="src/components/Login.tsx", content="...")
│
├─▶ MCP Call: shell.run(command="npm test -- Login.test.tsx")
│   Response: {exit_code: 0, stdout: "Tests passed"}
│
├─▶ MCP Call: github.commit(repo="my-repo", message="fix: login button handler", files=[...])
│
└─▶ MCP Call: github.create_pr(repo="my-repo", title="Fix #42: Login button", body="...")
    Response: {url: "https://github.com/user/my-repo/pull/43"}

AGENT: Done! Created PR #43
```

---

## 3. MCP Servers to Build

### Server 1: GitHub MCP Server

**Purpose**: Full GitHub integration - issues, code, PRs, branches

```
┌─────────────────────────────────────────────────────────┐
│                 GITHUB MCP SERVER                        │
├─────────────────────────────────────────────────────────┤
│                                                          │
│  TOOLS:                                                  │
│  ├── Issues                                              │
│  │   ├── get_issue(repo, number)                        │
│  │   ├── list_issues(repo, state, labels)               │
│  │   ├── create_issue(repo, title, body)                │
│  │   ├── update_issue(repo, number, ...)                │
│  │   └── add_comment(repo, number, body)                │
│  │                                                       │
│  ├── Code                                                │
│  │   ├── get_file(repo, path, ref)                      │
│  │   ├── search_code(repo, query)                       │
│  │   ├── list_files(repo, path)                         │
│  │   └── get_tree(repo, ref)                            │
│  │                                                       │
│  ├── Branches                                            │
│  │   ├── list_branches(repo)                            │
│  │   ├── create_branch(repo, name, from_ref)            │
│  │   └── delete_branch(repo, name)                      │
│  │                                                       │
│  ├── Commits                                             │
│  │   ├── create_commit(repo, message, files)            │
│  │   ├── get_commit(repo, sha)                          │
│  │   └── compare(repo, base, head)                      │
│  │                                                       │
│  └── Pull Requests                                       │
│      ├── create_pr(repo, title, body, head, base)       │
│      ├── get_pr(repo, number)                           │
│      ├── list_prs(repo, state)                          │
│      ├── merge_pr(repo, number)                         │
│      └── get_pr_diff(repo, number)                      │
│                                                          │
│  RESOURCES:                                              │
│  ├── repo://{owner}/{repo}/issues                       │
│  ├── repo://{owner}/{repo}/pulls                        │
│  └── repo://{owner}/{repo}/contents/{path}              │
│                                                          │
└─────────────────────────────────────────────────────────┘
```

**Implementation**: Go or TypeScript

```go
// Example tool definition
type GetIssueTool struct {
    Name        string `json:"name"`
    Description string `json:"description"`
    InputSchema struct {
        Type       string `json:"type"`
        Properties map[string]interface{} `json:"properties"`
        Required   []string `json:"required"`
    } `json:"inputSchema"`
}

// Tool: get_issue
{
    "name": "get_issue",
    "description": "Get details of a GitHub issue",
    "inputSchema": {
        "type": "object",
        "properties": {
            "repo": {"type": "string", "description": "Repository name (owner/repo)"},
            "number": {"type": "integer", "description": "Issue number"}
        },
        "required": ["repo", "number"]
    }
}
```

### Server 2: Filesystem MCP Server

**Purpose**: Read/write files, search code locally

```
┌─────────────────────────────────────────────────────────┐
│               FILESYSTEM MCP SERVER                      │
├─────────────────────────────────────────────────────────┤
│                                                          │
│  TOOLS:                                                  │
│  ├── read_file(path)                                    │
│  ├── write_file(path, content)                          │
│  ├── list_directory(path)                               │
│  ├── search_files(pattern, path)                        │
│  ├── search_content(query, path, file_pattern)          │
│  ├── get_file_info(path)                                │
│  └── create_directory(path)                             │
│                                                          │
│  RESOURCES:                                              │
│  └── file://{path}                                      │
│                                                          │
│  SECURITY:                                               │
│  ├── Restricted to allowed directories                  │
│  ├── No access to system files                          │
│  └── No access to .env, credentials                     │
│                                                          │
└─────────────────────────────────────────────────────────┘
```

**Note**: Anthropic provides an official filesystem MCP server you can use or extend.

### Server 3: Shell/Terminal MCP Server

**Purpose**: Execute commands (tests, build, lint, git)

```
┌─────────────────────────────────────────────────────────┐
│                 SHELL MCP SERVER                         │
├─────────────────────────────────────────────────────────┤
│                                                          │
│  TOOLS:                                                  │
│  ├── run_command(command, cwd, timeout)                 │
│  ├── run_tests(test_command, path)                      │
│  ├── run_build(build_command, path)                     │
│  ├── run_lint(lint_command, path)                       │
│  └── git(subcommand, args)                              │
│                                                          │
│  SECURITY:                                               │
│  ├── Command allowlist                                  │
│  │   ├── go test, go build, go fmt                     │
│  │   ├── npm test, npm run build, npm run lint         │
│  │   ├── pytest, python -m pytest                      │
│  │   ├── git status, git diff, git log                 │
│  │   └── make (specific targets)                       │
│  │                                                       │
│  ├── Runs in Docker container                           │
│  ├── Resource limits (CPU, memory, time)               │
│  └── No network access (optional)                       │
│                                                          │
└─────────────────────────────────────────────────────────┘
```

### Server 4: Memory/Context MCP Server

**Purpose**: Persistent memory, codebase embeddings, conversation history

```
┌─────────────────────────────────────────────────────────┐
│                MEMORY MCP SERVER                         │
├─────────────────────────────────────────────────────────┤
│                                                          │
│  TOOLS:                                                  │
│  ├── Codebase Knowledge                                 │
│  │   ├── index_repository(repo_path)                   │
│  │   ├── search_code_semantic(query, repo)             │
│  │   ├── get_file_summary(path)                        │
│  │   └── get_function_context(function_name)           │
│  │                                                       │
│  ├── Session Memory                                      │
│  │   ├── store_context(key, value)                     │
│  │   ├── get_context(key)                              │
│  │   └── list_context()                                │
│  │                                                       │
│  └── Training Data                                       │
│      ├── log_interaction(input, output, task_type)     │
│      └── get_training_stats()                          │
│                                                          │
│  STORAGE:                                                │
│  ├── PostgreSQL + pgvector (embeddings)                │
│  └── Redis (session cache)                              │
│                                                          │
└─────────────────────────────────────────────────────────┘
```

### Server 5: Web Search MCP Server (Existing)

**Purpose**: Your current research capability

```
┌─────────────────────────────────────────────────────────┐
│              WEB SEARCH MCP SERVER                       │
│            (Evolve from current project)                 │
├─────────────────────────────────────────────────────────┤
│                                                          │
│  TOOLS:                                                  │
│  ├── search_web(query, max_results)                     │
│  ├── fetch_page(url)                                    │
│  ├── summarize_content(url, query)                      │
│  └── research(query, max_sources)                       │
│                                                          │
│  USE CASES:                                              │
│  ├── Look up API documentation                          │
│  ├── Find code examples                                 │
│  ├── Research error messages                            │
│  └── Get library information                            │
│                                                          │
└─────────────────────────────────────────────────────────┘
```

---

## 4. Training Data Strategy

### Data Sources (GitHub-First)

Since GitHub has issues, code, commits, and PRs all in one place:

```
┌─────────────────────────────────────────────────────────┐
│           GITHUB AS TRAINING DATA SOURCE                 │
├─────────────────────────────────────────────────────────┤
│                                                          │
│  Issue #42: "Fix login button"                          │
│       │                                                  │
│       ▼                                                  │
│  PR #43: "Fix #42: Login button handler"                │
│       │                                                  │
│       ├── Commits                                        │
│       │   └── "fix: correct onClick handler"            │
│       │       └── Diff: -onClick={login} +onClick={h}   │
│       │                                                  │
│       ├── Files Changed                                  │
│       │   └── src/components/Login.tsx                  │
│       │                                                  │
│       └── Review Comments                                │
│           └── "LGTM, good catch!"                       │
│                                                          │
│                     ▼                                    │
│  TRAINING EXAMPLE:                                       │
│  {                                                       │
│    "instruction": "Fix the bug described in this issue",│
│    "input": {                                           │
│      "issue_title": "Fix login button",                 │
│      "issue_body": "Button doesn't respond to clicks",  │
│      "current_code": "... onClick={login} ..."          │
│    },                                                    │
│    "output": {                                           │
│      "analysis": "onClick references wrong function",   │
│      "diff": "-onClick={login}\n+onClick={handleLogin}",│
│      "commit_message": "fix: correct onClick handler"   │
│    }                                                     │
│  }                                                       │
│                                                          │
└─────────────────────────────────────────────────────────┘
```

### Training Data Types

| Type                       | Source                       | Example                       |
| -------------------------- | ---------------------------- | ----------------------------- |
| **Issue → Code Fix**       | Issue + PR diff              | Bug description → code change |
| **Issue → Implementation** | Issue + PR                   | Feature request → new code    |
| **Code → Tests**           | PR with tests                | Function → unit tests         |
| **Code → Documentation**   | PR with docs                 | Code → docstring/comments     |
| **Error → Fix**            | Commit message + diff        | Error message → fix           |
| **Review → Improvement**   | PR review + follow-up commit | Feedback → code change        |

### Collection Script

```bash
# Collect from your GitHub repos
go run cmd/collect-github-training/main.go \
  --repos "user/repo1,user/repo2" \
  --since "2023-01-01" \
  --output ./training-data/github
```

### Target Data Volume

| Task Type              | Minimum   | Recommended |
| ---------------------- | --------- | ----------- |
| Issue → Code Fix       | 500       | 2,000       |
| Feature Implementation | 300       | 1,000       |
| Test Generation        | 500       | 2,000       |
| Code Review Response   | 300       | 1,000       |
| **Total**              | **1,600** | **6,000**   |

---

## 5. Implementation Phases

### Phase 0: Current State (Done)

**You have**: Voice Research Assistant with Ollama + training data collection

### Phase 1: MCP Foundation (Weeks 1-2)

**Goal**: Basic MCP infrastructure

```
DELIVERABLES:
├── MCP client library (Go)
├── Server discovery and connection
├── Tool call routing
└── Basic error handling

FILES:
├── pkg/mcp/client.go
├── pkg/mcp/protocol.go
├── pkg/mcp/transport.go
└── pkg/mcp/types.go
```

### Phase 2: GitHub MCP Server (Weeks 3-4)

**Goal**: Full GitHub integration

```
DELIVERABLES:
├── GitHub MCP server (Go)
├── Issue operations
├── Code operations
├── PR operations
└── Branch operations

FILES:
├── mcp-servers/github/main.go
├── mcp-servers/github/issues.go
├── mcp-servers/github/code.go
├── mcp-servers/github/pulls.go
└── mcp-servers/github/branches.go
```

### Phase 3: Filesystem + Shell Servers (Weeks 5-6)

**Goal**: Local file and command execution

```
DELIVERABLES:
├── Filesystem MCP server
├── Shell MCP server (sandboxed)
├── Docker integration
└── Security controls

FILES:
├── mcp-servers/filesystem/main.go
├── mcp-servers/shell/main.go
├── mcp-servers/shell/sandbox.go
└── docker/shell-sandbox/Dockerfile
```

### Phase 4: Agent Core (Weeks 7-8) ✅ COMPLETE

**Goal**: Agent loop with planning and execution

```
DELIVERABLES:
✅ Agent orchestrator
✅ Task planner
✅ Action executor
✅ Result reviewer
✅ Memory management
✅ Main CLI entry point

FILES:
✅ cmd/agent/main.go - Full orchestrator integration with event handling
✅ internal/agent/orchestrator.go - Coordinates planning, execution, and review
✅ internal/agent/planner.go - Uses LLM to analyze tasks and determine actions
✅ internal/agent/executor.go - Executes actions via MCP servers with validation
✅ internal/agent/reviewer.go - Validates results and creates summaries
✅ internal/agent/memory.go - Stores context, results, and conversation history
✅ internal/agent/types.go - Core types and data structures
✅ internal/llm/ollama.go - LLM client integration
```

**Implementation Details**:

- **Planner**: Analyzes tasks, creates action plans, determines next steps using LLM
- **Executor**: Safely executes actions via MCP, validates inputs, formats outputs
- **Reviewer**: Validates execution results, extracts metadata, determines completion
- **Memory**: Maintains task context, conversation history, error tracking across iterations
- **Orchestrator**: Orchestrates 3-phase cycle (Plan → Execute → Review) with event emission
- **Main CLI**: Loads config, initializes agent, connects MCP servers, runs agent loop with event streaming

### Phase 5: Training Data Collection (Weeks 9-10)

**Goal**: Collect coding training data from GitHub

```
DELIVERABLES:
├── GitHub history miner
├── Issue-PR linker
├── Diff extractor
├── Training data formatter
└── Quality filters

FILES:
├── cmd/collect-github-training/main.go
├── internal/collector/github.go
├── internal/collector/linker.go
└── internal/collector/formatter.go
```

### Phase 6: Fine-Tuning & Testing (Weeks 11-12)

**Goal**: Train and deploy coding model

```
DELIVERABLES:
├── Fine-tuned model for coding
├── Evaluation benchmarks
├── Integration tests
└── End-to-end demo

FILES:
├── finetuning/coding/
├── evaluation/benchmarks/
└── tests/e2e/
```

---

## 6. Technology Stack

### Core

| Component | Technology                                   |
| --------- | -------------------------------------------- |
| Language  | Go (main), TypeScript (optional MCP servers) |
| LLM       | Ollama + Fine-tuned Mistral/CodeLlama        |
| MCP       | Custom Go client + servers                   |
| Database  | PostgreSQL + pgvector                        |
| Sandbox   | Docker                                       |

### Go Dependencies

```go
// MCP
"github.com/gorilla/websocket"    // MCP transport
"github.com/sourcegraph/jsonrpc2" // JSON-RPC

// GitHub
"github.com/google/go-github/v57/github"
"golang.org/x/oauth2"

// Git
"github.com/go-git/go-git/v5"

// Code parsing
"github.com/smacker/go-tree-sitter"

// Embeddings
"github.com/pgvector/pgvector-go"

// Docker
"github.com/docker/docker/client"
```

### Existing MCP Servers (Can Reuse)

Anthropic and community provide MCP servers:

- **@modelcontextprotocol/server-filesystem** - File operations
- **@modelcontextprotocol/server-github** - Basic GitHub
- **@modelcontextprotocol/server-memory** - Key-value memory

You can use these or build your own in Go for more control.

---

## 7. Project Structure

```
friday/
├── voice-research-assistant/     # Current project
│   ├── cmd/
│   │   ├── server/
│   │   ├── collect-training-data/
│   │   └── export-training-data/
│   └── ...
│
├── coding-agent/                 # New project
│   ├── cmd/
│   │   ├── agent/               # Main agent CLI
│   │   └── collect-github/      # Training data collector
│   │
│   ├── internal/
│   │   ├── agent/               # Agent core
│   │   │   ├── orchestrator.go
│   │   │   ├── planner.go
│   │   │   ├── executor.go
│   │   │   └── reviewer.go
│   │   │
│   │   ├── collector/           # Training data
│   │   │   ├── github.go
│   │   │   └── formatter.go
│   │   │
│   │   └── llm/                 # LLM client
│   │       └── ollama.go
│   │
│   ├── pkg/
│   │   └── mcp/                 # MCP client library
│   │       ├── client.go
│   │       ├── protocol.go
│   │       └── types.go
│   │
│   └── finetuning/
│       └── coding/              # Coding model training
│
├── mcp-servers/                  # MCP servers (can be separate repos)
│   ├── github/                   # GitHub MCP server
│   │   ├── main.go
│   │   ├── server.go
│   │   ├── tools.go
│   │   └── resources.go
│   │
│   ├── filesystem/               # Filesystem MCP server
│   │   └── main.go
│   │
│   ├── shell/                    # Shell MCP server
│   │   ├── main.go
│   │   └── sandbox.go
│   │
│   └── memory/                   # Memory MCP server
│       └── main.go
│
└── shared/                       # Shared libraries
    ├── config/
    └── logging/
```

---

## 8. Example: End-to-End Flow

```
$ friday "Fix issue #42 in my-app"

🔍 Understanding task...
   ├─ Fetching issue #42 from github.com/user/my-app
   │  Title: "Login button not responding"
   │  Labels: [bug, high-priority]
   │
   ├─ Searching codebase for "login button"
   │  Found: src/components/Login.tsx
   │
   └─ Reading related files...
      ├─ src/components/Login.tsx
      └─ src/hooks/useAuth.ts

📋 Planning...
   Analysis: onClick handler references undefined function

   Plan:
   1. Fix onClick handler in Login.tsx
   2. Add missing import
   3. Run tests
   4. Create PR

⚡ Executing...
   ├─ Creating branch: fix/issue-42-login-button
   │
   ├─ Editing src/components/Login.tsx
   │  - onClick={login}
   │  + onClick={handleLogin}
   │
   ├─ Running tests...
   │  ✓ All tests passed (12/12)
   │
   ├─ Committing changes...
   │  "fix: correct onClick handler reference (#42)"
   │
   └─ Creating PR...
      Title: "Fix #42: Login button not responding"
      URL: https://github.com/user/my-app/pull/43

✅ Done! PR #43 created and ready for review.
```

---

## 9. Security Model

### Permission Levels

| Action        | Default    | Configurable |
| ------------- | ---------- | ------------ |
| Read issues   | ✅ Allowed | -            |
| Read code     | ✅ Allowed | -            |
| Search code   | ✅ Allowed | -            |
| Run tests     | ✅ Allowed | -            |
| Edit files    | ⚠️ Ask     | Auto-approve |
| Create branch | ✅ Allowed | -            |
| Commit        | ⚠️ Ask     | Auto-approve |
| Create PR     | ⚠️ Ask     | Auto-approve |
| Merge PR      | ❌ Blocked | Manual only  |
| Delete branch | ❌ Blocked | Manual only  |

### Sandbox Rules

```yaml
# shell-sandbox.yaml
allowed_commands:
  - go test
  - go build
  - go fmt
  - npm test
  - npm run build
  - npm run lint
  - pytest
  - git status
  - git diff
  - git log

blocked_patterns:
  - rm -rf
  - sudo
  - curl | sh
  - wget | sh
  - "> /dev"
  - "| sh"
  - "| bash"

resource_limits:
  cpu: "2"
  memory: "4G"
  timeout: "5m"
  network: false # No network in sandbox
```

---

## 10. Getting Started

### Prerequisites

```bash
# Required
- Go 1.22+
- Docker
- PostgreSQL 15+ with pgvector
- Ollama with mistral:7b or codellama:7b

# GitHub
- Personal Access Token with repo scope
```

### Quick Start (After Implementation)

```bash
# 1. Clone and setup
git clone https://github.com/you/friday
cd friday/coding-agent

# 2. Configure
cp .env.example .env
# Edit .env with your GitHub token

# 3. Start MCP servers
docker-compose up -d

# 4. Run the agent
./bin/friday "Fix issue #42 in my-repo"
```

---

## Next Steps

1. **Now**: Continue collecting research training data (current system)
2. **Week 1-2**: Build MCP client library in Go
3. **Week 3-4**: Build GitHub MCP server
4. **Week 5-6**: Build filesystem + shell servers
5. **Week 7-8**: Build agent core
6. **Week 9-10**: Collect GitHub training data
7. **Week 11-12**: Fine-tune and test

---

_This is a living document. Update as you learn and iterate._
