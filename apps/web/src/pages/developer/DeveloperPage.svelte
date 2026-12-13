<script lang="ts">
  import { onMount } from 'svelte';
  import Icon from '../../components/Icon.svelte';
  import { api } from '../../lib/api';
  import { uptime, clock } from '../../lib/format';
  import { link } from '../../lib/router.svelte';

  interface PR { title: string; number: number; repo: string; url: string; review_state?: string }
  interface Issue { title: string; number: number; repo: string; url: string; labels?: string[] }
  interface Ev { type: string; repo: string }
  interface Task { id: number; subject: string; status?: string; priority?: string; due_date?: string; is_due_today?: boolean; sprint?: string; is_mine?: boolean }
  interface Snap { cpu_percent: number; mem_percent: number; mem_used_gb: number; mem_total_gb: number; disk_percent: number; disk_used_gb: number; disk_total_gb: number; uptime_seconds: number }
  interface Proc { name: string; pid: number; cpu_percent: number; mem_mb: number }

  const get = <T,>(p: string) => api<T>('/v1/integrations' + p, { local: true });

  const EVENTS: Record<string, [string, string]> = {
    PushEvent: ['commit', 'Pushed commits to'], PullRequestEvent: ['pr', 'Pull request activity in'],
    PullRequestReviewEvent: ['pr', 'Reviewed a pull request in'], PullRequestReviewCommentEvent: ['pr', 'Commented on a PR in'],
    IssuesEvent: ['issue', 'Issue activity in'], IssueCommentEvent: ['issue', 'Commented on an issue in'],
    CreateEvent: ['branch', 'Created a branch or tag in'], DeleteEvent: ['branch', 'Deleted a branch in'],
    WatchEvent: ['star', 'Starred'], ForkEvent: ['branch', 'Forked'], ReleaseEvent: ['star', 'Published a release in'],
    PublicEvent: ['activity', 'Made public'],
  };

  let gh = $state<{ loading: boolean; configured: boolean; prs: PR[]; issues: Issue[]; events: Ev[]; stars: number }>({ loading: true, configured: false, prs: [], issues: [], events: [], stars: 0 });
  let tasks = $state<{ loading: boolean; list: Task[]; error: string }>({ loading: true, list: [], error: '' });
  let sys = $state<{ snap: Snap | null; procs: Proc[]; error: string }>({ snap: null, procs: [], error: '' });
  let refreshing = $state(false);
  let updated = $state('');
  let tab = $state<'prs' | 'issues' | 'tasks'>('prs');

  async function loadGitHub() {
    gh.loading = true;
    const [prs, iss, act] = await Promise.allSettled([
      get<any>('/github/prs'), get<any>('/github/issues'), get<any>('/github/activity'),
    ]);
    gh.configured = prs.status === 'fulfilled' && 'total_stars' in prs.value;
    gh.prs = prs.status === 'fulfilled' ? prs.value.pull_requests ?? [] : [];
    gh.stars = prs.status === 'fulfilled' ? prs.value.total_stars ?? 0 : 0;
    gh.issues = iss.status === 'fulfilled' ? iss.value.issues ?? [] : [];
    gh.events = act.status === 'fulfilled' ? act.value.events ?? [] : [];
    gh.loading = false;
  }

  async function loadTasks() {
    tasks.loading = true;
    try {
      const j = await get<{ work_packages?: Task[] }>('/openproject/tasks');
      tasks.list = j.work_packages ?? [];
      tasks.error = '';
    } catch (e) {
      tasks.error = (e as Error).message;
    }
    tasks.loading = false;
  }

  async function loadSystem() {
    try {
      const [s, p] = await Promise.all([get<Snap>('/system/snapshot'), get<{ processes?: Proc[] }>('/system/processes')]);
      sys.snap = s;
      sys.procs = (p.processes ?? []).slice(0, 8);
      sys.error = '';
    } catch (e) {
      sys.error = (e as Error).message;
    }
  }

  async function loadAll() {
    if (refreshing) return;
    refreshing = true;
    await Promise.allSettled([loadGitHub(), loadTasks(), loadSystem()]);
    updated = clock();
    refreshing = false;
  }

  onMount(() => {
    loadAll();
    const a = setInterval(() => { if (!document.hidden) loadSystem(); }, 15000);
    const b = setInterval(() => { if (!document.hidden) { loadGitHub(); loadTasks(); } }, 5 * 60000);
    return () => { clearInterval(a); clearInterval(b); };
  });

  const due = $derived(tasks.list.filter((t) => t.is_due_today));
  const needsReview = $derived(gh.prs.filter((p) => /review|changes/i.test(p.review_state ?? '')));
  const summary = $derived.by(() => {
    if (gh.loading && tasks.loading) return 'Pulling together your day…';
    const bits: string[] = [];
    if (gh.configured) bits.push(`${gh.prs.length} open pull request${gh.prs.length === 1 ? '' : 's'}`);
    if (gh.configured && gh.issues.length) bits.push(`${gh.issues.length} issue${gh.issues.length === 1 ? '' : 's'} assigned`);
    if (due.length) bits.push(`${due.length} task${due.length === 1 ? '' : 's'} due today`);
    return bits.length ? 'You have ' + bits.join(', ').replace(/, ([^,]*)$/, ' and $1') + '.' : 'Nothing is waiting on you right now.';
  });

  const gauges = $derived(sys.snap ? [
    { k: 'CPU', v: sys.snap.cpu_percent || 0, s: 'all cores' },
    { k: 'Memory', v: sys.snap.mem_percent || 0, s: `${(sys.snap.mem_used_gb || 0).toFixed(1)} of ${(sys.snap.mem_total_gb || 0).toFixed(1)} GB` },
    { k: 'Disk', v: sys.snap.disk_percent || 0, s: `${(sys.snap.disk_used_gb || 0).toFixed(0)} of ${(sys.snap.disk_total_gb || 0).toFixed(0)} GB` },
  ] : []);
  const heat = (v: number) => (v >= 90 ? 'hot' : v >= 75 ? 'warm' : '');
  const evOf = (t: string) => EVENTS[t] ?? ['activity', t.replace(/Event$/, '') + ' in'];
