# 03 — Modelo de Dados (PostgreSQL) — JFinance

## 1. Convenções
- **Primary Keys:** `UUID` (`gen_random_uuid()`).
- **Valores Monetários:** sempre `BIGINT` representando **centavos** (ex: `R$ 42,90` → `4290`). Valores são positivos; o sinal financeiro é determinado pelo `type` (`expense`, `income`, `transfer`).
- **Timestamps:** `TIMESTAMPTZ` em UTC; datas de competência/ocorrência em `DATE`.
- **Migrations:** gerenciadas exclusivamente via `goose` em `apps/api/migrations/`.

---

## 1.1. Estratégia: O que fica Relacional vs. `JSONB`

No PostgreSQL, usamos **colunas relacionais estritas** para tudo que exige integridade referencial, `CHECK`, agregação matemática (`SUM`) ou filtro frequente em dashboard/relatórios, e reservamos **`JSONB`** para payloads semiestruturados ou variáveis por canal/banco:

| Onde usar Coluna Relacional (NÃO usar JSONB) | Onde vale a pena usar `JSONB` |
| :--- | :--- |
| `transactions`: `amount_cents`, `occurred_at`, `invoice_month`, `type`, `status`, `category_id`, `account_id` | `transactions.metadata`: payload bruto da origem (mensagem original do Telegram/WhatsApp, confiança da IA, linha crua do CSV/OFX para auditoria) |
| `accounts`, `categories`, `budgets`, `recurring_rules`, `installment_groups`, `savings_goals` (valores, datas, FKs) | `users.preferences`: preferências de UI/notificação (`theme`, `default_account_id`, `notify_budget_80pct`) sem precisar de migration por flag |
| `accounts.aliases` e `categories.keywords`: `TEXT[]` nativo (simples, tipado no `sqlc` e indexável com GIN) | `user_channels.metadata`: dados específicos do provedor (`username` no Telegram, `phone_e164`/`instance` no WhatsApp) |
| | `import_batches.column_mapping`: mapeamento de colunas CSV por banco (lembrar layout do Nubank/Inter/Itaú) |
| | `ai_usage_logs.details`: `tool_calls` executadas e latência em ms para debug/observabilidade |

---

## 2. Diagrama de Entidades

```mermaid
erDiagram
    users ||--o{ accounts : possui
    users ||--o{ categories : possui
    users ||--o{ user_channels : conecta
    users ||--o{ transactions : registra
    users ||--o{ installment_groups : parcela
    users ||--o{ recurring_rules : configura
    users ||--o{ budgets : define
    users ||--o{ savings_goals : reserva
    users ||--o{ import_batches : importa
    users ||--o{ ai_usage_logs : consome

    accounts ||--o{ transactions : movimenta
    accounts ||--o{ savings_movements : origina
    savings_goals ||--o{ savings_movements : acumula
    categories ||--o{ transactions : classifica
    installment_groups ||--o{ transactions : gera
    recurring_rules ||--o{ transactions : origina
    import_batches ||--o{ transactions : contem
    categories ||--o{ budgets : limita
```

---

## 3. Schema SQL Detalhado

### `users`
```sql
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
```

### `user_channels` e `channel_pairing_codes`
```sql
CREATE TABLE user_channels (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id     UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    channel     TEXT NOT NULL CHECK (channel IN ('telegram', 'whatsapp')),
    external_id TEXT NOT NULL,
    metadata    JSONB NOT NULL DEFAULT '{}'::jsonb, -- ex: {"username": "arthur", "chat_type": "private"}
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
```

### `accounts` (Contas, Cartões de Crédito e Vales VA/VR)
```sql
CREATE TABLE accounts (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id         UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name            TEXT NOT NULL, -- ex: "Nubank Crédito", "Conta Itaú", "Alelo Refeição", "Ticket Alimentação"
    type            TEXT NOT NULL CHECK (type IN ('checking', 'wallet', 'credit_card', 'benefit_card')),
    subtype         TEXT,          -- ex: "va", "vr" quando benefit_card
    initial_cents   BIGINT NOT NULL DEFAULT 0,
    closing_day     SMALLINT CHECK (closing_day BETWEEN 1 AND 31),
    due_day         SMALLINT CHECK (due_day BETWEEN 1 AND 31),
    aliases         TEXT[] NOT NULL DEFAULT '{}', -- ex: {"nubank", "roxinho"} para ajudar a IA
    is_archived     BOOLEAN NOT NULL DEFAULT false,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
```

