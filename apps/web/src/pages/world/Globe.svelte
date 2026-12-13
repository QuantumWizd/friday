<script lang="ts" module>
  // Country shapes (Natural Earth 1:110m via world-atlas) → ISO alpha-2.
  import countries from 'i18n-iso-countries';
  import en from 'i18n-iso-countries/langs/en.json';
  countries.registerLocale(en);

  const NO_ID: Record<string, string> = { Kosovo: 'XK', 'N. Cyprus': 'CY', Somaliland: 'SO' };

  export interface Feat { type: string; id?: string; properties: { name: string }; geometry: any; code: string; center: [number, number] }

  export function codeOf(f: { id?: string | number; properties: { name: string } }) {
    if (f.id != null && f.id !== '') return countries.numericToAlpha2(String(f.id).padStart(3, '0')) ?? '';
    return NO_ID[f.properties.name] ?? '';
  }

  /** Rough visual centre: mean of the largest ring's vertices. */
  export function centerOf(geom: any): [number, number] {
    const polys: number[][][][] = geom.type === 'Polygon' ? [geom.coordinates] : geom.coordinates;
    let best: number[][] = [];
    for (const p of polys) if (p[0].length > best.length) best = p[0];
    let lat = 0, lng = 0;
    for (const [x, y] of best) { lng += x; lat += y; }
    return [lat / best.length, lng / best.length];
  }

  export const allNames = () =>
    Object.entries(countries.getNames('en', { select: 'official' }))
      .map(([code, name]) => ({ code, name }))
      .sort((a, b) => a.name.localeCompare(b.name));
  export const nameOf = (code: string) => countries.getName(code, 'en') ?? code;
  export const alpha3to2 = (c3: string) => countries.alpha3ToAlpha2(c3) ?? '';
</script>

<script lang="ts">
  import { onMount } from 'svelte';

  let { selected = '', onselect, capital = null }: {
    selected?: string;
    onselect: (code: string, name: string) => void;
    capital?: { lat: number; lng: number; name: string } | null;
  } = $props();

  let el: HTMLDivElement;
  let g: any = null;
  let feats: Feat[] = [];
  let hover: Feat | null = null;
  let status = $state('Loading the globe…');

  const ACCENT = 'rgba(255,181,71,';

  function paint() {
    if (!g) return;
    g.polygonAltitude((d: Feat) => (d.code && d.code === selected ? 0.05 : d === hover ? 0.018 : 0.006))
      .polygonCapColor((d: Feat) => (d.code && d.code === selected ? ACCENT + '0.72)' : d === hover ? ACCENT + '0.32)' : 'rgba(0,0,0,0)'))
      .polygonSideColor((d: Feat) => (d.code && d.code === selected ? ACCENT + '0.35)' : 'rgba(255,255,255,0.04)'))
      .polygonStrokeColor((d: Feat) => (d.code && d.code === selected ? ACCENT + '1)' : 'rgba(255,255,255,0.28)'));
  }

  export function flyTo(code: string) {
    const f = feats.find((x) => x.code === code);
    if (!g || !f) return false;
    g.controls().autoRotate = false;
    g.pointOfView({ lat: f.center[0], lng: f.center[1], altitude: 1.6 }, 1100);
    return true;
  }

  onMount(() => {
    let alive = true;
    let ro: ResizeObserver | undefined;
    (async () => {
      try {
        const [{ default: Globe }, topoMod, { feature }] = await Promise.all([
          import('globe.gl'),
          import('world-atlas/countries-110m.json'),
          import('topojson-client'),
        ]);
        if (!alive) return;
        const topo: any = (topoMod as any).default ?? topoMod;
        feats = (feature(topo, topo.objects.countries) as any).features
          .filter((f: any) => f.properties.name !== 'Antarctica')
          .map((f: any) => ({ ...f, code: codeOf(f), center: centerOf(f.geometry) }));

        g = new (Globe as any)(el, { animateIn: true })
          .backgroundImageUrl('/globe/night-sky.png')
          .globeImageUrl('/globe/earth-blue-marble.jpg')
          .bumpImageUrl('/globe/earth-topology.png')
          .showAtmosphere(true)
          .atmosphereColor('#7AB8FF')
          .atmosphereAltitude(0.18)
          .polygonsData(feats)
          .polygonsTransitionDuration(250)
          .polygonLabel((d: Feat) => `<div class="glabel">${d.properties.name}</div>`)
          .onPolygonHover((d: Feat | null) => {
            hover = d;
            el.style.cursor = d?.code ? 'pointer' : 'grab';
            paint();
          })
          .onPolygonClick((d: Feat) => {
            if (!d.code) return;
            g.controls().autoRotate = false;
            g.pointOfView({ lat: d.center[0], lng: d.center[1], altitude: 1.6 }, 900);
            onselect(d.code, d.properties.name);
          })
          .htmlElementsData([])
          .htmlElement((d: any) => {
            const m = document.createElement('div');
            m.className = 'gcap';
            m.innerHTML = `<i></i><span>${d.name}</span>`;
            return m;
          })
          .width(el.clientWidth)
          .height(el.clientHeight);
        const c = g.controls();
        c.autoRotate = !selected;
        c.autoRotateSpeed = 0.35;
        c.enableDamping = true;
        g.pointOfView({ lat: 20, lng: 78, altitude: 2.3 });
        paint();
        status = '';
        if (selected) flyTo(selected);
        ro = new ResizeObserver(() => g && g.width(el.clientWidth).height(el.clientHeight));
        ro.observe(el);
      } catch (e) {
        status = 'Could not start the 3D globe: ' + (e as Error).message;
      }
    })();
    return () => {
      alive = false;
      ro?.disconnect();
      try { g?._destructor?.(); } catch {}
      g = null;
    };
  });

  // Re-colour and fly when the selection changes (map click or search).
  $effect(() => {
    const code = selected;
    if (!g) return;
    paint();
    if (code) flyTo(code);
    else g.controls().autoRotate = true;
  });
  $effect(() => {
    const cap = capital;
    g?.htmlElementsData(cap && (cap.lat || cap.lng) ? [cap] : []);
  });
</script>

<div class="globe" bind:this={el}>
  {#if status}<div class="gstatus">{#if !status.startsWith('Could')}<span class="spinner"></span>{/if}{status}</div>{/if}
</div>

<style>
  .globe { position: absolute; inset: 0; overflow: hidden; background: #050507; cursor: grab; }
  .gstatus { position: absolute; inset: 0; display: flex; align-items: center; justify-content: center; gap: 12px; color: var(--muted); font-size: 14px; }
  .globe :global(.glabel) { padding: 4px 8px; border-radius: 6px; background: rgba(20, 20, 22, 0.92); border: 1px solid var(--line); color: var(--text); font: 500 12px var(--sans, system-ui); }
  .globe :global(.gcap) { display: flex; align-items: center; gap: 6px; transform: translate(-6px, -6px); pointer-events: none; font: 600 11px var(--sans, system-ui); color: #fff; text-shadow: 0 1px 3px #000; }
  .globe :global(.gcap i) { width: 10px; height: 10px; border-radius: 50%; background: var(--accent); box-shadow: 0 0 0 4px rgba(255, 181, 71, 0.3); }
</style>
