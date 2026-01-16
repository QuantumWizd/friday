-- +goose Up
-- +goose StatementBegin

-- Training data collection table
CREATE TABLE training_data (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    task_type VARCHAR(50) NOT NULL CHECK (task_type IN ('search_query_generation', 'summarization', 'draft_proposal')),
    input TEXT NOT NULL,
    output TEXT NOT NULL,
    context JSONB,
    model_used VARCHAR(100) NOT NULL,
    request_id VARCHAR(100),
    rating INTEGER CHECK (rating >= 1 AND rating <= 5),
    validated BOOLEAN NOT NULL DEFAULT FALSE,
    validated_at TIMESTAMPTZ,
    validated_by VARCHAR(100),
    metadata JSONB
);

-- Indexes for efficient querying
CREATE INDEX idx_training_data_task_type ON training_data(task_type);
CREATE INDEX idx_training_data_created_at ON training_data(created_at DESC);
CREATE INDEX idx_training_data_validated ON training_data(validated);
CREATE INDEX idx_training_data_rating ON training_data(rating);
CREATE INDEX idx_training_data_model ON training_data(model_used);
CREATE INDEX idx_training_data_request_id ON training_data(request_id);

-- User feedback table for improving training data quality
CREATE TABLE training_data_feedback (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    training_data_id UUID NOT NULL REFERENCES training_data(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    feedback_type VARCHAR(50) NOT NULL CHECK (feedback_type IN ('rating', 'correction', 'flag', 'validation')),
    rating INTEGER CHECK (rating >= 1 AND rating <= 5),
    corrected_output TEXT,
    feedback_text TEXT,
    provided_by VARCHAR(100) NOT NULL,
    metadata JSONB
);

CREATE INDEX idx_feedback_training_data_id ON training_data_feedback(training_data_id);
CREATE INDEX idx_feedback_created_at ON training_data_feedback(created_at DESC);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP TABLE IF EXISTS training_data_feedback;
DROP TABLE IF EXISTS training_data;

-- +goose StatementEnd
