<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from './stocks.svelte';
  import { toast } from '../../lib/toast.svelte';

  let t = $state<any>(null);
  let sb = $state<any>(null);
  let err = $state('');
  let busy = $state(false);

  async function load() {
    try {
      t = await api('/intraday/status', { local: true });
      sb = await api('/intraday/scoreboard', { local: true });
      err = '';
    } catch (e) {
      err = (e as Error).message;
    }
  }
  async function post(path: string, msg: string) {
    busy = true;
    try {
      await api(path, { method: 'POST', local: true });
      toast(msg, 'ok');
      setTimeout(load, 1500);
    } catch (e) {
      toast((e as Error).message, 'err');
    } finally {
      busy = false;
    }
  }
  async function kill() {
    if (!confirm('Close every intraday position now and block new trades until you resume?')) return;
    await post('/intraday/kill', 'Kill switch pressed: all positions closed');
  }
  const when = (s: string) => new Date(s).toLocaleTimeString('en-IN', { hour: '2-digit', minute: '2-digit' });
  const inr = (v: number) => (v < 0 ? '−' : '') + '₹' + Math.abs(Math.round(v)).toLocaleString('en-IN');

  onMount(() => {
    load();
    const id = setInterval(load, 20000);
    return () => clearInterval(id);
  });
</script>

