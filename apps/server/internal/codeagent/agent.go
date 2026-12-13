package codeagent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

const (
	maxIterations   = 30
	approvalTimeout = 10 * time.Minute
)

// Event is streamed to the browser while the agent works.
type Event struct {
	Type    string `json:"type"` // status | tool | tool_result | approval | message | error | done
	ID      string `json:"id,omitempty"`
	Tool    string `json:"tool,omitempty"`
	Summary string `json:"summary,omitempty"` // one-line description of a tool call
	Command string `json:"command,omitempty"` // approval: the shell command
	Text    string `json:"text,omitempty"`    // message / error / tool output
	Diff    string `json:"diff,omitempty"`    // file edits
	OK      bool   `json:"ok,omitempty"`
}

var toolDefs = []map[string]any{
	tool("list_dir", "List files and folders in a directory of the project.",
		props{"path": str("Directory relative to the project root; \".\" for the root.")}, "path"),
	tool("read_file", "Read a text file. Each output line is prefixed with its line number and two spaces — that prefix is NOT part of the file, so never copy it into edit_file's old_text. Read before editing.",
		props{"path": str("File path relative to the project root."),
			"start_line": num("First line to read (1-based, optional)."),
			"end_line":   num("Last line to read (optional).")}, "path"),
	tool("search", "Search file contents in the project with a regular expression (like grep -rn).",
		props{"pattern": str("Regular expression (or plain text) to search for."),
			"path": str("Directory or file to search in; default the project root.")}, "pattern"),
	tool("write_file", "Create a new file or completely replace an existing one.",
		props{"path": str("File path relative to the project root."),
			"content": str("The full file content.")}, "path", "content"),
	tool("edit_file", "Replace an exact snippet in an existing file. old_text must match the file exactly (including indentation) and be unique.",
		props{"path": str("File path relative to the project root."),
			"old_text":    str("Exact text to replace."),
			"new_text":    str("Replacement text."),
			"replace_all": map[string]any{"type": "boolean", "description": "Replace every occurrence."}},
		"path", "old_text", "new_text"),
	tool("run_command", "Run a shell command in the project root (build, test, git, install...). The user must approve every command, so batch related work into one command.",
		props{"command": str("The shell command to run.")}, "command"),
}

type props map[string]any

func str(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }
func num(desc string) map[string]any { return map[string]any{"type": "integer", "description": desc} }

func tool(name, desc string, p props, required ...string) map[string]any {
	return map[string]any{"type": "function", "function": map[string]any{
		"name": name, "description": desc,
		"parameters": map[string]any{"type": "object", "properties": map[string]any(p), "required": required},
	}}
}

// Session is one conversation with the agent about one folder.
type Session struct {
	ID     string
	ChatID string // the saved chat (history sidebar) this session belongs to
	WS     *Workspace

	mu        sync.Mutex
	messages  []Message
	running   bool
	approvals map[string]chan bool
}

// Manager holds live sessions (in memory — they don't survive a restart).
type Manager struct {
	llm      *LLM
	mu       sync.Mutex
	sessions map[string]*Session
}

func NewManager(llm *LLM) *Manager {
	return &Manager{llm: llm, sessions: map[string]*Session{}}
}

func (m *Manager) Model() string { return m.llm.Model }

// NewSession starts an agent session in folder. history is the earlier
// user/assistant text of the same chat (e.g. reopened after a restart), so the
// agent keeps the conversation's context.
func (m *Manager) NewSession(folder, chatID string, history []Message) (*Session, error) {
	ws, err := NewWorkspace(folder)
	if err != nil {
		return nil, err
	}
	s := &Session{
		ID:        uuid.NewString(),
		ChatID:    chatID,
		WS:        ws,
		approvals: map[string]chan bool{},
		messages:  append([]Message{{Role: "system", Content: systemPrompt(ws.Root)}}, history...),
	}
	m.mu.Lock()
	m.sessions[s.ID] = s
	m.mu.Unlock()
	return s, nil
}

func (m *Manager) Get(id string) (*Session, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[id]
	return s, ok
}

