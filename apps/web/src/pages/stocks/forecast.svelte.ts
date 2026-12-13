// Hourly forecasts for the next 5 trading sessions from four time-series
// models (ARIMAX, SARIMAX, exponential smoothing, LSTM) + a weighted ensemble.
// Runs on the server (forecaster/forecast.py) and every run is saved in Postgres.
import { api } from './stocks.svelte';
import { toast } from '../../lib/toast.svelte';

export interface Point { time: string; value: number; lower: number; upper: number }
export interface Scores { mae: number; rmse: number; mape: number; direction: number }
export interface ModelResult {
  id: 'arimax' | 'sarimax' | 'ets' | 'lstm' | 'ensemble';
  name: string;
  spec?: string;
  error?: string;
  seconds: number;
  backtest?: Scores;
  backtest_pred?: number[];
  predictions?: Point[];
}
export interface ForecastResult {
  symbol: string;
  bars: number;
  season: number;
  holdout: number;
  interval: string;
  trained_from: string;
  trained_to: string;
  last_close: number;
  backtest: { times: string[]; actual: number[]; naive_mape: number };
  models: ModelResult[];
}
export interface ForecastMeta {
  id: string; symbol: string; name: string; bars: number; trained_to: string;
  horizon_from: string; horizon_to: string; last_close: number; best_model: string; created_at: string;
}
export interface Bar { time: string; open: number; high: number; low: number; close: number; volume: number }
export interface ForecastDoc { forecast: ForecastMeta & { result: ForecastResult }; context: Bar[]; actuals: Bar[] }

export const MODEL_COLORS: Record<string, string> = {
  arimax: '#7AB8FF', sarimax: '#C9A7FF', ets: '#4FD1C5', lstm: '#FF8FB1', ensemble: '#FFB547',
};
export const MODEL_ABOUT: Record<string, string> = {
  arimax: 'Classic statistical model of how each hour follows the last few, plus hour-of-day and weekday effects.',
  sarimax: 'ARIMA with a built-in daily rhythm (7 hourly bars = one NSE session) so it repeats intraday patterns.',
  ets: 'Exponential smoothing: recent prices count most; a damped trend and a daily pattern are carried forward.',
  lstm: 'A small neural network (PyTorch LSTM) that learned from the last 5 sessions of hourly moves.',
  ensemble: 'All working models blended — the ones that were more accurate on last week get more weight.',
};

export const F = $state({
  available: null as null | boolean,
  days: 5,
  saving: true,
  running: '' as string, // symbol being forecast
  error: {} as Record<string, string>,
  list: {} as Record<string, ForecastMeta[]>,
  doc: null as ForecastDoc | null,
  loading: false,
});

export async function loadForecastStatus() {
  try {
    const s = await api<{ available: boolean; days: number; saving: boolean }>('/forecast/status');
    F.available = s.available;
    F.days = s.days;
    F.saving = s.saving;
  } catch {
    F.available = false;
  }
}

export async function loadForecasts(sym: string, openLatest = true) {
  try {
    const j = await api<{ forecasts: ForecastMeta[] }>(`/${encodeURIComponent(sym)}/forecasts`);
    F.list[sym] = j.forecasts;
    if (openLatest && j.forecasts.length && F.doc?.forecast.symbol !== sym) await openForecast(j.forecasts[0].id);
    else if (!j.forecasts.length && F.doc?.forecast.symbol !== sym) F.doc = null;
  } catch {
    F.list[sym] = [];
  }
}

export async function openForecast(id: string) {
  F.loading = true;
  try {
    F.doc = await api<ForecastDoc>(`/forecasts/${id}`);
  } catch (e) {
    toast((e as Error).message, 'err');
  } finally {
    F.loading = false;
  }
}

export async function runForecast(sym: string) {
  if (F.running) return;
  F.running = sym;
  delete F.error[sym];
  try {
    const doc = await api<ForecastDoc>(`/${encodeURIComponent(sym)}/forecast`, { method: 'POST' });
    F.doc = doc;
    F.list[sym] = [doc.forecast, ...(F.list[sym] ?? [])];
    toast(`${sym}: forecast ready${F.saving ? ' and saved' : ''}`, 'ok');
  } catch (e) {
    F.error[sym] = (e as Error).message;
  } finally {
    F.running = '';
  }
}

export async function deleteForecast(id: string) {
  try {
    await api(`/forecasts/${id}`, { method: 'DELETE' });
    for (const k of Object.keys(F.list)) F.list[k] = F.list[k].filter((f) => f.id !== id);
    if (F.doc?.forecast.id === id) F.doc = null;
  } catch (e) {
    toast((e as Error).message, 'err');
  }
}

/** Models that produced predictions, best (lowest back-test MAPE) first, ensemble last. */
export function workingModels(r: ForecastResult) {
  const ok = r.models.filter((m) => m.predictions?.length && m.id !== 'ensemble');
  ok.sort((a, b) => (a.backtest?.mape ?? 1e9) - (b.backtest?.mape ?? 1e9));
  const ens = r.models.find((m) => m.id === 'ensemble' && m.predictions?.length);
  return ens ? [...ok, ens] : ok;
}

export const istTime = (iso: string) =>
  new Date(iso).toLocaleString('en-IN', { timeZone: 'Asia/Kolkata', weekday: 'short', day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' });
export const istDay = (iso: string) =>
  new Date(iso).toLocaleDateString('en-IN', { timeZone: 'Asia/Kolkata', weekday: 'long', day: 'numeric', month: 'short' });
export const istHour = (iso: string) =>
  new Date(iso).toLocaleTimeString('en-IN', { timeZone: 'Asia/Kolkata', hour: '2-digit', minute: '2-digit' });
