<script lang="ts">
  import Icon from '../../components/Icon.svelte';
  import ChatSidebar from './ChatSidebar.svelte';
  import Message from './Message.svelte';
  import Composer from './Composer.svelte';
  import FolderPicker from './FolderPicker.svelte';
  import TodayStrip from './TodayStrip.svelte';
  import { chat, loadHistory, openChat, newChat, send, stop, note } from './chat.svelte';
  import { toggleMic } from '../../lib/voice.svelte';
  import { greeting } from '../../lib/format';
  import { route, query, navigate, link } from '../../lib/router.svelte';
  import { app } from '../../lib/app.svelte';
  import { onMount, tick } from 'svelte';

  let input = $state('');
  let sidebarOpen = $state(false);
  let pickerOpen = $state(false);
  let threadEl: HTMLDivElement | undefined = $state();
  const hello = greeting();
  const today = new Date().toLocaleDateString('en-IN', { weekday: 'long', day: 'numeric', month: 'short' });

  const empty = $derived(!chat.current && chat.messages.length === 0);
  const folderName = $derived(chat.current?.folder ? chat.current.folder.split('/').filter(Boolean).pop() : '');
  const placeholder = $derived(folderName ? `Tell Friday what to change in ${folderName}…` : empty ? 'Ask Friday anything, or press the mic to talk…' : 'Reply to Friday…');

  function onMic() {
    toggleMic((t) => send(t), (msg) => note(msg));
  }

  // keep the thread pinned to the bottom as messages stream in
  $effect(() => {
    chat.messages.length;
    const last = chat.messages[chat.messages.length - 1];
    last?.text; last?.steps.length; last?.typing;
    tick().then(() => threadEl?.scrollTo({ top: threadEl.scrollHeight }));
  });

  onMount(async () => {
    loadHistory();
    // /?code=1 (from the Developer page) opens the coding-agent folder picker.
    if (query('code') === '1') {
      navigate('/', true);
      pickerOpen = true;
    }
  });

  // react to back/forward between chats
  $effect(() => {
    const id = new URLSearchParams(route.search).get('c');
    if (route.path === '/' || route.path === '/voice') {
      if (id && chat.current?.id !== id && !chat.loadingChat && !chat.busy) openChat(id);
    }
  });
</script>

<svelte:window
  onkeydown={(e) => {
    if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') { e.preventDefault(); newChat(); }
  }}
/>

<ChatSidebar bind:open={sidebarOpen} />

