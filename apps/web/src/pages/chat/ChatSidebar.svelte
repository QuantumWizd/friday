<script lang="ts">
  import Icon from '../../components/Icon.svelte';
  import { chat, openChat, newChat, renameChat, deleteChat, type ChatSummary } from './chat.svelte';
  import { toast } from '../../lib/toast.svelte';

  let { open = $bindable(false) }: { open?: boolean } = $props();

  let editing = $state<string | null>(null);
  let draft = $state('');
  let confirmId = $state<string | null>(null);

  function groupOf(d?: string) {
    if (!d) return 'Older';
    const now = new Date(), day = 864e5;
    const start = new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime();
    const t = new Date(d).getTime();
    if (t >= start) return 'Today';
    if (t >= start - day) return 'Yesterday';
    if (t >= start - 6 * day) return 'Previous 7 days';
    if (t >= start - 29 * day) return 'Previous 30 days';
    return 'Older';
  }

  const groups = $derived.by(() => {
    const out: { label: string; items: ChatSummary[] }[] = [];
    for (const c of chat.chats) {
      const g = groupOf(c.updated_at);
      if (!out.length || out[out.length - 1].label !== g) out.push({ label: g, items: [] });
      out[out.length - 1].items.push(c);
    }
    return out;
  });

  function pick(id: string) { open = false; openChat(id); }
  function fresh() { open = false; newChat(); }

  async function commit(c: ChatSummary) {
    const t = draft.trim();
    editing = null;
    try { await renameChat(c, t); } catch (e) { toast('Could not rename: ' + (e as Error).message, 'err'); }
  }
  async function remove(c: ChatSummary) {
    confirmId = null;
    try { await deleteChat(c); toast('Chat deleted'); } catch (e) { toast('Could not delete: ' + (e as Error).message, 'err'); }
  }
  function focus(node: HTMLInputElement) { node.focus(); node.select(); }
</script>

<div class="scrim" class:show={open} onclick={() => (open = false)} role="presentation"></div>
<aside class="sidebar" class:open>
  <div class="head">
    <span class="brand">Friday</span>
    <span class="label">Chat</span>
  </div>
  <button class="new" onclick={fresh}>
    <Icon name="plus" size={16} stroke={2} /><span>New chat</span><kbd>⌘K</kbd>
  </button>

  <div class="list">
    {#if !chat.chats.length}
      <div class="none">No chats yet — say hi.</div>
    {/if}
    {#each groups as g (g.label)}
      <div class="group label">{g.label}</div>
      {#each g.items as c (c.id)}
        <div class="item" class:active={chat.current?.id === c.id} title={c.folder ? `${c.title}\n${c.folder}` : c.title}>
          {#if editing === c.id}
            <input
              class="rename"
              bind:value={draft}
              use:focus
              onkeydown={(e) => { if (e.key === 'Enter') commit(c); if (e.key === 'Escape') editing = null; }}
              onblur={() => commit(c)}
            />
          {:else if confirmId === c.id}
            <span class="t">Delete this chat?</span>
            <button class="mini danger" onclick={() => remove(c)}>Delete</button>
            <button class="mini" onclick={() => (confirmId = null)}>Keep</button>
          {:else}
            <button class="pick" onclick={() => pick(c.id)}>
              {#if c.folder}<span class="code-ic"><Icon name="code" size={14} /></span>{/if}
              <span class="t">{c.title || 'New chat'}</span>
            </button>
            <span class="acts">
              <button title="Rename" aria-label="Rename" onclick={() => { editing = c.id; draft = c.title; }}><Icon name="edit" size={14} /></button>
              <button title="Delete" aria-label="Delete" onclick={() => (confirmId = c.id)}><Icon name="trash" size={14} /></button>
            </span>
          {/if}
        </div>
      {/each}
    {/each}
  </div>
</aside>

<style>
  .sidebar {
    width: 264px; flex-shrink: 0; height: 100%;
    display: flex; flex-direction: column; gap: 16px;
    padding: 16px 12px; background: var(--surface); border-right: 1px solid var(--line);
  }
  .head { display: flex; justify-content: space-between; align-items: center; padding: 4px 8px; }
  .brand { font-size: 15px; font-weight: 600; }
  .head .label { font-size: 11px; text-transform: none; letter-spacing: 0; color: var(--faint); }
  .new {
    display: flex; align-items: center; gap: 8px; height: 40px; padding: 0 12px;
    border-radius: 10px; border: 1px solid var(--line); background: var(--raised);
    font-size: 14px; font-weight: 500; cursor: pointer; text-align: left;
  }
  .new span { flex: 1; }
  .new:hover { border-color: #3a3a40; }
  kbd { font-family: var(--mono); font-size: 12px; color: var(--faint); }
  .list { flex: 1; overflow-y: auto; display: flex; flex-direction: column; gap: 2px; margin: 0 -4px; padding: 0 4px; }
  .group { padding: 12px 10px 6px; font-size: 11px; color: var(--faint); }
  .none { padding: 12px 10px; color: var(--faint); font-size: 14px; }
  .item {
    position: relative; display: flex; align-items: center; gap: 6px;
    min-height: 36px; padding: 0 6px 0 4px; border-radius: 8px; color: var(--muted);
  }
  .item:hover { background: var(--raised); color: var(--text); }
  .item.active { background: var(--raised); color: var(--text); }
  .pick {
    flex: 1; min-width: 0; display: flex; align-items: center; gap: 8px;
    background: none; border: 0; padding: 8px 6px; cursor: pointer; text-align: left; color: inherit;
  }
  .t { flex: 1; min-width: 0; font-size: 14px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .code-ic { color: var(--accent); display: flex; }
  .acts { display: none; gap: 2px; }
  .item:hover .acts { display: flex; }
  .acts button {
    width: 28px; height: 28px; border-radius: 6px; border: 0; background: transparent; color: var(--muted);
    display: flex; align-items: center; justify-content: center; cursor: pointer;
  }
  .acts button:hover { background: var(--line); color: var(--text); }
  .rename { flex: 1; height: 32px; border-radius: 6px; border: 1px solid var(--accent); background: var(--bg); padding: 0 8px; outline: none; font-size: 14px; }
  .mini { height: 26px; padding: 0 8px; border-radius: 6px; border: 1px solid var(--line); background: var(--bg); font-size: 12px; cursor: pointer; }
  .mini.danger { color: var(--loss); border-color: rgba(255, 107, 94, 0.4); }
  .scrim { display: none; }

  @media (max-width: 1000px) {
    .sidebar {
      position: fixed; top: 0; bottom: 0; left: 0; z-index: 60; width: min(300px, 86vw);
      transform: translateX(-102%); transition: transform 0.2s ease; box-shadow: 0 0 40px rgba(0, 0, 0, 0.6);
    }
    .sidebar.open { transform: none; }
    .scrim { display: block; position: fixed; inset: 0; z-index: 55; background: rgba(0, 0, 0, 0.5); opacity: 0; pointer-events: none; transition: opacity 0.2s; }
    .scrim.show { opacity: 1; pointer-events: auto; }
    .acts { display: flex; }
  }
</style>