### `categories`
```sql
CREATE TABLE categories (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id    UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name       TEXT NOT NULL,
    slug       TEXT NOT NULL,
    type       TEXT NOT NULL CHECK (type IN ('expense', 'income')),
    icon       TEXT NOT NULL DEFAULT 'tag',
    color      TEXT NOT NULL DEFAULT '#64748b',
    keywords   TEXT[] NOT NULL DEFAULT '{}', -- ex: {"ifood", "restaurante", "almoco"}
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (user_id, slug, type)
);
```

### `installment_groups` (Parcelamentos)
```sql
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
```

### `recurring_rules` (Salário, VA/VR e Despesas Fixas)
```sql
CREATE TABLE recurring_rules (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id       UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    account_id    UUID NOT NULL REFERENCES accounts(id) ON DELETE RESTRICT,
    category_id   UUID REFERENCES categories(id) ON DELETE SET NULL,
    type          TEXT NOT NULL CHECK (type IN ('income', 'expense')),
    description   TEXT NOT NULL, -- ex: "Salário", "Recarga Vale Alimentação"
    amount_cents  BIGINT NOT NULL CHECK (amount_cents > 0),
    schedule_type TEXT NOT NULL CHECK (schedule_type IN ('day_of_month', 'fifth_business_day')),
    day_of_month  SMALLINT CHECK (day_of_month BETWEEN 1 AND 31),
    next_run_date DATE NOT NULL,
    auto_confirm  BOOLEAN NOT NULL DEFAULT true,
    is_active     BOOLEAN NOT NULL DEFAULT true,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);
```

### `import_batches`
```sql
CREATE TABLE import_batches (
    id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id        UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    account_id     UUID NOT NULL REFERENCES accounts(id) ON DELETE RESTRICT,
    filename       TEXT NOT NULL,
    format         TEXT NOT NULL CHECK (format IN ('csv', 'ofx')),
    total_rows     INT NOT NULL DEFAULT 0,
    imported_rows  INT NOT NULL DEFAULT 0,
    skipped_dups   INT NOT NULL DEFAULT 0,
    column_mapping JSONB NOT NULL DEFAULT '{}'::jsonb, -- mapeamento CSV do banco
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);
```

### `transactions`
```sql
CREATE TABLE transactions (
    id                   UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id              UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    account_id           UUID NOT NULL REFERENCES accounts(id) ON DELETE RESTRICT,
    transfer_account_id  UUID REFERENCES accounts(id) ON DELETE RESTRICT, -- preenchido se type = 'transfer'
    category_id          UUID REFERENCES categories(id) ON DELETE SET NULL,
    installment_group_id UUID REFERENCES installment_groups(id) ON DELETE CASCADE,
    installment_number   SMALLINT,
    recurring_rule_id    UUID REFERENCES recurring_rules(id) ON DELETE SET NULL,
    import_batch_id      UUID REFERENCES import_batches(id) ON DELETE SET NULL,
    type                 TEXT NOT NULL CHECK (type IN ('expense', 'income', 'transfer')),
    is_reimbursement     BOOLEAN NOT NULL DEFAULT false, -- true quando receita é estorno/reembolso que abate gasto da categoria
    amount_cents         BIGINT NOT NULL CHECK (amount_cents > 0),
    description          TEXT NOT NULL,
    occurred_at          DATE NOT NULL,
    invoice_month        CHAR(7), -- 'YYYY-MM', preenchido para credit_card
    source               TEXT NOT NULL CHECK (source IN ('manual', 'telegram', 'whatsapp', 'import', 'recurring')),
    status               TEXT NOT NULL DEFAULT 'confirmed' CHECK (status IN ('confirmed', 'pending_review')),
    external_hash        TEXT,
    ai_confidence        NUMERIC(3,2),
    metadata             JSONB NOT NULL DEFAULT '{}'::jsonb, -- raw_input do chat, fitid/linha bruta do OFX/CSV
    created_at           TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_tx_user_date ON transactions (user_id, occurred_at DESC);
CREATE INDEX idx_tx_user_invoice ON transactions (user_id, invoice_month) WHERE invoice_month IS NOT NULL;
CREATE INDEX idx_tx_user_cat ON transactions (user_id, category_id, occurred_at);
CREATE UNIQUE INDEX idx_tx_external_hash ON transactions (user_id, account_id, external_hash) WHERE external_hash IS NOT NULL;
```

