<script lang="ts">
  // Three live tiles on the Chat home: watchlist move, PRs waiting, next reminder.
  // Each loads on its own and quietly shows "—" when that integration isn't set up.
  import { api, store } from '../../lib/api';
  import { link } from '../../lib/router.svelte';
  import { onMount } from 'svelte';

  const DEFAULT_WL = ['RELIANCE', 'TCS', 'HDFCBANK', 'INFY', 'ICICIBANK', 'SBIN', 'ITC', 'BHARTIARTL'];

  let wl = $state<{ avg: number; up: number; down: number } | null | 'na'>(null);
  let prs = $state<{ n: number; sub: string } | null | 'na'>(null);
  let rem = $state<{ time: string; msg: string } | null | 'na'>(null);

  onMount(() => {
    const syms = store<string[]>('friday.stocks.wl') ?? DEFAULT_WL;
    api<{ quotes: { change_pct: number; error?: string }[] }>('/v1/stocks/quotes?symbols=' + encodeURIComponent(syms.join(',')), { local: true })
      .then((j) => {
        const ok = (j.quotes ?? []).filter((q) => !q.error && q.change_pct != null);
        if (!ok.length) return (wl = 'na');
        wl = {
          avg: ok.reduce((a, q) => a + q.change_pct, 0) / ok.length,
          up: ok.filter((q) => q.change_pct > 0).length,
          down: ok.filter((q) => q.change_pct < 0).length,
        };
      })
      .catch(() => (wl = 'na'));

    api<{ pull_requests: { number: number; title: string }[]; total_stars?: number }>('/v1/integrations/github/prs', { local: true })
      .then((j) => {
        if (!('total_stars' in j)) return (prs = 'na');
        const list = j.pull_requests ?? [];
        prs = { n: list.length, sub: list.slice(0, 2).map((p) => `#${p.number} ${p.title.split(' ').slice(0, 3).join(' ')}`).join(' · ') || 'Nothing waiting' };
      })
      .catch(() => (prs = 'na'));

    api<{ reminders: { message: string; remind_at: string }[] }>('/v1/reminders')
      .then((j) => {
        const next = (j.reminders ?? []).sort((a, b) => +new Date(a.remind_at) - +new Date(b.remind_at))[0];
        rem = next
          ? { time: new Date(next.remind_at).toLocaleTimeString('en-IN', { hour: 'numeric', minute: '2-digit' }), msg: next.message }
          : { time: 'None', msg: 'Ask Friday to remind you of something' };
      })
      .catch(() => (rem = 'na'));
  });
</script>

<section class="today">
  <span class="label">Today at a glance</span>
  <div class="tiles">
    <a class="tile" href="/stocks" use:link>
      <span class="k">Watchlist</span>
      {#if wl === null}<span class="v skel">+0.00%</span><span class="s skel">loading</span>
      {:else if wl === 'na'}<span class="v faint">—</span><span class="s">Stocks not reachable</span>
      {:else}
        <span class="v mono" class:up={wl.avg > 0} class:down={wl.avg < 0}>{wl.avg > 0 ? '+' : ''}{wl.avg.toFixed(2)}%</span>
        <span class="s">{wl.up} up · {wl.down} down</span>
      {/if}
    </a>
    <a class="tile" href="/developer" use:link>
      <span class="k">Needs review</span>
      {#if prs === null}<span class="v skel">0 PRs</span><span class="s skel">loading</span>
      {:else if prs === 'na'}<span class="v faint">—</span><span class="s">GitHub not set up</span>
      {:else}<span class="v mono">{prs.n} PR{prs.n === 1 ? '' : 's'}</span><span class="s">{prs.sub}</span>{/if}
    </a>
    <div class="tile">
      <span class="k">Next reminder</span>
      {#if rem === null}<span class="v skel">0:00 pm</span><span class="s skel">loading</span>
      {:else if rem === 'na'}<span class="v faint">—</span><span class="s">Reminders unavailable</span>
      {:else}<span class="v mono" class:accent={rem.time !== 'None'}>{rem.time}</span><span class="s">{rem.msg}</span>{/if}
    </div>
  </div>
</section>

<style>
  .today { display: flex; flex-direction: column; gap: 12px; }
  .today > .label { color: var(--faint); }
  .tiles { display: flex; border-top: 1px solid var(--line); border-bottom: 1px solid var(--line); }
  .tile {
    flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 6px; padding: 16px 20px;
    border-left: 1px solid var(--line); text-decoration: none; color: inherit;
  }
  .tile:first-child { border-left: 0; padding-left: 0; }
  .tile:last-child { padding-right: 0; }
  a.tile:hover .k { color: var(--text); }
  .k { font-size: 13px; color: var(--muted); }
  .v { font-size: 22px; font-weight: 500; }
  .v.accent { color: var(--accent); }
  .s { font-size: 12px; color: var(--faint); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  @media (max-width: 760px) {
    .tiles { flex-direction: column; border-bottom: 0; }
    .tile { flex-direction: row; flex-wrap: wrap; align-items: baseline; justify-content: space-between; padding: 14px 0; border-left: 0; border-bottom: 1px solid var(--line); gap: 2px 12px; }
    .k { font-size: 14px; color: var(--text); }
    .v { font-size: 17px; order: 2; }
    .s { width: 100%; order: 3; }
  }
</style>
