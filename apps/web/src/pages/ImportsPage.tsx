import { useEffect, useState } from 'react';
import { useOutletContext } from 'react-router-dom';
import { Upload, AlertTriangle, CheckCircle2 } from 'lucide-react';
import { Account, api, Category, ImportBatch, ImportPreviewItem } from '../lib/api';
import { formatBRL, formatDateBR } from '../lib/format';

interface EditablePreview extends ImportPreviewItem {
  skip: boolean;
  category_id: string;
}

export function ImportsPage() {
  const { triggerRefresh } = useOutletContext<{ triggerRefresh: () => void }>();
  const [accounts, setAccounts] = useState<Account[]>([]);
  const [categories, setCategories] = useState<Category[]>([]);
  const [batches, setBatches] = useState<ImportBatch[]>([]);
  const [accountId, setAccountId] = useState('');
  const [file, setFile] = useState<File | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState('');

  const [previewMeta, setPreviewMeta] = useState<{ filename: string; format: string } | null>(null);
  const [items, setItems] = useState<EditablePreview[]>([]);
  const [resultMsg, setResultMsg] = useState('');

  useEffect(() => {
    Promise.all([api.listAccounts(), api.listCategories(), api.listImports()]).then(([a, c, imp]) => {
      setAccounts(a.accounts);
      setCategories(c.categories);
      setBatches(imp.imports);
      if (a.accounts.length > 0) setAccountId(a.accounts[0].id);
    });
  }, []);

  async function handlePreview(e: React.FormEvent) {
    e.preventDefault();
    if (!file || !accountId) return;
    setError('');
    setResultMsg('');
    setLoading(true);
    try {
      const res = await api.previewImport(accountId, file);
      if (res.items.length === 0) {
        setError('Nenhum lançamento encontrado neste arquivo. Verifique se é um extrato válido.');
        setItems([]);
        setPreviewMeta(null);
        return;
      }
      setPreviewMeta({ filename: res.filename, format: res.format });
      setItems(
        res.items.map((it) => ({
          ...it,
          skip: it.is_duplicate,
          category_id: it.suggested_category_id || '',
        })),
      );
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Erro ao processar arquivo');
    } finally {
      setLoading(false);
    }
  }

  async function handleConfirm() {
    if (!previewMeta) return;
    setLoading(true);
    setError('');
    try {
      const res = await api.confirmImport({
        account_id: accountId,
        filename: previewMeta.filename,
        format: previewMeta.format,
        items: items.map((it) => ({
          occurred_at: it.occurred_at,
          description: it.description,
          amount_cents: it.amount_cents,
          type: it.type,
          category_id: it.category_id || null,
          external_hash: it.external_hash,
          confidence: it.confidence,
          skip: it.skip,
        })),
      });
      setResultMsg(`✅ Importação concluída: ${res.imported_rows} lançamentos salvos, ${res.skipped_dups} ignorados.`);
      setItems([]);
      setPreviewMeta(null);
      setFile(null);
      const imp = await api.listImports();
      setBatches(imp.imports);
      triggerRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Erro ao confirmar importação');
    } finally {
      setLoading(false);
    }
  }

  return (
    <div className="space-y-6">
      <div>
        <h1 className="text-2xl font-bold tracking-tight text-zinc-100">Importar Extrato / Fatura (CSV / OFX / PDF)</h1>
        <p className="text-sm text-zinc-400">
          Suporte a CSV, OFX e faturas em PDF (via Gemini IA), com detecção automática de duplicatas
        </p>
      </div>

      <form
        onSubmit={handlePreview}
        className="flex flex-col gap-4 rounded-2xl border border-zinc-800 bg-[#18181b] p-5 sm:flex-row sm:items-end"
      >
        <div className="flex-1">
          <label className="mb-1 block text-xs text-zinc-400">Conta / Cartão de Destino</label>
          <select
            value={accountId}
            onChange={(e) => setAccountId(e.target.value)}
            className="w-full rounded-xl border border-zinc-800 bg-zinc-950 px-3 py-2.5 text-sm text-zinc-100"
          >
            {accounts.map((a) => (
              <option key={a.id} value={a.id}>
                {a.name}
              </option>
            ))}
          </select>
        </div>

        <div className="flex-1">
          <label className="mb-1 block text-xs text-zinc-400">Arquivo .csv, .ofx ou .pdf (fatura)</label>
          <input
            type="file"
            accept=".csv,.ofx,.pdf"
            onChange={(e) => setFile(e.target.files?.[0] || null)}
            className="w-full rounded-xl border border-zinc-800 bg-zinc-950 px-3 py-2 text-sm text-zinc-300 file:mr-3 file:rounded-lg file:border-0 file:bg-zinc-800 file:px-3 file:py-1 file:text-xs file:text-zinc-200"
          />
        </div>

        <button
          type="submit"
          disabled={loading || !file || !accountId}
          className="flex items-center justify-center gap-2 rounded-xl bg-emerald-500 px-5 py-2.5 text-sm font-semibold text-zinc-950 hover:bg-emerald-400 disabled:opacity-50"
        >
          <Upload className="h-4 w-4" />
          {loading ? 'Analisando...' : 'Analisar Extrato'}
        </button>
      </form>

      {error && <div className="rounded-xl bg-rose-500/10 p-3 text-sm text-rose-400">{error}</div>}
      {resultMsg && (
        <div className="flex items-center gap-2 rounded-xl bg-emerald-500/10 p-3 text-sm text-emerald-400">
          <CheckCircle2 className="h-4 w-4" />
          {resultMsg}
        </div>
      )}

      {/* Preview Table */}
      {items.length > 0 && (
        <div className="space-y-4 rounded-2xl border border-zinc-800 bg-[#18181b] p-5">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div>
              <h2 className="font-semibold text-zinc-100">
                Pré-visualização ({items.filter((i) => !i.skip).length} de {items.length} selecionados)
              </h2>
              <p className="text-xs text-zinc-400">
                Linhas em âmbar foram sinalizadas como possíveis duplicatas e já vêm desmarcadas.
              </p>
            </div>
            <button
              onClick={handleConfirm}
              disabled={loading}
              className="rounded-xl bg-emerald-500 px-5 py-2 text-sm font-semibold text-zinc-950 hover:bg-emerald-400 disabled:opacity-50"
            >
              Confirmar Importação
            </button>
          </div>

          <div className="overflow-x-auto">
            <table className="w-full text-left text-sm">
              <thead className="border-b border-zinc-800 text-xs text-zinc-400">
                <tr>
                  <th className="px-3 py-2">Importar</th>
                  <th className="px-3 py-2">Data</th>
                  <th className="px-3 py-2">Descrição</th>
                  <th className="px-3 py-2">Categoria (IA / Regras)</th>
                  <th className="px-3 py-2 text-right">Valor</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-zinc-800/70">
                {items.map((it, idx) => (
                  <tr
                    key={idx}
                    className={it.is_duplicate ? 'bg-amber-500/10' : ''}
                  >
                    <td className="px-3 py-2.5">
                      <input
                        type="checkbox"
                        checked={!it.skip}
                        onChange={(e) =>
                          setItems((prev) =>
                            prev.map((row, i) => (i === idx ? { ...row, skip: !e.target.checked } : row)),
                          )
                        }
                        className="accent-emerald-500"
                      />
                    </td>
                    <td className="whitespace-nowrap px-3 py-2.5 text-xs text-zinc-400">
                      {formatDateBR(it.occurred_at)}
                    </td>
                    <td className="px-3 py-2.5">
                      <div className="font-medium text-zinc-100">{it.description}</div>
                      {it.is_duplicate && (
                        <div className="mt-0.5 flex items-center gap-1 text-[11px] text-amber-300">
                          <AlertTriangle className="h-3 w-3" />
                          {it.duplicate_reason === 'exact_hash'
                            ? 'Já importado anteriormente'
                            : 'Provável duplicata (±2 dias e mesmo valor)'}
                        </div>
                      )}
                    </td>
                    <td className="px-3 py-2.5">
                      <select
                        value={it.category_id}
                        onChange={(e) =>
                          setItems((prev) =>
                            prev.map((row, i) => (i === idx ? { ...row, category_id: e.target.value } : row)),
                          )
                        }
                        className="rounded-lg border border-zinc-800 bg-zinc-950 px-2 py-1 text-xs text-zinc-200"
                      >
                        <option value="">Sem categoria</option>
                        {categories.map((c) => (
                          <option key={c.id} value={c.id}>
                            {c.name}
                          </option>
                        ))}
                      </select>
                      {it.categorized_by !== 'none' && (
                        <span className="ml-2 text-[10px] uppercase text-zinc-500">{it.categorized_by}</span>
                      )}
                    </td>
                    <td
                      className={`whitespace-nowrap px-3 py-2.5 text-right font-semibold ${
                        it.type === 'income' ? 'text-emerald-400' : 'text-rose-400'
                      }`}
                    >
                      {it.type === 'expense' ? '- ' : '+ '}
                      {formatBRL(it.amount_cents)}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>
      )}

      {/* History */}
      <div className="rounded-2xl border border-zinc-800 bg-[#18181b] p-5">
        <h2 className="mb-3 text-sm font-semibold text-zinc-200">Histórico de Importações</h2>
        {batches.length === 0 ? (
          <p className="text-xs text-zinc-500">Nenhum extrato importado ainda.</p>
        ) : (
          <div className="space-y-2">
            {batches.map((b) => (
              <div
                key={b.id}
                className="flex flex-wrap items-center justify-between gap-2 rounded-xl bg-zinc-900/70 px-4 py-3 text-xs"
              >
                <div>
                  <span className="font-medium text-zinc-200">{b.filename}</span>
                  <span className="ml-2 uppercase text-zinc-500">{b.format}</span>
                  <span className="ml-2 text-zinc-400">• {b.account_name}</span>
                </div>
                <div className="text-zinc-400">
                  <span className="text-emerald-400">{b.imported_rows} importados</span> •{' '}
                  <span className="text-amber-300">{b.skipped_dups} ignorados</span>
                </div>
              </div>
            ))}
          </div>
        )}
      </div>
    </div>
  );
}
