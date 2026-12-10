// Exercise restored local captures in the running UI and standalone HTML export.
const assert = require('node:assert/strict');
const {withChrome} = require('./hls_chrome.cjs');
const [origin, json] = process.argv.slice(2);
withChrome(origin, async ({call,ev,until,errors})=>{
    await call('Page.navigate',{url:origin+'/diagnostics'});
    await until(()=>ev("typeof selectRun === 'function'").catch(()=>false));
    const checked=[];
    for(const id of JSON.parse(json)) {
        const raw=await (await fetch(origin+'/api/diagnostics/runs/'+id)).json();
        const f=raw.primary_focus, ref=f.finding_ids[0];
        await ev('selectRun('+JSON.stringify(id)+',false)');
        await until(()=>ev("node('primary-focus').dataset.run==="+JSON.stringify(id)));
        assert.ok(await ev("!node('primary-focus').hidden && node('hls-focus').hidden && !node('other-rules').open"));
        assert.equal(await ev("node('primary-title').textContent"),f.title);
        assert.equal(await ev("node('primary-links').children.length"),1);
        assert.equal(await ev("node('primary-links').firstChild.hash"),'#'+ref);
        await ev("node('primary-links').firstChild.click()");
        await until(()=>ev("node('other-rules').open && node("+JSON.stringify(ref)+").open"));
        assert.equal(await ev("document.activeElement.closest('details').id"),ref);
        assert.equal(await ev("node('findings').querySelectorAll('details[id]').length"),raw.report.findings.length);
        checked.push([id,ref,f.code]);
    }
    for(const [id,ref] of checked){
        await call('Page.navigate',{url:origin+'/api/diagnostics/runs/'+id+'/report.html'});
        await until(()=>ev("document.querySelector('#primary-focus a')?.hash==="+JSON.stringify('#'+ref)).catch(()=>false));
        assert.equal(await ev("document.getElementById('other-rules').open"),false);
        await ev("document.querySelector('#primary-focus a').click()");
        await until(()=>ev("document.getElementById('other-rules').open && location.hash==="+JSON.stringify('#'+ref)));
        assert.equal(await ev("document.querySelector(':target').id"),ref);
    }
    assert.equal(errors.length,0);
    console.log('Archived workbench + exported HTML exact target:',checked.map(c=>c[2]).join(', '));
}).catch(e=>{console.error(e);process.exitCode=1;});
