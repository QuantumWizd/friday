<script lang="ts">
  import Icon from '../../components/Icon.svelte';
  import Watchlist from './Watchlist.svelte';
  import PriceChart from './PriceChart.svelte';
  import ScorePanel from './ScorePanel.svelte';
  import AIDecision from './AIDecision.svelte';
  import Account from './Account.svelte';
  import Paper from './Paper.svelte';
  import Forecast from './Forecast.svelte';
  import { F, loadForecastStatus, loadForecasts } from './forecast.svelte';
  import { S, loadQuotes, select, loadStatus, refreshUpstox, refreshPaper, setView, runAI, type View } from './stocks.svelte';
  import { inr, fx, pct } from '../../lib/format';
  import { store } from '../../lib/api';
  import { navigate } from '../../lib/router.svelte';
  import { onMount } from 'svelte';

  let wlOpen = $state(false);
  let statusOpen = $state(false);
  let banner = $state<{ kind: 'ok' | 'err'; text: string } | null>(null);

  const q = $derived(S.quotes[S.active]);
  const price = $derived(S.tech?.price ?? (q && !q.error ? q.price : undefined));
  const change = $derived(S.tech?.change ?? q?.change);
  const changePct = $derived(S.tech?.change_pct ?? q?.change_pct);
  const name = $derived(q?.name || '');
  const analysis = $derived(S.analysis[S.active]);
  const running = $derived(S.aiRunning === S.active);

  const views: [View, string][] = [['analysis', 'Analysis'], ['account', 'My Upstox'], ['paper', 'Paper trading']];

  onMount(() => {
    const params = new URLSearchParams(location.search);
    if (params.get('connected')) banner = { kind: 'ok', text: 'Upstox connected. Your holdings and funds are below — Friday has read-only access.' };
    if (params.get('upstox_error')) banner = { kind: 'err', text: 'Upstox login failed: ' + params.get('upstox_error') };
    const want = (params.get('symbol') || '').toUpperCase();
    if (want && !S.wl.includes(want)) { S.wl.unshift(want); store('friday.stocks.wl', S.wl); }
    if (params.get('view')) setView(params.get('view') as View);
    if (params.has('connected') || params.has('upstox_error') || params.has('symbol')) navigate('/stocks', true);

    loadStatus();
    loadForecastStatus();
    refreshUpstox();
    refreshPaper();
    loadQuotes().then(() => {
      const first = want || store<string>('friday.stocks.active') || S.wl[0];
      if (first) select(S.wl.includes(first) ? first : S.wl[0]);
    });
    const t = setInterval(() => { if (!document.hidden) loadQuotes(); }, 60000);
    return () => clearInterval(t);
  });

  $effect(() => { if (S.active) loadForecasts(S.active); });

  const statusDots = $derived([
    S.status ? (S.status.ai_configured ? 'ok' : 'bad') : '',
    S.upstox?.connected ? 'ok' : '',
    'warn',
  ]);
</script>

<svelte:window onclick={() => (statusOpen = false)} />

<Watchlist bind:open={wlOpen} />

