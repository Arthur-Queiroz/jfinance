# JFinance

Gestor financeiro pessoal estilo SaaS com **agentes de IA (Gemini API)**, **bot conversacional no Telegram**, **importação inteligente de extratos CSV/OFX**, controle de **parcelamentos**, **rendas recorrentes (5º dia útil / VA / VR)** e **Caixinhas & Metas**.

## Stack

- **Backend (`apps/api`):** Go + Gin + PostgreSQL 16 (`pgx/v5` + `goose` migrations embutidas) + Gemini API (`gemini-flash-latest`)
- **Frontend (`apps/web`):** React + Vite + TypeScript (`strict: true`) + Tailwind CSS + Recharts
- **Deploy:** `vps-infra` (`deployctl` + GHCR + Caddy + Cloudflare Tunnel) em `https://jfinance.devarthur.com.br`

## Desenvolvimento Local

```bash
cp .env.example .env
docker compose up --build
```

Acesse `http://localhost:3000`.
