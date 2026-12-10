// Called by TestHLSFocusWorkbench against its own local application and runs.
const assert = require('node:assert/strict');
const fs = require('node:fs/promises');
const { join } = require('node:path');
const { tmpdir } = require('node:os');
const { spawn } = require('node:child_process');
const { once } = require('node:events');
const { setTimeout: delay } = require('node:timers/promises');
const [origin, json] = process.argv.slice(2);
assert.equal(new URL(origin).hostname, '127.0.0.1');
const ids = JSON.parse(json);
const binary = process.env.CHROME_BIN || (process.platform === 'darwin' ? '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome' : 'google-chrome');
async function until(read) {
    for (let i = 0; i<120; i++) { const data = await read(); if (data) return data; await delay(100); }
    throw Error('timed out');
}
(async () => {
    const profile = await fs.mkdtemp(join(tmpdir(), 'hls-focus-ui-'));
    const proc = spawn(binary, ['--headless=new','--disable-gpu','--no-first-run','--disable-background-networking','--remote-debugging-port=0','--user-data-dir='+profile,'about:blank'],{stdio:'ignore'});
    let ws;
    try {
        const port = (await until(() => fs.readFile(join(profile,'DevToolsActivePort'),'utf8').catch(()=>''))).split('\n')[0];
        const tabs = await (await fetch('http://127.0.0.1:'+port+'/json/list')).json();
        ws = new WebSocket(tabs.find(t=>t.type==='page').webSocketDebuggerUrl); await once(ws,'open');
        const pending = new Map(), errors = []; let n=0;
        ws.onmessage = ({data}) => {const m=JSON.parse(data); if(m.id){const p=pending.get(m.id); pending.delete(m.id);m.error?p.reject(m.error):p.resolve(m.result);} else if(m.method==='Runtime.exceptionThrown') errors.push(m.params);};
        const call = (method,params={})=>new Promise((resolve,reject)=>{ pending.set(++n,{resolve,reject}); ws.send(JSON.stringify({id:n,method,params}));});
        const ev = async expression => {const r=await call('Runtime.evaluate',{expression,returnByValue:true,awaitPromise:true}); if(r.exceptionDetails)throw Error(JSON.stringify(r.exceptionDetails));return r.result.value;};
        await call('Runtime.enable');
        await call('Emulation.setDeviceMetricsOverride', {width:1200,height:900,deviceScaleFactor:1,mobile:false});
        await call('Page.navigate',{url:origin+'/diagnostics#'+ids.movie});
        await until(()=>ev("document.getElementById('hls-focus')?.dataset.run === "+JSON.stringify(ids.movie)).catch(()=>false));
        for (const [key,state] of Object.entries({movie:'observed',missing:'problem',frozen:'problem',short:'limited',live:'observed',gone:'problem'})) {
            await ev('selectRun('+JSON.stringify(ids[key])+', false)');
            await until(()=>ev("document.getElementById('hls-focus').dataset.run === "+JSON.stringify(ids[key])));
            assert.deepEqual(await ev("({state:node('hls-focus').dataset.state, visible:node('hls-focus-title').checkVisibility(), next:!!node('hls-focus-next').textContent, raw:node('hls-raw').open, metrics:node('metrics').checkVisibility()})"),{state,visible:true,next:true,raw:false,metrics:false});
            // Optional cropped, synthetic-only snapshots for visual review.
            const screenshotDir=process.env.STREAMANALYZER_HLS_SNAPSHOTS;
            if (screenshotDir && (key==='frozen' || key==='missing')) {
                const clip=await ev(`(() => {const r=node('hls-focus').getBoundingClientRect();
                    return {x:r.x+scrollX,y:r.y+scrollY,width:r.width,height:r.height,scale:1};})()`);
                const png=await call('Page.captureScreenshot',{format:'png',clip,captureBeyondViewport:true});
                await fs.writeFile(join(screenshotDir,key+'.png'),Buffer.from(png.data,'base64'));
            }
            if(key==='missing'){
                assert.match(await ev("node('hls-focus-evidence').textContent"),/2\.00–4\.00/);
                await ev("node('hls-focus-links').querySelector('a').click()");
                await until(()=>ev("node('hls-raw').open && node('findings').checkVisibility()"));
                assert.ok(await ev("node('bundle').href.endsWith('/evidence.zip')"));
            }
        }
        assert.deepEqual(errors,[]); console.log('Chrome: six captured states; detail visibility, next action, evidence link, export and record switching passed.');
    } finally {if(ws)ws.close();if(proc.exitCode===null && proc.signalCode===null){const exit=once(proc,'exit');proc.kill();await exit;}await fs.rm(profile,{recursive:true,force:true,maxRetries:5});}
})().catch(e=>{console.error(e);process.exitCode=1;});
