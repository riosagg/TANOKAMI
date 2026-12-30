// node tests/dashboard_browser.cjs — isolated fixtures, no receiver or external network.
const assert = require('node:assert/strict');
const path = require('node:path');
const {chromium} = require('../webflash/node_modules/playwright-core');
const origin = 'https://127.0.0.1:8443';
const keys = ['moist','temp','ec','ph','n','p','k','air-temp','air-rh','illuminance','co2',
  'rain','soil-oxygen','water-temp','wind-speed','custom'];
const values = [32.5,18.6,698,6.3,49,68,170,21.5,76,0,620,null,17.1,15,3,0.123];
function node(id,count) {
  return {id:'node-0'+id, bed:'A-'+id,block:'A',crop:'spinach',cropLabel:'ほうれん草',
    status:'online',time:'06:00:12',intervalMinutes:5,sensors:keys.slice(0,count).map(type=>({type})),
    values:{...Object.fromEntries(keys.slice(0,count).map((key,i)=>[key,values[i]])),salt:0},
    sensorTimes:count>7 ? {'air-temp':'2026-11-20T05:59:00+09:00'} : {}};
}
const points=Array.from({length:96},(_,i)=>({ts:new Date(Date.now()-(95-i)*900000).toISOString(),count:3,
  soil_temperature_c:19-Math.cos(i/16),soil_moisture_pct:i===37?null:35-i/30+Math.sin(i/10)*.4}));
