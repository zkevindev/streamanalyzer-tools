'use strict';

(() => {
  const STORAGE_KEY = 'streamanalyzer.theme';

  function preferredTheme() {
    try {
      const saved = localStorage.getItem(STORAGE_KEY);
      if (saved === 'dark' || saved === 'light') return saved;
    } catch { /* ignore storage errors */ }
    return window.matchMedia && window.matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light';
  }

  function applyTheme(theme, persist = false) {
    const next = theme === 'dark' ? 'dark' : 'light';
    document.documentElement.dataset.theme = next;
    if (persist) {
      try { localStorage.setItem(STORAGE_KEY, next); } catch { /* ignore */ }
    }
    const btn = document.getElementById('theme-toggle');
    if (btn) {
      btn.setAttribute('aria-pressed', String(next === 'dark'));
      btn.textContent = next === 'dark' ? '浅色工作台' : '暗夜示波器';
    }
    window.dispatchEvent(new CustomEvent('workbench-theme-change', { detail: { theme: next } }));
    if (window.parent !== window) {
      window.parent.postMessage({ kind: 'workbench-theme', theme: next }, '*');
    }
  }

  applyTheme(preferredTheme(), false);

  document.addEventListener('DOMContentLoaded', () => {
    applyTheme(document.documentElement.dataset.theme || preferredTheme(), false);
    const btn = document.getElementById('theme-toggle');
    if (btn) {
      btn.addEventListener('click', () => {
        const current = document.documentElement.dataset.theme === 'dark' ? 'dark' : 'light';
        applyTheme(current === 'dark' ? 'light' : 'dark', true);
      });
    }
  });

  window.addEventListener('storage', (event) => {
    if (event.key === STORAGE_KEY && (event.newValue === 'dark' || event.newValue === 'light')) {
      applyTheme(event.newValue, false);
    }
  });
  window.addEventListener('workbench-board-theme', (event) => {
    if (event.detail === 'dark' || event.detail === 'light') applyTheme(event.detail, true);
  });

  function navigationGroup(pathname) {
    if (pathname === '/') return 0;
    if (pathname.startsWith('/diagnostics') || pathname === '/offline') return 1;
    if (pathname.startsWith('/simulators')) return 2;
    if (pathname === '/history') return 3;
    return 0;
  }

  function prepareCrossDocumentTransition(event) {
    if (!event.viewTransition) return;
    let direction = 'forward';
    try {
      const from = new URL(event.activation.from.url).pathname;
      const to = new URL(event.activation.entry.url).pathname;
      direction = navigationGroup(to) >= navigationGroup(from) ? 'forward' : 'backward';
    } catch {}
    document.documentElement.dataset.navigationDirection = direction;
    event.viewTransition.types?.add(direction);
  }

  window.addEventListener('pageswap', prepareCrossDocumentTransition);
  window.addEventListener('pagereveal', prepareCrossDocumentTransition);
  document.addEventListener('pointerdown', () => { document.documentElement.dataset.input = 'pointer'; }, true);
  document.addEventListener('keydown', () => { document.documentElement.dataset.input = 'keyboard'; }, true);
  document.addEventListener('click', (event) => {
    const link = event.target.closest?.('.home-tool-list a[href]');
    if (!link || event.button !== 0 || event.metaKey || event.ctrlKey || event.altKey || event.shiftKey) return;
    const title = link.querySelector('strong');
    if (title) title.style.viewTransitionName = 'workbench-page-title';
  });

  if (window.parent !== window) {
    const sendLocation = () => {
      window.parent.postMessage({ kind: 'workbench-location', path: window.location.pathname }, '*');
    };
    window.addEventListener('message', (event) => {
      if (event.source !== window.parent) return;
      if (event.data?.kind === 'workbench-location-query') sendLocation();
      if (event.data?.kind === 'workbench-theme' && (event.data.theme === 'dark' || event.data.theme === 'light')) {
        applyTheme(event.data.theme, true);
      }
    });
    window.addEventListener('pageshow', sendLocation);
    window.addEventListener('popstate', sendLocation);
    window.addEventListener('workbench-location-change', sendLocation);
  }
})();
