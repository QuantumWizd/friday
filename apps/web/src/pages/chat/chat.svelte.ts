// Chat state: the history list, the open chat and its messages, normal turns
// (POST /v1/voice/sessions/{id}/text-turn) and coding-agent turns (SSE from
// /v1/code/sessions/{sid}/messages).
import { api, streamSSE, LOCAL } from '../../lib/api';
import { navigate } from '../../lib/router.svelte';
import { app } from '../../lib/app.svelte';

export interface ChatSummary { id: string; title: string; folder?: string | null; updated_at?: string }

export interface Step {
  id: string;
  kind: 'tool' | 'error' | 'approval';
  summary: string;
  ok?: boolean;
  diff?: string;
  text?: string;
  command?: string;
  decided?: 'approved' | 'denied' | string;
}

export interface Msg {
  key: string;
  role: 'user' | 'ai' | 'note';
  text: string;
  steps: Step[];
  typing?: boolean;
  meta?: string;
}

let seq = 0;
const key = () => `m${++seq}`;

export const chat = $state({
  chats: [] as ChatSummary[],
  current: null as { id: string; title: string; folder: string | null } | null,
  messages: [] as Msg[],
  busy: false,
  loadingChat: false,
});

const codeSessions: Record<string, string> = {}; // chat id → live coding-agent session id
let abortCtl: AbortController | null = null;

export async function loadHistory() {
  try {
    chat.chats = (await api<{ chats: ChatSummary[] }>('/v1/chats')).chats ?? [];
    app.online = true;
  } catch {
    app.online = false;
  }
}

function touch(id: string, title: string, folder: string | null) {
  const existing = chat.chats.find((c) => c.id === id);
  const c: ChatSummary = existing ? { ...existing } : { id, title, folder };
  if (!c.title) c.title = title;
  c.updated_at = new Date().toISOString();
  chat.chats = [c, ...chat.chats.filter((x) => x.id !== id)];
  if (chat.current && chat.current.id === id && !chat.current.title) chat.current.title = c.title;
}

export function newChat() {
  abortCtl?.abort();
  chat.current = null;
  chat.messages = [];
  navigate('/', true);
}

export async function openChat(id: string) {
  abortCtl?.abort();
  chat.loadingChat = true;
  try {
    const d = await api<{ chat: ChatSummary; messages: { role: string; content: string }[] }>(`/v1/chats/${id}`);
    chat.current = { id: d.chat.id, title: d.chat.title, folder: d.chat.folder || null };
    chat.messages = (d.messages ?? []).map((m) => ({ key: key(), role: m.role === 'user' ? 'user' : 'ai', text: m.content, steps: [] }));
    navigate(`/?c=${id}`, true);
  } catch (e) {
    note('Could not open that chat: ' + (e as Error).message);
  } finally {
    chat.loadingChat = false;
  }
}

export async function renameChat(c: ChatSummary, title: string) {
  if (!title || title === c.title) return;
  await api(`/v1/chats/${c.id}`, { method: 'PATCH', body: { title } });
  chat.chats = chat.chats.map((x) => (x.id === c.id ? { ...x, title } : x));
  if (chat.current?.id === c.id) chat.current.title = title;
}

export async function deleteChat(c: ChatSummary) {
  await api(`/v1/chats/${c.id}`, { method: 'DELETE' });
  chat.chats = chat.chats.filter((x) => x.id !== c.id);
  if (chat.current?.id === c.id) newChat();
}

export function note(text: string) {
  chat.messages.push({ key: key(), role: 'note', text, steps: [] });
}

function pushAI(): Msg {
  chat.messages.push({ key: key(), role: 'ai', text: '', steps: [], typing: true });
  return chat.messages[chat.messages.length - 1]; // the reactive proxy
}

export function stop() {
  abortCtl?.abort();
}

export async function send(text: string) {
  text = text.trim();
  if (!text || chat.busy) return;
  chat.messages.push({ key: key(), role: 'user', text, steps: [] });
  if (chat.current?.folder) return sendCode(text);

  const ai = pushAI();
  chat.busy = true;
  abortCtl = new AbortController();
  try {
    if (!chat.current) {
      const c = await api<{ id: string }>('/v1/chats', { method: 'POST', body: {} });
      chat.current = { id: c.id, title: text, folder: null };
      navigate(`/?c=${c.id}`, true);
    }
    touch(chat.current.id, text, null);
    const d = await api<any>(`/v1/voice/sessions/${chat.current.id}/text-turn`, {
      method: 'POST',
      body: { text },
      signal: abortCtl.signal,
    });
    ai.text = d.current_answer || d.answer || d.message || 'Sorry — I couldn’t get an answer just now. Try again?';
    ai.meta = `Friday · ${new Date().toLocaleTimeString('en-IN', { hour: '2-digit', minute: '2-digit' })}`;
    app.online = true;
  } catch (e) {
    if ((e as Error).name === 'AbortError') ai.text = '_Stopped._';
    else {
      ai.text = 'Sorry — something went wrong: ' + (e as Error).message;
      app.online = false;
    }
  } finally {
    ai.typing = false;
    chat.busy = false;
    abortCtl = null;
  }
}

