-- +goose Up
-- +goose StatementBegin

CREATE EXTENSION IF NOT EXISTS pgcrypto;

CREATE TABLE users (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name                TEXT NOT NULL,
    email               TEXT NOT NULL UNIQUE,
    password_hash       TEXT NOT NULL,
    role                TEXT NOT NULL DEFAULT 'admin' CHECK (role IN ('admin', 'member')),
    daily_request_limit INT NOT NULL DEFAULT 100,
    monthly_token_limit INT NOT NULL DEFAULT 2000000,
    preferences         JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE user_channels (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id     UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    channel     TEXT NOT NULL CHECK (channel IN ('telegram', 'whatsapp')),
    external_id TEXT NOT NULL,
    metadata    JSONB NOT NULL DEFAULT '{}'::jsonb,
    is_active   BOOLEAN NOT NULL DEFAULT true,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (channel, external_id)
);

CREATE TABLE channel_pairing_codes (
    code       TEXT PRIMARY KEY,
    user_id    UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    channel    TEXT NOT NULL CHECK (channel IN ('telegram', 'whatsapp')),
    expires_at TIMESTAMPTZ NOT NULL
);

CREATE TABLE accounts (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id         UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name            TEXT NOT NULL,
    type            TEXT NOT NULL CHECK (type IN ('checking', 'wallet', 'credit_card', 'benefit_card')),
    subtype         TEXT,
    initial_cents   BIGINT NOT NULL DEFAULT 0,
    closing_day     SMALLINT CHECK (closing_day BETWEEN 1 AND 31),
    due_day         SMALLINT CHECK (due_day BETWEEN 1 AND 31),
    aliases         TEXT[] NOT NULL DEFAULT '{}',
    is_archived     BOOLEAN NOT NULL DEFAULT false,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE categories (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id    UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name       TEXT NOT NULL,
    slug       TEXT NOT NULL,
    type       TEXT NOT NULL CHECK (type IN ('expense', 'income')),
    icon       TEXT NOT NULL DEFAULT 'tag',
    color      TEXT NOT NULL DEFAULT '#64748b',
    keywords   TEXT[] NOT NULL DEFAULT '{}',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (user_id, slug, type)
);

CREATE TABLE installment_groups (
    id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id            UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    account_id         UUID NOT NULL REFERENCES accounts(id) ON DELETE RESTRICT,
    category_id        UUID REFERENCES categories(id) ON DELETE SET NULL,
    description        TEXT NOT NULL,
    total_cents        BIGINT NOT NULL CHECK (total_cents > 0),
    total_installments SMALLINT NOT NULL CHECK (total_installments BETWEEN 2 AND 120),
    first_occurred_at  DATE NOT NULL,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE recurring_rules (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id       UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    account_id    UUID NOT NULL REFERENCES accounts(id) ON DELETE RESTRICT,
    category_id   UUID REFERENCES categories(id) ON DELETE SET NULL,
    type          TEXT NOT NULL CHECK (type IN ('income', 'expense')),
    description   TEXT NOT NULL,
    amount_cents  BIGINT NOT NULL CHECK (amount_cents > 0),
    schedule_type TEXT NOT NULL CHECK (schedule_type IN ('day_of_month', 'fifth_business_day')),
    day_of_month  SMALLINT CHECK (day_of_month BETWEEN 1 AND 31),
    next_run_date DATE NOT NULL,
    auto_confirm  BOOLEAN NOT NULL DEFAULT true,
    is_active     BOOLEAN NOT NULL DEFAULT true,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE import_batches (
    id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id        UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    account_id     UUID NOT NULL REFERENCES accounts(id) ON DELETE RESTRICT,
    filename       TEXT NOT NULL,
    format         TEXT NOT NULL CHECK (format IN ('csv', 'ofx')),
    total_rows     INT NOT NULL DEFAULT 0,
    imported_rows  INT NOT NULL DEFAULT 0,
    skipped_dups   INT NOT NULL DEFAULT 0,
    column_mapping JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE transactions (
    id                   UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id              UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    account_id           UUID NOT NULL REFERENCES accounts(id) ON DELETE RESTRICT,
    transfer_account_id  UUID REFERENCES accounts(id) ON DELETE RESTRICT,
    category_id          UUID REFERENCES categories(id) ON DELETE SET NULL,
    installment_group_id UUID REFERENCES installment_groups(id) ON DELETE CASCADE,
    installment_number   SMALLINT,
    recurring_rule_id    UUID REFERENCES recurring_rules(id) ON DELETE SET NULL,
    import_batch_id      UUID REFERENCES import_batches(id) ON DELETE SET NULL,
    type                 TEXT NOT NULL CHECK (type IN ('expense', 'income', 'transfer')),
    is_reimbursement     BOOLEAN NOT NULL DEFAULT false,
    amount_cents         BIGINT NOT NULL CHECK (amount_cents > 0),
    description          TEXT NOT NULL,
    occurred_at          DATE NOT NULL,
    invoice_month        CHAR(7),
    source               TEXT NOT NULL CHECK (source IN ('manual', 'telegram', 'whatsapp', 'import', 'recurring')),
    status               TEXT NOT NULL DEFAULT 'confirmed' CHECK (status IN ('confirmed', 'pending_review')),
    external_hash        TEXT,
    ai_confidence        NUMERIC(3,2),
    metadata             JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at           TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_tx_user_date ON transactions (user_id, occurred_at DESC);
CREATE INDEX idx_tx_user_invoice ON transactions (user_id, invoice_month) WHERE invoice_month IS NOT NULL;
CREATE INDEX idx_tx_user_cat ON transactions (user_id, category_id, occurred_at);
CREATE UNIQUE INDEX idx_tx_external_hash ON transactions (user_id, account_id, external_hash) WHERE external_hash IS NOT NULL;

CREATE TABLE budgets (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id     UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    category_id UUID NOT NULL REFERENCES categories(id) ON DELETE CASCADE,
    month_ref   CHAR(7) NOT NULL,
    limit_cents BIGINT NOT NULL CHECK (limit_cents > 0),
    UNIQUE (user_id, category_id, month_ref)
);

CREATE TABLE savings_goals (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id       UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name          TEXT NOT NULL,
    institution   TEXT,
    target_cents  BIGINT CHECK (target_cents > 0),
    current_cents BIGINT NOT NULL DEFAULT 0,
    target_date   DATE,
    aliases       TEXT[] NOT NULL DEFAULT '{}',
    is_archived   BOOLEAN NOT NULL DEFAULT false,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE savings_movements (
    id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id        UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    goal_id        UUID NOT NULL REFERENCES savings_goals(id) ON DELETE CASCADE,
    account_id     UUID REFERENCES accounts(id) ON DELETE SET NULL,
    transaction_id UUID REFERENCES transactions(id) ON DELETE SET NULL,
    type           TEXT NOT NULL CHECK (type IN ('deposit', 'withdraw', 'yield')),
    amount_cents   BIGINT NOT NULL CHECK (amount_cents > 0),
    description    TEXT NOT NULL,
    occurred_at    DATE NOT NULL,
    source         TEXT NOT NULL CHECK (source IN ('manual', 'telegram', 'whatsapp')),
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE ai_usage_logs (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id       UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    feature       TEXT NOT NULL,
    model         TEXT NOT NULL,
    input_tokens  INT NOT NULL DEFAULT 0,
    output_tokens INT NOT NULL DEFAULT 0,
    details       JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_ai_usage_user_created ON ai_usage_logs (user_id, created_at DESC);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS ai_usage_logs;
DROP TABLE IF EXISTS savings_movements;
DROP TABLE IF EXISTS savings_goals;
DROP TABLE IF EXISTS budgets;
DROP TABLE IF EXISTS transactions;
DROP TABLE IF EXISTS import_batches;
DROP TABLE IF EXISTS recurring_rules;
DROP TABLE IF EXISTS installment_groups;
DROP TABLE IF EXISTS categories;
DROP TABLE IF EXISTS accounts;
DROP TABLE IF EXISTS channel_pairing_codes;
DROP TABLE IF EXISTS user_channels;
DROP TABLE IF EXISTS users;
-- +goose StatementEnd
