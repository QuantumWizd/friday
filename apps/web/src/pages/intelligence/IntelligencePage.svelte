<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../../lib/api';
  import { ago } from '../../lib/format';
  import Spark from './Spark.svelte';

  type Sec<T> = { data?: T; error?: string };
  const D = (s: Sec<any> | undefined) => s?.data ?? null;

  let d = $state<Record<string, Sec<any>> | null>(null);
  let err = $state('');
  let loading = $state(true);

  async function load() {
    loading = true;
    try {
      d = await api('/v1/intelligence', { local: true });
      err = '';
    } catch (e) {
      err = e instanceof Error ? e.message : 'Could not load';
    } finally {
      loading = false;
    }
  }
  onMount(load);

  const n = (v: unknown) => (v == null ? '—' : Number(v).toLocaleString('en-IN'));
  const f1 = (v: unknown) => (v == null || Number.isNaN(Number(v)) ? '—' : Number(v).toFixed(1));
  const wk = (r: any) => String(r.week ?? r.day ?? '').slice(5);
  const typeCount = (rows: any[] | undefined, t: string) => rows?.find((r) => r.type === t)?.n ?? 0;
  const okPct = (rows: any[] | undefined) => {
    const c = (rows ?? []).reduce((a, r) => a + r.calls, 0), o = (rows ?? []).reduce((a, r) => a + r.ok, 0);
    return c ? Math.round((o / c) * 100) : null;
  };
  const trend = (vals: number[]) => (vals.length < 2 ? '' : vals[vals.length - 1] > vals[0] ? '↑' : vals[vals.length - 1] < vals[0] ? '↓' : '→');

  const brain = $derived(D(d?.brain));
  const learning = $derived(D(d?.learning));
  const training = $derived(D(d?.training));
  const intel = $derived(D(d?.intelligence));
  const models = $derived(D(d?.models));
  const research = $derived(D(d?.research));
  const evo = $derived(D(d?.evolution));
  const system = $derived(D(d?.system) as any[] | null);
  const auto = $derived(D(d?.autonomy));
  const pendingProps = $derived(evo?.counts?.find((c: any) => c.status === 'pending')?.n ?? 0);
</script>

