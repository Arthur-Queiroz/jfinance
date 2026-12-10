# 01 — PRD (Product Requirements Document) — JFinance

## 1. Problema e Objetivo

Sem acesso gratuito/viável ao Open Finance, o controle financeiro pessoal costuma falhar por dois motivos:
1. **Atrito no registro diário:** abrir um app ou planilha a cada gasto pequeno leva ao abandono.
2. **Conciliação manual pesada:** baixar extratos bancários no fim do mês e categorizar dezenas de linhas manualmente consome tempo.

**Objetivo do JFinance:** eliminar o atrito diário com um **agente de IA no Telegram** (linguagem natural) e automatizar a conciliação mensal com um **importador inteligente de CSV/OFX**, consolidando tudo em um **Web App SaaS** com visão real de saldo, faturas, parcelamentos, rendas recorrentes e vales (VA/VR).

---

## 2. Escopo de Usuários

- **MVP (Fase Atual):** **Single-user** (`MAX_USERS=1` por padrão). O sistema possui autenticação JWT para proteger o acesso web e um único usuário proprietário utilizando sua própria `GEMINI_API_KEY`.
- **Evolução Futura:** Suporte a múltiplos usuários (`MAX_USERS` configurável), gestão por admin, cotas individuais de IA e carteiras/espaços compartilhados (ex: casal/família). Todas as tabelas já carregam `user_id` para viabilizar essa expansão.

---

## 3. Requisitos Funcionais (MVP)

### RF-01 — Contas, Cartões e Vales (VA/VR)
O usuário pode cadastrar e gerenciar diferentes meios financeiros:
- **Conta Corrente / Carteira (`checking`, `wallet`):** saldo movimentado por receitas, despesas e transferências.
- **Cartão de Crédito (`credit_card`):** possui `closing_day` (dia de fechamento) e `due_day` (dia de vencimento). Gastos no crédito são alocados automaticamente na fatura da competência correta.
- **Cartão de Benefícios (`benefit_card`):** dedicado a **Vale Alimentação (VA)** e **Vale Refeição (VR)**. Funciona como saldo pré-pago separado da conta bancária principal, evitando distorcer o saldo líquido em dinheiro.

### RF-02 — Rendas e Benefícios Recorrentes
O usuário pode configurar regras recorrentes mensais (`recurring_rules`):
- **Salário / Renda fixa:** valor, conta de destino, dia do mês (ou regra de *5º dia útil* / dia fixo) e opção de lançamento automático ou pendente de confirmação.
- **Recarga de Vales (VA / VR):** crédito recorrente mensal direto na conta `benefit_card` correspondente.
- **Despesas fixas:** aluguel, internet, assinaturas (alocadas automaticamente todo mês).

### RF-03 — Lançamentos e Controle de Parcelamentos
- O usuário pode registrar **Despesas**, **Receitas** e **Transferências** (ex: pagamento da fatura do cartão ou transferência entre contas).
- **Parcelamento:** ao informar uma compra parcelada (manualmente ou via chat, ex: *"notebook 10x de 300 no nubank"*):
  - O sistema cria um `installment_group` com o valor total, quantidade de parcelas (`total_installments`) e data inicial.
  - Gera automaticamente as `N` transações mensais (`installment_number` 1..N) nas competências futuras (respeitando o `closing_day` se for cartão de crédito).
  - Permite visualizar o comprometimento futuro das parcelas nos próximos meses e cancelar/editar o grupo inteiro ou parcelas pendentes.

### RF-04 — Agente Conversacional no Telegram (MVP)
O usuário conecta sua conta web ao bot do Telegram via **código de pareamento único**:
1. **Registro em linguagem informal:**
   - Ex: *"almoço 38,50 no vr"*, *"uber 19 reais pix"*, *"tênis 4x de 125 no nubank"*.
   - A IA extrai: valor (em centavos), descrição, categoria, conta/meio (ex: VR, Nubank, Pix), data (default hoje, suportando *"ontem"*, *"sexta"*), tipo e parcelamento.
   - O bot responde imediatamente com um resumo estruturado e botões inline: `[✅ Confirmar]` `[✏️ Trocar Categoria]` `[🗑️ Desfazer]`.
2. **Consultas analíticas nichadas:**
   - Ex: *"quanto já gastei com alimentação esse mês?"*, *"qual foi meu maior gasto da semana?"*, *"quanto ainda tenho de VR?"*, *"quanto já tenho comprometido de fatura pro mês que vem?"*.
   - As contas matemáticas são executadas em SQL/Go via **Tool Calling** (zero cálculo inventado pelo LLM).

