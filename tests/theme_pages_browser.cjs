// node --test tests/theme_pages_browser.cjs (CHROME_PATH can select a local Chrome)
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const {after, before, test} = require('node:test');
const {pathToFileURL} = require('node:url');
const vm = require('node:vm');
const {chromium} = require('../webflash/node_modules/playwright-core');

const mockup = path.resolve(__dirname, '../mockup');
const sensorModels = JSON.parse(fs.readFileSync(path.join(mockup, '../go/internal/config/sensor_models.json'), 'utf8'));
const origin = 'https://receiver.test';
const seed = {window: {}};
vm.runInNewContext(fs.readFileSync(path.join(mockup, 'field-data.js'), 'utf8'), seed);
let browser;
before(async () => { browser = await chromium.launch({executablePath: process.env.CHROME_PATH || undefined}); });
after(async () => { if (browser) await browser.close(); });

async function openPage(t, expectedConsole = [], locale = 'ja-JP') {
  const page = await browser.newPage({locale});
  page.setDefaultTimeout(6000);
  const errors = [];
  page.on('pageerror', err => errors.push(err.message));
  page.on('console', msg => { if (msg.type() === 'error') errors.push(msg.text()); });
  t.after(async () => { await page.close(); assert.deepEqual(errors, expectedConsole); });
  return page;
}

// Serve the actual HTML/JS, with all API calls contained in this browser context.
async function receiver(page) {
  const data = structuredClone(seed.window.TANOKAMI_DATA);
  data.nodes = data.nodes.slice(0, 2);
  Object.assign(data.nodes[1], {bed: '東 & 西', status: 'offline', quality: '未受信', time: '—', values: {}});
  const state = {
    writes: [], configReads: 0, data,
    settings: {farm: {farm_name: '試験圃場', default_crop: 'spinach', interval_minutes: 17, map_rows: 6, map_cols: 7},
      crops: [{crop: 'spinach', label: 'ほうれん草', ranges: {moist: [30, 35], temp: [10, 25], ph: [5, 7], ec: [150, 800]}}]},
    llm: {settings: {provider: 'openai', mode: 'cloud'}, key_configured: {openai: true}, documents: []},
    alerts: [1, 2, 3].map(id => ({id, device_id: 'soil-node-01', title: '試験通知' + id,
      detail: 'QA', type: 'moist_low', severity: '注意', state: 'unconfirmed', detected_at: '2026-12-01T02:00:00Z'})),
    points: [31, 32, null, 35, 36].map((value, i) => ({ts: '2026-12-01T0' + i + ':00:00Z',
      count: value == null ? 0 : 1, soil_moisture_pct: value, soil_temperature_c: null}))
  };
  await page.route('**/*', async route => {
    const req = route.request();
    const url = new URL(req.url());
    assert.equal(url.origin, origin);
    const name = url.pathname;
    if (!name.startsWith('/api/')) return route.fulfill({path: path.join(mockup, path.basename(name))});
    const method = req.method();
    const body = req.postDataJSON();
    // These POST endpoints only query the local USB registration state.
    if (name === '/api/v1/usb/gateway-list' || name === '/api/v1/usb/status') {
      assert.equal(method, 'POST');
      assert.deepEqual(body, {});
      return route.fulfill({json: name.endsWith('/status') ? {stage:''} : {gateways:[]}});
    }
    if (method !== 'GET') state.writes.push({method, name, body});
    const json = value => route.fulfill({json: value});
    switch (name) {
      case '/api/v1/health': return json({ok:true, readings:state.readings || 2});
      case '/api/v1/data.js':
        return route.fulfill({contentType: 'text/javascript', body: 'window.TANOKAMI_DATA = ' + JSON.stringify(data) + ';'});
      case '/api/v1/history': return json({points: state.points, measurements:state.measurements, end_ms: url.searchParams.has('chart') ? 1796101200000 : undefined});
      case '/api/v1/alerts': return json({alerts: state.alerts});
      case '/api/v1/nodes': return json({nodes: data.nodes.map(n => ({display_id: n.id, device_id: 'soil-' + n.id, bed: n.bed}))});
      case '/api/v1/sensor-types': return json({sensor_types: data.sensorTypes});
      case '/api/v1/sensor-models': return json(sensorModels);
      case '/api/v1/calibrations': return json({calibrations: []});
      case '/api/v1/settings': return json(state.settings);
      case '/api/v1/settings/farm':
        Object.assign(state.settings.farm, body);
        return json({...state.settings, applied: {note: '試験間隔を適用しました'}});
      case '/api/v1/settings/crops':
        state.settings.crops = [body];
        return json(state.settings);
      case '/api/v1/llm/config':
        if (method === 'GET') state.configReads++;
        else if (body.embedding) state.llm.settings.embedding=body.embedding;
        return json(state.llm);
      case '/api/v1/llm/chat':
        return json({answer:'鉢土を確認してください。',model:'fixture',provider:'unsloth',citations:[]});
      case '/api/v1/llm/reindex':
        for (const d of state.llm.documents) d.vector_count=d.chunk_count;
        return json({documents:[{embedded:true}]});
      case '/api/v1/llm/test':
        if(body.embedding)return json({ok:true, dimension:768});
        if(body.provider==='lmstudio'&&body.models_only)return json({ok:true,models:['chat-model','embed-test']});
        assert.equal(body.provider, 'unsloth');
        return json({ok: true, method: 'models', model: 'loaded/fixture', models: ['loaded/fixture'], model_available: true});
      case '/api/v1/llm/documents':
        const doc = {id: 7, kind: 'url', name: body.name, enabled: true};
        state.llm.documents.push(doc);
        return json({document: doc});
      default:
        const ack = name.match(/^\/api\/v1\/alerts\/(\d+)\/ack$/);
        assert.ok(ack, 'Unexpected request: ' + name);
        state.alerts.find(a => a.id === Number(ack[1])).state = body.state;
        return json({ok: true});
    }
  });
  return state;
}

test('display language is local, persists across all pages and preserves form values', async t => {
  const page = await openPage(t, [], 'en-US');
  const state = await receiver(page);
  const go = name => page.goto(origin + '/' + name + '.html');
  const change = value => Promise.all([page.waitForEvent('load'), page.selectOption('#displayLanguage', value)]);
  await go('settings');
  assert.equal(await page.inputValue('#displayLanguage'), 'auto');
  assert.equal(await page.getAttribute('html', 'lang'), 'en');
  assert.equal(await page.inputValue('#interval'), '17分');
  assert.equal(await page.innerText('#interval option:checked'), '17 min');
  assert.equal(await page.innerText('#crop option:checked'), 'ほうれん草');
  await change('ja');
  await go('settings-dark');
  assert.equal(await page.inputValue('#displayLanguage'), 'ja');
  assert.equal(await page.getAttribute('html', 'lang'), 'ja');
  await change('en');
  for (const name of ['index','history','alerts','devices','sensors','llm','settings']) {
    for (const suffix of ['', '-dark']) {
      await go(name+suffix);
      assert.equal(await page.getAttribute('html','lang'), 'en');
      assert.doesNotMatch(await page.title(), /[ぁ-ヿ一-龯]/);
      assert.equal(await page.innerText('[data-goto="settings'+suffix+'.html"]'), 'Settings');
      if (name==='llm') {
        assert.match(await page.innerText('#llmLanguage'), /English/);
        assert.doesNotMatch(JSON.parse(await page.textContent('#llmPayload')).nodes, /[ぁ-ヿ一-龯]/);
        assert.equal(await page.inputValue('#llmTone'), '簡潔な箇条書き');
      }
    }
  }
  await go('sensor-setup');
  await page.fill('#modelSearch', 'illuminance');
  await page.locator('.model-card').first().waitFor();
  assert.match(await page.innerText('.model-card'), /BH1750/);
  await go('usb-setup');
  assert.equal(await page.getAttribute('html','lang'), 'en');
  assert.doesNotMatch(await page.title(), /[ぁ-ヿ一-龯]/);
  await page.locator('#pairMetric option[value="n"]').waitFor({state:'attached'});
  assert.equal(await page.textContent('#pairMetric option[value="n"]'), 'Nitrogen N (mg/kg)');
  assert.doesNotMatch(await page.textContent('#pairMetric'), /[ぁ-ヿ一-龯]/);
  assert.deepEqual(state.writes, []);
});

