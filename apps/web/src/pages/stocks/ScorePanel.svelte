<script lang="ts">
  import Icon from '../../components/Icon.svelte';
  import { S, runAI } from './stocks.svelte';
  import { fx, tone, sigClass } from '../../lib/format';

  const t = $derived(S.tech);
  let all = $state(false);

  const reasons = $derived(
    (t?.signals ?? []).map((s) => {
      const m = s.match(/^([+-]\d+)\s+(.*)$/);
      return m ? { n: parseInt(m[1]), v: m[1], text: m[2] } : { n: 0, v: '0', text: s };
    }),
  );

  const indicators = $derived.by(() => {
    if (!t) return [];
    const range = t.high_52w - t.low_52w;
    const pos52 = range > 0 ? Math.round(((t.price - t.low_52w) / range) * 100) : 0;
    return [
      { k: 'RSI 14', v: fx(t.rsi14, 1), s: t.rsi14 >= 70 ? 'Overbought' : t.rsi14 <= 30 ? 'Oversold' : 'Neutral', c: t.rsi14 >= 70 ? 'down' : t.rsi14 <= 30 ? 'up' : '' },
      { k: 'MACD', v: fx(t.macd), s: 'Signal ' + fx(t.macd_signal), c: tone(t.macd_hist) },
      { k: 'EMA 20 / 50', v: fx(t.ema20, 0), s: 'EMA 50 ' + fx(t.ema50, 0), c: '' },
      { k: '200-day avg', v: t.sma200 ? fx(t.sma200, 0) : '—', s: t.sma200 ? (t.price > t.sma200 ? 'Price above' : 'Price below') : 'Not enough history', c: t.sma200 ? tone(t.price - t.sma200) : '' },
      { k: 'Bollinger', v: fx(t.bb_lower, 0) + '–' + fx(t.bb_upper, 0), s: 'Mid ' + fx(t.bb_middle, 0), c: '' },
      { k: 'ATR 14', v: fx(t.atr14), s: 'Avg daily range', c: '' },
      { k: 'Volume', v: fx(t.volume_ratio, 2) + '×', s: 'vs 20-day average', c: t.volume_ratio >= 1.5 ? 'up' : '' },
      { k: 'Support / resist.', v: fx(t.support, 0) + ' / ' + fx(t.resistance, 0), s: '20-day low / high', c: '' },
      { k: '52-week range', v: pos52 + '%', s: fx(t.low_52w, 0) + ' – ' + fx(t.high_52w, 0), c: '' },
    ];
  });

  const has = $derived(!!S.analysis[S.active]);
  const running = $derived(S.aiRunning === S.active);
</script>

<aside class="score panel">
  <div class="row-h">
    <span class="label">Technical score</span>
    {#if t}<span class="badge {sigClass(t.signal)}">{t.signal}</span>{/if}
  </div>

  {#if S.techError}
    <div class="err">{S.techError}</div>
  {:else}
    <div class="big">
      <span class="mono val {tone(t?.score)}" class:skel={!t}>{t ? (t.score > 0 ? '+' : '') + t.score : '+00'}</span>
      <span class="muted small">of ±100{t ? ' · ' + t.trend : ''}</span>
    </div>
    <div class="gauge" aria-hidden="true">
      <div class="track"></div>
      {#if t}<div class="mk" style="left:{(t.score + 100) / 2}%"></div>{/if}
    </div>
    <div class="ticks mono"><span>−100</span><span>0</span><span>+100</span></div>

    <div class="list">
      {#if !t}
        {#each [1, 2, 3, 4] as i (i)}<div class="li"><span class="skel">loading signal text</span><span class="skel">+00</span></div>{/each}
      {:else if all}
        {#each indicators as it (it.k)}
          <div class="li ind"><span><span class="k">{it.k}</span><span class="s">{it.s}</span></span><span class="mono {it.c}">{it.v}</span></div>
        {/each}
      {:else}
        {#each reasons.slice(0, 6) as r, i (i)}
          <div class="li"><span class="k">{r.text}</span><span class="mono {tone(r.n)}">{r.v}</span></div>
        {/each}
      {/if}
    </div>
    {#if t}
      <button class="link" onclick={() => (all = !all)}>{all ? 'Show score reasons' : `See all ${indicators.length} indicators`}</button>
    {/if}
  {/if}

  <div class="grow"></div>
  <div class="cta">
    <button class="btn primary lg block" disabled={!S.active || running} onclick={() => runAI(has)}>
      {#if running}<span class="spinner"></span>Analysing…{:else}<Icon name="spark" size={16} />{has ? 'Re-run AI analysis' : 'Run AI analysis'}{/if}
    </button>
    <span class="faint tiny">Groq reads these numbers + 7 days of news</span>
  </div>
</aside>

<style>
  .score { width: 320px; flex-shrink: 0; display: flex; flex-direction: column; gap: 16px; padding: 20px; min-height: 0; overflow-y: auto; }
  .row-h { display: flex; justify-content: space-between; align-items: center; }
  .big { display: flex; align-items: baseline; gap: 10px; }
  .val { font-size: 48px; font-weight: 500; letter-spacing: -0.04em; line-height: 1; }
  .small { font-size: 13px; text-transform: capitalize; }
  .gauge { position: relative; height: 6px; }
  .track { position: absolute; inset: 0; border-radius: 999px; background: linear-gradient(90deg, var(--loss), var(--raised) 50%, var(--gain)); }
  .mk { position: absolute; top: -5px; width: 4px; height: 16px; margin-left: -2px; border-radius: 2px; background: var(--text); }
  .ticks { display: flex; justify-content: space-between; font-size: 11px; color: var(--faint); margin-top: -8px; }
  .list { display: flex; flex-direction: column; border-top: 1px solid var(--line); }
  .li { display: flex; justify-content: space-between; align-items: center; gap: 12px; padding: 10px 0; border-bottom: 1px solid var(--line); font-size: 13px; }
  .li:last-child { border-bottom: 0; }
  .li .k { color: var(--muted); }
  .li.ind > span:first-child { display: flex; flex-direction: column; }
  .li .s { font-size: 11px; color: var(--faint); }
  .link { align-self: flex-start; border: 0; background: none; padding: 0; color: var(--info); font-size: 13px; cursor: pointer; }
  .grow { flex: 1; }
  .cta { display: flex; flex-direction: column; gap: 8px; align-items: center; }
  .tiny { font-size: 12px; }
  .err { color: var(--loss); font-size: 14px; }
  @media (max-width: 1180px) { .score { width: 100%; overflow: visible; } }
</style>
