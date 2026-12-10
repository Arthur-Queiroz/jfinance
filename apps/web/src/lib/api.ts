const TOKEN_KEY = 'jfinance_token';

export function getToken(): string | null {
  return localStorage.getItem(TOKEN_KEY);
}

export function setToken(token: string) {
  localStorage.setItem(TOKEN_KEY, token);
}

export function clearToken() {
  localStorage.removeItem(TOKEN_KEY);
}

export interface Preferences {
  theme?: string;
  default_checking_account_id?: string;
  default_credit_card_id?: string;
  notify_budget_80pct?: boolean;
}

export interface User {
  id: string;
  name: string;
  email: string;
  role: string;
  daily_request_limit: number;
  monthly_token_limit: number;
  preferences: Preferences;
}

export interface AIUsageSummary {
  daily_requests: number;
  daily_request_limit: number;
  monthly_tokens: number;
  monthly_token_limit: number;
}

export interface Account {
  id: string;
  name: string;
  type: 'checking' | 'wallet' | 'credit_card' | 'benefit_card';
  subtype?: string | null;
  initial_cents: number;
  closing_day?: number | null;
  due_day?: number | null;
  aliases: string[];
  is_archived: boolean;
  current_balance_cents: number;
  open_invoice_cents?: number;
  next_invoice_cents?: number;
  open_invoice_month?: string;
  next_invoice_month?: string;
}

export interface Category {
  id: string;
  name: string;
  slug: string;
  type: 'expense' | 'income';
  icon: string;
  color: string;
  keywords: string[];
}

export interface Transaction {
  id: string;
  account_id: string;
  account_name: string;
  account_type: string;
  transfer_account_id?: string | null;
  category_id?: string | null;
  category_name?: string | null;
  category_slug?: string | null;
  category_color?: string | null;
  installment_group_id?: string | null;
  installment_number?: number | null;
  total_installments?: number | null;
  type: 'expense' | 'income' | 'transfer';
  is_reimbursement: boolean;
  amount_cents: number;
  description: string;
  occurred_at: string;
  invoice_month?: string | null;
  source: 'manual' | 'telegram' | 'whatsapp' | 'import' | 'recurring';
  status: 'confirmed' | 'pending_review';
  ai_confidence?: number | null;
}

export interface InstallmentGroup {
  id: string;
  account_id: string;
  account_name: string;
  category_id?: string | null;
  category_name?: string | null;
  description: string;
  total_cents: number;
  total_installments: number;
  first_occurred_at: string;
  paid_installments: number;
  remaining_installments: number;
  remaining_cents: number;
  installment_cents: number;
}

export interface RecurringRule {
  id: string;
  account_id: string;
  account_name: string;
  category_id?: string | null;
  category_name?: string | null;
  type: 'income' | 'expense';
  description: string;
  amount_cents: number;
  schedule_type: 'day_of_month' | 'fifth_business_day';
  day_of_month?: number | null;
  next_run_date: string;
  auto_confirm: boolean;
  is_active: boolean;
}

export interface SavingsGoal {
  id: string;
  name: string;
  institution?: string | null;
  target_cents?: number | null;
  current_cents: number;
  target_date?: string | null;
  aliases: string[];
  is_archived: boolean;
  progress_percent: number;
}

export interface SavingsMovement {
  id: string;
  goal_id: string;
  account_id?: string | null;
  account_name?: string | null;
  type: 'deposit' | 'withdraw' | 'yield';
  amount_cents: number;
  description: string;
  occurred_at: string;
  source: string;
}

export interface Budget {
  id: string;
  category_id: string;
  category_name: string;
  category_slug: string;
  category_color: string;
  month_ref: string;
  limit_cents: number;
  spent_cents: number;
  percent_used: number;
}

export interface DashboardData {
  month: string;
  liquid_balance_cents: number;
  benefits_balance_cents: number;
  savings_total_cents: number;
  monthly_income_cents: number;
  monthly_expense_cents: number;
  monthly_series: { month: string; income_cents: number; expense_cents: number }[];
  credit_cards: {
    account_id: string;
    name: string;
    closing_day?: number;
    due_day?: number;
    open_invoice_month: string;
    open_invoice_cents: number;
    next_invoice_month: string;
    next_invoice_cents: number;
  }[];
  by_category: {
    category_id?: string;
    category_name: string;
    category_slug: string;
    category_color: string;
    spent_cents: number;
    limit_cents?: number | null;
    percent_used?: number;
  }[];
  savings_goals: SavingsGoal[];
  pending_review_count: number;
}

