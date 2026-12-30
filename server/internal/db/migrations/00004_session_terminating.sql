-- +goose Up
ALTER TABLE sessions ADD COLUMN termination_requested boolean;

-- +goose Down
ALTER TABLE sessions DROP COLUMN termination_requested;
