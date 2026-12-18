// A tiny history-API router. The Go server returns index.html for every page
// path (/, /voice, /stocks, /planner, /developer, /world, /sky, /proposals, /intelligence), and this decides what to show.

export type Page = 'chat' | 'stocks' | 'planner' | 'developer' | 'world' | 'sky' | 'proposals' | 'intelligence';

export const route = $state({ path: location.pathname, search: location.search });

export function pageOf(path: string): Page {
  if (path.startsWith('/stocks')) return 'stocks';
  if (path.startsWith('/planner')) return 'planner';
  if (path.startsWith('/developer')) return 'developer';
  if (path.startsWith('/world')) return 'world';
  if (path.startsWith('/sky')) return 'sky';
  if (path.startsWith('/proposals')) return 'proposals';
  if (path.startsWith('/intelligence')) return 'intelligence';
  return 'chat';
}

export function navigate(to: string, replace = false) {
  if (replace) history.replaceState(null, '', to);
  else history.pushState(null, '', to);
  route.path = location.pathname;
  route.search = location.search;
  if (!replace) window.scrollTo(0, 0);
}

export function query(name: string): string | null {
  return new URLSearchParams(route.search).get(name);
}

addEventListener('popstate', () => {
  route.path = location.pathname;
  route.search = location.search;
});

/** Intercept same-origin <a href="/..."> clicks so pages switch without a reload. */
export function link(node: HTMLAnchorElement) {
  const onClick = (e: MouseEvent) => {
    if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
    const href = node.getAttribute('href');
    if (!href || !href.startsWith('/') || node.target === '_blank') return;
    e.preventDefault();
    navigate(href);
  };
  node.addEventListener('click', onClick);
  return { destroy: () => node.removeEventListener('click', onClick) };
}
