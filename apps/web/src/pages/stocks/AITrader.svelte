<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from './stocks.svelte';
  import { toast } from '../../lib/toast.svelte';

  let t = $state<any>(null);
  let err = $state('');
  let busy = $state(false);
  let sb = $state<any>(null);
  let sbBusy = $state(false);

  async function loadScore() {
    sbBusy = true;
    try {
      sb = await api('/trader/scoreboard', { local: true });
    } catch (e) {
      toast((e as Error).message, 'err');
    } finally {
      sbBusy = false;
    }
  }

  async function load() {
    try {
      t = await api('/trader/status', { local: true });
      err = '';
    } catch (e) {
      err = (e as Error).message;
    }
  }
  async function toggle() {
    await api(t.paused ? '/trader/resume' : '/trader/pause', { method: 'POST', local: true });
    toast(t.paused ? 'AI trader resumed' : 'AI trader paused', 'ok');
    load();
  }
  async function run(job: string, force = false) {
    busy = true;
    try {
      await api(`/trader/run-now?job=${job}${force ? '&force=1' : ''}`, { method: 'POST', local: true });
      toast(`Started ${job}`, 'ok');
      setTimeout(load, 1500);
    } catch (e) {
      toast((e as Error).message, 'err');
    } finally {
      busy = false;
    }
  }
  const when = (s: string) => new Date(s).toLocaleString('en-IN', { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' });

  onMount(() => {
    load();
    const id = setInterval(load, 15000);
    return () => clearInterval(id);
  });
</script>

{#if t}
  <section class="ai">
    <div class="sec-h">
      <h3>AI trader</h3>
      <span class="badge pill {!t.enabled ? '' : t.paused ? 'sell' : 'buy'}">
        {!t.enabled ? 'switched off on server' : t.paused ? 'paused' : 'trading'}
      </span>
      <span class="grow"></span>
      {#if t.enabled}<button class="btn sm" onclick={toggle}>{t.paused ? 'Resume' : 'Pause (kill switch)'}</button>{/if}
    </div>

    {#if !t.enabled}
      <p class="muted small">Set <span class="mono">FRIDAY_TRADER=on</span> on the server to let Friday trade by itself. Paper money only — you control the capital.</p>
    {:else}
      <p class="muted small">
        Screens all of NSE each evening, analyses the best {t.limits.candidates} at 09:30 and 13:30, reviews positions at 15:00.
        Limits: {t.limits.max_positions} positions · {t.limits.max_buys_per_day} buys/day · stops after −{t.limits.daily_loss_pct}% in a day · pauses at −{t.limits.drawdown_pct}% drawdown.
        {#if t.breaker_tripped}<b class="down"> Drawdown breaker tripped.</b>{/if}
        Buys today: {t.buys_today}.
      </p>
    {/if}

    <div class="runs">
      <button class="btn sm" disabled={busy} onclick={() => run('screen')}>Screen market now</button>
      <button class="btn sm" disabled={busy} onclick={() => run('scan')}>Scan for buys</button>
      <button class="btn sm" disabled={busy} onclick={() => run('review')}>Review positions</button>
      {#if t.progress}<span class="faint small mono">{t.progress}</span>{/if}
    </div>

    {#if Object.keys(t.last_runs).length}
      <div class="faint small">
        {#each Object.entries(t.last_runs) as [k, v] (k)}<div><span class="mono">{k}</span> · {v}</div>{/each}
      </div>
    {/if}

    {#if t.shortlist_size}
      <div class="faint small">Shortlist: {t.shortlist_size} stocks · top: {t.shortlist_top.map((r: any) => r.symbol).join(', ')}</div>
    {/if}

    <div class="decs">
      <span class="label">Recent decisions (everything is saved for training)</span>
      {#if !t.decisions.length}<div class="faint small">No decisions yet.</div>{/if}
      {#each t.decisions as d (d.id)}
        <div class="dec">
          <span class="mono">{when(d.ts)}</span>
          <span class="badge pill {d.action === 'buy' ? 'buy' : d.action === 'sell' ? 'sell' : ''}">{d.action}</span>
          <b>{d.symbol}</b>
          <span class="muted small">
            {#if d.qty}{d.qty} @ {d.price} · {/if}{d.signal}{d.confidence ? ` · ${Math.round(d.confidence * 100)}%` : ''}
            {#if d.guard_reason} — {d.guard_reason}{:else if d.reasons?.length} — {d.reasons[0]}{/if}
          </span>
          {#if d.closed_at}
            <span class="small {d.outcome_pnl > 0 ? 'up' : 'down'}">closed {d.outcome_reason}: {d.outcome_pnl > 0 ? '+' : ''}{Math.round(d.outcome_pnl)} ({d.outcome_pct?.toFixed(1)}%)</span>
          {/if}
        </div>
      {/each}
    </div>

    <div class="decs">
      <span class="label">Scoreboard — is it any good?</span>
      {#if !sb}
        <div><button class="btn sm" disabled={sbBusy} onclick={loadScore}>{sbBusy ? 'Calculating…' : 'Compare with Nifty & a rules-only strategy'}</button></div>
      {:else}
        <table class="sb small">
          <thead><tr><th></th><th>Trades</th><th>Win rate</th><th>Avg return</th><th>Avg vs Nifty</th><th>Profit factor</th></tr></thead>
          <tbody>
            <tr><td>AI trader</td><td>{sb.ai.trades}</td><td>{sb.ai.win_rate_pct}%</td><td>{sb.ai.avg_return_pct}%</td><td>{sb.ai.avg_alpha_pct}%</td><td>{sb.ai.profit_factor}</td></tr>
            <tr><td>Rules only (backtest)</td><td>{sb.technical_only.trades}</td><td>{sb.technical_only.win_rate_pct}%</td><td>{sb.technical_only.avg_return_pct}%</td><td>{sb.technical_only.avg_alpha_pct}%</td><td>{sb.technical_only.profit_factor}</td></tr>
          </tbody>
        </table>
        <div class="small"><b>{sb.verdict}</b></div>
        <div class="faint small">{sb.technical_only_period}. {sb.benchmark} {sb.benchmark_return_pct}% over that period.</div>
        {#each sb.caveats as c}<div class="faint small">• {c}</div>{/each}
      {/if}
    </div>
  </section>
{:else if err}
  <div class="faint small">AI trader unavailable: {err}</div>
{/if}

<style>
  .ai { border: 1px solid var(--line); border-radius: var(--r-lg); padding: 14px 16px; display: flex; flex-direction: column; gap: 10px; margin-bottom: 18px; }
  .sec-h { display: flex; align-items: center; gap: 10px; }
  .sec-h h3 { margin: 0; font-size: 14px; }
  .grow { flex: 1; }
  .runs { display: flex; gap: 8px; flex-wrap: wrap; align-items: center; }
  .decs { display: flex; flex-direction: column; gap: 6px; max-height: 280px; overflow-y: auto; }
  .dec { display: flex; gap: 8px; align-items: baseline; flex-wrap: wrap; font-size: 13px; padding: 4px 0; border-top: 1px solid var(--line); }
  .sb { border-collapse: collapse; }
  .sb th, .sb td { text-align: left; padding: 3px 12px 3px 0; }
  .up { color: var(--gain); }
  .down { color: var(--loss); }
</style>
