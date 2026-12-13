<script lang="ts">
  import { createChart, type IChartApi, type UTCTimestamp } from 'lightweight-charts';
  import Icon from '../../components/Icon.svelte';
  import { inr, fx, pct } from '../../lib/format';
  import { toast } from '../../lib/toast.svelte';
  import {
    F, MODEL_COLORS, MODEL_ABOUT, runForecast, openForecast, deleteForecast, workingModels,
    istTime, istDay, istHour, type ForecastDoc,
  } from './forecast.svelte';

  let { symbol }: { symbol: string } = $props();

  const doc = $derived(F.doc && F.doc.forecast.symbol === symbol ? F.doc : null);
  const r = $derived(doc?.forecast.result);
  const models = $derived(r ? workingModels(r) : []);
  const failed = $derived(r ? r.models.filter((m) => m.error) : []);
  const list = $derived(F.list[symbol] ?? []);
  const running = $derived(F.running === symbol);
  const best = $derived(models.find((m) => m.id === doc?.forecast.best_model));
  const ens = $derived(models.find((m) => m.id === 'ensemble') ?? best);
  const actualAt = $derived(new Map((doc?.actuals ?? []).map((a) => [new Date(a.time).getTime(), a.close])));

  let shown = $state<Record<string, boolean>>({});
  const isOn = (id: string) => shown[id] ?? true;
  let exporting = $state(false);

  // Plain-language headline.
  const story = $derived.by(() => {
    if (!r || !ens?.predictions?.length) return null;
    const last = ens.predictions[ens.predictions.length - 1];
    const move = (last.value / r.last_close - 1) * 100;
    const dir = Math.abs(move) < 0.3 ? 'roughly flat' : move > 0 ? 'up' : 'down';
    return { last, move, dir };
  });

  // Rows grouped by trading day for the table.
  const days = $derived.by(() => {
    if (!models.length) return [];
    const out: { day: string; rows: { time: string; i: number }[] }[] = [];
    models[0].predictions!.forEach((p, i) => {
      const d = istDay(p.time);
      if (!out.length || out[out.length - 1].day !== d) out.push({ day: d, rows: [] });
      out[out.length - 1].rows.push({ time: p.time, i });
    });
    return out;
  });

  async function doExport() {
    if (!doc) return;
    exporting = true;
    try {
      await exportXlsx(doc);
    } catch (e) {
      toast('Export failed: ' + (e as Error).message, 'err');
    } finally {
      exporting = false;
    }
  }
  const exportXlsx = async (d: ForecastDoc) => (await import('./forecastExport')).exportForecastXlsx(d);

  // ── chart ──
  let el: HTMLDivElement | undefined = $state();
  let chart: IChartApi | null = null;
  const IST = 19800; // lightweight-charts shows UTC; shift so the axis reads IST
  const ts = (iso: string) => (Math.floor(new Date(iso).getTime() / 1000) + IST) as UTCTimestamp;

  $effect(() => {
    const d = doc, on = { ...shown };
    if (!el || !d || !models.length) return;
    chart?.remove();
    const c = createChart(el, {
      autoSize: true,
      layout: { background: { color: 'transparent' }, textColor: '#A09D95', fontFamily: getComputedStyle(document.body).fontFamily, fontSize: 11, attributionLogo: false },
      grid: { vertLines: { color: 'rgba(255,255,255,.04)' }, horzLines: { color: 'rgba(255,255,255,.04)' } },
      rightPriceScale: { borderColor: '#2A2A2E', minimumWidth: 64 },
      timeScale: { borderColor: '#2A2A2E', timeVisible: true, secondsVisible: false, rightOffset: 2 },
      crosshair: { mode: 0 },
    });
    chart = c;
    const opts = { lastValueVisible: false, priceLineVisible: false };
    c.addLineSeries({ color: '#F2F0EB', lineWidth: 2, ...opts, title: '' }).setData(d.context.map((k) => ({ time: ts(k.time), value: k.close })));
    if (d.actuals.length) {
      const join = d.context.length ? [{ time: ts(d.context[d.context.length - 1].time), value: d.context[d.context.length - 1].close }] : [];
      c.addLineSeries({ color: '#F2F0EB', lineWidth: 2, lineStyle: 0, ...opts }).setData([...join, ...d.actuals.map((k) => ({ time: ts(k.time), value: k.close }))]);
    }
    const anchor = d.context.length ? { time: ts(d.context[d.context.length - 1].time), value: d.context[d.context.length - 1].close } : null;
    for (const m of models) {
      if (on[m.id] === false) continue;
      const color = MODEL_COLORS[m.id];
      const pts = m.predictions!.map((p) => ({ time: ts(p.time), value: p.value }));
      c.addLineSeries({ color, lineWidth: m.id === 'ensemble' ? 3 : 2, lineStyle: m.id === 'ensemble' ? 0 : 2, ...opts }).setData(anchor ? [anchor, ...pts] : pts);
      if (m.id === (ens?.id ?? '')) {
        const band = { color: color + '66', lineWidth: 1 as const, lineStyle: 1, ...opts, crosshairMarkerVisible: false };
        c.addLineSeries(band).setData(m.predictions!.map((p) => ({ time: ts(p.time), value: p.upper })));
        c.addLineSeries(band).setData(m.predictions!.map((p) => ({ time: ts(p.time), value: p.lower })));
      }
    }
    c.timeScale().fitContent();
  });
  $effect(() => () => { chart?.remove(); chart = null; });
