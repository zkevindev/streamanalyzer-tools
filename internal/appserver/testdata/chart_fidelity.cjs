// Real loopback captures are imported offline before this browser loads the workbench.
const {withChrome} = require('./hls_chrome.cjs');
const assert = require('node:assert/strict');
const [origin, json] = process.argv.slice(2);
const ids = JSON.parse(json);
withChrome(origin, async ({call,ev,until,errors})=>{
    await call('Page.navigate',{url:origin+'/diagnostics'});
    await until(()=>ev("typeof selectRun === 'function'").catch(()=>false));
    await ev("window.addEventListener('workbench-chart-change', e=>window.lastChart=e.detail)");
    for(const mode of ['rtsp','mux','separate','ts']){
        await ev('selectRun('+JSON.stringify(ids[mode])+',false)');
        const raw=await (await fetch(origin+'/api/diagnostics/runs/'+ids[mode])).json();
        await until(()=>ev("window.lastChart?.values?.length && currentID==="+JSON.stringify(ids[mode])));
        const graph=await ev('window.lastChart');
        const data=raw.report.throughput.samples;
        assert.equal(graph.values.length,data.length);
        graph.values.forEach((v,i)=>assert.equal(v.media,data[i].media_bytes*8/data[i].duration_ms));
        const known=raw.throughput_split, legend=graph.series.map(s=>s.label);
        const html=await (await fetch(origin+'/api/diagnostics/runs/'+ids[mode]+'/report.html')).text();
        assert.ok(html.includes(known.note));
        const native=await until(()=>ev("node('boardui-throughput-chart')?.textContent || ''"));
        for(const l of legend) assert.ok(native.includes(l),l+': missing React chart legend');
        const cols=await ev("Array.from(node('throughput-samples').querySelectorAll('th'),h=>h.textContent)");
        if(mode==='ts') {assert.equal(legend.length,2);assert.ok(!cols.includes('视频字节'));assert.ok(html.includes('<dd>未拆分</dd>'));}
        if(mode==='mux'||mode==='separate'){
            assert.ok(cols.includes('主分片字节')&&!cols.includes('视频字节'));assert.ok(legend.includes('主分片'));
            assert.equal(legend.includes('独立音频分片'),mode==='separate');
            if(mode==='mux') assert.ok(html.includes('<td>未单独采到</td>'));
        }
        if(mode==='rtsp'){
            const p=raw.report.rtsp_packets, r=raw.report.manifest.observation;
            assert.ok(p.truncated>0);
            const rates = new Map(raw.report.rtsp.tracks.map(t=>[t.id,t.clock_rate]));
            assert.ok([...rates.values()].includes(90000) && [...rates.values()].includes(8000));
            for(const s of p.samples.filter(s=>s.timestamp_delta_ms!=null)) assert.ok(Math.abs(s.timestamp_delta_ms - 1000*s.timestamp_delta/rates.get(s.track_id))<=0.00501);
            const opts=await ev("Array.from(node('rtsp-packet-chart').querySelector('select').options,o=>o.value)");
            assert.ok(opts.length>=2);assert.ok(!await ev("node('rtsp-packet-raw').open"));
            const axisEnd=Math.max(r.elapsed_ms,...p.samples.map(s=>s.arrival_ms),1);
            for(const k of opts){
                await ev("(()=>{let s=node('rtsp-packet-chart').querySelector('select');s.value="+JSON.stringify(k)+";s.dispatchEvent(new Event('change'));})()");
                const dots=await ev("Array.from(node('rtsp-packet-chart').querySelectorAll('circle'),c=>[+c.dataset.packet,+c.getAttribute('cx')])");
                const rows=p.samples.filter(x=>x.track_id+':'+x.ssrc===k&&Number.isFinite(x.timestamp_delta_ms));
                assert.deepEqual(dots.map(d=>d[0]),rows.map(r=>r.index));
                for(let i=0;i<rows.length;i++)assert.ok(Math.abs(dots[i][1]-75-520*rows[i].arrival_ms/axisEnd)<0.0001);
                assert.equal(await ev("node('rtsp-packet-chart').querySelectorAll('polyline,path').length"),0);
                if(dots.length) {
                    await ev("node('rtsp-packet-chart').querySelector('circle').dispatchEvent(new KeyboardEvent('keydown',{key:'Enter',bubbles:true}))");
                    assert.equal(await ev("node('rtsp-packet-raw').open && Number(document.activeElement.dataset.packet)"),dots[0][0]);
                }
            }
            // Explicit boundary cases: one track changes SSRC, first-packet delta
            // unavailable, and two packets several seconds apart. Never draw a bridge.
            const mixed=await ev(`(()=>{
                const mk=(index,ssrc,arrival_ms,dt)=>({index,ssrc,arrival_ms,timestamp_delta_ms:dt,track_id:1,kind:'video',sequence:index});
                const f=renderRTSPDeltaChart([mk(1,0,0,null),mk(2,0,3,0),mk(100,22,8000,null)],9000,()=>{});
                const s=f.querySelector('select'),a=f.querySelectorAll('circle').length;s.value='1:22';s.dispatchEvent(new Event('change'));
                return [s.options.length,a,f.querySelectorAll('circle').length,f.textContent.includes('没有可换算')];})()`);
            assert.deepEqual(mixed,[2,1,0,true]);
        }
        console.log(mode+': app capture, replay, HTML and native chart agree');
    }
    assert.deepEqual(errors,[]);
}).catch(e=>{console.error(e);process.exitCode=1;});