async function check(b) {
  const page=await b.newPage({locale:'ja-JP'}), errors=[], calls=[];
  page.setDefaultTimeout(3500);
  page.setDefaultNavigationTimeout(30000);
  page.on('pageerror',e=>{ console.error(e.stack); errors.push(e.message); });
  page.on('console',m=>{if(m.type()==='error')errors.push(m.text());});
  let nodes=[node(1,16),node(2,7)], pcOnly=false;
  let target={provider:'unsloth',model:'Local test',local:true,endpoint:'http://127.0.0.1:8888/v1'};
  const questions=[], documents=[], languages=[];
  let alerts=[{device_id:'soil-node-01',severity:'注意',title:'土壌水分が目安を下回りました',detected_at:'2026-11-20T05:30:04+09:00'},
    {device_id:'soil-node-02',severity:'情報',title:'pH電極の校正期限が接近',detected_at:'2026-11-20T05:15:00+09:00'}];
  await page.route('**/*',route=>{
    const u=new URL(route.request().url()), p=u.pathname;
    assert.equal(u.origin,origin);
    if(!p.startsWith('/api/'))return route.fulfill({path:path.resolve(__dirname,'../mockup',path.basename(p))});
    if (p.endsWith('/data.js'))return route.fulfill({headers:pcOnly?{'X-Tanokami-Scope':'pc'}:{},contentType:'text/javascript',body:'window.TANOKAMI_DATA = '+JSON.stringify({nodes,today:'2026-11-20',updated:'2026-11-20 06:00:12'})+';'});
    if(p.endsWith('/settings'))return route.fulfill({headers:{'X-Tanokami-Management':'windows'},json:{crops:[{crop:'spinach',ranges:{ph:[6.4,7]}}]}});
    if(p.endsWith('/llm/config'))return route.fulfill({json:{dashboard_target:target,documents,providers:{unsloth:{label:'Unsloth Studio'}}}});
    if(p.endsWith('/llm/chat')){
      languages.push(route.request().headers()['x-tanokami-language']);
      questions.push(route.request().postDataJSON());
      return route.fulfill({json:{citations:documents.length?[{document_name:'資料<em>1</em>',chunk:1,page:2}]:[],answer:'まず土の中の湿り気を確認しましょう。\n\n試験用の回答です。<b>確認用</b>\n\n測定した場所の近くで、土の表面と少し下の湿り具合を比べてください。',used_trends:true}});
    }
    if(p.endsWith('/nodes'))return route.fulfill({json:{nodes:nodes.map(n=>({display_id:n.id,sensors:n.sensors,values:{salt_est_raw:0,soil_temperature_c:18,soil_moisture_pct:23,soil_ph:6}}))}});
    if(p.endsWith('/weather/status'))return route.fulfill({json:{version:1,provider:'open-meteo',capabilities:{'open-meteo':{history_days:7,cloud_ai:true}},target}});
    if(p.endsWith('/sensor-types'))return route.fulfill({json:{sensor_types:[{key:'custom',name:'試験 <b>値</b>',unit:'mm'}]}});
    if(p.endsWith('/health'))return route.fulfill({json:{ok:true,readings:questions.length+1}});
    if(p.endsWith('/history')){
      calls.push(u.searchParams.get('device'));
      if(u.searchParams.has('analysis_days')){
        const days=Number(u.searchParams.get('analysis_days'));
        const step=days===1?1:days<=3?3:days<=7?6:days<=14?12:24;
        const n=days*24/step;
        assert.equal(u.searchParams.get('catalog'),'1');
        const series=Object.fromEntries(u.searchParams.getAll('metric').map((key,j)=>[key,{
          count:50,first:'2026-11-19T06:00:00+09:00',last:'2026-11-20T05:00:00+09:00',hours:18,
          values:Array.from({length:n},(_,i)=>i<2?null:i===2?0:6.3+Math.cos(i/2+j)/10)
        }]));
        return route.fulfill({json:{analysis_days:days,end_ms:1795118400000,step_hours:step,start:'2026-11-13T06:00:00+09:00',end:'2026-11-20T06:00:00+09:00',series}});
      }
      if(u.searchParams.get('interval')==='60')return route.fulfill({json:{points:Array.from({length:25},(_,i)=>({
        ...points[i*3],ts:new Date(Date.now()-(24-i)*3600000).toISOString(),soil_ph:6.3+Math.cos(i/2)/10
      }))}});
    }
    if(p.includes('/weather/'))calls.push('weather');
    return route.fulfill({json:{points,alerts,state:'off',comparison:{previous:{moist:33,ph:6.5,ec:0}}}});
  });
  const shot=name=>process.env.DASHBOARD_SCREENSHOTS ? page.screenshot({path:'logs/tmp/overview-'+name+'.png',fullPage:true}) : null;
  const visit=async dark=>{
    await page.goto(origin+'/index'+(dark?'-dark':'')+'.html');
    await page.waitForSelector('#showWeather');
    if(nodes.length)await page.waitForSelector('.latest-item');
  };
  const layout=async(width,height,name)=>{
    await page.setViewportSize({width,height});
    await page.waitForTimeout(120);
    await shot(name);
    const issues=await page.evaluate(()=>{
      const list=[];
      const root=document.documentElement;
      if(root.scrollWidth>innerWidth||innerWidth>1100&&root.scrollHeight>innerHeight)list.push(['page',root.scrollWidth,root.scrollHeight]);
      for(const e of document.querySelectorAll('.topbar,.card,.latest-item,.alert-card,.mini,.nav,.hero-stats,.latest-item > div,#latestMetrics')){
        if(e.clientWidth && (e.scrollHeight>e.clientHeight+2||e.scrollWidth>e.clientWidth+2) && innerWidth>1100)
          list.push([e.className,e.scrollWidth-e.clientWidth,e.scrollHeight-e.clientHeight]);
      }
      return list;
    });
    if(issues.length)errors.push([name,issues]);
  };
  for(const dark of [false,true]){
    await visit(dark);
    await page.waitForSelector('.trend .mini svg polyline,.trend .mini svg path');
    for(const [w,h] of [[1366,720],[1280,640],[1120,620],[1152,720],[1536,864],[1920,940],[390,844],[320,740]])
      await layout(w,h,(dark?'dark':'light')+w);
  }
  assert(!calls.includes('weather'));
  // Open from the floating button while management status is still in flight.
  let release;
  const delayed = new Promise(resolve=>{release=resolve;});
  await page.setViewportSize({width:390,height:844});
  const hold = async route=>{
    if(route.request().headers()['x-tanokami-ui']==='1')await delayed;
    await route.fallback();
  };
  let finishComparison;
  const comparisonDone=new Promise(resolve=>{finishComparison=resolve;});
  const waitHistory=async route=>{
    if(!new URL(route.request().url()).searchParams.has('analysis_days'))await comparisonDone;
    await route.fallback();
  };
  await page.route('**/api/v1/history?*',waitHistory);
  await page.route('**/api/v1/settings',hold);
  await page.goto(origin+'/index-dark.html');
  await page.waitForSelector('#odAssistFab[aria-controls="fieldConsult"]',{timeout:12000});
  await page.click('#odAssistFab');
  await page.waitForSelector('#fieldConsult[open]');
  assert.equal(await page.isVisible('#fieldConsult .weatherChoice'),false);
  release();
  await page.waitForSelector('#fieldConsult[open] .weatherChoice');
  await page.unroute('**/api/v1/settings',hold);
  await page.click('#fieldConsult .expander');
  assert.equal(await page.locator('#measures input[value="custom"]').count(),1);
  assert.equal(await page.locator('#measures input[value="illuminance"]').count(),1); // measured zero
  assert.equal(await page.locator('#measures input[value="air-temp"]').count(),1); // separately timestamped
  assert.equal(await page.locator('#measures input[value="rain"]').count(),0); // null
  const change=page.locator('#measures .reading:has(input[value="moist"]) .delta');
  assert.equal(await change.innerText(),'—');
  await page.fill('#question','入力は保持');
  finishComparison();
  await page.waitForFunction(()=>document.querySelector('#measures .reading:has(input[value="moist"]) .delta').textContent.includes('−0.5'));
  assert.equal(await page.inputValue('#question'),'入力は保持');
  await page.unroute('**/api/v1/history?*',waitHistory);
  await page.click('#fieldConsult .close');
  await page.setViewportSize({width:1366,height:720});
  const click=s=>page.locator(s).click();
  for(const dark of [false,true]){
    await page.setViewportSize({width:1440,height:850});
    await visit(dark);
    await click('.map-tiles [data-node="node-02"]');
    await page.waitForFunction(()=>document.querySelector('[data-metric="moist"] .day-change').textContent.includes('−0.5'));
    assert.match(await page.innerText('[data-metric="ec"] .day-change'),/698/);
    await shot((dark?'dark':'light')+'-dashboard');
    await click('#odAssistFab');
    await page.waitForSelector('#fieldConsult[open]');
    assert.match(await page.innerText('#fieldConsult .location'),/node-02/);
    assert.equal(await page.getAttribute('#odAssistFab','aria-controls'),'fieldConsult');
    await click('#fieldConsult .conversation');
    await page.waitForSelector('#fieldConsult .consultPane');
    await click('.paneReturn');
    await click('#fieldConsult .close');
    await click('.consult-bar .review');
    await page.waitForSelector('#answer:enabled');
    const theme=dark?'dark':'light';
    assert.equal(await page.innerText('#analysisLabel'),'7日間');
    assert.match(await page.innerText('.coverage summary'),/18 \/ 168時間/);
    await shot(theme+'-consult');
    for(const [text,days] of [['乾く速さ',3],['急に変わった',1],['乾きやすくなった？',14],['肥料の影響',30],['過去９０日間の変化',90],['水やりの頻度',30]]){
      await page.fill('#question',text);
      await page.waitForSelector('#answer:enabled');
      assert.equal(await page.innerText('.graphPeriod'),days===1?'24時間':days+'日間');
      assert.match(await page.innerText('.coverage summary'),new RegExp('18 / '+days*24+'時間'));
    }
    await page.selectOption('#analysisPeriod','custom');
    await page.fill('#analysisDays','91');
    assert(await page.isDisabled('#answer'));
    await page.fill('#analysisDays','11');
    await page.waitForSelector('#answer:enabled');
    assert.equal(await page.innerText('.resolution'),'12時間平均');
    await page.selectOption('#analysisPeriod','90');
    await page.waitForSelector('#answer:enabled');
    assert.equal(await page.innerText('.resolution'),'24時間平均');
    assert(await page.locator('#measures .chart rect').count()>0);
    await page.setViewportSize({width:1030,height:667});
    const panel=page.locator('#fieldConsult');
    assert(await panel.evaluate(d=>d.scrollWidth<=d.clientWidth&&d.scrollHeight<=d.clientHeight));
    assert.equal(await page.locator('#measures .reading:visible').count(),7);
    assert(await page.locator('#measures').evaluate(d=>d.scrollHeight===d.clientHeight));
    await click('#fieldConsult .selectAll');
    assert.equal(await page.locator('#measures input:checked').count(),7);
    await click('#fieldConsult .selectAll');
    assert(await page.isDisabled('#answer'));
    for(const key of ['moist','temp','ph'])await click('#measures input[value="'+key+'"]');
    await page.fill('#question','書きかけの質問');
    await click('.topics button[data-key="temp"]');
    await click('.topics button[data-key=""]');
    assert.equal(await page.inputValue('#question'),'書きかけの質問');
    await page.setViewportSize({width:390,height:844});
    await page.waitForSelector('#fieldConsult .selection');
    assert.match(await page.innerText('#fieldConsult .selection'),/水分/);
    await click('#fieldConsult .expander');
    assert.equal(await page.locator('#measures .reading:visible').count(),7);
    assert(await panel.evaluate(d=>d.scrollWidth<=d.clientWidth));
    await page.setViewportSize({width:1440,height:850});
    await click('.topics button[data-key="moist"]');
    assert.match(await page.innerText('#fieldConsult .location'),/node-02/);
    assert.equal(await page.locator('#measures input:checked').count(),3);
    assert.equal(await page.locator('#measures input[value="salt"]').count(),0);
    await click('#measures input[value="moist"]');
    assert(await page.isDisabled('#answer'));
    await click('#fieldConsult .topics button[data-key="ph"]');
    await page.fill('#question','自由入力テスト');
    assert.equal(questions.length,dark?1:0);
    await click('#answer');
    await page.waitForSelector('#advice');
    const payload=questions.at(-1);
    assert.deepEqual(payload.metrics,['temp','ph']);
    assert.deepEqual(payload.dashboard_sample,{time:nodes[1].time,crop:nodes[1].cropLabel,values:{temp:nodes[1].values.temp,ph:nodes[1].values.ph}});
    assert.equal(payload.analysis_days,90);
    assert.match(await page.innerText('#fieldConsult .note'),/^90日間を指定 ・ 実測 /);
    assert.equal(payload.analysis_end_ms,1795118400000);
    assert.equal(payload.dashboard_node,'node-02');
    assert.equal(payload.question,'自由入力テスト');
    assert.equal(payload.use_rag,false);
    assert.equal(await page.locator('#advice b').count(),0);
    assert.match(await page.innerText('#advice .observation'), /<b>確認用/);
    await shot(theme+'-reply');
    await click('#back');
    assert.equal(await page.inputValue('#question'),'自由入力テスト');
    nodes[1].time=dark?'06:10:12':'06:05:12';
    nodes[1].values.temp+=1;
    await page.evaluate(()=>document.dispatchEvent(new Event('visibilitychange')));
    await page.waitForSelector('.refreshValues');
    assert(await page.isDisabled('#answer'));
    await click('.refreshValues');
    await page.waitForSelector('#answer:enabled');
    assert.equal(await page.inputValue('#question'),'自由入力テスト');
    assert.equal(await page.locator('#measures input:checked').count(),2);
    assert.equal(await page.inputValue('#analysisPeriod'),'90');
    await click('.weatherChoice');
    await page.waitForSelector('#wxWorkspace textarea');
    assert.equal(await page.inputValue('#wxWorkspace textarea'),'自由入力テスト');
    assert.match(await page.innerText('#wxWorkspace'),/90日間/);
    assert.doesNotMatch(await page.innerText('#wxWorkspace'),/塩分/);
    assert.equal(await page.locator('#wxWorkspace select').first().inputValue(),'node-02');
    await page.keyboard.press('Escape');
    assert.equal(await page.inputValue('#question'),'自由入力テスト');
    await page.keyboard.press('Escape');
  }
  target={provider:'openai',model:'cloud',local:false,endpoint:'https://example.test'};
  await page.setViewportSize({width:390,height:844});
  await click('.consult-bar .change');
  await page.waitForSelector('#fieldConsult .cloud');
  assert(await page.isDisabled('#answer'));
  assert(await page.locator('#fieldConsult').evaluate(d=>d.scrollWidth<=d.clientWidth));
  await click('#fieldConsult .cloud input');
  assert(!await page.isDisabled('#answer'));
  await page.keyboard.press('Escape');
  await page.setViewportSize({width:1366,height:720});
  await visit(true);
  const pick=k=>'#favoritesList input[value="'+k+'"]';
  await click('#editFavorites');
  await shot('favorites');
  assert.equal(await page.locator('#favoritesList input').count(),16);
  assert.equal(await page.locator('#favoritesList b').count(),0);
  assert(await page.isDisabled(pick('illuminance')));
  await click(pick('air-temp'));
  await click(pick('illuminance'));
  await click('#favoritesSave');
  await visit(false);
  assert.equal(await page.locator('.latest-item').count(),8);
  assert.match(await page.innerText('[data-metric="illuminance"]'),/0/);
  await click('.map-tiles [data-node="node-02"]');
  await page.waitForFunction(()=>document.querySelector('.trend .card-meta').textContent.includes('node-02'));
  assert.equal(calls.at(-1),'node-02');
  assert.match(await page.innerText('[data-metric="salt"]'),/非対応/);
  await click('.map .card-head button');
  await click('.map-node[data-node="node-01"]');
  await click('#editFavorites');
  await click('#favoritesDefault');
  await page.keyboard.press('Escape');
  assert(await page.isVisible('[data-metric="illuminance"]'));
  await click('#editFavorites');
  await click('#favoritesDefault');
  await click('#favoritesSave');
  assert(await page.isVisible('[data-metric="air-temp"]'));
  await click('#showWeather');
  await page.waitForSelector('#weatherStatus button');
  await page.keyboard.press('Escape');
  nodes=Array.from({length:13},(_,i)=>node(i+1,16));
  await visit(false);
  await layout(1120,620,'many');
  await click('.map-pager button:last-child');
  await click('.map-tiles button');
  assert.match(await page.innerText('.data .card-meta'),/node-013/);
  nodes=[]; alerts=[];
  await visit(false);
  assert(await page.isDisabled('#editFavorites'));
  await layout(1120,620,'empty');
  pcOnly=true;
  await visit(true);
  await layout(1120,620,'pc-only');
  pcOnly=false;
  nodes=[node(1,7)];
  await visit(false);
  await layout(1366,720,'seven');
  await page.waitForSelector('.band-comparison');
  assert.match(await page.innerText('.band-comparison'),/6.4–7.0/);
  await page.setViewportSize({width:320,height:740});
  await click('#editFavorites');
  await page.uncheck(pick('temp'));
  await click('#favoritesSave');
  await page.reload();
  await page.waitForSelector('#latestMetrics [data-metric="moist"]');
  assert.equal(await page.locator('.latest-item').count(),6);
  assert.equal(await page.locator('#latestMetrics [data-metric="temp"]').count(),0);
  assert.equal(await page.evaluate(()=>localStorage.getItem('tanokami.consult.v1')),null);
  documents.push({id:5,name:'水やりメモ',enabled:true,chunk_count:1},{id:7,name:'栽培手順',enabled:true,chunk_count:2},
    {id:8,name:'無効',enabled:false,chunk_count:1});
  target={provider:'unsloth',model:'test',local:true};
  await page.setViewportSize({width:1030,height:667});
  await visit(true);
  await click('#odAssistFab');
  await page.waitForSelector('#answer:enabled');
  await click('.sources');
  await click('.sourceTabs [value=manual]');
  assert(await page.isDisabled('.paneAction'));
  assert.equal(await page.locator('.docChoices input').count(),2);
  await page.locator('.docChoices input').last().check();
  await shot('manual-sources');
  await click('.paneAction');
  const upload=(name,text)=>page.setInputFiles('#consultFiles',{name,mimeType:'text/plain',buffer:Buffer.from(text)});
  await upload('bad.pdf','unsupported');
  await page.getByText(/添付できません/).waitFor();
  const pdfPage=await page.context().browser().newPage({locale:'ja-JP'});
  await pdfPage.setContent('<div style="break-after:page">栽培資料</div><p>水やりの手順</p>');
  const pdfFile={name:'手順.pdf',mimeType:'application/pdf',buffer:await pdfPage.pdf()};
  await pdfPage.close();
  await upload('土.md','添付だけの本文');
  await page.waitForSelector('.fileChips button');
  await page.setInputFiles('#consultFiles',pdfFile);
  await page.locator('.fileChips button').nth(1).waitFor();
  await page.fill('#question','来週の水やりは？');
  await page.check('#keepChat');
  await click('#answer');
  await page.waitForSelector('#advice');
  const c=questions.at(-1).consultation;
  assert.deepEqual(c.document_ids,[7]);
  assert.equal(c.attachments[0].text,'添付だけの本文');
  assert.equal(await page.locator('.sourceRefs em').count(),0);
  assert.match(await page.innerText('.sourceRefs'),/資料<em>.*2ページ/);
  assert.equal(c.attachments[1].pages,2);
  assert.match(c.attachments[1].text,/\f.*水やり/);
  assert.equal(c.attachments[1].content_base64,undefined);
  assert.doesNotMatch(await page.evaluate(()=>JSON.stringify(localStorage)),/添付だけの本文/);
  await click('#follow');
  await page.locator('.fileChips button').last().click();
  await click('.fileChips button');
  await page.fill('#question','昨日と比較して');
  await click('#answer');
  await page.waitForSelector('#advice');
  assert.equal(questions.at(-1).consultation.turns[0].question,'来週の水やりは？');
  await click('#fieldConsult .close');
  await visit(false);
  await click('#odAssistFab');
  await page.waitForSelector('#answer:enabled');
  await click('#fieldConsult .conversation');
  await shot('chat-history');
  await click('.chatRow .quiet');
  await page.waitForSelector('.prior[open]');
  assert.match(await page.innerText('.prior'),/昨日と比較して/);
  assert.match(await page.innerText('.libraryStatus'),/再添付/);
  await page.fill('#question','現在は？');
  await click('#answer');
  await page.waitForSelector('#advice');
  assert.equal(questions.at(-1).consultation.turns.length,2);
  assert.deepEqual(questions.at(-1).consultation.attachments,[]);
  await click('#fieldConsult .conversation');
  page.once('dialog',d=>d.accept());
  await click('.removeChat');
  assert.equal(await page.locator('.chatRow').count(),0);
  await click('.paneReturn');
  await click('#fieldConsult .close');
  await click('#odAssistFab');
  await click('#answer');
  await page.waitForSelector('#advice');
  assert.deepEqual(questions.at(-1).consultation.document_ids,[5,7]);
  assert.deepEqual(questions.at(-1).consultation.turns,[]);
  await click('#follow');
  await click('.sources');
  await click('.sourceTabs [value=off]');
  await click('.paneAction');
  if(await page.locator('#measures input:checked').count()!==7)await click('#fieldConsult .selectAll');
  await click('#fieldConsult .selectAll');
  await page.fill('#question','用語を説明して');
  await page.check('.without input');
  await click('#answer');
  await page.waitForSelector('#advice');
  assert.equal(questions.at(-1).dashboard_node,'');
  assert.equal(questions.at(-1).use_sensors,false);
  assert.equal(await page.textContent('#fieldConsult .note'),'');
  assert.equal(questions.at(-1).use_rag,false);
  assert(!questions.at(-1).dashboard_sample);
  await click('#fieldConsult .close');
  await page.evaluate(()=>localStorage.setItem('tanokami.assistant.v1',JSON.stringify({messages:[
    {role:'user',text:'以前の質問'},{role:'assistant',text:'以前の回答'}]})));
  await click('#odAssistFab');
  await click('.conversation');
  await click('.chatRow .quiet');
  assert.match(await page.innerText('.prior'),/以前の回答/);
  assert(languages.length && languages.every(value=>value==='ja'));
  await page.evaluate(()=>localStorage.setItem('tanokami.language.v1','en'));
  await visit(true);
  await page.setViewportSize({width:1366,height:820});
  await click('#odAssistFab');
  await page.waitForSelector('#answer:enabled');
  assert.equal(await page.innerText('#consultTitle'), 'Ask AI');
  assert.equal(await page.innerText('.plant'), 'ほうれん草');
  assert.doesNotMatch(await page.inputValue('#question'), /[ぁ-ヿ一-龯]/);
  await page.fill('#question','How did soil moisture change over the last 3 weeks?');
  await page.waitForSelector('#answer:enabled');
  assert.equal(await page.innerText('#analysisLabel'), '21 days');
  await click('#answer');
  await page.waitForSelector('#advice');
  assert.equal(languages.at(-1),'en');
  assert.equal(questions.at(-1).analysis_days,21);
  assert.match(await page.innerText('#advice'), /試験用の回答です/);
  assert.deepEqual(errors,[]);
  console.log('OK light/dark layouts, 16 metrics, zero, unsupported, persistence, cancel/reset, map, empty, weather off');
}
(async()=>{
  const browser=await chromium.launch({executablePath:process.env.CHROME_PATH||'C:/Program Files/Google/Chrome/Application/chrome.exe'});
  try {await check(browser);} finally {await browser.close();}
})().catch(e=>{console.error(e);process.exitCode=1;});
