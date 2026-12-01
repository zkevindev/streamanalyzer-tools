// Real Chrome DOM regression for desktop model settings and screenshot evidence.
// Set STREAMANALYZER_UI_SCREENSHOTS to a temporary directory for visual QA.
const assert=require('node:assert/strict'),http=require('node:http'),fs=require('node:fs/promises'),os=require('node:os'),path=require('node:path');
const {spawn}=require('node:child_process'),{once}=require('node:events'),{setTimeout:delay}=require('node:timers/promises');
async function until(fn){for(let i=0;i<150;i++){const v=await fn();if(v)return v;await delay(100);}throw Error('Timed out');}
(async()=>{
 const staticRoot=path.resolve(__dirname,'../static'),shellFile=path.resolve(__dirname,'../../desktop/shell.html'),profile=await fs.mkdtemp(path.join(os.tmpdir(),'streamanalyzer-model-images-ui-'));
 const navTemplate=await fs.readFile(path.resolve(__dirname,'../workbench_nav.html'),'utf8');
 const settingsButton=navTemplate.match(/<button\b[^>]*\bid="model-settings"[^>]*>[\s\S]*?<\/button>/)?.[0];
 assert.ok(settingsButton,'expected the model settings action in the shared workbench header');
 let settings={id:'vision',name:'Vision',provider:'openai-compatible',base_url:'https://model.example.test/v1',model:'vision-test',has_api_key:true,image_input:'text'};
 const profiles=new Map([[settings.id,settings]]);
 const runID='a'.repeat(32),agent={name:'Gemini CLI',command:'/fixture/bin/gemini',args:'--acp'};
 const otherAgent={name:'Codex',command:'/fixture/bin/codex-acp',args:''};
 const pickedCommand='/fixture/custom/custom-acp';
 let installedAgents=[agent,otherAgent],needsAdapter=[];
 let testFailure=false,nextProfile=1,agentScans=0;
 const posts=[];
 const server=http.createServer(async(req,res)=>{try{
  if(req.url.startsWith('/model-settings')){
   assert.equal(req.headers['x-streamanalyzer-settings'],'fixture-token');
   res.setHeader('Content-Type','application/json');
   if(req.url==='/model-settings/agents'){
    assert.equal(req.method,'GET');
    agentScans++;
    res.end(JSON.stringify({agents:installedAgents,needs_adapter:needsAdapter}));
    return;
   }
   if(req.method!=='GET'){
    let body='';for await(const c of req)body+=c;
    const draft=JSON.parse(body);
    posts.push({method:req.method,path:req.url,draft});
    if(req.url==='/model-settings/choose-agent'){
     assert.equal(req.method,'POST');
     assert.deepEqual(draft,{});
     res.end(JSON.stringify({command:pickedCommand}));
     return;
    }
    if(req.url.endsWith('/test')){
     if(draft.provider==='acp'){
      assert.equal(draft.acp_command,agent.command);
      assert.equal(draft.acp_args,agent.args);
      res.end(JSON.stringify({elapsed_ms:7,agent:{name:agent.name,version:'1.0',images:true}}));
     }else if(testFailure){res.writeHead(502);res.end(JSON.stringify({error:'HTTP 401：API Key 无效'}));}
     else res.end(JSON.stringify({elapsed_ms:12}));
     return;
    }
    if(req.url.endsWith('/explain')){
     assert.equal(req.method,'POST');
     assert.equal(settings.provider,'acp');
     assert.equal(draft.run_id,runID);
     res.end(JSON.stringify({provider:'acp',model:settings.model,summary:draft.refresh?'ACP 重新解读结果':'ACP 手动解读结果',hypotheses:[]}));
     return;
    }
    if(req.url.endsWith('/activate')){
     settings=profiles.get(draft.profile_id);
     assert.ok(settings,'unknown profile');
    }else if(req.method==='DELETE'){
     assert.ok(profiles.delete(draft.profile_id),'unknown profile');
     if(settings.id===draft.profile_id)settings=profiles.values().next().value||{};
    }else{
     const {provider,base_url,model,image_input,api_key,clear_api_key,acp_command,acp_args}=draft;
     const id=draft.new_profile?`profile-${nextProfile++}`:draft.profile_id||settings.id;
     const old=profiles.get(id);
     const name=draft.profile_name||old?.name;
     const sameEndpoint=old?.provider===provider&&old?.base_url===base_url;
     settings=provider==='acp'
      ? {id,name,provider,model:path.basename(acp_command),image_input,has_api_key:false,acp_command,acp_args}
      : {id,name,provider,base_url,model,image_input,has_api_key:!clear_api_key&&Boolean(api_key||(sameEndpoint&&old.has_api_key))};
     profiles.set(id,settings);
    }
   }
   res.end(JSON.stringify({...settings,active_profile_id:settings.id||'',profiles:[...profiles.values()]}));
   return;
  }
  if(req.url==='/api/diagnostics/config'){res.setHeader('Content-Type','application/json');res.end(JSON.stringify({model_configured:true,model_provider:settings.provider,model_name:settings.model,model_image_input:settings.image_input}));return;}
  if(req.url===`/api/diagnostics/runs/${runID}/explain`){
   assert.equal(req.method,'POST');
   assert.notEqual(settings.provider,'acp');
   posts.push({method:req.method,path:req.url});
   res.setHeader('Content-Type','application/json');
   res.end(JSON.stringify({provider:settings.provider,model:settings.model,summary:'API 模型解读结果',hypotheses:[]}));
   return;
  }
  if(req.url.startsWith('/api/')){res.setHeader('Content-Type','application/json');res.end('[]');return;}
  if(req.url==='/shell'){
   const template=await fs.readFile(shellFile,'utf8');
   const body=template.replace(/\{\{if \.UpdateToken\}\}[\s\S]*?\{\{end\}\}/g,'')
    .replace('{{.UpdateToken}}','').replace('{{.SettingsToken}}','fixture-token').replace('{{.WorkbenchURL}}','/diagnostics');
   res.setHeader('Content-Type','text/html');res.end(body);return;
  }
  const name=req.url==='/diagnostics'?'diagnostics.html':req.url.replace(/^\/static\//,'');const body=await fs.readFile(path.join(staticRoot,name),'utf8');res.setHeader('Content-Type',name.endsWith('.js')?'text/javascript':name.endsWith('.css')?'text/css':'text/html');res.end(name==='diagnostics.html'?body.replace('<!-- workbench-header -->',settingsButton):body);
 }catch(error){res.writeHead(500);res.end(error.message);}});server.listen(0,'127.0.0.1');await once(server,'listening');
 const chrome=spawn(process.env.CHROME_BIN||'/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',['--headless=new','--no-first-run',`--user-data-dir=${profile}`,'--remote-debugging-port=0','about:blank'],{stdio:'ignore'});let ws;
 try{
  const debug=await until(()=>fs.readFile(path.join(profile,'DevToolsActivePort'),'utf8').catch(()=>'')),tabs=await(await fetch(`http://127.0.0.1:${debug.split('\n')[0]}/json/list`)).json();ws=new WebSocket(tabs.find(v=>v.type==='page').webSocketDebuggerUrl);await once(ws,'open');let sequence=0;const pending=new Map(),errors=[];
  ws.addEventListener('message',({data})=>{const m=JSON.parse(data);if(m.id){const p=pending.get(m.id);pending.delete(m.id);m.error?p.reject(m.error):p.resolve(m.result);}else if(m.method==='Runtime.exceptionThrown')errors.push(m.params);});
  const cdp=(method,params={})=>new Promise((resolve,reject)=>{pending.set(++sequence,{resolve,reject});ws.send(JSON.stringify({id:sequence,method,params}));});const evaluate=async expression=>{const r=await cdp('Runtime.evaluate',{expression,returnByValue:true,awaitPromise:true,replMode:true});if(r.exceptionDetails)throw Error(JSON.stringify(r.exceptionDetails));return r.result.value;};
  const frameEval=code=>evaluate(`document.getElementById('workbench').contentWindow.eval(${JSON.stringify(code)})`);
  const setViewport=(width,height)=>cdp('Emulation.setDeviceMetricsOverride',{width,height,deviceScaleFactor:1,mobile:false});
  const screenshot=async name=>{
   const directory=process.env.STREAMANALYZER_UI_SCREENSHOTS;
   if(!directory)return;
   await fs.mkdir(directory,{recursive:true});
   const {data}=await cdp('Page.captureScreenshot',{format:'png'});
   await fs.writeFile(path.join(directory,`${name}.png`),Buffer.from(data,'base64'));
  };
  await setViewport(1440,900);
  const shellURL=`http://127.0.0.1:${server.address().port}/shell`;
  await cdp('Runtime.enable');await cdp('Page.navigate',{url:shellURL});await until(()=>frameEval(`!document.getElementById('model-settings').hidden`).catch(()=>false));
  assert.deepEqual(await evaluate(`[location.href,document.title]`),[shellURL,'Stream Analyzer']);
  await frameEval(`document.getElementById('model-settings').click()`);await until(()=>evaluate(`document.getElementById('settings-dialog').open&&!document.getElementById('settings-fields').disabled`));
  assert.equal(await evaluate(`document.getElementById('settings-image-input').value`),'text');assert.match(await evaluate(`document.getElementById('image-input-hint').textContent`),/图片能力在实际解读时确认/);
  await evaluate(`document.getElementById('settings-image-input').value='auto';document.getElementById('settings-image-input').dispatchEvent(new Event('change',{bubbles:true}));document.getElementById('test-settings').click()`);await until(()=>evaluate(`document.getElementById('settings-status').textContent.includes('文本连接成功')`));assert.equal(posts.at(-1).draft.image_input,'auto');assert.equal(settings.image_input,'text','connection test unexpectedly saved draft');
  await evaluate(`document.getElementById('settings-image-input').value='text';document.getElementById('settings-image-input').dispatchEvent(new Event('change',{bubbles:true}))`);assert.equal(await evaluate(`document.getElementById('settings-status').textContent`),'');
  await evaluate(`document.getElementById('settings-image-input').value='auto';document.getElementById('settings-image-input').dispatchEvent(new Event('change',{bubbles:true}));document.getElementById('settings-form').requestSubmit()`);await until(()=>frameEval(`currentModel?.image_input==='auto'`));assert.equal(settings.image_input,'auto');
  await frameEval(`document.getElementById('model-settings').click()`);await until(()=>evaluate(`!document.getElementById('settings-fields').disabled`));assert.equal(await evaluate(`document.getElementById('settings-image-input').value`),'auto');
  await evaluate(`document.getElementById('settings-image-input').value='text';document.getElementById('settings-provider').value='deepseek';document.getElementById('settings-provider').dispatchEvent(new Event('change'));document.getElementById('settings-model').value='text-fixture';document.getElementById('settings-key').value='draft-key'`);assert.equal(await evaluate(`document.getElementById('settings-image-input').value`),'text','provider switch discarded deliberate text policy');testFailure=true;await evaluate(`document.getElementById('test-settings').click()`);await until(()=>evaluate(`document.getElementById('settings-status').textContent.includes('HTTP 401')`));await evaluate(`document.getElementById('close-settings').click()`);assert.equal(settings.image_input,'auto');
  const openSettings=async()=>{
   await frameEval(`document.getElementById('model-settings').click()`);
   await until(()=>evaluate(`document.getElementById('settings-dialog').open&&!document.getElementById('settings-fields').disabled`));
  };
  const clickSettings=id=>evaluate(`document.getElementById(${JSON.stringify(id)}).click()`);
  const selectProfile=id=>evaluate(`{
   const select=document.getElementById('settings-profiles');
   select.value=${JSON.stringify(id)};
   select.dispatchEvent(new Event('change',{bubbles:true}));
  }`);
  const profileListItems=()=>evaluate(`Array.from(document.querySelectorAll('#settings-profile-list button[data-profile-id]')).map(button=>({id:button.dataset.profileId,label:button.textContent,visible:button.getClientRects().length>0}))`);
  await openSettings();
  let profileItems=await profileListItems();
  assert.equal(profileItems.length,1);
  assert.equal(profileItems[0].id,'vision');
  assert.equal(profileItems[0].visible,true,'desktop profile list was hidden');
  assert.match(profileItems[0].label,/Vision/);
  assert.match(profileItems[0].label,/当前/);
  await clickSettings('new-profile');
  assert.equal(await evaluate(`document.getElementById('settings-key').value`),'','new profile unexpectedly showed a key');
  await evaluate(`{
   const provider=document.getElementById('settings-provider');
   provider.value='deepseek';provider.dispatchEvent(new Event('change',{bubbles:true}));
   for(const [id,value] of [['settings-profile-name','DeepSeek text'],['settings-model','reasoning-fixture'],['settings-key','fixture-profile-key']]){
    const field=document.getElementById(id);field.value=value;field.dispatchEvent(new Event('input',{bubbles:true}));
   }
   document.getElementById('settings-form').requestSubmit();
  }`);
  await until(()=>frameEval(`currentModel?.model==='reasoning-fixture'`));
  assert.equal(profiles.size,2);
  assert.equal(posts.at(-1).draft.new_profile,true);
  const newID=settings.id;
  await openSettings();
  profileItems=await profileListItems();
  assert.deepEqual(profileItems.map(item=>item.id),['vision',newID]);
  assert.match(profileItems[1].label,/DeepSeek text/);
  assert.match(profileItems[1].label,/当前/);
  await screenshot('settings-api-desktop');
  await evaluate(`document.querySelector('#settings-profile-list button[data-profile-id="vision"]').click()`);
  assert.equal(await evaluate(`document.getElementById('settings-model').value`),'vision-test');
  assert.equal(await evaluate(`document.getElementById('settings-key').value`),'');
  assert.equal(settings.id,newID,'preview unexpectedly changed the active model');
  await clickSettings('activate-profile');
  await until(()=>frameEval(`currentModel?.model==='vision-test'`));
  assert.deepEqual(posts.at(-1).draft,{profile_id:'vision'});
  assert.match(await evaluate(`document.getElementById('active-profile').textContent`),/Vision/);
  for(const width of [1440,375]){
   await setViewport(width,width===375?780:900);
   assert.equal(await evaluate(`document.getElementById('settings-dialog').scrollWidth>document.getElementById('settings-dialog').clientWidth`),false,'settings overflow at '+width);
   if(width===375)assert.equal(await evaluate(`document.getElementById('settings-profiles').getClientRects().length>0`),true,'mobile profile selector was unavailable');
  }
  await selectProfile(newID);
  await clickSettings('delete-profile');
  assert.equal(profiles.size,2,'deletion did not wait for confirmation');
  await clickSettings('confirm-settings');
  await until(()=>evaluate(`document.getElementById('settings-profiles').value==='vision'`));
  assert.equal(profiles.size,1);
  assert.equal(settings.id,'vision','deleting an inactive profile changed the current model');
  await clickSettings('close-settings');
  const clickExplain=()=>frameEval(`document.getElementById('explain').click()`);
  await frameEval(`currentID=${JSON.stringify(runID)};currentReport={manifest:{protocol:'rtsp'}};document.getElementById('report').hidden=false;renderExplanation(null)`);
  await clickExplain();
  await until(()=>frameEval(`document.getElementById('explanation').textContent.includes('API 模型解读结果')`));
  assert.equal(posts.at(-1).path,`/api/diagnostics/runs/${runID}/explain`);

  await openSettings();
  await clickSettings('new-profile');
  await setViewport(1440,900);
  const requestsBeforeDetection=posts.length;
  await evaluate(`{
   const provider=document.getElementById('settings-provider');
   provider.value='acp';provider.dispatchEvent(new Event('change',{bubbles:true}));
   document.getElementById('settings-profile-name').value='本地解读';
  }`);
  const acpFormHidesAPI=()=>evaluate(`['settings-endpoint','settings-model','settings-key'].every(id=>{
   const input=document.getElementById(id);return input.disabled&&input.closest('.field').hidden;
  })`);
  assert.equal(await acpFormHidesAPI(),true);
  await until(()=>evaluate(`!document.getElementById('detected-agents-field').hidden&&!document.getElementById('settings-fields').disabled`));
  assert.equal(agentScans,1,'opening the ACP form did not discover candidates');
  assert.equal(posts.length,requestsBeforeDetection,'discovery unexpectedly launched or saved an Agent');
  assert.equal(await evaluate(`document.getElementById('settings-acp-command').value`),'','multiple Agent candidates were selected automatically');
  await screenshot('settings-acp-desktop');
  await setViewport(375,780);
  assert.equal(await evaluate(`document.getElementById('settings-dialog').scrollWidth>document.getElementById('settings-dialog').clientWidth`),false,'ACP settings overflowed at 375px');
  await screenshot('settings-acp-mobile');
  await setViewport(1440,900);
  await evaluate(`document.querySelector('#agent-custom-options > summary').click()`);
  await clickSettings('choose-agent-file');
  await until(()=>evaluate(`document.getElementById('settings-acp-command').value===${JSON.stringify(pickedCommand)}`));
  assert.equal(posts.length,requestsBeforeDetection+1,'choosing a local file unexpectedly launched or saved the Agent');
  assert.deepEqual(posts.at(-1),{method:'POST',path:'/model-settings/choose-agent',draft:{}});
  await evaluate(`{
   const select=document.getElementById('detected-agents');select.value=${JSON.stringify(agent.command)};
   select.dispatchEvent(new Event('change',{bubbles:true}));
  }`);
  const acpLauncherValues=()=>evaluate(`['settings-acp-command','settings-acp-args'].map(id=>document.getElementById(id).value)`);
  assert.deepEqual(await acpLauncherValues(),[agent.command,agent.args]);
  await clickSettings('test-settings');
  await until(()=>evaluate(`document.getElementById('settings-status').textContent.includes('支持截图输入')`));
  assert.match(await evaluate(`document.getElementById('settings-status').textContent`),/Gemini CLI 1\.0 连接成功/);
  assert.equal(profiles.size,1,'testing an ACP connection saved the draft');
  await clickSettings('save-settings');
  await until(()=>frameEval(`currentModel?.provider==='acp'`));
  assert.equal(profiles.size,2);
  assert.equal(posts.at(-1).draft.acp_command,agent.command);
  assert.equal(Object.hasOwn(posts.at(-1).draft,'api_key'),false);
  assert.equal(await frameEval(`document.getElementById('auto-investigate-label').textContent`),'采样后自动补查');
  assert.match(await frameEval(`document.getElementById('auto-investigate-hint').textContent`),/用本地 Agent 手动解读/);

  await openSettings();
  assert.equal(await acpFormHidesAPI(),true);
  assert.deepEqual(await acpLauncherValues(),[agent.command,agent.args]);
  assert.equal(posts.at(-1).path,'/model-settings','reopening an ACP profile unexpectedly launched its Agent');
  await clickSettings('close-settings');
  await frameEval(`renderExplanation(null)`);
  assert.equal(await frameEval(`document.getElementById('explain').textContent`),'用本地 Agent 解读');
  await clickExplain();
  await until(()=>frameEval(`document.getElementById('explanation').textContent.includes('ACP 手动解读结果')`));
  assert.deepEqual(posts.at(-1),{method:'POST',path:'/model-settings/explain',draft:{run_id:runID,refresh:false}});
  await clickExplain();
  await until(()=>frameEval(`document.getElementById('explanation').textContent.includes('ACP 重新解读结果')`));
  assert.deepEqual(posts.at(-1).draft,{run_id:runID,refresh:true});
  await openSettings();
  await selectProfile('vision');
  await clickSettings('activate-profile');
  await until(()=>frameEval(`currentModel?.provider==='openai-compatible'`));
  assert.equal(await frameEval(`document.getElementById('auto-investigate-label').textContent`),'采样后自动补查并汇总');
  await clickSettings('close-settings');

  const openACPDraft=async()=>{
   await openSettings();
   await clickSettings('new-profile');
   await evaluate(`{
    const provider=document.getElementById('settings-provider');
    provider.value='acp';provider.dispatchEvent(new Event('change',{bubbles:true}));
   }`);
  };
  installedAgents=[];
  needsAdapter=['Codex','Claude Code'];
  const requestsBeforeAdapterHint=posts.length;
  await openACPDraft();
  await until(()=>evaluate(`{
   const hint=document.getElementById('agent-discovery-status').textContent;
   hint.includes('Codex')&&hint.includes('Claude Code')&&hint.includes('适配器');
  }`));
  assert.equal(await evaluate(`document.getElementById('detected-agents-field').hidden`),true);
  assert.equal(await evaluate(`document.getElementById('choose-agent-empty').getClientRects().length>0`),true,'no-adapter state hid its direct picker');
  assert.equal(posts.length,requestsBeforeAdapterHint,'showing adapter guidance unexpectedly ran or saved an Agent');
  await screenshot('settings-acp-no-adapter');
  await clickSettings('choose-agent-empty');
  await until(async()=> (await acpLauncherValues())[0]===pickedCommand);
  assert.deepEqual(posts.at(-1),{method:'POST',path:'/model-settings/choose-agent',draft:{}});
  assert.equal(posts.length,requestsBeforeAdapterHint+1);
  await clickSettings('close-settings');

  installedAgents=[agent];
  needsAdapter=[];
  const requestsBeforeSingleCandidate=posts.length;
  await openACPDraft();
  await until(async()=> (await acpLauncherValues())[0]===agent.command);
  assert.deepEqual(await acpLauncherValues(),[agent.command,agent.args]);
  assert.equal(await evaluate(`document.getElementById('detected-agents').value`),agent.command);
  assert.equal(posts.length,requestsBeforeSingleCandidate,'preselecting the sole candidate unexpectedly ran or saved it');
  assert.equal(settings.id,'vision','discovering a candidate changed the active profile');
  await clickSettings('close-settings');

  const assets=['before.jpg','during.jpg','after.jpg'].map(name=>({name:'stalls/S001/'+name,kind:'screenshot',bytes:128,sha256:'a'.repeat(64),media_time_ms:0}));const refs=assets.map((v,i)=>({...v,id:'S001-I00'+(i+1),case_id:'S001'}));
  const item={id:'S001',stall_index:1,player_revision:2,status:'complete',stall:{start_ms:6000,end_ms:7500,duration_ms:1500},correlation:{source:'same_capture',window_start_ms:3000,window_end_ms:10500,findings:[]},media:{status:'ready',assets},model_state:'complete',explanation:{provider:'openai-compatible',model:'fixture',summary:'核对截图与时序',hypotheses:[{claim:'源流画面需要结合时序验证',evidence_ids:['S001-I001'],next_check:'核对源端'}],input_evidence:{version:1,case_id:'S001',player_revision:2,requested_mode:'auto',mode:'vision',images:refs}}};
  await frameEval(`window.inputFixture=${JSON.stringify(item)};currentID='model-input';currentReport={manifest:{protocol:'rtsp'}};document.getElementById('report').hidden=false;document.getElementById('stall-investigations').hidden=false;document.getElementById('stall-investigation-results').replaceChildren(renderInvestigation(inputFixture));document.querySelector('.stall-investigation').open=true;`);
  let text=await frameEval(`document.querySelector('.model-input-evidence').textContent`);assert.ok(text.includes('本次为图文解读 · 3 张截图')&&!text.includes('未发送截图像素'));assert.ok(text.includes('媒体时间 0 ms'));assert.equal(await frameEval(`document.querySelectorAll('#case-S001-I001').length`),1);assert.equal(await frameEval(`document.querySelector('a[href="#case-S001-I001"]').getAttribute('href')`),'#case-S001-I001');
  for(const width of [1440,375]){await cdp('Emulation.setDeviceMetricsOverride',{width,height:1000,deviceScaleFactor:1,mobile:false});assert.equal(await frameEval(`document.documentElement.scrollWidth>innerWidth`),false,'case audit overflow at '+width);}
  await frameEval(`inputFixture.explanation.input_evidence={...inputFixture.explanation.input_evidence,mode:'text',fallback_code:'images_unsupported',images:[],attempted_images:inputFixture.explanation.input_evidence.images};inputFixture.explanation.hypotheses=[];document.getElementById('stall-investigation-results').replaceChildren(renderInvestigation(inputFixture));document.querySelector('.stall-investigation').open=true;`);
  text=await frameEval(`document.querySelector('.model-input-evidence').textContent`);assert.ok(text.includes('已尝试发送 3 张截图')&&!text.includes('未发送截图像素'));assert.equal(await frameEval(`document.querySelectorAll('#case-S001-I001').length`),0);
  await frameEval(`inputFixture.explanation.input_evidence={...inputFixture.explanation.input_evidence,requested_mode:'text',fallback_code:'disabled',attempted_images:[]};document.getElementById('stall-investigation-results').replaceChildren(renderInvestigation(inputFixture));`);assert.match(await frameEval(`document.querySelector('.model-input-evidence').textContent`),/本次仅发送时序文本，未发送截图像素/);
  await frameEval(`delete inputFixture.explanation.input_evidence;document.getElementById('stall-investigation-results').replaceChildren(renderInvestigation(inputFixture));`);assert.match(await frameEval(`document.querySelector('.model-input-evidence').textContent`),/该历史结果未记录截图输入方式/);
  const reportCases=Array.from({length:4},(_,index)=>{const value=structuredClone(item),id='S00'+(index+1);value.id=id;value.media.assets=value.media.assets.map(asset=>({...asset,name:asset.name.replace('S001',id),sha256:String.fromCharCode(97+index).repeat(64)}));value.explanation.input_evidence.case_id=id;value.explanation.input_evidence.images=value.media.assets.map((asset,n)=>({...asset,id:id+'-I00'+(n+1),case_id:id}));value.explanation.hypotheses[0].evidence_ids=[id+'-I001'];return value;});
  const summaryImages=reportCases.slice(0,3).map((value,index)=>value.explanation.input_evidence.images[index]);
  const summary={provider:'openai-compatible',model:'fixture',summary:'对全部案例统一复核',hypotheses:[{priority:'P3',claim:'第三核查顺序',evidence_ids:[summaryImages[2].id],next_check:'核查三'},{priority:'P1',claim:'第一核查顺序',evidence_ids:[summaryImages[0].id],next_check:'核查一'},{priority:'P2',claim:'第二核查顺序',evidence_ids:[summaryImages[1].id],next_check:'核查二'}],report_input_evidence:{version:1,report_sha256:'f'.repeat(64),player_revision:2,requested_mode:'auto',mode:'vision',selection:'critical_stalls_v1',cases:reportCases.map(value=>({case_id:value.id,player_revision:2})),images:summaryImages,omitted_image_cases:1}};
  await frameEval(`window.reportCases=${JSON.stringify(reportCases)};window.summaryFixture=${JSON.stringify(summary)};currentReport={manifest:{protocol:'rtsp'},stall_investigations:reportCases};currentModel={provider:'openai-compatible',model:'fixture',image_input:'auto'};desktop=false;document.getElementById('stall-investigation-results').replaceChildren(...reportCases.map(renderInvestigation));renderExplanation(summaryFixture);`);
  text=await frameEval(`document.querySelector('.report-input-evidence').textContent`);assert.ok(text.includes('全部 4 个补查案例的时序，选取 3 个案例 3 张截图')&&text.includes('其余 1 个案例未提供截图')&&text.includes('S004'));
  assert.equal(await frameEval(`document.querySelectorAll('#case-S001-I001').length`),1);assert.equal(await frameEval(`document.querySelectorAll('#summary-image-S001-I001').length`),1);assert.equal(await frameEval(`document.querySelectorAll('#explanation a[href="#summary-image-S001-I001"]').length`),1);
  assert.deepEqual(await frameEval(`Array.from(document.querySelectorAll('.report-next-checks > li > strong')).map(v=>v.textContent)`),['待验证 · 第一核查顺序 ','待验证 · 第二核查顺序 ','待验证 · 第三核查顺序 ']);
  assert.equal(await frameEval(`document.getElementById('explain').hidden`),true);await frameEval(`currentModel.image_input='text';renderModelStatus()`);assert.equal(await frameEval(`document.getElementById('explain').hidden`),false,'image policy change kept stale summary cached');
  await frameEval(`document.querySelector('.report-input-evidence details').open=true`);for(const width of [1440,375]){await cdp('Emulation.setDeviceMetricsOverride',{width,height:1000,deviceScaleFactor:1,mobile:false});assert.equal(await frameEval(`document.documentElement.scrollWidth>innerWidth`),false,'summary input overflow at '+width);}
  await frameEval(`summaryFixture.hypotheses.push({claim:'未选中截图',evidence_ids:['S004-I001'],next_check:'核对剩余案例'});renderExplanation(summaryFixture);`);assert.equal(await frameEval(`document.querySelectorAll('#explanation a[href="#case-S004-I001"],#explanation a[href="#summary-image-S004-I001"]').length`),0);assert.match(await frameEval(`document.querySelector('.report-next-checks').textContent`),/S004-I001（未匹配本次截图输入）/);
  await frameEval(`summaryFixture.report_input_evidence={...summaryFixture.report_input_evidence,mode:'text',fallback_code:'images_unsupported',images:[],attempted_images:summaryFixture.report_input_evidence.images};renderExplanation(summaryFixture);`);text=await frameEval(`document.querySelector('.report-input-evidence').textContent`);assert.ok(text.includes('已尝试发送 3 张截图（来自 3 次异常）')&&!text.includes('未发送截图像素'));assert.equal(await frameEval(`document.querySelectorAll('[id^="summary-image-"]').length`),0);assert.equal(await frameEval(`document.querySelectorAll('#case-S001-I001').length`),1);
  await frameEval(`delete summaryFixture.report_input_evidence;summaryFixture.hypotheses=[{claim:'旧顺序一',evidence_ids:[],next_check:'一'},{claim:'旧顺序二',evidence_ids:[],next_check:'二'}];renderExplanation(summaryFixture);`);assert.match(await frameEval(`document.querySelector('.report-input-evidence').textContent`),/该历史汇总未记录截图输入方式/);assert.equal(await frameEval(`document.getElementById('report-model-heading').textContent`),'整份报告汇总');
  await frameEval(`summaryFixture.report_input_evidence={version:1,report_sha256:'f'.repeat(64),player_revision:0,requested_mode:'auto',mode:'text',fallback_code:'no_images',selection:'critical_stalls_v1',cases:[],images:[]};renderExplanation(summaryFixture);`);text=await frameEval(`document.querySelector('.report-input-evidence').textContent`);assert.ok(text.includes('未记录播放器观测')&&!text.includes('修订 #0'));
  assert.equal(await frameEval(`new Set(Array.from(document.querySelectorAll('[id]')).map(v=>v.id)).size===document.querySelectorAll('[id]').length`),true);assert.equal(errors.length,0,JSON.stringify(errors));console.log(JSON.stringify({result:'PASS',cases:['desktop image policy draft/test/save/hot reload','connection test accurately text only','provider switch preserves deliberate text','exact test failure and cancel no-save','profile list and current indicator','create, preview, activate and delete named profiles','profile API keys stay out of the saved settings form','ACP discovery and file picker without launching','ACP adapter guidance and direct fallback','ACP sole candidate preselection without launching','ACP connection capabilities and profile persistence','ACP manual report refresh via desktop bridge alongside API report action','automatic option copy follows active provider','vision IDs and file links','attempted versus final evidence','zero media time and legacy unknown','375/1440 layout and unique IDs','4-case summary scope and 3-image cap','case/global distinct anchors and blocked nonselected citations','P1-P3 ordered checks and legacy order','global attempted fallback versus used input','image policy invalidates global cached result']}));
 }finally{ws?.close();chrome.kill('SIGTERM');await once(chrome,'exit').catch(()=>{});await new Promise(r=>server.close(r));await fs.rm(profile,{recursive:true,force:true,maxRetries:5,retryDelay:100});}
})().catch(error=>{console.error(error);process.exitCode=1;});
