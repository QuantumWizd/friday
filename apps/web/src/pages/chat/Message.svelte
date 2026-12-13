<script lang="ts">
  import Icon from '../../components/Icon.svelte';
  import { renderMd } from '../../lib/markdown';
  import { speak, speech } from '../../lib/voice.svelte';
  import { decide, type Msg } from './chat.svelte';

  let { m }: { m: Msg } = $props();
  let copied = $state(false);

  async function copyAll() {
    try {
      await navigator.clipboard.writeText(m.text);
      copied = true;
      setTimeout(() => (copied = false), 1400);
    } catch {}
  }

  // Copy buttons inside rendered code blocks.
  function codeCopy(node: HTMLElement) {
    const onClick = async (e: MouseEvent) => {
      const b = (e.target as HTMLElement).closest('[data-copy-code]') as HTMLButtonElement | null;
      if (!b) return;
      const code = b.closest('.code-block')?.querySelector('code')?.textContent ?? '';
      try {
        await navigator.clipboard.writeText(code);
        b.textContent = 'Copied';
        setTimeout(() => (b.textContent = 'Copy'), 1400);
      } catch {}
    };
    node.addEventListener('click', onClick);
    return { destroy: () => node.removeEventListener('click', onClick) };
  }

  const diffLines = (d: string) =>
    d.split('\n').map((l) => ({ l, c: l.startsWith('+ ') ? 'add' : l.startsWith('- ') ? 'del' : l.startsWith('@@') ? 'hunk' : '' }));

  const speaking = $derived(speech.key === m.key);
</script>

