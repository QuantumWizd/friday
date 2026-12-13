<script lang="ts">
  import Icon from '../../components/Icon.svelte';
  import Composer from '../chat/Composer.svelte';
  import { P, coverage, answers, brdURL, loadBRDs, latestBRDs, versionsOf, newPlan, openPlan, removePlan, startPlan, send, generateBRD, watchBRD, restartPlan, retryBRD } from './planner.svelte';
  import { pretty } from '../../lib/format';
  import { renderMd } from '../../lib/markdown';
  import { toggleMic } from '../../lib/voice.svelte';
  import { toast } from '../../lib/toast.svelte';
  import { onMount, tick } from 'svelte';

  let sbOpen = $state(false);
  let fName = $state('');
  let fDesc = $state('');
  let input = $state('');
  let confirmGen = $state(false);
  let confirmDel = $state<string | null>(null);
  let threadEl: HTMLDivElement | undefined = $state();
  let nameEl: HTMLInputElement | undefined = $state();

  const cur = $derived(P.cur);
  const cov = $derived(cur ? coverage(cur) : []);
  const covered = $derived(cov.filter((c) => c.on).length);
  const nextTopic = $derived(cov.find((c) => !c.on)?.name);
  const n = $derived(cur ? answers(cur) : 0);
  const canGenerate = $derived(!!cur && cur.status === 'active' && n >= 3 && !P.busy);
  const brds = $derived(latestBRDs());
  const ring = 2 * Math.PI * 27;

  onMount(() => {
    loadBRDs();
    const want = new URLSearchParams(location.search).get('p');
    if (want && P.plans.some((p) => p.id === want)) openPlan(want);
    else newPlan();
  });

  $effect(() => {
    cur?.turns.length;
    cur?.turns[cur.turns.length - 1]?.a;
    P.watch?.state;
    tick().then(() => threadEl?.scrollTo({ top: threadEl.scrollHeight }));
  });
  $effect(() => { if (!cur) tick().then(() => nameEl?.focus()); });

  function start() {
    if (!fName.trim()) { toast('Give the project a name first'); nameEl?.focus(); return; }
    const name = fName, desc = fDesc;
    fName = ''; fDesc = '';
    startPlan(name, desc);
  }
  function pick(id: string) { sbOpen = false; openPlan(id); }
  function again() { fName = restartPlan(); }
  function gen() { confirmGen = false; generateBRD(); }
</script>

