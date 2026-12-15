<script lang="ts">
  import Icon from '../../components/Icon.svelte';
  import AITrader from './AITrader.svelte';
  import IntradayTrader from './IntradayTrader.svelte';
  import { api, refreshPaper, paperOrder, openAnalysis } from './stocks.svelte';
  import { fx, money, signedMoney, pct, tone } from '../../lib/format';
  import { toast } from '../../lib/toast.svelte';

  let s = $state<any>(null);
  let failed = $state(false);
  let menu = $state(false);
  let resetOpen = $state(false);
  let cap = $state(100000);

  async function load() {
    const j = await refreshPaper();
    if (!j) { failed = true; return; }
    failed = false;
    s = j.summary;
    cap = s.starting_cash;
  }
  async function reset() {
    try {
      await api('/paper/reset', { method: 'POST', body: { capital: Number(cap) || 100000 } });
      toast('Paper portfolio reset', 'ok');
      resetOpen = false;
      load();
    } catch (e) { toast((e as Error).message, 'err'); }
  }
  async function sellAll(sym: string) {
    if (await paperOrder(sym, 'SELL', 'manual', 0)) load();
  }
  $effect(() => { load(); });

  const progress = (p: any) => {
    if (!p.stop_loss || !p.target || p.target === p.stop_loss) return null;
    return Math.max(0, Math.min(100, ((p.last_price - p.stop_loss) / (p.target - p.stop_loss)) * 100));
  };
</script>

