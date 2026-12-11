-- +goose Up
-- +goose StatementBegin
ALTER TABLE import_batches DROP CONSTRAINT IF EXISTS import_batches_format_check;
ALTER TABLE import_batches ADD CONSTRAINT import_batches_format_check CHECK (format IN ('csv', 'ofx', 'pdf'));
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE import_batches DROP CONSTRAINT IF EXISTS import_batches_format_check;
ALTER TABLE import_batches ADD CONSTRAINT import_batches_format_check CHECK (format IN ('csv', 'ofx'));
-- +goose StatementEnd
