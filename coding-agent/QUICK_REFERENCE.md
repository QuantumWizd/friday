# Friday AI Coding Agent - Quick Reference

## What Was Built (Phase 4)

A complete autonomous AI coding agent with the following components:

### Core Components

- **Orchestrator** - Coordinates planning, execution, and review cycles
- **Planner** - Uses LLM to analyze tasks and create action plans
- **Executor** - Safely executes actions via MCP servers
- **Reviewer** - Validates results and generates summaries
- **Memory** - Manages task context and conversation history
- **LLM Client** - Interfaces with Ollama

### Available Tools

Agent can use 25+ tools across 3 MCP servers:

- **GitHub**: Issues, PRs, code, branches (25 tools)
- **Filesystem**: Read/write files securely (10 tools)
- **Shell**: Run tests, build, lint (7 tools)

## File Structure

```
coding-agent/
├── cmd/agent/main.go                          # CLI entry point
├── internal/
│   ├── agent/
│   │   ├── orchestrator.go                    # Agent coordinator
│   │   ├── planner.go                         # Task planner
│   │   ├── executor.go                        # Action executor
│   │   ├── reviewer.go                        # Result reviewer
│   │   ├── memory.go                          # Context manager
│   │   └── types.go                           # Data types
│   └── llm/
│       └── ollama.go                          # Ollama client
├── pkg/mcp/                                   # MCP client library
├── PHASE4_IMPLEMENTATION.md                   # Detailed implementation guide
└── README.md                                  # Project overview
```

## Building the Agent

```bash
cd coding-agent
go build -o agent ./cmd/agent/
```

## Configuration

Create `config.json`:

```json
{
  "ollama_url": "http://localhost:11434",
  "model": "mistral:7b",
  "max_iterations": 20,
  "auto_approve_tests": true,
  "auto_approve_build": true,
  "auto_approve_lint": true,
  "work_dir": ".",
  "mcp_servers": {
    "github": {
      "command": "bash",
      "args": ["-c", "cd ../mcp-servers/github && go run main.go"],
      "env": { "GITHUB_TOKEN": "your-token-here" }
    },
    "filesystem": {
      "command": "bash",
      "args": ["-c", "cd ../mcp-servers/filesystem && go run main.go"]
    },
    "shell": {
      "command": "bash",
      "args": ["-c", "cd ../mcp-servers/shell && go run main.go"]
    }
  }
}
```

## Usage

```bash
# Basic usage
./agent "Fix issue #42"

# With custom config
./agent --config config.json "Add unit tests for authentication"

# Verbose output
./agent --verbose "Refactor database layer"
```

## How It Works

### 1. Planning

User query → LLM analyzes → Creates action plan

- Determines files to read
- Identifies files to edit
- Plans testing strategy
- Decides on PR creation

### 2. Execution

For each step:

1. Planner determines next action
2. Executor validates and runs action
3. Result stored in memory
4. Check for completion

### 3. Review

1. Reviewer collects all results
2. LLM validates completion
3. Extracts changed files
4. Generates summary
5. Returns final result

## Example Workflow

```bash
$ ./agent "Fix issue #42 by adding validation"

🤖 Friday AI Coding Agent
Task: Fix issue #42 by adding validation

🔧 Initializing agent...
📡 Connecting to MCP servers...
  ✅ Connected to github
  ✅ Connected to filesystem
  ✅ Connected to shell

📦 Available Tools:
  github: (25 tools)
  filesystem: (10 tools)
  shell: (7 tools)

▶️  Starting agent loop for: Fix issue #42 by adding validation

💭 Analyzing task and creating plan...
📋 Plan created

▶️  Step 1: Get issue #42 details
✓ Retrieved issue: "Add input validation to login form"

▶️  Step 2: Find validation code
✓ Found file: cmd/auth/login.go

▶️  Step 3: Add validation logic
✓ Updated file with email and password validation

▶️  Step 4: Write tests
✓ Created test file: cmd/auth/login_test.go

▶️  Step 5: Run tests
✓ All tests passed (45 passed, 0 failed)

▶️  Step 6: Create pull request
✓ Created PR #156

💭 Reviewing results...

✅ Task Completed!

Summary: Successfully fixed issue #42 by adding email and password validation
to the login form. All tests pass and PR #156 is ready for review.

Files Changed:
  - cmd/auth/login.go
  - cmd/auth/login_test.go

Pull Request Created:
  Number: #156
  Title: Fix issue #42: Add input validation
  Branch: fix/issue-42
  URL: https://github.com/org/repo/pull/156

✅ Tests Passed
```

## Event Types

The agent emits events during execution:

