<script lang="ts">
  // A tiny bar chart. `values` oldest → newest; `labels` shown on hover.
  let { values, labels = [], color = 'var(--accent)', height = 36 }: { values: number[]; labels?: string[]; color?: string; height?: number } = $props();
  const max = $derived(Math.max(1, ...values));
  const w = 100 / Math.max(1, values.length);
</script>

{#if values.length}
  <svg viewBox="0 0 100 {height}" preserveAspectRatio="none" style="width:100%;height:{height}px" role="img" aria-label="trend">
    {#each values as v, i}
      <rect x={i * w + w * 0.15} width={w * 0.7} y={height - (v / max) * (height - 2) - 1} height={Math.max(1, (v / max) * (height - 2))} fill={color} rx="1">
        <title>{labels[i] ?? ''} {v}</title>
      </rect>
    {/each}
  </svg>
{:else}
  <div class="faint small">no data yet</div>
{/if}
