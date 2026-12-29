// node tests/weather_browser.cjs — use the Web Serial build's Playwright dependency.
const assert = require('node:assert/strict');
const path = require('node:path');
const {chromium} = require('../webflash/node_modules/playwright-core');
const root = path.resolve(__dirname, '../mockup');
const origin = 'https://127.0.0.1:8443';
const providers = [
  {id:'open-meteo',name:'Open-Meteo',commercial:false,needs_key:false},
  {id:'weatherapi',name:'WeatherAPI.com',commercial:true,needs_key:true}
];
async function check(browser, theme, width) {
  const page = await browser.newPage({locale:'ja-JP',viewport:{width,height:850},geolocation:{latitude:36.2421,longitude:137.9782},permissions:['geolocation']});
  const errors = [], writes = [];
  page.setDefaultTimeout(4000);
  page.on('console', m => {if(m.type()==='error') errors.push(m.text());});
  page.on('pageerror', e => errors.push(e.message));
  page.on('dialog', d => d.accept());
  let status = {version:0,providers,provider:'',usage:''}, current = {state:'off'}, mode = 'windows';
  const capabilities={'open-meteo':{history_days:7,hourly_rain:true,cloud_ai:true},weatherapi:{history_days:1}};
  const target={endpoint:'http://127.0.0.1:1234/v1',model:'試験モデル',provider:'lmstudio',local:true};
  const hour=3600000, start=Math.floor(Date.now()/hour)*hour-24*hour;
  const iso=ms=>new Date(ms).toISOString();
  const points=Array.from({length:24},(_,i)=>({start_at:iso(start+i*hour),end_at:iso(start+(i+1)*hour),
    condition:i<3?'rain':'cloudy',temperature_c:15+Math.sin(i/3)*3,humidity_pct:80-i,wind_ms:1.2,probability_pct:i<3?70:10,precipitation_mm:i<3?1:0}));
  let sends=0;
  await page.route('**/*', route => {
    const r = route.request(), url = new URL(r.url());
    assert.equal(url.origin,origin);
    const p = url.pathname;
    if (!p.startsWith('/api/')) return route.fulfill({path:path.join(root,path.basename(p))});
    if (p.endsWith('/settings')) return route.fulfill({headers:{'X-Tanokami-Management':mode},json:{farm:{farm_name:'試験'},crops:[]}});
    if (p.endsWith('/data.js')) return route.fulfill({contentType:'text/javascript',body:'window.TANOKAMI_DATA = {"nodes":[]};'});
    if (p.endsWith('/nodes')) return route.fulfill({json:{nodes:[{display_id:'node-01',device_id:'soil-node-01',crop_label:'トマト',values:{soil_moisture_pct:21}}]}});
    if(p==='/api/v1/history')return route.fulfill({json:{points:points.map((v,i)=>({ts:v.start_at,soil_moisture_pct:35-i/3}))}});
    if (p.endsWith('/llm/chat')){
      sends++;
      assert.deepEqual(r.postDataJSON(),{weather_preview_id:'once',weather_consent:true});
      return route.fulfill({json:{answer:'### 試験用回答\n- **例** <img src=x>',used_weather:true,weather_periods:['current'],weather_provider:'open-meteo'}});
    }
    if (!p.includes('/weather/')) return route.fulfill({json:{nodes:[],points:[],alerts:[],readings:1}});
    assert.equal(r.headers()['x-tanokami-ui'],'1');
    assert.equal(r.method(),'POST');
    const body = r.postDataJSON();
    writes.push(body);
    switch(path.basename(p)) {
      case 'status': return route.fulfill({json:{...status,capabilities,target}});
      case 'forecast':
      case 'history':
        return route.fulfill({json:{version:status.version,provider:status.provider,points,start_at:iso(start),end_at:iso(start+24*hour),count:24,total_mm:3,state:'fresh',fetched_at:iso(Date.now()),expires_at:iso(Date.now()+hour)}});
      case 'preview':
        return route.fulfill({json:{target,preview_id:'once',content:'試験用の気象要約',source:status.provider,system:'指示',expires_at:iso(Date.now()+300000),retain_until:iso(Date.now()+hour)}});
      case 'search': return route.fulfill({json:{choices:[{label:'長野県 松本市',id:'city1'}]}});
      case 'save':
        status = {providers,usage:body.usage,provider:body.provider,version:status.version+1,has_key:!!body.api_key,label:'長野県 松本市'};
        Object.assign(status,{forecast_enabled:body.forecast_enabled,history_enabled:body.history_enabled});
        current = {state:'fresh',version:status.version,forecast_enabled:status.forecast_enabled,provider:body.provider,label:status.label,kind:'model',time_kind:'valid',valid_at:'2026-12-23T03:00:00Z',
          values:{condition:'clear',temperature_c:0,humidity_pct:null,wind_ms:1,precipitation_mm:0,interval_seconds:900}};
        return route.fulfill({json:{status,current}});
      case 'current': return route.fulfill({json:current});
      case 'disable': current = {state:'off'}; return route.fulfill({json:{}});
      default: throw Error('Unexpected operation');
    }
  });
  const visit = name => page.goto(origin + '/' + name + theme + '.html');
  const visible = selector => page.locator(selector).waitFor();
  const click = selector => page.locator(selector).click();
  const shot = name => process.env.WEATHER_SCREENSHOTS ? page.screenshot({path:'logs/tmp/weather-'+name+theme+'.png'}) : null;
  const saved = () => page.getByText(/保存しました。概要/).waitFor();
  try {
    await visit('settings');
    await click('#openWeather');
    await page.selectOption('#wxUsage','noncommercial');
    await page.evaluate(() => {
      Object.defineProperty(navigator,'geolocation',{configurable:true,value:{getCurrentPosition:(_,fail)=>fail()}});
    });
    await page.selectOption('#wxSource','browser');
    await click('#wxLocate');
    await page.getByText(/現在地を取得できません/).waitFor();
    await page.selectOption('#wxSource','city');
    await page.fill('#wxName','松本');
    await click('#wxSearch');
    await page.getByText(/送信内容を確認し/).waitFor();
    assert.equal(writes.length,1);
    await page.check('#wxFuture');
    await page.check('#wxPast');
    await page.check('#wxConsent');
    await click('#wxSearch');
    await visible('#wxChoices');
    await shot('settings');
    await click('#weatherDialog [type=submit]');
    await saved();
    assert.equal(writes.at(-1).candidate_id,'city1');
    await visit('index');
    assert.equal(await page.isVisible('#weatherPanel'),false);
    await click('#showWeather');
    await visible('#weatherPanel');
    const text = () => page.innerText('#weatherPanel');
    assert.match(await text(),/0 ℃/);
    assert.match(await text(),/0 mm/);
    assert.match(await text(),/—/);
    assert.equal(await page.locator('#weatherPanel').evaluate(p => p.scrollWidth<=p.clientWidth),true);
    await visible('.wx-hours');
    assert.equal(await page.locator('.wx-hour:visible').count(),6);
    await shot('panel');
    const first = await page.locator('.wx-hour:visible').first().innerText();
    assert.equal(await page.locator('.wx-periods button').count(),4);
    await click('.wx-periods button:last-child');
    assert.equal(await page.locator('.wx-hour:visible').count(),6);
    assert.notEqual(await page.locator('.wx-hour:visible').first().innerText(),first);
    await page.keyboard.press('Escape');
    assert.equal(await page.isVisible('#weatherOverview'),false);
    await click('#showWeather');
    await visible('.wx-hours');
    await page.getByLabel('概要にも天気を表示して更新する').check();
    await page.mouse.click(1,1);
    await page.waitForFunction(()=>document.querySelector('#showWeather').textContent.includes('0°C'));
    await click('#showWeather');
    await page.getByLabel('概要にも天気を表示して更新する').uncheck();
    await page.keyboard.press('Escape');
    await page.waitForFunction(()=>document.querySelector('#showWeather').textContent.trim()==='天気');
    assert.equal(await page.isVisible('#weatherOverview'),false);
    await visit('history');
    await click('#wxCompare');
    await click('#wxWorkspace .wx-main');
    await visible('#wxWorkspace canvas');
    await shot('chart');
    await click('#wxWorkspace header button');
    await click('#odAssistFab');
    await click('#fieldConsult .weatherChoice');
    await page.fill('#wxWorkspace textarea','相談テスト専用');
    await page.locator('#wxWorkspace input[type=checkbox]').last().check();
    await shot('chat');
    await click('#wxWorkspace .wx-main');
    await visible('#wxWorkspace .wx-review details:first-of-type summary');
    await shot('review');
    assert.equal(await page.isVisible('#wxWorkspace pre'),false);
    assert.match(await page.innerText('#wxWorkspace .wx-review'),/相談テスト専用/);
    await click('#wxWorkspace .wx-review details:first-of-type summary');
    await visible('#wxWorkspace pre');
    assert.equal(sends,0);
    await click('#wxWorkspace .wx-main');
    await visible('#wxWorkspace .wx-answer');
    assert.equal(sends,1);
    assert.equal(await page.innerText('.wx-answer h3'),'試験用回答');
    assert.equal(await page.innerText('.wx-answer li strong'),'例');
    assert.equal(await page.locator('.wx-answer img').count(),0);
    assert.doesNotMatch(await page.evaluate(()=>JSON.stringify(localStorage)),/相談テスト専用|試験用回答|試験用の気象要約/);
    await click('#wxWorkspace header button');
    if (await page.getAttribute('#odAssistFab','aria-expanded')==='true') await click('#fieldConsult .close');
    await page.locator('#odAssistFab[aria-expanded="false"]').waitFor({state:'attached'});
    await visit('index');
    assert.equal(await page.isVisible('#weatherPanel'),false);
    await click('#showWeather');
    await visible('#weatherPanel');
    await click('#weatherPanel button');
    await page.selectOption('#wxUsage','commercial');
    assert.equal(await page.locator('#wxProvider option').count(),1);
    await page.fill('#wxKey','test-input');
    await page.check('#wxConsent');
    await click('#weatherDialog [type=submit]');
    await saved();
    assert.equal(writes.at(-1).source,'saved');
    assert.equal(writes.at(-1).provider,'weatherapi');
    await click('#wxClose');
    await click('#weatherPanel button');
    await page.selectOption('#wxSource','browser');
    await click('#wxLocate');
    await page.getByText(/この位置を登録/).waitFor();
    await page.check('#wxConsent');
    await click('#weatherDialog [type=submit]');
    await saved();
    assert.equal(writes.at(-1).reuse_key,true);
    assert.equal(writes.at(-1).lat,36.24);
    assert.equal(writes.at(-1).lon,137.98);
    current = {...current,kind:'regional',time_kind:'updated',state:'stale',label:'<b>試験地点</b>',values:{wind_ms:1}};
    await visit('index');
    assert.equal(await page.isVisible('#weatherPanel'),false);
    await click('#showWeather');
    await visible('#weatherPanel');
    assert.match(await text(),/前回の天気/);
    assert.match(await text(),/WeatherAPI.com/);
    assert.doesNotMatch(await text(),/降水量/);
    assert.equal(await page.locator('#weatherPanel b').count(),0);
    current = {...current,state:'unavailable',values:null,needs_attention:true};
    await visit('index');
    assert.equal(await page.isVisible('#weatherPanel'),false);
    await click('#showWeather');
    await visible('#weatherPanel');
    assert.match(await text(),/キーと利用枠/);
    assert.doesNotMatch(await text(),/m\/s/);
    await click('#weatherPanel button');
    await click('#wxDisable');
    await page.getByText(/停止しました/).waitFor();
    assert.equal(await page.isVisible('#weatherPanel'),false);
    mode='api-key';
    const count=writes.length;
    await visit('settings');
    assert.equal(await page.isVisible('#openWeather'),false);
    await visit('index');
    await page.waitForLoadState('networkidle');
    assert.equal(writes.length,count);
    assert.deepEqual(errors,[]);
    console.log('OK',theme||'light',width);
  } catch (e) {
    await shot('error');
    console.error(errors,await page.locator('#wxMessage,#wxWorkspace p[role=status]').allTextContents());
    throw e;
  } finally {await page.close();}
}
(async()=>{
  const browser=await chromium.launch({executablePath:process.env.CHROME_PATH||'C:/Program Files/Google/Chrome/Application/chrome.exe'});
  try {await check(browser,'',1440); await check(browser,'-dark',390);}
  finally {await browser.close();}
})().catch(e=>{console.error(e);process.exitCode=1;});