| Event           | Emoji | Meaning                      |
| --------------- | ----- | ---------------------------- |
| task_started    | 🚀    | Task execution started       |
| thinking        | 💭    | Agent is thinking/processing |
| plan_created    | 📋    | Execution plan created       |
| step_started    | ▶️    | Individual step starting     |
| step_completed  | ✓     | Step completed successfully  |
| step_failed     | ✗     | Step failed                  |
| tool_called     | 🔧    | Tool/action being executed   |
| tool_result     | 📊    | Tool result received         |
| task_completed  | ✅    | Task completed successfully  |
| task_failed     | ❌    | Task failed                  |
| approval_needed | ⏳    | Waiting for approval         |

## Execution Flow

```
┌────────────────────────┐
│   User Input Query     │
└───────────┬────────────┘
            │
            ▼
┌────────────────────────┐
│   Load Config          │
│ Create Orchestrator    │
└───────────┬────────────┘
            │
            ▼
┌────────────────────────┐
│ Connect MCP Servers    │
└───────────┬────────────┘
            │
            ▼
┌────────────────────────┐
│ PLANNING PHASE         │
│ ├─ Analyze query       │
│ ├─ Create plan         │
│ ├─ Identify steps      │
│ └─ Store in memory     │
└───────────┬────────────┘
            │
            ▼
     ┌──────────────┐
     │   Execute    │ ← Loop: Get next action
     │    Steps     │     Execute action
     │              │     Store result
     └──────┬───────┘
            │
            ▼
┌────────────────────────┐
│ REVIEW PHASE           │
│ ├─ Analyze results     │
│ ├─ Validate success    │
│ ├─ Extract metadata    │
│ └─ Create summary      │
└───────────┬────────────┘
            │
            ▼
┌────────────────────────┐
│   Return Result        │
│  (Success/Failure)     │
└────────────────────────┘
```

## Component Interactions

```
┌─────────────────────────────────────────────────────┐
│              ORCHESTRATOR                            │
│  Coordinates planning, execution, and review        │
├─────────────────────────────────────────────────────┤
│                                                      │
│  ┌──────────┐  ┌──────────┐  ┌──────────┐         │
│  │ PLANNER  │  │ EXECUTOR │  │ REVIEWER │         │
│  │          │  │          │  │          │         │
│  │ Uses LLM │  │ Uses MCP │  │ Uses LLM │         │
│  │ to plan  │  │ to act   │  │ to check │         │
│  └──────────┘  └──────────┘  └──────────┘         │
│        ▲              ▲              ▲             │
│        │              │              │             │
│        └──────────────┴──────────────┘             │
│              via MEMORY                            │
│  ├─ Task context                                   │
│  ├─ Step results                                   │
│  ├─ Error tracking                                │
│  └─ Conversation history                          │
│                                                     │
└─────────────────────────────────────────────────────┘
         │              │              │
         ▼              ▼              ▼
    ┌─────────────────────────────────────┐
    │        MCP SERVERS / TOOLS           │
    │                                      │
    │  ├─ GitHub MCP Server (25 tools)    │
    │  ├─ Filesystem MCP Server (10 tools)│
    │  └─ Shell MCP Server (7 tools)      │
    └─────────────────────────────────────┘
```

## Security Features

### GitHub Actions Blocked

- Delete main/master branches

### Filesystem Writes Blocked

- .env, .ssh, config, credentials
- Sensitive AWS files

### Shell Commands Blocked

- rm -rf /
- sudo commands
- curl|sh pipes
- git push --force

## Next Phases

**Phase 5**: Training Data Collection

- Mine GitHub for coding issue→PR pairs
- Build training dataset

**Phase 6**: Fine-Tuning

- Fine-tune local model on coding tasks
- Deploy custom model

## Troubleshooting

### Agent hangs

- Check Ollama is running: `curl http://localhost:11434/api/tags`
- Check MCP server processes are running
- Increase timeout in config

### Tool not found

- Verify MCP server is running
- Check tool name spelling
- Run with `--verbose` to see all available tools

### Authentication errors

- Verify GITHUB_TOKEN is set
- Check token has required permissions
- Token should have: repo, read:issues, write:issues

### Memory issues

- Agent uses `Memory.Prune()` to clean old contexts
- Consider reducing max_iterations in config

## Performance

- **Planning**: ~2-5 seconds (LLM inference)
- **Per Action**: ~0.5-2 seconds (MCP execution)
- **Review**: ~2-5 seconds (LLM review)
- **Total for simple task**: ~10-20 seconds

## Testing

```bash
# Run all tests
go test ./...

# Run specific component tests
go test ./internal/agent/...

# Verbose output
go test -v ./internal/agent/...
```

## Contributing

To extend the agent:

1. **Add new MCP server**: Create new server in `mcp-servers/`
2. **Add new LLM provider**: Implement `llm.Client` interface
3. **Modify planning logic**: Edit `planner.go`
4. **Enhance memory**: Extend `memory.go`

---

**Phase 4 Status**: ✅ Complete
**Total Lines of Code**: ~1,500 lines
**Components**: 8 major components
**Tools Available**: 42+ tools across 3 MCP servers