<section class="main">
  <header class="top">
    <button class="picker" onclick={() => (wlOpen = true)} aria-label="Choose a stock">
      <span class="sym">{S.view === 'analysis' ? S.active || 'Stocks' : 'Stocks'}</span>
      {#if S.view === 'analysis'}<Icon name="down" size={16} />{/if}
    </button>
    <div class="views" role="tablist">
      {#each views as [v, label] (v)}
        <button role="tab" aria-selected={S.view === v} class:on={S.view === v} onclick={() => setView(v)}>
          {label}{#if v === 'paper' && S.paperCount}<span class="count mono">{S.paperCount}</span>{/if}
        </button>
      {/each}
    </div>
    <div class="status-wrap">
      <button class="chip" onclick={(e) => { e.stopPropagation(); statusOpen = !statusOpen; }} aria-expanded={statusOpen}>
        <span class="dots">{#each statusDots as d, i (i)}<span class="dot {d}"></span>{/each}</span>
        <span class="st-t">Groq · Upstox · Paper mode</span>
        <Icon name="down" size={13} />
      </button>
      {#if statusOpen}
        <div class="status panel" onclick={(e) => e.stopPropagation()} role="presentation">
          <div class="srow"><span class="dot {statusDots[0]}"></span><div><b>AI model</b><span>{S.status ? (S.status.ai_configured ? 'Groq · ' + S.status.ai_model.split('/').pop() : 'Groq key missing — add GROQ_API_KEY') : 'AI offline'}</span></div></div>
          <div class="srow"><span class="dot {statusDots[1]}"></span><div><b>Upstox</b><span>{S.upstox?.connected ? 'Connected · ' + (S.upstox.user_name || S.upstox.user_id) : S.upstoxLocalOnly ? 'Only from this computer (localhost)' : 'Not connected'}</span></div>
            {#if !S.upstox?.connected && !S.upstoxLocalOnly}<button class="btn sm" onclick={() => { statusOpen = false; setView('account'); }}>Connect</button>{/if}</div>
          <div class="srow"><span class="dot warn"></span><div><b>Paper mode</b><span>Simulated trades only — Friday never places real orders</span></div></div>
        </div>
      {/if}
    </div>
  </header>

  <div class="body">
    {#if banner}
      <div class="banner" class:err={banner.kind === 'err'}><span>{banner.text}</span><button class="btn sm ghost" onclick={() => (banner = null)}>Dismiss</button></div>
    {/if}

    {#if S.view === 'analysis'}
      {#if !S.active}
        <div class="empty">Add a stock to your watchlist to start.</div>
      {:else}
        <div class="analysis">
          <div class="price-head">
            <div class="ph-left">
              <div class="name-line"><span class="name">{name || S.active}</span><span class="mono faint small">{S.active} · NSE</span></div>
              <div class="px-line">
                <span class="mono px" class:skel={price == null}>{price != null ? inr(price) : '₹0,000.00'}</span>
                {#if change != null}
                  <span class="badge pill {change > 0 ? 'buy' : change < 0 ? 'sell' : ''}">{change > 0 ? '+' : ''}{fx(change)} · {pct(changePct)}</span>
                {/if}
              </div>
            </div>
            <div class="sub" role="tablist">
              <button role="tab" class:on={S.sub === 'chart'} onclick={() => (S.sub = 'chart')}>Chart</button>
              <button role="tab" class:on={S.sub === 'forecast'} onclick={() => (S.sub = 'forecast')}>
                Forecast{#if F.running === S.active}<span class="spinner xs"></span>{:else if F.list[S.active]?.length}<span class="badge mini info">5D</span>{/if}
              </button>
              <button role="tab" class:on={S.sub === 'ai'} onclick={() => (S.sub = 'ai')}>
                AI decision{#if analysis}<span class="badge mini {/BUY/.test(analysis.final_signal) ? 'buy' : /SELL/.test(analysis.final_signal) ? 'sell' : 'hold'}">{analysis.final_signal}</span>{:else if running}<span class="spinner xs"></span>{/if}
              </button>
            </div>
          </div>

          {#if S.sub === 'forecast'}
            {#key S.active}<Forecast symbol={S.active} />{/key}
          {:else if S.sub === 'ai'}
            {#if running && !analysis}
              <div class="panel empty grow-box"><span class="spinner"></span>Reading news and asking the AI about {S.active}…</div>
            {:else if S.aiError[S.active] && !analysis}
              <div class="panel empty grow-box down">{S.aiError[S.active]}<button class="btn" onclick={() => runAI(true)}>Try again</button></div>
            {:else if analysis}
              <AIDecision a={analysis} />
            {:else}
              <div class="panel empty grow-box">No AI decision for {S.active} yet.<button class="btn primary" onclick={() => runAI(true)}>Run AI analysis</button></div>
            {/if}
          {:else}
            <div class="chart-row">
              <div class="chart-col">
                {#key S.active}<PriceChart symbol={S.active} />{/key}
              </div>
              <ScorePanel />
            </div>
          {/if}
        </div>
      {/if}
    {:else if S.view === 'account'}
      <div class="scroll"><Account /></div>
    {:else}
      <div class="scroll"><Paper /></div>
    {/if}
  </div>
</section>

<style>
  .main { flex: 1; min-width: 0; height: 100%; display: flex; flex-direction: column; }
  .top { height: 56px; flex-shrink: 0; display: flex; align-items: center; gap: 12px; padding: 0 20px 0 24px; border-bottom: 1px solid var(--line); }
  .picker { display: none; align-items: center; gap: 6px; border: 0; background: none; cursor: pointer; color: var(--text); padding: 0; }
  .picker .sym { font-size: 20px; font-weight: 700; letter-spacing: -0.02em; }
  .views { display: flex; gap: 4px; }
  .views button { display: flex; align-items: center; gap: 6px; height: 32px; padding: 0 12px; border-radius: 8px; border: 0; background: none; color: var(--muted); font-size: 13px; cursor: pointer; white-space: nowrap; }
  .views button:hover { color: var(--text); }
  .views button.on { background: var(--raised); color: var(--text); font-weight: 500; }
  .count { font-size: 11px; color: var(--faint); }
  .status-wrap { margin-left: auto; position: relative; }
  .dots { display: flex; gap: 4px; }
  .dots .dot { width: 6px; height: 6px; }
  .st-t { font-size: 12px; }
  .status { position: absolute; right: 0; top: 40px; z-index: 30; width: 320px; padding: 8px; display: flex; flex-direction: column; box-shadow: 0 16px 40px rgba(0, 0, 0, 0.5); }
  .srow { display: flex; align-items: center; gap: 12px; padding: 10px; border-radius: 10px; }
  .srow > div { flex: 1; display: flex; flex-direction: column; font-size: 13px; }
  .srow b { font-weight: 500; }
  .srow span { color: var(--muted); font-size: 12px; }

  .body { flex: 1; min-height: 0; display: flex; flex-direction: column; gap: 16px; padding: 24px; }
  .banner { display: flex; align-items: center; justify-content: space-between; gap: 12px; padding: 10px 10px 10px 16px; border-radius: 12px; background: var(--gain-soft); color: var(--gain); font-size: 14px; }
  .banner.err { background: var(--loss-soft); color: var(--loss); }
  .scroll { flex: 1; min-height: 0; overflow-y: auto; margin: -4px -24px -24px; padding: 4px 24px 32px; }
  .analysis { flex: 1; min-height: 0; display: flex; flex-direction: column; gap: 20px; }
  .price-head { display: flex; justify-content: space-between; align-items: flex-end; gap: 16px; flex-wrap: wrap; }
  .ph-left { display: flex; flex-direction: column; gap: 6px; }
  .name-line { display: flex; align-items: baseline; gap: 10px; flex-wrap: wrap; }
  .name { font-size: 22px; font-weight: 600; letter-spacing: -0.02em; }
  .small { font-size: 12px; }
  .px-line { display: flex; align-items: center; gap: 12px; flex-wrap: wrap; }
  .px { font-size: 40px; font-weight: 500; letter-spacing: -0.03em; line-height: 1.1; }
  .pill { height: 26px; font-size: 13px; font-weight: 500; }
  .sub { display: flex; padding: 3px; border-radius: 10px; background: var(--surface); border: 1px solid var(--line); }
  .sub button { display: flex; align-items: center; gap: 8px; height: 30px; padding: 0 14px; border: 0; border-radius: 7px; background: none; color: var(--muted); font-size: 13px; cursor: pointer; }
  .sub button.on { background: var(--raised); color: var(--text); font-weight: 500; }
  .badge.mini { height: 18px; font-size: 10px; padding: 0 5px; }
  .spinner.xs { width: 12px; height: 12px; border-width: 2px; }
  .chart-row { flex: 1; min-height: 0; display: flex; gap: 24px; }
  .chart-col { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 16px; }
  .grow-box { flex: 1; flex-direction: row; justify-content: center; gap: 12px; }

  @media (max-width: 1180px) {
    .chart-row { flex-direction: column; overflow-y: auto; }
    .chart-col { min-height: 460px; }
    .analysis { overflow-y: auto; }
  }
  @media (max-width: 1000px) {
    .picker { display: inline-flex; }
    .top { padding: 0 12px 0 16px; }
    .st-t { display: none; }
  }
  @media (max-width: 760px) {
    .top { height: auto; flex-wrap: wrap; padding: 10px 16px 12px; gap: 10px; border-bottom: 0; }
    .views { order: 3; width: 100%; padding: 3px; border-radius: 10px; background: var(--surface); border: 1px solid var(--line); }
    .views button { flex: 1; justify-content: center; height: 32px; }
    .body { padding: 4px 16px 16px; }
    .scroll { margin: 0 -16px -16px; padding: 0 16px 24px; }
    .name { font-size: 13px; font-weight: 400; color: var(--muted); letter-spacing: 0; }
    .px { font-size: 34px; }
    .analysis { gap: 16px; }
  }
</style>