export interface ImportPreviewItem {
  index: number;
  occurred_at: string;
  description: string;
  original_description: string;
  amount_cents: number;
  type: 'expense' | 'income';
  external_hash: string;
  is_duplicate: boolean;
  duplicate_reason?: string;
  suggested_category_id?: string | null;
  confidence: number;
  categorized_by: string;
}

export interface ImportBatch {
  id: string;
  account_id: string;
  account_name: string;
  filename: string;
  format: string;
  total_rows: number;
  imported_rows: number;
  skipped_dups: number;
  created_at: string;
}

export interface UserChannel {
  id: string;
  channel: string;
  external_id: string;
  metadata: { username?: string };
  is_active: boolean;
  created_at: string;
}

async function request<T>(path: string, options: RequestInit = {}): Promise<T> {
  const token = getToken();
  const headers: Record<string, string> = {
    ...(options.headers as Record<string, string> | undefined),
  };
  if (token) {
    headers['Authorization'] = `Bearer ${token}`;
  }
  if (!(options.body instanceof FormData) && !headers['Content-Type']) {
    headers['Content-Type'] = 'application/json';
  }

  const res = await fetch(`/api${path}`, { ...options, headers });
  if (res.status === 401) {
    clearToken();
    if (!window.location.pathname.startsWith('/auth')) {
      window.location.href = '/auth';
    }
    throw new Error('Sessão expirada');
  }
  if (res.status === 204) {
    return undefined as T;
  }
  const data = await res.json().catch(() => ({}));
  if (!res.ok) {
    throw new Error(data?.error?.message || `Erro HTTP ${res.status}`);
  }
  return data as T;
}

export async function downloadReportCSV(params: Record<string, string>) {
  const token = getToken();
  const qs = new URLSearchParams({ ...params, format: 'csv' }).toString();
  const res = await fetch(`/api/reports/export?${qs}`, {
    headers: token ? { Authorization: `Bearer ${token}` } : {},
  });
  if (!res.ok) throw new Error('Erro ao exportar CSV');
  const blob = await res.blob();
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = `jfinance-relatorio-${params.month || 'extrato'}.csv`;
  a.click();
  URL.revokeObjectURL(url);
}

