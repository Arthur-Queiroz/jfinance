import { useEffect, useState } from 'react';
import { useOutletContext } from 'react-router-dom';
import { FastForward, Trash2 } from 'lucide-react';
import { ResponsiveContainer, BarChart, Bar, XAxis, YAxis, Tooltip, CartesianGrid } from 'recharts';
import { api, InstallmentGroup } from '../lib/api';
import { formatBRL, formatDateBR, formatShortMonth, parseBRLToCents } from '../lib/format';

export function InstallmentsPage() {
  const { refreshKey, triggerRefresh } = useOutletContext<{ refreshKey: number; triggerRefresh: () => void }>();
  const [groups, setGroups] = useState<InstallmentGroup[]>([]);
  const [projections, setProjections] = useState<{ month: string; total_cents: number }[]>([]);
  const [advancing, setAdvancing] = useState<InstallmentGroup | null>(null);
  const [discountStr, setDiscountStr] = useState('');

  useEffect(() => {
    api.listInstallments().then((res) => {
      setGroups(res.installments);
      setProjections(res.invoice_projections);
    });
  }, [refreshKey]);

  async function handleAdvance(e: React.FormEvent) {
    e.preventDefault();
    if (!advancing) return;
    await api.advanceInstallment(advancing.id, parseBRLToCents(discountStr));
    setAdvancing(null);
    setDiscountStr('');
    triggerRefresh();
  }

  async function handleCancel(id: string, futureOnly: boolean) {
    const msg = futureOnly
      ? 'Cancelar apenas as parcelas futuras deste parcelamento?'
      : 'Excluir este parcelamento inteiro (incluindo parcelas passadas)?';
    if (!confirm(msg)) return;
    await api.deleteInstallment(id, futureOnly);
    triggerRefresh();
  }

  return (
    <div className="space-y-6">
      <div>
        <h1 className="text-2xl font-bold tracking-tight text-zinc-100">Parcelamentos & Faturas</h1>
        <p className="text-sm text-zinc-400">
          Comprometimento futuro nos cartões de crédito e gestão de parcelas
        </p>
      </div>

      {/* 6-month Invoice Projection */}
      <div className="rounded-2xl border border-zinc-800 bg-[#18181b] p-5">
        <h2 className="mb-4 text-sm font-semibold text-zinc-200">
          Projeção de Faturas (Próximos 6 meses)
        </h2>
        <div className="h-56 w-full">
          <ResponsiveContainer width="100%" height="100%">
            <BarChart
              data={projections.map((p) => ({
                name: formatShortMonth(p.month),
                Fatura: p.total_cents / 100,
              }))}
            >
              <CartesianGrid strokeDasharray="3 3" stroke="#27272a" vertical={false} />
              <XAxis dataKey="name" stroke="#71717a" fontSize={12} tickLine={false} />
              <YAxis stroke="#71717a" fontSize={12} tickLine={false} />
              <Tooltip
                contentStyle={{
                  backgroundColor: '#18181b',
                  borderColor: '#27272a',
                  borderRadius: '12px',
                  fontSize: '12px',
                }}
                formatter={(value: number) =>
                  value.toLocaleString('pt-BR', { style: 'currency', currency: 'BRL' })
                }
              />
              <Bar dataKey="Fatura" fill="#f43f5e" radius={[6, 6, 0, 0]} />
            </BarChart>
          </ResponsiveContainer>
        </div>
      </div>

      {/* Active Installments */}
      <div className="space-y-3">
        {groups.length === 0 ? (
          <div className="rounded-2xl border border-dashed border-zinc-800 p-10 text-center text-sm text-zinc-500">
            Nenhuma compra parcelada cadastrada. Use "+ Novo Lançamento" → Parcelado ou envie via Telegram!
          </div>
        ) : (
          groups.map((g) => (
            <div
              key={g.id}
              className="flex flex-col justify-between gap-4 rounded-2xl border border-zinc-800 bg-[#18181b] p-5 sm:flex-row sm:items-center"
            >
              <div>
                <div className="flex items-center gap-2">
                  <h3 className="font-semibold text-zinc-100">{g.description}</h3>
                  <span className="rounded-full bg-zinc-800 px-2.5 py-0.5 text-xs font-medium text-zinc-300">
                    {g.paid_installments}/{g.total_installments}
                  </span>
                </div>
                <p className="mt-1 text-xs text-zinc-400">
                  {g.account_name} • Início {formatDateBR(g.first_occurred_at)} • Parcela ~{formatBRL(g.installment_cents)}
                </p>
              </div>

              <div className="flex items-center gap-4">
                <div className="text-right">
                  <div className="text-xs text-zinc-400">Restante ({g.remaining_installments}x)</div>
                  <div className="text-base font-bold text-rose-400">{formatBRL(g.remaining_cents)}</div>
                </div>
                <div className="flex gap-1.5">
                  {g.remaining_installments > 0 && (
                    <button
                      onClick={() => setAdvancing(g)}
                      title="Antecipar parcelas futuras"
                      className="flex items-center gap-1 rounded-xl bg-emerald-500/15 px-3 py-2 text-xs font-medium text-emerald-400 hover:bg-emerald-500/25"
                    >
                      <FastForward className="h-3.5 w-3.5" /> Antecipar
                    </button>
                  )}
                  <button
                    onClick={() => handleCancel(g.id, true)}
                    title="Cancelar parcelas futuras"
                    className="rounded-xl bg-zinc-800 px-2.5 py-2 text-xs text-amber-300 hover:bg-zinc-700"
                  >
                    Cancelar futuras
                  </button>
                  <button
                    onClick={() => handleCancel(g.id, false)}
                    title="Excluir tudo"
                    className="rounded-xl bg-zinc-800 p-2 text-zinc-400 hover:bg-rose-500/15 hover:text-rose-400"
                  >
                    <Trash2 className="h-4 w-4" />
                  </button>
                </div>
              </div>
            </div>
          ))
        )}
      </div>

      {advancing && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/75 p-4">
          <form
            onSubmit={handleAdvance}
            className="w-full max-w-md space-y-4 rounded-2xl border border-zinc-800 bg-[#18181b] p-6"
          >
            <h2 className="text-lg font-semibold text-zinc-100">Antecipar {advancing.description}</h2>
            <p className="text-xs text-zinc-400">
              Restam {advancing.remaining_installments} parcela(s) somando {formatBRL(advancing.remaining_cents)}.
            </p>
            <div>
              <label className="mb-1 block text-xs text-zinc-400">Desconto de antecipação (R$, opcional)</label>
              <input
                value={discountStr}
                onChange={(e) => setDiscountStr(e.target.value)}
                placeholder="0,00"
                className="w-full rounded-xl border border-zinc-800 bg-zinc-950 px-3 py-2 text-sm text-zinc-100 outline-none"
              />
            </div>
            <div className="flex gap-2">
              <button
                type="button"
                onClick={() => setAdvancing(null)}
                className="flex-1 rounded-xl border border-zinc-700 py-2 text-sm text-zinc-300"
              >
                Cancelar
              </button>
              <button
                type="submit"
                className="flex-1 rounded-xl bg-emerald-500 py-2 text-sm font-semibold text-zinc-950"
              >
                Confirmar Antecipação
              </button>
            </div>
          </form>
        </div>
      )}
    </div>
  );
}
