<script lang="ts">
  import Icon from '../../components/Icon.svelte';
  import { S, api, addSym, removeSym, select, loadQuotes } from './stocks.svelte';
  import { fx, pct, sigClass } from '../../lib/format';

  let { open = $bindable(false) }: { open?: boolean } = $props();

  let q = $state('');
  let results = $state<{ symbol: string; name: string }[]>([]);
  let sel = $state(0);
  let show = $state(false);
  let t: ReturnType<typeof setTimeout> | undefined;

  function onInput() {
    clearTimeout(t);
    const v = q.trim();
    if (!v) { show = false; return; }
    t = setTimeout(async () => {
      try {
        const j = await api<{ results: { symbol: string; name: string }[] }>('/search?q=' + encodeURIComponent(v));
        results = j.results ?? []; sel = 0; show = true;
      } catch {}
    }, 180);
  }
  function pick(sym: string) { q = ''; show = false; addSym(sym); open = false; }
  function onKey(e: KeyboardEvent) {
    if (!show) return;
    if (e.key === 'ArrowDown') { sel = Math.min(sel + 1, results.length - 1); e.preventDefault(); }
    if (e.key === 'ArrowUp') { sel = Math.max(sel - 1, 0); e.preventDefault(); }
    if (e.key === 'Enter' && results[sel]) pick(results[sel].symbol);
    if (e.key === 'Escape') show = false;
  }
  function choose(sym: string) { select(sym); open = false; }

  function spark(vals: number[] | undefined) {
    const v = (vals ?? []).filter((x) => x != null);
    if (v.length < 2) return '';
    const mn = Math.min(...v), mx = Math.max(...v), r = mx - mn || 1;
    return v.map((x, i) => `${((i / (v.length - 1)) * 40).toFixed(1)},${(20 - ((x - mn) / r) * 18).toFixed(1)}`).join(' ');
  }
</script>