export const api = {
  authStatus: () => request<{ needs_setup: boolean; can_signup: boolean; max_users: number }>('/auth/status'),
  setup: (body: { name: string; email: string; password: string }) =>
    request<{ token: string; user: User }>('/auth/setup', { method: 'POST', body: JSON.stringify(body) }),
  login: (body: { email: string; password: string }) =>
    request<{ token: string; user: User }>('/auth/login', { method: 'POST', body: JSON.stringify(body) }),
  me: () => request<{ user: User; ai_usage: AIUsageSummary }>('/auth/me'),
  updatePreferences: (prefs: Preferences) =>
    request<{ preferences: Preferences }>('/auth/preferences', { method: 'PATCH', body: JSON.stringify(prefs) }),

  getDashboard: (month: string) => request<DashboardData>(`/dashboard?month=${encodeURIComponent(month)}`),

  listAccounts: (includeArchived = false) =>
    request<{ accounts: Account[] }>(`/accounts${includeArchived ? '?include_archived=true' : ''}`),
  createAccount: (body: Partial<Account>) =>
    request<Account>('/accounts', { method: 'POST', body: JSON.stringify(body) }),
  updateAccount: (id: string, body: Partial<Account>) =>
    request<Account>(`/accounts/${id}`, { method: 'PATCH', body: JSON.stringify(body) }),

  listCategories: () => request<{ categories: Category[] }>('/categories'),
  createCategory: (body: Partial<Category>) =>
    request<Category>('/categories', { method: 'POST', body: JSON.stringify(body) }),
  updateCategory: (id: string, body: Partial<Category>) =>
    request<Category>(`/categories/${id}`, { method: 'PATCH', body: JSON.stringify(body) }),
  deleteCategory: (id: string) => request<void>(`/categories/${id}`, { method: 'DELETE' }),

  listTransactions: (params: Record<string, string>) => {
    const qs = new URLSearchParams(Object.entries(params).filter(([, v]) => v !== '')).toString();
    return request<{ transactions: Transaction[] }>(`/transactions${qs ? `?${qs}` : ''}`);
  },
  createTransaction: (body: Record<string, unknown>) =>
    request<Transaction>('/transactions', { method: 'POST', body: JSON.stringify(body) }),
  updateTransaction: (id: string, body: Record<string, unknown>) =>
    request<{ id: string }>(`/transactions/${id}`, { method: 'PATCH', body: JSON.stringify(body) }),
  deleteTransaction: (id: string) => request<void>(`/transactions/${id}`, { method: 'DELETE' }),

  listInstallments: () =>
    request<{ installments: InstallmentGroup[]; invoice_projections: { month: string; total_cents: number }[] }>('/installments'),
  createInstallment: (body: Record<string, unknown>) =>
    request<InstallmentGroup>('/installments', { method: 'POST', body: JSON.stringify(body) }),
  advanceInstallment: (id: string, discountCents: number) =>
    request<{ advanced_count: number }>(`/installments/${id}/advance`, {
      method: 'POST',
      body: JSON.stringify({ discount_cents: discountCents }),
    }),
  deleteInstallment: (id: string, futureOnly: boolean) =>
    request<void>(`/installments/${id}${futureOnly ? '?future_only=true' : ''}`, { method: 'DELETE' }),

  listRecurring: () => request<{ recurring_rules: RecurringRule[] }>('/recurring'),
  createRecurring: (body: Record<string, unknown>) =>
    request<RecurringRule>('/recurring', { method: 'POST', body: JSON.stringify(body) }),
  updateRecurring: (id: string, body: Record<string, unknown>) =>
    request<RecurringRule>(`/recurring/${id}`, { method: 'PATCH', body: JSON.stringify(body) }),
  deleteRecurring: (id: string) => request<void>(`/recurring/${id}`, { method: 'DELETE' }),

  listBudgets: (month: string) => request<{ month: string; budgets: Budget[] }>(`/budgets?month=${encodeURIComponent(month)}`),
  upsertBudget: (body: { category_id: string; month_ref: string; limit_cents: number }) =>
    request<Budget>('/budgets', { method: 'PUT', body: JSON.stringify(body) }),
  deleteBudget: (id: string) => request<void>(`/budgets/${id}`, { method: 'DELETE' }),

  listSavings: () => request<{ savings_goals: SavingsGoal[]; total_cents: number }>('/savings'),
  createSavings: (body: Record<string, unknown>) =>
    request<SavingsGoal>('/savings', { method: 'POST', body: JSON.stringify(body) }),
  updateSavings: (id: string, body: Record<string, unknown>) =>
    request<SavingsGoal>(`/savings/${id}`, { method: 'PATCH', body: JSON.stringify(body) }),
  addSavingsMovement: (id: string, body: Record<string, unknown>) =>
    request<{ movement: SavingsMovement; goal: SavingsGoal }>(`/savings/${id}/movements`, {
      method: 'POST',
      body: JSON.stringify(body),
    }),
  listSavingsMovements: (id: string) => request<{ movements: SavingsMovement[] }>(`/savings/${id}/movements`),

  previewImport: (accountId: string, file: File) => {
    const fd = new FormData();
    fd.append('account_id', accountId);
    fd.append('file', file);
    return request<{ filename: string; format: string; account_id: string; total_rows: number; items: ImportPreviewItem[] }>(
      '/imports/preview',
      { method: 'POST', body: fd },
    );
  },
  confirmImport: (body: Record<string, unknown>) =>
    request<{ batch_id: string; imported_rows: number; skipped_dups: number }>('/imports/confirm', {
      method: 'POST',
      body: JSON.stringify(body),
    }),
  listImports: () => request<{ imports: ImportBatch[] }>('/imports'),

  listChannels: () => request<{ channels: UserChannel[] }>('/channels'),
  createPairingCode: (channel = 'telegram') =>
    request<{ code: string; channel: string; command: string; expires_at: string }>('/channels/pairing-code', {
      method: 'POST',
      body: JSON.stringify({ channel }),
    }),
  deleteChannel: (id: string) => request<void>(`/channels/${id}`, { method: 'DELETE' }),

  aiChat: (message: string) =>
    request<{ text: string; buttons?: { label: string; callback_data: string }[] }>('/ai/chat', {
      method: 'POST',
      body: JSON.stringify({ message }),
    }),
};
