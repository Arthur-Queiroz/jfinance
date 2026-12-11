import { useEffect, useState } from 'react';
import { useOutletContext } from 'react-router-dom';
import { Plus, Power, Trash2 } from 'lucide-react';
import { Account, api, Category, RecurringRule } from '../lib/api';
import { formatBRL, formatDateBR, parseBRLToCents } from '../lib/format';

export function RecurringPage() {
  const { refreshKey, triggerRefresh } = useOutletContext<{ refreshKey: number; triggerRefresh: () => void }>();
  const [rules, setRules] = useState<RecurringRule[]>([]);
  const [accounts, setAccounts] = useState<Account[]>([]);
  const [categories, setCategories] = useState<Category[]>([]);

  const [showNew, setShowNew] = useState(false);
  const [type, setType] = useState<'income' | 'expense'>('income');
  const [description, setDescription] = useState('');
  const [amountStr, setAmountStr] = useState('');
  const [accountId, setAccountId] = useState('');
  const [categoryId, setCategoryId] = useState('');
  const [scheduleType, setScheduleType] = useState<'day_of_month' | 'fifth_business_day'>('fifth_business_day');
  const [dayOfMonth, setDayOfMonth] = useState('5');

  useEffect(() => {
    api.listRecurring().then((res) => setRules(res.recurring_rules));
    Promise.all([api.listAccounts(), api.listCategories()]).then(([a, c]) => {
      setAccounts(a.accounts);
      setCategories(c.categories);
      if (a.accounts.length > 0 && !accountId) setAccountId(a.accounts[0].id);
    });
  }, [refreshKey]);

  async function handleCreate(e: React.FormEvent) {
    e.preventDefault();
    await api.createRecurring({
      account_id: accountId,
      category_id: categoryId || null,
      type,
      description,
      amount_cents: parseBRLToCents(amountStr),
      schedule_type: scheduleType,
      day_of_month: scheduleType === 'day_of_month' ? Number(dayOfMonth) : null,
      auto_confirm: true,
    });
    setDescription('');
    setAmountStr('');
    setShowNew(false);
    triggerRefresh();
  }

  async function toggleActive(r: RecurringRule) {
    await api.updateRecurring(r.id, { is_active: !r.is_active });
    triggerRefresh();
  }

  async function handleDelete(id: string) {
    if (!confirm('Remover esta regra recorrente?')) return;
    await api.deleteRecurring(id);
    triggerRefresh();
  }

  return (
    <div className="space-y-6">
      <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <div>
          <h1 className="text-2xl font-bold tracking-tight text-zinc-100">Recorrências & Rendas</h1>
          <p className="text-sm text-zinc-400">
            Salário (incluindo 5º dia útil), recargas de VA/VR e despesas fixas mensais
          </p>
        </div>
        <button
          onClick={() => setShowNew((v) => !v)}
          className="flex items-center gap-1.5 rounded-xl bg-emerald-500 px-4 py-2 text-sm font-semibold text-zinc-950 hover:bg-emerald-400"
        >
          <Plus className="h-4 w-4" />
          Nova Regra
        </button>
      </div>

      {showNew && (
        <form
          onSubmit={handleCreate}
          className="grid grid-cols-1 gap-3 rounded-2xl border border-zinc-800 bg-[#18181b] p-5 sm:grid-cols-2 lg:grid-cols-4"
        >
          <select
            value={type}
            onChange={(e) => setType(e.target.value as 'income' | 'expense')}
            className="rounded-xl border border-zinc-800 bg-zinc-950 px-3 py-2 text-sm text-zinc-100"
          >
            <option value="income">Receita (Salário / VA / VR)</option>
            <option value="expense">Despesa Fixa (Aluguel / Assinatura)</option>
          </select>
          <input
            required
            value={description}
            onChange={(e) => setDescription(e.target.value)}
            placeholder="Descrição (ex: Salário, Recarga VR)"
            className="rounded-xl border border-zinc-800 bg-zinc-950 px-3 py-2 text-sm text-zinc-100"
          />
          <input
            required
            value={amountStr}
            onChange={(e) => setAmountStr(e.target.value)}
            placeholder="Valor R$"
            className="rounded-xl border border-zinc-800 bg-zinc-950 px-3 py-2 text-sm text-zinc-100"
          />
          <select
            value={accountId}
            onChange={(e) => setAccountId(e.target.value)}
            required
            className="rounded-xl border border-zinc-800 bg-zinc-950 px-3 py-2 text-sm text-zinc-100"
          >
            {accounts.length === 0 && (
              <option value="">Cadastre uma conta em Configurações</option>
            )}
            {accounts.map((a) => (
              <option key={a.id} value={a.id}>
                {a.name}
              </option>
            ))}
          </select>
          <select
            value={categoryId}
            onChange={(e) => setCategoryId(e.target.value)}
            className="rounded-xl border border-zinc-800 bg-zinc-950 px-3 py-2 text-sm text-zinc-100"
          >
            <option value="">Sem categoria</option>
            {categories
              .filter((c) => c.type === type)
              .map((c) => (
                <option key={c.id} value={c.id}>
                  {c.name}
                </option>
              ))}
          </select>
          <select
            value={scheduleType}
            onChange={(e) => setScheduleType(e.target.value as 'day_of_month' | 'fifth_business_day')}
            className="rounded-xl border border-zinc-800 bg-zinc-950 px-3 py-2 text-sm text-zinc-100"
          >
            <option value="fifth_business_day">5º dia útil (feriados BR)</option>
            <option value="day_of_month">Dia fixo do mês</option>
          </select>
          {scheduleType === 'day_of_month' && (
            <input
              type="number"
              min={1}
              max={31}
              value={dayOfMonth}
              onChange={(e) => setDayOfMonth(e.target.value)}
              placeholder="Dia do mês"
              className="rounded-xl border border-zinc-800 bg-zinc-950 px-3 py-2 text-sm text-zinc-100"
            />
          )}
          <button
            type="submit"
            className="rounded-xl bg-emerald-500 py-2 text-sm font-semibold text-zinc-950 hover:bg-emerald-400"
          >
            Salvar Regra
          </button>
        </form>
      )}

      <div className="space-y-3">
        {rules.length === 0 ? (
          <div className="rounded-2xl border border-dashed border-zinc-800 p-10 text-center text-sm text-zinc-500">
            Nenhuma regra recorrente cadastrada. Cadastre seu Salário, VA/VR e contas fixas!
          </div>
        ) : (
          rules.map((r) => (
            <div
              key={r.id}
              className={`flex flex-col justify-between gap-3 rounded-2xl border border-zinc-800 bg-[#18181b] p-5 sm:flex-row sm:items-center ${
                !r.is_active ? 'opacity-50' : ''
              }`}
            >
              <div>
                <div className="flex items-center gap-2">
                  <span
                    className={`rounded-full px-2 py-0.5 text-[11px] font-medium ${
                      r.type === 'income'
                        ? 'bg-emerald-500/15 text-emerald-400'
                        : 'bg-rose-500/15 text-rose-400'
                    }`}
                  >
                    {r.type === 'income' ? 'Receita' : 'Despesa'}
                  </span>
                  <h3 className="font-semibold text-zinc-100">{r.description}</h3>
                </div>
                <p className="mt-1 text-xs text-zinc-400">
                  {r.account_name} •{' '}
                  {r.schedule_type === 'fifth_business_day'
                    ? '5º dia útil'
                    : `Todo dia ${r.day_of_month}`}{' '}
                  • Próxima execução: <strong className="text-zinc-200">{formatDateBR(r.next_run_date)}</strong>
                </p>
              </div>

              <div className="flex items-center gap-4">
                <span
                  className={`text-base font-bold ${
                    r.type === 'income' ? 'text-emerald-400' : 'text-rose-400'
                  }`}
                >
                  {formatBRL(r.amount_cents)}
                </span>
                <button
                  onClick={() => toggleActive(r)}
                  title={r.is_active ? 'Pausar' : 'Ativar'}
                  className={`rounded-xl p-2 ${
                    r.is_active
                      ? 'bg-emerald-500/15 text-emerald-400'
                      : 'bg-zinc-800 text-zinc-400'
                  }`}
                >
                  <Power className="h-4 w-4" />
                </button>
                <button
                  onClick={() => handleDelete(r.id)}
                  className="rounded-xl bg-zinc-800 p-2 text-zinc-400 hover:bg-rose-500/15 hover:text-rose-400"
                >
                  <Trash2 className="h-4 w-4" />
                </button>
              </div>
            </div>
          ))
        )}
      </div>
    </div>
  );
}
