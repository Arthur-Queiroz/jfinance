# 02 — Arquitetura do Sistema — JFinance

## 1. Stack Tecnológica

| Camada | Tecnologia | Observação |
| :--- | :--- | :--- |
| **Backend** | **Go + Gin** | API REST, webhooks do bot, parser CSV/OFX, jobs de recorrência |
| **Banco de Dados** | **PostgreSQL 16** | `pgx/v5` + queries tipadas com `sqlc` + migrations `goose` |
| **IA** | **Google Gemini API** | Structured Outputs (JSON) + Function Calling (Tool Calling) |
| **Mensageria (MVP)** | **Telegram Bot API** | Webhook HTTPS com secret token |
| **Mensageria (Fase 2)** | **WhatsApp Adapter** | Evolution API ou Meta Cloud API sobre a mesma interface Go |
| **Frontend** | **React + Vite + TypeScript** | Tailwind CSS, `strict: true`, gráficos leves (Recharts ou SVG) |
| **Infraestrutura** | **Docker Compose + Caddy** | VPS Hostinger com HTTPS automático |

---

## 2. Estrutura do Monorepo

```text
jfinance/
├── apps/
│   ├── api/
│   │   ├── cmd/server/main.go
│   │   ├── internal/
│   │   │   ├── config/          # Env vars (GEMINI_API_KEY, JWT_SECRET, TELEGRAM_BOT_TOKEN...)
│   │   │   ├── db/
│   │   │   │   ├── queries/     # Queries SQL para sqlc
│   │   │   │   └── sqlc/        # Código Go gerado
│   │   │   ├── auth/            # Login JWT + middleware
│   │   │   ├── account/         # Contas, cartões de crédito e vales (VA/VR)
│   │   │   ├── category/        # Categorias e regras de palavras-chave
│   │   │   ├── transaction/     # Lançamentos, parcelamentos e faturas
│   │   │   ├── recurring/       # Motor de rendas/despesas recorrentes (salário, VA/VR)
│   │   │   ├── savings/         # Caixinhas, reservas e metas de economia
│   │   │   ├── report/          # Exportação de relatórios (CSV / PDF)
│   │   │   ├── importer/        # Parser CSV/OFX + motor de deduplicação
│   │   │   ├── budget/          # Orçamentos mensais
│   │   │   ├── messaging/       # Interface ChannelAdapter + TelegramAdapter (+ WhatsApp futuro)
│   │   │   └── ai/              # Orquestrador Gemini (Parser, Analytics Tools, Batch Categorizer)
│   │   ├── migrations/          # Migrations SQL explícitas (goose)
│   │   └── Dockerfile
│   └── web/
│       ├── src/
│       │   ├── lib/api.ts       # Cliente HTTP centralizado
│       │   ├── pages/           # Dashboard, Transactions, Installments, Imports, Settings
│       │   └── components/
│       └── Dockerfile
├── specs/
├── docker-compose.yml
└── Caddyfile
```

---

## 3. Arquitetura Desacoplada de Mensageria

O ponto central para suportar **Telegram agora** e **WhatsApp depois** sem duplicar lógica de IA é a abstração `ChannelAdapter`:

```go
// internal/messaging/adapter.go
type ChannelType string

const (
    ChannelTelegram ChannelType = "telegram"
    ChannelWhatsApp ChannelType = "whatsapp"
)

type IncomingMessage struct {
    Channel        ChannelType
    ExternalUserID string // chat_id no Telegram, telefone no WhatsApp
    MessageID      string
    Text           string
    CallbackData   string // cliques em botões inline (ex: "undo:tx_123")
}

type ActionButton struct {
    Label        string
    CallbackData string
}

type OutgoingMessage struct {
    Text    string
    Buttons []ActionButton
}

type ChannelAdapter interface {
    ParseWebhook(r *http.Request) (*IncomingMessage, error)
    SendMessage(ctx context.Context, externalUserID string, msg OutgoingMessage) error
    AnswerCallback(ctx context.Context, callbackID string, text string) error
}
```

### Fluxo de Mensagem Recebida
1. `POST /api/webhooks/telegram` recebe o update e delega ao `TelegramAdapter.ParseWebhook`.
2. O `MessagingService` busca em `user_channels` qual `user_id` corresponde ao `(channel, external_user_id)`.
   - Se não existir e a mensagem for `/vincular <codigo>`, valida o código temporário gerado no Web App e cria o vínculo.
   - Se não existir e não for comando de vínculo, responde instruindo a conectar a conta no Web App.
3. O `MessagingService` verifica se é um `CallbackData` (ex: clicar em **Desfazer** ou **Trocar Categoria**) ou texto livre.
4. Para texto livre, encaminha para `ai.AgentService.HandleMessage(ctx, userID, text)`.
5. O `AgentService` executa a ação (lançamento ou consulta analítica) e devolve um `OutgoingMessage` que o adapter envia no canal de origem.

---

## 4. Fluxo de Recorrências e Parcelamentos

### Motor de Recorrência (`internal/recurring`)
- Roda via **ticker diário** no fuso `America/Sao_Paulo` (e verificação sob demanda ao abrir o dashboard) verificando `recurring_rules` ativas cuja `next_run_date <= hoje`.
- Suporta:
  - Dia fixo do mês (ex: todo dia `05` ou `15`, ajustando para último dia útil em meses curtos como fevereiro).
  - **5º dia útil** (útil para salário no Brasil, considerando fins de semana e tabela de feriados nacionais brasileiros em Go).
- Ao disparar, cria a transação (ex: crédito de Salário na Conta Corrente ou recarga de VA/VR no `benefit_card`) e atualiza `next_run_date` para o mês seguinte.
- **Edição de regra:** alterar valor ou dia em `recurring_rules` afeta **apenas execuções futuras**, preservando o histórico passado intacto.

### Cálculo de Fatura de Cartão, Pagamento e Parcelamentos
- Cada conta `credit_card` possui `closing_day` e `due_day`.
- Ao lançar uma compra na data `occurred_at`:
  - Se `day(occurred_at) < closing_day`: entra na fatura do mês corrente (`invoice_month = YYYY-MM`).
  - Se `day(occurred_at) >= closing_day`: entra na fatura do mês seguinte.
- **Pagamento da fatura:** registrado como `type = 'transfer'` (`account_id = Conta Corrente`, `transfer_account_id = Cartão`), evitando dupla contagem nas despesas.
- **Antecipação de parcelas:** permite quitar/ajustar parcelas futuras (`occurred_at > hoje` ou `invoice_month` futuro) mantendo as parcelas já pagas intactas no histórico.
- Para compras parceladas (`N` parcelas):
  - Parcela `1` entra na `invoice_month` calculada; parcelas `2..N` incrementam `+1` mês sucessivamente.
  - Se o valor total não for divisível exatamente por `N`, o resto em centavos é somado na 1ª parcela (ex: R$ 100,00 em 3x = R$ 33,34 + R$ 33,33 + R$ 33,33).
