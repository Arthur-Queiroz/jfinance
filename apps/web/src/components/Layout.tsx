import { useState } from 'react';
import { NavLink, Outlet, useNavigate } from 'react-router-dom';
import {
  LayoutDashboard,
  Receipt,
  PiggyBank,
  CreditCard,
  Repeat,
  Upload,
  Settings,
  Plus,
  LogOut,
  Sparkles,
  Send,
  X,
} from 'lucide-react';
import { api, clearToken } from '../lib/api';
import { TransactionModal } from './TransactionModal';

const NAV_ITEMS = [
  { to: '/', label: 'Dashboard', icon: LayoutDashboard },
  { to: '/transactions', label: 'Extrato', icon: Receipt },
  { to: '/savings', label: 'Caixinhas & Metas', icon: PiggyBank },
  { to: '/installments', label: 'Parcelamentos', icon: CreditCard },
  { to: '/recurring', label: 'Recorrências', icon: Repeat },
  { to: '/imports', label: 'Importar CSV/OFX/PDF', icon: Upload },
  { to: '/settings', label: 'Configurações', icon: Settings },
];

export function Layout() {
  const navigate = useNavigate();
  const [txModalOpen, setTxModalOpen] = useState(false);
  const [refreshKey, setRefreshKey] = useState(0);

  // Quick Gemini AI Assistant Drawer
  const [aiOpen, setAiOpen] = useState(false);
  const [aiInput, setAiInput] = useState('');
  const [aiLoading, setAiLoading] = useState(false);
  const [aiMessages, setAiMessages] = useState<{ role: 'user' | 'assistant'; text: string }[]>([
    {
      role: 'assistant',
      text: 'Olá! Sou o agente IA do JFinance. Mande gastos em linguagem natural (ex: "almoço 38,50 no vr") ou pergunte seus gastos e saldos.',
    },
  ]);

  function handleLogout() {
    clearToken();
    navigate('/auth');
  }

  async function handleSendAI(e: React.FormEvent) {
    e.preventDefault();
    const msg = aiInput.trim();
    if (!msg || aiLoading) return;
    setAiInput('');
    setAiMessages((prev) => [...prev, { role: 'user', text: msg }]);
    setAiLoading(true);
    try {
      const res = await api.aiChat(msg);
      setAiMessages((prev) => [...prev, { role: 'assistant', text: res.text }]);
      setRefreshKey((k) => k + 1);
    } catch (err) {
      setAiMessages((prev) => [
        ...prev,
        { role: 'assistant', text: '⚠️ ' + (err instanceof Error ? err.message : 'Erro na IA') },
      ]);
    } finally {
      setAiLoading(false);
    }
  }

  return (
    <div className="min-h-screen bg-[#09090b] text-zinc-100">
      {/* Desktop Sidebar */}
      <aside className="no-print fixed inset-y-0 left-0 z-30 hidden w-64 flex-col border-r border-zinc-800/80 bg-[#18181b]/95 lg:flex">
        <div className="flex items-center gap-2.5 px-6 py-5">
          <div className="flex h-9 w-9 items-center justify-center rounded-xl bg-emerald-500/15 font-bold text-emerald-400 ring-1 ring-emerald-500/30">
            JF
          </div>
          <div>
            <div className="text-base font-bold tracking-tight text-zinc-100">JFinance</div>
            <div className="text-[11px] text-zinc-400">Gestão Financeira IA</div>
          </div>
        </div>

        <div className="px-4 pb-3">
          <button
            onClick={() => setTxModalOpen(true)}
            className="flex w-full items-center justify-center gap-2 rounded-xl bg-emerald-500 py-2.5 text-sm font-semibold text-zinc-950 transition hover:bg-emerald-400"
          >
            <Plus className="h-4 w-4" />
            Novo Lançamento
          </button>
        </div>

        <nav className="flex-1 space-y-1 px-3 py-2">
          {NAV_ITEMS.map(({ to, label, icon: Icon }) => (
            <NavLink
              key={to}
              to={to}
              end={to === '/'}
              className={({ isActive }) =>
                `flex items-center gap-3 rounded-xl px-3 py-2.5 text-sm font-medium transition ${
                  isActive
                    ? 'bg-emerald-500/15 text-emerald-400 ring-1 ring-emerald-500/20'
                    : 'text-zinc-400 hover:bg-zinc-800/70 hover:text-zinc-100'
                }`
              }
            >
              <Icon className="h-4 w-4" />
              {label}
            </NavLink>
          ))}
        </nav>

        <div className="border-t border-zinc-800 p-3 space-y-1.5">
          <button
            onClick={() => setAiOpen(true)}
            className="flex w-full items-center gap-2.5 rounded-xl bg-zinc-900 px-3 py-2.5 text-sm font-medium text-emerald-400 ring-1 ring-zinc-800 transition hover:bg-zinc-800"
          >
            <Sparkles className="h-4 w-4" />
            Assistente IA (Gemini)
          </button>
          <button
            onClick={handleLogout}
            className="flex w-full items-center gap-2.5 rounded-xl px-3 py-2 text-sm text-zinc-400 transition hover:bg-zinc-800/60 hover:text-rose-400"
          >
            <LogOut className="h-4 w-4" />
            Sair
          </button>
        </div>
      </aside>

      {/* Main Content */}
      <main className="pb-24 lg:pb-8 lg:pl-64">
        <div className="mx-auto max-w-7xl px-4 py-6 sm:px-6 lg:px-8">
          <Outlet context={{ refreshKey, triggerRefresh: () => setRefreshKey((k) => k + 1) }} />
        </div>
      </main>

      {/* Mobile Floating Actions */}
      <div className="no-print fixed bottom-20 right-4 z-30 flex flex-col gap-2 lg:hidden">
        <button
          onClick={() => setAiOpen(true)}
          className="flex h-12 w-12 items-center justify-center rounded-full bg-zinc-900 text-emerald-400 shadow-lg ring-1 ring-emerald-500/40"
          aria-label="Assistente IA"
        >
          <Sparkles className="h-5 w-5" />
        </button>
        <button
          onClick={() => setTxModalOpen(true)}
          className="flex h-12 items-center gap-1.5 rounded-full bg-emerald-500 px-4 text-sm font-semibold text-zinc-950 shadow-lg"
        >
          <Plus className="h-4 w-4" />
          Lançar
        </button>
      </div>

      {/* Mobile Bottom Nav */}
      <nav className="no-print fixed inset-x-0 bottom-0 z-30 grid grid-cols-5 border-t border-zinc-800 bg-[#18181b]/95 px-2 py-2 backdrop-blur lg:hidden">
        {[NAV_ITEMS[0], NAV_ITEMS[1], NAV_ITEMS[2], NAV_ITEMS[3], NAV_ITEMS[6]].map(({ to, label, icon: Icon }) => (
          <NavLink
            key={to}
            to={to}
            end={to === '/'}
            className={({ isActive }) =>
              `flex flex-col items-center gap-1 rounded-lg py-1 text-[11px] font-medium ${
                isActive ? 'text-emerald-400' : 'text-zinc-400'
              }`
            }
          >
            <Icon className="h-5 w-5" />
            <span className="truncate">{label.split(' ')[0]}</span>
          </NavLink>
        ))}
      </nav>

      {/* Gemini AI Chat Drawer */}
      {aiOpen && (
        <div className="no-print fixed inset-0 z-50 flex justify-end bg-black/60 backdrop-blur-xs">
          <div className="flex h-full w-full max-w-md flex-col border-l border-zinc-800 bg-[#18181b] shadow-2xl">
            <div className="flex items-center justify-between border-b border-zinc-800 px-5 py-4">
              <div className="flex items-center gap-2">
                <Sparkles className="h-5 w-5 text-emerald-400" />
                <span className="font-semibold text-zinc-100">Agente IA — JFinance</span>
              </div>
              <button onClick={() => setAiOpen(false)} className="rounded-lg p-1 text-zinc-400 hover:bg-zinc-800">
                <X className="h-5 w-5" />
              </button>
            </div>
            <div className="flex-1 space-y-3 overflow-y-auto p-4">
              {aiMessages.map((m, idx) => (
                <div
                  key={idx}
                  className={`max-w-[85%] whitespace-pre-wrap rounded-2xl px-4 py-2.5 text-sm ${
                    m.role === 'user'
                      ? 'ml-auto bg-emerald-500 text-zinc-950 font-medium'
                      : 'bg-zinc-900 text-zinc-200 ring-1 ring-zinc-800'
                  }`}
                >
                  {m.text}
                </div>
              ))}
              {aiLoading && (
                <div className="w-fit rounded-2xl bg-zinc-900 px-4 py-2.5 text-sm text-zinc-400">
                  Pensando...
                </div>
              )}
            </div>
            <form onSubmit={handleSendAI} className="flex gap-2 border-t border-zinc-800 p-4">
              <input
                value={aiInput}
                onChange={(e) => setAiInput(e.target.value)}
                placeholder='Ex: "almoço 35 no vr" ou "quanto gastei hoje?"'
                className="flex-1 rounded-xl border border-zinc-800 bg-zinc-950 px-3 py-2 text-sm text-zinc-100 outline-none focus:border-emerald-500"
              />
              <button
                type="submit"
                disabled={aiLoading}
                className="flex items-center justify-center rounded-xl bg-emerald-500 px-3.5 text-zinc-950 transition hover:bg-emerald-400 disabled:opacity-50"
              >
                <Send className="h-4 w-4" />
              </button>
            </form>
          </div>
        </div>
      )}

      <TransactionModal
        open={txModalOpen}
        onClose={() => setTxModalOpen(false)}
        onSaved={() => setRefreshKey((k) => k + 1)}
      />
    </div>
  );
}
