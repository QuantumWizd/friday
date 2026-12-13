<script lang="ts">
  import Icon from '../../components/Icon.svelte';
  import { browse, startCodingChat } from './chat.svelte';
  import { store } from '../../lib/api';

  let { open = $bindable(false) }: { open?: boolean } = $props();

  let path = $state(store<string>('friday.code.path') ?? '');
  let parent = $state<string | undefined>();
  let dirs = $state<string[]>([]);
  let loading = $state(false);
  let error = $state('');
  let starting = $state(false);

  async function go(p: string) {
    loading = true; error = '';
    try {
      const d = await browse(p);
      path = d.path; parent = d.parent; dirs = d.dirs ?? [];
      store('friday.code.path', d.path);
    } catch (e) {
      error = 'Can’t browse folders: ' + (e as Error).message;
    } finally { loading = false; }
  }

  async function start() {
    starting = true; error = '';
    try { await startCodingChat(path); open = false; }
    catch (e) { error = (e as Error).message; }
    finally { starting = false; }
  }

  $effect(() => { if (open) go(path); });
  const join = (n: string) => path.replace(/\/$/, '') + '/' + n;
</script>

<svelte:window onkeydown={(e) => e.key === 'Escape' && (open = false)} />

{#if open}
  <div class="modal-bg" onclick={() => (open = false)} role="presentation"></div>
  <div class="modal" role="dialog" aria-modal="true" aria-labelledby="fp-title">
    <div class="head">
      <div>
        <h2 id="fp-title">Code in a folder</h2>
        <p class="muted">Pick a folder on this computer. Friday can read and edit files there, and asks before running any command.</p>
      </div>
      <button class="icon-btn" onclick={() => (open = false)} aria-label="Close"><Icon name="x" size={16} /></button>
    </div>
    <div class="crumbs mono">{path || '…'}</div>
    <div class="dirs">
      {#if loading}
        <div class="dir faint"><span class="spinner"></span>Loading…</div>
      {:else}
        {#if parent && parent !== path}
          <button class="dir" onclick={() => go(parent!)}><Icon name="up" size={16} /><span>..</span></button>
        {/if}
        {#each dirs as d (d)}
          <button class="dir" onclick={() => go(join(d))}><Icon name="folder" size={16} /><span>{d}</span></button>
        {/each}
        {#if !dirs.length && !error}<div class="dir faint">No subfolders</div>{/if}
      {/if}
    </div>
    {#if error}<div class="err">{error}</div>{/if}
    <div class="foot">
      <span class="faint small">Works only from the computer Friday runs on.</span>
      <button class="btn primary" disabled={!path || starting} onclick={start}>
        {#if starting}<span class="spinner"></span>{:else}<Icon name="code" size={16} />{/if}
        Work in this folder
      </button>
    </div>
  </div>
{/if}

<style>
  .modal-bg { position: fixed; inset: 0; z-index: 80; background: rgba(0, 0, 0, 0.6); }
  .modal {
    position: fixed; z-index: 81; left: 50%; top: 50%; transform: translate(-50%, -50%);
    width: min(560px, calc(100vw - 32px)); max-height: min(640px, calc(100dvh - 48px));
    display: flex; flex-direction: column; gap: 14px; padding: 20px;
    border-radius: 18px; background: var(--surface); border: 1px solid var(--line); box-shadow: 0 30px 80px rgba(0, 0, 0, 0.6);
  }
  .head { display: flex; gap: 16px; align-items: flex-start; justify-content: space-between; }
  h2 { font-size: 20px; font-weight: 600; letter-spacing: -0.01em; margin-bottom: 4px; }
  .head p { font-size: 14px; }
  .crumbs { font-size: 12.5px; color: var(--muted); padding: 8px 12px; border-radius: 8px; background: var(--bg); border: 1px solid var(--line); overflow-x: auto; white-space: nowrap; }
  .dirs { flex: 1; min-height: 160px; overflow-y: auto; display: flex; flex-direction: column; border: 1px solid var(--line); border-radius: 12px; }
  .dir {
    display: flex; align-items: center; gap: 10px; min-height: 42px; padding: 0 14px;
    border: 0; border-bottom: 1px solid var(--line); background: transparent; text-align: left; cursor: pointer; font-size: 14px; color: var(--text);
  }
  .dir:last-child { border-bottom: 0; }
  button.dir:hover { background: var(--raised); }
  .dir :global(svg) { color: var(--muted); flex-shrink: 0; }
  .err { color: var(--loss); font-size: 13px; }
  .foot { display: flex; justify-content: space-between; align-items: center; gap: 12px; flex-wrap: wrap; }
  .small { font-size: 12px; }
</style>
