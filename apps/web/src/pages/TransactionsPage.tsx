import { useEffect, useState } from 'react';
import { useOutletContext, useSearchParams } from 'react-router-dom';
import { Check, Download, Printer, Search, Trash2 } from 'lucide-react';
import { Account, api, Category, downloadReportCSV, Transaction } from '../lib/api';
import { currentYYYYMM, formatBRL, formatDateBR } from '../lib/format';

export function TransactionsPage() {
  const { refreshKey, triggerRefresh } = useOutletContext<{ refreshKey: number; triggerRefresh: () => void }>();
  const [searchParams] = useSearchParams();
  const [month, setMonth] = useState(currentYYYYMM());
  const [accountId, setAccountId] = useState('');
  const [categoryId, setCategoryId] = useState('');
  const [source, setSource] = useState('');
  const [status, setStatus] = useState(searchParams.get('status') || '');
  const [q, setQ] = useState('');

  const [accounts, setAccounts] = useState<Account[]>([]);
  const [categories, setCategories] = useState<Category[]>([]);
  const [txs, setTxs] = useState<Transaction[]>([]);
  const [loading, setLoading] = useState(true);

  useEffect(() => {
    Promise.all([api.listAccounts(), api.listCategories()]).then(([a, c]) => {
      setAccounts(a.accounts);
      setCategories(c.categories);
    });
  }, []);

  useEffect(() => {
    setLoading(true);
    api
      .listTransactions({ month, account_id: accountId, category_id: categoryId, source, status, q })
      .then((res) => setTxs(res.transactions))
      .finally(() => setLoading(false));
  }, [month, accountId, categoryId, source, status, q, refreshKey]);

  async function handleConfirm(id: string) {
    await api.updateTransaction(id, { status: 'confirmed' });
    triggerRefresh();
  }

  async function handleChangeCategory(id: string, newCatId: string) {
    await api.updateTransaction(id, { category_id: newCatId, status: 'confirmed' });
    triggerRefresh();
  }

  async function handleDelete(id: string) {
    if (!confirm('Remover este lançamento?')) return;
    await api.deleteTransaction(id);
    triggerRefresh();
  }

  return (
    <div className="space-y-5">
      <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <div>
          <h1 className="text-2xl font-bold tracking-tight text-zinc-100">Extrato & Lançamentos</h1>
          <p className="text-sm text-zinc-400">Filtre, revise categorias e exporte relatórios</p>
        </div>
        <div className="no-print flex items-center gap-2">
          <button
            onClick={() =>
              downloadReportCSV({ month, account_id: accountId, category_id: categoryId, source, status, q })
            }
            className="flex items-center gap-1.5 rounded-xl border border-zinc-800 bg-[#18181b] px-3 py-2 text-xs font-medium text-zinc-200 hover:bg-zinc-800"
          >
            <Download className="h-3.5 w-3.5" />
            Exportar CSV
          </button>
          <button
            onClick={() => window.print()}
            className="flex items-center gap-1.5 rounded-xl border border-zinc-800 bg-[#18181b] px-3 py-2 text-xs font-medium text-zinc-200 hover:bg-zinc-800"
          >
            <Printer className="h-3.5 w-3.5" />
            Imprimir / PDF
          </button>
        </div>
      </div>

      {/* Filters */}
      <div className="no-print grid grid-cols-1 gap-2.5 rounded-2xl border border-zinc-800 bg-[#18181b] p-4 sm:grid-cols-2 lg:grid-cols-6">
        <input
          type="month"
          value={month}
          onChange={(e) => setMonth(e.target.value)}
          className="rounded-xl border border-zinc-800 bg-zinc-950 px-3 py-2 text-xs text-zinc-100 outline-none focus:border-emerald-500"
        />
        <select
          value={accountId}
          onChange={(e) => setAccountId(e.target.value)}
          className="rounded-xl border border-zinc-800 bg-zinc-950 px-3 py-2 text-xs text-zinc-100 outline-none"
        >
          <option value="">Todas as contas</option>
          {accounts.map((a) => (
            <option key={a.id} value={a.id}>
              {a.name}
            </option>
          ))}
        </select>
        <select
          value={categoryId}
          onChange={(e) => setCategoryId(e.target.value)}
          className="rounded-xl border border-zinc-800 bg-zinc-950 px-3 py-2 text-xs text-zinc-100 outline-none"
        >
          <option value="">Todas categorias</option>
          {categories.map((c) => (
            <option key={c.id} value={c.id}>
              {c.name}
            </option>
          ))}
        </select>
        <select
          value={source}
          onChange={(e) => setSource(e.target.value)}
          className="rounded-xl border border-zinc-800 bg-zinc-950 px-3 py-2 text-xs text-zinc-100 outline-none"
        >
          <option value="">Todas origens</option>
          <option value="manual">Manual</option>
          <option value="telegram">Telegram</option>
          <option value="import">Importação</option>
          <option value="recurring">Recorrente</option>
        </select>
        <select
          value={status}
          onChange={(e) => setStatus(e.target.value)}
          className="rounded-xl border border-zinc-800 bg-zinc-950 px-3 py-2 text-xs text-zinc-100 outline-none"
        >
          <option value="">Todos status</option>
          <option value="confirmed">Confirmado</option>
          <option value="pending_review">Pendente revisão</option>
        </select>
        <div className="relative">
          <Search className="pointer-events-none absolute left-3 top-2.5 h-3.5 w-3.5 text-zinc-500" />
          <input
            value={q}
            onChange={(e) => setQ(e.target.value)}
            placeholder="Buscar..."
            className="w-full rounded-xl border border-zinc-800 bg-zinc-950 py-2 pl-8 pr-3 text-xs text-zinc-100 outline-none focus:border-emerald-500"
          />
        </div>
      </div>

      {/* Table */}
      <div className="overflow-hidden rounded-2xl border border-zinc-800 bg-[#18181b]">
        <div className="overflow-x-auto">
          <table className="w-full text-left text-sm">
            <thead className="border-b border-zinc-800 bg-zinc-900/50 text-xs text-zinc-400">
              <tr>
                <th className="px-4 py-3">Data</th>
                <th className="px-4 py-3">Descrição</th>
                <th className="px-4 py-3">Categoria</th>
                <th className="px-4 py-3">Conta</th>
                <th className="px-4 py-3">Origem</th>
                <th className="px-4 py-3 text-right">Valor</th>
                <th className="no-print px-4 py-3 text-right">Ações</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-zinc-800/70">
              {loading ? (
                <tr>
                  <td colSpan={7} className="px-4 py-8 text-center text-zinc-500">
                    Carregando...
                  </td>
                </tr>
              ) : txs.length === 0 ? (
                <tr>
                  <td colSpan={7} className="px-4 py-8 text-center text-zinc-500">
                    Nenhum lançamento encontrado.
                  </td>
                </tr>
              ) : (
                txs.map((t) => (
                  <tr
                    key={t.id}
                    className={`hover:bg-zinc-900/40 ${
                      t.status === 'pending_review' ? 'bg-amber-500/5' : ''
                    }`}
                  >
                    <td className="whitespace-nowrap px-4 py-3 text-xs text-zinc-400">
                      {formatDateBR(t.occurred_at)}
                    </td>
                    <td className="px-4 py-3">
                      <div className="font-medium text-zinc-100">{t.description}</div>
                      <div className="flex gap-1.5 text-[11px]">
                        {t.status === 'pending_review' && (
                          <span className="rounded bg-amber-500/20 px-1.5 py-0.5 text-amber-300">
                            Revisar
                          </span>
                        )}
                        {t.is_reimbursement && (
                          <span className="rounded bg-sky-500/20 px-1.5 py-0.5 text-sky-300">
                            Reembolso
                          </span>
                        )}
                        {t.invoice_month && (
                          <span className="text-zinc-500">Fatura {t.invoice_month}</span>
                        )}
                      </div>
                    </td>
                    <td className="px-4 py-3">
                      {t.type === 'transfer' ? (
                        <span className="text-xs text-sky-400">Transferência</span>
                      ) : (
                        <select
                          value={t.category_id || ''}
                          onChange={(e) => handleChangeCategory(t.id, e.target.value)}
                          className="rounded-lg border border-zinc-800 bg-zinc-950 px-2 py-1 text-xs text-zinc-200 outline-none"
                        >
                          <option value="">Sem categoria</option>
                          {categories.map((c) => (
                            <option key={c.id} value={c.id}>
                              {c.name}
                            </option>
                          ))}
                        </select>
                      )}
                    </td>
                    <td className="whitespace-nowrap px-4 py-3 text-xs text-zinc-300">{t.account_name}</td>
                    <td className="whitespace-nowrap px-4 py-3 text-xs capitalize text-zinc-400">
                      {t.source}
                    </td>
                    <td
                      className={`whitespace-nowrap px-4 py-3 text-right font-semibold ${
                        t.type === 'income'
                          ? 'text-emerald-400'
                          : t.type === 'transfer'
                            ? 'text-sky-400'
                            : 'text-rose-400'
                      }`}
                    >
                      {t.type === 'expense' ? '- ' : t.type === 'income' ? '+ ' : ''}
                      {formatBRL(t.amount_cents)}
                    </td>
                    <td className="no-print whitespace-nowrap px-4 py-3 text-right">
                      <div className="flex justify-end gap-1">
                        {t.status === 'pending_review' && (
                          <button
                            onClick={() => handleConfirm(t.id)}
                            title="Confirmar"
                            className="rounded-lg p-1.5 text-emerald-400 hover:bg-emerald-500/15"
                          >
                            <Check className="h-4 w-4" />
                          </button>
                        )}
                        <button
                          onClick={() => handleDelete(t.id)}
                          title="Excluir"
                          className="rounded-lg p-1.5 text-zinc-400 hover:bg-rose-500/15 hover:text-rose-400"
                        >
                          <Trash2 className="h-4 w-4" />
                        </button>
                      </div>
                    </td>
                  </tr>
                ))
              )}
            </tbody>
          </table>
        </div>
      </div>
    </div>
  );
}
