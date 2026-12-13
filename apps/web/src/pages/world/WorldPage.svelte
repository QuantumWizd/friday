<script lang="ts">
  import { onMount } from 'svelte';
  import Icon from '../../components/Icon.svelte';
  import Globe, { allNames, nameOf, alpha3to2 } from './Globe.svelte';
  import { ago } from '../../lib/format';
  import { W, loadStatus, selectCountry, clearCountry, compact, full, owIcon, placeTime } from './world.svelte';

  const names = allNames();
  let q = $state('');
  let qOpen = $state(false);
  let qIdx = $state(0);
  const matches = $derived.by(() => {
    const t = q.trim().toLowerCase();
    if (!t) return [];
    const score = (n: { code: string; name: string }) => {
      const nm = n.name.toLowerCase();
      if (n.code.toLowerCase() === t || nm === t) return 0;
      if (nm.startsWith(t)) return 1;
      if (nm.split(/[\s,(]+/).some((w) => w.startsWith(t))) return 2;
      return nm.includes(t) ? 3 : 9;
    };
    return names.map((n) => [score(n), n] as const).filter(([sc]) => sc < 9).sort((a, b) => a[0] - b[0]).slice(0, 8).map(([, n]) => n);
  });

  function pick(code: string, name = nameOf(code)) {
    q = '';
    qOpen = false;
    selectCountry(code, name);
  }

  onMount(() => {
    loadStatus();
    const c = new URLSearchParams(location.search).get('c');
    if (c) pick(c);
  });

  const c = $derived(W.country);
  const wx = $derived(W.weather);
  const density = $derived(c?.population && c?.area_km2 ? c.population / c.area_km2 : 0);
  const capital = $derived(
    c && (c.capital_lat || c.capital_lng) ? { lat: c.capital_lat!, lng: c.capital_lng!, name: c.capital ?? '' } : null,
  );
  const missing = $derived(
    W.status ? (['restcountries', 'openweather', 'newsapi', 'nasa'] as const).filter((k) => !W.status![k]) : [],
  );
  const KEY_ENV: Record<string, string> = { restcountries: 'RESTCOUNTRIES_API_KEY', openweather: 'OPENWEATHER_API_KEY', newsapi: 'NEWSAPI_KEY', nasa: 'NASA_API_KEY' };

  function windDir(deg: number) {
    return ['N', 'NE', 'E', 'SE', 'S', 'SW', 'W', 'NW'][Math.round(deg / 45) % 8];
  }
  const now = () => Math.floor(Date.now() / 1000);
</script>

<section class="world" class:has={!!W.code}>
  <div class="stage">
    <Globe selected={W.code} {capital} onselect={(code, name) => selectCountry(code, name)} />

    <div class="search">
      <Icon name="search" size={16} />
      <input
        class="sinput"
        placeholder="Find a country…"
        bind:value={q}
        onfocus={() => (qOpen = true)}
        onblur={() => setTimeout(() => (qOpen = false), 150)}
        oninput={() => { qOpen = true; qIdx = 0; }}
        onkeydown={(e) => {
          if (e.key === 'ArrowDown') { qIdx = Math.min(qIdx + 1, matches.length - 1); e.preventDefault(); }
          else if (e.key === 'ArrowUp') { qIdx = Math.max(qIdx - 1, 0); e.preventDefault(); }
          else if (e.key === 'Enter' && matches[qIdx]) pick(matches[qIdx].code, matches[qIdx].name);
          else if (e.key === 'Escape') { q = ''; (e.target as HTMLInputElement).blur(); }
        }}
        aria-label="Find a country"
      />
      {#if qOpen && matches.length}
        <div class="sresults">
          {#each matches as m, i (m.code)}
            <button class:on={i === qIdx} onmousedown={() => pick(m.code, m.name)}><span class="mono faint">{m.code}</span>{m.name}</button>
          {/each}
        </div>
      {/if}
    </div>

    {#if !W.code}
      <div class="hintbox">
        <b>Spin the Earth and click any country</b>
        <span>See its population, the weather in its capital right now, and today's news.</span>
      </div>
    {/if}
  </div>

  {#if W.code}
    <aside class="panel-side">
      <header class="head">
        {#if c?.flag_svg || c?.flag_png}
          <img class="flag" src={c.flag_svg || c.flag_png} alt="" />
        {:else}
          <img class="flag" src="https://flagcdn.com/{W.code.toLowerCase()}.svg" alt="" onerror={(e) => ((e.target as HTMLImageElement).style.visibility = 'hidden')} />
        {/if}
        <div class="ttl">
          <h1>{c?.name || W.hint || nameOf(W.code)}</h1>
          <span class="muted small">{c?.official && c.official !== c.name ? c.official : [c?.subregion, c?.region].filter(Boolean).join(' · ')}</span>
        </div>
        <button class="icon-btn" onclick={clearCountry} aria-label="Close"><Icon name="x" size={18} /></button>
      </header>

      <div class="scroll">
        {#if W.loading.country}
          <div class="stats">{#each Array(4) as _, i (i)}<div class="stat"><span class="skel">Population</span><b class="skel">000 M</b></div>{/each}</div>
        {:else if W.countryErr}
          <div class="err">Couldn't load country facts: {W.countryErr}</div>
        {:else if c}
          <div class="stats">
            <div class="stat big">
              <span class="label"><Icon name="users" size={13} />Population</span>
              <b class="mono">{compact(c.population)}</b>
              <span class="faint small">{full(c.population)}{c.population_year ? ` · ${c.population_year}` : ''}{c.population_source ? ` · ${c.population_source}` : ''}</span>
            </div>
            <div class="stat"><span class="label">Capital</span><b>{c.capital || '—'}</b>{#if wx}<span class="faint small">{placeTime(now(), wx.tz_offset, true)} local time</span>{/if}</div>
            <div class="stat"><span class="label">Area</span><b class="mono">{c.area_km2 ? full(c.area_km2) + ' km²' : '—'}</b>{#if density}<span class="faint small">{Math.round(density).toLocaleString('en-IN')} people / km²</span>{/if}</div>
            <div class="stat"><span class="label">Region</span><b>{c.subregion || c.region || '—'}</b>{#if c.income_level}<span class="faint small">{c.income_level}</span>{/if}</div>
          </div>
          {#if c.languages.length || c.currencies.length || c.timezones.length}
            <dl class="facts">
              {#if c.languages.length}<dt>Languages</dt><dd>{c.languages.map((l) => l.name).join(', ')}</dd>{/if}
              {#if c.currencies.length}<dt>Currency</dt><dd>{c.currencies.map((x) => `${x.name}${x.symbol ? ' (' + x.symbol + ')' : ''}`).join(', ')}</dd>{/if}
              {#if c.timezones.length}<dt>Time zones</dt><dd class="mono small">{c.timezones.slice(0, 4).join(', ')}{c.timezones.length > 4 ? ` +${c.timezones.length - 4}` : ''}</dd>{/if}
            </dl>
          {/if}
          {#if c.borders.length}
            <div class="borders">
              <span class="label">Borders</span>
              <div class="chips">
                {#each c.borders as b (b)}
                  {@const a2 = alpha3to2(b)}
                  <button class="chip" disabled={!a2} onclick={() => a2 && pick(a2)}>{a2 ? nameOf(a2) : b}</button>
                {/each}
              </div>
            </div>
          {/if}
        {/if}

        <section class="card">
          <h2><Icon name="sun" size={15} />Weather {#if c?.capital}in {c.capital}{/if}</h2>
          {#if W.loading.weather}
            <div class="wx"><span class="skel wxt">00°</span></div>
          {:else if W.weatherErr}
            <p class="muted small">{W.weatherErr}</p>
          {:else if wx}
            <div class="wx">
              <img src={owIcon(wx.icon, 4)} alt="" width="84" height="84" />
              <div>
                <div class="wxt mono">{Math.round(wx.temp)}°<span>C</span></div>
                <div class="cap">{wx.description}</div>
                <div class="faint small">Feels {Math.round(wx.feels_like)}° · H {Math.round(wx.max)}° L {Math.round(wx.min)}°</div>
              </div>
            </div>
            <div class="wxgrid">
              <div><Icon name="drop" size={14} /><span>Humidity</span><b class="mono">{wx.humidity}%</b></div>
              <div><Icon name="wind" size={14} /><span>Wind</span><b class="mono">{Math.round(wx.wind * 3.6)} km/h {windDir(wx.wind_deg)}</b></div>
              <div><Icon name="sun" size={14} /><span>Sunrise</span><b class="mono">{placeTime(wx.sunrise, wx.tz_offset)}</b></div>
              <div><Icon name="sun" size={14} /><span>Sunset</span><b class="mono">{placeTime(wx.sunset, wx.tz_offset)}</b></div>
            </div>
            {#if wx.hourly.length}
              <div class="hours">
                {#each wx.hourly as h (h.time)}
                  <div class="hr"><span class="faint">{placeTime(h.time, wx.tz_offset)}</span><img src={owIcon(h.icon)} alt="" width="36" height="36" /><b class="mono">{Math.round(h.temp)}°</b>{#if h.pop >= 0.2}<span class="rain">{Math.round(h.pop * 100)}%</span>{/if}</div>
                {/each}
              </div>
            {/if}
            {#if wx.daily.length}
              <div class="days">
                {#each wx.daily as d (d.date)}
                  <div class="day">
                    <span>{new Date(d.date + 'T12:00:00Z').toLocaleDateString('en-GB', { weekday: 'short', timeZone: 'UTC' })}</span>
                    <img src={owIcon(d.icon)} alt={d.main} width="32" height="32" />
                    <span class="mono">{Math.round(d.max)}°</span><span class="mono faint">{Math.round(d.min)}°</span>
                  </div>
                {/each}
              </div>
            {/if}
          {/if}
        </section>

        <section class="card">
          <h2><Icon name="news" size={15} />News{#if W.news}<span class="faint small prov">via {W.news.provider}</span>{/if}</h2>
          {#if W.loading.news}
            {#each Array(4) as _, i (i)}<div class="art"><span class="skel">A headline about this country loading in</span></div>{/each}
          {:else if W.newsErr}
            <p class="muted small">Couldn't load news: {W.newsErr}</p>
          {:else if W.news && !W.news.articles.length}
            <p class="muted small">No recent headlines.</p>
          {:else if W.news}
            {#each W.news.articles as a (a.url)}
              <a class="art" href={a.url} target="_blank" rel="noopener noreferrer">
                {#if a.image}<img src={a.image} alt="" loading="lazy" onerror={(e) => ((e.target as HTMLImageElement).remove())} />{/if}
                <div>
                  <span class="t">{a.title}</span>
                  <span class="faint small">{a.source}{a.published && !a.published.startsWith('0001') ? ' · ' + ago(a.published) : ''}</span>
                </div>
              </a>
            {/each}
            {#if W.news.note}<p class="faint small note">{W.news.note}</p>{/if}
          {/if}
        </section>

        {#if missing.length}
          <p class="faint small keys">
            Optional keys for more data — add to <span class="code">apps/server/.env</span>:
            {#each missing as m, i (m)}<span class="code">{KEY_ENV[m]}</span>{i < missing.length - 1 ? ' ' : ''}{/each}
          </p>
        {/if}
        {#if c?.sources.length}<p class="faint small keys">Facts: {c.sources.join(' + ')}{wx ? ' · Weather: OpenWeather' : ''}</p>{/if}
      </div>
    </aside>
  {/if}
</section>

<style>
  .world { flex: 1; min-width: 0; height: 100%; display: flex; position: relative; }
  .stage { flex: 1; min-width: 0; position: relative; }
  .search { position: absolute; top: 16px; left: 16px; z-index: 5; width: min(320px, calc(100% - 32px)); display: flex; align-items: center; gap: 8px; height: 44px; padding: 0 14px; border-radius: 12px; background: rgba(20, 20, 22, 0.85); backdrop-filter: blur(10px); border: 1px solid var(--line); color: var(--muted); }
  .sinput { flex: 1; min-width: 0; border: 0; background: none; outline: none; color: var(--text); font: inherit; font-size: 14px; }
  .sresults { position: absolute; top: 48px; left: 0; right: 0; padding: 6px; border-radius: 12px; background: var(--surface); border: 1px solid var(--line); box-shadow: 0 16px 40px rgba(0, 0, 0, 0.5); display: flex; flex-direction: column; }
  .sresults button { display: flex; gap: 10px; align-items: center; text-align: left; padding: 8px 10px; border: 0; border-radius: 8px; background: none; color: var(--text); font-size: 14px; cursor: pointer; }
  .sresults button.on, .sresults button:hover { background: var(--raised); }
  .sresults .mono { font-size: 11px; width: 22px; }
  .hintbox { position: absolute; left: 50%; bottom: 28px; transform: translateX(-50%); z-index: 4; display: flex; flex-direction: column; align-items: center; gap: 4px; padding: 12px 18px; border-radius: 14px; background: rgba(20, 20, 22, 0.8); backdrop-filter: blur(10px); border: 1px solid var(--line); text-align: center; pointer-events: none; }
  .hintbox b { font-size: 15px; }
  .hintbox span { font-size: 13px; color: var(--muted); }

  .panel-side { width: 400px; flex-shrink: 0; height: 100%; display: flex; flex-direction: column; background: var(--bg); border-left: 1px solid var(--line); }
  .head { display: flex; align-items: center; gap: 14px; padding: 18px 16px 14px 20px; border-bottom: 1px solid var(--line); }
  .flag { width: 48px; height: 34px; object-fit: cover; border-radius: 5px; border: 1px solid var(--line); flex-shrink: 0; }
  .ttl { flex: 1; min-width: 0; }
  h1 { margin: 0; font-size: 22px; font-weight: 600; letter-spacing: -0.02em; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .small { font-size: 12px; }
  .scroll { flex: 1; overflow-y: auto; padding: 16px 16px 32px; display: flex; flex-direction: column; gap: 14px; }
  .stats { display: grid; grid-template-columns: 1fr 1fr; gap: 10px; }
  .stat { display: flex; flex-direction: column; gap: 3px; padding: 12px; border-radius: 12px; background: var(--surface); border: 1px solid var(--line); min-width: 0; }
  .stat .label { display: flex; align-items: center; gap: 5px; }
  .stat b { font-size: 16px; font-weight: 600; overflow: hidden; text-overflow: ellipsis; }
  .stat.big { grid-column: 1 / -1; }
  .stat.big b { font-size: 30px; font-weight: 500; letter-spacing: -0.02em; }
  .facts { display: grid; grid-template-columns: auto 1fr; gap: 6px 14px; margin: 0; font-size: 13px; }
  .facts dt { color: var(--muted); }
  .facts dd { margin: 0; }
  .borders { display: flex; flex-direction: column; gap: 8px; }
  .chips { display: flex; flex-wrap: wrap; gap: 6px; }
  .chips .chip { cursor: pointer; }
  .err { padding: 10px 12px; border-radius: 10px; background: var(--loss-soft); color: var(--loss); font-size: 13px; }

  .card { padding: 14px; border-radius: 14px; background: var(--surface); border: 1px solid var(--line); display: flex; flex-direction: column; gap: 10px; }
  h2 { margin: 0; display: flex; align-items: center; gap: 7px; font-size: 14px; font-weight: 600; }
  .prov { margin-left: auto; font-weight: 400; }
  .wx { display: flex; align-items: center; gap: 8px; }
  .wx img { margin: -10px -6px -10px -12px; }
  .wxt { font-size: 40px; font-weight: 500; line-height: 1; letter-spacing: -0.03em; }
  .wxt span { font-size: 16px; color: var(--muted); margin-left: 2px; }
  .cap { text-transform: capitalize; font-size: 14px; margin: 4px 0 2px; }
  .wxgrid { display: grid; grid-template-columns: 1fr 1fr; gap: 8px; }
  .wxgrid div { display: grid; grid-template-columns: 16px 1fr; column-gap: 6px; align-items: center; font-size: 12px; color: var(--muted); }
  .wxgrid b { grid-column: 2; color: var(--text); font-weight: 500; font-size: 13px; }
  .hours { display: flex; gap: 2px; overflow-x: auto; padding-bottom: 2px; }
  .hr { flex: 1; min-width: 44px; display: flex; flex-direction: column; align-items: center; font-size: 11px; }
  .hr b { font-size: 13px; font-weight: 500; }
  .rain { color: var(--info); font-size: 10px; }
  .days { display: flex; flex-direction: column; border-top: 1px solid var(--line); padding-top: 6px; }
  .day { display: grid; grid-template-columns: 1fr 32px 44px 36px; align-items: center; font-size: 13px; text-align: right; }
  .day > span:first-child { text-align: left; color: var(--muted); }

  .art { display: flex; gap: 10px; padding: 8px; margin: 0 -8px; border-radius: 10px; color: var(--text); text-decoration: none; }
  a.art:hover { background: var(--raised); }
  .art img { width: 64px; height: 48px; object-fit: cover; border-radius: 6px; flex-shrink: 0; }
  .art div { display: flex; flex-direction: column; gap: 3px; min-width: 0; }
  .art .t { font-size: 13.5px; line-height: 1.35; display: -webkit-box; -webkit-line-clamp: 3; line-clamp: 3; -webkit-box-orient: vertical; overflow: hidden; }
  .note, .keys { margin: 0; line-height: 1.7; }
  .keys .code { margin-right: 4px; white-space: nowrap; }

  @media (max-width: 1000px) {
    .panel-side { width: 360px; }
  }
  @media (max-width: 760px) {
    .world { flex-direction: column; }
    .world.has .stage { flex: 0 0 42vh; }
    .panel-side { width: 100%; flex: 1; min-height: 0; border-left: 0; border-top: 1px solid var(--line); }
    .head { padding: 12px 12px 10px 16px; }
    h1 { font-size: 19px; }
    .search { top: 10px; left: 10px; height: 40px; width: calc(100% - 20px); }
    .hintbox { bottom: 16px; width: calc(100% - 32px); }
  }
</style>