</script>

<div class="fc">
  {#if F.available === false}
    <div class="panel empty-box">
      <Icon name="flask" size={22} />
      <b>The forecaster isn't installed yet</b>
      <p>It needs Python with statsmodels and PyTorch. From the repo root run <span class="code">make forecaster</span>, then restart Friday.</p>
    </div>
  {:else if running && !doc}
    <div class="panel empty-box">
      <span class="spinner"></span>
      <b>Training four models on a year of hourly {symbol} prices…</b>
      <p>ARIMAX, SARIMAX, exponential smoothing and an LSTM are each tested on the last 5 sessions, then retrained to predict the next 5. This takes about 1–3 minutes — you can switch tabs, it keeps running and is saved.</p>
    </div>
  {:else if !doc}
    <div class="panel empty-box">
      <Icon name="spark" size={22} />
      <b>Forecast {symbol} hour by hour for the next {F.days} trading days</b>
      <p>Friday trains ARIMAX, SARIMAX, exponential smoothing and an LSTM on a year of hourly prices, checks how each would have done last week, and blends them. Every forecast is saved so you can compare it with what actually happened.</p>
      {#if F.error[symbol]}<p class="down">{F.error[symbol]}</p>{/if}
      <button class="btn primary lg" onclick={() => runForecast(symbol)} disabled={!!F.running}><Icon name="spark" size={16} />Run forecast</button>
      {#if F.running && !running}<span class="faint small">Another forecast ({F.running}) is running…</span>{/if}
    </div>
  {:else if r}
    <div class="bar">
      <div class="meta">
        <span class="t">Hourly forecast · next {new Set(models[0]?.predictions?.map((p) => istDay(p.time))).size} trading days</span>
        <span class="faint small">Trained on {r.bars.toLocaleString('en-IN')} hourly bars up to {istTime(r.trained_to)} · run {istTime(doc.forecast.created_at)}</span>
      </div>
      <div class="acts">
        {#if list.length > 1}
          <select class="input sel" value={doc.forecast.id} onchange={(e) => openForecast((e.target as HTMLSelectElement).value)} aria-label="Saved forecasts">
            {#each list as f (f.id)}<option value={f.id}>Saved {istTime(f.created_at)}</option>{/each}
          </select>
        {/if}
        <button class="btn ghost" onclick={doExport} disabled={exporting}>{#if exporting}<span class="spinner sm"></span>{:else}<Icon name="download" size={15} />{/if}Export .xlsx</button>
        <button class="btn" onclick={() => runForecast(symbol)} disabled={!!F.running}>
          {#if running}<span class="spinner sm"></span>Training…{:else}<Icon name="refresh" size={15} />Re-run{/if}
        </button>
      </div>
    </div>
    {#if F.error[symbol]}<div class="err">{F.error[symbol]}</div>{/if}

    {#if story && ens}
      <div class="story panel">
        <p>
          The <b style="color:{MODEL_COLORS[ens.id]}">{ens.name.toLowerCase()}</b> expects {symbol} to be
          <b class:up={story.move > 0.3} class:down={story.move < -0.3}>{story.dir}</b> by {istTime(story.last.time)}:
          <b class="mono">{inr(story.last.value)}</b> <span class="mono" class:up={story.move > 0} class:down={story.move < 0}>({pct(story.move)})</span>
          from {inr(r.last_close)}, with an {r.interval} range of <span class="mono">{inr(story.last.lower)} – {inr(story.last.upper)}</span>.
        </p>
        <p class="muted small">
          Tested on the last {r.holdout} hours it hadn't seen,
          {#if best}<b>{best.name}</b> was the most accurate — off by {fx(best.backtest?.mape)}% on average,{/if}
          vs {fx(r.backtest.naive_mape)}% for simply assuming "no change".
          {#if best && best.backtest && best.backtest.mape >= r.backtest.naive_mape}None of the models beat "no change" this time, so treat the direction with caution.{/if}
          Markets are shut on weekends, so Sat/Sun have no bars; exchange holidays aren't skipped.
        </p>
      </div>
    {/if}

    <div class="chips">
      {#each models as m (m.id)}
        <button class="mchip" class:off={!isOn(m.id)} onclick={() => (shown = { ...shown, [m.id]: !isOn(m.id) })} title={m.spec}>
          <i style="background:{MODEL_COLORS[m.id]}"></i>{m.name}
          {#if m.backtest}<span class="mono faint">{fx(m.backtest.mape)}%</span>{/if}
          {#if m.id === doc.forecast.best_model}<span class="best">best</span>{/if}
        </button>
      {/each}
      <span class="legend faint small"><i class="actual"></i>Actual price</span>
    </div>

    <div class="panel chart-box" bind:this={el}></div>

    <div class="cards">
      {#each models as m (m.id)}
        {@const lastP = m.predictions![m.predictions!.length - 1]}
        <div class="panel mcard" style="--c:{MODEL_COLORS[m.id]}">
          <div class="mh"><i></i><b>{m.name}</b>{#if m.id === doc.forecast.best_model}<span class="best">best</span>{/if}</div>
          <div class="mv mono">{inr(lastP.value)} <span class:up={lastP.value > r.last_close} class:down={lastP.value < r.last_close}>{pct((lastP.value / r.last_close - 1) * 100)}</span></div>
          <div class="ms faint">at {istTime(lastP.time)}</div>
          {#if m.backtest}
            <div class="kv"><span>Avg miss (MAPE)</span><b class="mono">{fx(m.backtest.mape)}%</b></div>
            <div class="kv"><span>Avg miss (₹)</span><b class="mono">{fx(m.backtest.mae)}</b></div>
            <div class="kv"><span>Direction right</span><b class="mono">{fx(m.backtest.direction, 0)}%</b></div>
          {/if}
          <p class="about">{MODEL_ABOUT[m.id]}</p>
          {#if m.spec}<p class="spec mono">{m.spec}</p>{/if}
        </div>
      {/each}
      {#each failed as m (m.id)}
        <div class="panel mcard failed"><div class="mh"><b>{m.name}</b></div><p class="about down">Didn't run: {m.error}</p></div>
      {/each}
    </div>

    <div class="panel tbl-card">
      <div class="th">
        <b>Predicted price, every hour</b>
        <span class="faint small">{r.interval} range shown on hover · ₹</span>
      </div>
      <div class="tbl-wrap">
        <table class="tbl">
          <thead>
            <tr>
              <th>Time (IST)</th>
              {#each models as m (m.id)}<th class="n"><i class="dot-c" style="background:{MODEL_COLORS[m.id]}"></i>{m.name}</th>{/each}
              {#if doc.actuals.length}<th class="n">Actual</th>{/if}
            </tr>
          </thead>
          <tbody>
            {#each days as d (d.day)}
              <tr class="day"><td colspan={models.length + 2}>{d.day}</td></tr>
              {#each d.rows as row (row.time)}
                {@const a = actualAt.get(new Date(row.time).getTime())}
                <tr>
                  <td class="mono">{istHour(row.time)}</td>
                  {#each models as m (m.id)}
                    {@const p = m.predictions![row.i]}
                    <td class="n mono" class:ensc={m.id === 'ensemble'} title="{r.interval} range {fx(p.lower)} – {fx(p.upper)}">{fx(p.value)}</td>
                  {/each}
                  {#if doc.actuals.length}<td class="n mono">{a != null ? fx(a) : '—'}</td>{/if}
                </tr>
              {/each}
            {/each}
          </tbody>
        </table>
      </div>
    </div>

    {#if list.length}
      <details class="saved">
        <summary>Saved forecasts for {symbol} ({list.length}) — stored in the database</summary>
        <div class="slist">
          {#each list as f (f.id)}
            <div class="srow" class:on={f.id === doc.forecast.id}>
              <button class="link" onclick={() => openForecast(f.id)}>{istTime(f.created_at)}</button>
              <span class="faint small">for {istDay(f.horizon_from)} → {istDay(f.horizon_to)} · best {f.best_model.toUpperCase()}</span>
              <button class="icon-btn sm" onclick={() => deleteForecast(f.id)} aria-label="Delete forecast"><Icon name="trash" size={14} /></button>
            </div>
          {/each}
        </div>
      </details>
    {/if}
  {/if}
</div>

<style>
  .fc { flex: 1; min-height: 0; overflow-y: auto; display: flex; flex-direction: column; gap: 16px; padding-bottom: 24px; }
  .empty-box { flex: 1; min-height: 320px; display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 12px; padding: 32px; text-align: center; color: var(--muted); }
  .empty-box b { color: var(--text); font-size: 17px; font-weight: 600; max-width: 520px; }
  .empty-box p { margin: 0; max-width: 560px; font-size: 14px; line-height: 1.55; }
  .small { font-size: 12px; }
  .bar { display: flex; align-items: center; justify-content: space-between; gap: 12px; flex-wrap: wrap; }
  .meta { display: flex; flex-direction: column; gap: 2px; }
  .meta .t { font-weight: 600; font-size: 15px; }
  .acts { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; }
  .sel { height: 36px; width: auto; padding: 0 10px; font-size: 13px; }
  .spinner.sm { width: 14px; height: 14px; }
  .err { padding: 10px 14px; border-radius: 10px; background: var(--loss-soft); color: var(--loss); font-size: 13px; }
  .story { padding: 16px 18px; display: flex; flex-direction: column; gap: 8px; }
  .story p { margin: 0; line-height: 1.6; font-size: 15px; }
  .story p.small { font-size: 13px; }
  .chips { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; }
  .mchip { display: inline-flex; align-items: center; gap: 7px; height: 32px; padding: 0 12px; border-radius: 999px; border: 1px solid var(--line); background: var(--surface); color: var(--text); font-size: 13px; cursor: pointer; }
  .mchip.off { opacity: 0.4; }
  .mchip i, .mh i { width: 10px; height: 10px; border-radius: 3px; display: inline-block; }
  .mchip .mono { font-size: 11px; }
  .best { font-size: 10px; text-transform: uppercase; letter-spacing: 0.06em; padding: 2px 6px; border-radius: 6px; background: var(--accent); color: var(--on-accent); font-weight: 600; }
  .legend { display: inline-flex; align-items: center; gap: 6px; margin-left: 4px; }
  .legend i.actual { width: 14px; height: 2px; background: var(--text); display: inline-block; }
  .chart-box { height: 380px; padding: 8px 4px 4px; flex-shrink: 0; }
  .cards { display: grid; grid-template-columns: repeat(auto-fill, minmax(220px, 1fr)); gap: 12px; }
  .mcard { padding: 14px; display: flex; flex-direction: column; gap: 6px; border-top: 3px solid var(--c, var(--line)); }
  .mcard.failed { border-top-color: var(--loss); }
  .mh { display: flex; align-items: center; gap: 8px; font-size: 14px; }
  .mh i { background: var(--c); }
  .mv { font-size: 20px; font-weight: 500; }
  .mv span { font-size: 12px; margin-left: 4px; }
  .ms { font-size: 12px; margin-bottom: 4px; }
  .kv { display: flex; justify-content: space-between; font-size: 12.5px; color: var(--muted); }
  .kv b { color: var(--text); font-weight: 500; }
  .about { margin: 6px 0 0; font-size: 12.5px; line-height: 1.5; color: var(--muted); }
  .spec { margin: 0; font-size: 10.5px; color: var(--faint); line-height: 1.4; }
  .tbl-card { padding: 0; overflow: hidden; flex-shrink: 0; }
  .th { display: flex; justify-content: space-between; align-items: center; padding: 14px 16px; border-bottom: 1px solid var(--line); gap: 10px; flex-wrap: wrap; }
  .tbl-card .tbl-wrap { border: 0; border-radius: 0; max-height: 520px; overflow: auto; }
  .tbl th { position: sticky; top: 0; background: var(--surface); z-index: 1; white-space: nowrap; }
  .n { text-align: right; }
  .tbl-card .tbl :global(td), .tbl-card .tbl :global(th) { padding: 8px 12px; }
  .tbl-card .tbl :global(td:first-child), .tbl-card .tbl :global(th:first-child) { padding-left: 16px; }
  .tbl-card .tbl :global(td:last-child), .tbl-card .tbl :global(th:last-child) { padding-right: 16px; }
  .dot-c { width: 8px; height: 8px; border-radius: 2px; display: inline-block; margin-right: 6px; }
  tr.day td { background: var(--raised); color: var(--muted); font-size: 12px; font-weight: 500; padding-top: 8px; padding-bottom: 8px; }
  td.ensc { color: var(--accent); }
  .saved { border: 1px solid var(--line); border-radius: 12px; padding: 0 14px; }
  .saved summary { cursor: pointer; padding: 12px 0; font-size: 13px; color: var(--muted); }
  .slist { display: flex; flex-direction: column; padding-bottom: 8px; }
  .srow { display: flex; align-items: center; gap: 12px; padding: 6px 8px; border-radius: 8px; }
  .srow.on { background: var(--raised); }
  .srow .faint { flex: 1; }
  .link { border: 0; background: none; color: var(--text); cursor: pointer; padding: 0; font-size: 13px; text-decoration: underline; text-underline-offset: 3px; text-decoration-color: var(--line); }
  @media (max-width: 760px) {
    .chart-box { height: 280px; }
    .acts { width: 100%; }
    .acts .btn { flex: 1; justify-content: center; }
    .sel { width: 100%; }
    .story p { font-size: 14px; }
  }
</style>