test('USB receipt link selects a registered child and distinguishes missing and zero', async t => {
  const page = await openPage(t);
  const state = await receiver(page);
  const child = state.data.nodes[1];
  Object.assign(child, {id: 'trial-node-02', status: 'online', quality: '正常', time: '09:05:00', values: {moist: null, temp: 0}});
  await page.goto(origin + '/usb-setup.html#node=soil-trial-node-02&transport=lora');
  await page.locator('#existingSetup > summary').click();
  await page.getByRole('link', {name: '子機の受信を確認する'}).click();
  const selected = page.locator('.device-card[aria-pressed="true"]');
  assert.equal(await selected.getAttribute('data-node'), child.id);
  assert.deepEqual(await selected.locator('.device-read strong').allTextContents(), ['—', '0.0°C']);
  assert.equal(await page.locator('#detailTime').innerText(), child.time);
  assert.deepEqual(state.writes, []);

  state.data.sensorTypes.push({key: 'illuminance', name: '照度', unit: 'lx', units: ['lx'], calDays: 0});
  child.sensors = [{type: 'illuminance'}];
  child.values.illuminance = 850;
  child.sensorTimes = {illuminance: '2026-12-09T09:05:00+09:00'};
  await page.goto(origin + '/usb-setup.html?theme=dark#node=soil-trial-node-02&transport=lora&model=bh1750');
  await page.locator('#existingSetup > summary').click();
  await page.getByRole('link', {name: 'センサーの測定値を確認する'}).click();
  await page.waitForURL(origin + '/sensors-dark.html?node=soil-trial-node-02');
  await page.locator('#sensorDetailTitle').filter({hasText: child.id}).waitFor();
  assert.equal(await page.locator('#sensorDetailTitle').innerText(), child.id);
  assert.match(await page.locator('#sensorInstalled').innerText(), /照度\s+.+?\s+850(?:\.0+)?\s*lx/s);
  assert.deepEqual(state.writes, []);
});