### `budgets`, `savings_goals` e `ai_usage_logs`
```sql
CREATE TABLE budgets (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id     UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    category_id UUID NOT NULL REFERENCES categories(id) ON DELETE CASCADE,
    month_ref   CHAR(7) NOT NULL, -- 'YYYY-MM'
    limit_cents BIGINT NOT NULL CHECK (limit_cents > 0),
    UNIQUE (user_id, category_id, month_ref)
);

CREATE TABLE savings_goals (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id       UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name          TEXT NOT NULL, -- ex: "Caixinha Nubank - Emergência", "Viagem"
    institution   TEXT,          -- ex: "Nubank", "Inter", "Tesouro Selic"
    target_cents  BIGINT CHECK (target_cents > 0), -- opcional
    current_cents BIGINT NOT NULL DEFAULT 0,
    target_date   DATE,
    aliases       TEXT[] NOT NULL DEFAULT '{}',    -- ex: {"caixinha", "emergencia"}
    is_archived   BOOLEAN NOT NULL DEFAULT false,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE savings_movements (
    id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id        UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    goal_id        UUID NOT NULL REFERENCES savings_goals(id) ON DELETE CASCADE,
    account_id     UUID REFERENCES accounts(id) ON DELETE SET NULL, -- conta de origem/destino
    transaction_id UUID REFERENCES transactions(id) ON DELETE SET NULL, -- transfer vinculada para abater/creditar saldo da conta sem duplicar despesa
    type           TEXT NOT NULL CHECK (type IN ('deposit', 'withdraw', 'yield')),
    amount_cents BIGINT NOT NULL CHECK (amount_cents > 0),
    description  TEXT NOT NULL,
    occurred_at  DATE NOT NULL,
    source       TEXT NOT NULL CHECK (source IN ('manual', 'telegram', 'whatsapp')),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE ai_usage_logs (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id       UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    feature       TEXT NOT NULL, -- 'chat_parse', 'chat_analytics', 'import_categorize'
    model         TEXT NOT NULL,
    input_tokens  INT NOT NULL DEFAULT 0,
    output_tokens INT NOT NULL DEFAULT 0,
    details       JSONB NOT NULL DEFAULT '{}'::jsonb, -- tool_calls, latency_ms
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);
```

---

## 4. Seed Inicial de Categorias Padrão (PT-BR)

Criado automaticamente ao cadastrar o usuário (editável posteriormente):

| Tipo | Slug | Nome | Keywords Iniciais (para match rápido) |
| :--- | :--- | :--- | :--- |
| `expense` | `alimentacao` | Alimentação (Mercado) | `mercado`, `supermercado`, `atacadao`, `assai`, `padaria`, `acougue`, `hortifruti` |
| `expense` | `restaurantes-delivery` | Restaurantes & Delivery | `ifood`, `rappi`, `restaurante`, `almoco`, `jantar`, `lanche`, `cafe`, `bar` |
| `expense` | `moradia` | Moradia & Contas | `aluguel`, `condominio`, `energia`, `luz`, `agua`, `gas`, `internet`, `claro`, `vivo` |
| `expense` | `transporte` | Transporte | `uber`, `99`, `combustivel`, `gasolina`, `posto`, `estacionamento`, `pedagio`, `metro` |
| `expense` | `saude` | Saúde & Bem-estar | `farmacia`, `drogasil`, `droga raia`, `consulta`, `exame`, `academia`, `plano de saude` |
| `expense` | `lazer-assinaturas` | Lazer & Assinaturas | `netflix`, `spotify`, `prime`, `youtube`, `cinema`, `ingresso`, `steam`, `jogo` |
| `expense` | `compras-vestuario` | Compras & Vestuário | `amazon`, `mercado livre`, `shopee`, `shein`, `roupa`, `tenis`, `eletronico` |
| `expense` | `educacao` | Educação | `curso`, `udemy`, `livro`, `faculdade`, `escola`, `mensalidade` |
| `expense` | `servicos-taxas` | Serviços & Taxas | `tarifa`, `anuidade`, `pet`, `veterinario`, `cabeleireiro`, `manutencao` |
| `expense` | `outros-despesas` | Outros (Despesas) | — |
| `income` | `salario` | Salário | `salario`, `pagamento`, `holerite`, `adiantamento` |
| `income` | `beneficios` | Vales & Benefícios (VA/VR) | `vale alimentacao`, `vale refeicao`, `alelo`, `sodexo`, `ticket`, `flash`, `caju` |
| `income` | `freelas-extras` | Freelas & Renda Extra | `freela`, `freelance`, `pix recebido`, `reembolso`, `venda` |
| `income` | `rendimentos` | Rendimentos | `rendimento`, `dividendos`, `juros`, `cdi`, `caixinha` |
| `income` | `outros-receitas` | Outras Receitas | — |
