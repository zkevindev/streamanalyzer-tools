'use strict';

function renderRTSPDeltaChart(samples, elapsedMS, choosePacket) {
    const groups = new Map();
    for (const packet of samples) {
        const key = packet.track_id + ':' + packet.ssrc;
        if (!groups.has(key)) groups.set(key, []);
        groups.get(key).push(packet);
    }
    if (!groups.size) return null;
    const figure = element('figure', '', 'player-buffer-chart');
    const caption = element('figcaption', 'RTP 媒体时间戳步进 · 按接收时间定位报文');
    const label = element('label', '轨道 / SSRC ');
    const selector = document.createElement('select');
    for (const [key, rows] of groups) {
        const p = rows[0];
        selector.add(new Option('#' + p.track_id + ' · ' + (rtspKindLabels[p.kind] || '其他') + ' / ' + hexLabel(p.ssrc, 8), key));
    }
    label.append(selector);
    const summary = element('p', '', 'timing-note muted');
    const plot = element('div', '');
    figure.append(caption, label, summary, plot);
    const svgEl = (name, attrs, value) => {
        const part = document.createElementNS('http://www.w3.org/2000/svg', name);
        for (const [k, v] of Object.entries(attrs)) part.setAttribute(k, v);
        if (value != null) part.textContent = value;
        return part;
    };
    // Retain the same time scale when switching between tracks, SSRCs and filters.
    const maxX = Math.max(1, elapsedMS);
    function draw() {
        const rows = groups.get(selector.value);
        const points = rows.filter(p => Number.isFinite(p.timestamp_delta_ms) && Number.isFinite(p.arrival_ms));
        const arrivals = rows.map(p => p.arrival_ms).filter(Number.isFinite);
        const extent = arrivals.length ? Math.min(...arrivals) + '–' + Math.max(...arrivals) + ' ms' : '未记录';
        summary.textContent = `本组保留 ${rows.length} 条，已测 ΔTS ${points.length} 条；保留样本的到达范围 ${extent}。不连线、不填补空白。选择数据点可定位报文。`;
        plot.replaceChildren();
        if (!points.length) {
            plot.append(element('p', '本组没有可换算的媒体时间戳差。首包、缺少基线或时钟频率时不作零值绘制。'));
            return;
        }
        const minY = Math.min(0, ...points.map(p => p.timestamp_delta_ms));
        const maxY = Math.max(1, ...points.map(p => p.timestamp_delta_ms));
        const x = ms => 75 + 520 * ms / maxX;
        const y = ms => 104 - 84 * (ms - minY) / (maxY - minY);
        const svg = svgEl('svg', {viewBox: '0 0 640 145', role: 'group', 'aria-label':'RTP 媒体时间戳差散点，横轴为采集到达偏移'});
        for (const tick of [minY, (minY+maxY)/2, maxY]) {
            svg.append(svgEl('line', {x1:75, x2:595, y1:y(tick), y2:y(tick), class:'grid'}),
                svgEl('text', {x:70, y:y(tick)+4, 'text-anchor':'end'}, Number(tick.toFixed(2))+' ms'));
        }
        for (const tick of [0,maxX/2,maxX]) {
            svg.append(svgEl('text', {x:x(tick), y:123, 'text-anchor':'middle'}, Number(tick.toFixed(1))+' ms'));
        }
        svg.append(svgEl('text', {x:335,y:140,'text-anchor':'middle'}, '采集开始后的到达偏移'));
        for (const p of points) {
            const text = `报文 #${p.index} · Seq=${p.sequence} · 到达 ${p.arrival_ms} ms · ΔTS ${p.timestamp_delta_ms} ms` +
                (p.anomaly ? ' · '+(rtspAnomalyLabels[p.anomaly] || p.anomaly) : '');
            const color = p.anomaly ? 'var(--danger-dot, #c75125)' : 'var(--accent, #277aa7)';
            const dot = svgEl('circle', {cx:x(p.arrival_ms), cy:y(p.timestamp_delta_ms), r:p.anomaly?4.5:3, fill:color,
                'data-packet':p.index, tabindex:'0', role:'button', 'aria-label':text});
            dot.append(svgEl('title', {}, text));
            dot.addEventListener('click', () => choosePacket(p.index));
            dot.addEventListener('keydown', e => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); choosePacket(p.index); } });
            svg.append(dot);
        }
        plot.append(svg);
    }
    selector.addEventListener('change', draw);
    draw();
    return figure;
}