for (const theme of ['', '-dark']) {
  const file = page => page + theme + '.html';
  test(file('settings') + ' keeps sample fields and simulated operations out of the receiver', async t => {
    const page = await openPage(t);
    const state = await receiver(page);
    state.alerts = [];
    state.data.nodes = [];
    state.points = [];
    state.settings.farm.default_crop = 'mint';
    Object.assign(state.data, {today:'2027-02-03',updated:'2027-02-03 12:34:00'});
    Object.assign(state.settings.farm,{area_text:'1,250 m²',planted_at:'2026-10-18',farm_note:'北区画は排水良好。南側は午後に強い日差しが入る。'});
    state.settings.crops = [{crop:'mint',label:'ミント',ranges:{},required:[],recommended:[]}];
    for (const name of ['index','devices','alerts','history','sensors','settings','llm']) {
      await page.goto(origin + '/' + file(name));
      await page.locator('.page').waitFor();
      await page.waitForFunction(() => document.querySelector('.site-text strong').textContent === '試験圃場');
      assert.doesNotMatch(await page.innerText('body'), /第一圃場|仮設定|デモ|11\/20 金|06:02:18|北区画|node-04|ほうれん草|リーフレタス|通信基盤|2026-11-20/);
      if (name === 'settings') {
        for (const id of ['area','farmNote','planted','moistMin','tempMax']) assert.equal(await page.inputValue('#'+id),'');
        await page.fill('#farmName','更新した圃場');
        await page.click('#saveBtn');
        await page.waitForFunction(()=>document.querySelector('#saveState').textContent.startsWith('最終保存'));
        assert.equal(state.settings.farm.farm_note,'');
        assert.equal(state.settings.farm.planted_at,null);
        assert.equal(state.settings.farm.area_text,'');
        state.settings.farm.farm_name='試験圃場';
      }
    }
    const suffix=theme?'?theme=dark':'';
    await page.goto(origin+'/sensor-setup.html'+suffix+'#model=soil-kit');
    await page.locator('#wire').waitFor();
    assert.equal(await page.isVisible('#startCheck'),false);
    await page.goto(origin+'/usb-setup.html'+suffix);
    assert.equal(await page.isVisible('.usb-demo'),false);
  });

  test(file('sensors') + ' writes profiles through the receiver and keeps a failed draft open', async t => {
    const page = await openPage(t, ['Failed to load resource: the server responded with a status of 422 (Unprocessable Entity)']);
    const state = await receiver(page);
    await page.goto(origin+'/'+file('sensors'));
    await page.click('#recordCal');
    assert.equal(await page.inputValue('#calBy'),'');
    await page.keyboard.press('Escape');
    await page.click('#addCrop');
    await page.fill('#cropName','ミント');
    assert.equal(await page.inputValue('#cropMoistMin'),'');
    await page.check('#cropRequiredChecks [value="temp"]');
    const fail = route=>route.fulfill({status:422,json:{detail:'保存できません'}});
    await page.route('**/api/v1/settings/crops',fail);
    await page.click('#cropForm [type=submit]');
    await page.locator('#cropError.show').waitFor();
    assert.equal(await page.inputValue('#cropName'),'ミント');
    assert.equal(await page.getByRole('button',{name:'ミント'}).count(),0);
    await page.unroute('**/api/v1/settings/crops',fail);
    await page.click('#cropForm [type=submit]');
    await page.locator('#cropDialog').waitFor({state:'hidden'});
    const created = state.writes.at(-1).body;
    assert.equal(created.label,'ミント');
    assert.deepEqual(created.ranges,{});
    assert.deepEqual(created.required,['temp']);
    await page.reload();
    await page.getByRole('button',{name:'ミント'}).click();
    await page.click('#editProfile');
    await page.check('#profileChecks [value="moist"]');
    await page.click('#profileForm [type=submit]');
    await page.locator('#profileDialog').waitFor({state:'hidden'});
    assert.equal(state.writes.at(-1).body.crop,created.crop);
    assert.deepEqual(state.writes.at(-1).body.required,['moist','temp']);
    assert(!Object.hasOwn(state.writes.at(-1).body,'ranges'));
  });

  test(file('devices') + ' keeps the selected node through alerts, sensors, refresh and history', async t => {
    const page = await openPage(t);
    const state = await receiver(page);
    const child = state.data.nodes[1];
    child.block = '北側';
    child.quality = '通信停止';
    child.time = '09:10:00';
    child.intervalMinutes = 5;
    state.alerts[1].device_id = 'soil-' + child.id;
    const selected = '?node=' + child.id;
    const devices = origin + '/' + file('devices');
    await page.goto(devices);
    await page.selectOption('#deviceBed', '北側');
    assert.equal(await page.innerText('#deviceDetailTitle'), child.id);
    await page.getByRole('button', {name:'一覧を更新'}).click();
    await page.waitForURL(devices + selected);
    assert.equal(await page.innerText('#deviceDetailTitle'), child.id);
    await page.locator('.detail-actions .btn-soft').click();
    await page.waitForURL(origin + '/' + file('sensors') + selected);
    await page.locator('#sensorDetailTitle').filter({hasText: child.id}).waitFor();
    await page.goto(devices + selected);
    await page.locator('#detailAlert button').click();
    await page.waitForURL(origin + '/' + file('alerts') + selected);
    await page.locator('[data-alert="2"].is-selected').waitFor();
    await page.locator('.alert-related [data-goto^="sensors"]').click();
    await page.waitForURL(origin + '/' + file('sensors') + selected);
    await page.locator('#sensorDetailTitle').filter({hasText: child.id}).waitFor();
    for (const [source, selector] of [['alerts','.alert-related'],['devices','.detail-actions']]) {
      await page.goto(origin + '/' + file(source) + selected);
      const request = page.waitForRequest(r => new URL(r.url()).pathname === '/api/v1/history');
      await page.locator(selector + ' [data-goto^="history"][data-goto*="?node="]').click();
      await page.waitForURL(origin + '/' + file('history') + selected);
      assert.equal(new URL((await request).url()).searchParams.get('device'), child.id);
      assert.equal(await page.inputValue('#chartNode'), child.id);
      await page.click('[data-export]');
      assert.equal(await page.innerText('#histExportNodeLabel'), child.id);
      assert(await page.isChecked('input[name="histExportTarget"][value="node"]'));
      await page.keyboard.press('Escape');
      await page.click('[data-chart-scope="all"]');
      await page.click('.series-table tr[data-node="node-01"]');
      assert.equal(await page.inputValue('#chartNode'), 'node-01');
      assert.equal(await page.getAttribute('[data-chart-scope="node"]', 'aria-pressed'), 'true');
    }
    await page.goto(origin + '/' + file('alerts') + selected);
    await page.locator('[data-alert="2"].is-selected').waitFor();
    await page.click('[data-filter="resolved"]');
    assert.equal(await page.isVisible('#alertDetailCard'), false);
    await page.click('[data-filter="all"]');
    await page.locator('[data-alert="1"]').click();
    assert.equal(await page.getAttribute('.alert-related [data-goto^="history"]','data-goto'),file('history') + '?node=node-01');
    assert.deepEqual(state.writes, []);
  });

  test(file('index') + ' hides examples on receiver errors and reloads actual data', async t => {
    const page = await openPage(t);
    await receiver(page);
    const paths = {index:'data.js',devices:'data.js',sensors:'data.js',history:'nodes',alerts:'nodes',settings:'settings',llm:'llm/config'};
    for (const [name,path] of Object.entries(paths)) {
      const api = '**/api/v1/'+path+(['history','index'].includes(name)?'?catalog=1':'');
      await page.route(api, r => r.fulfill({json:{}}));
      await page.goto(origin + '/' + file(name));
      await page.locator('#receiverError [role=alert]').waitFor();
      assert.equal(await page.isVisible('.page'),false);
      await page.unroute(api);
      await page.getByRole('button',{name:'再読み込み'}).click();
      await page.locator('.page').waitFor();
      await page.waitForFunction(() => window.TANOKAMI_LIVE || window.TANOKAMI_SETTINGS_LIVE || window.TANOKAMI_LLM_LIVE);
    }
  });
  test(file('index') + ' avoids scripted answers if AI settings cannot be loaded', async t => {
    const page = await openPage(t);
    const state = await receiver(page);
    await page.route('**/api/v1/llm/config', r => r.fulfill({json:{}}));
    await page.goto(origin + '/' + file('index'));
    await page.click('#odAssistFab');
    await page.fill('#question','今の水分は？');
    await page.getByText('接続先を確認できません',{exact:true}).waitFor();
    assert(await page.isDisabled('#answer'));
    assert.equal(state.writes.length,0);
    assert.doesNotMatch(await page.innerText('#fieldConsult #advice'),/node-04|32.5%/);
  });
  test(file('llm') + ' saves a separate embedding provider and reindexes existing documents',async t=>{
    const page=await openPage(t);
    const state=await receiver(page);
    state.llm.settings={provider:'unsloth',model:'chat-fixture',mode:'local',embedding:{provider:'off',endpoint:'',model:''}};
    state.llm.providers={unsloth:{mode:'local',models:[],label:'Unsloth Studio',endpoint:'http://127.0.0.1:8888/v1'},lmstudio:{label:'LM Studio',auth:false,endpoint:'http://127.0.0.1:1234/v1',embedding_model:'embed-1'}};
    state.llm.documents=[{id:1,enabled:true,name:'テスト資料',chunk_count:3,vector_count:0}];
    await page.goto(origin+'/'+file('llm'));
    await page.click('#ragOpen');
    await page.selectOption('#ragProvider','lmstudio');
    await page.click('#ragDiscover');
    await page.selectOption('#ragSelect','embed-test');
    await page.click('#ragTest');
    await page.getByText(/接続成功.*768/).waitFor();
    if(process.env.DASHBOARD_SCREENSHOTS)await page.locator('#ragDialog').screenshot({path:'logs/tmp/hybrid-'+file('llm')+'.png'});
    await page.click('#ragSave');
    await page.waitForSelector('#ragReindex:enabled');
    assert.equal(state.llm.settings.provider,'unsloth');
    assert.equal(state.llm.settings.embedding.model,'embed-test');
    assert.match(await page.innerText('#ragSummary'),/要再索引/);
    page.once('dialog',d=>d.accept());
    await page.click('#ragReindex');
    await page.getByText('再索引が完了しました。').waitFor();
    assert.doesNotMatch(await page.innerText('#ragSummary'),/要再索引/);
    await page.setViewportSize({width:390,height:844});
    assert(await page.locator('#ragDialog').evaluate(d=>d.scrollWidth<=d.clientWidth));
    await page.fill('#ragEndpoint','https://example.test/v1');
    assert(await page.isDisabled('#ragSave'));
    await page.check('#ragConsent');
    assert(await page.isEnabled('#ragSave'));
    await page.click('#ragCancel');
  });
  test(file('llm') + ' discovers the local Unsloth model and preserves LM Studio options', async t => {
    const page = await openPage(t);
    const state = await receiver(page);
    Object.assign(state.llm.settings, {provider:'lmstudio',mode:'local',model:'previous',reasoning_effort:'low'});
    state.llm.providers = {unsloth:{mode:'local',label:'Unsloth Studio',endpoint:'http://127.0.0.1:8888/v1',models:[],auth:false}};
    await page.goto(origin + '/' + file('llm'));
    await page.selectOption('#llmProvider','unsloth');
    assert.equal(await page.inputValue('#llmEndpoint'),'http://127.0.0.1:8888/v1');
    assert.equal(await page.inputValue('#llmModel'),'');
    assert.ok(!await page.isVisible('#llmEffort'));
    assert.ok(!await page.isVisible('#llmKey'));
    await page.click('#llmDiscover');
    await page.waitForFunction(() => document.querySelector('#llmModel').value === 'loaded/fixture');
    assert.equal(state.writes.length,1);
    assert.equal(state.writes[0].body.model,'');
    assert.equal(state.writes[0].body.models_only,true);
    assert.equal(await page.inputValue('#llmModelChoice'),'loaded/fixture');
    assert.ok(!await page.isVisible('#llmModel'));
    await page.route('**/api/v1/llm/test', route=>route.fulfill({json:{ok:true,models:['one','two','two']}}));
    await page.click('#llmDiscover');
    await page.selectOption('#llmModelChoice','two');
    assert.equal(await page.inputValue('#llmModel'),'two');
    assert.equal(await page.locator('#llmModelChoice option[value=two]').count(),1);
    await page.selectOption('#llmModelChoice',{label:'モデル名を手入力…'});
    await page.fill('#llmModel','custom');
    await page.selectOption('#llmModelChoice','loaded/fixture');
    assert.equal(await page.inputValue('#llmModel'),'loaded/fixture');
    await page.fill('#llmEndpoint','http://127.0.0.1:8889/v1');
    assert.equal(await page.inputValue('#llmModel'),'');
    assert.doesNotMatch(await page.textContent('#llmModelChoice'),/fixture/);
    assert.equal(state.writes.length,1);
    await page.selectOption('#llmProvider','lmstudio');
    assert.equal(await page.inputValue('#llmModel'),'previous');
    assert.ok(await page.isVisible('#llmEffort'));
    assert.equal(await page.inputValue('#llmEffort'),'low');
  });
  test(file('llm') + ' previews the edited prompt without saving or inventing sources', async t => {
    const page = await openPage(t);
    const state = await receiver(page);
    Object.assign(state.llm.settings, {model:'fixture',prompt:'元の指示'});
    await page.goto(origin + '/' + file('llm'));
    await page.fill('#llmPrompt','手順を先に教えてください。');
    await page.click('#llmPreview');
    await page.locator('#llmPreviewAnswer').filter({hasText:'鉢土'}).waitFor();
    assert.doesNotMatch(await page.innerText('#llmPreviewAnswer'),/参照資料|チャンク/);
    assert.equal(state.writes.length,1);
    assert.equal(state.writes[0].name,'/api/v1/llm/chat');
    assert.equal(state.writes[0].body.prompt,'手順を先に教えてください。');
    assert.doesNotMatch(state.writes[0].body.question,/文献助言/);
  });
  test(file('llm') + ' saves latest plus trends and can return to latest only', async t => {
    const page = await openPage(t);
    const state = await receiver(page);
    state.llm.supports_sensor_trends = true;
    Object.assign(state.llm.settings, {model:'sample', period:'latest', aggregate:'raw'});
    await page.goto(origin + '/' + file('llm'));
    await page.locator('#llmPeriod').selectOption('trend');
    assert.ok(await page.locator('#llmAgg').isDisabled());
    assert.match(await page.locator('#llmPayloadNote').innerText(), /24時間・7日・30日/);
    await page.locator('#llmSave').click();
    await page.waitForFunction(() => document.getElementById('llmSave').disabled);
    assert.equal(state.writes[0].body.period, 'trend');
    assert.equal(state.writes[0].body.aggregate, 'auto');
    await page.locator('#llmPeriod').selectOption('latest');
    assert.ok(await page.locator('#llmAgg').isEnabled());
    assert.equal(await page.inputValue('#llmAgg'), 'raw');
  });
  test(file('llm') + ' waits for local generation and explains a chat timeout', async t => {
    const page = await openPage(t);
    const state = await receiver(page);
    Object.assign(state.llm.settings, {provider: 'lmstudio', mode: 'local', timeout_sec: 30});
    state.llm.dashboard_target={provider:'lmstudio',model:'test',local:true};
    await page.goto(origin + '/' + file('llm'));
    await page.evaluate(() => {
      // Move only the request's abort timer forward. No external model or real wait.
      const schedule = window.setTimeout.bind(window);
      const request = window.fetch.bind(window);
      window.setTimeout = (fn, ms, ...args) => {
        if (ms >= 30000) {
          window.chatWait = ms;
          if (window.expireChat) return schedule(fn, 0);
        }
        return schedule(fn, ms, ...args);
      };
      window.fetch = (url, options) => {
        if (!String(url).endsWith('/llm/chat')) return request(url, options);
        if (!window.expireChat) return Promise.resolve(Response.json({answer: '応答テスト成功'}));
        return new Promise((resolve, reject) => options.signal.addEventListener('abort', () => reject(options.signal.reason)));
      };
    });
    await page.locator('#odAssistFab').click();
    await page.locator('#question').fill('現在の地温は？');
    await page.locator('#answer').click();
    await page.locator('#advice').getByText('応答テスト成功', {exact: true}).waitFor();
    assert.ok(await page.evaluate(() => window.chatWait > 310000));
    await page.evaluate(() => { window.expireChat = true; });
    await page.click('#follow');
    await page.locator('#question').fill('現在の水分は？');
    await page.locator('#answer').click();
    const timeout = page.locator('#fieldConsult .problem').filter({hasText: '待ち時間を超えました'});
    await timeout.waitFor();
    assert.doesNotMatch(await timeout.innerText(), /aborted|モデル名/);
  });

  test(file('index') + ' refreshes after replay without resetting dashboard selections', async t => {
    const page = await openPage(t);
    const state = await receiver(page);
    await page.addInitScript(() => {
      const schedule = window.setInterval.bind(window);
      window.setInterval = (fn, delay, ...args) => {
        if (delay === 15000) window.checkDashboard = fn;
        return schedule(fn, delay, ...args);
      };
    });
    await page.goto(origin + '/' + file('index'));
    await page.selectOption('#trendRange', '6h');
    await page.selectOption('#trendInterval', '5');
    await page.locator('.map-tiles [data-node="node-02"]').click();
    await page.evaluate(() => window.checkDashboard());
    await page.route('**/api/v1/health', r => r.fulfill({json:{ok:false}}), {times:1});
    await page.evaluate(() => window.checkDashboard());
    const status = page.locator('.demo-pill');
    assert.equal(await status.isVisible(),true);
    assert.match(await status.innerText(),/前回の値/);
    await page.evaluate(() => window.checkDashboard());
    assert.equal(await status.innerText(),'実データ');
    state.data.nodes[0].values.moist = 27.3;
    Object.assign(state.data.nodes[1], {quality:'未検証', time:'09:10:00', values:{moist:31.2}});
    state.readings = 3;
    await page.evaluate(() => window.checkDashboard());
    await page.waitForFunction(() => document.getElementById('heroAvg').textContent === '27.3');
    await page.waitForFunction(() => document.querySelector('.mini.primary svg').getAttribute('aria-label').includes('6時間'));
    // A replay changes the graph even if the latest reading hasn't changed.
    state.points[2] = {...state.points[2], count:1, soil_moisture_pct:33};
    state.readings++;
    await page.evaluate(() => window.checkDashboard());
    await page.waitForFunction(() => document.querySelectorAll('.mini.primary svg path[fill="none"]').length === 1);
    assert.equal(await page.inputValue('#trendRange'), '6h');
    assert.equal(await page.inputValue('#trendInterval'), '5');
    assert.equal(await page.locator('.map-node.is-selected').getAttribute('data-node'), 'node-02');
    // The field average excludes the offline node, but the selected trend and readings show its last value.
    assert.equal(await page.locator('.mini.primary .mini-value').textContent(), '31.2%');
    assert.match(await page.innerText('[data-metric="moist"]'), /31\.2/);
    assert.equal(state.writes.length,0);
  });

  test(file('index') + ' uses live alerts, draws gaps and opens the selected device in its theme', async t => {
    const page = await openPage(t);
    const state = await receiver(page);
    await page.goto(origin + '/' + file('index'));
    const cards = page.locator('.alert-list [data-alert-id]');
    await cards.first().waitFor();
    assert.equal(await cards.count(), 2);
    assert.equal(await page.locator('.alert-more').innerText(), '他 1 件');
    await page.locator('.mini.primary svg[aria-label="過去24時間の土壌水分。15分平均"]').waitFor();
    assert.equal(await page.inputValue('#trendInterval'), 'auto');
    assert.equal(await page.locator('.mini.primary svg path[fill="none"]').count(), 2);
    assert.equal(await page.locator('.mini.secondary svg').getAttribute('aria-label'), '履歴がまだありません');
    const hold = cards.first().locator('[data-action="hold"]');
    await hold.click();
    await page.waitForSelector('.alert-card.is-held');
    await cards.first().locator('[data-action="confirm"]').click();
    await page.waitForFunction(() => document.querySelector('.alert-more').textContent === '');
    assert.deepEqual(state.writes.map(w => w.body.state), ['holding', 'resolved']);
    assert.deepEqual(await cards.evaluateAll(els => els.map(el => el.dataset.alertId)), ['2', '3']);
    await page.locator('.map-node[data-node="node-02"]').dispatchEvent('dblclick');
    await page.waitForURL(origin + '/' + file('devices') + '?node=node-02');
    assert.equal(await page.locator('#detailBed2').innerText(), '東 & 西');
    await page.locator('#deviceSearch').fill('存在しない区画');
    await page.locator('#deviceEmpty').waitFor();
    await page.locator('#deviceSearch').fill('東 & 西');
    assert.equal(await page.locator('.device-card').count(), 1);
  });

  test(file('alerts') + ' persists the action and shows an empty receiver without demo rows', async t => {
    const page = await openPage(t);
    const state = await receiver(page);
    await page.goto(origin + '/' + file('alerts'));
    await page.locator('[data-alert="1"]').click();
    await page.locator('[data-new-state="holding"]').click();
    await page.waitForFunction(() => document.querySelector('#alertDetailState').textContent === '対応中');
    await page.locator('[data-filter="holding"]').click();
    assert.equal(await page.locator('#alertRows .alert-row:visible').count(), 1);
    state.data.nodes = [];
    state.alerts = [];
    await page.reload();
    await page.waitForFunction(() => document.querySelector('.demo-pill').textContent === '実データ');
    assert.equal(await page.locator('#alertRows .alert-row').count(), 0);
    assert.equal(state.writes.length, 1);
  });

  test(file('history') + ' exports actual quality, custom units, zeros and missing intervals', async t => {
    const page = await openPage(t);
    const state = await receiver(page);
    state.data.nodes = state.data.nodes.slice(0,1);
    state.measurements = [
      {key:'soil_moisture_pct',id:'moist',name:'土壌水分',unit:'%',decimals:1},
      {key:'sensor:count',id:'count',name:'=試験<b>値</b>',unit:'kg',decimals:3},
      {key:'sensor:illuminance',id:'illuminance',name:'照度',unit:'lx',decimals:3}
    ];
    Object.assign(state.points[0],{soil_moisture_pct:120,'sensor:count':-3.5,'sensor:illuminance':0,
      quality:'out_of_range',quality_flags:{moist:'out_of_range',count:'unverified',illuminance:'unverified'}});
    await page.goto(origin+'/'+file('history')+'?node=node-01');
    await page.waitForSelector('#chartSettingsBtn:enabled');
    await page.click('#chartSettingsBtn');
    assert.equal(await page.locator('#metricChoices label b').count(),0);
    assert.ok(await page.isEnabled('#metricChoices input[value="sensor:count"]'));
    await page.keyboard.press('Escape');
    for (const fmt of ['csv','json']) {
      await page.click('[data-export]');
      await page.check('input[name="histExportFormat"][value="'+fmt+'"]');
      const down = page.waitForEvent('download',{timeout:20000});
      await page.click('#histExportRun');
      const text = fs.readFileSync(await (await down).path(),'utf8');
      if (fmt==='csv') {
        assert.ok(text.startsWith('\ufeff') && text.includes("'=試験<b>値</b> (kg)"));
        assert.ok(text.includes('"out_of_range"') && text.includes('"-3.5"') && text.includes('"missing"'));
        assert.equal(text.trim().split('\r\n').length,6);
      } else {
        const {records}=JSON.parse(text);
        assert.equal(records[0].values.illuminance,0);
        assert.equal(records[0].values.count,-3.5);
        assert.equal(records[0].qualityFlags.moist,'out_of_range');
        assert.equal(records[2].values.count,null);
        assert.equal(records[2].quality,'missing');
      }
    }
  });

  test(file('history') + ' compares six traces or rows and sends only visible measured values', async t => {
    const page = await openPage(t);
    const state = await receiver(page);
    state.llm.dashboard_target = {provider:'unsloth', model:'fixture', local:true};
    state.points.forEach((p,i) => Object.assign(p, {soil_temperature_c:20+i, soil_ph:6+i/10,
      soil_ec_us_cm:400+i, nitrogen_est_mg_kg:i, phosphorus_est_mg_kg:20, potassium_est_mg_kg:35+i}));
    await page.goto(origin+'/'+file('history')+'?node=node-01');
    await page.waitForSelector('#chartConsult:enabled');
    await page.click('#chartSettingsBtn');
    const box = k => page.locator('#metricChoices input[value="'+k+'"]');
    await box('n').check();
    assert.ok(await page.isEnabled('#chartSettingsForm [type=submit]'));
    assert.match(await page.innerText('#chartGuide'), /自動正規化/);
    await box('temp').uncheck();
    await box('p').check();
    await box('k').check();
    await page.click('#chartSettingsForm [type=submit]');
    assert.equal(await page.locator('#histPlots path').count(),4);
    assert.equal(await page.locator('.chart-svg.normalized').count(),0);
    assert.ok(await page.isVisible('#histAxisRight'));
    assert.match(await page.innerText('#historyTitle'),/水分・N・P・K/);
    assert.equal((await page.getAttribute('#histLine1','d')).split('M ').length,3);
    await page.click('[data-plot=stack]');
    await page.click('#chartSettingsBtn');
    await box('ph').check();
    await box('ec').check();
    await box('temp').check();
    assert.ok(await page.isDisabled('#chartSettingsForm [type=submit]'));
    await box('temp').uncheck();
    await page.selectOption('[data-metric=ec] select','mS/cm');
    await page.click('#chartSettingsForm [type=submit]');
    await page.reload();
    await page.waitForSelector('#histLine6');
    assert.equal(await page.locator('.kpi-cell[data-extra]').count(),4);
    await page.locator('.chart-svg').press('ArrowLeft');
    assert.match(await page.getAttribute('.chart-svg','aria-label'),/N 3mg/);
    await page.click('[data-plot=overlay]');
    await page.waitForSelector('.chart-svg.normalized');
    assert.equal(await page.locator('#histPlots path').count(),6);
    assert.equal(await page.isVisible('#histAxisRight'),false);
    assert.equal(await page.isVisible('#chartBandKey'),false);
    assert.match(await page.textContent('#histAxisLeft'),/正規化/);
    assert.equal(await page.innerText('[data-chart-slot="2"] small'),'変動なし');
    assert.equal(await page.innerText('[data-chart-slot="0"] small'),'31〜36%');
    assert.equal((await page.getAttribute('#histLine1','d')).split('M ').length,3);
    const limits = await page.evaluate(() => {
      const plot = document.getElementById('histPlotBg').getBBox();
      const path = document.getElementById('histLine1').getBBox();
      const flat = document.getElementById('histLine3').getBBox();
      return [path.y-plot.y,path.height-plot.height,flat.y-plot.y-plot.height/2,flat.height];
    });
    assert.ok(limits.every(n=>Math.abs(n)<0.15),String(limits));
    const hover = async fraction => {
      const area = await page.locator('#histPlotBg').boundingBox();
      await page.mouse.move(area.x+area.width*fraction, area.y+area.height/2);
    };
    await hover(.5);
    assert.equal(await page.innerText('[data-chart-slot="0"] b'),'—');
    await hover(.75);
    assert.equal(await page.innerText('[data-chart-slot="0"] b'),'35.0%');
    assert.equal(await page.innerText('[data-chart-slot="1"] b'),'3mg/kg');
    assert.equal(await page.innerText('[data-chart-slot="5"] b'),'0.403mS/cm');
    for(const i of [4,5]) await page.click('[data-chart-slot="'+i+'"]');
    assert.equal(await page.locator('.chart-svg.normalized').count(),0);
    assert.ok(await page.isVisible('#histAxisRight'));
    for(const i of [4,5]) await page.click('[data-chart-slot="'+i+'"]');
    await page.reload();
    await page.waitForSelector('.normalized #histLine6');
    await page.click('[data-chart-slot="3"]');
    await page.click('#chartConsult');
    assert.equal(await page.locator('#measures input:checked').count(),5);
    assert.equal(await page.locator('#analysisPeriod').isVisible(),false);
    await page.uncheck('#measures input[value=ph]');
    await page.click('#answer');
    await page.waitForSelector('#advice:visible');
    const chat = state.writes.find(r=>r.name.endsWith('/llm/chat')).body;
    assert.equal(chat.dashboard_node,'node-01');
    assert.deepEqual(chat.metrics,['moist','n','p','ec']);
    assert.deepEqual(Object.keys(chat.history_chart.series),chat.metrics);
    assert.equal(chat.history_chart.units.ec,'mS/cm');
    assert.deepEqual(chat.history_chart.series.moist,[31,32,null,35,36]);
    assert.deepEqual(chat.history_chart.series.n,[0,1,null,3,4]);
    assert.deepEqual(chat.history_chart.series.p,[20,20,null,20,20]);
    assert.deepEqual(chat.history_chart.series.ec,[400,401,null,403,404]);
    assert.equal(chat.history_chart.interval_minutes,15);
    assert.equal(chat.history_chart.hours,24);
    assert.equal(await page.innerText('#fieldConsult .note'),'24時間・15分ごと');
    await page.click('#finish');
    await page.setViewportSize({width:390,height:844});
    await page.click('[data-chart-slot="3"]');
    await page.waitForSelector('#histLine6');
    assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
    await page.click('#chartSettingsBtn');
    assert.ok(await page.evaluate(()=>chartSettingsDialog.scrollWidth<=chartSettingsDialog.clientWidth));
    await page.keyboard.press('Escape');
    await page.click('[data-chart-scope=all]');
    await page.waitForSelector('#chartConsult:enabled');
    await page.click('#chartConsult');
    assert.match(await page.innerText('#fieldConsult .location'),/圃場全体/);
  });

  test(file('history') + ' shows a receiver waiting for its first node and cannot export sample data', async t => {
    const page = await openPage(t);
    const state = await receiver(page);
    state.data.nodes = [];
    state.points = [];
    state.alerts = [];
    await page.goto(origin + '/' + file('history'));
    await page.getByText('登録された子機はまだありません。', {exact: true}).waitFor();
    assert.equal(await page.locator('.demo-pill').innerText(), '実データ');
    assert.equal(await page.locator('.today span').innerText(), '受信待ち');
    assert.equal(await page.locator('#kpiLatest').innerText(), '—');
    assert.equal(await page.locator('.series-table [data-node]').count(), 0);
    assert.equal(await page.locator('[data-chart-scope="node"]').isDisabled(), true);
    await page.locator('[data-range="24h"]').click();
    assert.equal(await page.locator('#historyMeta').innerText(), 'この期間のデータはありません');
    assert.ok(!(await page.locator('#histLine1').getAttribute('d')));
    await page.locator('[data-export]').click();
    assert.equal(await page.locator('#histExportAllLabel').innerText(), '0台');
    assert.equal(await page.locator('#histExportRun').isDisabled(), true);
  });

  test(file('index') + ' clears sample measurements and node selections on a new receiver', async t => {
    const page = await openPage(t);
    const state = await receiver(page);
    state.data.nodes = [];
    state.points = [];
    state.alerts = [];
    await page.goto(origin + '/' + file('index'));
    await page.locator('.alert-empty').waitFor();
    assert.equal(await page.locator('#heroMoistState').innerText(), '未取得');
    assert.equal(await page.locator('.hero-delta').isVisible(), false);
    assert.equal(await page.locator('.map-now').isVisible(), false);
    assert.equal(await page.locator('#mapInfo').innerText(), '登録された子機はまだありません。');
    assert.match(await page.locator('[data-od-id="measurements"] .card-meta').innerText(), /受信待ち/);
    assert.equal(await page.locator('[data-csv]').isDisabled(), true);
    await page.goto(origin + '/' + file('devices'));
    assert.equal(await page.locator('.device-side').isVisible(), false);
    assert.equal(await page.locator('.today span').innerText(), '受信待ち');
    await page.goto(origin + '/' + file('settings'));
    await page.locator('#openMapLayout').click();
    assert.equal(await page.locator('#mapEditorPins').locator('[data-node]').count(), 0);
    await page.goto(origin + '/' + file('llm'));
    assert.match(await page.locator('#llmStatusData').innerText(), /^0台/);
  });

  test(file('settings') + ' manages Tailscale from a Windows owner browser', async t => {
    const page=await openPage(t);
    const state=await receiver(page);
    let mode='windows', stage='missing', enabled=false;
    const actions=[];
    const url='https://receiver.fixture.ts.net:10443/';
    const qr=process.env.TANOKAMI_QR_TEST_DIR ?
      fs.readFileSync(path.join(process.env.TANOKAMI_QR_TEST_DIR,'qa-remote.png')).toString('base64') :
      'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAusB9Wl2oEAAAAAASUVORK5CYII=';
    await page.route('**/api/v1/settings',r=>r.fulfill({json:state.settings,headers:{
      'X-Tanokami-Password':'set','X-Tanokami-Management':mode,'X-Tanokami-Controls':mode==='windows'?'active':''
    }}));
    await page.route('**/api/v1/management/remote-*',r=>{
      const req=r.request();
      assert.equal(req.method(),'POST');
      assert.equal(req.headers()['x-tanokami-ui'],'1');
      assert.equal(req.headers()['x-api-key'],undefined);
      assert.equal(req.postData(),null);
      const action=req.url().split('-').pop();
      actions.push(action);
      if(action==='on'){enabled=true;stage='connected';}
      if(action==='off'){enabled=false;stage='off';}
      return r.fulfill({json:{state:stage,enabled,...(enabled?{qr,url}:{})}});
    });
    await page.setViewportSize({width:375,height:770});
    await page.goto(origin+'/'+file('settings')+'#management');
    await page.click('#openRemote');
    await page.getByText('未インストール',{exact:true}).waitFor();
    assert.equal(await page.isVisible('#remoteOn'),false);
    stage='off';
    await page.click('#remoteRefresh');
    await page.click('#remoteOn');
    await page.waitForSelector('#remoteQR');
    assert.equal(await page.inputValue('#remoteURL'),url);
    assert.ok(await page.locator('#remoteDialog').evaluate(el=>el.scrollWidth<=el.clientWidth));
    if(process.env.TANOKAMI_QR_TEST_DIR)await page.locator('#remoteDialog').screenshot({path:path.join(process.env.TANOKAMI_QR_TEST_DIR,file('settings')+'-remote.png')});
    await page.click('#remoteOff');
    await page.waitForSelector('#remoteOn');
    assert.equal(await page.inputValue('#remoteURL'),'');
    assert.equal(await page.locator('#remoteQR').getAttribute('src'),null);
    mode='session';
    await page.reload();
    await page.waitForSelector('#managementDialog[open]');
    assert.equal(await page.isVisible('#openRemote'),false);
    assert.deepEqual(actions,['status','status','on','off']);
  });

  test(file('settings') + ' manages password from onboarding through remote logout', async t => {
    const page = await openPage(t);
    const state = await receiver(page);
    let mode = 'windows', controls = 'active', password = 'unset';
    const submitted = [];
    const headers = () => ({'X-Tanokami-Management':mode,'X-Tanokami-Controls':controls,'X-Tanokami-Password':password});
    await page.route('**/api/v1/settings',r=>r.fulfill({json:state.settings, headers:headers()}));
    await page.route('**/api/v1/data.js*',r=>r.fulfill({body:'window.TANOKAMI_DATA = '+JSON.stringify(state.data)+';',headers:headers()}));
    await page.route('**/api/v1/{management,auth}/*',r=>{
      const request=r.request();
      const action=request.url().split('/').pop();
      assert.equal(request.headers()['x-tanokami-ui'],'1');
      assert.equal(request.headers()['x-api-key'],undefined);
      assert.equal(request.method(),'POST');
      if(action==='change') assert.ok(request.postDataJSON().current);
      submitted.push(action);
      return r.fulfill({json:{applied:true}});
    });
    const value = require('crypto').randomUUID();
    const dlg=page.locator('dialog.login-panel[open]');
    const submit=dlg.locator('button[type=submit]');
    const enter=async () => {
      for(const input of await dlg.locator('input').all())await input.fill(value);
      await submit.click();
      await dlg.waitFor({state:'detached'});
    };
    const settings=origin+'/'+file('settings')+'#management';
    await page.setViewportSize({width:360,height:740});
    await page.goto(origin+'/'+file('index'));
    await dlg.waitFor();
    await dlg.locator('input').first().fill(value);
    await dlg.locator('input').last().fill(value+'x');
    await submit.click();
    await dlg.getByText(/一致しません/).waitFor();
    assert.equal(submitted.length,0);
    assert.ok(await dlg.evaluate(el=>el.scrollWidth<=el.clientWidth));
    await enter();
    password='set';
    await page.goto(settings);
    await page.click('[data-password=reset]');
    await enter();
    mode='api-key';controls='';
    await page.reload();
    assert.equal(await page.isVisible('[data-password=reset]'),false);
    await page.click('[data-password=login]');
    await enter();
    await page.click('[data-password=change]');
    await enter();
    await page.click('[data-password=login]');
    await enter();
    await page.click('[data-password=logout]');
    await page.waitForSelector('[data-password=login]');
    assert.deepEqual(submitted,['setup','reset','login','change','login','logout']);
    assert.equal(await page.evaluate(v=>[sessionStorage,localStorage].some(s=>JSON.stringify(s).includes(v)),value),false);
  });

  test(file('settings') + ' manages keys only for the Windows owner', async t => {
    const page = await openPage(t);
    const state = await receiver(page);
    let mode = 'windows', controls = 'active', approved = false;
    const submitted = [];
    await page.route('**/api/v1/settings', r => r.fulfill({json:state.settings,headers:{
      'X-Tanokami-Management':mode, 'X-Tanokami-Controls':controls
    }}));
    await page.route('**/api/v1/management/*', r => {
      const req = r.request();
      assert.equal(req.method(),'POST');
      assert.equal(req.headers()['x-tanokami-ui'],'1');
      assert.equal(req.headers()['x-api-key'],undefined);
      assert.equal(req.postData(),null);
      submitted.push(req.url().split('/').pop());
      return r.fulfill({json:{applied:approved}});
    });
    const url=origin+'/'+file('settings')+'#management';
    await page.goto(url);
    await page.waitForSelector('#managementDialog[open]');
    assert.equal(await page.isVisible('[data-manage=rotate]'),false);
    await page.click('#keyActions > summary');
    await page.click('[data-manage=copy]');
    const status=page.locator('#managementResult');
    await status.filter({hasText:'キャンセル'}).waitFor();
    approved=true;
    await page.click('[data-manage=copy]');
    await status.filter({hasText:'1分以内'}).waitFor();
    await page.click('#keyReplace summary');
    await page.click('[data-manage=rotate]');
    await status.filter({hasText:'再発行しました'}).waitFor();
    await page.click('#toggleLogin');
    await page.waitForSelector('[data-manage=enable]');
    assert.equal(await page.isVisible('[data-manage=copy]'),false);
    mode='api-key';controls='paused';
    await page.setViewportSize({width:390,height:844});
    await page.reload();
    await page.click('[data-manage=enable]');
    await page.waitForSelector('[data-manage=disable]');
    assert.ok(await page.locator('#managementDialog').evaluate(el=>el.scrollWidth<=el.clientWidth));
    assert.deepEqual(submitted,['copy','copy','rotate','disable','enable']);
    controls='';
    await page.reload();
    await page.waitForSelector('#managementDialog[open]');
    assert.equal(await page.locator('[data-manage]:visible').count(),0);
    assert.ok(await page.isVisible('#managementLocation'));
  });

  test(file('settings') + ' reviews and restores a backup only after confirmation', async t => {
    const page = await openPage(t);
    const state = await receiver(page);
    await page.goto(origin + '/' + file('settings'));
    await page.click('#openData');
    await page.getByText(/受信機を設定したWindowsユーザー/).waitFor();
    assert.equal(await page.isVisible('#dataSave'),false);
    assert.equal(state.writes.length,0);
    const current = {farm:'テスト圃場', devices:2, readings:1234, latest:1798000000000};
    const backup = {id:'test',size:4,farm:'テーブルヤシ', devices:1, readings:98, latest:1797900000000, created:'2026-12-22T08:15:30Z'};
    let restores=0, cancels=0;
    const items=[];
    await page.route('**/api/v1/settings', r=>r.fulfill({json:state.settings,headers:{'X-Tanokami-Management':'windows'}}));
    await page.route('**/api/v1/backups/*', async r=>{
      assert.equal(r.request().method(),'POST');
      const headers=r.request().headers();
      assert.equal(headers['x-tanokami-ui'],'1');
      switch(r.request().url().split('/').pop()){
        case 'list':return r.fulfill({json:{current,items}});
        case 'create':items.push(backup);return r.fulfill({json:backup});
        case 'download':return r.fulfill({contentType:'application/octet-stream',body:'test'});
        case 'preview':return r.fulfill({json:{current,backup,token:'ok'}});
        case 'cancel':cancels++;return r.fulfill({status:204});
        case 'restore':assert.equal(headers['x-tanokami-confirm'],'ok');restores++;return r.fulfill({json:{safety:current}});
        default:throw Error('unexpected backup action');
      }
    });
    await page.goto(origin + '/' + file('settings'));
    await page.click('#openData');
    await page.getByText('まだバックアップはありません。').waitFor();
    await page.click('#dataSave');
    await page.getByText('このPCにバックアップを保存しました。').waitFor();
    if(process.env.TANOKAMI_UI_CAPTURE)await page.screenshot({path:'logs/tmp/backup-'+file('settings')+'.png'});
    // Chrome can take more than six seconds to start the first download in a fresh profile.
    const download=page.waitForEvent('download',{timeout:20000});
    await page.getByText('ダウンロード',{exact:true}).click();
    assert.match((await download).suggestedFilename(),/\.tanokami$/);
    await page.getByText('復元…',{exact:true}).click();
    await page.locator('#dataConfirm:enabled').waitFor();
    assert.equal(await page.evaluate(()=>document.activeElement.id),'dataCancel');
    await page.click('#dataCancel');
    assert.equal(restores,0);
    await page.setInputFiles('#dataFile',{name:'test.tanokami',mimeType:'application/octet-stream',buffer:Buffer.from('test')});
    await page.locator('#dataConfirm:enabled').waitFor();
    await page.keyboard.press('Escape');
    await page.locator('#dataManager').waitFor({state:'hidden'});
    assert.equal(restores,0);
    await page.click('#openData');
    await page.locator('#dataImport:enabled').waitFor();
    await page.setViewportSize({width:375,height:768});
    await page.setInputFiles('#dataFile',{name:'farm.tanokami',mimeType:'application/octet-stream',buffer:Buffer.from('test')});
    await page.locator('#dataConfirm:enabled').waitFor();
    assert.equal(cancels,2);
    assert.equal(await page.locator('#dataPreview').evaluate(x=>x.scrollWidth<=x.clientWidth),true);
    if(process.env.TANOKAMI_UI_CAPTURE)await page.screenshot({path:'logs/tmp/restore-'+file('settings')+'.png'});
    assert.match(await page.locator('#dataPreview').innerText(),/テーブルヤシ/);
    await page.route('**/api/v1/backups/restore', r => r.fulfill({json:{}}), {times:1});
    await page.click('#dataConfirm');
    await page.locator('#dataRetry:enabled').waitFor();
    assert.equal(await page.isVisible('#dataConfirm'),false);
    await page.click('#dataRetry');
    await page.locator('#dataImport:enabled').waitFor();
    assert.equal(restores,0);
    await page.setInputFiles('#dataFile',{name:'farm.tanokami',mimeType:'application/octet-stream',buffer:Buffer.from('test')});
    await page.click('#dataConfirm');
    await page.getByText(/復元しました。復元直前/).waitFor();
    assert.equal(restores,1);
    await page.fill('#farmName','変更');
    await page.click('#openData');
    await page.getByText(/未保存の変更があります。設定を保存/).waitFor();
  });

  test(file('settings') + ' saves limits and preserves a custom interval and unsaved form edits', async t => {
    const page = await openPage(t);
    const state = await receiver(page);
    await page.goto(origin + '/' + file('settings'));
    assert.equal(await page.locator('#farmName').inputValue(), '試験圃場');
    assert.equal(await page.locator('#interval').inputValue(), '17分');
    await page.locator('#moistMin').fill('29');
    await page.locator('#saveBtn').click();
    await page.waitForFunction(() => document.querySelector('#saveBtn').disabled && document.querySelector('#saveState').textContent.includes('最終保存'));
    assert.deepEqual(state.writes.map(w => [w.method, w.name]), [['PATCH', '/api/v1/settings/farm'], ['POST', '/api/v1/settings/crops']]);
    assert.equal(state.writes[0].body.interval_minutes, 17);
    assert.deepEqual([state.settings.farm.map_rows, state.settings.farm.map_cols], [6, 7]);
    assert.deepEqual(state.writes[1].body.ranges.moist, [29, 35]);
    await page.locator('#farmName').fill('未保存の圃場名');
    page.once('dialog', d => d.dismiss());
    await page.locator('#applyIntervalBtn').click();
    assert.equal(state.writes.length, 2);
    page.once('dialog', d => d.accept());
    await page.locator('#applyIntervalBtn').click();
    await page.waitForFunction(() => document.querySelector('#toast').textContent === '試験間隔を適用しました');
    assert.deepEqual(state.writes[2].body, {interval_minutes: 17, apply_interval_to_devices: true});
    assert.equal(await page.locator('#saveState').innerText(), '未保存の変更');
  });

  test(file('llm') + ' registers Japanese PDF text with its page boundaries', async t => {
    const page = await openPage(t);
    const state = await receiver(page);
    await page.goto(origin + '/' + file('llm'));
    await page.waitForSelector('#llmStatusAuth');
    const pdfPage=await page.context().browser().newPage({locale:'ja-JP'});
    await pdfPage.setContent('<div style="break-after:page">栽培資料</div><p>水やりの手順</p>');
    const pdfFile={name:'手順.pdf',mimeType:'application/pdf',buffer:await pdfPage.pdf()};
    await pdfPage.close();
    await page.setInputFiles('#llmFileInput',pdfFile);
    await page.getByText('手順.pdf',{exact:true}).waitFor();
    const {body}=state.writes[0];
    assert.equal(body.kind,'pdf');
    assert.equal(body.pages,2);
    assert.match(body.text,/\f.*水やり/);
    assert.equal(body.content_base64,undefined);
  });
  test(file('llm') + ' adds URL documents once and reads the receiver’s key status', async t => {
    const page = await openPage(t);
    const state = await receiver(page);
    await page.goto(origin + '/' + file('llm'));
    assert.equal(await page.locator('#llmStatusAuth').innerText(), '設定済み');
    assert.equal(await page.locator('#llmKeyField').isVisible(), false);
    const reads = state.configReads;
    await page.locator('#llmAddUrl').click();
    const url = 'https://manual.example.test/field?edition=7';
    await page.locator('#llmUrlValue').fill(url);
    await page.locator('#llmUrlAdd').click();
    await page.getByText('manual.example.test', {exact: true}).waitFor();
    assert.deepEqual(state.writes, [{method: 'POST', name: '/api/v1/llm/documents', body: {name: 'manual.example.test', url, kind: 'url'}}]);
    assert.equal(state.configReads, reads + 1);
    assert.equal(await page.locator('#llmDocCount').innerText(), '1件');
  });

  test(file('llm') + ' and other local previews work offline', async t => {
    const page = await openPage(t);
    const requests = [];
    page.on('request', req => { if (/\/api\/v1\/|^https?:/.test(req.url())) requests.push(req.url()); });
    await page.route(/^https?:/, route => route.abort());
    for (const name of ['index', 'devices', 'alerts', 'settings', 'llm']) {
      await page.goto(pathToFileURL(path.join(mockup, file(name))).href);
      assert.equal(await page.locator('.demo-pill').innerText(), 'デモデータ');
      if (name === 'settings') assert.equal(await page.locator('#applyIntervalBtn').isVisible(), false);
    }
    assert.match(await page.locator('#llmConnectionNote').innerText(), /デモ/);
    await page.locator('#llmTestTop').click();
    assert.match(await page.locator('#llmTestText').innerText(), /デモ/);
    await page.locator('#llmPreview').click();
    await page.locator('#llmPreviewDialog[open]').waitFor();
    assert.deepEqual(requests, []);
  });
}