{#if failed}
  <div class="panel empty">Paper trading only works from the computer Friday runs on (localhost).</div>
{:else if !s}
  <div class="empty"><span class="spinner"></span></div>
{:else}
  <div class="paper">
    <div class="head">
      <div class="eq">
        <span class="label">Paper portfolio · since {new Date(s.created_at).toLocaleDateString('en-IN', { day: 'numeric', month: 'short' })}</span>
        <div class="eq-row">
          <span class="mono big">{money(s.equity)}</span>
          <span class="badge {s.total_pnl > 0 ? 'buy' : s.total_pnl < 0 ? 'sell' : ''} pill">{signedMoney(s.total_pnl)} · {pct(s.total_pnl_pct)}</span>
        </div>
        <div class="rules">
          <span class="chip static">≈1% risk per trade</span>
          <span class="chip static">Max 10% per position</span>
          <span class="chip static">No leverage · no shorting</span>
        </div>
      </div>
      <div class="acts">
        <button class="btn" onclick={load}><Icon name="refresh" size={14} />Refresh</button>
        <div class="more">
          <button class="btn icon" onclick={() => (menu = !menu)} aria-label="More"><Icon name="dots" size={18} stroke={3} /></button>
          {#if menu}
            <div class="menu panel">
              <button onclick={() => { menu = false; resetOpen = true; }}>Reset portfolio…</button>
            </div>
          {/if}
        </div>
      </div>
    </div>

    {#if resetOpen}
      <div class="reset">
        <span>Reset to</span>
        <input class="input mono" type="number" min="1000" step="1000" bind:value={cap} aria-label="Starting capital" />
        <span class="muted small">All paper positions and history will be cleared.</span>
        <span class="grow"></span>
        <button class="btn ghost" onclick={() => (resetOpen = false)}>Cancel</button>
        <button class="btn danger" onclick={reset}>Reset portfolio</button>
      </div>
    {/if}

    <AITrader />
    <IntradayTrader />

    <div class="metrics">
      <div><span class="k">Cash</span><span class="v mono">{money(s.cash)}</span></div>
      <div><span class="k">Invested</span><span class="v mono">{money(s.invested)}</span></div>
      <div><span class="k">Open positions</span><span class="v mono">{s.positions.length}</span></div>
      <div><span class="k">Closed · win rate</span><span class="v mono" class:faint={!s.closed_trades}>{s.closed_trades} · {s.closed_trades ? s.win_rate + '%' : '—'}</span></div>
    </div>

    <section>
      <div class="sec-h"><h3>Open positions</h3><span class="faint mono small">Exits run automatically at stop or target · unrealised {signedMoney(s.unrealised)}</span></div>
      {#if s.positions.length}
        <div class="tbl-wrap"><table class="tbl">
          <thead><tr><th>Stock</th><th>Qty</th><th>Avg</th><th>LTP</th><th>P&amp;L</th><th class="track-h">Stop → target</th><th></th></tr></thead>
          <tbody>
            {#each s.positions as p (p.symbol)}
              {@const pr = progress(p)}
              <tr>
                <td><div class="sym">{p.symbol}</div><div class="nm">{p.name || ''}</div></td>
                <td>{p.qty}</td><td class="muted">{fx(p.avg_price)}</td><td>{fx(p.last_price)}</td>
                <td class={tone(p.unrealised)}>{signedMoney(p.unrealised)}<div class="nm">{pct(p.pnl_pct)}</div></td>
                <td class="track-c">
                  {#if pr != null}<div class="trk"><div style="width:{pr}%"></div></div>{/if}
                  <div class="trk-l"><span class="down">{p.stop_loss ? fx(p.stop_loss) : '—'}</span><span class="up">{p.target ? fx(p.target) : '—'}</span></div>
                </td>
                <td class="row-acts"><button class="btn sm ghost" onclick={() => openAnalysis(p.symbol)}>Analyse</button><button class="btn sm danger" onclick={() => sellAll(p.symbol)}>Sell</button></td>
              </tr>
            {/each}
          </tbody>
        </table></div>
      {:else}
        <div class="empty">No paper positions. Run the AI analysis on a stock and press <b>Paper BUY</b> to start.</div>
      {/if}
    </section>

    <section>
      <div class="sec-h"><h3>Trade history</h3><span class="faint mono small">{s.trades.length} trades</span></div>
      {#if s.trades.length}
        <div class="tbl-wrap"><table class="tbl">
          <thead><tr><th>Time</th><th class="l">Trade</th><th>Qty</th><th>Price</th><th>Value</th><th>Realised</th><th class="l">Source</th></tr></thead>
          <tbody>
            {#each s.trades.slice(0, 50) as t, i (i)}
              <tr>
                <td class="faint">{new Date(t.time).toLocaleString('en-IN', { day: '2-digit', month: 'short', hour: '2-digit', minute: '2-digit' })}</td>
                <td class="l"><span class="badge {t.side === 'BUY' ? 'buy' : 'sell'}">{t.side}</span> {t.symbol}</td>
                <td>{t.qty}</td><td class="muted">{fx(t.price)}</td><td>{money(t.value)}</td>
                <td class={tone(t.realised)}>{t.side === 'SELL' ? signedMoney(t.realised) : ''}</td>
                <td class="l faint src">{t.source}{t.note ? ' · ' + t.note : ''}</td>
              </tr>
            {/each}
          </tbody>
        </table></div>
      {:else}<div class="empty">Trades you make appear here.</div>{/if}
    </section>
  </div>
{/if}

<style>
  .paper { display: flex; flex-direction: column; gap: 28px; }
  .head { display: flex; justify-content: space-between; align-items: flex-start; gap: 16px; flex-wrap: wrap; }
  .eq { display: flex; flex-direction: column; gap: 8px; }
  .eq-row { display: flex; align-items: center; gap: 14px; flex-wrap: wrap; }
  .big { font-size: clamp(34px, 5vw, 48px); font-weight: 500; letter-spacing: -0.04em; line-height: 1.05; }
  .pill { height: 28px; font-size: 13px; padding: 0 10px; }
  .rules { display: flex; gap: 8px; flex-wrap: wrap; padding-top: 4px; }
  .chip.static { cursor: default; height: 26px; font-size: 12px; }
  .chip.static:hover { background: none; color: var(--muted); }
  .acts { display: flex; gap: 8px; }
  .btn.icon { width: 40px; padding: 0; }
  .more { position: relative; }
  .menu { position: absolute; right: 0; top: 46px; z-index: 10; padding: 6px; min-width: 190px; }
  .menu button { width: 100%; text-align: left; padding: 9px 10px; border: 0; background: none; border-radius: 8px; cursor: pointer; font-size: 14px; color: var(--loss); }
  .menu button:hover { background: var(--raised); }
  .reset { display: flex; align-items: center; gap: 12px; flex-wrap: wrap; padding: 12px 14px; border-radius: 12px; background: var(--loss-soft); border: 1px solid rgba(255, 107, 94, 0.3); }
  .reset .input { width: 140px; }
  .grow { flex: 1; }
  .metrics { display: flex; border-top: 1px solid var(--line); border-bottom: 1px solid var(--line); }
  .metrics > div { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 4px; padding: 16px 24px; border-left: 1px solid var(--line); }
  .metrics > div:first-child { border-left: 0; padding-left: 0; }
  .k { font-size: 13px; color: var(--muted); }
  .v { font-size: 20px; }
  section { display: flex; flex-direction: column; gap: 10px; }
  .sec-h { display: flex; justify-content: space-between; align-items: baseline; gap: 12px; flex-wrap: wrap; }
  h3 { font-size: 16px; font-weight: 600; }
  .small { font-size: 12px; }
  .sym { font-weight: 500; }
  .nm { font-family: var(--sans); font-size: 12px; color: var(--faint); }
  .tbl .l { text-align: left; }
  .track-h { text-align: left !important; padding-left: 28px !important; }
  .track-c { min-width: 200px; padding-left: 28px !important; }
  .trk { height: 4px; border-radius: 999px; background: var(--raised); margin-bottom: 6px; }
  .trk div { height: 4px; border-radius: 999px; background: var(--gain); }
  .trk-l { display: flex; justify-content: space-between; font-size: 12px; }
  .row-acts { display: flex; gap: 6px; justify-content: flex-end; }
  .src { font-family: var(--sans); }
  @media (max-width: 900px) {
    .metrics { flex-wrap: wrap; }
    .metrics > div { flex: 1 1 45%; padding: 12px 0; border-left: 0; }
  }
</style>
