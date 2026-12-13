<script lang="ts">
  import Icon from '../../components/Icon.svelte';
  import { S, api, refreshUpstox, openAnalysis } from './stocks.svelte';
  import { fx, money, signedMoney, pct, tone } from '../../lib/format';
  import { toast } from '../../lib/toast.svelte';

  let loading = $state(true);
  let funds = $state<any>(null), fundsErr = $state('');
  let hold = $state<any[]>([]), holdErr = $state('');
  let pos = $state<any[]>([]), posErr = $state('');
  let confirmOff = $state(false);

  async function load() {
    loading = true;
    const st = await refreshUpstox();
    if (!st?.connected) { loading = false; return; }
    const [f, h, p] = await Promise.allSettled([api('/account/funds'), api('/account/holdings'), api('/account/positions')]);
    if ([f, h, p].some((r) => r.status === 'rejected' && /not connected/i.test((r.reason as Error).message))) {
      await refreshUpstox(); loading = false; return;
    }
    funds = f.status === 'fulfilled' ? f.value : null; fundsErr = f.status === 'rejected' ? (f.reason as Error).message : '';
    hold = h.status === 'fulfilled' ? h.value.holdings ?? [] : []; holdErr = h.status === 'rejected' ? (h.reason as Error).message : '';
    pos = p.status === 'fulfilled' ? (p.value.positions ?? []).filter((x: any) => x.quantity !== 0) : []; posErr = p.status === 'rejected' ? (p.reason as Error).message : '';
    loading = false;
  }

  async function disconnect() {
    confirmOff = false;
    await api('/account/disconnect', { method: 'POST' }).catch(() => {});
    toast('Upstox disconnected');
    load();
  }

  $effect(() => { load(); });

  const inv = $derived(hold.reduce((a, x) => a + x.invested, 0));
  const val = $derived(hold.reduce((a, x) => a + x.value, 0));
  const pnl = $derived(val - inv);
  const day = $derived(hold.reduce((a, x) => a + x.day_change * x.quantity, 0));
  const redirect = $derived(S.upstox?.redirect_url ?? 'http://localhost:7080/auth/upstox/callback');
</script>

