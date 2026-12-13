// BRD planner. Plans are remembered in this browser; the live planning
// session lives in Friday's server (text turns on /v1/voice/sessions/{id}).
import { api, store } from '../../lib/api';
import { uuid } from '../../lib/format';
import { navigate } from '../../lib/router.svelte';
import { toast } from '../../lib/toast.svelte';

export interface Turn { q: string; a: string; start?: boolean }
export interface Plan {
  id: string;
  project: string;
  status: 'active' | 'concluded' | 'lost';
  created: number;
  concludedAt?: number;
  turns: Turn[];
  brd?: { version: number; filename: string };
}
export interface BRD { project_name: string; version: number; filename: string; created_at: string }

export const TOPICS: [string, RegExp][] = [
  ['Objectives', /\b(goal|objective|purpose|problem|aim|why)\b/i],
  ['Stakeholders', /\b(stakeholder|user|customer|audience|team|owner|client|persona)s?\b/i],
  ['Features', /\b(feature|functional|function|requirement|capabilit|should be able|must)\w*/i],
  ['Non-functional', /\b(performance|security|scal|availability|latency|reliab|privacy|non-functional)\w*/i],
  ['Constraints', /\b(constraint|budget|limit|cost|technology|stack|depend)\w*/i],
  ['Timeline', /\b(timeline|deadline|launch|month|week|milestone|phase|date|quarter)s?\b/i],
  ['Success criteria', /\b(success|kpi|metric|measure|criteria|target)\w*/i],
];

export const P = $state({
  plans: (store<Plan[]>('friday.planner.plans') ?? []) as Plan[],
  cur: null as Plan | null,
  busy: false,
  pending: false, // waiting for an answer from Friday
  brds: [] as BRD[],
  brdError: '',
  watch: null as null | { state: 'writing' | 'ready' | 'slow'; brd?: BRD },
});

export const save = () => store('friday.planner.plans', P.plans.slice(0, 60));
let pollT: ReturnType<typeof setInterval> | undefined;

export function coverage(p: Plan) {
  const text = p.turns.map((t) => t.q + ' ' + t.a).join(' ');
  return TOPICS.map(([name, re]) => ({ name, on: re.test(text) }));
}
export const answers = (p: Plan) => p.turns.filter((t) => t.q && !t.start).length;
export const brdURL = (b: { project_name: string; version: number }) =>
  `/v1/planning/brds/${encodeURIComponent(b.project_name)}/download?version=${b.version}`;

export async function loadBRDs() {
  try {
    const list = await api<BRD[] | { brds: BRD[] }>('/v1/planning/brds');
    P.brds = Array.isArray(list) ? list : list.brds ?? [];
    P.brdError = '';
  } catch (e) {
    P.brdError = (e as Error).message;
  }
  return P.brds;
}

export function latestBRDs() {
  const latest: Record<string, BRD> = {};
  for (const b of P.brds) if (!latest[b.project_name] || b.version > latest[b.project_name].version) latest[b.project_name] = b;
  return Object.values(latest).sort((a, b) => +new Date(b.created_at) - +new Date(a.created_at));
}
export const versionsOf = (name: string) => P.brds.filter((b) => b.project_name === name).length;

const turn = (id: string, text: string) => api<any>(`/v1/voice/sessions/${id}/text-turn`, { method: 'POST', body: { text } });

export function newPlan() {
  clearInterval(pollT);
  P.cur = null;
  P.watch = null;
  navigate('/planner', true);
}

export async function openPlan(id: string) {
  const p = P.plans.find((x) => x.id === id);
  if (!p) return;
  clearInterval(pollT);
  P.cur = p;
  P.watch = null;
  navigate('/planner?p=' + p.id, true);
  // If the server still has this session, its turns are the source of truth.
  if (p.status === 'active' && p.turns.length) {
    try {
      const s = await api<{ active: boolean; turns: { question: string; answer: string }[] }>('/v1/planning/sessions/' + p.id);
      if (s.active && s.turns.length >= p.turns.length) p.turns = s.turns.map((t, i) => ({ q: t.question, a: t.answer, start: i === 0 }));
      if (!s.active) p.status = 'lost';
      save();
    } catch {}
  }
  if (p.status === 'concluded') watchBRD(p);
}

export function removePlan(id: string) {
  P.plans = P.plans.filter((x) => x.id !== id);
  save();
  if (P.cur?.id === id) newPlan();
}

