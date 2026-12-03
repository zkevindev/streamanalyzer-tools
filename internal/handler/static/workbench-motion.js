'use strict';

(() => {
  const reducedQuery = window.matchMedia('(prefers-reduced-motion: reduce)');
  const mobileQuery = window.matchMedia('(max-width: 48rem)');
  let lastKeyboardInput = 0;

  window.addEventListener('keydown', (event) => {
    if (!event.metaKey && !event.ctrlKey && !event.altKey) lastKeyboardInput = Date.now();
  }, true);

  function reduced() {
    return reducedQuery.matches;
  }

  function timing(mobile = 300, desktop = 200, easing = 'ease-in-out') {
    const keyboard = Date.now() - lastKeyboardInput < 600;
    return {
      duration: reduced() ? 150 : mobileQuery.matches ? mobile : keyboard ? Math.round(desktop * 0.7) : desktop,
      easing: reduced() ? 'linear' : easing,
      reduced: reduced(),
    };
  }

  function capture(elements) {
    const unique = [...new Set(elements.filter(Boolean))];
    const before = unique.map((element) => ({ element, rect: element.getBoundingClientRect() }));
    for (const element of unique) {
      for (const animation of element.getAnimations()) animation.cancel();
    }
    return before;
  }

  function flip(before, options = {}) {
    const config = timing(options.mobile, options.desktop, options.easing);
    const stagger = config.reduced ? 0 : (options.stagger || 0);
    const animations = [];
    before.forEach(({ element, rect: previous }, index) => {
      if (!element.isConnected) return;
      const next = element.getBoundingClientRect();
      if (!next.width || !next.height) return;
      if (config.reduced) {
        animations.push(element.animate([{ opacity: 0.72 }, { opacity: 1 }], config));
        return;
      }
      const dx = previous.left - next.left;
      const dy = previous.top - next.top;
      const sx = options.scale === false || !previous.width ? 1 : previous.width / next.width;
      const sy = options.scale === false || !previous.height ? 1 : previous.height / next.height;
      if (Math.abs(dx) < 0.5 && Math.abs(dy) < 0.5 && Math.abs(sx - 1) < 0.002 && Math.abs(sy - 1) < 0.002) return;
      const transform = `translate(${dx}px, ${dy}px) scale(${sx}, ${sy})`;
      animations.push(element.animate([
        { transform, transformOrigin: 'top left' },
        { transform: 'translate(0, 0) scale(1, 1)', transformOrigin: 'top left' },
      ], {
        ...config,
        delay: Math.min(index * stagger, 150),
        fill: 'none',
      }));
    });
    return animations;
  }

  function reflow(elements, mutate, options = {}) {
    const before = capture(elements);
    mutate();
    return flip(before, options);
  }

  function fade(element, entering = true, options = {}) {
    if (!element) return null;
    const config = timing(options.mobile, options.desktop, options.easing);
    const keyframes = entering ? [{ opacity: 0 }, { opacity: 1 }] : [{ opacity: 1 }, { opacity: 0 }];
    return element.animate(keyframes, config);
  }

  function scrollOptions(block = 'nearest') {
    return { behavior: reduced() ? 'auto' : 'smooth', block };
  }

  function placePill(container, pill, target) {
    if (!target?.isConnected || !target.getClientRects().length) {
      pill.hidden = true;
      return;
    }
    const host = container.getBoundingClientRect();
    const rect = target.getBoundingClientRect();
    pill.hidden = false;
    pill.style.left = `${rect.left - host.left + container.scrollLeft}px`;
    pill.style.top = `${rect.top - host.top + container.scrollTop}px`;
    pill.style.width = `${rect.width}px`;
    pill.style.height = `${rect.height}px`;
    pill.style.transform = 'none';
  }

  function ensurePill(container, className = '') {
    let pill = container.querySelector(':scope > .workbench-motion-pill');
    if (!pill) {
      pill = document.createElement('span');
      pill.className = `workbench-motion-pill ${className}`.trim();
      pill.setAttribute('aria-hidden', 'true');
      container.prepend(pill);
    }
    container.classList.add('workbench-motion-pill-host');
    return pill;
  }

  function movePill(container, target, options = {}) {
    if (!target) return null;
    const pill = ensurePill(container, options.className);
    const previous = pill.getBoundingClientRect();
    for (const animation of pill.getAnimations()) animation.cancel();
    const next = target.getBoundingClientRect();
    if (!previous.width || pill.hidden || options.animate === false) {
      placePill(container, pill, target);
      return null;
    }
    const config = timing(options.mobile || 420, options.desktop || 280, options.easing || 'cubic-bezier(.32,.72,0,1)');
    if (config.reduced) {
      placePill(container, pill, target);
      return fade(pill, true, config);
    }
    pill.style.left = `${previous.left - container.getBoundingClientRect().left + container.scrollLeft}px`;
    pill.style.top = `${previous.top - container.getBoundingClientRect().top + container.scrollTop}px`;
    pill.style.width = `${previous.width}px`;
    pill.style.height = `${previous.height}px`;
    const host = container.getBoundingClientRect();
    const dx = next.left - host.left + container.scrollLeft - parseFloat(pill.style.left);
    const dy = next.top - host.top + container.scrollTop - parseFloat(pill.style.top);
    const sx = next.width / previous.width;
    const sy = next.height / previous.height;
    const animation = pill.animate([
      { transform: 'translate(0, 0) scale(1, 1)', transformOrigin: 'top left' },
      { transform: `translate(${dx * 0.52}px, ${dy * 0.52}px) scale(${1 + (sx - 1) * 0.58}, ${1 + (sy - 1) * 0.85})`, transformOrigin: 'top left', offset: 0.52 },
      { transform: `translate(${dx}px, ${dy}px) scale(${sx}, ${sy})`, transformOrigin: 'top left' },
    ], config);
    animation.finished.then(() => placePill(container, pill, target)).catch(() => {});
    return animation;
  }

  function settlePill(container, target) {
    const pill = container?.querySelector(':scope > .workbench-motion-pill');
    if (!pill) return;
    for (const animation of pill.getAnimations()) animation.cancel();
    placePill(container, pill, target);
  }

  const detailStates = new WeakMap();
  const detailSkip = new WeakSet();

  function detailContent(details) {
    return [...details.children].filter((element) => element.tagName !== 'SUMMARY');
  }

  function detailContext(details) {
    const elements = new Set([details, ...detailContent(details)]);
    let parent = details.parentElement;
    for (let level = 0; parent && level < 3; level++, parent = parent.parentElement) {
      for (const element of parent.children) elements.add(element);
      if (elements.size > 80) break;
    }
    return [...elements].slice(0, 100);
  }

  function settleDetails(details, before, opening) {
    flip(before, {mobile: 300, desktop: 200, scale: false});
    const config = timing(300, 200);
    for (const element of detailContent(details)) {
      if (!element.getClientRects().length) continue;
      const opacity = Number(getComputedStyle(element).opacity);
      element.animate(config.reduced ? [{opacity}, {opacity: 1}] : [
        {opacity: opening ? 0 : opacity, transform: opening ? 'translateY(-8px)' : 'translateY(0)'},
        {opacity: opening ? 0 : opacity, transform: 'translateY(0)', offset: .45},
        {opacity: 1, transform: 'translateY(0)'},
      ], config);
    }
    const state = detailStates.get(details);
    if (state) state.pending = false;
  }

  function toggleDetails(details, force) {
    const previous = detailStates.get(details);
    const open = typeof force === 'boolean' ? force : previous?.pending ? !previous.target : !details.open;
    const revision = (previous?.revision || 0) + 1;
    const state = {revision, pending: true, target: open};
    detailStates.set(details, state);
    const before = capture(detailContext(details));
    const config = timing(300, 200);
    if (open) {
      detailSkip.add(details);
      if (!details.open) details.open = true;
      setTimeout(() => detailSkip.delete(details), 0);
      settleDetails(details, before, true);
      return;
    }
    const content = detailContent(details).filter((element) => element.getClientRects().length);
    if (config.reduced || !content.length) {
      detailSkip.add(details);
      details.open = false;
      setTimeout(() => detailSkip.delete(details), 0);
      settleDetails(details, before, false);
      return;
    }
    const exits = content.map((element) => {
      const opacity = Number(getComputedStyle(element).opacity);
      return element.animate([{opacity}, {opacity: 0}], {
        ...config,
        duration: config.duration * .3,
        fill: 'forwards',
      }).finished;
    });
    Promise.allSettled(exits).then(() => {
      if (detailStates.get(details)?.revision !== revision) return;
      detailSkip.add(details);
      details.open = false;
      setTimeout(() => detailSkip.delete(details), 0);
      settleDetails(details, before, false);
    });
  }

  document.addEventListener('click', (event) => {
    if (event.button !== 0 || event.metaKey || event.ctrlKey || event.altKey || event.shiftKey) return;
    const summary = event.target.closest?.('summary');
    const details = summary?.parentElement;
    if (!summary || details?.tagName !== 'DETAILS' || summary !== details.querySelector(':scope > summary')) return;
    event.preventDefault();
    toggleDetails(details);
  });

  document.addEventListener('keydown', (event) => {
    if (event.key !== 'Enter' && event.key !== ' ') return;
    const summary = event.target.closest?.('summary');
    const details = summary?.parentElement;
    if (!summary || details?.tagName !== 'DETAILS' || summary !== details.querySelector(':scope > summary')) return;
    event.preventDefault();
    toggleDetails(details);
  });

  document.addEventListener('beforetoggle', (event) => {
    const details = event.target;
    if (details?.tagName !== 'DETAILS' || detailSkip.has(details)) return;
    const before = capture(detailContext(details));
    const opening = event.newState ? event.newState === 'open' : !details.open;
    requestAnimationFrame(() => settleDetails(details, before, opening));
  }, true);

  window.WorkbenchMotion = Object.freeze({
    capture,
    ensurePill,
    fade,
    flip,
    movePill,
    reduced,
    reflow,
    scrollOptions,
    settlePill,
    timing,
    toggleDetails,
  });
})();
