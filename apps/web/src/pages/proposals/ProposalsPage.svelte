<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../../lib/api';
  import { toast } from '../../lib/toast.svelte';

  interface Proposal { id: number; kind: string; text: string; evidence: string; status: 'pending' | 'approved' | 'rejected'; created_at: string }
  interface ToolStat { tool: string; calls: number; errors: number; avg_ms: number; last_error?: string }

  let proposals = $state<Proposal[]>([]);
  let stats = $state<ToolStat[]>([]);
  let loading = $state(true);
  let busy = $state(false);
  let err = $state('');

  const pending = $derived(proposals.filter((p) => p.status === 'pending'));
  const approved = $derived(proposals.filter((p) => p.status === 'approved'));
  const rejected = $derived(proposals.filter((p) => p.status === 'rejected'));

  async function load() {
    try {
      const [p, s] = await Promise.all([api<{ proposals: Proposal[] }>('/v1/proposals/'), api<{ tools: ToolStat[] }>('/v1/proposals/stats')]);
      proposals = p.proposals;
      stats = s.tools;
      err = '';
    } catch (e) {
      err = e instanceof Error ? e.message : 'Could not load';
    } finally {
      loading = false;
    }
  }

  async function decide(p: Proposal, verb: 'approve' | 'reject') {
    try {
      await api(`/v1/proposals/${p.id}/${verb}`, { method: 'POST', local: true });
      toast(verb === 'approve' ? 'Approved — Friday will follow this from the next chat.' : 'Rejected.', 'info');
      await load();
    } catch (e) {
      toast(e instanceof Error ? e.message : 'Failed', 'error');
    }
  }

  async function reflect() {
    busy = true;
    try {
      const r = await api<{ added: Proposal[] }>('/v1/proposals/reflect', { method: 'POST', local: true });
      toast(r.added.length ? `${r.added.length} new idea(s).` : 'Nothing worth changing yet.', 'info');
      await load();
    } catch (e) {
      toast(e instanceof Error ? e.message : 'Failed', 'error');
    } finally {
      busy = false;
    }
  }

  onMount(load);
</script>

<div class="wrap">
  <header>
    <div>
      <h1>How Friday learns</h1>
      <p class="muted">Each week Friday reviews how its tools performed and which answers you rated poorly, then suggests changes to its own behaviour. <b>Nothing changes until you approve it.</b></p>
    </div>
    <button class="btn" onclick={reflect} disabled={busy}>{busy ? 'Reflecting…' : 'Reflect now'}</button>
  </header>

  {#if err}<p class="muted">{err}</p>{/if}

  <section class="card">
    <h3>Waiting for your decision</h3>
    {#if loading}<p class="muted small">Loading…</p>
    {:else if !pending.length}<p class="muted small">No pending ideas.</p>
    {:else}
      {#each pending as p (p.id)}
        <div class="prop">
          <p class="txt">{p.text}</p>
          {#if p.evidence}<p class="faint small">Why: {p.evidence}</p>{/if}
          <div class="row">
            <button class="btn sm primary" onclick={() => decide(p, 'approve')}>Approve</button>
            <button class="btn sm" onclick={() => decide(p, 'reject')}>Reject</button>
            <span class="faint small">{p.kind === 'tool_hint' ? 'tool hint' : 'prompt rule'}</span>
          </div>
        </div>
      {/each}
    {/if}
  </section>

  <section class="card">
    <h3>Rules in force</h3>
    {#if !approved.length}<p class="muted small">None yet — Friday runs on its built-in prompt.</p>{/if}
    {#each approved as p (p.id)}
      <div class="prop"><p class="txt">{p.text}</p>
        <div class="row"><button class="btn sm danger" onclick={() => decide(p, 'reject')}>Revoke</button></div>
      </div>
    {/each}
  </section>

  <section class="card">
    <h3>Tool performance · last 7 days</h3>
    {#if !stats.length}<p class="muted small">No tool calls recorded yet.</p>
    {:else}
      <table>
        <thead><tr><th>Tool</th><th>Calls</th><th>Errors</th><th>Avg</th></tr></thead>
        <tbody>
          {#each stats as t (t.tool)}
            <tr><td class="mono">{t.tool}</td><td class="mono">{t.calls}</td><td class="mono" class:bad={t.errors > 0}>{t.errors}</td><td class="mono">{Math.round(t.avg_ms)} ms</td></tr>
          {/each}
        </tbody>
      </table>
    {/if}
  </section>

  {#if rejected.length}
    <details class="card">
      <summary>Rejected ({rejected.length})</summary>
      {#each rejected as p (p.id)}
        <div class="prop"><p class="txt faint">{p.text}</p>
          <div class="row"><button class="btn sm ghost" onclick={() => decide(p, 'approve')}>Approve after all</button></div>
        </div>
      {/each}
    </details>
  {/if}
</div>

<style>
  .wrap { flex: 1; overflow-y: auto; padding: 28px clamp(16px, 4vw, 40px); display: flex; flex-direction: column; gap: 18px; max-width: 860px; }
  header { display: flex; justify-content: space-between; gap: 16px; align-items: flex-start; }
  h1 { font-size: 22px; margin: 0 0 6px; }
  h3 { margin: 0 0 10px; font-size: 14px; }
  .card { background: var(--surface); border: 1px solid var(--line); border-radius: var(--r-lg); padding: 16px 18px; }
  .prop { padding: 10px 0; border-top: 1px solid var(--line); }
  .prop:first-of-type { border-top: 0; }
  .txt { margin: 0 0 6px; }
  .row { display: flex; gap: 8px; align-items: center; margin-top: 8px; }
  table { width: 100%; border-collapse: collapse; font-size: 13px; }
  th { text-align: left; color: var(--muted); font-weight: 500; padding: 4px 0; }
  td { padding: 6px 0; border-top: 1px solid var(--line); }
  .bad { color: var(--loss); }
  summary { cursor: pointer; color: var(--muted); }
</style>