export async function startPlan(rawName: string, desc: string) {
  const name = rawName.trim().replace(/[/\\?#%]/g, ' ').replace(/\s+/g, ' ');
  if (!name) return;
  const plan: Plan = { id: uuid(), project: name.replace(/ /g, '_'), status: 'active', created: Date.now(), turns: [] };
  P.plans.unshift(plan);
  save();
  await openPlan(plan.id);
  const p = P.cur!;
  P.busy = true;
  P.pending = true;
  try {
    const d = await turn(p.id, `planning mode for ${name}`);
    if (d.project) p.project = d.project;
    p.turns.push({ q: `planning mode for ${name}`, a: d.current_answer || 'Planning started.', start: true });
  } catch (e) {
    p.turns.push({ q: `planning mode for ${name}`, a: 'Could not start planning: ' + (e as Error).message, start: true });
    p.status = 'lost';
  } finally {
    P.busy = false;
    P.pending = false;
    save();
  }
  if (desc.trim() && p.status === 'active') send(desc.trim());
}

const CONCLUDE = /^(conclude|generate brd|finish planning|create brd|done planning|end planning)\b/i;

export async function send(text: string) {
  const p = P.cur;
  if (!p || p.status !== 'active' || P.busy) return;
  if (CONCLUDE.test(text)) return generateBRD();
  p.turns.push({ q: text, a: '' });
  const t = p.turns[p.turns.length - 1];
  P.busy = true;
  P.pending = true;
  try {
    const d = await turn(p.id, text);
    t.a = d.current_answer || '…';
    if (d.action === 'planning_concluded') {
      p.status = 'concluded';
      p.concludedAt = Date.now();
      watchBRD(p);
    } else if (!String(d.action || '').startsWith('planning')) {
      // The server no longer had this session in planning mode (e.g. it restarted).
      p.status = 'lost';
    }
  } catch (e) {
    t.a = 'Sorry — something went wrong: ' + (e as Error).message;
  } finally {
    P.busy = false;
    P.pending = false;
    save();
  }
}

export async function generateBRD() {
  const p = P.cur;
  if (!p || p.status !== 'active' || P.busy) return;
  p.turns.push({ q: 'Generate BRD', a: '' });
  const t = p.turns[p.turns.length - 1];
  P.busy = true;
  P.pending = true;
  try {
    const d = await turn(p.id, 'generate brd');
    t.a = d.current_answer || 'Generating your BRD…';
    p.status = 'concluded';
    p.concludedAt = Date.now();
    watchBRD(p);
  } catch (e) {
    t.a = 'Could not generate the BRD: ' + (e as Error).message;
  } finally {
    P.busy = false;
    P.pending = false;
    save();
  }
}

/** Poll the BRD list until a new version for this project shows up. */
export function watchBRD(p: Plan) {
  clearInterval(pollT);
  if (p.brd) {
    P.watch = { state: 'ready', brd: { project_name: p.project, version: p.brd.version, filename: p.brd.filename, created_at: '' } };
    return;
  }
  P.watch = { state: 'writing' };
  const started = Date.now();
  const check = async () => {
    const list = await loadBRDs();
    const mine = list
      .filter((b) => b.project_name === p.project && +new Date(b.created_at) >= (p.concludedAt ?? 0) - 60000)
      .sort((a, b) => b.version - a.version)[0];
    if (P.cur !== p) return clearInterval(pollT);
    if (mine) {
      clearInterval(pollT);
      p.brd = { version: mine.version, filename: mine.filename };
      save();
      P.watch = { state: 'ready', brd: mine };
      toast('BRD ready', 'ok');
    } else if (Date.now() - started > 4 * 60000) {
      clearInterval(pollT);
      P.watch = { state: 'slow' };
    }
  };
  check();
  pollT = setInterval(check, 6000);
}

/** Re-run BRD generation from the saved transcript (after a failed attempt). */
export async function retryBRD() {
  const p = P.cur;
  if (!p) return;
  try {
    await api(`/v1/planning/brds/${encodeURIComponent(p.project)}/regenerate`, { method: 'POST' });
    p.concludedAt = Date.now();
    p.brd = undefined;
    save();
    toast('Generating the BRD again…');
    watchBRD(p);
  } catch (e) {
    toast('Could not restart BRD generation: ' + (e as Error).message, 'err');
  }
}

export function restartPlan(): string {
  const name = P.cur?.project.replace(/_/g, ' ') ?? '';
  newPlan();
  return name;
}