func systemPrompt(root string) string {
	return fmt.Sprintf(`You are Friday, a coding agent working inside the project folder %s on %s.

Use the tools to explore and change the code:
- Look before you leap: list_dir / search / read_file to understand the code before changing it.
- Prefer edit_file for changes to existing files; use write_file for new files or full rewrites.
- run_command is for builds, tests, git and installs; batch related steps into one command. When a command is needed (e.g. the user asked you to run the tests), call run_command directly — don't ask in chat first. The user approves or denies every command with a button, so asking twice just slows them down.
- Stay inside the project folder. Never run destructive commands (rm -rf, git reset --hard, force pushes) unless the user explicitly asked.
- Match the existing code style.

When you are finished, reply with a short summary of what you did (and anything the user should check) — no tool call.
If the request is just a question, answer it; only use tools you actually need.`, root, runtime.GOOS)
}

// Busy reports whether the agent is currently working on a message.
func (s *Session) Busy() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running
}

// Approve resolves a pending run_command approval.
func (s *Session) Approve(callID string, ok bool) error {
	s.mu.Lock()
	ch, found := s.approvals[callID]
	s.mu.Unlock()
	if !found {
		return errors.New("no pending approval with that id")
	}
	select {
	case ch <- ok:
	default:
	}
	return nil
}

// Run processes one user message, calling emit for every step. It returns
// once the agent has replied (or failed); only one Run per session at a time.
func (m *Manager) Run(ctx context.Context, s *Session, text string, emit func(Event)) error {
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return errors.New("Friday is still working on the previous message")
	}
	s.running = true
	s.messages = append(s.messages, Message{Role: "user", Content: text})
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.running = false
		s.mu.Unlock()
	}()

	for iter := 0; iter < maxIterations; iter++ {
		emit(Event{Type: "status", Text: "thinking"})
		reply, err := m.llm.Chat(ctx, s.history(), toolDefs)
		if err != nil {
			return err
		}
		s.append(reply)

		if len(reply.ToolCalls) == 0 {
			emit(Event{Type: "message", Text: reply.Content})
			return nil
		}
		if reply.Content != "" {
			emit(Event{Type: "message", Text: reply.Content})
		}
		// Every tool call must get a tool message back, even if the run is
		// cancelled midway, or the next request is rejected by the API.
		for _, tc := range reply.ToolCalls {
			result := "cancelled: the user stopped this run"
			if ctx.Err() == nil {
				result = m.execute(ctx, s, tc, emit)
			}
			if len(result) > maxToolResult {
				result = result[:maxToolResult] + "\n... (truncated)"
			}
			s.append(Message{Role: "tool", ToolCallID: tc.ID, Content: result})
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
	emit(Event{Type: "message", Text: fmt.Sprintf("I stopped after %d steps. Tell me to continue if you want me to keep going.", maxIterations)})
	return nil
}

func (s *Session) history() []Message {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Message(nil), s.messages...)
}

func (s *Session) append(m Message) {
	s.mu.Lock()
	s.messages = append(s.messages, m)
	s.mu.Unlock()
}

// execute runs one tool call and returns the result text fed back to the LLM.
func (m *Manager) execute(ctx context.Context, s *Session, tc ToolCall, emit func(Event)) string {
	var args struct {
		Path       string `json:"path"`
		StartLine  int    `json:"start_line"`
		EndLine    int    `json:"end_line"`
		Pattern    string `json:"pattern"`
		Content    string `json:"content"`
		OldText    string `json:"old_text"`
		NewText    string `json:"new_text"`
		ReplaceAll bool   `json:"replace_all"`
		Command    string `json:"command"`
	}
	if err := json.Unmarshal([]byte(tc.Function.Arguments), &args); err != nil {
		return "error: arguments were not valid JSON: " + err.Error()
	}
	name := tc.Function.Name
	ev := Event{Type: "tool", ID: tc.ID, Tool: name}

	var out, diff string
	var err error
	switch name {
	case "list_dir":
		ev.Summary = "List " + orRoot(args.Path)
		emit(ev)
		out, err = s.WS.ListDir(args.Path)
	case "read_file":
		ev.Summary = "Read " + args.Path
		emit(ev)
		out, err = s.WS.ReadFile(args.Path, args.StartLine, args.EndLine)
	case "search":
		ev.Summary = fmt.Sprintf("Search %q in %s", args.Pattern, orRoot(args.Path))
		emit(ev)
		out, err = s.WS.Search(args.Pattern, args.Path)
	case "write_file":
		ev.Summary = "Write " + args.Path
		emit(ev)
		var before string
		if before, err = s.WS.WriteFile(args.Path, args.Content); err == nil {
			diff = Diff(before, args.Content)
			out = fmt.Sprintf("Wrote %s (%d bytes).", args.Path, len(args.Content))
		}
	case "edit_file":
		ev.Summary = "Edit " + args.Path
		emit(ev)
		var before, after string
		if before, after, err = s.WS.EditFile(args.Path, args.OldText, args.NewText, args.ReplaceAll); err == nil {
			diff = Diff(before, after)
			out = "Edited " + args.Path + "."
		}
	case "run_command":
		ev.Summary = "Run: " + args.Command
		emit(ev)
		if !m.awaitApproval(ctx, s, tc.ID, args.Command, emit) {
			emit(Event{Type: "tool_result", ID: tc.ID, Tool: name, Text: "Denied by user."})
			return "The user denied this command. Do not retry it; ask what they would like instead, or continue without it."
		}
		out, err = s.WS.RunCommand(ctx, args.Command)
	default:
		err = fmt.Errorf("unknown tool %q", name)
	}

	if err != nil {
		msg := "error: " + err.Error()
		if out != "" {
			msg += "\n" + out
		}
		emit(Event{Type: "tool_result", ID: tc.ID, Tool: name, Text: clip(msg, 2000)})
		return msg
	}
	emit(Event{Type: "tool_result", ID: tc.ID, Tool: name, OK: true, Text: clip(out, 2000), Diff: clip(diff, 8000)})
	return out
}

