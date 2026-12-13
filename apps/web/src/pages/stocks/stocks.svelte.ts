// Stocks state and API (all under /v1/stocks; X-Friday-Local unlocks the
// localhost-only account and paper-trading endpoints).
import { api as base, store } from '../../lib/api';
import { toast } from '../../lib/toast.svelte';
import { fx, signedMoney } from '../../lib/format';

export const DEFAULT_WL = ['RELIANCE', 'TCS', 'HDFCBANK', 'INFY', 'ICICIBANK', 'SBIN', 'ITC', 'BHARTIARTL'];
export type View = 'analysis' | 'account' | 'paper';

export interface Quote {
  symbol: string; name: string; price: number; change: number; change_pct: number;
  signal: string; spark?: number[]; error?: string;
}
export interface Technical {
  symbol?: string; price: number; change: number; change_pct: number; score: number; signal: string; trend: string;
  signals?: string[]; rsi14: number; macd: number; macd_signal: number; macd_hist: number; ema20: number; ema50: number;
  sma200?: number; bb_lower: number; bb_upper: number; bb_middle: number; atr14: number; volume_ratio: number;
  support: number; resistance: number; low_52w: number; high_52w: number;
}
export interface Analysis {
  symbol: string; final_signal: string; combined_score: number; risk_reward?: number; model?: string; generated_at: string;
  gate_notes?: string[]; technical: Technical; ai_error?: string; news_error?: string;
  ai?: {
    verdict: string; confidence: number; news_score: number; news_sentiment: string; entry: number; stop_loss: number; target: number;
    horizon?: string; technical_view: string; news_summary: string; reasons?: string[]; risks?: string[];
    headlines?: { index: number; sentiment: string; impact: string; why?: string }[];
  } | null;
  news: { title: string; url: string; source: string; published?: string }[];
}

export const api = <T = any>(path: string, opts: Parameters<typeof base>[1] = {}) =>
  base<T>('/v1/stocks' + path, { ...opts, local: true });

export const S = $state({
  wl: (store<string[]>('friday.stocks.wl') ?? DEFAULT_WL.slice()) as string[],
  active: '' as string,
  quotes: {} as Record<string, Quote>,
  quotesAt: '' as string,
  quotesError: '' as string,
  view: (store<View>('friday.stocks.view') ?? 'analysis') as View,
  tech: null as Technical | null,
  techError: '' as string,
  analysis: {} as Record<string, Analysis>,
  aiRunning: '' as string,
  aiError: {} as Record<string, string>,
  sub: 'chart' as 'chart' | 'forecast' | 'ai',
  status: null as null | { ai_configured: boolean; ai_model: string },
  upstox: null as null | { connected: boolean; configured?: boolean; user_name?: string; user_id?: string; redirect_url?: string; expires_at?: string },
  upstoxLocalOnly: false,
  paperCount: 0,
  paperPos: {} as Record<string, number>,
});

const saveWL = () => store('friday.stocks.wl', S.wl);

export async function loadQuotes(manual = false) {
  if (!S.wl.length) return;
  try {
    const j = await api<{ quotes: Quote[] }>('/quotes?symbols=' + encodeURIComponent(S.wl.join(',')));
    for (const q of j.quotes) S.quotes[q.symbol] = q;
    S.quotesAt = new Date().toLocaleTimeString('en-IN', { hour: '2-digit', minute: '2-digit' });
    S.quotesError = '';
    if (manual) toast('Watchlist refreshed');
  } catch (e) {
    S.quotesError = (e as Error).message;
  }
}

export function addSym(sym: string) {
  sym = sym.toUpperCase();
  if (!S.wl.includes(sym)) {
    S.wl.unshift(sym);
    saveWL();
    loadQuotes();
  }
  select(sym);
}

export function removeSym(sym: string) {
  S.wl = S.wl.filter((s) => s !== sym);
  saveWL();
  delete S.quotes[sym];
  if (S.active === sym && S.wl.length) select(S.wl[0]);
}

export async function select(sym: string) {
  S.active = sym;
  store('friday.stocks.active', sym);
  S.tech = null;
  S.techError = '';
  if (S.sub === 'ai' && !S.analysis[sym]) S.sub = 'chart';
  try {
    const t = await api<Technical>(`/${encodeURIComponent(sym)}/technical`);
    if (S.active === sym) S.tech = t;
  } catch (e) {
    if (S.active === sym) S.techError = (e as Error).message;
  }
}

export async function runAI(force = false) {
  const sym = S.active;
  if (!sym || S.aiRunning) return;
  S.aiRunning = sym;
  S.sub = 'ai';
  delete S.aiError[sym];
  try {
    const a = await api<Analysis>(`/${encodeURIComponent(sym)}/analyze${force ? '?force=1' : ''}`, { method: 'POST' });
    S.analysis[sym] = a;
    if (S.active === sym && a.technical) S.tech = a.technical;
  } catch (e) {
    S.aiError[sym] = (e as Error).message;
  } finally {
    S.aiRunning = '';
  }
}

export async function loadStatus() {
  try {
    S.status = await api('/status');
  } catch {
    S.status = null;
  }
}

export async function refreshUpstox() {
  try {
    S.upstox = await api('/account/status');
    S.upstoxLocalOnly = false;
  } catch {
    S.upstox = null;
    S.upstoxLocalOnly = true;
  }
  return S.upstox;
}

export async function refreshPaper() {
  try {
    const j = await api<any>('/paper');
    S.paperCount = j.summary.positions.length;
    S.paperPos = {};
    for (const p of j.summary.positions) S.paperPos[p.symbol] = p.qty;
    for (const t of j.auto_exits ?? []) toast(`Paper ${t.source}: sold ${t.qty} ${t.symbol} @ ${fx(t.price)} (${signedMoney(t.realised)})`);
    return j;
  } catch {
    return null;
  }
}

export async function paperOrder(symbol: string, side: 'BUY' | 'SELL', source: string, qty = 0) {
  try {
    const t = await api<any>('/paper/order', { method: 'POST', body: { symbol, side, qty, source } });
    toast(`Paper ${t.side} ${t.qty} ${t.symbol} @ ${fx(t.price)}${t.side === 'SELL' ? ' · ' + signedMoney(t.realised) : ''}`, 'ok');
    await refreshPaper();
    return true;
  } catch (e) {
    toast((e as Error).message, 'err');
    return false;
  }
}

export function setView(v: View) {
  if (!['analysis', 'account', 'paper'].includes(v)) v = 'analysis';
  S.view = v;
  store('friday.stocks.view', v);
}

export function openAnalysis(sym: string) {
  if (!S.wl.includes(sym)) {
    S.wl.unshift(sym);
    saveWL();
    loadQuotes();
  }
  setView('analysis');
  select(sym);
}
