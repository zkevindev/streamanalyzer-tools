// Real application entry, native browser media and the bundled simulator's H.264/AAC.
const {withChrome} = require('./hls_chrome.cjs');
const assert = require('node:assert/strict');
const [origin]=process.argv.slice(2);
async function post(path,body,type='application/json') {
    const r=await fetch(origin+path,{method:'POST',headers:{Origin:origin,'Content-Type':type},body:type==='application/json'?JSON.stringify(body):body});
    assert.ok(r.ok, r.status+' '+path+' '+(!r.ok?await r.text():'')); return r.json();
}
withChrome(origin, async ({call,ev,until,errors,delay}) => {
    for (const mode of ['delay','ll','abr']) {
        const fixture=await post('/api/simulators/hls/start',mode==='delay'?{mode,segment:4,delay_ms:2800}:{mode});
        try {
            await call('Page.navigate',{url:origin+'/diagnostics?hls_simulator='+fixture.id+'&hls_ll=1&hls_abr=1'});
            await until(()=>ev('typeof Hls !== "undefined" && typeof node === "function" && node("url").value.includes('+JSON.stringify(fixture.id)+')').catch(()=>false));
            assert.equal(await ev('Hls.version'),'1.7.5');
            await ev(`node('seconds').value='12';node('auto-investigate').checked=false;node('sample').requestSubmit();`);
            const id=await until(()=>ev("node('player-preview').dataset.runId").catch(()=>false));
            if (mode==='abr') {
                await until(()=>ev("!node('hls-quality').hidden && activePlayer?.collector.hlsPlayer.currentLevel>=0").catch(()=>false));
                await ev("const q=node('hls-quality-select');q.value=String(1-activePlayer.collector.hlsPlayer.currentLevel);q.dispatchEvent(new Event('change'));");
            }
            let delayed;
            if (mode==='ll') {
                await until(()=>ev("activePlayer?.collector.hlsEvidence?.loads?.some(l=>l.part!=null)").catch(()=>false));
                delayed=(await post('/api/simulators/hls/part-delay',{delay_ms:1250})).low_latency.fault;
            }
            const path='/api/diagnostics/runs/'+id;
            let last;
            const report=await until(async()=>{last=await (await fetch(origin+path)).json();return last.report?.player?.state==='complete' && last.report;}).catch(err=>{throw Error(mode+': '+JSON.stringify({status:last?.status,player:last?.report?.player?.state,rev:last?.report?.player?.revision})+' '+err);});
            const p=report.player.hls_playback;
            assert.ok(p && p.loads.length>0 && p.samples.length>0,mode+' missing player timeline');
            assert.ok(p.loads.some(l=>l.bytes>0 && l.first_ms!=null && l.pipeline?.buffer_end_ms>=l.start_ms),mode+' no buffered media');
            assert.ok(p.samples.some(s=>s.estimate_bps>0));
            if(mode==='delay') {
                assert.ok(p.samples.every(s=>s.mode==='vod' && s.latency_ms==null && s.target_ms==null));
                assert.ok(p.loads.every(l=>l.part==null));
            } else {
                assert.ok(p.samples.some(s=>s.mode==='live' && s.latency_ms>0 && s.target_ms>0),mode+' no measured live edge');
                if(mode==='ll') assert.ok(p.loads.some(l=>l.sn===delayed.sequence && l.part===delayed.part && l.first_ms-l.start_ms>=600),'missing delayed part');
                if(mode==='abr') assert.ok(p.samples.some(s=>s.playing_level!=null && s.variant_bps>0) && new Set(report.player.events.filter(e=>e.kind==='level_switch').map(e=>e.level)).size>=2,'missing actual ABR transition');
            }
            await ev('selectRun('+JSON.stringify(id)+',false)');
            await until(()=>ev("!node('hls-playback').hidden"));
            assert.ok(!await ev("node('hls-raw').open || node('hls-playback').open"));
            await ev("node('hls-playback').open=true");
            await until(()=>ev("node('hls-playback-body').querySelectorAll('svg').length>=3"));
            const marker="node('hls-playback-body').querySelector('svg g[role=button]')";
            await ev(marker+".dispatchEvent(new KeyboardEvent('keydown',{key:'Enter',bubbles:true}))");
            assert.ok(await ev("document.activeElement.matches('tr.hls-picked[data-hls-load]') && node('hls-playback-body').querySelector('details').open"));
            assert.equal(await ev("node('hls-playback-body').textContent.includes('距直播边缘的当前 / 目标延时')"),mode!=='delay');
            assert.ok(await ev("node('hls-focus-title').checkVisibility() && node('hls-playback-body').querySelector('svg').checkVisibility()"));
            const html=await (await fetch(origin+path+'/report.html')).text();
            assert.match(html,/hls\.js 1\.7\.5/);
            const zip=await (await fetch(origin+path+'/evidence.zip')).arrayBuffer();
            const replay=await post('/api/diagnostics/import',zip,'application/zip');
            const round=await until(async()=>{const x=await (await fetch(origin+'/api/diagnostics/runs/'+replay.id)).json();return x.report?.player?.hls_playback;});
            assert.deepEqual(round,p);
            assert.doesNotMatch(JSON.stringify(p),/https?:|token|\.m3u8|\.m4s|\/api\//i);
            console.log(mode+': '+p.loads.length+' requests, '+p.samples.length+' samples, archive equal, focus and chart verified');
        } finally {await post('/api/simulators/hls/stop',{});}
    }
    assert.deepEqual(errors,[]);
}).catch(e=>{console.error(e);process.exitCode=1;});