### RF-05 — Importação Inteligente de Extratos (CSV / OFX)
Alternativa gratuita ao Open Finance:
- Upload de arquivos `.ofx` ou `.csv` no Web App vinculados a uma conta específica.
- **Detecção de duplicatas:**
  - `external_hash` impede reimportar a mesma linha do extrato.
  - Comparação heurística (mesmo valor em centavos + janela de ±2 dias) sinaliza transações que provavelmente já foram lançadas via Telegram/manual, evitando contagem dupla.
- **Categorização assistida:** regras determinísticas por palavra-chave (ex: `IFOOD` → *Alimentação*) rodam primeiro; apenas itens inéditos vão em lote para o Gemini sugerir categoria antes da confirmação do usuário.

### RF-06 — Orçamentos (Metas por Categoria)
- Definição de teto mensal por categoria (ex: R$ 800,00 em *Restaurantes & Delivery*).
- Exibição de barra de progresso no Dashboard e consulta pelo Telegram.

### RF-07 — Reservas, Caixinhas e Metas de Economia
- Criação de **Caixinhas / Reservas** (ex: *Caixinha Nubank — Reserva de Emergência*, *Viagem 2027*, *Troca de PC*), com:
  - Valor alvo opcional (`target_cents`) e data-alvo opcional (`target_date`).
  - **Aportes e Resgates:** registrar transferência entre Conta Corrente e Caixinha (ou aporte direto via Telegram, ex: *"guardei 500 na caixinha de emergência"*).
  - Acompanhamento de progresso (%) e saldo total reservado, **separado do saldo líquido disponível para gastos do mês**.

### RF-08 — Exportação de Relatórios & Visualização no Dashboard
- **Dashboard Analítico:** evolução mensal (receitas vs. despesas dos últimos 6 meses), distribuição por categoria, progresso de orçamentos, faturas e metas/caixinhas.
- **Exportação de Relatórios:** na interface Web, permitir exportar o extrato/resumo filtrado (por período, conta, categoria ou origem) em **CSV** (planilhas) e **PDF** (relatório consolidado).

### RF-09 — Categorias Padrão Pré-configuradas
- Ao inicializar a conta do usuário, o sistema cria automaticamente um conjunto padrão de categorias de Despesa e Receita com palavras-chave (`keywords`) em PT-BR para uso imediato tanto no chat quanto na importação de extratos (editáveis pelo usuário).

---

## 4. Regras de Negócio Invariantes

1. **Precisão monetária:** nenhum cálculo financeiro usa `float`. Todo valor é armazenado e trafegado em **centavos (`int64` / `BIGINT`)**.
2. **Separação de saldos:** o Dashboard principal separa claramente **Saldo Líquido (Conta/Carteira)**, **Saldo de Vales (VA/VR)**, **Total em Reservas/Caixinhas** e **Fatura Atual do Cartão**.
3. **Sem dupla contagem (Transferências, Faturas e Caixinhas):**
   - Pagamento de fatura de cartão de crédito e aportes/resgates em Caixinhas vinculados a uma conta são registrados como **`transfer`** (movimentam o saldo das contas envolvidas, mas **nunca** entram como despesa ou receita mensal).
4. **Reembolsos e Estornos (`is_reimbursement`):**
   - Reembolsos (ex: dividir conta no Pix ou estorno de compra) são marcados com `is_reimbursement = true` e vinculados à categoria da despesa original, abatendo o **gasto líquido** daquela categoria no Dashboard sem inflar a renda do mês.
5. **Fuso horário e Dias Úteis:**
   - Datas relativas (*"hoje"*, *"ontem"*) no chat e no motor de recorrência sempre usam o fuso **`America/Sao_Paulo`** (nunca UTC puro).
   - O cálculo de *5º dia útil* considera fins de semana e feriados nacionais brasileiros fixos/móveis.
6. **Isolamento de canal:** o núcleo do agente não depende de APIs específicas do Telegram; toda comunicação passa por uma interface `ChannelAdapter`.
7. **Segurança de dados financeiros:** o LLM nunca executa SQL livre no banco. Consultas analíticas usam exclusivamente funções tipadas em Go filtradas pelo `user_id` autenticado.

---

## 5. Features Futuras (Pós-MVP)

- **WhatsApp Adapter:** plugar WhatsApp (via Evolution API ou Meta Cloud API) na mesma interface `ChannelAdapter`.
- **Multi-usuário & Espaços Compartilhados:** liberar `MAX_USERS > 1`, painel admin de usuários/cotas e carteiras compartilhadas entre familiares/casal.
- **Entrada multimodal no chat:** envio de áudio (transcrição) e foto de cupom fiscal / comprovante Pix (visão computacional via Gemini).
- **Alertas proativos:** bot avisar no Telegram quando atingir 80% de um orçamento ou na véspera do vencimento da fatura.
