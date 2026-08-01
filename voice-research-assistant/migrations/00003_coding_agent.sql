-- +goose Up
-- +goose StatementBegin

-- Every task the coding agent ran
CREATE TABLE IF NOT EXISTS agent_tasks (
    id           TEXT PRIMARY KEY,
    query        TEXT NOT NULL,
    status       TEXT NOT NULL,
    summary      TEXT,
    files_changed JSONB,
    pr_number    INT,
    pr_url       TEXT,
    pr_title     TEXT,
    tests_passed BOOLEAN NOT NULL DEFAULT FALSE,
    error_text   TEXT,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    completed_at TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_agent_tasks_created_at ON agent_tasks(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_agent_tasks_status ON agent_tasks(status);

-- Issue → fix → PR cycles
CREATE TABLE IF NOT EXISTS agent_fixes (
    id          TEXT PRIMARY KEY,
    task_id     TEXT NOT NULL REFERENCES agent_tasks(id) ON DELETE CASCADE,
    issue_num   INT,
    issue_url   TEXT,
    issue_body  TEXT,
    fix_diff    TEXT,
    pr_url      TEXT,
    repo_owner  TEXT,
    repo_name   TEXT,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_agent_fixes_task_id ON agent_fixes(task_id);
CREATE INDEX IF NOT EXISTS idx_agent_fixes_created_at ON agent_fixes(created_at DESC);

-- Every MCP tool call (github, filesystem, shell) — key training signal
CREATE TABLE IF NOT EXISTS agent_mcp_calls (
    id          UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    task_id     TEXT,
    server      TEXT NOT NULL,   -- "github", "filesystem", "shell"
    tool        TEXT NOT NULL,   -- "get_issue", "create_commit", etc.
    args_json   JSONB,           -- input arguments
    result_text TEXT,            -- raw response text
    success     BOOLEAN NOT NULL DEFAULT TRUE,
    error_text  TEXT,
    duration_ms INT,
    called_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_agent_mcp_calls_task_id ON agent_mcp_calls(task_id);
CREATE INDEX IF NOT EXISTS idx_agent_mcp_calls_server_tool ON agent_mcp_calls(server, tool);
CREATE INDEX IF NOT EXISTS idx_agent_mcp_calls_called_at ON agent_mcp_calls(called_at DESC);

-- LLM prompt/response pairs — direct fine-tuning training data
CREATE TABLE IF NOT EXISTS agent_llm_interactions (
    id           UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    task_id      TEXT,
    role         TEXT NOT NULL,  -- "planner", "issue_file_selector", "issue_fix_writer", "reviewer"
    prompt       TEXT NOT NULL,
    response     TEXT NOT NULL,
    model        TEXT NOT NULL,
    provider     TEXT NOT NULL,  -- "claude", "openai", "ollama"
    prompt_tokens   INT,
    response_tokens INT,
    duration_ms  INT,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_agent_llm_role ON agent_llm_interactions(role);
CREATE INDEX IF NOT EXISTS idx_agent_llm_task_id ON agent_llm_interactions(task_id);
CREATE INDEX IF NOT EXISTS idx_agent_llm_created_at ON agent_llm_interactions(created_at DESC);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS agent_llm_interactions;
DROP TABLE IF EXISTS agent_mcp_calls;
DROP TABLE IF EXISTS agent_fixes;
DROP TABLE IF EXISTS agent_tasks;
-- +goose StatementEnd