</script>

{#snippet setup()}
  <div class="empty small">GitHub isn't connected. Add <span class="code">GITHUB_TOKEN</span> and <span class="code">GITHUB_USERNAME</span> to Friday's <span class="code">.env</span> and restart.</div>
{/snippet}
{#snippet skel(n: number)}
  {#each Array(n) as _, i (i)}<div class="item"><span class="ic"></span><span class="t skel">loading item title here</span></div>{/each}
{/snippet}

<section class="dev">
  <header class="top">
    <div class="ttl">
      <h1>Developer</h1>
      <p class="muted">{summary}</p>
    </div>
    <div class="actions">
      <span class="faint upd">{updated ? 'Updated ' + updated : ''}</span>
      <button class="icon-btn" class:spin={refreshing} onclick={loadAll} aria-label="Refresh" title="Refresh"><Icon name="refresh" size={17} /></button>
      <a class="btn primary" href="/?code=1" use:link><Icon name="code" size={16} />Open coding chat</a>
    </div>
  </header>

  <div class="stats">
    <div class="stat panel"><span class="label">Open PRs</span><b class="num">{gh.configured ? gh.prs.length : '—'}</b><span class="faint">{needsReview.length ? needsReview.length + ' awaiting review' : 'none blocked'}</span></div>
    <div class="stat panel"><span class="label">Issues</span><b class="num">{gh.configured ? gh.issues.length : '—'}</b><span class="faint">assigned to you</span></div>
    <div class="stat panel"><span class="label">Due today</span><b class="num" class:warn={due.length}>{tasks.error ? '—' : due.length}</b><span class="faint">{tasks.list.length} open task{tasks.list.length === 1 ? '' : 's'}</span></div>
    <div class="stat panel"><span class="label">Stars</span><b class="num">{gh.configured ? gh.stars.toLocaleString('en-IN') : '—'}</b><span class="faint">across your repos</span></div>
  </div>

  <div class="grid">
    <div class="col">
      <div class="panel card">
        <div class="card-head">
          <h2>Needs you</h2>
          <div class="seg" role="tablist">
            <button role="tab" class:on={tab === 'prs'} onclick={() => (tab = 'prs')}>Pull requests{#if gh.prs.length}<span class="n">{gh.prs.length}</span>{/if}</button>
            <button role="tab" class:on={tab === 'issues'} onclick={() => (tab = 'issues')}>Issues{#if gh.issues.length}<span class="n">{gh.issues.length}</span>{/if}</button>
            <button role="tab" class:on={tab === 'tasks'} onclick={() => (tab = 'tasks')}>Tasks{#if tasks.list.length}<span class="n">{tasks.list.length}</span>{/if}</button>
          </div>
        </div>
        <div class="list">
          {#if tab === 'prs'}
            {#if gh.loading && !gh.prs.length}{@render skel(3)}
            {:else if !gh.configured}{@render setup()}
            {:else if !gh.prs.length}<div class="empty small">No open pull requests. Nice and tidy.</div>
            {:else}
              {#each gh.prs as p (p.url)}
                <a class="item" href={p.url} target="_blank" rel="noopener noreferrer">
                  <span class="ic up"><Icon name="pr" size={16} /></span>
                  <span class="t">{p.title}</span><span class="r mono">#{p.number}</span>
                  <span class="m"><span class="repo mono">{p.repo}</span>{#if p.review_state}<span class="tag">{p.review_state}</span>{/if}</span>
                </a>
              {/each}
            {/if}
          {:else if tab === 'issues'}
            {#if gh.loading && !gh.issues.length}{@render skel(3)}
            {:else if !gh.configured}{@render setup()}
            {:else if !gh.issues.length}<div class="empty small">No issues assigned to you.</div>
            {:else}
              {#each gh.issues as i (i.url)}
                <a class="item" href={i.url} target="_blank" rel="noopener noreferrer">
                  <span class="ic info"><Icon name="issue" size={16} /></span>
                  <span class="t">{i.title}</span><span class="r mono">#{i.number}</span>
                  <span class="m"><span class="repo mono">{i.repo}</span>{#each i.labels ?? [] as l (l)}<span class="tag">{l}</span>{/each}</span>
                </a>
              {/each}
            {/if}
          {:else}
            {#if tasks.loading && !tasks.list.length}{@render skel(3)}
            {:else if tasks.error}<div class="empty small">Could not load tasks: {tasks.error}</div>
            {:else if !tasks.list.length}<div class="empty small">No open tasks — or OpenProject isn't set up. Add <span class="code">OPENPROJECT_URL</span> and <span class="code">OPENPROJECT_API_KEY</span> to <span class="code">.env</span>.</div>
            {:else}
              {#each tasks.list as t (t.id)}
                <div class="item">
                  <span class="ic" class:accent={t.is_due_today}><Icon name="check" size={16} /></span>
                  <span class="t">{t.subject}</span><span class="r mono">#{t.id}</span>
                  <span class="m">
                    <span class="tag">{t.status || '—'}</span>
                    {#if t.priority}<span class="prio {t.priority.toLowerCase()}">{t.priority}</span>{/if}
                    {#if t.due_date}<span class:due={t.is_due_today}>due {t.due_date}</span>{/if}
                    {#if t.sprint}<span>· {t.sprint}</span>{/if}
                    {#if t.is_mine}<span>· assigned to you</span>{/if}
                  </span>
                </div>
              {/each}
            {/if}
          {/if}
        </div>
      </div>

      <div class="panel card">
        <div class="card-head"><h2>Recent activity</h2><span class="faint small">{gh.events.length ? 'last ' + gh.events.length + ' events' : ''}</span></div>
        <div class="list">
          {#if gh.loading && !gh.events.length}{@render skel(4)}
          {:else if !gh.configured}{@render setup()}
          {:else if !gh.events.length}<div class="empty small">No recent public activity.</div>
          {:else}
            {#each gh.events as e, i (i)}
              {@const [ic, verb] = evOf(e.type)}
              <a class="item act" href="https://github.com/{e.repo}" target="_blank" rel="noopener noreferrer">
                <span class="ic"><Icon name={ic} size={15} /></span>
                <span class="t">{verb} <span class="mono repo-hi">{e.repo}</span></span>
              </a>
            {/each}
          {/if}
        </div>
      </div>
    </div>

    <aside class="panel card sys">
      <div class="card-head"><h2>This machine</h2>{#if sys.snap}<span class="faint small mono">up {uptime(sys.snap.uptime_seconds || 0)}</span>{/if}</div>
      {#if sys.error && !sys.snap}
        <div class="empty small">Could not read system stats: {sys.error}</div>
      {:else if !sys.snap}
        <div class="gauges">{#each Array(3) as _, i (i)}<div class="gauge"><span class="skel">CPU 00%</span><div class="bar"></div></div>{/each}</div>
      {:else}
        <div class="gauges">
          {#each gauges as g (g.k)}
            <div class="gauge">
              <div class="k"><span>{g.k}</span><b class="mono">{g.v.toFixed(0)}%</b></div>
              <div class="bar {heat(g.v)}"><div style="width:{Math.min(100, g.v)}%"></div></div>
              <div class="s faint">{g.s}</div>
            </div>
          {/each}
        </div>
        <div class="label procs-l">Top processes</div>
        <div class="tbl-wrap">
          <table class="tbl">
            <thead><tr><th>Process</th><th class="n">CPU</th><th class="n">Memory</th></tr></thead>
            <tbody>
              {#each sys.procs as p (p.pid)}
                <tr><td class="pname" title="PID {p.pid}">{p.name}</td><td class="n mono">{(p.cpu_percent || 0).toFixed(1)}%</td><td class="n mono">{(p.mem_mb || 0).toFixed(0)} MB</td></tr>
              {:else}
                <tr><td colspan="3" class="muted">No process data</td></tr>
              {/each}
            </tbody>
          </table>
        </div>
      {/if}
    </aside>
  </div>
</section>

<style>
  .dev { flex: 1; min-width: 0; height: 100%; overflow-y: auto; padding: 28px 32px 40px; display: flex; flex-direction: column; gap: 20px; }
  .top { display: flex; align-items: flex-end; justify-content: space-between; gap: 16px; flex-wrap: wrap; }
  h1 { margin: 0; font-size: 28px; font-weight: 600; letter-spacing: -0.03em; }
  .ttl p { margin: 6px 0 0; font-size: 15px; }
  .actions { display: flex; align-items: center; gap: 10px; }
  .upd { font-size: 12px; }
  .spin :global(svg) { animation: spin 0.9s linear infinite; }
  @keyframes spin { to { transform: rotate(360deg); } }

  .stats { display: grid; grid-template-columns: repeat(4, 1fr); gap: 12px; }
  .stat { display: flex; flex-direction: column; gap: 4px; padding: 16px; }
  .stat b { font-size: 28px; font-weight: 500; letter-spacing: -0.02em; }
  .stat b.warn { color: var(--accent); }
  .stat span:last-child { font-size: 12px; }

  .grid { display: grid; grid-template-columns: minmax(0, 1fr) 340px; gap: 16px; align-items: start; }
  .col { display: flex; flex-direction: column; gap: 16px; min-width: 0; }
  .card { padding: 0; overflow: hidden; }
  .card-head { display: flex; align-items: center; justify-content: space-between; gap: 12px; padding: 14px 16px; border-bottom: 1px solid var(--line); flex-wrap: wrap; }
  h2 { margin: 0; font-size: 15px; font-weight: 600; }
  .small { font-size: 12px; }
  .empty.small { display: block; text-align: center; font-size: 13px; line-height: 1.9; padding: 28px 20px; }
  .seg { display: flex; padding: 3px; border-radius: 10px; background: var(--bg); border: 1px solid var(--line); }
  .seg button { display: flex; align-items: center; gap: 6px; height: 28px; padding: 0 12px; border: 0; border-radius: 7px; background: none; color: var(--muted); font-size: 13px; cursor: pointer; white-space: nowrap; }
  .seg button.on { background: var(--raised); color: var(--text); font-weight: 500; }
  .seg .n { font-family: var(--mono); font-size: 11px; color: var(--faint); }

  .list { display: flex; flex-direction: column; padding: 6px; }
  .item { display: grid; grid-template-columns: 28px minmax(0, 1fr) auto; align-items: center; column-gap: 8px; row-gap: 4px; padding: 10px; border-radius: 10px; color: var(--text); text-decoration: none; }
  a.item:hover { background: var(--raised); }
  .ic { display: grid; place-items: center; width: 28px; height: 28px; border-radius: 8px; background: var(--raised); color: var(--muted); }
  .ic.up { color: var(--gain); }
  .ic.info { color: var(--info); }
  .ic.accent { color: var(--accent); }
  .t { font-size: 14px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .r { font-size: 12px; color: var(--faint); }
  .m { grid-column: 2 / -1; display: flex; flex-wrap: wrap; align-items: center; gap: 6px; font-size: 12px; color: var(--muted); }
  .repo { font-size: 11.5px; color: var(--muted); }
  .repo-hi { font-size: 12.5px; color: var(--text); }
  .tag { height: 20px; display: inline-flex; align-items: center; padding: 0 7px; border-radius: 6px; background: var(--raised); border: 1px solid var(--line); font-size: 11px; color: var(--muted); }
  .prio { font-size: 11px; text-transform: capitalize; }
  .prio.high, .prio.immediate, .prio.urgent { color: var(--loss); }
  .due { color: var(--accent); }
  .act { grid-template-columns: 28px minmax(0, 1fr); padding: 8px 10px; }
  .act .t { font-size: 13px; color: var(--muted); }

  .sys { position: sticky; top: 0; }
  .gauges { display: flex; flex-direction: column; gap: 16px; padding: 16px; }
  .gauge { display: flex; flex-direction: column; gap: 6px; }
  .k { display: flex; justify-content: space-between; font-size: 13px; }
  .k b { font-weight: 500; }
  .bar { height: 6px; border-radius: 3px; background: var(--raised); overflow: hidden; }
  .bar > div { height: 100%; border-radius: 3px; background: var(--gain); transition: width 0.4s; }
  .bar.warm > div { background: var(--accent); }
  .bar.hot > div { background: var(--loss); }
  .s { font-size: 12px; }
  .procs-l { padding: 4px 16px 8px; }
  .sys .tbl-wrap { border: 0; border-top: 1px solid var(--line); border-radius: 0; }
  .pname { max-width: 150px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .n { text-align: right; }

  @media (max-width: 1100px) {
    .grid { grid-template-columns: 1fr; }
    .sys { position: static; }
    .stats { grid-template-columns: repeat(2, 1fr); }
  }
  @media (max-width: 760px) {
    .dev { padding: 16px 16px 28px; gap: 16px; }
    h1 { font-size: 24px; }
    .actions { width: 100%; }
    .actions .btn { flex: 1; justify-content: center; }
    .upd { display: none; }
    .stat { padding: 12px; }
    .stat b { font-size: 22px; }
    .seg { width: 100%; }
    .seg button { flex: 1; justify-content: center; padding: 0 6px; }
  }
</style>
