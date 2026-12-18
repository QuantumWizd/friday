<script lang="ts">
  import NavRail from './components/NavRail.svelte';
  import Toasts from './components/Toasts.svelte';
  import Reminders from './components/Reminders.svelte';
  import ChatPage from './pages/chat/ChatPage.svelte';
  import StocksPage from './pages/stocks/StocksPage.svelte';
  import PlannerPage from './pages/planner/PlannerPage.svelte';
  import DeveloperPage from './pages/developer/DeveloperPage.svelte';
  import WorldPage from './pages/world/WorldPage.svelte';
  import SkyPage from './pages/sky/SkyPage.svelte';
  import ProposalsPage from './pages/proposals/ProposalsPage.svelte';
  import IntelligencePage from './pages/intelligence/IntelligencePage.svelte';
  import { route, pageOf } from './lib/router.svelte';

  const page = $derived(pageOf(route.path));
  const titles = { chat: 'Friday', stocks: 'Stocks · Friday', planner: 'Planner · Friday', developer: 'Developer · Friday', world: 'World · Friday', sky: 'Sky · Friday', proposals: 'Learning · Friday', intelligence: 'Intelligence · Friday' };
  $effect(() => { document.title = titles[page]; });
</script>

<div class="shell">
  <NavRail {page} />
  <main class="page">
    {#if page === 'chat'}
      <ChatPage />
    {:else if page === 'stocks'}
      <StocksPage />
    {:else if page === 'planner'}
      <PlannerPage />
    {:else if page === 'world'}
      <WorldPage />
    {:else if page === 'sky'}
      <SkyPage />
    {:else if page === 'proposals'}
      <ProposalsPage />
    {:else if page === 'intelligence'}
      <IntelligencePage />
    {:else}
      <DeveloperPage />
    {/if}
  </main>
</div>
<Reminders />
<Toasts />

<style>
  .shell { display: flex; height: 100vh; height: 100dvh; overflow: hidden; }
  .page { flex: 1; min-width: 0; height: 100%; display: flex; overflow: hidden; }
  @media (max-width: 760px) {
    .page { padding-bottom: calc(var(--tabbar) + env(safe-area-inset-bottom, 0px)); }
  }
</style>
