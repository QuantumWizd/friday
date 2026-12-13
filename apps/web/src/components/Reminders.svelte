<script lang="ts">
  // Reminders set by asking Friday arrive over Server-Sent Events.
  import Icon from './Icon.svelte';

  let current = $state<{ id: string; message: string; time: string } | null>(null);
  let es: EventSource | null = null;
  let retry: ReturnType<typeof setTimeout> | undefined;

  function connect() {
    es = new EventSource('/reminders/stream');
    es.onmessage = (e) => {
      try {
        const ev = JSON.parse(e.data);
        if (ev.type === 'reminder') show(ev);
      } catch {}
    };
    es.onerror = () => {
      es?.close();
      retry = setTimeout(connect, 10000);
    };
  }

  function show(ev: { id: string; message: string; time: string }) {
    current = ev;
    if (window.Notification && Notification.permission === 'granted') new Notification('Friday reminder', { body: ev.message });
    setTimeout(() => current?.id === ev.id && dismiss(), 30000);
  }

  function dismiss() {
    if (current) fetch(`/v1/reminders/${current.id}`, { method: 'DELETE' }).catch(() => {});
    current = null;
  }

  $effect(() => {
    // Open the never-ending stream only after load so the tab doesn't look busy.
    const t = setTimeout(connect, 1000);
    return () => { clearTimeout(t); clearTimeout(retry); es?.close(); };
  });
</script>

{#if current}
  <div class="reminder" role="status">
    <Icon name="bell" size={18} />
    <div class="body">
      <div class="msg">{current.message}</div>
      <div class="time">Set for {current.time}</div>
    </div>
    <button class="btn sm" onclick={dismiss}>Dismiss</button>
  </div>
{/if}

<style>
  .reminder {
    position: fixed; top: 16px; right: 16px; z-index: 90; width: min(380px, calc(100vw - 32px));
    display: flex; align-items: center; gap: 12px; padding: 14px 14px 14px 16px;
    border-radius: 14px; background: var(--raised); border: 1px solid rgba(255, 181, 71, 0.4);
    color: var(--accent); box-shadow: 0 14px 40px rgba(0, 0, 0, 0.55);
  }
  .body { flex: 1; min-width: 0; }
  .msg { color: var(--text); font-size: 14px; font-weight: 500; }
  .time { color: var(--muted); font-size: 12px; font-family: var(--mono); }
</style>
