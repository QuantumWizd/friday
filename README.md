# Friday — Personal AI System

Three components that work together. All save everything to Aiven PostgreSQL so the data can be used to train a custom model in the future.

## Components

### [coding-agent/](coding-agent/)

Autonomous agent that reads a GitHub issue, plans a fix, writes the code, runs tests, and opens a PR — using MCP servers to interact with GitHub, the filesystem, and the shell.

### [voice-research-assistant/](voice-research-assistant/)

Voice-driven research assistant. Ask a question by speaking or typing, it searches Google (with DuckDuckGo/SearXNG fallback), summarizes the results with a local LLM, and saves everything to the database.

### [friday-planner/](friday-planner/)

Voice-driven project planner. Records a planning conversation, then generates a formatted Business Requirements Document (Word) from the transcript.

## Shared Infrastructure

- **Database**: Aiven PostgreSQL (cloud) — all agent actions, LLM interactions, and voice turns are saved here
- **Local LLM**: Gemma 4B, run locally via LM Studio (`http://localhost:1234/v1`) — coding-agent and voice-research-assistant both default to it
- **LLM Chain**: Claude → OpenAI → local Gemma (falls back in order if one fails or has no credits)
