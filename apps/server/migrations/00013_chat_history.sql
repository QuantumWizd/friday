-- +goose Up
-- +goose StatementBegin

-- ChatGPT-style chat history. A chat is a voice_session (so memory entries,
-- voice_turns and planning keep working off the same id) plus a title and,
-- for coding chats, the project folder. Every message is saved the moment it
-- is sent/answered — voice_turns only stored a turn once the *next* question
-- arrived, so the latest exchange of every chat was lost.
ALTER TABLE voice_sessions ADD COLUMN IF NOT EXISTS title  TEXT NOT NULL DEFAULT '';
ALTER TABLE voice_sessions ADD COLUMN IF NOT EXISTS folder TEXT;

CREATE TABLE IF NOT EXISTS chat_messages (
    id          UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    session_id  UUID NOT NULL REFERENCES voice_sessions(id) ON DELETE CASCADE,
    role        TEXT NOT NULL CHECK (role IN ('user', 'assistant')),
    content     TEXT NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_chat_messages_session ON chat_messages (session_id, created_at);
CREATE INDEX IF NOT EXISTS idx_voice_sessions_updated ON voice_sessions (updated_at DESC);

-- Carry existing conversations over so the history isn't empty on day one.
INSERT INTO chat_messages (session_id, role, content, created_at)
SELECT session_id, 'user', question, created_at FROM voice_turns
UNION ALL
SELECT session_id, 'assistant', final_answer, created_at + interval '1 millisecond' FROM voice_turns;

UPDATE voice_sessions s SET
    title = left(t.question, 80),
    updated_at = GREATEST(s.updated_at, t.last_at)
FROM (
    SELECT DISTINCT ON (session_id) session_id, question,
           max(created_at) OVER (PARTITION BY session_id) AS last_at
    FROM voice_turns ORDER BY session_id, turn_number
) t
WHERE s.id = t.session_id AND s.title = '';

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS chat_messages;
ALTER TABLE voice_sessions DROP COLUMN IF EXISTS folder;
ALTER TABLE voice_sessions DROP COLUMN IF EXISTS title;
-- +goose StatementEnd