func (m *Manager) awaitApproval(ctx context.Context, s *Session, id, command string, emit func(Event)) bool {
	ch := make(chan bool, 1)
	s.mu.Lock()
	s.approvals[id] = ch
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.approvals, id)
		s.mu.Unlock()
	}()

	emit(Event{Type: "approval", ID: id, Command: command})
	select {
	case ok := <-ch:
		return ok
	case <-ctx.Done():
		return false
	case <-time.After(approvalTimeout):
		return false
	}
}

func orRoot(p string) string {
	if p == "" || p == "." {
		return "project root"
	}
	return p
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "\n…"
}

// Diff renders a compact line diff (- removed, + added, with 2 lines of
// context) between before and after.
func Diff(before, after string) string {
	a, b := strings.Split(before, "\n"), strings.Split(after, "\n")
	if before == "" {
		a = nil
	}
	// Trim the common prefix/suffix so the LCS only runs over the changed region.
	pre := 0
	for pre < len(a) && pre < len(b) && a[pre] == b[pre] {
		pre++
	}
	suf := 0
	for suf < len(a)-pre && suf < len(b)-pre && a[len(a)-1-suf] == b[len(b)-1-suf] {
		suf++
	}
	ma, mb := a[pre:len(a)-suf], b[pre:len(b)-suf]
	if len(ma) == 0 && len(mb) == 0 {
		return ""
	}

	var lines []string
	ctxStart := max(0, pre-2)
	for i := ctxStart; i < pre; i++ {
		lines = append(lines, "  "+a[i])
	}
	if len(ma)*len(mb) > 4_000_000 {
		for _, l := range ma {
			lines = append(lines, "- "+l)
		}
		for _, l := range mb {
			lines = append(lines, "+ "+l)
		}
	} else {
		lines = append(lines, lcsDiff(ma, mb)...)
	}
	for i := len(a) - suf; i < len(a) && i < len(a)-suf+2; i++ {
		lines = append(lines, "  "+a[i])
	}
	header := fmt.Sprintf("@@ line %d @@", pre+1)
	return header + "\n" + strings.Join(lines, "\n")
}

func lcsDiff(a, b []string) []string {
	n, m := len(a), len(b)
	dp := make([][]int, n+1)
	for i := range dp {
		dp[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if a[i] == b[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else {
				dp[i][j] = max(dp[i+1][j], dp[i][j+1])
			}
		}
	}
	var out []string
	i, j := 0, 0
	for i < n && j < m {
		switch {
		case a[i] == b[j]:
			out = append(out, "  "+a[i])
			i++
			j++
		case dp[i+1][j] >= dp[i][j+1]:
			out = append(out, "- "+a[i])
			i++
		default:
			out = append(out, "+ "+b[j])
			j++
		}
	}
	for ; i < n; i++ {
		out = append(out, "- "+a[i])
	}
	for ; j < m; j++ {
		out = append(out, "+ "+b[j])
	}
	return out
}
