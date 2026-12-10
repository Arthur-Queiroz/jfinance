import { useEffect, useState } from 'react';
import { X } from 'lucide-react';
import { Account, api, Category } from '../lib/api';
import { parseBRLToCents, todayYYYYMMDD } from '../lib/format';

interface Props {
  open: boolean;
  onClose: () => void;
  onSaved: () => void;
}

export function TransactionModal({ open, onClose, onSaved }: Props) {
  const [accounts, setAccounts] = useState<Account[]>([]);
  const [categories, setCategories] = useState<Category[]>([]);
  const [mode, setMode] = useState<'expense' | 'income' | 'transfer' | 'installment'>('expense');
  const [accountId, setAccountId] = useState('');
  const [transferAccountId, setTransferAccountId] = useState('');
  const [categoryId, setCategoryId] = useState('');
  const [description, setDescription] = useState('');
  const [amountStr, setAmountStr] = useState('');
  const [occurredAt, setOccurredAt] = useState(todayYYYYMMDD());
  const [installments, setInstallments] = useState('2');
  const [isReimbursement, setIsReimbursement] = useState(false);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState('');

  useEffect(() => {
    if (!open) return;
    setError('');
    Promise.all([api.listAccounts(), api.listCategories()]).then(([aRes, cRes]) => {
      setAccounts(aRes.accounts);
      setCategories(cRes.categories);
      if (aRes.accounts.length > 0 && !accountId) {
        setAccountId(aRes.accounts[0].id);
      }
      if (aRes.accounts.length > 1 && !transferAccountId) {
        setTransferAccountId(aRes.accounts[1].id);
      }
    });
  }, [open]);

  if (!open) return null;

  const filteredCats = categories.filter((c) =>
    mode === 'income' && !isReimbursement ? c.type === 'income' : c.type === 'expense',
  );

  async function handleSubmit(e: React.FormEvent) {
    e.preventDefault();
    setError('');
    const amountCents = parseBRLToCents(amountStr);
    if (amountCents <= 0) {
      setError('Informe um valor válido.');
      return;
    }
    if (!accountId) {
      setError('Cadastre e selecione uma conta.');
      return;
    }

    setLoading(true);
    try {
      if (mode === 'installment') {
        await api.createInstallment({
          account_id: accountId,
          category_id: categoryId || null,
          description,
          total_cents: amountCents,
          total_installments: Number(installments) || 2,
          first_occurred_at: occurredAt,
        });
      } else {
        await api.createTransaction({
          account_id: accountId,
          transfer_account_id: mode === 'transfer' ? transferAccountId : null,
          category_id: mode === 'transfer' ? null : categoryId || null,
          type: mode,
          is_reimbursement: mode === 'income' && isReimbursement,
          amount_cents: amountCents,
          description,
          occurred_at: occurredAt,
        });
      }
      setDescription('');
      setAmountStr('');
      setIsReimbursement(false);
      onSaved();
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Erro ao salvar');
    } finally {
      setLoading(false);
    }
  }

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/75 p-4 backdrop-blur-sm">
      <div className="w-full max-w-md rounded-2xl border border-zinc-800 bg-[#18181b] p-6 shadow-2xl">
        <div className="mb-4 flex items-center justify-between">
          <h2 className="text-lg font-semibold text-zinc-100">Novo Lançamento</h2>
          <button onClick={onClose} className="rounded-lg p-1 text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100">
            <X className="h-5 w-5" />
          </button>
        </div>

        <div className="mb-4 grid grid-cols-4 gap-1.5 rounded-xl bg-zinc-900 p-1">
          {([
            ['expense', 'Despesa'],
            ['income', 'Receita'],
            ['transfer', 'Transf.'],
            ['installment', 'Parcelado'],
          ] as const).map(([k, label]) => (
            <button
              key={k}
              type="button"
              onClick={() => setMode(k)}
              className={`rounded-lg py-1.5 text-xs font-medium transition ${
                mode === k
                  ? k === 'income'
                    ? 'bg-emerald-500/20 text-emerald-400'
                    : k === 'transfer'
                      ? 'bg-sky-500/20 text-sky-400'
                      : 'bg-rose-500/20 text-rose-400'
                  : 'text-zinc-400 hover:text-zinc-200'
              }`}
            >
              {label}
            </button>
          ))}
        </div>

        <form onSubmit={handleSubmit} className="space-y-3.5">
          <div>
            <label className="mb-1 block text-xs text-zinc-400">Descrição</label>
            <input
              required
              value={description}
              onChange={(e) => setDescription(e.target.value)}
              placeholder={mode === 'installment' ? 'Ex: Notebook' : 'Ex: Almoço no quilo'}
              className="w-full rounded-xl border border-zinc-800 bg-zinc-950 px-3 py-2 text-sm text-zinc-100 outline-none focus:border-emerald-500"
            />
          </div>

          <div className="grid grid-cols-2 gap-3">
            <div>
              <label className="mb-1 block text-xs text-zinc-400">
                {mode === 'installment' ? 'Valor Total (R$)' : 'Valor (R$)'}
              </label>
              <input
                required
                value={amountStr}
                onChange={(e) => setAmountStr(e.target.value)}
                placeholder="0,00"
                className="w-full rounded-xl border border-zinc-800 bg-zinc-950 px-3 py-2 text-sm text-zinc-100 outline-none focus:border-emerald-500"
              />
            </div>
            <div>
              <label className="mb-1 block text-xs text-zinc-400">Data</label>
              <input
                type="date"
                required
                value={occurredAt}
                onChange={(e) => setOccurredAt(e.target.value)}
                className="w-full rounded-xl border border-zinc-800 bg-zinc-950 px-3 py-2 text-sm text-zinc-100 outline-none focus:border-emerald-500"
              />
            </div>
          </div>

          {mode === 'installment' && (
            <div>
              <label className="mb-1 block text-xs text-zinc-400">Quantidade de Parcelas (2 a 120)</label>
              <input
                type="number"
                min={2}
                max={120}
                value={installments}
                onChange={(e) => setInstallments(e.target.value)}
                className="w-full rounded-xl border border-zinc-800 bg-zinc-950 px-3 py-2 text-sm text-zinc-100 outline-none focus:border-emerald-500"
              />
            </div>
          )}

          <div>
            <label className="mb-1 block text-xs text-zinc-400">
              {mode === 'transfer' ? 'Conta de Origem' : 'Conta / Cartão / Vale'}
            </label>
            <select
              value={accountId}
              onChange={(e) => setAccountId(e.target.value)}
              className="w-full rounded-xl border border-zinc-800 bg-zinc-950 px-3 py-2 text-sm text-zinc-100 outline-none focus:border-emerald-500"
            >
              {accounts.map((a) => (
                <option key={a.id} value={a.id}>
                  {a.name}
                </option>
              ))}
            </select>
          </div>

          {mode === 'transfer' ? (
            <div>
              <label className="mb-1 block text-xs text-zinc-400">Conta de Destino (ex: Pagar Fatura)</label>
              <select
                value={transferAccountId}
                onChange={(e) => setTransferAccountId(e.target.value)}
                className="w-full rounded-xl border border-zinc-800 bg-zinc-950 px-3 py-2 text-sm text-zinc-100 outline-none focus:border-emerald-500"
              >
                {accounts
                  .filter((a) => a.id !== accountId)
                  .map((a) => (
                    <option key={a.id} value={a.id}>
                      {a.name}
                    </option>
                  ))}
              </select>
            </div>
          ) : (
            <div>
              <label className="mb-1 block text-xs text-zinc-400">Categoria</label>
              <select
                value={categoryId}
                onChange={(e) => setCategoryId(e.target.value)}
                className="w-full rounded-xl border border-zinc-800 bg-zinc-950 px-3 py-2 text-sm text-zinc-100 outline-none focus:border-emerald-500"
              >
                <option value="">Sem categoria</option>
                {filteredCats.map((c) => (
                  <option key={c.id} value={c.id}>
                    {c.name}
                  </option>
                ))}
              </select>
            </div>
          )}

          {mode === 'income' && (
            <label className="flex items-center gap-2 text-xs text-zinc-300">
              <input
                type="checkbox"
                checked={isReimbursement}
                onChange={(e) => setIsReimbursement(e.target.checked)}
                className="rounded border-zinc-700 bg-zinc-900 accent-emerald-500"
              />
              Reembolso / Estorno (abate gasto líquido da categoria)
            </label>
          )}

          {error && <p className="text-xs text-rose-400">{error}</p>}

          <button
            type="submit"
            disabled={loading}
            className="w-full rounded-xl bg-emerald-500 py-2.5 text-sm font-semibold text-zinc-950 transition hover:bg-emerald-400 disabled:opacity-50"
          >
            {loading ? 'Salvando...' : 'Salvar Lançamento'}
          </button>
        </form>
      </div>
    </div>
  );
}
