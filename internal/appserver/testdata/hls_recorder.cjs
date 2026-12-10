// No browser/time mocking in the integration tests; these deterministic adapter tests
// pin otherwise inaccessible 1.7.5 sentinel, stats-object and callback-order contracts.
const test = require('node:test');
const assert = require('node:assert/strict');
const {readFileSync} = require('node:fs');
const {resolve} = require('node:path');
const {runInNewContext} = require('node:vm');
const Recorder = runInNewContext(readFileSync(resolve(__dirname,'../../handler/static/hls-playback.js'),'utf8')+'\nHLSPlaybackRecorder');
const fixture=()=>({
    frag:{type:'main',sn:3,level:1,url:'https://fixture.invalid/private',stats:{loaded:9000,loading:{start:1010,first:4999,end:7900}}},
    part:{index:0,stats:{loaded:900,loading:{start:1100,first:1130,end:1200},parsing:{start:1190,end:1240},buffering:{start:1200,end:1300}}}
});
test('LL part uses only its own stats; late buffer progress cannot mutate a queued upload',()=>{
    const r=new Recorder(1000), d=fixture();r.loaded(d,500);r.loaded(d,500);
    const early=r.snapshot();r.buffered(d,500);
    const l=r.snapshot().loads[0];assert.equal(l.first_ms,130);assert.equal(l.bytes,900);assert.equal(l.part,0);assert.equal(l.pipeline.buffer_end_ms,300);
    assert.equal(early.loads[0].pipeline,undefined);assert.equal(early.loads.length,1);assert.doesNotMatch(JSON.stringify(r.snapshot()),/fixture|https/);
    const noOwn=fixture();delete noOwn.part.stats;r.loaded(noOwn,8000);assert.equal(r.loads.length,1);
});
test('absent clocks and zero-width downloads are not replaced by estimates',()=>{
    const r=new Recorder(1000),d=fixture();d.part.stats.loading.first=0;d.part.stats.loading.end=d.part.stats.loading.start;r.loaded(d,500);
    assert.equal(r.loads[0].first_ms,undefined);assert.equal(r.loads[0].end_ms,r.loads[0].start_ms);
    const missing=fixture();missing.part.stats.loading.end=0;r.loaded(missing,500);assert.equal(r.loads.length,1);
});
test('bounds count dropped events once, VOD and unknown live edge never get invented latency',()=>{
    const r=new Recorder(1000);for(let i=0;i<195;i++){const d=fixture();r.loaded(d,500);r.loaded(d,500);}
    assert.equal(r.loads.length,192);assert.equal(r.dropped,3);
    const player={latestLevelDetails:{live:false},levels:[{attrs:{}}],currentLevel:-1,latency:8,targetLatency:4,bandwidthEstimate:NaN};
    r.sample(player,{currentTime:1,readyState:3},100);assert.deepEqual({...r.samples[0]},{at_ms:100,mode:'vod'});
    player.latestLevelDetails.live=true;player.currentLevel=0;player.targetLatency=null;player.latency=0;r.sample(player,{currentTime:1,readyState:3},2500);
    assert.deepEqual({...r.samples[1]},{at_ms:2500,mode:'live',playing_level:0});
    player.targetLatency=2.8;player.latency=3.1;r.sample(player,{currentTime:1,readyState:3},4600);assert.equal(r.samples[2].latency_ms,3100);
});
