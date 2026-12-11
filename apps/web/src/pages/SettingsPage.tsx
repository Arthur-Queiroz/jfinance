import { useEffect, useState } from 'react';
import { useOutletContext } from 'react-router-dom';
import { Bot, CheckCircle2, Pencil, Plus, Trash2, Sparkles } from 'lucide-react';
import { Account, AIUsageSummary, api, Budget, Category, User, UserChannel } from '../lib/api';
import { currentYYYYMM, formatBRL, parseBRLToCents } from '../lib/format';

export function SettingsPage() {
  const { refreshKey, triggerRefresh } = useOutletContext<{ refreshKey: number; triggerRefresh: () => void }>();
  const [user, setUser] = useState<User | null>(null);
  const [aiUsage, setAiUsage] = useState<AIUsageSummary | null>(null);
  const [accounts, setAccounts] = useState<Account[]>([]);
  const [categories, setCategories] = useState<Category[]>([]);
  const [budgets, setBudgets] = useState<Budget[]>([]);
  const [channels, setChannels] = useState<UserChannel[]>([]);

  // New Account form
  const [accName, setAccName] = useState('');
  const [accType, setAccType] = useState<Account['type']>('checking');
  const [accSubtype, setAccSubtype] = useState('vr');
  const [accInitial, setAccInitial] = useState('');
  const [accClosing, setAccClosing] = useState('10');
  const [accDue, setAccDue] = useState('17');
  const [accAliases, setAccAliases] = useState('');
  const [creatingAcc, setCreatingAcc] = useState(false);

  // New Category form
  const [catName, setCatName] = useState('');
  const [catType, setCatType] = useState<'expense' | 'income'>('expense');
  const [catKeywords, setCatKeywords] = useState('');

  // Budget form
  const [budgetCatId, setBudgetCatId] = useState('');
  const [budgetLimit, setBudgetLimit] = useState('');
  const month = currentYYYYMM();

  // Edit Account modal
  const [editingAcc, setEditingAcc] = useState<Account | null>(null);
  const [editAccName, setEditAccName] = useState('');
  const [editAccAliases, setEditAccAliases] = useState('');
  const [editAccClosing, setEditAccClosing] = useState('');
  const [editAccDue, setEditAccDue] = useState('');

  // Edit Category modal
  const [editingCat, setEditingCat] = useState<Category | null>(null);
  const [editCatName, setEditCatName] = useState('');
  const [editCatKeywords, setEditCatKeywords] = useState('');

  // Telegram pairing
  const [pairing, setPairing] = useState<{ code: string; command: string; expires_at: string } | null>(null);

  useEffect(() => {
    Promise.all([
      api.me(),
      api.listAccounts(),
      api.listCategories(),
      api.listBudgets(month),
      api.listChannels(),
    ]).then(([me, a, c, b, ch]) => {
      setUser(me.user);
      setAiUsage(me.ai_usage);
      setAccounts(a.accounts);
      setCategories(c.categories);
      setBudgets(b.budgets);
      setChannels(ch.channels);
      const firstExp = c.categories.find((x) => x.type === 'expense');
      if (firstExp && !budgetCatId) setBudgetCatId(firstExp.id);
    });
  }, [refreshKey]);

  async function handleCreateAccount(e: React.FormEvent) {
    e.preventDefault();
    if (creatingAcc) return;
    setCreatingAcc(true);
    try {
      await api.createAccount({
        name: accName,
        type: accType,
        subtype: accType === 'benefit_card' ? accSubtype : null,
        initial_cents: parseBRLToCents(accInitial),
        closing_day: accType === 'credit_card' ? Number(accClosing) : null,
        due_day: accType === 'credit_card' ? Number(accDue) : null,
        aliases: accAliases
          .split(',')
          .map((s) => s.trim())
          .filter(Boolean),
      });
      setAccName('');
      setAccInitial('');
      setAccAliases('');
      triggerRefresh();
    } finally {
      setCreatingAcc(false);
    }
  }

  async function handleArchiveAccount(a: Account) {
    if (!confirm(`Arquivar/remover a conta "${a.name}"?`)) return;
    await api.updateAccount(a.id, { is_archived: true });
    triggerRefresh();
  }

  function startEditAccount(a: Account) {
    setEditingAcc(a);
    setEditAccName(a.name);
    setEditAccAliases(a.aliases.join(', '));
    setEditAccClosing(a.closing_day ? String(a.closing_day) : '');
    setEditAccDue(a.due_day ? String(a.due_day) : '');
  }

  async function handleSaveEditAccount(e: React.FormEvent) {
    e.preventDefault();
    if (!editingAcc) return;
    await api.updateAccount(editingAcc.id, {
      name: editAccName,
      aliases: editAccAliases
        .split(',')
        .map((s) => s.trim())
        .filter(Boolean),
      closing_day: editingAcc.type === 'credit_card' && editAccClosing ? Number(editAccClosing) : undefined,
      due_day: editingAcc.type === 'credit_card' && editAccDue ? Number(editAccDue) : undefined,
    });
    setEditingAcc(null);
    triggerRefresh();
  }

  function startEditCategory(c: Category) {
    setEditingCat(c);
    setEditCatName(c.name);
    setEditCatKeywords(c.keywords.join(', '));
  }

  async function handleSaveEditCategory(e: React.FormEvent) {
    e.preventDefault();
    if (!editingCat) return;
    await api.updateCategory(editingCat.id, {
      name: editCatName,
      keywords: editCatKeywords
        .split(',')
        .map((s) => s.trim())
        .filter(Boolean),
    });
    setEditingCat(null);
    triggerRefresh();
  }

  async function handleCreateCategory(e: React.FormEvent) {
    e.preventDefault();
    await api.createCategory({
      name: catName,
      type: catType,
      keywords: catKeywords
        .split(',')
        .map((s) => s.trim())
        .filter(Boolean),
    });
    setCatName('');
    setCatKeywords('');
    triggerRefresh();
  }

  async function handleSaveBudget(e: React.FormEvent) {
    e.preventDefault();
    if (!budgetCatId) return;
    await api.upsertBudget({
      category_id: budgetCatId,
      month_ref: month,
      limit_cents: parseBRLToCents(budgetLimit),
    });
    setBudgetLimit('');
    triggerRefresh();
  }

  async function handleGeneratePairing() {
    const res = await api.createPairingCode('telegram');
    setPairing(res);
  }

  async function handlePrefChange(field: 'default_checking_account_id' | 'default_credit_card_id', val: string) {
    if (!user) return;
    const next = { ...user.preferences, [field]: val };
    await api.updatePreferences(next);
    triggerRefresh();
  }

  const tgChannel = channels.find((c) => c.channel === 'telegram' && c.is_active);

  return (
    <div className="space-y-8">
      <div>
        <h1 className="text-2xl font-bold tracking-tight text-zinc-100">Configurações & Conexões</h1>
        <p className="text-sm text-zinc-400">Contas, cartões, vales, categorias, orçamentos e bot do Telegram</p>
      </div>

      {/* Telegram & AI Usage */}
      <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
        <div className="rounded-2xl border border-zinc-800 bg-[#18181b] p-5">
          <div className="mb-3 flex items-center justify-between">
            <div className="flex items-center gap-2">
              <Bot className="h-5 w-5 text-sky-400" />
              <h2 className="font-semibold text-zinc-100">Agente no Telegram</h2>
            </div>
            {tgChannel ? (
              <span className="flex items-center gap-1 rounded-full bg-emerald-500/15 px-2.5 py-0.5 text-xs font-medium text-emerald-400">
                <CheckCircle2 className="h-3.5 w-3.5" /> Conectado
              </span>
            ) : (
              <span className="rounded-full bg-zinc-800 px-2.5 py-0.5 text-xs text-zinc-400">Não vinculado</span>
            )}
          </div>

          {tgChannel ? (
            <div className="flex items-center justify-between rounded-xl bg-zinc-900 p-3.5 text-sm">
              <div>
                <div className="font-medium text-zinc-200">
                  {tgChannel.metadata?.username ? `@${tgChannel.metadata.username}` : `Chat ${tgChannel.external_id}`}
                </div>
                <div className="text-xs text-zinc-500">Pronto para registrar gastos e responder consultas</div>
              </div>
              <button
                onClick={async () => {
                  await api.deleteChannel(tgChannel.id);
                  triggerRefresh();
                }}
                className="rounded-lg bg-rose-500/15 px-3 py-1.5 text-xs text-rose-400 hover:bg-rose-500/25"
              >
                Desvincular
              </button>
            </div>
          ) : (
            <div className="space-y-3">
              <p className="text-xs text-zinc-400">
                Gere um código temporário (válido por 10 min) e envie no bot do Telegram para conectar sua conta.
              </p>
              <button
                onClick={handleGeneratePairing}
                className="rounded-xl bg-sky-500 px-4 py-2 text-xs font-semibold text-zinc-950 hover:bg-sky-400"
              >
                Gerar código de vínculo
              </button>
              {pairing && (
                <div className="rounded-xl border border-sky-500/30 bg-sky-500/10 p-3">
                  <div className="text-xs text-sky-300">Envie este comando no Telegram:</div>
                  <code className="mt-1 block text-base font-bold text-zinc-100">{pairing.command}</code>
                </div>
              )}
            </div>
          )}
        </div>

        <div className="rounded-2xl border border-zinc-800 bg-[#18181b] p-5">
          <div className="mb-3 flex items-center gap-2">
            <Sparkles className="h-5 w-5 text-emerald-400" />
            <h2 className="font-semibold text-zinc-100">Uso da IA (Gemini)</h2>
          </div>
          {aiUsage && (
            <div className="space-y-3 text-sm">
              <div>
                <div className="mb-1 flex justify-between text-xs text-zinc-400">
                  <span>Requisições hoje</span>
                  <span>
                    {aiUsage.daily_requests} / {aiUsage.daily_request_limit}
                  </span>
                </div>
                <div className="h-2 overflow-hidden rounded-full bg-zinc-800">
                  <div
                    className="h-full bg-emerald-500"
                    style={{
                      width: `${Math.min(100, (aiUsage.daily_requests / aiUsage.daily_request_limit) * 100)}%`,
                    }}
                  />
                </div>
              </div>
              <div>
                <div className="mb-1 flex justify-between text-xs text-zinc-400">
                  <span>Tokens no mês</span>
                  <span>
                    {aiUsage.monthly_tokens.toLocaleString('pt-BR')} /{' '}
                    {aiUsage.monthly_token_limit.toLocaleString('pt-BR')}
                  </span>
                </div>
                <div className="h-2 overflow-hidden rounded-full bg-zinc-800">
                  <div
                    className="h-full bg-sky-400"
                    style={{
                      width: `${Math.min(100, (aiUsage.monthly_tokens / aiUsage.monthly_token_limit) * 100)}%`,
                    }}
                  />
                </div>
              </div>
            </div>
          )}
        </div>
      </div>

      {/* Accounts, Cards & Benefits */}
      <div className="space-y-4 rounded-2xl border border-zinc-800 bg-[#18181b] p-5">
        <h2 className="font-semibold text-zinc-100">Contas, Cartões de Crédito & Vales (VA/VR)</h2>

        <form onSubmit={handleCreateAccount} className="grid grid-cols-1 gap-2.5 sm:grid-cols-2 lg:grid-cols-6">
          <input
            required
            value={accName}
            onChange={(e) => setAccName(e.target.value)}
            placeholder="Nome (ex: Nubank Crédito)"
            className="rounded-xl border border-zinc-800 bg-zinc-950 px-3 py-2 text-xs text-zinc-100"
          />
          <select
            value={accType}
            onChange={(e) => setAccType(e.target.value as Account['type'])}
            className="rounded-xl border border-zinc-800 bg-zinc-950 px-3 py-2 text-xs text-zinc-100"
          >
            <option value="checking">Conta Corrente</option>
            <option value="wallet">Carteira</option>
            <option value="credit_card">Cartão de Crédito</option>
            <option value="benefit_card">Vale (VA / VR)</option>
          </select>

          {accType === 'benefit_card' ? (
            <select
              value={accSubtype}
              onChange={(e) => setAccSubtype(e.target.value)}
              className="rounded-xl border border-zinc-800 bg-zinc-950 px-3 py-2 text-xs text-zinc-100"
            >
              <option value="vr">VR (Refeição)</option>
              <option value="va">VA (Alimentação)</option>
            </select>
          ) : accType === 'credit_card' ? (
            <div className="flex gap-1.5">
              <input
                type="number"
                min={1}
                max={31}
                value={accClosing}
                onChange={(e) => setAccClosing(e.target.value)}
                placeholder="Fecha"
                className="w-1/2 rounded-xl border border-zinc-800 bg-zinc-950 px-2 py-2 text-xs text-zinc-100"
              />
              <input
                type="number"
                min={1}
                max={31}
                value={accDue}
                onChange={(e) => setAccDue(e.target.value)}
                placeholder="Vence"
                className="w-1/2 rounded-xl border border-zinc-800 bg-zinc-950 px-2 py-2 text-xs text-zinc-100"
              />
            </div>
          ) : (
            <input
              value={accInitial}
              onChange={(e) => setAccInitial(e.target.value)}
              placeholder="Saldo inicial R$"
              className="rounded-xl border border-zinc-800 bg-zinc-950 px-3 py-2 text-xs text-zinc-100"
            />
          )}

          {accType === 'benefit_card' && (
            <input
              value={accInitial}
              onChange={(e) => setAccInitial(e.target.value)}
              placeholder="Saldo inicial R$"
              className="rounded-xl border border-zinc-800 bg-zinc-950 px-3 py-2 text-xs text-zinc-100"
            />
          )}

          <input
            value={accAliases}
            onChange={(e) => setAccAliases(e.target.value)}
            placeholder="Apelidos IA (ex: nubank, roxinho)"
            className="rounded-xl border border-zinc-800 bg-zinc-950 px-3 py-2 text-xs text-zinc-100 lg:col-span-2"
          />
          <button
            type="submit"
            disabled={creatingAcc}
            className="flex items-center justify-center gap-1 rounded-xl bg-emerald-500 py-2 text-xs font-semibold text-zinc-950 hover:bg-emerald-400 disabled:opacity-50"
          >
            <Plus className="h-3.5 w-3.5" /> {creatingAcc ? 'Salvando...' : 'Adicionar'}
          </button>
        </form>

        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3">
          {accounts.map((a) => (
            <div key={a.id} className="rounded-xl border border-zinc-800 bg-zinc-900/60 p-3.5 text-sm">
              <div className="flex items-center justify-between gap-2">
                <span className="truncate font-medium text-zinc-100">{a.name}</span>
                <div className="flex items-center gap-1.5">
                  <span className="rounded bg-zinc-800 px-2 py-0.5 text-[10px] uppercase text-zinc-400">
                    {a.type === 'benefit_card' ? a.subtype || 'vale' : a.type}
                  </span>
                  <button
                    onClick={() => startEditAccount(a)}
                    title="Editar conta / apelidos"
                    className="rounded-lg p-1 text-zinc-400 hover:bg-zinc-800 hover:text-emerald-400"
                  >
                    <Pencil className="h-3.5 w-3.5" />
                  </button>
                  <button
                    onClick={() => handleArchiveAccount(a)}
                    title="Arquivar/remover conta"
                    className="rounded-lg p-1 text-zinc-500 hover:bg-rose-500/15 hover:text-rose-400"
                  >
                    <Trash2 className="h-3.5 w-3.5" />
                  </button>
                </div>
              </div>
              <div className="mt-1 text-base font-bold text-emerald-400">
                {formatBRL(a.current_balance_cents)}
              </div>
              {a.aliases.length > 0 && (
                <div className="mt-1 text-[11px] text-zinc-500">Apelidos: {a.aliases.join(', ')}</div>
              )}
            </div>
          ))}
        </div>

        {/* Default account preferences for chat disambiguation */}
        {user && accounts.length > 0 && (
          <div className="grid grid-cols-1 gap-3 border-t border-zinc-800 pt-4 sm:grid-cols-2">
            <div>
              <label className="mb-1 block text-xs text-zinc-400">Conta Padrão (Pix / Débito no chat)</label>
              <select
                value={user.preferences.default_checking_account_id || ''}
                onChange={(e) => handlePrefChange('default_checking_account_id', e.target.value)}
                className="w-full rounded-xl border border-zinc-800 bg-zinc-950 px-3 py-2 text-xs text-zinc-100"
              >
                <option value="">Nenhuma</option>
                {accounts
                  .filter((a) => a.type === 'checking' || a.type === 'wallet')
                  .map((a) => (
                    <option key={a.id} value={a.id}>
                      {a.name}
                    </option>
                  ))}
              </select>
            </div>
            <div>
              <label className="mb-1 block text-xs text-zinc-400">Cartão de Crédito Padrão (no chat)</label>
              <select
                value={user.preferences.default_credit_card_id || ''}
                onChange={(e) => handlePrefChange('default_credit_card_id', e.target.value)}
                className="w-full rounded-xl border border-zinc-800 bg-zinc-950 px-3 py-2 text-xs text-zinc-100"
              >
                <option value="">Nenhum</option>
                {accounts
                  .filter((a) => a.type === 'credit_card')
                  .map((a) => (
                    <option key={a.id} value={a.id}>
                      {a.name}
                    </option>
                  ))}
              </select>
            </div>
          </div>
        )}
      </div>

      {/* Monthly Budgets */}
      <div className="space-y-4 rounded-2xl border border-zinc-800 bg-[#18181b] p-5">
        <h2 className="font-semibold text-zinc-100">Orçamentos Mensais ({month})</h2>
        <form onSubmit={handleSaveBudget} className="flex flex-wrap gap-2.5">
          <select
            value={budgetCatId}
            onChange={(e) => setBudgetCatId(e.target.value)}
            className="flex-1 rounded-xl border border-zinc-800 bg-zinc-950 px-3 py-2 text-xs text-zinc-100"
          >
            {categories
              .filter((c) => c.type === 'expense')
              .map((c) => (
                <option key={c.id} value={c.id}>
                  {c.name}
                </option>
              ))}
          </select>
          <input
            required
            value={budgetLimit}
            onChange={(e) => setBudgetLimit(e.target.value)}
            placeholder="Teto mensal R$ (ex: 800,00)"
            className="w-48 rounded-xl border border-zinc-800 bg-zinc-950 px-3 py-2 text-xs text-zinc-100"
          />
          <button
            type="submit"
            className="rounded-xl bg-emerald-500 px-4 py-2 text-xs font-semibold text-zinc-950 hover:bg-emerald-400"
          >
            Definir Orçamento
          </button>
        </form>
        <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
          {budgets.map((b) => (
            <div key={b.id} className="flex items-center justify-between rounded-xl bg-zinc-900/60 px-3.5 py-2.5 text-xs">
              <div>
                <div className="font-medium text-zinc-200">{b.category_name}</div>
                <div className="text-zinc-400">
                  {formatBRL(b.spent_cents)} / {formatBRL(b.limit_cents)} ({b.percent_used.toFixed(0)}%)
                </div>
              </div>
              <button
                onClick={async () => {
                  await api.deleteBudget(b.id);
                  triggerRefresh();
                }}
                className="text-zinc-500 hover:text-rose-400"
              >
                <Trash2 className="h-4 w-4" />
              </button>
            </div>
          ))}
        </div>
      </div>

      {/* Categories & Keywords */}
      <div className="space-y-4 rounded-2xl border border-zinc-800 bg-[#18181b] p-5">
        <h2 className="font-semibold text-zinc-100">Categorias & Palavras-chave</h2>
        <form onSubmit={handleCreateCategory} className="grid grid-cols-1 gap-2.5 sm:grid-cols-4">
          <input
            required
            value={catName}
            onChange={(e) => setCatName(e.target.value)}
            placeholder="Nome da categoria"
            className="rounded-xl border border-zinc-800 bg-zinc-950 px-3 py-2 text-xs text-zinc-100"
          />
          <select
            value={catType}
            onChange={(e) => setCatType(e.target.value as 'expense' | 'income')}
            className="rounded-xl border border-zinc-800 bg-zinc-950 px-3 py-2 text-xs text-zinc-100"
          >
            <option value="expense">Despesa</option>
            <option value="income">Receita</option>
          </select>
          <input
            value={catKeywords}
            onChange={(e) => setCatKeywords(e.target.value)}
            placeholder="Keywords (ex: ifood, rappi)"
            className="rounded-xl border border-zinc-800 bg-zinc-950 px-3 py-2 text-xs text-zinc-100"
          />
          <button
            type="submit"
            className="rounded-xl bg-emerald-500 py-2 text-xs font-semibold text-zinc-950 hover:bg-emerald-400"
          >
            Criar Categoria
          </button>
        </form>
        <div className="grid grid-cols-1 gap-2 sm:grid-cols-2 lg:grid-cols-3">
          {categories.map((c) => (
            <div key={c.id} className="flex items-center justify-between rounded-xl bg-zinc-900/60 px-3 py-2 text-xs">
              <div className="min-w-0">
                <div className="flex items-center gap-2">
                  <span className="h-2 w-2 rounded-full" style={{ backgroundColor: c.color }} />
                  <span className="truncate font-medium text-zinc-200">{c.name}</span>
                </div>
                {c.keywords.length > 0 && (
                  <div className="truncate text-[11px] text-zinc-500">{c.keywords.join(', ')}</div>
                )}
              </div>
              <div className="ml-2 flex items-center gap-1">
                <button
                  onClick={() => startEditCategory(c)}
                  title="Editar categoria / keywords"
                  className="rounded p-1 text-zinc-400 hover:bg-zinc-800 hover:text-emerald-400"
                >
                  <Pencil className="h-3.5 w-3.5" />
                </button>
                <button
                  onClick={async () => {
                    if (!confirm(`Remover categoria ${c.name}?`)) return;
                    await api.deleteCategory(c.id);
                    triggerRefresh();
                  }}
                  className="rounded p-1 text-zinc-500 hover:bg-rose-500/15 hover:text-rose-400"
                >
                  <Trash2 className="h-3.5 w-3.5" />
                </button>
              </div>
            </div>
          ))}
        </div>
      </div>

      {/* Edit Account Modal */}
      {editingAcc && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/75 p-4 backdrop-blur-xs">
          <form
            onSubmit={handleSaveEditAccount}
            className="w-full max-w-md space-y-4 rounded-2xl border border-zinc-800 bg-[#18181b] p-6"
          >
            <h2 className="text-lg font-semibold text-zinc-100">Editar Conta</h2>
            <div>
              <label className="mb-1 block text-xs text-zinc-400">Nome</label>
              <input
                required
                value={editAccName}
                onChange={(e) => setEditAccName(e.target.value)}
                className="w-full rounded-xl border border-zinc-800 bg-zinc-950 px-3 py-2 text-sm text-zinc-100 outline-none focus:border-emerald-500"
              />
            </div>
            <div>
              <label className="mb-1 block text-xs text-zinc-400">Apelidos IA (separados por vírgula)</label>
              <input
                value={editAccAliases}
                onChange={(e) => setEditAccAliases(e.target.value)}
                placeholder="ex: santander, pix, conta principal"
                className="w-full rounded-xl border border-zinc-800 bg-zinc-950 px-3 py-2 text-sm text-zinc-100 outline-none focus:border-emerald-500"
              />
            </div>
            {editingAcc.type === 'credit_card' && (
              <div className="grid grid-cols-2 gap-3">
                <div>
                  <label className="mb-1 block text-xs text-zinc-400">Dia de fechamento</label>
                  <input
                    type="number"
                    min={1}
                    max={31}
                    value={editAccClosing}
                    onChange={(e) => setEditAccClosing(e.target.value)}
                    className="w-full rounded-xl border border-zinc-800 bg-zinc-950 px-3 py-2 text-sm text-zinc-100 outline-none"
                  />
                </div>
                <div>
                  <label className="mb-1 block text-xs text-zinc-400">Dia de vencimento</label>
                  <input
                    type="number"
                    min={1}
                    max={31}
                    value={editAccDue}
                    onChange={(e) => setEditAccDue(e.target.value)}
                    className="w-full rounded-xl border border-zinc-800 bg-zinc-950 px-3 py-2 text-sm text-zinc-100 outline-none"
                  />
                </div>
              </div>
            )}
            <div className="flex gap-2">
              <button
                type="button"
                onClick={() => setEditingAcc(null)}
                className="flex-1 rounded-xl border border-zinc-700 py-2 text-sm text-zinc-300"
              >
                Cancelar
              </button>
              <button
                type="submit"
                className="flex-1 rounded-xl bg-emerald-500 py-2 text-sm font-semibold text-zinc-950 hover:bg-emerald-400"
              >
                Salvar
              </button>
            </div>
          </form>
        </div>
      )}

      {/* Edit Category Modal */}
      {editingCat && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/75 p-4 backdrop-blur-xs">
          <form
            onSubmit={handleSaveEditCategory}
            className="w-full max-w-md space-y-4 rounded-2xl border border-zinc-800 bg-[#18181b] p-6"
          >
            <h2 className="text-lg font-semibold text-zinc-100">Editar Categoria</h2>
            <div>
              <label className="mb-1 block text-xs text-zinc-400">Nome</label>
              <input
                required
                value={editCatName}
                onChange={(e) => setEditCatName(e.target.value)}
                className="w-full rounded-xl border border-zinc-800 bg-zinc-950 px-3 py-2 text-sm text-zinc-100 outline-none focus:border-emerald-500"
              />
            </div>
            <div>
              <label className="mb-1 block text-xs text-zinc-400">Palavras-chave (separadas por vírgula)</label>
              <input
                value={editCatKeywords}
                onChange={(e) => setEditCatKeywords(e.target.value)}
                placeholder="ex: ifood, rappi, almoco"
                className="w-full rounded-xl border border-zinc-800 bg-zinc-950 px-3 py-2 text-sm text-zinc-100 outline-none focus:border-emerald-500"
              />
            </div>
            <div className="flex gap-2">
              <button
                type="button"
                onClick={() => setEditingCat(null)}
                className="flex-1 rounded-xl border border-zinc-700 py-2 text-sm text-zinc-300"
              >
                Cancelar
              </button>
              <button
                type="submit"
                className="flex-1 rounded-xl bg-emerald-500 py-2 text-sm font-semibold text-zinc-950 hover:bg-emerald-400"
              >
                Salvar
              </button>
            </div>
          </form>
        </div>
      )}
    </div>
  );
}
