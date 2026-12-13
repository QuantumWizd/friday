export interface ToastItem { id: number; text: string; tone?: 'ok' | 'err' | 'info' }

export const toasts = $state<ToastItem[]>([]);
let n = 0;

export function toast(text: string, tone: ToastItem['tone'] = 'info', ms = 3500) {
  const id = ++n;
  toasts.push({ id, text, tone });
  setTimeout(() => {
    const i = toasts.findIndex((t) => t.id === id);
    if (i >= 0) toasts.splice(i, 1);
  }, ms);
}
