# 06 — Design & Experiência do Usuário (UX) — JFinance

## 1. Diretrizes Visuais (Web App)
- **Tema Dark-First:** fundo escuro de alto contraste (`#09090b` / `#18181b`), acentos em **Esmeralda** (receitas/saldo positivo), **Âmbar** (alertas de orçamento/revisão) e **Rosa/Coral** (despesas/faturas).
- **Layout SaaS Responsivo:**
  - Desktop: Sidebar fixa à esquerda (`Dashboard`, `Extrato`, `Caixinhas & Metas`, `Parcelamentos`, `Recorrências`, `Importar CSV/OFX`, `Configurações`) + área principal.
  - Mobile: Bottom navigation bar com acesso rápido às 4 principais telas + botão flutuante `+ Lançar`.
- **Clareza Financeira:**
  - Nunca misturar saldo em dinheiro com saldo de **Vale Alimentação/Refeição** nem com **Reservas/Caixinhas**; exibir cards dedicados para **Saldo Líquido**, **Benefícios (VA/VR)**, **Total em Caixinhas** e **Fatura Atual**.

---

## 2. Telas Principais do Web App

1. **Dashboard (`/`)**
   - Seletor de mês (`< Dezembro 2026 >`) + botão rápido `Exportar Relatório (CSV / PDF)`.
   - Cards de resumo: Saldo Líquido, Saldo VA/VR, Total em Caixinhas, Receitas vs. Despesas do mês, Fatura atual & prevista.
   - Banner discreto caso existam transações `pending_review` vindas do bot/importação.
   - Gráficos: evolução Receitas vs. Despesas (últimos 6 meses), distribuição de despesas por categoria, barras de progresso dos orçamentos e progresso das Caixinhas.
2. **Extrato & Lançamentos (`/transactions`)**
   - Filtros por mês, conta, categoria, origem (`Telegram`, `Importação`, `Manual`, `Recorrente`) e busca.
   - Botão **Exportar CSV / PDF** respeitando os filtros ativos na tela.
   - Edição inline rápida de categoria e confirmação de itens pendentes.
3. **Caixinhas & Metas (`/savings`)**
   - Cards visuais por reserva (ex: *Caixinha Nubank - Emergência*, *Viagem*) com barra de progresso até a meta, botões rápidos de `+ Aportar` / `- Resgatar` e histórico de rendimentos/movimentações.
4. **Parcelamentos & Faturas (`/installments`)**
   - Visão de compras parceladas ativas (`3/10`, valor da parcela, quanto falta quitar) e projeção de faturas dos próximos 6 meses.
4. **Recorrências & Rendas (`/recurring`)**
   - Cadastro de Salário, recargas mensais de VA/VR e despesas fixas com status ativo/pausado e próxima data de execução.
5. **Importador CSV / OFX (`/imports`)**
   - Dropzone de arquivo + seleção da conta de destino.
   - Tabela de pré-visualização destacando em **Âmbar** possíveis duplicatas já lançadas via Telegram, com checkbox para ignorar ou importar e seletor de categoria já pré-preenchido pela IA.
6. **Configurações & Conexões (`/settings`)**
   - Gestão de contas/cartões/vales (incluindo `aliases` para o bot reconhecer).
   - Gestão de categorias e `keywords`.
   - **Card Telegram:** botão *"Gerar código de vínculo"* que exibe `/vincular 849201` com contagem regressiva de 10 minutos e status `Conectado`.

---

## 3. Experiência Conversacional no Telegram

- **Respostas curtas e escaneáveis:**
  ```text
  ✅ Gasto registrado!
  💸 R$ 38,50 — Almoço no quilo
  🏷️ Alimentação | 💳 Alelo VR
  📅 10/12/2026
  ```
  Seguido dos botões inline: `[✅ Ok]` `[✏️ Categoria]` `[🗑️ Desfazer]`.
- **Consultas analíticas:**
  ```text
  📊 Alimentação em Dezembro/2026:
  • Total gasto: R$ 642,80 (14 lançamentos)
  • Orçamento: R$ 800,00 (80,3% usado)
  • Restante: R$ 157,20
  ```