<section class="main">
  <header class="top" class:bare={empty}>
    <button class="icon-btn menu" onclick={() => (sidebarOpen = true)} aria-label="Chats"><Icon name="menu" size={18} /></button>
    <div class="title">
      {#if !empty}
        <span class="t">{chat.current?.title || 'New chat'}</span>
        {#if chat.current?.folder}<span class="sub mono">{chat.current.folder}</span>{/if}
      {/if}
    </div>
    <div class="right">
      {#if !empty}
        <span class="chip static"><span class="dot" class:ok={app.online} class:bad={!app.online}></span>{app.online ? 'Connected' : 'Can’t reach Friday'}</span>
      {/if}
      <button class="icon-btn menu" onclick={newChat} aria-label="New chat"><Icon name="edit" size={17} /></button>
    </div>
  </header>

  {#if empty}
    <div class="home">
      <div class="home-inner">
        <div class="greet">
          <span class="label">{today}</span>
          <h1>{hello}</h1>
          <p class="muted">What should we work on?</p>
        </div>
        <Composer bind:value={input} {placeholder} busy={chat.busy} onsend={send} onstop={stop} onmic={onMic}>
          {#snippet chips()}
            <button class="chip" onclick={() => (pickerOpen = true)}><Icon name="code" size={14} />Code in a folder</button>
            <a class="chip" href="/planner" use:link><Icon name="doc" size={14} />Plan a project</a>
            <a class="chip" href="/stocks" use:link><Icon name="stocks" size={14} />Analyse a stock</a>
          {/snippet}
        </Composer>
        <TodayStrip />
      </div>
    </div>
  {:else}
    <div class="thread" bind:this={threadEl}>
      <div class="thread-inner">
        {#if chat.loadingChat && !chat.messages.length}
          <div class="empty"><span class="spinner"></span></div>
        {/if}
        {#each chat.messages as m (m.key)}
          <Message {m} />
        {/each}
      </div>
    </div>
    <div class="dock">
      <div class="dock-inner">
        {#if chat.current?.folder}
          <div class="mode">
            <Icon name="code" size={14} />
            <span class="mode-t">Coding mode</span>
            <span class="mode-p mono">{chat.current.folder}</span>
            <button class="btn sm" onclick={newChat}>Exit</button>
          </div>
        {/if}
        <Composer
          bind:value={input}
          {placeholder}
          busy={chat.busy}
          accentSend={!chat.current?.folder}
          onsend={send}
          onstop={stop}
          onmic={chat.current?.folder ? undefined : onMic}
        />
        <p class="fine">Friday can make mistakes. Coding chats always ask before running a command.</p>
      </div>
    </div>
  {/if}
</section>

<FolderPicker bind:open={pickerOpen} />

<style>
  .main { flex: 1; min-width: 0; display: flex; flex-direction: column; height: 100%; }
  .top {
    height: 56px; flex-shrink: 0; display: flex; align-items: center; gap: 12px;
    padding: 0 20px 0 24px; border-bottom: 1px solid var(--line);
  }
  .top.bare { border-bottom-color: transparent; }
  .title { flex: 1; min-width: 0; display: flex; align-items: baseline; gap: 12px; }
  .title .t { font-size: 14px; font-weight: 600; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .title .sub { font-size: 12px; color: var(--faint); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .right { display: flex; align-items: center; gap: 8px; }
  .chip.static { cursor: default; font-size: 12px; height: 28px; }
  .chip.static:hover { background: transparent; color: var(--muted); }
  .menu { display: none; border-color: transparent; }

  .home { flex: 1; overflow-y: auto; display: flex; padding: 32px 24px 48px; }
  .home-inner { margin: auto; width: 100%; max-width: 720px; display: flex; flex-direction: column; gap: 36px; }
  .greet { display: flex; flex-direction: column; gap: 10px; }
  h1 { font-size: clamp(34px, 5vw, 44px); font-weight: 700; letter-spacing: -0.035em; line-height: 1.08; }
  .greet p { font-size: 17px; }

  .thread { flex: 1; overflow-y: auto; scroll-behavior: smooth; }
  .thread-inner { max-width: 720px; margin: 0 auto; padding: 32px 24px 24px; display: flex; flex-direction: column; gap: 28px; }
  .dock { flex-shrink: 0; border-top: 1px solid var(--line); background: var(--bg); padding: 14px 24px 16px; }
  .dock-inner { max-width: 720px; margin: 0 auto; display: flex; flex-direction: column; gap: 8px; }
  .fine { text-align: center; font-size: 12px; color: var(--faint); }
  .mode {
    display: flex; align-items: center; gap: 10px; height: 38px; padding: 0 6px 0 12px;
    border-radius: 10px; background: rgba(255, 181, 71, 0.1); color: var(--accent);
  }
  .mode-t { font-size: 13px; font-weight: 500; }
  .mode-p { flex: 1; min-width: 0; font-size: 12px; color: var(--muted); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }

  @media (max-width: 1000px) {
    .menu { display: inline-flex; }
    .top { padding: 0 8px; }
  }
  @media (max-width: 760px) {
    .home { padding: 16px 16px 24px; }
    .home-inner { margin: 0 auto; gap: 24px; }
    .thread-inner { padding: 20px 16px; gap: 22px; }
    .dock { padding: 10px 12px 12px; }
    .fine { display: none; }
    .chip.static { display: none; }
  }
</style>