// ── coding agent ─────────────────────────────────────

export async function browse(path: string) {
  return api<{ path: string; parent?: string; dirs?: string[] }>('/v1/code/browse?path=' + encodeURIComponent(path || ''), { local: true });
}

export async function startCodingChat(folder: string) {
  const d = await api<{ chat_id: string; session_id: string; folder: string; name: string; model: string }>('/v1/code/sessions', {
    method: 'POST',
    local: true,
    body: { folder },
  });
  abortCtl?.abort();
  chat.current = { id: d.chat_id, title: d.name, folder: d.folder };
  codeSessions[d.chat_id] = d.session_id;
  chat.messages = [];
  navigate(`/?c=${d.chat_id}`, true);
  note(`Working in ${d.folder} · ${d.model}. I’ll ask before running any command.`);
}

async function codeSessionFor(id: string) {
  if (codeSessions[id]) return codeSessions[id];
  // Reopened after a restart: resume with the chat's earlier messages as context.
  const d = await api<{ session_id: string }>('/v1/code/sessions', { method: 'POST', local: true, body: { chat_id: id } });
  return (codeSessions[id] = d.session_id);
}

export async function decide(step: Step, approve: boolean) {
  const id = chat.current?.id;
  if (!id || !codeSessions[id]) return;
  step.decided = 'sending';
  try {
    await api(`/v1/code/sessions/${codeSessions[id]}/approve`, { method: 'POST', local: true, body: { id: step.id, approve } });
    step.decided = approve ? 'approved' : 'denied';
  } catch (e) {
    step.decided = 'Could not send your answer: ' + (e as Error).message;
  }
}

async function sendCode(text: string) {
  const current = chat.current!;
  const ai = pushAI();
  ai.meta = 'Friday · coding';
  chat.busy = true;
  abortCtl = new AbortController();
  touch(current.id, text, current.folder);

  const find = (id: string) => ai.steps.find((s) => s.id === id);
  const handle = (ev: any) => {
    switch (ev.type) {
      case 'status':
        ai.typing = true;
        break;
      case 'tool':
        ai.typing = false;
        ai.steps.push({ id: ev.id, kind: 'tool', summary: ev.summary });
        break;
      case 'tool_result': {
        let s = find(ev.id);
        if (!s) {
          ai.steps.push({ id: ev.id, kind: 'tool', summary: ev.tool || 'step' });
          s = find(ev.id)!;
        }
        s.ok = ev.ok !== false;
        if (ev.diff) s.diff = ev.diff;
        else if (ev.text) s.text = ev.text;
        break;
      }
      case 'approval':
        ai.typing = false;
        ai.steps.push({ id: ev.id, kind: 'approval', summary: 'Run a command', command: ev.command });
        break;
      case 'message':
        ai.typing = false;
        ai.text = ai.text ? ai.text + '\n\n' + ev.text : ev.text;
        break;
      case 'error':
        ai.typing = false;
        ai.steps.push({ id: 'e' + ai.steps.length, kind: 'error', summary: ev.text });
        break;
      case 'done':
        ai.typing = false;
        break;
    }
  };

  try {
    const sid = await codeSessionFor(current.id);
    await streamSSE(`/v1/code/sessions/${sid}/messages`, { text }, handle, abortCtl.signal);
  } catch (e) {
    const err = e as Error & { status?: number };
    if (err.name === 'AbortError') ai.text = ai.text ? ai.text + '\n\n_Stopped._' : '_Stopped._';
    else if (err.status === 404) {
      delete codeSessions[current.id];
      ai.steps.push({ id: 'e404', kind: 'error', summary: 'The coding session expired — send your message again.' });
    } else ai.steps.push({ id: 'err', kind: 'error', summary: err.message });
  } finally {
    ai.typing = false;
    chat.busy = false;
    abortCtl = null;
    if (!ai.text && !ai.steps.length) chat.messages.splice(chat.messages.indexOf(ai), 1);
  }
}

export { LOCAL };
