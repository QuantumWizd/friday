<script lang="ts">
  import { onMount } from 'svelte';
  import Icon from '../../components/Icon.svelte';
  import { api } from '../../lib/api';

  interface APOD { date: string; title: string; explanation: string; media_type: string; url: string; hdurl?: string; thumbnail_url?: string; copyright?: string }
  interface Asteroid { id: string; name: string; url: string; hazardous: boolean; diameter_min_m: number; diameter_max_m: number; approach: string; approach_ts: number; miss_km: number; miss_lunar: number; speed_kmh: number }
  interface EarthImg { image: string; caption: string; date: string; url: string; thumb: string; lat: number; lon: number }

  // APOD dates are US Eastern; "today" there may still be yesterday here.
  const etToday = () => new Date(Date.now() - 5 * 3600e3).toISOString().slice(0, 10);
  const shift = (d: string, n: number) => new Date(Date.parse(d + 'T12:00:00Z') + n * 864e5).toISOString().slice(0, 10);
  const nice = (d: string) => new Date(d + 'T12:00:00Z').toLocaleDateString('en-GB', { weekday: 'short', day: 'numeric', month: 'short', year: 'numeric', timeZone: 'UTC' });

  let date = $state(new URLSearchParams(location.search).get('d') || etToday());
  let apod = $state<APOD | null>(null);
  let apodErr = $state('');
  let apodLoading = $state(true);
  let strip = $state<APOD[]>([]);
  let rocks = $state<Asteroid[] | null>(null);
  let rocksErr = $state('');
  let earth = $state<EarthImg[] | null>(null);
  let earthErr = $state('');
  let earthIdx = $state(0);
  let more = $state(false);
  let usingDemo = $state(false);

  async function loadAPOD(d: string) {
    apodLoading = true;
    apodErr = '';
    more = false;
    history.replaceState(null, '', d === etToday() ? '/sky' : '/sky?d=' + d);
    try {
      const a = await api<APOD>('/v1/sky/apod' + (d === etToday() ? '' : '?date=' + d));
      if (d === date) apod = a;
    } catch (e) {
      if (d === date) {
        apodErr = friendly(e);
        apod = null;
      }
    } finally {
      if (d === date) apodLoading = false;
    }
  }
  $effect(() => { loadAPOD(date); });

  function go(n: number) {
    const next = shift(date, n);
    if (next > etToday() || next < '1995-06-16') return;
    date = next;
  }

  // NASA errors in plain words.
  function friendly(e: unknown) {
    const m = (e as Error).message || '';
    if (/HTTP 5\d\d|Internal Service Error|timeout|ECONN|fetch/i.test(m)) return "NASA's service didn't answer properly just now. It's usually back in a moment.";
    if (/HTTP 429|OVER_RATE_LIMIT/i.test(m)) return 'Too many requests to NASA this hour. Add your own NASA_API_KEY or wait a bit.';
    if (/HTTP 403|API_KEY_INVALID/i.test(m)) return 'NASA rejected the API key. Check NASA_API_KEY in apps/server/.env.';
    if (/HTTP 404|No data available/i.test(m)) return 'NASA has no picture for this date (yet).';
    return m;
  }
  function loadRocks() {
    rocksErr = '';
    rocks = null;
    api<{ asteroids: Asteroid[] }>('/v1/sky/asteroids').then((j) => (rocks = j.asteroids)).catch((e) => (rocksErr = friendly(e)));
  }
  function loadEarth() {
    earthErr = '';
    earth = null;
    api<{ images: EarthImg[] }>('/v1/sky/earth').then((j) => { earth = j.images; earthIdx = 0; }).catch((e) => (earthErr = friendly(e)));
  }

  onMount(async () => {
    api<Record<string, boolean>>('/v1/sky/status').then((s) => (usingDemo = !s.nasa)).catch(() => {});
    api<{ items: APOD[] }>('/v1/sky/apods').then((j) => (strip = j.items)).catch(() => {});
    loadRocks();
    loadEarth();
  });

  const hazardous = $derived(rocks?.filter((r) => r.hazardous).length ?? 0);
  const closest = $derived(rocks?.length ? rocks.reduce((a, b) => (b.miss_lunar < a.miss_lunar ? b : a)) : null);
  const biggest = $derived(rocks?.length ? Math.max(...rocks.map((r) => r.diameter_max_m)) : 1);
  const upcoming = $derived(
    rocks ? [...rocks].sort((a, b) => a.miss_lunar - b.miss_lunar).slice(0, 12) : [],
  );
  const img = $derived(earth?.[earthIdx]);
  const fmtSize = (m: number) => (m >= 1000 ? (m / 1000).toFixed(1) + ' km' : Math.round(m) + ' m');
  const approachDay = (a: Asteroid) =>
    new Date(a.approach_ts).toLocaleString('en-IN', { weekday: 'short', day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' });
</script>

<section class="sky">
  <header class="top">
    <div>
      <h1>Sky</h1>
      <p class="muted">NASA's picture of the day, asteroids passing Earth this week, and Earth seen from a million miles away.</p>
    </div>
    <div class="nav">
      <button class="icon-btn" onclick={() => go(-1)} aria-label="Previous day"><Icon name="chevleft" size={18} /></button>
      <input class="input date" type="date" bind:value={date} min="1995-06-16" max={etToday()} aria-label="Picture date" />
      <button class="icon-btn" onclick={() => go(1)} disabled={date >= etToday()} aria-label="Next day"><Icon name="chevright" size={18} /></button>
      {#if date !== etToday()}<button class="btn sm ghost" onclick={() => (date = etToday())}>Today</button>{/if}
    </div>
  </header>

  <article class="apod">
    <div class="media">
      {#if apodLoading && !apod}
        <div class="ph"><span class="spinner"></span></div>
      {:else if apodErr && !apod}
        <div class="ph err col">{apodErr}<button class="btn sm" onclick={() => loadAPOD(date)}>Try again</button></div>
      {:else if apod}
        {#if apod.media_type === 'video'}
          {#if /youtube|vimeo/.test(apod.url)}
            <iframe src={apod.url} title={apod.title} allow="fullscreen; picture-in-picture" allowfullscreen></iframe>
          {:else}
            <a class="vid" href={apod.url} target="_blank" rel="noopener noreferrer">{#if apod.thumbnail_url}<img src={apod.thumbnail_url} alt={apod.title} />{/if}<span class="btn">Watch video <Icon name="external" size={14} /></span></a>
          {/if}
        {:else if apod.media_type === 'image'}
          <a href={apod.hdurl || apod.url} target="_blank" rel="noopener noreferrer" title="Open full resolution"><img src={apod.url} alt={apod.title} class:dim={apodLoading} /></a>
        {:else}
          <a class="ph" href={apod.url} target="_blank" rel="noopener noreferrer">Open today's item <Icon name="external" size={14} /></a>
        {/if}
      {/if}
    </div>
    {#if apod}
      <div class="text">
        <span class="label">Astronomy Picture of the Day · {nice(apod.date)}</span>
        <h2>{apod.title}</h2>
        {#if apod.copyright}<span class="faint small">© {apod.copyright}</span>{/if}
        <p class:clamp={!more}>{apod.explanation}</p>
        <div class="row">
          <button class="btn sm ghost" onclick={() => (more = !more)}>{more ? 'Show less' : 'Read more'}</button>
          {#if apod.hdurl}<a class="btn sm ghost" href={apod.hdurl} target="_blank" rel="noopener noreferrer">HD image <Icon name="external" size={13} /></a>{/if}
        </div>
      </div>
    {/if}
  </article>

  {#if strip.length}
    <div class="strip">
      {#each strip as s (s.date)}
        <button class="thumb" class:on={s.date === date} onclick={() => (date = s.date)} title={s.title} >
          {#if s.media_type === 'image' || s.thumbnail_url}
            <img src={s.thumbnail_url || s.url} alt="" loading="lazy" />
          {:else}
            <span class="vthumb"><Icon name="sky" size={18} /></span>
          {/if}
          <span class="d mono">{s.date.slice(5)}</span>
        </button>
      {/each}
    </div>
  {/if}

  <div class="grid">
    <section class="panel card">
      <div class="ch">
        <h3>Asteroids passing Earth · next 7 days</h3>
        {#if rocks}<span class="faint small">{rocks.length} objects · {hazardous} potentially hazardous</span>{/if}
      </div>
      {#if rocksErr}
        <div class="pad retry"><p class="muted small">{rocksErr}</p><button class="btn sm" onclick={loadRocks}>Try again</button></div>
      {:else if !rocks}
        <div class="pad">{#each Array(5) as _, i (i)}<div class="skel rowskel">loading</div>{/each}</div>
      {:else}
        {#if closest}
          <div class="closest">
            <span class="label">Closest pass</span>
            <b>{closest.name}</b>
            <span class="muted small">{closest.miss_lunar.toFixed(1)}× the Moon's distance ({Math.round(closest.miss_km).toLocaleString('en-IN')} km) · {approachDay(closest)}</span>
          </div>
        {/if}
        <div class="rocks">
          {#each upcoming as r (r.id)}
            <a class="rock" href={r.url} target="_blank" rel="noopener noreferrer">
              <span class="nm">{r.name}{#if r.hazardous}<span class="badge sell mini">hazardous</span>{/if}</span>
              <span class="sz"><i style="width:{Math.max(4, (r.diameter_max_m / biggest) * 60)}%"></i><span class="mono">{fmtSize((r.diameter_min_m + r.diameter_max_m) / 2)}</span></span>
              <span class="mono small">{r.miss_lunar.toFixed(1)} LD</span>
              <span class="mono small faint">{Math.round(r.speed_kmh).toLocaleString('en-IN')} km/h</span>
              <span class="faint small">{approachDay(r)}</span>
            </a>
          {/each}
        </div>
        <p class="faint small pad">LD = lunar distance (384,400 km). Sorted by how close they come. Data: NASA NeoWs.</p>
      {/if}
    </section>

    <section class="panel card">
      <div class="ch">
        <h3>Earth from space</h3>
        {#if img}<span class="faint small">{img.date} UTC</span>{/if}
      </div>
      {#if earthErr}
        <div class="pad retry"><p class="muted small">{earthErr}</p><button class="btn sm" onclick={loadEarth}>Try again</button></div>
      {:else if !earth}
        <div class="earth ph"><span class="spinner"></span></div>
      {:else if !earth.length}
        <p class="muted small pad">No images published yet today.</p>
      {:else if img}
        <a class="earth" href={img.url} target="_blank" rel="noopener noreferrer"><img src={img.thumb} alt={img.caption} /></a>
        <div class="pad">
          <input type="range" min="0" max={earth.length - 1} bind:value={earthIdx} aria-label="Image of the day" />
          <p class="muted small">{img.caption} Centred on {img.lat.toFixed(1)}°, {img.lon.toFixed(1)}°. Taken by NASA's EPIC camera on the DSCOVR satellite, 1.5 million km away.</p>
        </div>
      {/if}
    </section>
  </div>

  {#if usingDemo}
    <p class="faint small foot">Using NASA's shared DEMO_KEY (30 requests/hour). Get a free key at api.nasa.gov and add <span class="code">NASA_API_KEY</span> to <span class="code">apps/server/.env</span>.</p>
  {/if}
</section>

<style>
  .sky { flex: 1; min-width: 0; height: 100%; overflow-y: auto; padding: 28px 32px 40px; display: flex; flex-direction: column; gap: 20px; }
  .sky > * { flex-shrink: 0; }
  .top { display: flex; justify-content: space-between; align-items: flex-end; gap: 16px; flex-wrap: wrap; }
  h1 { margin: 0; font-size: 28px; font-weight: 600; letter-spacing: -0.03em; }
  .top p { margin: 6px 0 0; font-size: 14px; }
  .nav { display: flex; align-items: center; gap: 8px; }
  .date { height: 38px; width: 160px; color-scheme: dark; }
  .small { font-size: 12px; }

  .apod { display: grid; grid-template-columns: minmax(0, 1.5fr) minmax(300px, 1fr); gap: 24px; align-items: start; }
  .media { border-radius: 18px; overflow: hidden; background: #050507; border: 1px solid var(--line); aspect-ratio: 4 / 3; display: flex; align-items: center; justify-content: center; }
  .media a { display: contents; }
  .media img { width: 100%; height: 100%; object-fit: contain; transition: opacity 0.2s; }
  .media img.dim { opacity: 0.4; }
  .media iframe { width: 100%; height: 100%; border: 0; }
  .ph { width: 100%; height: 100%; display: flex; align-items: center; justify-content: center; gap: 8px; color: var(--muted); font-size: 14px; text-decoration: none; padding: 20px; text-align: center; }
  .ph.err { color: var(--muted); }
  .ph.col { flex-direction: column; gap: 12px; }
  .retry { display: flex; align-items: center; justify-content: space-between; gap: 12px; }
  .retry p { margin: 0; }
  .vid { position: relative; display: flex !important; width: 100%; height: 100%; align-items: center; justify-content: center; }
  .vid img { position: absolute; inset: 0; opacity: 0.6; object-fit: cover; }
  .vid .btn { position: relative; }
  .text { display: flex; flex-direction: column; gap: 8px; }
  h2 { margin: 0; font-size: 24px; font-weight: 600; letter-spacing: -0.02em; line-height: 1.2; }
  .text p { margin: 4px 0 0; font-size: 14.5px; line-height: 1.65; color: var(--muted); }
  .text p.clamp { display: -webkit-box; -webkit-line-clamp: 9; line-clamp: 9; -webkit-box-orient: vertical; overflow: hidden; }
  .row { display: flex; gap: 8px; flex-wrap: wrap; }

  .strip { display: flex; gap: 10px; overflow-x: auto; padding-bottom: 6px; }
  .thumb { flex: 0 0 auto; width: 104px; display: flex; flex-direction: column; gap: 5px; padding: 0; border: 0; background: none; cursor: pointer; color: var(--muted); }
  .thumb img, .vthumb { width: 104px; height: 72px; object-fit: cover; border-radius: 10px; border: 2px solid transparent; display: flex; align-items: center; justify-content: center; background: var(--surface); }
  .thumb.on img, .thumb.on .vthumb { border-color: var(--accent); }
  .thumb .d { font-size: 11px; }

  .grid { display: grid; grid-template-columns: minmax(0, 1.2fr) minmax(0, 1fr); gap: 16px; align-items: start; }
  .card { padding: 0; overflow: hidden; }
  .ch { display: flex; align-items: baseline; justify-content: space-between; gap: 10px; padding: 14px 16px; border-bottom: 1px solid var(--line); flex-wrap: wrap; }
  h3 { margin: 0; font-size: 15px; font-weight: 600; }
  .pad { padding: 12px 16px; margin: 0; }
  .rowskel { height: 22px; margin: 8px 0; }
  .closest { display: flex; flex-direction: column; gap: 3px; padding: 14px 16px; border-bottom: 1px solid var(--line); background: linear-gradient(90deg, rgba(255, 181, 71, 0.08), transparent); }
  .closest b { font-size: 17px; }
  .rocks { display: flex; flex-direction: column; padding: 6px; }
  .rock { display: grid; grid-template-columns: minmax(0, 1.4fr) minmax(90px, 1fr) 64px 100px 130px; align-items: center; gap: 10px; padding: 8px 10px; border-radius: 8px; color: var(--text); text-decoration: none; font-size: 13px; }
  .rock:hover { background: var(--raised); }
  .nm { display: flex; align-items: center; gap: 6px; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
  .badge.mini { height: 18px; font-size: 10px; padding: 0 5px; }
  .sz { display: flex; align-items: center; gap: 8px; min-width: 0; }
  .sz i { flex: none; height: 6px; max-width: 60%; border-radius: 3px; background: var(--info); opacity: 0.6; }
  .sz .mono { font-size: 12px; white-space: nowrap; }
  .earth { display: block; aspect-ratio: 1; background: #000; }
  .earth img { width: 100%; height: 100%; object-fit: cover; display: block; }
  .earth.ph { display: flex; }
  input[type='range'] { width: 100%; accent-color: var(--accent); }
  .foot { margin: 0; }

  @media (max-width: 1100px) {
    .apod, .grid { grid-template-columns: 1fr; }
    .rock { grid-template-columns: minmax(0, 1.4fr) 90px 60px 110px; }
    .rock > span:nth-child(4) { display: none; }
  }
  @media (max-width: 760px) {
    .sky { padding: 16px 16px 28px; gap: 16px; }
    h1 { font-size: 24px; }
    .nav { width: 100%; }
    .date { flex: 1; }
    h2 { font-size: 20px; }
    .rock { grid-template-columns: minmax(0, 1fr) 60px 96px; }
    .rock > .sz { display: none; }
  }
</style>
