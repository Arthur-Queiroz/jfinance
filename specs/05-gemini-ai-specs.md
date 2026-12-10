# 05 — Especificação de IA (Gemini API) — JFinance

## 1. Princípios de Design da IA

1. **Zero alucinação matemática:** o modelo **nunca** soma ou calcula totais por conta própria a partir de texto. Toda consulta analítica usa **Tool Calling** para executar queries SQL agregadas em Go.
2. **Contexto mínimo e barato:** em vez de enviar todo o histórico do usuário no prompt, enviamos apenas:
   - Lista compacta das **categorias** do usuário (`slug`, `name`, `type`).
   - Lista compacta das **contas/cartões/vales** (`id`, `name`, `type`, `aliases`).
   - Data atual (`YYYY-MM-DD`, fuso `America/Sao_Paulo`).
3. **Structured Outputs:** extrações de lançamentos e categorizações em lote usam `response_mime_type: "application/json"` com schema rígido.
4. **Controle de Cotas:** toda chamada verifica `daily_request_limit` e `monthly_token_limit` antes da execução e registra `input_tokens` / `output_tokens` em `ai_usage_logs`.

---

## 2. Agente Conversacional (Telegram / WhatsApp)

### 2.1. Roteamento via Function Calling (Tools)
O modelo recebe a mensagem do usuário e tem acesso às seguintes ferramentas declaradas em Go:

1. **`log_transaction`**: registra gasto, receita ou parcelamento.
   - Parâmetros:
     - `type`: `"expense" | "income"`
     - `amount_cents`: `integer` (se o usuário disser "45,90", enviar `4590`)
     - `description`: `string` curta e limpa (ex: `"Almoço no quilo"`)
     - `category_slug`: `string` (uma das categorias existentes)
     - `account_name_or_alias`: `string` (ex: `"vr"`, `"nubank"`, `"pix"`)
     - `occurred_at`: `string` (`YYYY-MM-DD`)
     - `installments`: `integer` (default `1`; se > 1, o backend aciona o fluxo de `installment_groups` considerando o valor informado como parcela ou total conforme `amount_is_total: boolean`)
     - `confidence`: `number` (`0.0` a `1.0`)
2. **`get_spending_summary`**: consulta total gasto/recebido por categoria, conta ou período.
   - Parâmetros: `start_date`, `end_date`, `category_slug` (opcional), `account_name` (opcional), `type` (`"expense" | "income"`).
3. **`get_budget_status`**: verifica quanto já foi gasto vs. o teto de uma categoria no mês.
   - Parâmetros: `month_ref` (`YYYY-MM`), `category_slug` (opcional).
4. **`get_account_balances`**: consulta saldo atual das contas, saldo de VA/VR ou valor da fatura aberta/próxima do cartão.
   - Parâmetros: `account_type` (opcional).
5. **`search_transactions`**: busca lançamentos específicos (ex: *"qual foi meu maior gasto da semana?"* ou *"quanto paguei na última compra na Amazon?"*).
   - Parâmetros: `start_date`, `end_date`, `query`, `order_by` (`"date_desc" | "amount_desc"`), `limit`.
6. **`manage_savings_goal`**: registra aporte ou resgate em uma caixinha/reserva (ex: *"guardei 500 na caixinha de emergência"*) ou consulta o progresso das metas de economia.
   - Parâmetros: `action` (`"deposit" | "withdraw" | "status"`), `goal_name_or_alias`, `amount_cents` (quando aporte/resgate), `source_account_alias` (opcional).

### 2.2. Regras de Comportamento no Chat
- **Múltiplos itens na mesma mensagem:** o agente suporta **múltiplas tool calls** no mesmo turno (ex: *"almoço 35 no vr e uber 18 no pix"* registra ambos e retorna resumo numerado com botão `[🗑️ Desfazer tudo]` / `[✅ Ok]`).
- **Conta ambígua (ex: múltiplos cartões):**
  - Se o usuário mencionar apenas *"no crédito"* ou *"no pix"* sem especificar o banco, o backend tenta usar `default_credit_card_id` / `default_checking_account_id` de `users.preferences`.
  - Se não houver conta padrão configurada e existir mais de uma conta compatível, salva como `pending_review` (ou não grava ainda) e responde com botões inline para escolha rápida (ex: `[Nubank] [Itaú]`).
- **Reembolsos no chat:** frases como *"meu amigo me mandou 50 do almoço no pix"* marcam `type = "income"`, `is_reimbursement = true` e categoria `restaurantes-delivery`.
- **Ambiguidade de valor:** se o usuário enviar *"paguei a internet"* sem valor, o modelo **não** chama `log_transaction`; responde perguntando qual foi o valor.
- **Confiança baixa (`confidence < 0.70`):** o lançamento é salvo com `status = 'pending_review'` e o bot avisa na resposta que marcou para revisão.
- **Botões Inline (Telegram):** todo lançamento criado via chat retorna com:
  - `[✅ Ok]` (confirma e remove os botões)
  - `[✏️ Categoria]` (abre lista rápida das top 6 categorias)
  - `[🗑️ Desfazer]` (deleta a transação ou grupo de parcelas recém-criado)

---

## 3. Agente Categorizador em Lote (Importação CSV / OFX)

Para economizar tokens durante a importação de extratos:
1. O backend filtra primeiro as transações que já deram match em `categories.keywords` (custo zero de IA).
2. Apenas as linhas restantes (em lotes de até **40 itens por chamada**) são enviadas ao Gemini:
   - **Input:** `[{ "index": 0, "description": "PG *UBER TRIP", "amount_cents": 2490 }]` + lista de `category_slug` válidos.
   - **Output (JSON Array):** `[{ "index": 0, "category_slug": "transporte", "clean_description": "Uber", "confidence": 0.95 }]`.
3. O usuário revisa tudo na tela antes de confirmar a gravação no banco.
