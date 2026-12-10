import { useEffect, useState } from 'react';
import { Link, useOutletContext } from 'react-router-dom';
import {
  ChevronLeft,
  ChevronRight,
  Download,
  Printer,
  AlertTriangle,
  Wallet,
  UtensilsCrossed,
  PiggyBank,
  CreditCard,
  TrendingUp,
  TrendingDown,
} from 'lucide-react';
import {
  ResponsiveContainer,
  BarChart,
  Bar,
  XAxis,
  YAxis,
  Tooltip,
  CartesianGrid,
} from 'recharts';
import { api, DashboardData, downloadReportCSV } from '../lib/api';
import { currentYYYYMM, formatBRL, formatMonthLabel, formatShortMonth, shiftMonth } from '../lib/format';

export function DashboardPage() {
  const { refreshKey } = useOutletContext<{ refreshKey: number }>();
  const [month, setMonth] = useState(currentYYYYMM());
  const [data, setData] = useState<DashboardData | null>(null);
  const [loading, setLoading] = useState(true);

  useEffect(() => {
    setLoading(true);
    api
      .getDashboard(month)
      .then(setData)
      .finally(() => setLoading(false));
  }, [month, refreshKey]);

  const totalOpenInvoice = data?.credit_cards.reduce((s, c) => s + c.open_invoice_cents, 0) ?? 0;
  const totalNextInvoice = data?.credit_cards.reduce((s, c) => s + c.next_invoice_cents, 0) ?? 0;

  return (
    <div className="space-y-6">
      {/* Header */}
      <div className="flex flex-col gap-4 sm:flex-row sm:items-center sm:justify-between">
        <div>
          <h1 className="text-2xl font-bold tracking-tight text-zinc-100">Dashboard</h1>
          <p className="text-sm text-zinc-400">Visão consolidada do seu mês financeiro</p>
        </div>

        <div className="no-print flex flex-wrap items-center gap-2">
          <div className="flex items-center rounded-xl border border-zinc-800 bg-[#18181b] p-1">
            <button
              onClick={() => setMonth((m) => shiftMonth(m, -1))}
              className="rounded-lg p-1.5 text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100"
            >
              <ChevronLeft className="h-4 w-4" />
            </button>
            <span className="min-w-32 text-center text-sm font-medium text-zinc-100">
              {formatMonthLabel(month)}
            </span>
            <button
              onClick={() => setMonth((m) => shiftMonth(m, 1))}
              className="rounded-lg p-1.5 text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100"
            >
              <ChevronRight className="h-4 w-4" />
            </button>
          </div>

          <button
            onClick={() => downloadReportCSV({ month })}
            className="flex items-center gap-1.5 rounded-xl border border-zinc-800 bg-[#18181b] px-3 py-2 text-xs font-medium text-zinc-200 hover:bg-zinc-800"
          >
            <Download className="h-3.5 w-3.5" />
            CSV
          </button>
          <button
            onClick={() => window.print()}
            className="flex items-center gap-1.5 rounded-xl border border-zinc-800 bg-[#18181b] px-3 py-2 text-xs font-medium text-zinc-200 hover:bg-zinc-800"
          >
            <Printer className="h-3.5 w-3.5" />
            PDF
          </button>
        </div>
      </div>

      {/* Pending Review Banner */}
      {data && data.pending_review_count > 0 && (
        <Link
          to="/transactions?status=pending_review"
          className="flex items-center justify-between rounded-xl border border-amber-500/30 bg-amber-500/10 px-4 py-3 text-sm text-amber-300 transition hover:bg-amber-500/15"
        >
          <div className="flex items-center gap-2.5">
            <AlertTriangle className="h-4 w-4 shrink-0" />
            <span>
              Você tem <strong>{data.pending_review_count}</strong> lançamento(s) aguardando revisão.
            </span>
          </div>
          <span className="text-xs font-semibold underline">Revisar agora</span>
        </Link>
      )}

      {loading && !data ? (
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-4">
          {[1, 2, 3, 4].map((i) => (
            <div key={i} className="h-28 animate-pulse rounded-2xl bg-zinc-900" />
          ))}
        </div>
      ) : (
        data && (
          <>
            {/* Separated Balance Cards (Rule #2) */}
            <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-4">
              <div className="rounded-2xl border border-zinc-800 bg-[#18181b] p-5">
                <div className="flex items-center justify-between text-xs text-zinc-400">
                  <span>Saldo Líquido (Contas/Carteira)</span>
                  <Wallet className="h-4 w-4 text-emerald-400" />
                </div>
                <div className="mt-2 text-2xl font-bold text-emerald-400">
                  {formatBRL(data.liquid_balance_cents)}
                </div>
                <div className="mt-2 flex items-center gap-3 text-xs">
                  <span className="flex items-center gap-1 text-emerald-400/90">
                    <TrendingUp className="h-3 w-3" /> {formatBRL(data.monthly_income_cents)}
                  </span>
                  <span className="flex items-center gap-1 text-rose-400/90">
                    <TrendingDown className="h-3 w-3" /> {formatBRL(data.monthly_expense_cents)}
                  </span>
                </div>
              </div>

              <div className="rounded-2xl border border-zinc-800 bg-[#18181b] p-5">
                <div className="flex items-center justify-between text-xs text-zinc-400">
                  <span>Benefícios (VA / VR)</span>
                  <UtensilsCrossed className="h-4 w-4 text-teal-400" />
                </div>
                <div className="mt-2 text-2xl font-bold text-teal-300">
                  {formatBRL(data.benefits_balance_cents)}
                </div>
                <div className="mt-2 text-xs text-zinc-500">Separado do saldo líquido</div>
              </div>

              <div className="rounded-2xl border border-zinc-800 bg-[#18181b] p-5">
                <div className="flex items-center justify-between text-xs text-zinc-400">
                  <span>Total em Caixinhas</span>
                  <PiggyBank className="h-4 w-4 text-sky-400" />
                </div>
                <div className="mt-2 text-2xl font-bold text-sky-300">
                  {formatBRL(data.savings_total_cents)}
                </div>
                <div className="mt-2 text-xs text-zinc-500">
                  {data.savings_goals.length} meta(s) ativa(s)
                </div>
              </div>

              <div className="rounded-2xl border border-zinc-800 bg-[#18181b] p-5">
                <div className="flex items-center justify-between text-xs text-zinc-400">
                  <span>Fatura Atual (Cartões)</span>
                  <CreditCard className="h-4 w-4 text-rose-400" />
                </div>
                <div className="mt-2 text-2xl font-bold text-rose-400">
                  {formatBRL(totalOpenInvoice)}
                </div>
                <div className="mt-2 text-xs text-zinc-400">
                  Próxima prevista: <span className="text-zinc-200">{formatBRL(totalNextInvoice)}</span>
                </div>
              </div>
            </div>

            {/* Charts & Breakdown */}
            <div className="grid grid-cols-1 gap-6 lg:grid-cols-3">
              {/* 6-month Evolution */}
              <div className="rounded-2xl border border-zinc-800 bg-[#18181b] p-5 lg:col-span-2">
                <h2 className="mb-4 text-sm font-semibold text-zinc-200">
                  Receitas vs. Despesas (Últimos 6 meses)
                </h2>
                <div className="h-64 w-full">
                  <ResponsiveContainer width="100%" height="100%">
                    <BarChart
                      data={data.monthly_series.map((p) => ({
                        name: formatShortMonth(p.month),
                        Receitas: p.income_cents / 100,
                        Despesas: p.expense_cents / 100,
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
                      <Bar dataKey="Receitas" fill="#10b981" radius={[6, 6, 0, 0]} />
                      <Bar dataKey="Despesas" fill="#f43f5e" radius={[6, 6, 0, 0]} />
                    </BarChart>
                  </ResponsiveContainer>
                </div>
              </div>

              {/* Credit Cards & Savings */}
              <div className="space-y-6">
                <div className="rounded-2xl border border-zinc-800 bg-[#18181b] p-5">
                  <h2 className="mb-3 text-sm font-semibold text-zinc-200">Cartões de Crédito</h2>
                  {data.credit_cards.length === 0 ? (
                    <p className="text-xs text-zinc-500">
                      Nenhum cartão cadastrado.{' '}
                      <Link to="/settings" className="text-emerald-400 underline">
                        Adicionar em Configurações
                      </Link>
                    </p>
                  ) : (
                    <div className="space-y-3">
                      {data.credit_cards.map((cc) => (
                        <div key={cc.account_id} className="rounded-xl bg-zinc-900/70 p-3">
                          <div className="flex items-center justify-between">
                            <span className="text-sm font-medium text-zinc-200">{cc.name}</span>
                            <span className="text-sm font-semibold text-rose-400">
                              {formatBRL(cc.open_invoice_cents)}
                            </span>
                          </div>
                          <div className="mt-1 flex justify-between text-[11px] text-zinc-400">
                            <span>Fecha dia {cc.closing_day} • Vence dia {cc.due_day}</span>
                            <span>Próx: {formatBRL(cc.next_invoice_cents)}</span>
                          </div>
                        </div>
                      ))}
                    </div>
                  )}
                </div>

                <div className="rounded-2xl border border-zinc-800 bg-[#18181b] p-5">
                  <div className="mb-3 flex items-center justify-between">
                    <h2 className="text-sm font-semibold text-zinc-200">Caixinhas & Metas</h2>
                    <Link to="/savings" className="text-xs text-emerald-400 hover:underline">
                      Ver todas
                    </Link>
                  </div>
                  {data.savings_goals.length === 0 ? (
                    <p className="text-xs text-zinc-500">Nenhuma caixinha criada ainda.</p>
                  ) : (
                    <div className="space-y-3">
                      {data.savings_goals.slice(0, 3).map((g) => (
                        <div key={g.id}>
                          <div className="mb-1 flex justify-between text-xs">
                            <span className="font-medium text-zinc-200">{g.name}</span>
                            <span className="text-sky-300">{formatBRL(g.current_cents)}</span>
                          </div>
                          <div className="h-2 overflow-hidden rounded-full bg-zinc-800">
                            <div
                              className="h-full rounded-full bg-sky-400"
                              style={{ width: `${Math.min(100, g.progress_percent || 0)}%` }}
                            />
                          </div>
                        </div>
                      ))}
                    </div>
                  )}
                </div>
              </div>
            </div>

            {/* Category Breakdown & Budgets */}
            <div className="rounded-2xl border border-zinc-800 bg-[#18181b] p-5">
              <div className="mb-4 flex items-center justify-between">
                <h2 className="text-sm font-semibold text-zinc-200">
                  Despesas por Categoria & Orçamentos
                </h2>
                <Link to="/settings" className="text-xs text-emerald-400 hover:underline">
                  Gerenciar orçamentos
                </Link>
              </div>
              {data.by_category.length === 0 ? (
                <p className="text-sm text-zinc-500">Nenhuma despesa registrada neste mês.</p>
              ) : (
                <div className="grid grid-cols-1 gap-4 md:grid-cols-2">
                  {data.by_category.map((cb) => {
                    const pct = cb.percent_used ?? 0;
                    const barColor =
                      cb.limit_cents && pct >= 100
                        ? 'bg-rose-500'
                        : cb.limit_cents && pct >= 80
                          ? 'bg-amber-400'
                          : 'bg-emerald-500';
                    return (
                      <div key={cb.category_slug} className="rounded-xl bg-zinc-900/60 p-3.5">
                        <div className="flex items-center justify-between text-sm">
                          <div className="flex items-center gap-2">
                            <span
                              className="h-2.5 w-2.5 rounded-full"
                              style={{ backgroundColor: cb.category_color }}
                            />
                            <span className="font-medium text-zinc-200">{cb.category_name}</span>
                          </div>
                          <div className="text-right">
                            <span className="font-semibold text-zinc-100">
                              {formatBRL(cb.spent_cents)}
                            </span>
                            {cb.limit_cents ? (
                              <span className="ml-1.5 text-xs text-zinc-400">
                                / {formatBRL(cb.limit_cents)} ({pct.toFixed(0)}%)
                              </span>
                            ) : null}
                          </div>
                        </div>
                        {cb.limit_cents ? (
                          <div className="mt-2 h-2 overflow-hidden rounded-full bg-zinc-800">
                            <div
                              className={`h-full rounded-full transition-all ${barColor}`}
                              style={{ width: `${Math.min(100, pct)}%` }}
                            />
                          </div>
                        ) : null}
                      </div>
                    );
                  })}
                </div>
              )}
            </div>
          </>
        )
      )}
    </div>
  );
}
