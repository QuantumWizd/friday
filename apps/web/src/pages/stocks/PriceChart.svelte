<script lang="ts">
  import { createChart, type IChartApi, type ISeriesApi, type Time } from 'lightweight-charts';
  import { api, S } from './stocks.svelte';
  import { store } from '../../lib/api';
  import Icon from '../../components/Icon.svelte';

  let { symbol }: { symbol: string } = $props();

  const C = { up: '#5BD68A', down: '#FF6B5E', ema20: '#7AB8FF', ema50: '#FFB547', bb: 'rgba(160,157,149,.6)', rsi: '#C9A7FF', grid: 'rgba(255,255,255,.04)', text: '#A09D95', line: '#2A2A2E' };

  type Interval = '1d' | '1h';
  let interval = $state<Interval>(store<Interval>('friday.stocks.interval') === '1h' ? '1h' : '1d');
  let days = $state(store<number>('friday.stocks.days') ?? 132);
  let hbars = $state(store<number>('friday.stocks.hbars') ?? 154);
  const span = $derived(interval === '1h' ? hbars : days);
  let ema20 = $state(true), ema50 = $state(true), bb = $state(false);
  let osc = $state(false);
  let msg = $state('Loading chart…');
  let last = $state<{ rsi?: number; macdAbove?: boolean } | null>(null);

  let mainEl: HTMLDivElement, rsiEl: HTMLDivElement | undefined = $state(), macdEl: HTMLDivElement | undefined = $state();
  let main: IChartApi | null = null, rsi: IChartApi | null = null, macd: IChartApi | null = null;
  let s: Record<string, ISeriesApi<any>> = {};
  let data: any = null;

  // Daily bars use the calendar date; hourly bars use a timestamp shifted to
  // IST, because lightweight-charts labels the axis in UTC.
  let hourly = false;
  const day = (t: string) =>
    (hourly ? Math.floor(new Date(t).getTime() / 1000) + 19800 : String(t).slice(0, 10)) as Time;
  const line = (cs: any[], arr: (number | null)[] | undefined) =>
    cs.map((k, i) => (arr && arr[i] != null ? { time: day(k.time), value: arr[i]! } : { time: day(k.time) }));

  const base = (el: HTMLElement, extra: object = {}) =>
    createChart(el, {
      autoSize: true,
      layout: { background: { color: 'transparent' }, textColor: C.text, fontFamily: getComputedStyle(document.body).fontFamily, fontSize: 11, attributionLogo: false },
      grid: { vertLines: { color: C.grid }, horzLines: { color: C.grid } },
      rightPriceScale: { borderColor: C.line, minimumWidth: 64 },
      timeScale: { borderColor: C.line, rightOffset: 4 },
      crosshair: { mode: 0 },
      handleScale: { axisPressedMouseMove: false },
      ...extra,
    });

  function initMain() {
    if (main) return;
    main = base(mainEl);
    s.candles = main.addCandlestickSeries({ upColor: C.up, downColor: C.down, borderVisible: false, wickUpColor: C.up, wickDownColor: C.down });
    s.vol = main.addHistogramSeries({ priceScaleId: 'vol', priceFormat: { type: 'volume' }, lastValueVisible: false, priceLineVisible: false });
    const opts = { lastValueVisible: false, priceLineVisible: false, crosshairMarkerVisible: false };
    s.ema20 = main.addLineSeries({ color: C.ema20, lineWidth: 2, ...opts });
    s.ema50 = main.addLineSeries({ color: C.ema50, lineWidth: 2, ...opts });
    s.bbu = main.addLineSeries({ color: C.bb, lineWidth: 1, lineStyle: 2, ...opts });
    s.bbl = main.addLineSeries({ color: C.bb, lineWidth: 1, lineStyle: 2, ...opts });
    main.priceScale('vol').applyOptions({ scaleMargins: { top: 0.84, bottom: 0 } });
    main.priceScale('right').applyOptions({ scaleMargins: { top: 0.06, bottom: 0.2 } });
  }

  function initOsc() {
    if (rsi || !rsiEl || !macdEl || !main) return;
    const sub = { timeScale: { visible: false } };
    rsi = base(rsiEl, sub);
    macd = base(macdEl, sub);
    s.rsi = rsi.addLineSeries({ color: C.rsi, lineWidth: 2, priceLineVisible: false });
    [70, 30].forEach((p) => s.rsi.createPriceLine({ price: p, color: 'rgba(255,255,255,.18)', lineWidth: 1, lineStyle: 2, axisLabelVisible: false, title: '' }));
    s.hist = macd.addHistogramSeries({ priceLineVisible: false, lastValueVisible: false });
    s.macd = macd.addLineSeries({ color: C.ema20, lineWidth: 1, priceLineVisible: false, lastValueVisible: false });
    s.sig = macd.addLineSeries({ color: C.ema50, lineWidth: 1, priceLineVisible: false, lastValueVisible: false });
    // keep the panes scrolled together
    const all = [main, rsi, macd];
    let syncing = false;
    all.forEach((src) =>
      src.timeScale().subscribeVisibleLogicalRangeChange((r) => {
        if (syncing || !r) return;
        syncing = true;
        all.forEach((dst) => dst !== src && dst.timeScale().setVisibleLogicalRange(r));
        syncing = false;
      }),
    );
    paintOsc();
  }

  function paintOsc() {
    if (!rsi || !data) return;
    const cs = data.candles, d = data.series;
    s.rsi.setData(line(cs, d.rsi));
    s.macd.setData(line(cs, d.macd));
    s.sig.setData(line(cs, d.macd_signal));
    s.hist.setData(cs.map((k: any, i: number) => {
      const v = d.macd_hist[i];
      return v == null ? { time: day(k.time) } : { time: day(k.time), value: v, color: v >= 0 ? 'rgba(91,214,138,.55)' : 'rgba(255,107,94,.55)' };
    }));
    const r = main?.timeScale().getVisibleLogicalRange();
    if (r) { rsi.timeScale().setVisibleLogicalRange(r); macd!.timeScale().setVisibleLogicalRange(r); }
  }

  async function load(sym: string, iv: Interval, n: number, quiet = false) {
    if (!quiet) msg = 'Loading chart…';
    try {
      const q = iv === '1h' ? `interval=1h&bars=${n}` : `days=${n}`;
      const d = await api<any>(`/${encodeURIComponent(sym)}/chart?${q}`);
      if (sym !== symbol || iv !== interval) return;
      data = d;
      hourly = iv === '1h';
      initMain();
      main!.applyOptions({ timeScale: { timeVisible: hourly, secondsVisible: false } });
      const cs = d.candles;
      s.candles.setData(cs.map((k: any) => ({ time: day(k.time), open: k.open, high: k.high, low: k.low, close: k.close })));
      s.vol.setData(cs.map((k: any) => ({ time: day(k.time), value: k.volume, color: k.close >= k.open ? 'rgba(91,214,138,.25)' : 'rgba(255,107,94,.25)' })));
      s.ema20.setData(line(cs, d.series.ema20));
      s.ema50.setData(line(cs, d.series.ema50));
      s.bbu.setData(line(cs, d.series.bb_upper));
      s.bbl.setData(line(cs, d.series.bb_lower));
      if (!quiet) main!.timeScale().fitContent();
      ready = true;
      applyToggles(ema20, ema50, bb);
      const lastOf = (a: (number | null)[]) => [...(a ?? [])].reverse().find((x) => x != null) ?? undefined;
      const m = lastOf(d.series.macd), sg = lastOf(d.series.macd_signal);
      last = { rsi: lastOf(d.series.rsi), macdAbove: m != null && sg != null ? m > sg : undefined };
      paintOsc();
      msg = '';
    } catch (e) {
      if (sym === symbol && !quiet) msg = 'Could not load chart: ' + (e as Error).message;
    }
  }

  $effect(() => { if (symbol) load(symbol, interval, span); });
  // Keep the latest candle live: refresh quietly every minute while visible.
  $effect(() => {
    const sym = symbol, iv = interval, n = span;
    const t = setInterval(() => { if (!document.hidden) load(sym, iv, n, true); }, 60000);
    return () => clearInterval(t);
  });
  let ready = $state(false);
  function applyToggles(e20: boolean, e50: boolean, b: boolean) {
    if (!main) return;
    s.ema20.applyOptions({ visible: e20 });
    s.ema50.applyOptions({ visible: e50 });
    s.bbu.applyOptions({ visible: b });
    s.bbl.applyOptions({ visible: b });
  }
  $effect(() => { const a = ema20, b2 = ema50, c = bb; if (ready) applyToggles(a, b2, c); });
  $effect(() => { if (osc) queueMicrotask(initOsc); });
  $effect(() => () => { main?.remove(); rsi?.remove(); macd?.remove(); });

  function setSpan(n: number) {
    if (interval === '1h') { hbars = n; store('friday.stocks.hbars', n); }
    else { days = n; store('friday.stocks.days', n); }
  }
  function setInterval_(iv: Interval) { interval = iv; store('friday.stocks.interval', iv); }
  // Daily: trading days. Hourly: bars (7 per NSE session).
  const RANGES = { '1d': [[66, '3M'], [132, '6M'], [260, '1Y']], '1h': [[35, '1W'], [154, '1M'], [462, '3M']] } as const;
  const ranges = $derived(RANGES[interval]);
