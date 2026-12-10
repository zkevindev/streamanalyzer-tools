'use strict';

// All X coordinates on these plots are actual player-session milliseconds.
// Independent collector request/byte totals are deliberately not overlaid.
function renderHLSPlayback(detail) {
    const report = detail.report;
    const panel = node('hls-playback');
    panel.hidden = report?.manifest.protocol !== 'hls';
    if (panel.hidden) return;
    if (panel.dataset.run !== detail.id) {
        panel.open = false;
        panel.dataset.page = '0';
        panel.dataset.run = detail.id;
        panel.dataset.rendered = '';
    }
    const key = [detail.id,report.player?.revision,report.player?.engine,report.player?.elapsed_ms].join(':');
    panel.ontoggle = () => { if (panel.open) renderHLSPlayback(detail); };
    if (!panel.open || panel.dataset.rendered === key) return;
    panel.dataset.rendered = key;
    const atPage = Number(panel.dataset.page || 0);
    const player = report.player, p = player?.hls_playback, body = node('hls-playback-body');
    body.replaceChildren();
    if (!p) {
        body.append(element('p', player?.engine === 'native-hls' ? '原生 HLS 播放器不提供 hls.js 的分片、估算和直播延时。' : '未采集 hls.js 播放轨迹：旧记录或未启用兼容播放器。'));
        return;
    }
    const loads = p.loads || [], samples = p.samples || [];
    body.append(element('p', `hls.js ${p.library} · ${loads.length} 条已下载媒体请求；不含未完成请求、失败尝试或初始化段。没有条形不代表请求成功。${p.dropped ? '另有 '+p.dropped+' 条超出上限未记录。' : ''}`));
    body.append(element('p', '横轴为播放器启动后的秒数，视角是浏览器到本地播放代理。独立采样不是同一条请求；与卡顿重叠不证明因果。', 'timing-note muted'));
    if (report.player_network) {
        const proxy=element('button','查看代理侧请求与失败记录','secondary');
        proxy.type='button';
        proxy.onclick=()=>{node('hls-raw').open=true;node('player-network-title').scrollIntoView({block:'center'});};
        body.append(proxy);
    }
    const raw=element('details','','report-details');
    const matchNote=element('p','','timing-note');
    matchNote.setAttribute('aria-live','polite');
    function selectRows(indices,label) {
        raw.open=true;
        const rows=raw.querySelectorAll('table:first-of-type tbody tr[data-hls-load]');
        for(const row of rows) row.classList.toggle('hls-picked',indices.includes(Number(row.dataset.hlsLoad)));
        const first=rows[indices[0]];
        matchNote.textContent=label+(first?'':'：没有与此窗口重叠的已完成下载。');
        const target=first || matchNote;
        target.tabIndex=-1;
        target.focus({preventScroll:true});
        target.scrollIntoView({block:'center'});
    }
    function action(el,label,callback) {
        el.setAttribute('tabindex','0');el.setAttribute('role','button');el.setAttribute('aria-label',label);
        el.addEventListener('click',callback);
        el.addEventListener('keydown',e=>{if(e.key==='Enter' || e.key===' '){e.preventDefault();callback();}});
        return el;
    }
    const total = Math.max(1, player.elapsed_ms, ...loads.map(l => Math.max(l.end_ms,l.pipeline?.buffer_end_ms ?? 0)), ...samples.map(s => s.at_ms));
    const stalls = (player.stalls || []).map(s => [s.start_ms-player.start_offset_ms, s.end_ms-player.start_offset_ms]);
    const NS = 'http://www.w3.org/2000/svg';
    function tag(n, attrs, value) {
        const e = document.createElementNS(NS,n);
        for (const [k,v] of Object.entries(attrs)) e.setAttribute(k,String(v));
        if (value != null) e.textContent = value;
        return e;
    }
    const axisX = ms => 130 + 610 * ms / total;
    function canvas(label,h,selectStalls=false) {
        const svg=tag('svg',{viewBox:'0 0 760 '+h,role:'img','aria-label':label,class:'hls-plot'});
        svg.append(tag('title',{},label));
        for (const [a,b] of stalls) {
            const lo=Math.max(0,a), hi=Math.min(total,b);
            if (hi<=lo) continue;
            const band=tag('rect',{x:axisX(lo),y:16,width:Math.max(2,axisX(hi)-axisX(lo)),height:h-35,fill:'#ef5350',opacity:0.14});
            if (selectStalls) action(band,'查看卡顿 '+lo+'–'+hi+' ms 内的下载',()=>{
                const matching=loads.flatMap((l,i)=>l.start_ms<=hi && l.end_ms>=lo?[i]:[]);
                selectRows(matching,'卡顿 '+lo+'–'+hi+' ms：'+matching.length+' 条同时段下载（时间重叠不证明因果）');
            });
            svg.append(band);
        }
        for (let i=0;i<=4;i++) {
            const x=axisX(total*i/4);
            svg.append(tag('line',{x1:x,x2:x,y1:16,y2:h-18,stroke:'currentColor',opacity:0.18}),
                tag('text',{x,y:h-3,'text-anchor':'middle'},(total*i/4000).toFixed(1)+'s'));
        }
        return svg;
    }
    const sb = (s, title) => { s.append(tag('title',{},title));return s; };
    const track = l => l.track === 'audio' ? '独立音频' : '主轨';
    const id = l => `${track(l)} #${l.sn}${l.part == null ? '' : ' P'+l.part}`;
    const value = (v,unit='') => v == null ? '未测' : v.toLocaleString()+unit;
    const rate = l => l.first_ms!=null && l.end_ms>l.first_ms ? Math.round(l.bytes*8000/(l.end_ms-l.first_ms)) : undefined;
    if (loads.length) {
        body.append(element('h4','分片 / LL Part 瀑布'));
        body.append(element('p','橙：等首字节；蓝：收正文；紫：解析；绿：写入缓冲。首字节未测时以灰条表示整个下载。红底：播放器卡顿窗口。流水线可重叠；零毫秒按一个标记显示。点选分片或红色卡顿窗口可定位数值，也可按 Tab 与回车。','timing-note muted'));
        const sorted=loads.slice().sort((a,b)=>a.start_ms-b.start_ms);
        const perPage=18, pages=Math.ceil(sorted.length/perPage), page=Math.min(atPage,pages-1);
        const host=element('div',''), nav=element('div','','tool-row'); body.append(host,nav);
        function drawPage(n) {
            panel.dataset.page = n;
            const rows=sorted.slice(n*perPage,(n+1)*perPage);
            const g=canvas('媒体下载与处理瀑布',rows.length*23+37,true);
            rows.forEach((l,i)=>{
                const y=21+23*i;
                const row=action(tag('g',{}),'查看 '+id(l)+' 的原始数值',()=>selectRows([loads.indexOf(l)],'已定位 '+id(l)+' 的本次下载'));
                row.append(tag('text',{x:2,y:y+5},id(l)));
                g.append(row);
                function bar(a,b,dy,color,label) {
                    if (a==null || b==null || b<a) return;
                    row.append(sb(tag('rect',{x:axisX(a),y:y+dy,width:Math.max(1.5,axisX(b)-axisX(a)),height:5,fill:color}),`${id(l)} · ${label} ${a}–${b} ms`));
                }
                if (l.first_ms == null) bar(l.start_ms,l.end_ms,0,'#6b7280','下载');
                else {bar(l.start_ms,l.first_ms,0,'#d97706','等首字节');bar(l.first_ms,l.end_ms,0,'#147bb9','收正文');}
                const t=l.pipeline;
                if (t) {bar(t.parse_start_ms,t.parse_end_ms,6,'#9861c8','解析');bar(t.buffer_start_ms,t.buffer_end_ms,12,'#14986e','写入缓冲');}
            });
            host.replaceChildren(g); nav.replaceChildren();
            for (const [label,to] of [['上一页',n-1],['下一页',n+1]]) {
                const b=element('button',label,'secondary');b.type='button';b.disabled=to<0 || to>=pages;b.onclick=()=>drawPage(to);nav.append(b);
            }
            nav.append(element('span',`${n+1} / ${pages}`));
        }
        drawPage(page);
    } else body.append(element('p','尚未记录完成的媒体分片或 Part 下载。'));
    const fmtRate = n => Math.round(n/1000).toLocaleString()+' kb/s';
    function pointsChart(label,measure,series,fmt) {
        const all=series.flatMap(s=>s.points);
        if(!all.length) {body.append(element('p',label+'：未测。'));return;}
        const h=118, g=canvas(label,h), max=Math.max(1,...all.map(p=>p[1])), y=v=>91-68*v/max;
        g.append(tag('text',{x:1,y:24},fmt(max)),tag('text',{x:1,y:91},'0 '+measure));
        for(const s of series) for(const [at,v] of s.points) g.append(sb(tag('circle',{cx:axisX(at),cy:y(v),r:3.1,fill:s.color}),`${s.label} · ${at} ms · ${fmt(v)}`));
        body.append(element('h4',label),element('p',series.map(s=>s.legend).join('；')+'。只画实测时间点，不补齐断档。','timing-note muted'),g);
    }
    const series=(label,legend,color,field)=>({label,legend,color,points:samples.filter(s=>s[field]!=null).map(s=>[s.at_ms,s[field]])});
    pointsChart('实际播放档位','级',[series('实际档位','蓝：实际播放（不是请求的档位）','#147bb9','playing_level')],v=>'#'+v);
    pointsChart('带宽估算、声明码率与实测接收速率','kb/s',[
        series('ABR 估算','紫：播放器带宽估算（启动时可能为默认值）','#9861c8','estimate_bps'),
        series('声明码率','绿：实际播放档位的清单 BANDWIDTH','#14986e','variant_bps'),
        {label:'接收速率',legend:'橙：正文载荷字节 ÷ 首字节至完成时间（短请求波动大）',color:'#d97706',points:loads.filter(l=>rate(l)!=null).map(l=>[l.end_ms,rate(l)])}
    ],fmtRate);
    if(samples.some(s=>s.mode==='live')) pointsChart('距直播边缘的当前 / 目标延时','s',[
        series('当前延时','蓝：播放器估算的当前延时','#147bb9','latency_ms'),
        series('目标延时','橙：播放器目标（不是端到端延时）','#d97706','target_ms')],v=>(v/1000).toFixed(2)+'s');
    raw.append(element('summary','查看逐请求与播放器采样数值'), matchNote);
    raw.append(renderTable(['轨道 / 序号','请求档位','下载开始 / 首字节 / 结束 (ms)','解析开始 / 结束 (ms)','写缓冲开始 / 结束 (ms)','字节','正文接收速率'],loads.map(l=>[id(l),l.level,[l.start_ms,l.first_ms,l.end_ms].map(x=>value(x)).join(' / '),[l.pipeline?.parse_start_ms,l.pipeline?.parse_end_ms].map(x=>value(x)).join(' / '),[l.pipeline?.buffer_start_ms,l.pipeline?.buffer_end_ms].map(x=>value(x)).join(' / '),value(l.bytes),rate(l)==null?'未测':fmtRate(rate(l))])));
    Array.from(raw.querySelectorAll('tbody tr')).forEach((row,i)=>{row.dataset.hlsLoad=i;});
    const live=samples.some(s=>s.mode==='live');
    raw.append(renderTable(['时间 (ms)','实际播放档位','档位声明 (bit/s)','ABR 估算 (bit/s)',...(live?['当前 / 目标延时 (ms)']:[])],samples.map(s=>[s.at_ms,value(s.playing_level),value(s.variant_bps),value(s.estimate_bps),...(live?[s.mode==='live'?[s.latency_ms,s.target_ms].map(x=>value(x)).join(' / '):'不适用']:[])])));
    body.append(raw);
}