{#if t}
  <section class="ai">
    <div class="sec-h">
      <h3>Intraday trader</h3>
      <span class="badge pill {!t.enabled ? '' : t.paused || t.halted ? 'sell' : 'buy'}">
        {!t.enabled ? 'switched off on server' : t.paused ? 'paused' : t.halted ? 'stopped today' : 'trading'}
      </span>
      <span class="faint small">{t.window} · {t.now}</span>
      <span class="grow"></span>
      {#if t.enabled}
        <button class="btn sm" disabled={busy} onclick={() => post(t.paused ? '/intraday/resume' : '/intraday/pause', t.paused ? 'Intraday trader resumed' : 'Intraday trader paused')}>{t.paused ? 'Resume' : 'Pause'}</button>
        <button class="btn sm danger" disabled={busy} onclick={kill}>Kill switch</button>
      {/if}
    </div>

    {#if !t.enabled}
      <p class="muted small">Set <span class="mono">FRIDAY_INTRADAY=on</span> on the server to start it. Paper money only, separate from the swing trader above, and always flat by 15:10.</p>
    {:else}
      <p class="muted small">
        Opening-range breakouts on a liquid watchlist, trending days only. Risk {t.limits.risk_per_trade_pct}% per trade · {t.limits.max_open_positions} positions · {t.limits.max_trades_per_day} trades/day · stops after −{t.limits.daily_loss_pct}% in a day or {t.limits.max_consecutive_losses} losses in a row · square-off 15:10.
        {#if t.halted}<b class="down"> {t.halted}.</b>{/if}
      </p>
      <div class="kpis">
        <div><span class="label">Today net</span><b class={t.day_pnl >= 0 ? 'up' : 'down'}>{inr(t.day_pnl)}</b></div>
        <div><span class="label">Equity</span><b>{inr(t.equity)}</b></div>
        <div><span class="label">Entries</span><b>{t.day.entries}/{t.limits.max_trades_per_day}</b></div>
        <div><span class="label">Market</span><b>{t.regime.regime || '—'}</b></div>
      </div>
      {#if t.regime.why}<div class="faint small">{t.regime.why}</div>{/if}
      {#if t.last_scan}<div class="faint small mono">{t.last_scan}</div>{/if}
    {/if}

    <div class="runs">
      <button class="btn sm" disabled={busy} onclick={() => post('/intraday/run-now?job=premarket', 'Building watchlist')}>Build watchlist</button>
      <button class="btn sm" disabled={busy} onclick={() => post('/intraday/run-now?job=scan&force=1', 'Scanning')}>Scan now</button>
      <button class="btn sm" disabled={busy} onclick={() => post('/intraday/run-now?job=squareoff', 'Squaring off')}>Square off</button>
      {#if t.progress}<span class="faint small mono">{t.progress}</span>{/if}
    </div>

    {#if t.watchlist?.length}
      <div class="faint small">Watchlist ({t.watchlist.length}): {t.watchlist.map((w: any) => w.symbol).join(', ')}</div>
    {/if}

    {#if t.positions?.length}
      <div class="decs">
        <span class="label">Open positions</span>
        {#each t.positions as p (p.symbol)}
          <div class="dec">
            <span class="badge pill {p.side === 'long' ? 'buy' : 'sell'}">{p.side}</span>
            <b>{p.symbol}</b>
            <span class="muted small">{p.qty} @ {p.entry} · stop {p.stop} · target {p.target} · now {p.price}</span>
            <span class="small {p.unrealised >= 0 ? 'up' : 'down'}">{inr(p.unrealised)} ({p.r_now}R)</span>
          </div>
        {/each}
      </div>
    {/if}

    <div class="decs">
      <span class="label">Today's decisions (everything is saved for training)</span>
      {#if !t.decisions?.length}<div class="faint small">No decisions yet today.</div>{/if}
      {#each t.decisions ?? [] as d (d.id)}
        <div class="dec">
          <span class="mono">{when(d.ts)}</span>
          <span class="badge pill {d.action === 'BUY' ? 'buy' : d.action === 'SELL_SHORT' ? 'sell' : ''}">{d.action.toLowerCase()}</span>
          <b>{d.symbol}</b>
          <span class="muted small">{d.qty ? `${d.qty} @ ${d.entry} · ` : ''}{d.reason}</span>
          {#if d.closed_at}
            <span class="small {d.net_pnl > 0 ? 'up' : 'down'}">closed {d.exit_reason}: {inr(d.net_pnl)} ({d.r_multiple?.toFixed(1)}R)</span>
          {/if}
        </div>
      {/each}
    </div>

    {#if sb}
      {@const m = sb.metrics}
      {@const na = (v, f) => (v === null || v === undefined ? 'unavailable' : f(v))}
      {@const h = sb.comparison?.rules_only}
      <div class="decs">
        <span class="label">Scoreboard (real paper trades)</span>
        <div class="small">{m.closed_trades} closed · net {inr(m.net_pnl)} after {inr(m.costs)} costs · slippage {inr(m.slippage)}</div>
        <div class="small">
          win rate {na(m.win_rate_pct, (v) => v + '%')} · avg win {na(m.avg_win, inr)} · avg loss {na(m.avg_loss, inr)} ·
          profit factor {na(m.profit_factor, (v) => v)} · net expectancy {na(m.net_expectancy, (v) => inr(v) + '/trade')} ·
          max drawdown {inr(m.max_drawdown)} ({m.max_drawdown_pct}%)
        </div>
        <div class="faint small">Sharpe: {na(m.sharpe, (v) => v)} — {m.sharpe_note}</div>
        <div class="small"><b>{sb.verdict}</b></div>
        {#if h}
          <div class="faint small">
            Hypothetical rules-only (every setup that passed the coded checks, AI ignored; not real trades):
            {h.closed_trades} closed · net {inr(h.net_pnl)} · expectancy {na(h.net_expectancy, (v) => inr(v) + '/trade')}
            {#if sb.comparison.net_pnl_difference !== null && sb.comparison.net_pnl_difference !== undefined}
              · AI-filtered minus rules-only {inr(sb.comparison.net_pnl_difference)}
            {/if}
          </div>
        {/if}
        {#each sb.caveats as c}<div class="faint small">• {c}</div>{/each}
      </div>
    {/if}
  </section>
{:else if err}
  <div class="faint small">Intraday trader unavailable: {err}</div>
{/if}

<style>
  .ai { border: 1px solid var(--line); border-radius: var(--r-lg); padding: 14px 16px; display: flex; flex-direction: column; gap: 10px; margin-bottom: 18px; }
  .sec-h { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; }
  .sec-h h3 { margin: 0; font-size: 14px; }
  .grow { flex: 1; }
  .kpis { display: flex; gap: 24px; flex-wrap: wrap; }
  .kpis > div { display: flex; flex-direction: column; gap: 2px; }
  .runs { display: flex; gap: 8px; flex-wrap: wrap; align-items: center; }
  .decs { display: flex; flex-direction: column; gap: 6px; max-height: 280px; overflow-y: auto; }
  .dec { display: flex; gap: 8px; align-items: baseline; flex-wrap: wrap; font-size: 13px; padding: 4px 0; border-top: 1px solid var(--line); }
  .up { color: var(--gain); }
  .down { color: var(--loss); }
</style>
