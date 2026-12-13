-- +goose Up
-- +goose StatementBegin

-- Stores Google OAuth2 tokens so Friday can access Calendar and Gmail.
-- Only one row is ever expected (for the owner), identified by user_id = 'owner'.
CREATE TABLE IF NOT EXISTS google_tokens (
    user_id       TEXT PRIMARY KEY DEFAULT 'owner',
    access_token  TEXT NOT NULL,
    refresh_token TEXT NOT NULL,
    token_type    TEXT NOT NULL DEFAULT 'Bearer',
    expiry        TIMESTAMPTZ,
    scopes        TEXT NOT NULL DEFAULT '',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS google_tokens;
-- +goose StatementEnd
