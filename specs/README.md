# JFinance — Especificações do Projeto

**JFinance** é um gestor financeiro pessoal estilo SaaS com **agentes de IA (Gemini API)**, combinando:
- **App Web** para visualização, dashboard, gestão de contas/cartões/vales, parcelamentos, rendas recorrentes e importação inteligente de extratos **CSV/OFX**;
- **Agente Conversacional via Telegram (MVP)** — com arquitetura desacoplada para **WhatsApp na Fase 2** — para registrar gastos em linguagem informal e responder análises financeiras nichadas.

> **Escopo inicial:** Uso **single-user** (1 usuário dono da Gemini API Key). A modelagem já preserva `user_id` em todas as tabelas de negócio para habilitar múltiplos usuários e espaços compartilhados no futuro sem refatoração estrutural.

## Índice de Especificações

| Documento | Conteúdo |
| :--- | :--- |
| [01-prd.md](./01-prd.md) | Visão do produto, personas, requisitos funcionais, regras de negócio (parcelamentos, rendas recorrentes, VA/VR, Telegram, CSV/OFX) e features futuras |
| [02-architecture.md](./02-architecture.md) | Stack técnica, estrutura do monorepo (Go + React + Postgres), `ChannelAdapter` desacoplado e fluxos principais |
| [03-data-model.md](./03-data-model.md) | Schema PostgreSQL completo (`BIGINT` em centavos), relacionamentos, índices e estratégia de migrations (`goose`) |
| [04-api-contracts.md](./04-api-contracts.md) | Contratos REST, payloads JSON, códigos de erro e webhook do Telegram |
| [05-gemini-ai-specs.md](./05-gemini-ai-specs.md) | Arquitetura do agente Gemini (Structured Outputs + Tool Calling), categorização em lote de CSV/OFX e controle de uso/cotas |
| [06-design-ux.md](./06-design-ux.md) | Diretrizes de UI/UX dark-first, telas do Web App e fluxos interativos no Telegram |
| [07-infra-deploy.md](./07-infra-deploy.md) | Docker Compose, Caddy reverse proxy, variáveis de ambiente e deploy na VPS Hostinger |
| [08-roadmap.md](./08-roadmap.md) | Fases de entrega, critérios de aceite do MVP e backlog de evolução |