<!-- plans sidebar -->
<div class="scrim" class:show={sbOpen} onclick={() => (sbOpen = false)} role="presentation"></div>
<aside class="sidebar" class:open={sbOpen}>
  <div class="head"><span class="brand">Planner</span><span class="tag">BRD</span></div>
  <button class="new" onclick={() => { sbOpen = false; newPlan(); }}><Icon name="plus" size={16} stroke={2} /><span>New plan</span></button>

  <div class="sec label">Plans</div>
  <div class="list">
    {#if !P.plans.length}<div class="none">No plans yet. Start one with <b>New plan</b>.</div>{/if}
    {#each P.plans as p (p.id)}
      {@const c = coverage(p).filter((x) => x.on).length}
      <div class="item" class:active={cur?.id === p.id}>
        {#if confirmDel === p.id}
          <span class="t">Remove from list?</span>
          <button class="mini danger" onclick={() => { confirmDel = null; removePlan(p.id); }}>Remove</button>
          <button class="mini" onclick={() => (confirmDel = null)}>Keep</button>
        {:else}
          <button class="pick" onclick={() => pick(p.id)}>
            <span class="dot" class:warn={p.status === 'active'} class:ok={p.status === 'concluded'}></span>
            <span class="t">{pretty(p.project)}</span>
            <span class="mono faint small">{p.status === 'concluded' ? 'BRD' : `${c}/7`}</span>
          </button>
          <button class="del" onclick={() => (confirmDel = p.id)} aria-label="Remove"><Icon name="x" size={13} /></button>
        {/if}
      </div>
    {/each}
  </div>

  <div class="sec label">BRD documents</div>
  <div class="list brds">
    {#if P.brdError}<div class="none">Couldn’t load BRDs: {P.brdError}</div>
    {:else if !brds.length}<div class="none">Generated BRDs appear here.</div>{/if}
    {#each brds as b (b.project_name)}
      <a class="brd" href={brdURL(b)} title="Download {b.filename}">
        <span class="ic"><Icon name="doc" size={14} /></span>
        <span class="bt"><span class="n">{pretty(b.project_name)}</span><span class="m mono">v{b.version} · {new Date(b.created_at).toLocaleDateString('en-IN', { day: 'numeric', month: 'short' })}{versionsOf(b.project_name) > 1 ? ` · ${versionsOf(b.project_name)} versions` : ''} · .docx</span></span>
        <Icon name="download" size={16} />
      </a>
    {/each}
  </div>
</aside>

<section class="main">
  {#if !cur}
    <header class="top"><button class="icon-btn menu" onclick={() => (sbOpen = true)} aria-label="Plans"><Icon name="menu" size={18} /></button></header>
    <div class="start">
      <div class="start-inner">
        <div class="intro">
          <span class="label">New plan</span>
          <h1>Plan a new project.</h1>
          <p class="muted">Friday interviews you one question at a time, then writes a Business Requirements Document (Word) from your answers.</p>
        </div>
        <form class="form panel" onsubmit={(e) => { e.preventDefault(); start(); }}>
          <label for="f-name">Project name</label>
          <input id="f-name" class="input" bind:this={nameEl} bind:value={fName} placeholder="e.g. Paper trading journal" autocomplete="off" />
          <label for="f-desc">What is it? <span class="faint">(optional — gives Friday a head start)</span></label>
          <textarea id="f-desc" class="input area" bind:value={fDesc} placeholder="A journal that logs every paper trade with the AI reasoning so I can review what worked." onkeydown={(e) => { if (e.key === 'Enter' && (e.metaKey || e.ctrlKey)) start(); }}></textarea>
          <div class="form-foot"><span class="faint small">Takes about 8–15 questions.</span><button class="btn primary" type="submit"><Icon name="spark" size={15} />Start planning</button></div>
        </form>
        <ol class="steps">
          <li><b>Answer questions</b><span>Objectives, users, features, constraints, timeline and success criteria.</span></li>
          <li><b>Generate the BRD</b><span>Unlocks once three topics are covered. It takes about a minute.</span></li>
          <li><b>Download</b><span>The Word document appears under BRD documents, with every version kept.</span></li>
        </ol>
      </div>
    </div>
  {:else}
    <header class="top">
      <button class="icon-btn menu" onclick={() => (sbOpen = true)} aria-label="Plans"><Icon name="menu" size={18} /></button>
      <span class="title">{pretty(cur.project)}</span>
      <span class="badge" class:hold={cur.status === 'active'} class:buy={cur.status === 'concluded'}>{cur.status === 'concluded' ? 'BRD REQUESTED' : cur.status === 'lost' ? 'SESSION ENDED' : 'PLANNING'}</span>
      <span class="faint small mono count">{n ? `${n} answer${n === 1 ? '' : 's'}` : ''}</span>
    </header>

    <!-- mobile coverage strip -->
    <div class="strip">
      <div class="strip-row">
        <span><span class="mono">{covered} / 7</span> <span class="muted">BRD topics covered</span></span>
        {#if cur.status === 'active'}<button class="btn primary sm" disabled={!canGenerate} onclick={() => (confirmGen = true)}>Generate BRD</button>{/if}
      </div>
      <div class="segs">{#each cov as c, i (c.name)}<span class:on={c.on} class:next={!c.on && cov.findIndex((x) => !x.on) === i}></span>{/each}</div>
    </div>

    <div class="thread" bind:this={threadEl}>
      <div class="thread-inner">
        {#each cur.turns as t, i (i)}
          {#if !t.start}<div class="user"><div class="bubble">{t.q}</div></div>{/if}
          <div class="ai">
            <div class="meta"><span class="av">F</span><span class="label">{t.start ? 'Friday · planning started' : `Friday · question ${i + 1}`}</span></div>
            {#if t.a}
              <div class="md">{@html renderMd(t.a)}</div>
            {:else}
              <div class="typing"><span></span><span></span><span></span></div>
            {/if}
          </div>
        {/each}
        {#if P.pending && !cur.turns.length}
          <div class="ai"><div class="meta"><span class="av">F</span><span class="label">Friday · starting</span></div><div class="typing"><span></span><span></span><span></span></div></div>
        {/if}

        {#if cur.status === 'lost'}
          <div class="card warn"><Icon name="refresh" size={16} /><span class="grow">Friday restarted, so this planning session ended before a BRD was made. The conversation is kept here for reference.</span><button class="btn sm" onclick={again}>Start again</button></div>
        {/if}
        {#if P.watch}
          {#if P.watch.state === 'writing'}
            <div class="card"><span class="spinner"></span><span class="grow"><b>Writing the BRD…</b> This usually takes about a minute.</span></div>
          {:else if P.watch.state === 'ready' && P.watch.brd}
            <div class="card ready"><Icon name="doc" size={16} /><span class="grow"><b>BRD ready</b> · {P.watch.brd.filename} (v{P.watch.brd.version})</span><a class="btn primary sm" href={brdURL(P.watch.brd)}><Icon name="download" size={14} />Download</a></div>
          {:else}
            <div class="card warn"><Icon name="refresh" size={16} /><span class="grow">The BRD hasn't appeared after 4 minutes — the generator probably failed (the server log line starting <span class="code">planning:</span> says why). You can run it again from the saved interview.</span><button class="btn sm ghost" onclick={() => cur && watchBRD(cur)}>Check again</button><button class="btn sm primary" onclick={retryBRD}>Generate again</button></div>
          {/if}
        {/if}
      </div>
    </div>

    <div class="dock">
      <div class="dock-inner">
        {#if confirmGen}
          <div class="confirm"><span>Finish planning “{pretty(cur.project)}” and write the BRD now?</span><span class="grow"></span><button class="btn ghost sm" onclick={() => (confirmGen = false)}>Not yet</button><button class="btn primary sm" onclick={gen}>Generate BRD</button></div>
        {/if}
        <Composer
          bind:value={input}
          placeholder={cur.status === 'active' ? 'Answer Friday’s question…' : 'This plan is finished — start a new plan to continue.'}
          disabled={cur.status !== 'active' || P.busy}
          accentSend={false}
          onsend={send}
          onmic={() => toggleMic((t) => send(t), (m) => toast(m, 'err'))}
        />
        <p class="fine">Friday only asks about this project while planning. Type “generate BRD” any time.</p>
      </div>
    </div>
  {/if}
</section>

{#if cur}
  <aside class="coverage">
    <span class="label">BRD coverage</span>
    <div class="prog">
      <svg width="64" height="64" viewBox="0 0 64 64" aria-hidden="true">
        <circle cx="32" cy="32" r="27" stroke="var(--line)" stroke-width="6" fill="none" />
        <circle cx="32" cy="32" r="27" stroke="var(--accent)" stroke-width="6" fill="none" stroke-linecap="round"
          stroke-dasharray="{(covered / 7) * ring} {ring}" transform="rotate(-90 32 32)" />
      </svg>
      <div><span class="mono big">{covered} / 7</span><span class="muted small">topics covered</span></div>
    </div>
    <ul class="check">
      {#each cov as c, i (c.name)}
        {@const isNext = !c.on && c.name === nextTopic && cur.status === 'active'}
        <li class:on={c.on}>
          <span class="mk" class:done={c.on} class:next={isNext}>{#if c.on}<Icon name="check" size={10} stroke={4} />{:else if isNext}<span></span>{/if}</span>
          <span class="grow">{c.name}</span>
          {#if isNext}<span class="label asking">Asking</span>{/if}
        </li>
      {/each}
    </ul>
    <div class="grow"></div>
    {#if cur.status === 'active'}
      <button class="btn primary lg block" disabled={!canGenerate} onclick={() => (confirmGen = true)}><Icon name="doc" size={16} />Generate BRD</button>
      <span class="faint small center">{n < 3 ? `Unlocks after ${3 - n} more answer${3 - n === 1 ? '' : 's'}.` : 'More answers make a fuller document.'}</span>
    {:else if cur.brd}
      <a class="btn lg block" href={brdURL({ project_name: cur.project, version: cur.brd.version })}><Icon name="download" size={16} />Download v{cur.brd.version}</a>
    {/if}
  </aside>
{/if}

<style>
  .sidebar { width: 264px; flex-shrink: 0; height: 100%; display: flex; flex-direction: column; gap: 14px; padding: 16px 12px; background: var(--surface); border-right: 1px solid var(--line); overflow-y: auto; }
  .head { display: flex; justify-content: space-between; align-items: center; padding: 4px 8px; }
  .brand { font-size: 15px; font-weight: 600; }
  .tag { font-family: var(--mono); font-size: 11px; color: var(--faint); }
  .new { display: flex; align-items: center; gap: 8px; height: 40px; padding: 0 12px; border-radius: 10px; border: 1px solid var(--line); background: var(--raised); font-size: 14px; font-weight: 500; cursor: pointer; }
  .sec { font-size: 11px; color: var(--faint); padding: 6px 10px 0; }
  .list { display: flex; flex-direction: column; gap: 2px; }
  .none { padding: 4px 10px; color: var(--faint); font-size: 13px; }
  .item { display: flex; align-items: center; gap: 6px; min-height: 40px; padding-right: 6px; border-radius: 8px; color: var(--muted); }
  .item:hover, .item.active { background: var(--raised); color: var(--text); }
  .pick { flex: 1; min-width: 0; display: flex; align-items: center; gap: 10px; padding: 10px; border: 0; background: none; color: inherit; cursor: pointer; text-align: left; }
  .t { flex: 1; min-width: 0; font-size: 14px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .small { font-size: 12px; }
  .del { width: 24px; height: 24px; border-radius: 6px; border: 0; background: none; color: var(--faint); display: none; align-items: center; justify-content: center; cursor: pointer; }
  .item:hover .del { display: flex; }
  .del:hover { color: var(--loss); }
  .mini { height: 26px; padding: 0 8px; border-radius: 6px; border: 1px solid var(--line); background: var(--bg); font-size: 12px; cursor: pointer; }
  .mini.danger { color: var(--loss); border-color: rgba(255, 107, 94, 0.4); }
  .brd { display: flex; align-items: center; gap: 10px; padding: 8px 10px; border-radius: 8px; text-decoration: none; color: var(--muted); }
  .brd:hover { background: var(--raised); color: var(--text); }
  .ic { width: 28px; height: 28px; border-radius: 6px; background: var(--info-soft); color: var(--info); display: flex; align-items: center; justify-content: center; flex-shrink: 0; }
  .bt { flex: 1; min-width: 0; display: flex; flex-direction: column; }
  .bt .n { font-size: 14px; color: var(--text); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .bt .m { font-size: 11px; color: var(--faint); }
  .scrim { display: none; }

  .main { flex: 1; min-width: 0; height: 100%; display: flex; flex-direction: column; }
  .top { height: 56px; flex-shrink: 0; display: flex; align-items: center; gap: 12px; padding: 0 24px; border-bottom: 1px solid var(--line); }
  .title { font-size: 14px; font-weight: 600; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .count { margin-left: auto; }
  .menu { display: none; border-color: transparent; }

  .start { flex: 1; overflow-y: auto; display: flex; padding: 32px 24px 48px; }
  .start-inner { margin: auto; width: 100%; max-width: 620px; display: flex; flex-direction: column; gap: 28px; }
  .intro { display: flex; flex-direction: column; gap: 10px; }
  h1 { font-size: clamp(32px, 5vw, 44px); font-weight: 700; letter-spacing: -0.035em; line-height: 1.08; }
  .form { display: flex; flex-direction: column; gap: 8px; padding: 20px; }
  .form label { font-size: 13px; color: var(--muted); margin-top: 6px; }
  .form label:first-child { margin-top: 0; }
  .area { height: 96px; padding: 10px 12px; resize: vertical; line-height: 1.5; }
  .form-foot { display: flex; justify-content: space-between; align-items: center; margin-top: 10px; gap: 12px; flex-wrap: wrap; }
  .steps { list-style: none; counter-reset: s; margin: 0; padding: 0; display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 20px; }
  .steps li { counter-increment: s; display: flex; flex-direction: column; gap: 4px; font-size: 13px; color: var(--muted); }
  .steps li::before { content: counter(s, decimal-leading-zero); font-family: var(--mono); font-size: 12px; color: var(--accent); }
  .steps b { color: var(--text); font-weight: 500; font-size: 14px; }

  .strip { display: none; }
  .thread { flex: 1; overflow-y: auto; }
  .thread-inner { max-width: 640px; margin: 0 auto; padding: 32px 24px; display: flex; flex-direction: column; gap: 24px; }
  .user { display: flex; justify-content: flex-end; }
  .bubble { max-width: min(460px, 85%); padding: 11px 16px; border-radius: 16px 16px 4px 16px; background: var(--raised); border: 1px solid var(--line); white-space: pre-wrap; }
  .ai { display: flex; flex-direction: column; gap: 10px; }
  .meta { display: flex; align-items: center; gap: 10px; }
  .meta .label { font-size: 11px; color: var(--faint); }
  .av { width: 24px; height: 24px; border-radius: 6px; background: var(--text); color: var(--bg); display: flex; align-items: center; justify-content: center; font-size: 12px; font-weight: 800; }
  .md { line-height: 1.6; }
  .md :global(p) { margin: 0 0 10px; }
  .md :global(p:last-child) { margin: 0; }
  .md :global(ul), .md :global(ol) { margin: 0 0 10px; padding-left: 22px; }
  .md :global(code) { font-family: var(--mono); font-size: 0.88em; background: var(--raised); padding: 1px 5px; border-radius: 5px; }
  .typing { display: flex; gap: 5px; padding: 4px 0; }
  .typing span { width: 7px; height: 7px; border-radius: 999px; background: var(--muted); animation: blink 1.2s infinite; }
  .typing span:nth-child(2) { animation-delay: 0.15s; }
  .typing span:nth-child(3) { animation-delay: 0.3s; }
  @keyframes blink { 0%, 80%, 100% { opacity: 0.25; } 40% { opacity: 1; } }
  .card { display: flex; align-items: center; gap: 12px; padding: 14px 16px; border-radius: 12px; background: var(--surface); border: 1px solid var(--line); font-size: 14px; flex-wrap: wrap; }
  .card.ready { border-color: rgba(91, 214, 138, 0.35); color: var(--gain); }
  .card.ready span { color: var(--text); }
  .card.warn { background: var(--accent-soft); border-color: rgba(255, 181, 71, 0.3); color: var(--accent); }
  .card.warn .grow { color: var(--text); }
  .grow { flex: 1; min-width: 0; }
  .dock { flex-shrink: 0; border-top: 1px solid var(--line); padding: 14px 24px 16px; }
  .dock-inner { max-width: 640px; margin: 0 auto; display: flex; flex-direction: column; gap: 8px; }
  .confirm { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; padding: 8px 8px 8px 14px; border-radius: 12px; background: var(--accent-soft); font-size: 14px; }
  .fine { text-align: center; font-size: 12px; color: var(--faint); }

  .coverage { width: 288px; flex-shrink: 0; height: 100%; display: flex; flex-direction: column; gap: 18px; padding: 20px; border-left: 1px solid var(--line); background: var(--surface); overflow-y: auto; }
  .prog { display: flex; align-items: center; gap: 16px; }
  .prog > div { display: flex; flex-direction: column; }
  .big { font-size: 28px; font-weight: 500; letter-spacing: -0.03em; }
  .check { list-style: none; margin: 0; padding: 0; border-top: 1px solid var(--line); }
  .check li { display: flex; align-items: center; gap: 12px; height: 44px; border-bottom: 1px solid var(--line); font-size: 14px; color: var(--muted); }
  .check li.on { color: var(--text); }
  .mk { width: 18px; height: 18px; border-radius: 999px; border: 2px solid var(--line); display: flex; align-items: center; justify-content: center; color: var(--bg); flex-shrink: 0; }
  .mk.done { background: var(--gain); border-color: var(--gain); }
  .mk.next { border-color: var(--accent); }
  .mk.next span { width: 6px; height: 6px; border-radius: 999px; background: var(--accent); }
  .asking { font-size: 11px; color: var(--accent); }
  .center { text-align: center; }

  @media (max-width: 1180px) {
    .coverage { display: none; }
    .strip { display: flex; flex-direction: column; gap: 10px; padding: 12px 24px; border-bottom: 1px solid var(--line); background: var(--surface); }
    .strip-row { display: flex; justify-content: space-between; align-items: center; gap: 12px; font-size: 13px; }
    .segs { display: flex; gap: 3px; }
    .segs span { flex: 1; height: 4px; border-radius: 2px; background: var(--line); }
    .segs span.on { background: var(--gain); }
    .segs span.next { background: var(--accent); }
  }
  @media (max-width: 1000px) {
    .sidebar { position: fixed; top: 0; bottom: 0; left: 0; z-index: 60; width: min(300px, 86vw); transform: translateX(-102%); transition: transform 0.2s ease; box-shadow: 0 0 40px rgba(0, 0, 0, 0.6); }
    .sidebar.open { transform: none; }
    .scrim { display: block; position: fixed; inset: 0; z-index: 55; background: rgba(0, 0, 0, 0.5); opacity: 0; pointer-events: none; transition: opacity 0.2s; }
    .scrim.show { opacity: 1; pointer-events: auto; }
    .menu { display: inline-flex; }
    .top { padding: 0 12px 0 8px; }
    .del { display: flex; }
  }
  @media (max-width: 760px) {
    .strip { padding: 12px 16px; }
    .thread-inner { padding: 20px 16px; }
    .dock { padding: 10px 12px 12px; }
    .fine { display: none; }
    .start { padding: 16px; }
    .steps { grid-template-columns: 1fr; gap: 14px; }
    .count { display: none; }
  }
</style>
