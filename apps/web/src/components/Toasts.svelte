<script lang="ts">
  import { toasts } from '../lib/toast.svelte';
</script>

<div class="toasts" aria-live="polite">
  {#each toasts as t (t.id)}
    <div class="toast" class:err={t.tone === 'err'} class:ok={t.tone === 'ok'}>{t.text}</div>
  {/each}
</div>

<style>
  .toasts {
    position: fixed; left: 50%; bottom: 24px; transform: translateX(-50%); z-index: 100;
    display: flex; flex-direction: column; gap: 8px; align-items: center; pointer-events: none;
  }
  .toast {
    pointer-events: auto; max-width: min(520px, calc(100vw - 32px));
    padding: 10px 16px; border-radius: 12px; font-size: 14px;
    background: var(--raised); border: 1px solid var(--line); color: var(--text);
    box-shadow: 0 10px 30px rgba(0, 0, 0, 0.5); animation: rise 0.18s ease-out;
  }
  .toast.err { border-color: rgba(255, 107, 94, 0.4); color: var(--loss); }
  .toast.ok { border-color: rgba(91, 214, 138, 0.35); }
  @keyframes rise { from { transform: translateY(8px); opacity: 0; } }
  @media (max-width: 760px) { .toasts { bottom: calc(80px + env(safe-area-inset-bottom, 0px)); } }
</style>
