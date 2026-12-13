// World page state: the selected country and its facts, weather and news.
import { api } from '../../lib/api';

export interface Country {
  code: string; code3?: string; name: string; official?: string;
  capital?: string; capital_lat?: number; capital_lng?: number; lat?: number; lng?: number;
  population?: number; population_year?: string; population_source?: string;
  area_km2?: number; region?: string; subregion?: string; income_level?: string;
  languages: { name: string; native?: string }[];
  currencies: { code: string; name: string; symbol?: string }[];
  timezones: string[]; borders: string[];
  flag_svg?: string; flag_png?: string; flag_emoji?: string; sources: string[];
}
export interface Weather {
  place: string; temp: number; feels_like: number; min: number; max: number; humidity: number; pressure: number;
  wind: number; wind_deg: number; clouds: number; visibility: number; main: string; description: string; icon: string;
  sunrise: number; sunset: number; tz_offset: number;
  daily: { date: string; min: number; max: number; main: string; icon: string; pop: number }[];
  hourly: { time: number; temp: number; icon: string; pop: number }[];
}
export interface Article { title: string; url: string; source: string; description?: string; image?: string; published: string }
export interface News { articles: Article[]; provider: string; note?: string }

export const W = $state({
  status: null as null | Record<string, boolean>,
  code: '' as string, // ISO alpha-2 of the selected country
  hint: '' as string, // name from the map while loading
  country: null as Country | null,
  countryErr: '',
  weather: null as Weather | null,
  weatherErr: '',
  news: null as News | null,
  newsErr: '',
  loading: { country: false, weather: false, news: false },
});

export async function loadStatus() {
  try {
    W.status = await api('/v1/world/status');
  } catch {
    W.status = null;
  }
}

let seq = 0;

export async function selectCountry(code: string, hint = '') {
  code = code.toUpperCase();
  if (!/^[A-Z]{2}$/.test(code)) return;
  const my = ++seq;
  W.code = code;
  W.hint = hint;
  W.country = null;
  W.weather = null;
  W.news = null;
  W.countryErr = W.weatherErr = W.newsErr = '';
  W.loading = { country: true, weather: true, news: true };
  history.replaceState(null, '', '/world?c=' + code);

  let c: Country | null = null;
  try {
    c = await api<Country>('/v1/world/country/' + code);
    if (my !== seq) return;
    W.country = c;
  } catch (e) {
    if (my !== seq) return;
    W.countryErr = (e as Error).message;
  } finally {
    if (my === seq) W.loading.country = false;
  }

  const name = c?.name || hint;
  const lat = c?.capital_lat || c?.lat;
  const lng = c?.capital_lng || c?.lng;

  const wx = lat != null && lng != null && (lat !== 0 || lng !== 0)
    ? api<Weather>(`/v1/world/weather?lat=${lat}&lon=${lng}`)
      .then((w) => { if (my === seq) W.weather = w; })
      .catch((e) => { if (my === seq) W.weatherErr = (e as Error).message; })
    : Promise.resolve().then(() => { if (my === seq) W.weatherErr = 'No capital coordinates for this country.'; });
  const nw = name
    ? api<News>(`/v1/world/news?country=${code.toLowerCase()}&name=${encodeURIComponent(name)}`)
      .then((n) => { if (my === seq) W.news = n; })
      .catch((e) => { if (my === seq) W.newsErr = (e as Error).message; })
    : Promise.resolve();
  await Promise.all([
    wx.finally(() => { if (my === seq) W.loading.weather = false; }),
    nw.finally(() => { if (my === seq) W.loading.news = false; }),
  ]);
}

export function clearCountry() {
  seq++;
  W.code = '';
  W.country = null;
  history.replaceState(null, '', '/world');
}

// ── formatting ──
export function compact(n?: number) {
  if (!n) return '—';
  if (n >= 1e9) return (n / 1e9).toFixed(2).replace(/\.?0+$/, '') + ' B';
  if (n >= 1e6) return (n / 1e6).toFixed(1).replace(/\.0$/, '') + ' M';
  if (n >= 1e3) return (n / 1e3).toFixed(1).replace(/\.0$/, '') + ' K';
  return String(Math.round(n));
}
export const full = (n?: number) => (n ? Math.round(n).toLocaleString('en-IN') : '—');
export const owIcon = (icon: string, size: 2 | 4 = 2) => `https://openweathermap.org/img/wn/${icon}@${size}x.png`;

/** Clock time at a place with the given UTC offset (seconds). */
export function placeTime(unix: number, offset: number, withDay = false) {
  const d = new Date((unix + offset) * 1000);
  return d.toLocaleString('en-GB', { timeZone: 'UTC', hour: '2-digit', minute: '2-digit', ...(withDay ? { weekday: 'short' } : {}) });
}
