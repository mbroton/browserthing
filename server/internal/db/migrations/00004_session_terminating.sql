-- +goose Up
ALTER TABLE sessions ADD COLUMN terminating_at timestamptz;

-- +goose Down
ALTER TABLE sessions DROP COLUMN terminating_at;