<div class="wrap">
  <header>
    <div>
      <h1>Friday Intelligence</h1>
      <p class="muted">Is Friday actually getting better? Everything here is measured from what it stored, not what it says about itself. Sections with too little data say so.</p>
    </div>
    <button class="btn" onclick={load} disabled={loading}>{loading ? 'Loading…' : 'Refresh'}</button>
  </header>
  {#if err}<p class="muted">{err}</p>{/if}

  <div class="grid">
    <!-- Brain -->
    <section class="card">
      <h3>Brain</h3>
      {#if d?.brain?.error}<p class="muted small">{d.brain.error}</p>
      {:else if brain}
        <div class="kpis">
          <div><b>{n(brain.facts?.active)}</b><span>facts known</span></div>
          <div><b>{n(brain.learned_topics)}</b><span>topics learned</span></div>
          <div><b>{n(typeCount(brain.by_type, 'conversation'))}</b><span>conversations</span></div>
          <div><b>{n(typeCount(brain.by_type, 'event'))}</b><span>events</span></div>
        </div>
        <p class="small muted">{n(brain.facts?.used)} facts have been used in answers · {n(brain.facts?.disputed)} disputed · avg confidence {brain.facts?.avg_confidence ? Math.round(brain.facts.avg_confidence * 100) + '%' : '—'}</p>
        <p class="small muted">Searchable by meaning: {n(brain.embeddings?.embedded)} of {n(brain.embeddings?.total)} memories have embeddings.</p>
        <span class="label">New facts per week {trend((brain.facts_per_week ?? []).map((r: any) => r.n))}</span>
        <Spark values={(brain.facts_per_week ?? []).map((r: any) => r.n)} labels={(brain.facts_per_week ?? []).map(wk)} />
        {#if brain.facts_by_origin?.length}<p class="faint small">Sources: {brain.facts_by_origin.map((o: any) => `${o.origin} ${o.n}`).join(' · ')}</p>{/if}
      {/if}
    </section>

    <!-- Learning -->
    <section class="card">
      <h3>Learning today</h3>
      {#if d?.learning?.error}<p class="muted small">{d.learning.error}</p>
      {:else if learning}
        <p class="small">{learning.today?.length ?? 0} topics today · web budget {learning.web_topics_today}/{learning.daily_web_budget}</p>
        {#each learning.today ?? [] as t}
          <div class="line"><span>{t.topic}</span><span class="faint small">{t.facts_added} facts · {t.origin}</span></div>
        {:else}<p class="faint small">Nothing learned yet today.</p>{/each}
        {#if learning.auto}
          <span class="label">Auto-learning (news, tech, code, machines, war)</span>
          <p class="small">{learning.auto.facts_today} / {learning.auto.target} facts today{learning.auto.paused ? ' · paused' : ''} · {learning.auto.articles_read_today} articles read · {learning.auto.failures_today} failures</p>
          {#each Object.entries(learning.auto.quota ?? {}) as [c, q]}
            <div class="line"><span>{c}</span><span class="faint small">{learning.auto.by_category?.[c] ?? 0} / {q}</span></div>
          {/each}
          {#if learning.auto.last_error}<p class="faint small">last error: {learning.auto.last_error}</p>{/if}
        {:else}<p class="faint small">Auto-learning is off (FRIDAY_AUTOLEARN=on to enable).</p>{/if}
        <span class="label">Topics per day (14d)</span>
        <Spark values={(learning.per_day ?? []).map((r: any) => r.topics)} labels={(learning.per_day ?? []).map(wk)} color="var(--info)" />
      {/if}
    </section>

    <!-- Training -->
    <section class="card">
      <h3>Training data</h3>
      {#if d?.training?.error}<p class="muted small">{d.training.error}</p>
      {:else if training}
        <div class="kpis">
          <div><b>{n(training.totals?.total)}</b><span>rows</span></div>
          <div><b>{n(training.totals?.rated)}</b><span>rated</span></div>
          <div><b>{n(training.totals?.validated)}</b><span>validated</span></div>
          <div><b>{n(training.totals?.corrections)}</b><span>corrections</span></div>
        </div>
        <table><thead><tr><th>Type</th><th>Rows</th><th>Rated</th><th>Avg ★</th></tr></thead><tbody>
          {#each training.by_type ?? [] as t}
            <tr><td class="mono">{t.task_type}</td><td class="mono">{n(t.n)}</td><td class="mono">{t.rated}</td><td class="mono">{t.rated ? f1(t.avg_rating) : '—'}</td></tr>
          {/each}
        </tbody></table>
        <span class="label">Rows per week</span>
        <Spark values={(training.per_week ?? []).map((r: any) => r.n)} labels={(training.per_week ?? []).map(wk)} color="var(--gain)" />
        <p class="faint small">{training.note}</p>
      {/if}
    </section>

    <!-- Intelligence -->
    <section class="card">
      <h3>Intelligence</h3>
      {#if d?.intelligence?.error}<p class="muted small">{d.intelligence.error}</p>
      {:else if intel}
        <div class="kpis">
          <div><b>{okPct(intel.tool_calls_per_week) ?? '—'}{okPct(intel.tool_calls_per_week) == null ? '' : '%'}</b><span>tool calls succeed</span></div>
          <div><b>{f1((intel.ratings_per_week ?? []).slice(-1)[0]?.avg_rating)}</b><span>latest weekly ★</span></div>
        </div>
        <span class="label">Tool success rate by week {trend((intel.tool_calls_per_week ?? []).map((r: any) => r.ok / Math.max(1, r.calls)))}</span>
        <Spark values={(intel.tool_calls_per_week ?? []).map((r: any) => Math.round((r.ok / Math.max(1, r.calls)) * 100))} labels={(intel.tool_calls_per_week ?? []).map(wk)} color="var(--gain)" />
        <span class="label">Your ratings (rated answers per week)</span>
        <Spark values={(intel.ratings_per_week ?? []).map((r: any) => r.rated)} labels={(intel.ratings_per_week ?? []).map(wk)} color="var(--info)" />
        {#if (intel.per_tool_30d ?? []).some((t: any) => t.errors > 0)}
          <p class="small muted">Tools with errors (30d): {intel.per_tool_30d.filter((t: any) => t.errors > 0).map((t: any) => `${t.tool} ${t.errors}/${t.calls}`).join(' · ')}</p>
        {/if}
        <p class="faint small">{intel.note}</p>
      {/if}
    </section>

    <!-- Models -->
    <section class="card">
      <h3>Models · last 30 days</h3>
      {#if d?.models?.error}<p class="muted small">{d.models.error}</p>
      {:else if models}
        {#if models.nvidia_30d?.length}
          <table><thead><tr><th>Model</th><th>Calls</th><th>Avg</th><th>p95</th><th>Err</th></tr></thead><tbody>
            {#each models.nvidia_30d as m}
              <tr><td class="mono" title={m.kind}>{m.model || m.kind}</td><td class="mono">{n(m.calls)}</td><td class="mono">{Math.round(m.avg_ms)} ms</td><td class="mono">{Math.round(m.p95_ms)} ms</td><td class="mono" class:bad={m.errors > 0}>{m.errors}</td></tr>
            {/each}
          </tbody></table>
        {:else}<p class="muted small">No NVIDIA calls recorded in 30 days.</p>{/if}
        <p class="faint small">{models.note}</p>
      {/if}
    </section>

    <!-- Research -->
    <section class="card">
      <h3>Research</h3>
      {#if d?.research?.error}<p class="muted small">{d.research.error}</p>
      {:else if research}
        <p class="small muted">Current: none. {research.note}</p>
        {#each research.completed ?? [] as t}
          <div class="line"><span>{t.topic}</span><span class="faint small">{t.facts_added} facts · {ago(t.learned_at)}</span></div>
        {:else}<p class="faint small">No research completed yet.</p>{/each}
      {/if}
    </section>

    <!-- Evolution -->
    <section class="card">
      <h3>Evolution {#if pendingProps}<span class="pill">{pendingProps} waiting</span>{/if}</h3>
      {#if d?.evolution?.error}<p class="muted small">{d.evolution.error}</p>
      {:else if evo}
        <p class="small muted">{(evo.counts ?? []).map((c: any) => `${c.n} ${c.status}`).join(' · ') || 'No improvement ideas yet.'}</p>
        {#each evo.pending ?? [] as p}<div class="line"><span>{p.text}</span></div>{/each}
        <a class="small" href="/proposals">Review and approve ideas →</a>
      {/if}
    </section>

    <!-- System health -->
    <section class="card">
      <h3>System health</h3>
      {#if d?.system?.error}<p class="muted small">{d.system.error}</p>
      {:else if system}
        {#each system as c}
          <div class="line"><span><span class="dot" class:ok={c.ok} class:bad={!c.ok}></span> {c.name}</span><span class="faint small">{c.detail}</span></div>
        {/each}
      {/if}
    </section>

    <!-- Autonomy -->
    <section class="card wide">
      <h3>Autonomy</h3>
      {#if d?.autonomy?.error}<p class="muted small">{d.autonomy.error}</p>
      {:else if auto}
        <p class="small"><b>Waiting for your yes:</b> {auto.permissions?.pending_approvals?.length ? '' : 'nothing'}</p>
        {#each auto.permissions?.pending_approvals ?? [] as p}<div class="line"><span>{p.draft}</span><span class="faint small">{p.channel}</span></div>{/each}
        <p class="small"><b>Needs your approval:</b> <span class="mono">{(auto.permissions?.write_tools ?? []).join(', ') || '—'}</span></p>
        <p class="small"><b>Runs on its own (read only):</b> <span class="mono faint">{(auto.permissions?.read_tools ?? []).join(', ')}</span></p>
        <ul class="small muted">{#each auto.permissions?.restrictions ?? [] as r}<li>{r}</li>{/each}</ul>
        <span class="label">Recent activity</span>
        {#each auto.recent_events ?? [] as e}<div class="line"><span>{e.what}</span><span class="faint small">{ago(e.created_at)}</span></div>{:else}<p class="faint small">No events yet.</p>{/each}
      {/if}
    </section>
  </div>
</div>

<style>
  .wrap { flex: 1; overflow-y: auto; padding: 28px clamp(16px, 4vw, 40px); display: flex; flex-direction: column; gap: 18px; }
  header { display: flex; justify-content: space-between; gap: 16px; align-items: flex-start; }
  h1 { font-size: 22px; margin: 0 0 6px; }
  h3 { margin: 0 0 10px; font-size: 14px; display: flex; gap: 8px; align-items: center; }
  .grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(340px, 1fr)); gap: 14px; align-items: start; }
  .card { background: var(--surface); border: 1px solid var(--line); border-radius: var(--r-lg); padding: 16px 18px; display: flex; flex-direction: column; gap: 8px; min-width: 0; }
  .wide { grid-column: 1 / -1; }
  .kpis { display: flex; gap: 20px; flex-wrap: wrap; }
  .kpis > div { display: flex; flex-direction: column; }
  .kpis b { font-size: 22px; font-weight: 650; }
  .kpis span, .label { font-size: 11px; color: var(--muted); }
  .label { text-transform: uppercase; letter-spacing: 0.04em; margin-top: 4px; }
  .line { display: flex; justify-content: space-between; gap: 12px; padding: 5px 0; border-top: 1px solid var(--line); font-size: 13px; }
  .line > span:first-child { min-width: 0; overflow-wrap: anywhere; }
  table { width: 100%; border-collapse: collapse; font-size: 12.5px; }
  th { text-align: left; color: var(--muted); font-weight: 500; padding: 3px 0; }
  td { padding: 4px 0; border-top: 1px solid var(--line); }
  .bad { color: var(--loss); }
  .dot { display: inline-block; width: 8px; height: 8px; border-radius: 50%; background: var(--faint); }
  .dot.ok { background: var(--gain); }
  .dot.bad { background: var(--loss); }
  .pill { font-size: 11px; background: var(--accent-soft); color: var(--accent); padding: 2px 8px; border-radius: 99px; }
  ul { margin: 0; padding-left: 18px; }
  a { color: var(--accent); }
</style>
