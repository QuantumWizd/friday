-- +goose Up
-- +goose StatementBegin

-- internal/models/training_data.go's TrainingDataType enum grew to include
-- "voice_conversation" and "project_planning" (planning mode), but this
-- constraint was never updated to match — every insert of those two types
-- was silently failing.
ALTER TABLE training_data DROP CONSTRAINT training_data_task_type_check;
ALTER TABLE training_data ADD CONSTRAINT training_data_task_type_check
    CHECK (task_type IN ('search_query_generation', 'summarization', 'draft_proposal', 'voice_conversation', 'project_planning'));

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

ALTER TABLE training_data DROP CONSTRAINT training_data_task_type_check;
ALTER TABLE training_data ADD CONSTRAINT training_data_task_type_check
    CHECK (task_type IN ('search_query_generation', 'summarization', 'draft_proposal'));

-- +goose StatementEnd