</script>

<div class="chart-card">
  <div class="legend">
    <label><input type="checkbox" bind:checked={ema20} /><i style="background:{C.ema20}"></i>EMA 20</label>
    <label><input type="checkbox" bind:checked={ema50} /><i style="background:{C.ema50}"></i>EMA 50</label>
    <label><input type="checkbox" bind:checked={bb} /><i class="dash"></i>Bollinger</label>
    <span class="grow"></span>
    <div class="range" role="group" aria-label="Candle interval">
      <button class:on={interval === '1d'} onclick={() => setInterval_('1d')} title="One candle per trading day">1D</button>
      <button class:on={interval === '1h'} onclick={() => setInterval_('1h')} title="One candle per hour (7 per session)">1H</button>
    </div>
    <div class="range" role="group" aria-label="Range">
      {#each ranges as [n, l] (l)}
        <button class:on={span === n} onclick={() => setSpan(n)}>{l}</button>
      {/each}
    </div>
  </div>
  <div class="main-chart" bind:this={mainEl}>
    {#if msg}<div class="msg">{msg}</div>{/if}
  </div>
</div>

<div class="osc" class:open={osc}>
  <button class="osc-head" onclick={() => (osc = !osc)} aria-expanded={osc}>
    <span class="t">Oscillators{interval === '1h' ? ' · hourly' : ''}</span>
    {#if last?.rsi != null}<span class="mono v">RSI 14 · {last.rsi.toFixed(1)}</span>{/if}
    {#if last?.macdAbove != null}<span class="mono v" class:up={last.macdAbove} class:down={!last.macdAbove}>MACD {last.macdAbove ? 'above' : 'below'} signal</span>{/if}
    <span class="grow"></span>
    <span class="chev" class:flip={osc}><Icon name="down" size={15} /></span>
  </button>
  {#if osc}
    <div class="label sub">RSI 14</div>
    <div class="sub-chart" bind:this={rsiEl}></div>
    <div class="label sub">MACD 12 · 26 · 9</div>
    <div class="sub-chart" bind:this={macdEl}></div>
  {/if}
</div>

<style>
  .chart-card { flex: 1; min-height: 320px; display: flex; flex-direction: column; gap: 10px; padding: 14px 16px 10px; border-radius: 16px; background: var(--surface); border: 1px solid var(--line); }
  .legend { display: flex; align-items: center; gap: 16px; flex-wrap: wrap; font-size: 12px; color: var(--muted); }
  .legend label { display: flex; align-items: center; gap: 6px; cursor: pointer; user-select: none; }
  .legend input { accent-color: var(--accent); margin: 0; }
  .legend i { width: 14px; height: 2px; display: inline-block; }
  .legend i.dash { border-top: 2px dashed var(--muted); height: 0; }
  .grow { flex: 1; }
  .range { display: flex; padding: 3px; border-radius: 10px; background: var(--bg); border: 1px solid var(--line); }
  .range button { height: 26px; padding: 0 12px; border: 0; border-radius: 7px; background: transparent; font-family: var(--mono); font-size: 12px; color: var(--muted); cursor: pointer; }
  .range button.on { background: var(--raised); color: var(--text); }
  .main-chart { position: relative; flex: 1; min-height: 260px; }
  .msg { position: absolute; inset: 0; display: grid; place-items: center; color: var(--muted); font-size: 14px; z-index: 2; text-align: center; padding: 16px; }
  .osc { border-radius: 12px; border: 1px solid var(--line); }
  .osc.open { padding-bottom: 12px; }
  .osc-head { width: 100%; display: flex; align-items: center; gap: 20px; height: 48px; padding: 0 16px; border: 0; background: none; cursor: pointer; color: inherit; flex-wrap: nowrap; overflow: hidden; }
  .osc-head .t { font-size: 13px; font-weight: 500; }
  .osc-head .v { font-size: 12px; color: var(--muted); white-space: nowrap; }
  .chev { color: var(--muted); display: flex; transition: transform 0.15s; }
  .chev.flip { transform: rotate(180deg); }
  .sub { padding: 6px 16px 2px; font-size: 11px; color: var(--faint); }
  .sub-chart { height: 120px; margin: 0 8px; }
  @media (max-width: 760px) {
    .chart-card { min-height: 280px; padding: 12px 10px 8px; }
    .main-chart { min-height: 220px; }
    .osc-head .v:last-of-type { display: none; }
  }
</style>
