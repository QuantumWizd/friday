const nf = (d: number) => ({ minimumFractionDigits: d, maximumFractionDigits: d });
const bad = (v: unknown) => v == null || Number.isNaN(Number(v));

export const fx = (v: number | null | undefined, d = 2) => (bad(v) ? '—' : Number(v).toLocaleString('en-IN', nf(d)));
export const inr = (v: number | null | undefined, d = 2) => (bad(v) || v === 0 ? '—' : '₹' + fx(v, d));
export const money = (v: number | null | undefined) =>
  bad(v) ? '—' : (Number(v) < 0 ? '-₹' : '₹') + Math.abs(Number(v)).toLocaleString('en-IN', nf(2));
export const signedMoney = (v: number) => (v > 0 ? '+' : '') + money(v);
export const pct = (v: number | null | undefined) => (bad(v) ? '—' : (Number(v) > 0 ? '+' : '') + Number(v).toFixed(2) + '%');
export const signed = (v: number) => (v > 0 ? '+' : '') + v;
export const tone = (v: number | null | undefined) => (!v ? 'flat' : v > 0 ? 'up' : 'down');
export const sigClass = (s: string | null | undefined) => (/BUY/.test(s ?? '') ? 'buy' : /SELL/.test(s ?? '') ? 'sell' : 'hold');

export function ago(t: string | null | undefined): string {
  if (!t) return '';
  const h = (Date.now() - new Date(t).getTime()) / 36e5;
  if (Number.isNaN(h) || h > 1e5) return '';
  if (h < 1) return Math.max(1, Math.round(h * 60)) + 'm ago';
  if (h < 48) return Math.round(h) + 'h ago';
  return Math.round(h / 24) + 'd ago';
}

export const clock = (d: Date | string = new Date()) =>
  new Date(d).toLocaleTimeString('en-IN', { hour: '2-digit', minute: '2-digit' });

export function uptime(s: number) {
  const d = Math.floor(s / 86400), h = Math.floor((s % 86400) / 3600), m = Math.floor((s % 3600) / 60);
  return d ? `${d}d ${h}h` : h ? `${h}h ${m}m` : `${m}m`;
}

export function greeting(name = '') {
  const h = new Date().getHours();
  const who = name ? `, ${name}` : '';
  if (h < 5) return `Up late${who}?`;
  if (h < 12) return `Good morning${who}.`;
  if (h < 18) return `Good afternoon${who}.`;
  return `Good evening${who}.`;
}

export const pretty = (p: string | null | undefined) => String(p ?? '').replace(/_/g, ' ');

export function uuid(): string {
  if (crypto.randomUUID) return crypto.randomUUID();
  return 'xxxxxxxx-xxxx-4xxx-yxxx-xxxxxxxxxxxx'.replace(/[xy]/g, (c) => {
    const r = (Math.random() * 16) | 0;
    return (c === 'x' ? r : (r & 3) | 8).toString(16);
  });
}
