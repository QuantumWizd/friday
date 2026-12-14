-- +goose Up
ALTER TABLE memory_entries DROP CONSTRAINT IF EXISTS memory_entries_type_check;
ALTER TABLE memory_entries ADD CONSTRAINT memory_entries_type_check
    CHECK (type IN ('conversation', 'fact', 'preference', 'event'));

-- +goose Down
DELETE FROM memory_entries WHERE type = 'event';
ALTER TABLE memory_entries DROP CONSTRAINT IF EXISTS memory_entries_type_check;
ALTER TABLE memory_entries ADD CONSTRAINT memory_entries_type_check
    CHECK (type IN ('conversation', 'fact', 'preference'));
