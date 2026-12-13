<script lang="ts">
  import Icon from '../../components/Icon.svelte';
  import { mic } from '../../lib/voice.svelte';

  let {
    value = $bindable(''),
    placeholder = 'Ask Friday anything…',
    busy = false,
    disabled = false,
    accentSend = true,
    onsend,
    onstop,
    onmic,
    chips,
  }: {
    value?: string;
    placeholder?: string;
    busy?: boolean;
    disabled?: boolean;
    accentSend?: boolean;
    onsend: (text: string) => void;
    onstop?: () => void;
    onmic?: () => void;
    chips?: import('svelte').Snippet;
  } = $props();

  let ta: HTMLTextAreaElement;

  function autosize() {
    ta.style.height = 'auto';
    ta.style.height = Math.min(ta.scrollHeight, 220) + 'px';
  }
  $effect(() => { value; queueMicrotask(autosize); });

  function submit() {
    if (busy) return onstop?.();
    const t = value.trim();
    if (!t || disabled) return;
    value = '';
    onsend(t);
  }

  export function focus() { ta?.focus(); }
</script>

<div class="composer" class:tall={!!chips}>
  <textarea
    bind:this={ta}
    bind:value
    rows="1"
    placeholder={mic.transcribing ? 'Transcribing…' : mic.recording ? 'Listening… tap the mic to send' : placeholder}
    {disabled}
    onkeydown={(e) => { if (e.key === 'Enter' && !e.shiftKey && !e.isComposing) { e.preventDefault(); submit(); } }}
  ></textarea>
  <div class="bar">
    <div class="chips">{@render chips?.()}</div>
    <div class="btns">
      {#if onmic}
        <button class="icon-btn" class:rec={mic.recording} onclick={onmic} disabled={disabled || mic.transcribing} title={mic.recording ? 'Stop recording and send' : 'Speak your message'} aria-label="Microphone">
          <Icon name={mic.recording ? 'stop' : 'mic'} size={18} />
        </button>
      {/if}
      <button
        class="icon-btn"
        class:accent={accentSend}
        class:light={!accentSend}
        onclick={submit}
        disabled={!busy && (disabled || !value.trim())}
        title={busy ? 'Stop' : 'Send'}
        aria-label={busy ? 'Stop' : 'Send'}
      >
        <Icon name={busy ? 'stop' : 'send'} size={18} stroke={2.2} />
      </button>
    </div>
  </div>
</div>

<style>
  .composer {
    display: flex; flex-direction: column; gap: 8px; padding: 12px 12px 10px 16px;
    border-radius: 16px; background: var(--raised); border: 1px solid var(--line);
  }
  .composer:focus-within { border-color: #3c3c42; }
  .composer.tall { padding-top: 16px; gap: 14px; }
  textarea {
    width: 100%; resize: none; border: 0; outline: none; background: transparent;
    font-size: 15px; line-height: 1.5; max-height: 220px; padding: 2px 0 0;
  }
  textarea:focus-visible { outline: none; }
  .bar { display: flex; align-items: center; justify-content: space-between; gap: 8px; }
  .chips { display: flex; gap: 8px; flex-wrap: wrap; min-width: 0; }
  .btns { display: flex; gap: 8px; flex-shrink: 0; }
  .rec { background: var(--loss-soft); border-color: rgba(255, 107, 94, 0.5); color: var(--loss); animation: pulse 1.2s infinite; }
</style>
