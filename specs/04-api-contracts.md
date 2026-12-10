# 04 — Contratos de API REST — JFinance

## 1. Padrões Gerais
- **Base URL:** `/api`
- **Autenticação:** `Authorization: Bearer <jwt_token>` em todas as rotas privadas (`user_id` sempre extraído do token).
- **Formato de Erro Padrão:**
```json
{
  "error": {
    "code": "VALIDATION_ERROR",
    "message": "Descrição legível do erro"
  }
}
```
- **Valores Monetários:** sempre inteiros em centavos (`amount_cents: 4290` = R$ 42,90).

---

## 2. Autenticação (`/api/auth`)
- `POST /api/auth/setup` — Cria o primeiro usuário (bloqueado se já existir `>= MAX_USERS`).
- `POST /api/auth/login` — Retorna `{ token, expires_at, user }` (JWT com validade de 30 dias para uso pessoal contínuo).
- `GET /api/auth/me` — Dados do usuário autenticado, `preferences` e consumo de IA no mês.
- `PATCH /api/auth/preferences` — Atualiza `preferences` (`default_checking_account_id`, `default_credit_card_id`, `notify_budget_80pct`).

---

## 3. Contas, Cartões e Vales (`/api/accounts`)
- `GET /api/accounts` — Lista contas com saldo atual calculado (para `credit_card`, retorna também o valor da fatura aberta).
- `POST /api/accounts` — Cria conta (`checking`, `wallet`, `credit_card`, `benefit_card`).
  - Para `credit_card`: exige `closing_day` e `due_day`.
  - Para `benefit_card`: aceita `subtype` (`va` ou `vr`).
  - Aceita `aliases: ["nubank", "roxinho"]` para reconhecimento no chat.
- `PATCH /api/accounts/:id` — Atualiza nome, dia de fechamento/vencimento, aliases ou arquivamento.

---

## 4. Categorias (`/api/categories`)
- `GET /api/categories` — Lista categorias (`expense` e `income`) com `keywords`.
- `POST /api/categories` — Cria categoria customizada.
- `PATCH /api/categories/:id` / `DELETE /api/categories/:id`

---

## 5. Transações & Parcelamentos (`/api/transactions`, `/api/installments`)
- `GET /api/transactions`
  - Query params: `month=YYYY-MM`, `account_id`, `category_id`, `type`, `source`, `status`, `q` (busca textual), `invoice_month=YYYY-MM`.
- `POST /api/transactions` — Cria lançamento avulso (`expense`, `income`, `transfer`). Aceita `is_reimbursement: true` para estornos/reembolsos vinculados a uma categoria.
- `PATCH /api/transactions/:id` — Edita valor, categoria, conta, descrição, data ou confirma `pending_review`.
- `DELETE /api/transactions/:id` — Remove lançamento avulso.
- `POST /api/installments` — Cria compra parcelada e gera as `N` parcelas automaticamente:
  ```json
  {
    "account_id": "uuid",
    "category_id": "uuid",
    "description": "Notebook",
    "total_cents": 300000,
    "total_installments": 10,
    "first_occurred_at": "2026-12-10"
  }
  ```
- `GET /api/installments` — Lista grupos de parcelamento ativos e parcelas restantes.
- `POST /api/installments/:id/advance` — Antecipa/quita parcelas futuras selecionadas (ou ajusta valor quitado com desconto), preservando parcelas passadas.
- `DELETE /api/installments/:id` — Exclui o grupo e parcelas (ou `?future_only=true` para cancelar apenas parcelas futuras).

---

## 6. Rendas e Despesas Recorrentes (`/api/recurring`)
- `GET /api/recurring` — Lista regras recorrentes (Salário, VA, VR, aluguel, assinaturas).
- `POST /api/recurring` — Cria regra:
  ```json
  {
    "account_id": "uuid",
    "category_id": "uuid",
    "type": "income",
    "description": "Salário",
    "amount_cents": 650000,
    "schedule_type": "fifth_business_day",
    "auto_confirm": true
  }
  ```
- `PATCH /api/recurring/:id` — Pausa/ativa (`is_active`) ou ajusta valor.
- `DELETE /api/recurring/:id`

---

## 7. Dashboard, Orçamentos & Relatórios (`/api/dashboard`, `/api/budgets`, `/api/reports`)
- `GET /api/dashboard?month=YYYY-MM`
  - Retorna:
    - `liquid_balance_cents` (contas correntes + carteira)
    - `benefits_balance_cents` (soma de VA + VR)
    - `savings_total_cents` (soma de todas as reservas/caixinhas)
    - `monthly_income_cents`, `monthly_expense_cents`
    - `monthly_series`: últimos 6 meses (`month`, `income_cents`, `expense_cents`) para gráfico de evolução
    - `credit_cards`: lista com fatura atual e próxima fatura prevista (incluindo parcelas futuras)
    - `by_category`: gastos por categoria vs. orçamento (`limit_cents`)
    - `savings_goals`: resumo das caixinhas com percentual atingido
    - `pending_review_count`: quantidade de itens aguardando revisão
- `GET /api/budgets?month=YYYY-MM`
- `PUT /api/budgets` — Define ou atualiza teto mensal de uma categoria.
- `GET /api/reports/export?format=csv|json&start_date=YYYY-MM-DD&end_date=YYYY-MM-DD&account_id=&category_id=`
  - `format=csv`: gera download direto (`Content-Disposition: attachment`) com transações filtradas e totais por categoria.
  - `format=json`: retorna payload consolidado para o Web App renderizar o relatório imprimível / **PDF** limpo no navegador (`window.print()` com layout `@media print` dedicado).

---

## 8. Reservas & Caixinhas (`/api/savings`)
- `GET /api/savings` — Lista todas as caixinhas/metas de economia com saldo atual e percentual da meta.
- `POST /api/savings` — Cria caixinha (`name`, `institution`, `target_cents`, `target_date`, `aliases`).
- `PATCH /api/savings/:id` — Edita meta, nome ou arquiva.
- `POST /api/savings/:id/movements` — Registra `deposit` (aporte), `withdraw` (resgate) ou `yield` (rendimento), opcionalmente debitando/creditando a `account_id` vinculada.
- `GET /api/savings/:id/movements` — Histórico de movimentações da caixinha.

---

## 9. Importação CSV / OFX (`/api/imports`)
- `POST /api/imports/preview` — `multipart/form-data` (`file`, `account_id`).
  - Faz parsing determinístico em Go, detecta `external_hash` já existentes, marca prováveis duplicatas (±2 dias + mesmo `amount_cents`), aplica regras de `keywords` e chama Gemini em lote apenas para itens sem categoria.
  - Retorna array de pré-visualização com `is_duplicate`, `duplicate_match_id`, `suggested_category_id`, `confidence`.
- `POST /api/imports/confirm` — Recebe a lista revisada pelo usuário e grava o `import_batch` + transações confirmadas em transação SQL única.
- `GET /api/imports` — Histórico de lotes importados.

---

## 10. Canais de Mensageria & Webhooks (`/api/channels`, `/api/webhooks`)
- `GET /api/channels` — Lista canais vinculados (Telegram ativo, WhatsApp futuro).
- `POST /api/channels/pairing-code` — Gera código temporário (expira em 10 min) para vincular no bot: `{ "code": "849201", "command": "/vincular 849201" }`.
- `DELETE /api/channels/:id` — Desvincula canal.
- `POST /api/webhooks/telegram` — Endpoint público validado pelo header `X-Telegram-Bot-Api-Secret-Token`.
- `POST /api/webhooks/whatsapp` — *(Reservado para Fase 2)*.
