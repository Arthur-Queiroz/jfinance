import { useEffect, useState } from 'react';
import { useOutletContext } from 'react-router-dom';
import { PiggyBank, Plus, ArrowUpRight, ArrowDownLeft, Sparkles, History } from 'lucide-react';
import { Account, api, SavingsGoal, SavingsMovement } from '../lib/api';
import { formatBRL, formatDateBR, parseBRLToCents } from '../lib/format';

export function SavingsPage() {
  const { refreshKey, triggerRefresh } = useOutletContext<{ refreshKey: number; triggerRefresh: () => void }>();
  const [goals, setGoals] = useState<SavingsGoal[]>([]);
  const [totalCents, setTotalCents] = useState(0);
  const [accounts, setAccounts] = useState<Account[]>([]);

  // New goal form
  const [showNew, setShowNew] = useState(false);
  const [name, setName] = useState('');
  const [institution, setInstitution] = useState('');
  const [targetStr, setTargetStr] = useState('');
  const [aliasesStr, setAliasesStr] = useState('');

  // Movement modal
  const [mvGoal, setMvGoal] = useState<SavingsGoal | null>(null);
  const [mvType, setMvType] = useState<'deposit' | 'withdraw' | 'yield'>('deposit');
  const [mvAmount, setMvAmount] = useState('');
  const [mvAccountId, setMvAccountId] = useState('');
  const [mvDesc, setMvDesc] = useState('');

  // History
  const [histGoal, setHistGoal] = useState<SavingsGoal | null>(null);
  const [movements, setMovements] = useState<SavingsMovement[]>([]);

  useEffect(() => {
    api.listSavings().then((res) => {
      setGoals(res.savings_goals);
      setTotalCents(res.total_cents);
    });
    api.listAccounts().then((res) => {
      setAccounts(res.accounts.filter((a) => a.type === 'checking' || a.type === 'wallet'));
    });
  }, [refreshKey]);

  async function handleCreateGoal(e: React.FormEvent) {
    e.preventDefault();
    await api.createSavings({
      name,
      institution: institution || null,
      target_cents: targetStr ? parseBRLToCents(targetStr) : null,
      aliases: aliasesStr
        .split(',')
        .map((s) => s.trim())
        .filter(Boolean),
    });
    setName('');
    setInstitution('');
    setTargetStr('');
    setAliasesStr('');
    setShowNew(false);
    triggerRefresh();
  }

  async function handleAddMovement(e: React.FormEvent) {
    e.preventDefault();
    if (!mvGoal) return;
    await api.addSavingsMovement(mvGoal.id, {
      type: mvType,
      amount_cents: parseBRLToCents(mvAmount),
      account_id: mvType === 'yield' ? null : mvAccountId || null,
      description: mvDesc,
    });
    setMvGoal(null);
    setMvAmount('');
    setMvDesc('');
    triggerRefresh();
  }

  async function openHistory(g: SavingsGoal) {
    setHistGoal(g);
    const res = await api.listSavingsMovements(g.id);
    setMovements(res.movements);
  }

  return (
    <div className="space-y-6">
      <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <div>
          <h1 className="text-2xl font-bold tracking-tight text-zinc-100">Caixinhas & Metas</h1>
          <p className="text-sm text-zinc-400">
            Total reservado: <strong className="text-sky-300">{formatBRL(totalCents)}</strong> (separado do saldo líquido)
          </p>
        </div>
        <button
          onClick={() => setShowNew((v) => !v)}
          className="flex items-center gap-1.5 rounded-xl bg-emerald-500 px-4 py-2 text-sm font-semibold text-zinc-950 hover:bg-emerald-400"
        >
          <Plus className="h-4 w-4" />
          Nova Caixinha
        </button>
      </div>

      {showNew && (
        <form
          onSubmit={handleCreateGoal}
          className="grid grid-cols-1 gap-3 rounded-2xl border border-zinc-800 bg-[#18181b] p-5 sm:grid-cols-2 lg:grid-cols-5"
        >
          <input
            required
            value={name}
            onChange={(e) => setName(e.target.value)}
            placeholder="Nome (ex: Reserva de Emergência)"
            className="rounded-xl border border-zinc-800 bg-zinc-950 px-3 py-2 text-sm text-zinc-100 outline-none"
          />
          <input
            value={institution}
            onChange={(e) => setInstitution(e.target.value)}
            placeholder="Instituição (ex: Nubank)"
            className="rounded-xl border border-zinc-800 bg-zinc-950 px-3 py-2 text-sm text-zinc-100 outline-none"
          />
          <input
            value={targetStr}
            onChange={(e) => setTargetStr(e.target.value)}
            placeholder="Meta R$ (opcional)"
            className="rounded-xl border border-zinc-800 bg-zinc-950 px-3 py-2 text-sm text-zinc-100 outline-none"
          />
          <input
            value={aliasesStr}
            onChange={(e) => setAliasesStr(e.target.value)}
            placeholder="Apelidos IA (ex: emergencia, caixinha)"
            className="rounded-xl border border-zinc-800 bg-zinc-950 px-3 py-2 text-sm text-zinc-100 outline-none"
          />
          <button
            type="submit"
            className="rounded-xl bg-emerald-500 py-2 text-sm font-semibold text-zinc-950 hover:bg-emerald-400"
          >
            Criar
          </button>
        </form>
      )}

      {goals.length === 0 ? (
        <div className="rounded-2xl border border-dashed border-zinc-800 p-10 text-center text-sm text-zinc-500">
          Nenhuma caixinha criada ainda. Crie sua Reserva de Emergência ou meta de viagem!
        </div>
      ) : (
        <div className="grid grid-cols-1 gap-4 md:grid-cols-2 lg:grid-cols-3">
          {goals.map((g) => (
            <div key={g.id} className="flex flex-col justify-between rounded-2xl border border-zinc-800 bg-[#18181b] p-5">
              <div>
                <div className="flex items-start justify-between">
                  <div>
                    <h3 className="font-semibold text-zinc-100">{g.name}</h3>
                    {g.institution && <span className="text-xs text-zinc-400">{g.institution}</span>}
                  </div>
                  <PiggyBank className="h-5 w-5 text-sky-400" />
                </div>

                <div className="mt-4 text-2xl font-bold text-sky-300">{formatBRL(g.current_cents)}</div>
                {g.target_cents ? (
                  <div className="mt-2">
                    <div className="mb-1 flex justify-between text-xs text-zinc-400">
                      <span>Meta: {formatBRL(g.target_cents)}</span>
                      <span>{g.progress_percent.toFixed(1)}%</span>
                    </div>
                    <div className="h-2 overflow-hidden rounded-full bg-zinc-800">
                      <div
                        className="h-full rounded-full bg-sky-400"
                        style={{ width: `${Math.min(100, g.progress_percent)}%` }}
                      />
                    </div>
                  </div>
                ) : null}
              </div>

              <div className="mt-5 flex flex-wrap gap-1.5">
                <button
                  onClick={() => {
                    setMvGoal(g);
                    setMvType('deposit');
                  }}
                  className="flex flex-1 items-center justify-center gap-1 rounded-xl bg-emerald-500/15 py-2 text-xs font-medium text-emerald-400 hover:bg-emerald-500/25"
                >
                  <ArrowUpRight className="h-3.5 w-3.5" /> Aportar
                </button>
                <button
                  onClick={() => {
                    setMvGoal(g);
                    setMvType('withdraw');
                  }}
                  className="flex flex-1 items-center justify-center gap-1 rounded-xl bg-rose-500/15 py-2 text-xs font-medium text-rose-400 hover:bg-rose-500/25"
                >
                  <ArrowDownLeft className="h-3.5 w-3.5" /> Resgatar
                </button>
                <button
                  onClick={() => {
                    setMvGoal(g);
                    setMvType('yield');
                  }}
                  className="rounded-xl bg-zinc-800 px-2.5 py-2 text-xs text-amber-300 hover:bg-zinc-700"
                  title="Registrar rendimento"
                >
                  <Sparkles className="h-3.5 w-3.5" />
                </button>
                <button
                  onClick={() => openHistory(g)}
                  className="rounded-xl bg-zinc-800 px-2.5 py-2 text-xs text-zinc-300 hover:bg-zinc-700"
                  title="Histórico"
                >
                  <History className="h-3.5 w-3.5" />
                </button>
              </div>
            </div>
          ))}
        </div>
      )}

      {/* Movement Modal */}
      {mvGoal && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/75 p-4">
          <form
            onSubmit={handleAddMovement}
            className="w-full max-w-md space-y-4 rounded-2xl border border-zinc-800 bg-[#18181b] p-6"
          >
            <h2 className="text-lg font-semibold text-zinc-100">
              {mvType === 'deposit' ? 'Aportar em' : mvType === 'withdraw' ? 'Resgatar de' : 'Rendimento em'}{' '}
              {mvGoal.name}
            </h2>
            <input
              required
              value={mvAmount}
              onChange={(e) => setMvAmount(e.target.value)}
              placeholder="Valor R$ (ex: 500,00)"
              className="w-full rounded-xl border border-zinc-800 bg-zinc-950 px-3 py-2 text-sm text-zinc-100 outline-none"
            />
            {mvType !== 'yield' && (
              <select
                value={mvAccountId}
                onChange={(e) => setMvAccountId(e.target.value)}
                className="w-full rounded-xl border border-zinc-800 bg-zinc-950 px-3 py-2 text-sm text-zinc-100 outline-none"
              >
                <option value="">Sem vincular conta (ajuste direto)</option>
                {accounts.map((a) => (
                  <option key={a.id} value={a.id}>
                    {a.name}
                  </option>
                ))}
              </select>
            )}
            <input
              value={mvDesc}
              onChange={(e) => setMvDesc(e.target.value)}
              placeholder="Descrição (opcional)"
              className="w-full rounded-xl border border-zinc-800 bg-zinc-950 px-3 py-2 text-sm text-zinc-100 outline-none"
            />
            <div className="flex gap-2">
              <button
                type="button"
                onClick={() => setMvGoal(null)}
                className="flex-1 rounded-xl border border-zinc-700 py-2 text-sm text-zinc-300"
              >
                Cancelar
              </button>
              <button
                type="submit"
                className="flex-1 rounded-xl bg-emerald-500 py-2 text-sm font-semibold text-zinc-950"
              >
                Confirmar
              </button>
            </div>
          </form>
        </div>
      )}

      {/* History Modal */}
      {histGoal && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/75 p-4">
          <div className="w-full max-w-lg rounded-2xl border border-zinc-800 bg-[#18181b] p-6">
            <div className="mb-4 flex items-center justify-between">
              <h2 className="text-lg font-semibold text-zinc-100">Histórico — {histGoal.name}</h2>
              <button onClick={() => setHistGoal(null)} className="text-xs text-zinc-400 hover:text-zinc-200">
                Fechar
              </button>
            </div>
            <div className="max-h-80 space-y-2 overflow-y-auto">
              {movements.length === 0 ? (
                <p className="text-sm text-zinc-500">Nenhuma movimentação registrada.</p>
              ) : (
                movements.map((m) => (
                  <div key={m.id} className="flex items-center justify-between rounded-xl bg-zinc-900/70 px-3.5 py-2.5 text-sm">
                    <div>
                      <div className="font-medium text-zinc-200">{m.description}</div>
                      <div className="text-xs text-zinc-500">
                        {formatDateBR(m.occurred_at)} {m.account_name ? `• ${m.account_name}` : ''}
                      </div>
                    </div>
                    <span
                      className={`font-semibold ${
                        m.type === 'withdraw' ? 'text-rose-400' : 'text-emerald-400'
                      }`}
                    >
                      {m.type === 'withdraw' ? '- ' : '+ '}
                      {formatBRL(m.amount_cents)}
                    </span>
                  </div>
                ))
              )}
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
