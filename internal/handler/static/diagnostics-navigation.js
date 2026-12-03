'use strict';

(() => {
    const node = (id) => document.getElementById(id);
    const linkByPath = new Map([
        ['/diagnostics', node('capture-tool-link')],
        ['/diagnostics/onvif', node('onvif-tool-link')],
        ['/diagnostics/review', node('review-tool-link')],
    ]);
    const modeLinks = [...linkByPath.values(), node('import-mode-link')].filter(Boolean);
    const workbenchTab = () => document.querySelector('.workbench-tab[href="/diagnostics"]');
    if (!workbenchTab() || !linkByPath.get('/diagnostics')) return;

    const protocol = node('protocol');
    const durationHint = node('capture-duration-hint');
    const subnav = document.querySelector('.diagnostic-tools');
    const paths = [...linkByPath.keys()];
    let renderedPath = location.pathname;
    let viewMotionRevision = 0;

    function updateView() {
        const path = location.pathname;
        const onvif = path === '/diagnostics/onvif';
        const review = path === '/diagnostics/review';
        node('capture-workbench').hidden = onvif;
        node('onvif-discovery').hidden = !onvif;
        node('capture-panel').hidden = review;
        node('evidence-import-panel').hidden = !review;
        const reviewModes = node('review-modes');
        if (reviewModes) reviewModes.hidden = !review;
        if (durationHint) durationHint.hidden = review;
        node('diagnostics-title').textContent = review ? '离线复盘' : '流媒体排障';
        node('review-description').hidden = !review;
        document.title = (onvif ? 'ONVIF 设备探测' : review ? '离线复盘' : '流媒体排障') + ' · Stream Analyzer';
        if (node('report').hidden && node('stop').hidden) {
            node('result-heading').textContent = review ? '复盘报告' : '采样结果';
        }
        for (const [href, link] of linkByPath) {
            if (!link) continue;
            if (href === path) link.setAttribute('aria-current', 'page');
            else link.removeAttribute('aria-current');
        }
        workbenchTab()?.setAttribute('aria-current', onvif || review ? 'true' : 'page');
        window.dispatchEvent(new Event('diagnostic-tool-change'));
    }

    function outgoingPanel(next, previous) {
        if (next === '/diagnostics/onvif') return node('capture-workbench');
        if (previous === '/diagnostics/onvif') return node('onvif-discovery');
        return next === '/diagnostics/review' ? node('capture-panel') : node('evidence-import-panel');
    }

    function incomingPanel(next, previous) {
        if (next === '/diagnostics/onvif') return node('onvif-discovery');
        if (previous === '/diagnostics/onvif') return node('capture-workbench');
        return next === '/diagnostics/review' ? node('evidence-import-panel') : node('capture-panel');
    }

    function transitionView(path, moveFocus) {
        if (path === renderedPath || !linkByPath.has(path)) return;
        const previous = renderedPath;
        const revision = ++viewMotionRevision;
        const outgoing = outgoingPanel(path, previous);
        const incoming = incomingPanel(path, previous);
        const oldTitle = previous === '/diagnostics/onvif' ? node('onvif-title') : node('diagnostics-title');
        const newTitle = path === '/diagnostics/onvif' ? node('onvif-title') : node('diagnostics-title');
        const targetLink = linkByPath.get(path);
        const targetLinkRect = targetLink.getBoundingClientRect();
        const direction = paths.indexOf(path) > paths.indexOf(previous) ? 1 : -1;
        const elements = [node('capture-workbench'), node('onvif-discovery'), node('capture-panel'), node('evidence-import-panel'), oldTitle, newTitle];
        const before = WorkbenchMotion.capture(elements);
        const config = WorkbenchMotion.timing(360, 240, 'cubic-bezier(.32,.72,0,1)');
        const startOpacity = outgoing && !outgoing.hidden ? Number(getComputedStyle(outgoing).opacity) : 0;
        const exit = outgoing && !outgoing.hidden && !config.reduced
            ? outgoing.animate([
                {opacity: startOpacity, transform: 'translateX(0)'},
                {opacity: 0, transform: `translateX(${-direction * 16}px)`},
            ], {...config, duration: config.duration * .3, fill: 'forwards'}).finished
            : Promise.resolve();

        function commit() {
            if (revision !== viewMotionRevision) return;
            updateView();
            renderedPath = path;
            WorkbenchMotion.movePill(subnav, targetLink);
            WorkbenchMotion.flip(before.filter(({element}) => element !== incoming && element !== newTitle), {
                mobile: 360,
                desktop: 240,
                easing: 'cubic-bezier(.32,.72,0,1)',
                scale: false,
            });
            if (newTitle) {
                if (config.reduced) WorkbenchMotion.fade(newTitle, true, config);
                else WorkbenchMotion.flip([{element: newTitle, rect: targetLinkRect}], {
                    mobile: 360,
                    desktop: 240,
                    easing: 'cubic-bezier(.32,.72,0,1)',
                });
            }
            if (incoming) {
                incoming.animate(config.reduced ? [{opacity: 0}, {opacity: 1}] : [
                    {opacity: 0, transform: `translateX(${direction * 24}px)`},
                    {opacity: 0, transform: `translateX(${direction * 12}px)`, offset: .45},
                    {opacity: 1, transform: 'translateX(0)'},
                ], config);
            }
            if (moveFocus && newTitle) newTitle.focus({preventScroll: true});
        }

        if (config.reduced) commit();
        else Promise.allSettled([exit]).then(commit);
    }

    function switchTo(path, moveFocus = true) {
        if (!linkByPath.has(path) || path === location.pathname && path === renderedPath) return;
        if (path !== location.pathname) history.pushState(null, '', path + location.search + location.hash);
        transitionView(path, moveFocus);
        window.dispatchEvent(new Event('workbench-location-change'));
    }

    for (const link of modeLinks) {
        link.addEventListener('click', (event) => {
            if (event.button !== 0 || event.metaKey || event.ctrlKey || event.altKey || event.shiftKey) return;
            event.preventDefault();
            switchTo(link.pathname);
        });
    }
    window.addEventListener('open-diagnostic-tool', (event) => switchTo(event.detail, false));
    window.addEventListener('popstate', () => transitionView(location.pathname, true));
    window.addEventListener('message', (event) => {
        if (event.source !== window.parent || event.data?.kind !== 'workbench-return-to-capture') return;
        switchTo('/diagnostics', false);
        node('capture-tool-link').focus();
    });
    window.addEventListener('resize', () => WorkbenchMotion.settlePill(subnav, linkByPath.get(renderedPath)));

    const params = new URLSearchParams(location.search);
    if (params.get('protocol') === 'hls' && protocol && protocol.value !== 'hls') {
        protocol.value = 'hls';
        protocol.dispatchEvent(new Event('change'));
    }

    updateView();
    WorkbenchMotion.ensurePill(subnav);
    WorkbenchMotion.settlePill(subnav, linkByPath.get(renderedPath));
})();
