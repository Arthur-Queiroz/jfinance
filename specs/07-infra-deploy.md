# 07 — Infraestrutura & Deploy — JFinance

## 1. Ambiente de Execução
- **Hospedagem:** VPS Hostinger (Docker + Docker Compose + Caddy como reverse proxy com HTTPS automático).
- **Domínio sugerido:** `jfinance.devarthur.com.br` (ou subdomínio equivalente apontando para o IP da VPS).
- **HTTPS obrigatório:** a Telegram Bot API exige webhook em URL HTTPS pública válida.

---

## 2. Serviços no `docker-compose.yml`

1. **`postgres`**: PostgreSQL 16-alpine com volume persistente (`jfinance_pgdata`) e healthcheck.
2. **`api`**: container Go compilado (multi-stage build), executando migrations `goose` na inicialização e expondo a porta interna `:8080`.
3. **`web`**: build estático React/Vite servido via Nginx leve (ou embutido/servido pelo Caddy), fazendo proxy de `/api/*` para `api:8080`.
4. **Caddy (host/rede compartilhada):** roteia `jfinance.devarthur.com.br` para o frontend e `/api/*` para a API Go com TLS automático.

---

## 3. Variáveis de Ambiente (`.env`)

```env
# Banco de Dados
DATABASE_URL=postgres://jfinance:senha@postgres:5432/jfinance?sslmode=disable

# Segurança & Limites
JWT_SECRET=chave_secreta_longa_aleatoria
MAX_USERS=1
TZ=America/Sao_Paulo

# Gemini AI
GEMINI_API_KEY=sua_chave_gemini
GEMINI_MODEL=gemini-2.5-flash

# Telegram Bot (MVP)
TELEGRAM_BOT_TOKEN=seu_token_do_botfather
TELEGRAM_WEBHOOK_SECRET=segredo_aleatorio_webhook
PUBLIC_BASE_URL=https://jfinance.devarthur.com.br
```

> [!IMPORTANT]
> Nunca commitar `.env` com segredos reais no repositório. Manter `.env.example` documentado e configurar o `.env` diretamente na VPS.
