<script lang="ts">
  import Icon from './Icon.svelte';
  import { link, type Page } from '../lib/router.svelte';
  import { app } from '../lib/app.svelte';

  let { page }: { page: Page } = $props();
  const items: { id: Page; href: string; icon: string; label: string }[] = [
    { id: 'chat', href: '/', icon: 'chat', label: 'Chat' },
    { id: 'stocks', href: '/stocks', icon: 'stocks', label: 'Stocks' },
    { id: 'planner', href: '/planner', icon: 'planner', label: 'Planner' },
    { id: 'developer', href: '/developer', icon: 'code', label: 'Developer' },
    { id: 'world', href: '/world', icon: 'globe', label: 'World' },
    { id: 'sky', href: '/sky', icon: 'sky', label: 'Sky' },
    { id: 'proposals', href: '/proposals', icon: 'bulb', label: 'Learning' },
    { id: 'intelligence', href: '/intelligence', icon: 'brain', label: 'Intelligence' },
  ];
</script>

<nav class="rail" aria-label="Friday">
  <a class="logo" href="/" use:link aria-label="Friday home">F</a>
  {#each items as it (it.id)}
    <a class="item" class:on={page === it.id} href={it.href} use:link title={it.label} aria-label={it.label} aria-current={page === it.id ? 'page' : undefined}>
      <Icon name={it.icon} size={20} />
    </a>
  {/each}
  <div class="grow"></div>
  <span class="conn" title={app.online ? 'Connected to Friday' : 'Can’t reach Friday'}><span class="dot" class:ok={app.online} class:bad={!app.online}></span></span>
</nav>

<nav class="tabbar" aria-label="Friday">
  {#each items as it (it.id)}
    <a class="tab" class:on={page === it.id} href={it.href} use:link aria-current={page === it.id ? 'page' : undefined}>
      <Icon name={it.icon} size={22} />
      <span>{it.label}</span>
    </a>
  {/each}
</nav>

<style>
  .rail {
    width: var(--rail); flex-shrink: 0; height: 100%;
    display: flex; flex-direction: column; align-items: center; gap: 6px;
    padding: 16px 0; background: var(--surface); border-right: 1px solid var(--line);
  }
  .logo {
    width: 32px; height: 32px; border-radius: 8px; margin-bottom: 16px;
    background: var(--text); color: var(--bg); text-decoration: none;
    display: flex; align-items: center; justify-content: center; font-weight: 800; font-size: 15px;
  }
  .item {
    width: 44px; height: 44px; border-radius: 10px; color: var(--muted);
    display: flex; align-items: center; justify-content: center;
  }
  .item:hover { color: var(--text); background: var(--raised); }
  .item.on { color: var(--accent); background: var(--raised); }
  .grow { flex: 1; }
  .conn { width: 44px; height: 44px; display: flex; align-items: center; justify-content: center; }
  .tabbar { display: none; }

  @media (max-width: 760px) {
    .rail { display: none; }
    .tabbar {
      position: fixed; left: 0; right: 0; bottom: 0; z-index: 40;
      display: flex; justify-content: space-around;
      padding: 6px 8px calc(6px + env(safe-area-inset-bottom, 0px));
      background: var(--surface); border-top: 1px solid var(--line);
    }
    .tab {
      flex: 1; max-width: 96px; min-height: 48px;
      display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 3px;
      color: var(--muted); text-decoration: none; font-size: 11px; font-weight: 500;
    }
    .tab.on { color: var(--accent); font-weight: 600; }
  }
  @media (max-width: 420px) {
    .tabbar { padding-left: 2px; padding-right: 2px; }
    .tab { min-width: 0; font-size: 10px; }
  }
</style>
