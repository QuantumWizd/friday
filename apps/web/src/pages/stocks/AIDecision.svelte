<script lang="ts">
  import Icon from '../../components/Icon.svelte';
  import { S, api, paperOrder, runAI, type Analysis } from './stocks.svelte';
  import { fx, inr, money, sigClass, tone, ago, clock } from '../../lib/format';

  let { a }: { a: Analysis } = $props();

  const ai = $derived(a.ai);
  const conf = $derived(ai ? Math.round(ai.confidence * 100) : 0);
  const views = $derived(Object.fromEntries((ai?.headlines ?? []).map((h) => [h.index, h])));
  const sentiment = $derived.by(() => {
    const v = Object.values(views);
    return { pos: v.filter((x) => x.sentiment === 'positive').length, neg: v.filter((x) => x.sentiment === 'negative').length, n: v.length };
  });

  // price track: stop ── entry ── target
  const track = $derived.by(() => {
    if (!ai?.entry || !ai.stop_loss || !ai.target) return null;
    const risk = Math.abs(ai.entry - ai.stop_loss), reward = Math.abs(ai.target - ai.entry);
    return { risk, reward };
  });

  let qty = $state<number | ''>('');
  let qtyNote = $state('');
  let ordering = $state(false);
  const held = $derived(S.paperPos[a.symbol] ?? 0);

  async function suggest(sym: string) {
    try {
      const s = await api<{ qty: number; price: number; stop_loss: number }>('/paper/suggest/' + encodeURIComponent(sym));
      qty = s.qty || '';
      qtyNote = s.qty ? `≈ ${money(s.qty * s.price)} · stop ${fx(s.stop_loss)}` : 'not enough paper cash';
    } catch { qtyNote = ''; }
  }
  $effect(() => { suggest(a.symbol); });

  async function order(side: 'BUY' | 'SELL') {
    ordering = true;
    await paperOrder(a.symbol, side, 'ai', side === 'SELL' ? 0 : Number(qty) || 0);
    ordering = false;
    suggest(a.symbol);
  }
</script>