{#if m.role === 'user'}
  <div class="user"><div class="bubble">{m.text}</div></div>
{:else if m.role === 'note'}
  <div class="note">{m.text}</div>
{:else}
  <div class="ai">
    <div class="meta">
      <span class="av">F</span>
      <span class="label">{m.typing ? (m.steps.length ? 'Friday · working' : 'Friday · thinking') : (m.meta ?? 'Friday')}</span>
    </div>

    {#if m.steps.length}
      <div class="steps">
        {#each m.steps as s (s.id)}
          {#if s.kind === 'approval'}
            <div class="step approval">
              <div class="row">
                <span class="st pending"><span></span></span>
                <span class="sum">Run a command</span>
                {#if !s.decided || s.decided === 'sending'}<span class="label tag">Needs approval</span>{/if}
              </div>
              <pre class="cmd">$ {s.command}</pre>
              <div class="btns">
                {#if !s.decided || s.decided === 'sending'}
                  <button class="btn ghost sm" disabled={s.decided === 'sending'} onclick={() => decide(s, false)}>Deny</button>
                  <button class="btn primary sm" disabled={s.decided === 'sending'} onclick={() => decide(s, true)}>Approve &amp; run</button>
                {:else}
                  <span class="decided" class:up={s.decided === 'approved'} class:down={s.decided !== 'approved'}>
                    {s.decided === 'approved' ? '✓ Approved' : s.decided === 'denied' ? '✕ Denied' : s.decided}
                  </span>
                {/if}
              </div>
            </div>
          {:else}
            <details class="step" class:err={s.kind === 'error' || s.ok === false} open={s.kind === 'error' || s.ok === false || !!s.diff}>
              <summary>
                <span class="st" class:done={s.ok} class:bad={s.kind === 'error' || s.ok === false}>
                  {#if s.kind === 'error' || s.ok === false}<Icon name="x" size={10} stroke={3.5} />{:else if s.ok}<Icon name="check" size={10} stroke={3.5} />{:else}<span class="spinner"></span>{/if}
                </span>
                <span class="sum">{s.summary}</span>
              </summary>
              {#if s.diff}
                <pre class="out diff">{#each diffLines(s.diff) as d, i (i)}<span class={d.c}>{d.l}</span>{'\n'}{/each}</pre>
              {:else if s.text}
                <pre class="out">{s.text}</pre>
              {/if}
            </details>
          {/if}
        {/each}
      </div>
    {/if}

    {#if m.text}
      <div class="md" use:codeCopy>{@html renderMd(m.text)}</div>
    {/if}
    {#if m.typing}
      <div class="typing"><span></span><span></span><span></span></div>
    {/if}

    {#if m.text && !m.typing}
      <div class="actions">
        <button class="act" class:on={speaking} onclick={() => speak(m.key, m.text)} title="Read this answer aloud">
          <Icon name={speaking ? 'stop' : 'speak'} size={14} />
          {speaking ? (speech.phase === 'loading' ? 'Loading…' : 'Stop') : 'Speak'}
        </button>
        <button class="act" onclick={copyAll}><Icon name={copied ? 'check' : 'copy'} size={14} />{copied ? 'Copied' : 'Copy'}</button>
      </div>
    {/if}
  </div>
{/if}

<style>
  .user { display: flex; justify-content: flex-end; }
  .bubble {
    max-width: min(520px, 85%); padding: 11px 16px; border-radius: 16px 16px 4px 16px;
    background: var(--raised); border: 1px solid var(--line); white-space: pre-wrap; word-wrap: break-word;
  }
  .note { align-self: center; font-size: 13px; color: var(--muted); font-family: var(--mono); text-align: center; padding: 4px 12px; }
  .ai { display: flex; flex-direction: column; gap: 12px; }
  .meta { display: flex; align-items: center; gap: 10px; }
  .meta .label { font-size: 11px; color: var(--faint); }
  .av {
    width: 24px; height: 24px; border-radius: 6px; background: var(--text); color: var(--bg);
    display: flex; align-items: center; justify-content: center; font-size: 12px; font-weight: 800; flex-shrink: 0;
  }
  .md { line-height: 1.62; overflow-wrap: anywhere; }
  .md :global(p) { margin: 0 0 12px; }
  .md :global(p:last-child) { margin-bottom: 0; }
  .md :global(h1), .md :global(h2), .md :global(h3) { font-size: 17px; font-weight: 600; margin: 18px 0 8px; letter-spacing: -0.01em; }
  .md :global(ul), .md :global(ol) { margin: 0 0 12px; padding-left: 22px; }
  .md :global(li) { margin: 3px 0; }
  .md :global(a) { color: var(--info); }
  .md :global(blockquote) { margin: 0 0 12px; padding: 10px 14px; border-radius: 10px; background: var(--surface); border: 1px solid var(--line); color: var(--muted); }
  .md :global(hr) { border: 0; border-top: 1px solid var(--line); margin: 16px 0; }
  .md :global(code) { font-family: var(--mono); font-size: 0.88em; background: var(--raised); border: 1px solid var(--line); padding: 1px 5px; border-radius: 5px; }
  .md :global(.code-block) { margin: 0 0 12px; border: 1px solid var(--line); border-radius: 12px; overflow: hidden; background: var(--bg); }
  .md :global(.code-head) { display: flex; justify-content: space-between; align-items: center; padding: 6px 8px 6px 14px; background: var(--surface); border-bottom: 1px solid var(--line); font-family: var(--mono); font-size: 12px; color: var(--muted); }
  .md :global(.code-head button) { border: 1px solid var(--line); background: var(--raised); border-radius: 6px; padding: 2px 8px; font-size: 12px; cursor: pointer; }
  .md :global(pre) { margin: 0; padding: 14px; overflow-x: auto; }
  .md :global(pre code) { background: none; border: 0; padding: 0; font-size: 13px; }

  .steps { display: flex; flex-direction: column; border: 1px solid var(--line); border-radius: 12px; background: var(--surface); overflow: hidden; }
  .step { border-top: 1px solid var(--line); }
  .step:first-child { border-top: 0; }
  summary { list-style: none; display: flex; align-items: center; gap: 12px; min-height: 46px; padding: 0 16px; cursor: pointer; }
  summary::-webkit-details-marker { display: none; }
  .row { display: flex; align-items: center; gap: 12px; }
  .st {
    width: 18px; height: 18px; border-radius: 999px; flex-shrink: 0; color: var(--bg);
    display: flex; align-items: center; justify-content: center; border: 2px solid var(--line);
  }
  .st .spinner { width: 10px; height: 10px; border-width: 1.5px; color: var(--muted); }
  .st.done { background: var(--gain); border-color: var(--gain); }
  .st.bad { background: var(--loss); border-color: var(--loss); }
  .st.pending { border-color: var(--accent); }
  .st.pending span { width: 6px; height: 6px; border-radius: 999px; background: var(--accent); }
  .sum { flex: 1; min-width: 0; font-size: 14px; overflow-wrap: anywhere; }
  .step.err .sum { color: var(--loss); }
  .out { margin: 0 16px 14px; padding: 10px 12px; border-radius: 8px; background: var(--bg); border: 1px solid var(--line); font-size: 12.5px; max-height: 320px; overflow: auto; white-space: pre-wrap; }
  .diff :global(.add) { color: var(--gain); }
  .diff :global(.del) { color: var(--loss); }
  .diff :global(.hunk) { color: var(--info); }
  .approval { display: flex; flex-direction: column; gap: 12px; padding: 16px; background: rgba(255, 181, 71, 0.06); }
  .approval .tag { color: var(--accent); font-size: 11px; }
  .cmd { margin: 0; padding: 10px 12px; border-radius: 8px; background: var(--bg); border: 1px solid var(--line); font-size: 13px; white-space: pre-wrap; overflow-wrap: anywhere; }
  .btns { display: flex; justify-content: flex-end; gap: 8px; align-items: center; }
  .decided { font-size: 13px; font-family: var(--mono); }

  .typing { display: flex; gap: 5px; padding: 4px 0; }
  .typing span { width: 7px; height: 7px; border-radius: 999px; background: var(--muted); animation: blink 1.2s infinite; }
  .typing span:nth-child(2) { animation-delay: 0.15s; }
  .typing span:nth-child(3) { animation-delay: 0.3s; }
  @keyframes blink { 0%, 80%, 100% { opacity: 0.25; } 40% { opacity: 1; } }

  .actions { display: flex; gap: 4px; margin-top: -2px; }
  .act {
    display: inline-flex; align-items: center; gap: 6px; height: 32px; padding: 0 10px;
    border-radius: 8px; border: 0; background: transparent; color: var(--muted); font-size: 13px; cursor: pointer;
  }
  .act:hover { background: var(--raised); color: var(--text); }
  .act.on { background: var(--accent-soft); color: var(--accent); font-weight: 500; }
</style>
