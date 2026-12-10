const {withChrome} = require('./hls_chrome.cjs');
const assert = require('node:assert/strict');
const fs = require('node:fs/promises');
const {join} = require('node:path');
const [origin,json]=process.argv.slice(2), ids=JSON.parse(json);
withChrome(origin, async ({call,ev,errors,until}) => {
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
}).catch(e=>{console.error(e);process.exitCode=1;});
