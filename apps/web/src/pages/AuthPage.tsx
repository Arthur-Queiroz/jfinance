import { useEffect, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { Wallet } from 'lucide-react';
import { api, setToken } from '../lib/api';

export function AuthPage() {
  const navigate = useNavigate();
  const [needsSetup, setNeedsSetup] = useState(false);
  const [canSignup, setCanSignup] = useState(false);
  const [mode, setMode] = useState<'login' | 'setup'>('login');
  const [name, setName] = useState('');
  const [email, setEmail] = useState('');
  const [password, setPassword] = useState('');
  const [loading, setLoading] = useState(false);
  const [checking, setChecking] = useState(true);
  const [error, setError] = useState('');

  useEffect(() => {
    api
      .authStatus()
      .then((res) => {
        setNeedsSetup(res.needs_setup);
        setCanSignup(res.can_signup);
        if (res.needs_setup) setMode('setup');
      })
      .catch(() => {})
      .finally(() => setChecking(false));
  }, []);

  async function handleSubmit(e: React.FormEvent) {
    e.preventDefault();
    setError('');
    setLoading(true);
    try {
      const res =
        mode === 'setup'
          ? await api.setup({ name, email, password })
          : await api.login({ email, password });
      setToken(res.token);
      navigate('/');
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Erro de autenticação');
    } finally {
      setLoading(false);
    }
  }

  return (
    <div className="flex min-h-screen items-center justify-center bg-[#09090b] px-4">
      <div className="w-full max-w-md rounded-2xl border border-zinc-800 bg-[#18181b] p-8 shadow-2xl">
        <div className="mb-6 flex flex-col items-center text-center">
          <div className="mb-3 flex h-12 w-12 items-center justify-center rounded-2xl bg-emerald-500/15 text-emerald-400 ring-1 ring-emerald-500/30">
            <Wallet className="h-6 w-6" />
          </div>
          <h1 className="text-2xl font-bold tracking-tight text-zinc-100">JFinance</h1>
          <p className="mt-1 text-sm text-zinc-400">
            {checking
              ? 'Verificando sistema...'
              : mode === 'setup'
                ? 'Configure sua conta proprietária para começar'
                : 'Entre na sua conta pessoal'}
          </p>
        </div>

        <form onSubmit={handleSubmit} className="space-y-4">
          {mode === 'setup' && (
            <div>
              <label className="mb-1 block text-xs text-zinc-400">Seu nome</label>
              <input
                required
                value={name}
                onChange={(e) => setName(e.target.value)}
                placeholder="Arthur"
                className="w-full rounded-xl border border-zinc-800 bg-zinc-950 px-3.5 py-2.5 text-sm text-zinc-100 outline-none focus:border-emerald-500"
              />
            </div>
          )}

          <div>
            <label className="mb-1 block text-xs text-zinc-400">E-mail</label>
            <input
              type="email"
              required
              value={email}
              onChange={(e) => setEmail(e.target.value)}
              placeholder="voce@exemplo.com"
              className="w-full rounded-xl border border-zinc-800 bg-zinc-950 px-3.5 py-2.5 text-sm text-zinc-100 outline-none focus:border-emerald-500"
            />
          </div>

          <div>
            <label className="mb-1 block text-xs text-zinc-400">Senha</label>
            <input
              type="password"
              required
              minLength={6}
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              placeholder="••••••••"
              className="w-full rounded-xl border border-zinc-800 bg-zinc-950 px-3.5 py-2.5 text-sm text-zinc-100 outline-none focus:border-emerald-500"
            />
          </div>

          {error && <p className="rounded-lg bg-rose-500/10 px-3 py-2 text-xs text-rose-400">{error}</p>}

          <button
            type="submit"
            disabled={loading || checking}
            className="w-full rounded-xl bg-emerald-500 py-2.5 text-sm font-semibold text-zinc-950 transition hover:bg-emerald-400 disabled:opacity-50"
          >
            {loading ? 'Aguarde...' : mode === 'setup' ? 'Criar Conta & Iniciar' : 'Entrar'}
          </button>
        </form>

        {!needsSetup && canSignup && (
          <div className="mt-4 text-center">
            <button
              onClick={() => setMode(mode === 'login' ? 'setup' : 'login')}
              className="text-xs text-zinc-400 hover:text-emerald-400"
            >
              {mode === 'login' ? 'Criar nova conta' : 'Já tenho conta — Entrar'}
            </button>
          </div>
        )}
      </div>
    </div>
  );
}