<div class="decision">
  <div class="main-col">
    <div class="verdict">
      <div class="v-left">
        <span class="label">AI decision · {clock(a.generated_at)}</span>
        <span class="word {sigClass(a.final_signal)}">{a.final_signal}</span>
      </div>
      {#if ai}
        <div class="v-mid">
          <div class="kv"><span>Confidence</span><b class="mono">{conf}%</b></div>
          <div class="bar"><div style="width:{conf}%"></div></div>
          <span class="faint tiny">AI verdict: <span class={sigClass(ai.verdict) === 'buy' ? 'up' : sigClass(ai.verdict) === 'sell' ? 'down' : ''}>{ai.verdict}</span></span>
        </div>
        <div class="v-right">
          <div class="kv"><span>Combined score</span><b class="mono {tone(a.combined_score)}">{a.combined_score > 0 ? '+' : ''}{a.combined_score}</b></div>
          <div class="split"><div class="tech"></div><div class="news"></div></div>
          <div class="kv mono tiny">
            <span class="info-c">TECH 60% · {a.technical.score > 0 ? '+' : ''}{a.technical.score}</span>
            <span class="acc-c">NEWS 40% · {ai.news_score > 0 ? '+' : ''}{Math.round(ai.news_score * 100)}</span>
          </div>
        </div>
      {/if}
    </div>

    {#if !ai}
      <div class="warnbox">
        <b>AI analysis unavailable</b>
        <span>{a.ai_error || 'unknown error'} — showing the technical-only signal.</span>
      </div>
    {:else}
      <div class="plan panel">
        <div class="kv"><span class="label">Trade plan{ai.horizon ? ' · ' + ai.horizon : ''}</span><span class="mono rr">RISK : REWARD {a.risk_reward ? '1 : ' + fx(a.risk_reward) : '—'}</span></div>
        {#if track}
          <div class="ptrack"><div class="risk" style="flex:{track.risk}"></div><div class="reward" style="flex:{track.reward}"></div></div>
        {/if}
        <div class="prices">
          <div><span class="down tiny">Stop-loss</span><span class="mono pv">{inr(ai.stop_loss)}</span></div>
          <div class="c"><span class="muted tiny">Entry</span><span class="mono pv">{inr(ai.entry)}</span></div>
          <div class="r"><span class="up tiny">Target</span><span class="mono pv">{inr(ai.target)}</span></div>
        </div>
      </div>

      <div class="reads">
        <div><span class="label">Chart read</span><p>{ai.technical_view}</p></div>
        <div><span class="label">News read</span><p>{ai.news_summary}</p></div>
      </div>
      <div class="reads why">
        <div><h3 class="up">Why</h3>{#each ai.reasons?.length ? ai.reasons : ['—'] as r, i (i)}<p class="muted">+ {r}</p>{/each}</div>
        <div><h3 class="down">Risks</h3>{#each ai.risks?.length ? ai.risks : ['—'] as r, i (i)}<p class="muted">− {r}</p>{/each}</div>
      </div>
    {/if}

    {#if a.gate_notes?.length}
      <div class="gate" class:warn={/HOLD/.test(a.final_signal) && ai && !/HOLD/.test(ai.verdict)}>
        <span class="label">Risk checks</span>
        {#each a.gate_notes as n, i (i)}<span>{n}</span>{/each}
      </div>
    {/if}

    <div class="trade">
      <Icon name="flask" size={16} class="acc-c" />
      <span class="muted nowrap">Paper trade</span>
      <div class="qty">
        <button onclick={() => (qty = Math.max(1, (Number(qty) || 1) - 1))} aria-label="Less">−</button>
        <input type="number" min="1" bind:value={qty} aria-label="Quantity" />
        <button onclick={() => (qty = (Number(qty) || 0) + 1)} aria-label="More">+</button>
      </div>
      <span class="faint mono tiny note">{qtyNote}</span>
      <span class="grow"></span>
      <button class="btn danger" disabled={!held || ordering} onclick={() => order('SELL')} title={held ? '' : 'No paper position to sell'}>Paper SELL{held ? ' ' + held : ''}</button>
      <button class="btn primary" disabled={ordering || !qty} onclick={() => order('BUY')}>Paper BUY {qty || ''}</button>
    </div>
  </div>

  <aside class="news panel">
    <div class="kv"><span class="label">News · 7 days</span><span class="faint tiny">{a.news.length ? 'Google News' : ''}</span></div>
    {#if sentiment.n}
      <div class="sent"><div class="pos" style="flex:{sentiment.pos || 0.0001}"></div><div class="neu" style="flex:{sentiment.n - sentiment.pos - sentiment.neg || 0.0001}"></div><div class="neg" style="flex:{sentiment.neg || 0.0001}"></div></div>
    {/if}
    {#if !a.news.length}
      <div class="empty">{a.news_error ? 'News unavailable: ' + a.news_error : 'No headlines in the last 7 days.'}</div>
    {/if}
    <div class="nlist">
      {#each a.news as n, i (i)}
        {@const v = views[i]}
        <a href={n.url} target="_blank" rel="noopener noreferrer" class="n">
          <span class="nt">{n.title}</span>
          <span class="nm">
            {#if v}<span class="badge {v.sentiment === 'positive' ? 'buy' : v.sentiment === 'negative' ? 'sell' : ''}">{v.sentiment.toUpperCase()}</span>{/if}
            <span class="faint">{n.source}{n.published ? ' · ' + ago(n.published) : ''}{v ? ' · ' + v.impact + ' impact' : ''}</span>
          </span>
          {#if v?.why}<span class="why-t muted">{v.why}</span>{/if}
        </a>
      {/each}
    </div>
    <button class="btn sm ghost rerun" onclick={() => runAI(true)} disabled={!!S.aiRunning}><Icon name="refresh" size={14} />Re-run with fresh news</button>
  </aside>
</div>

<style>
  .decision { flex: 1; min-height: 0; display: flex; gap: 24px; }
  .main-col { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 20px; overflow-y: auto; padding-bottom: 4px; }
  .verdict { display: flex; gap: 28px; align-items: flex-end; flex-wrap: wrap; padding-bottom: 20px; border-bottom: 1px solid var(--line); }
  .v-left { display: flex; flex-direction: column; gap: 4px; margin-right: auto; }
  .word { font-size: clamp(56px, 8vw, 88px); font-weight: 800; letter-spacing: -0.05em; line-height: 1; white-space: nowrap; }
  .word.buy { color: var(--gain); } .word.sell { color: var(--loss); } .word.hold { color: var(--accent); }
  .v-mid { width: 180px; display: flex; flex-direction: column; gap: 8px; padding-bottom: 8px; }
  .v-right { width: 230px; display: flex; flex-direction: column; gap: 8px; padding-bottom: 8px; }
  .kv { display: flex; justify-content: space-between; align-items: center; gap: 10px; font-size: 13px; color: var(--muted); }
  .kv b { color: var(--text); font-weight: 500; }
  .bar { height: 4px; border-radius: 999px; background: var(--raised); }
  .bar div { height: 4px; border-radius: 999px; background: var(--gain); }
  .split { display: flex; gap: 3px; height: 8px; }
  .split .tech { flex: 6; border-radius: 3px; background: var(--info); }
  .split .news { flex: 4; border-radius: 3px; background: var(--accent); }
  .tiny { font-size: 12px; }
  :global(.info-c) { color: var(--info); }
  :global(.acc-c) { color: var(--accent); }
  .warnbox { display: flex; flex-direction: column; gap: 4px; padding: 14px 16px; border-radius: 12px; background: var(--accent-soft); color: var(--accent); font-size: 14px; }
  .warnbox span { color: var(--muted); }
  .plan { display: flex; flex-direction: column; gap: 14px; padding: 18px 20px; }
  .rr { font-size: 12px; color: var(--text); }
  .ptrack { display: flex; height: 8px; border-radius: 999px; overflow: hidden; }
  .risk { background: rgba(255, 107, 94, 0.4); }
  .reward { background: rgba(91, 214, 138, 0.4); }
  .prices { display: flex; justify-content: space-between; gap: 8px; }
  .prices > div { display: flex; flex-direction: column; gap: 2px; }
  .prices .c { align-items: center; } .prices .r { align-items: flex-end; }
  .pv { font-size: 20px; }
  .reads { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 32px; }
  .reads > div { display: flex; flex-direction: column; gap: 10px; }
  .reads p { font-size: 14px; line-height: 1.6; }
  .why { padding-top: 16px; border-top: 1px solid var(--line); }
  .why h3 { font-size: 13px; font-weight: 600; }
  .gate { display: flex; flex-direction: column; gap: 4px; padding: 12px 14px; border-radius: 12px; background: var(--surface); border: 1px solid var(--line); font-size: 13px; color: var(--muted); }
  .gate.warn { background: var(--accent-soft); border-color: rgba(255, 181, 71, 0.3); }
  .trade {
    position: sticky; bottom: 0; margin-top: auto; display: flex; align-items: center; gap: 12px; flex-wrap: wrap;
    padding: 12px 12px 12px 18px; border-radius: 14px; background: var(--raised); border: 1px solid var(--line);
  }
  .nowrap { white-space: nowrap; font-size: 14px; }
  .qty { display: flex; align-items: center; height: 40px; border-radius: 10px; border: 1px solid var(--line); }
  .qty button { width: 34px; height: 100%; border: 0; background: none; color: var(--muted); font-size: 16px; cursor: pointer; }
  .qty input { width: 48px; border: 0; background: none; text-align: center; font-family: var(--mono); font-size: 14px; outline: none; -moz-appearance: textfield; appearance: textfield; }
  .qty input::-webkit-inner-spin-button { -webkit-appearance: none; }
  .grow { flex: 1; }
  .news { width: 340px; flex-shrink: 0; display: flex; flex-direction: column; gap: 14px; padding: 20px; overflow-y: auto; }
  .sent { display: flex; gap: 3px; height: 6px; }
  .sent div { border-radius: 3px; }
  .pos { background: var(--gain); } .neu { background: var(--faint); } .neg { background: var(--loss); }
  .nlist { display: flex; flex-direction: column; }
  .n { display: flex; flex-direction: column; gap: 6px; padding: 14px 0; border-bottom: 1px solid var(--line); text-decoration: none; }
  .n:last-child { border-bottom: 0; }
  .nt { font-size: 14px; font-weight: 500; line-height: 1.45; }
  .n:hover .nt { color: var(--info); }
  .nm { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; font-size: 12px; }
  .nm .badge { height: 19px; font-size: 10px; }
  .why-t { font-size: 12px; line-height: 1.5; }
  .rerun { align-self: flex-start; }
  @media (max-width: 1180px) {
    .decision { flex-direction: column; overflow-y: auto; }
    .main-col { overflow: visible; }
    .news { width: 100%; overflow: visible; }
  }
  @media (max-width: 760px) {
    .reads { grid-template-columns: 1fr; gap: 18px; }
    .v-mid, .v-right { width: 100%; }
    .note { display: none; }
    .trade { padding: 10px; }
    .trade .btn { flex: 1; }
  }
</style>
