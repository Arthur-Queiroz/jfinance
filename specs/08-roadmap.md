# 08 — Roadmap de Implementação — JFinance

## Fase 1 — Fundação & Core Financeiro (Web)
- [ ] Inicializar monorepo (`apps/api` em Go + Gin + `pgx/v5` + `sqlc` + `goose`; `apps/web` em React + Vite + Tailwind).
- [ ] Implementar migrations iniciais (`users`, `accounts`, `categories`, `installment_groups`, `recurring_rules`, `transactions`, `budgets`, `savings_goals`, `savings_movements`, `user_channels`, `import_batches`, `ai_usage_logs`).
- [ ] Implementar autenticação JWT (`/api/auth/setup`, `/api/auth/login`) com `MAX_USERS=1` e **seed automático de categorias padrão (PT-BR)**.
- [ ] CRUD de Contas (Corrente, Carteira, Cartão de Crédito com fechamento/vencimento, Vale Alimentação/Refeição `benefit_card`).
- [ ] CRUD de **Reservas / Caixinhas** (`savings_goals` + aportes/resgates).
- [ ] CRUD de Transações + motor de **Parcelamentos** + motor de **Recorrências** (Salário, VA/VR, despesas fixas).
- [ ] Dashboard analítico (gráficos de 6 meses, categorias, orçamentos, caixinhas) separando Saldo Líquido, Saldo VA/VR, Reservas e Faturas.

**Critério de Aceite Fase 1:** Conseguir cadastrar contas/vales, criar uma caixinha com meta, configurar salário e VA/VR recorrentes, lançar uma compra parcelada no cartão e ver o impacto correto no dashboard e faturas futuras.

---

## Fase 2 — Agente Conversacional no Telegram + IA
- [ ] Implementar interface `ChannelAdapter` e `TelegramAdapter` (webhook + envio de mensagens + inline callbacks).
- [ ] Fluxo de pareamento seguro Web → Telegram (`/vincular <codigo>`).
- [ ] Integrar Gemini API (`ai` package) com controle de cotas (`ai_usage_logs`).
- [ ] Tool Calling para `log_transaction` (incluindo parcelamento via chat), `manage_savings_goal` (aportes/resgates em caixinhas) e consultas analíticas (`get_spending_summary`, `get_budget_status`, `get_account_balances`, `search_transactions`).
- [ ] Botões inline no Telegram: `[✅ Ok]`, `[✏️ Categoria]`, `[🗑️ Desfazer]`.

**Critério de Aceite Fase 2:** Mandar *"almoço 35 no vr"*, *"tênis 4x de 120 no nubank"* e *"quanto gastei com alimentação esse mês?"* no Telegram e ver tudo refletido com precisão no Web App.

---

## Fase 3 — Importação Inteligente CSV / OFX
- [ ] Parser determinístico de arquivos `.ofx` e `.csv` em Go.
- [ ] Motor de deduplicação (`external_hash` + heurística ±2 dias / mesmo valor contra lançamentos do chat).
- [ ] Categorizador em lote via `keywords` + Gemini Structured Outputs.
- [ ] Tela de revisão e confirmação em lote no Web App.

**Critério de Aceite Fase 3:** Subir um extrato CSV/OFX real do banco, detectar automaticamente gastos já lançados pelo Telegram e importar os novos já categorizados.

---

## Fase 4 — Orçamentos, Relatórios & Deploy
- [ ] Tela e endpoints de Orçamentos mensais por categoria.
- [ ] Exportação de relatórios filtrados em **CSV** e **PDF** (`/api/reports/export`) na interface Web.
- [ ] Deploy completo na VPS Hostinger via Docker Compose + Caddy (`https://...` para webhook do Telegram).

---

## Backlog de Features Futuras (Pós-MVP)
- **WhatsApp Adapter:** implementar `WhatsAppAdapter` (Evolution API ou Meta Cloud API) sobre a interface `ChannelAdapter` existente.
- **Multi-usuário & Espaços Compartilhados:** liberar `MAX_USERS > 1`, criação de usuários/cotas pelo admin e carteiras compartilhadas (casal/família).
- **Multimodal no Chat:** transcrição de áudio e leitura de foto de cupom fiscal / comprovante Pix via Gemini.
- **Alertas Proativos:** avisos automáticos no bot ao atingir 80% do orçamento ou próximo ao vencimento da fatura.