{#if S.upstoxLocalOnly}
  <div class="panel pad empty">The account page only works from the computer Friday runs on — open <span class="code">http://localhost:{location.port || 80}/stocks</span>.</div>
{:else if loading && !S.upstox}
  <div class="panel pad empty"><span class="spinner"></span>Loading your Upstox account…</div>
{:else if !S.upstox?.connected}
  <div class="connect panel">
    <div class="c-left">
      <h2>Connect your Upstox demat account</h2>
      <p class="muted">
        {S.upstox?.configured
          ? 'See your holdings, positions and available funds next to Friday’s analysis, and run the AI on stocks you already own.'
          : 'First create a free developer app on Upstox so Friday is allowed to read your account.'}
      </p>
      <ul class="safe">
        <li><Icon name="shield" size={16} /><span><b>Read-only.</b> Friday reads holdings, positions and funds. It has no code that places real orders.</span></li>
        <li><Icon name="shield" size={16} /><span>You log in on Upstox’s own page — Friday never sees your password or PIN.</span></li>
        <li><Icon name="shield" size={16} /><span>Upstox ends the session daily at 3:30 AM, so you reconnect once each trading day.</span></li>
        <li><Icon name="shield" size={16} /><span>Only works from this computer (localhost).</span></li>
      </ul>
    </div>
    <div class="c-right">
      {#if S.upstox?.configured}
        <a class="btn primary lg" href="/auth/upstox/login"><Icon name="wallet" size={16} />Connect Upstox</a>
        <p class="faint small">You’ll be sent to Upstox to log in, then brought back here. Redirect URL in your Upstox app: <span class="code">{redirect}</span></p>
      {:else}
        <ol>
          <li>Open <a class="code" href="https://account.upstox.com/developer/apps" target="_blank" rel="noopener">account.upstox.com/developer/apps</a> and click <b>New App</b>.</li>
          <li>Set the <b>Redirect URL</b> to exactly: <span class="code">{redirect}</span></li>
          <li>Copy the <b>API Key</b> and <b>API Secret</b> into Friday’s <span class="code">.env</span> as <span class="code">UPSTOX_API_KEY</span> and <span class="code">UPSTOX_API_SECRET</span>.</li>
          <li>Restart Friday, then come back here and click <b>Connect Upstox</b>.</li>
        </ol>
      {/if}
    </div>
  </div>
{:else}
  <div class="acct">
    <div class="head">
      <div>
        <h2>{S.upstox.user_name || 'Upstox account'}</h2>
        <p class="muted small">Client ID {S.upstox.user_id} · read-only{S.upstox.expires_at ? ' · session ends ' + new Date(S.upstox.expires_at).toLocaleString('en-IN', { weekday: 'short', hour: '2-digit', minute: '2-digit' }) : ''}</p>
      </div>
      <div class="acts">
        <button class="btn" onclick={load} disabled={loading}><Icon name="refresh" size={14} />Refresh</button>
        {#if confirmOff}
          <button class="btn danger" onclick={disconnect}>Disconnect</button>
          <button class="btn ghost" onclick={() => (confirmOff = false)}>Cancel</button>
        {:else}
          <button class="btn ghost" onclick={() => (confirmOff = true)}>Disconnect…</button>
        {/if}
      </div>
    </div>

    <div class="metrics">
      <div><span class="k">Available to trade</span><span class="v mono">{funds ? money(funds.available_to_trade) : '—'}</span><span class="s">{funds ? 'Cash ' + money(funds.cash_available) : fundsErr}</span></div>
      <div><span class="k">Holdings value</span><span class="v mono">{money(val)}</span><span class="s">{hold.length} stocks</span></div>
      <div><span class="k">Total P&amp;L</span><span class="v mono {tone(pnl)}">{signedMoney(pnl)}</span><span class="s">{inv ? pct((pnl / inv) * 100) + ' on ' + money(inv) : '—'}</span></div>
      <div><span class="k">Today’s change</span><span class="v mono {tone(day)}">{signedMoney(day)}</span><span class="s">{funds ? 'Margin used ' + money(funds.margin_used) : ''}</span></div>
    </div>

    <section>
      <div class="sec-h"><h3>Holdings</h3><span class="faint small">{holdErr || 'long-term · from Upstox'}</span></div>
      {#if hold.length}
        <div class="tbl-wrap"><table class="tbl">
          <thead><tr><th>Stock</th><th>Qty</th><th>Avg</th><th>LTP</th><th>Value</th><th>P&amp;L</th><th>Today</th><th></th></tr></thead>
          <tbody>
            {#each hold as x (x.symbol)}
              <tr>
                <td><div class="sym">{x.symbol}</div><div class="nm">{x.name}</div></td>
                <td>{fx(x.quantity, 0)}</td><td class="muted">{fx(x.average_price)}</td><td>{fx(x.last_price)}</td><td>{money(x.value)}</td>
                <td class={tone(x.pnl)}>{signedMoney(x.pnl)}<div class="nm">{pct(x.pnl_pct)}</div></td>
                <td class={tone(x.day_change_pct)}>{pct(x.day_change_pct)}</td>
                <td><button class="btn sm ghost" onclick={() => openAnalysis(x.symbol)}>Analyse</button></td>
              </tr>
            {/each}
          </tbody>
        </table></div>
      {:else}<div class="empty">No holdings in this account.</div>{/if}
    </section>

    <section>
      <div class="sec-h"><h3>Positions today</h3><span class="faint small">{posErr || 'intraday / short-term'}</span></div>
      {#if pos.length}
        <div class="tbl-wrap"><table class="tbl">
          <thead><tr><th>Stock</th><th>Qty</th><th>Avg</th><th>LTP</th><th>P&amp;L</th><th></th></tr></thead>
          <tbody>
            {#each pos as x, i (i)}
              <tr>
                <td><div class="sym">{x.symbol}</div><div class="nm">{x.product} · {x.exchange}</div></td>
                <td class:down={x.quantity < 0}>{fx(x.quantity, 0)}</td><td class="muted">{fx(x.average_price)}</td><td>{fx(x.last_price)}</td>
                <td class={tone(x.pnl)}>{signedMoney(x.pnl)}</td>
                <td><button class="btn sm ghost" onclick={() => openAnalysis(x.symbol)}>Analyse</button></td>
              </tr>
            {/each}
          </tbody>
        </table></div>
      {:else}<div class="empty">No open positions today.</div>{/if}
    </section>
  </div>
{/if}

<style>
  .pad { padding: 24px; flex-direction: row; justify-content: center; }
  .connect { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 32px; padding: 28px; }
  .connect h2 { font-size: 22px; font-weight: 600; letter-spacing: -0.02em; margin-bottom: 8px; }
  .c-left { display: flex; flex-direction: column; gap: 6px; }
  .c-right { display: flex; flex-direction: column; gap: 14px; justify-content: center; }
  .safe { list-style: none; padding: 0; margin: 12px 0 0; display: flex; flex-direction: column; gap: 10px; font-size: 14px; color: var(--muted); }
  .safe li { display: flex; gap: 10px; align-items: flex-start; }
  .safe :global(svg) { color: var(--gain); flex-shrink: 0; margin-top: 2px; }
  ol { margin: 0; padding-left: 20px; display: flex; flex-direction: column; gap: 10px; font-size: 14px; color: var(--muted); line-height: 1.6; }
  .small { font-size: 13px; }
  .acct { display: flex; flex-direction: column; gap: 28px; }
  .head { display: flex; justify-content: space-between; align-items: flex-start; gap: 16px; flex-wrap: wrap; }
  .head h2 { font-size: 22px; font-weight: 600; letter-spacing: -0.02em; }
  .acts { display: flex; gap: 8px; }
  .metrics { display: flex; border-top: 1px solid var(--line); border-bottom: 1px solid var(--line); }
  .metrics > div { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 4px; padding: 16px 24px; border-left: 1px solid var(--line); }
  .metrics > div:first-child { border-left: 0; padding-left: 0; }
  .k { font-size: 13px; color: var(--muted); }
  .v { font-size: 20px; }
  .s { font-size: 12px; color: var(--faint); }
  section { display: flex; flex-direction: column; gap: 10px; }
  .sec-h { display: flex; justify-content: space-between; align-items: baseline; gap: 12px; }
  h3 { font-size: 16px; font-weight: 600; }
  .sym { font-weight: 500; }
  .nm { font-family: var(--sans); font-size: 12px; color: var(--faint); max-width: 220px; overflow: hidden; text-overflow: ellipsis; }
  @media (max-width: 900px) {
    .connect { grid-template-columns: 1fr; padding: 20px; }
    .metrics { flex-wrap: wrap; }
    .metrics > div { flex: 1 1 45%; padding: 12px 0; border-left: 0; }
  }
</style>