<div class="scrim" class:show={open} onclick={() => (open = false)} role="presentation"></div>
<aside class="wl" class:open>
  <div class="head">
    <span class="title">Stocks</span>
    <span class="label nse">NSE</span>
  </div>
  <div class="search">
    <Icon name="search" size={15} />
    <input
      bind:value={q}
      oninput={onInput}
      onkeydown={onKey}
      onblur={() => setTimeout(() => (show = false), 120)}
      placeholder="Add a stock, e.g. TATAMOTORS"
      aria-label="Search NSE stocks"
    />
    {#if show}
      <div class="results">
        {#if !results.length}<div class="res none">No NSE stock matches</div>{/if}
        {#each results as r, i (r.symbol)}
          <button class="res" class:sel={i === sel} onmousedown={() => pick(r.symbol)}><b class="mono">{r.symbol}</b><span>{r.name}</span></button>
        {/each}
      </div>
    {/if}
  </div>
  <div class="meta">
    <span class="label">Watchlist · {S.wl.length}</span>
    <button class="refresh" onclick={() => loadQuotes(true)} title={S.quotesError ? 'Could not refresh: ' + S.quotesError : 'Refresh'}>
      {S.quotesError ? 'Retry' : S.quotesAt || '…'}
    </button>
  </div>
  <div class="rows">
    {#if !S.wl.length}<div class="empty">Your watchlist is empty. Search above to add a stock.</div>{/if}
    {#each S.wl as sym (sym)}
      {@const qt = S.quotes[sym]}
      <div class="row" class:active={S.active === sym}>
        <button class="pick" onclick={() => choose(sym)}>
          <span class="name">
            <span class="sym-line"><span class="sym mono">{sym}</span>{#if qt && !qt.error}<span class="badge {sigClass(qt.signal)}">{qt.signal.replace('STRONG ', 'S.')}</span>{/if}</span>
            <span class="nm" class:skel={!qt}>{qt ? (qt.error ? qt.error.slice(0, 60) : qt.name) : 'loading name'}</span>
          </span>
          {#if qt && !qt.error}
            <svg class="spark" viewBox="0 0 40 22" preserveAspectRatio="none" aria-hidden="true">
              <polyline points={spark(qt.spark)} fill="none" stroke={qt.change >= 0 ? 'var(--gain)' : 'var(--loss)'} stroke-width="1.5" />
            </svg>
            <span class="px">
              <span class="mono">{fx(qt.price)}</span>
              <span class="mono ch" class:up={qt.change_pct > 0} class:down={qt.change_pct < 0}>{pct(qt.change_pct)}</span>
            </span>
          {:else if !qt}
            <span class="px"><span class="mono skel">0,000.00</span></span>
          {/if}
        </button>
        <button class="rm" onclick={() => removeSym(sym)} title="Remove {sym}" aria-label="Remove {sym}"><Icon name="x" size={13} /></button>
      </div>
    {/each}
  </div>
</aside>

<style>
  .wl {
    width: 300px; flex-shrink: 0; height: 100%; display: flex; flex-direction: column; gap: 12px;
    padding: 16px 12px; background: var(--surface); border-right: 1px solid var(--line);
  }
  .head { display: flex; justify-content: space-between; align-items: center; padding: 4px 8px; }
  .title { font-size: 15px; font-weight: 600; }
  .nse { font-size: 11px; color: var(--faint); }
  .search {
    position: relative; display: flex; align-items: center; gap: 8px; height: 40px; padding: 0 12px;
    border-radius: 10px; border: 1px solid var(--line); background: var(--raised); color: var(--faint);
  }
  .search:focus-within { border-color: #3c3c42; }
  .search input { flex: 1; min-width: 0; border: 0; background: transparent; outline: none; font-size: 14px; }
  .results {
    position: absolute; left: 0; right: 0; top: 44px; z-index: 20; max-height: 320px; overflow-y: auto;
    border-radius: 12px; background: var(--raised); border: 1px solid var(--line); box-shadow: 0 16px 40px rgba(0, 0, 0, 0.5);
  }
  .res { display: flex; gap: 10px; align-items: baseline; width: 100%; padding: 10px 12px; border: 0; background: transparent; text-align: left; cursor: pointer; color: var(--muted); font-size: 13px; }
  .res b { color: var(--text); font-weight: 500; }
  .res.sel, .res:hover { background: var(--line); }
  .res.none { cursor: default; }
  .meta { display: flex; justify-content: space-between; align-items: center; padding: 4px 8px 0; }
  .meta .label { font-size: 11px; color: var(--faint); }
  .refresh { border: 0; background: none; font-family: var(--mono); font-size: 12px; color: var(--faint); cursor: pointer; }
  .refresh:hover { color: var(--text); }
  .rows { flex: 1; overflow-y: auto; display: flex; flex-direction: column; gap: 2px; }
  .row { position: relative; display: flex; align-items: center; border-radius: 10px; }
  .row:hover, .row.active { background: var(--raised); }
  .pick { flex: 1; min-width: 0; display: flex; align-items: center; gap: 10px; height: 54px; padding: 0 10px; border: 0; background: none; cursor: pointer; text-align: left; color: inherit; }
  .name { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 2px; }
  .sym-line { display: flex; align-items: center; gap: 6px; }
  .sym { font-size: 13px; font-weight: 500; }
  .badge { height: 17px; font-size: 10px; padding: 0 5px; border-radius: 4px; }
  .nm { font-size: 12px; color: var(--faint); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .spark { width: 40px; height: 22px; flex-shrink: 0; }
  .px { width: 72px; flex-shrink: 0; display: flex; flex-direction: column; align-items: flex-end; gap: 2px; font-size: 13px; }
  .ch { font-size: 12px; color: var(--muted); }
  .rm {
    position: absolute; right: 2px; top: 4px; width: 22px; height: 22px; border-radius: 6px; border: 0;
    background: var(--line); color: var(--muted); display: none; align-items: center; justify-content: center; cursor: pointer;
  }
  .row:hover .rm { display: flex; }
  .rm:hover { color: var(--loss); }
  .scrim { display: none; }
  @media (max-width: 1000px) {
    .wl { position: fixed; top: 0; bottom: 0; left: 0; z-index: 60; width: min(320px, 88vw); transform: translateX(-102%); transition: transform 0.2s ease; box-shadow: 0 0 40px rgba(0, 0, 0, 0.6); }
    .wl.open { transform: none; }
    .scrim { display: block; position: fixed; inset: 0; z-index: 55; background: rgba(0, 0, 0, 0.5); opacity: 0; pointer-events: none; transition: opacity 0.2s; }
    .scrim.show { opacity: 1; pointer-events: auto; }
    .rm { display: flex; position: static; margin-right: 6px; background: transparent; }
  }
</style>
