// Run with node --test tests/sensor_management_browser.cjs (CHROME_PATH is optional).
// Uses the file demo and an intercepted receiver. No request reaches a running installation.
const assert = require('node:assert/strict');
const {before, after, test} = require('node:test');
const path = require('node:path');
const {pathToFileURL} = require('node:url');
const {chromium} = require('../webflash/node_modules/playwright-core');

const mockup = path.resolve(__dirname, '../mockup');
const models = ['bh1750', 'sht3x', 'scd41', 'ltr390', 'mlx90614', 'sps30', 'mb7040-tank', 'ezo-ph',
  'ezo-do', 'ina219', 'reed375', 'teros21', 'so431', 'sq110', 'sp110', 'sen0257'];
let browser;
before(async () => { browser = await chromium.launch({executablePath: process.env.CHROME_PATH || undefined}); });
after(async () => { if (browser) await browser.close(); });

for (const file of ['sensors.html', 'sensors-dark.html']) {
  test(file + ' adds just the chosen measurement unless the user explicitly configures a model', async t => {
    const page = await browser.newPage({locale:'ja-JP',viewport: {width: file.includes('dark') ? 375 : 1120, height: 800}});
    t.after(() => page.close());
    page.setDefaultTimeout(6000);
    const errors = [];
    page.on('pageerror', e => errors.push(e.message));
    await page.goto(pathToFileURL(path.join(mockup, file)).href);
    const search = page.locator('#metricSearch');
    const pick = key => page.locator('[data-metric="' + key + '"]');
    const dialog = page.locator('#modelDialog');
    const keys = () => page.locator('#metricList button').evaluateAll(rows => rows.map(r=>r.dataset.metric));
    await page.click('#addSensor');
    assert.equal(await page.getAttribute('#byMetric','aria-pressed'),'true');
    assert.equal(new Set(await keys()).size,59);
    assert.ok(await dialog.evaluate(d=>d.scrollWidth<=d.clientWidth));
    assert.ok(await pick('moist').isDisabled());
    await search.fill('成分量');
    assert.deepEqual(await keys(),['n','p','k']);
    await pick('n').click();
    assert.equal(await page.inputValue('#partType'),'n');
    assert.ok(!await page.isVisible('#partConfigure'));
    assert.match(await page.innerText('#partSource'),/EC.*参考値/);
    await page.click('#partForm [type=submit]');
    assert.equal(await page.locator('[data-part-edit="n"]').count(),1);
    assert.equal(await page.locator('[data-part-edit="p"],[data-part-edit="salt"]').count(),0);
    await page.click('#addPart');
    await search.fill('ＮＰＫ');
    assert.ok(await pick('n').isDisabled());
    await search.fill('該当なし');
    assert.ok(await page.isVisible('#metricEmpty'));
    assert.ok(await page.isDisabled('#modelSave'));
    await search.fill('');
    await page.selectOption('#metricGroup',{label:'光・日射'});
    assert.ok((await keys()).includes('illuminance'));
    assert.ok(!(await keys()).includes('water-temp'));
    await search.fill('明るさ');
    await pick('illuminance').click();
    assert.equal(await page.inputValue('#partType'),'illuminance');
    assert.ok(!await page.isVisible('#modelChoice'));
    assert.doesNotMatch(await page.innerText('#partDialog'),/BH1750/);
    await page.click('#partConfigure');
    assert.equal(await page.inputValue('#modelChoice'),'bh1750');
    assert.match(await page.getAttribute('#modelGuide','href'),/model=bh1750/);
    await page.click('#metricBack');
    assert.equal(await search.inputValue(),'明るさ');
    await pick('illuminance').click();
    await page.click('#partForm [type=submit]');
    assert.equal(await page.locator('[data-part-edit="illuminance"]').count(),1);
    await page.click('[data-part-edit="illuminance"]');
    assert.ok(await page.isVisible('#partDialog'));
    await page.click('#partDialog .modal-close');
    await page.click('#addSensor');
    assert.ok(await pick('illuminance').isDisabled());
    await pick('air-temp').click();
    assert.equal(await page.inputValue('#partType'),'air-temp');
    assert.doesNotMatch(await page.innerText('#partDialog'),/SHT|ATMOS/);
    assert.ok(await page.locator('#partDialog').evaluate(d=>d.scrollWidth<=d.clientWidth));
    await page.click('#partInstallation summary');
    await page.fill('#partNote','温室');
    assert.ok(!await page.isVisible('#partConfigure'));
    await page.click('#partForm [type=submit]');
    assert.equal(await page.locator('[data-part-edit="air-temp"]').count(),1);
    for (const key of ['air-rh','vpd','dew-point']) assert.equal(await page.locator('[data-part-edit="'+key+'"]').count(),0);
    await page.click('[data-part-edit="air-temp"]');
    assert.equal(await page.inputValue('#partNote'),'温室');
    await page.click('#partDialog .modal-close');
    await page.click('#addSensor');
    await pick('air-rh').click();
    await page.click('#partConfigure');
    assert.deepEqual(await page.locator('#modelChoice option').evaluateAll(opts=>opts.map(o=>o.value)),['','sht3x','atmos41']);
    assert.ok(await page.isDisabled('#modelSave'));
    await page.selectOption('#modelChoice','sht3x');
    assert.match(await page.innerText('#modelMetrics'),/相対湿度.*露点温度.*飽差/);
    await page.click('#modelSave');
    for (const key of ['air-temp','air-rh','vpd','dew-point']) assert.equal(await page.locator('[data-part-edit="'+key+'"]').count(),1);
    assert.deepEqual(errors,[]);
  });

  test(file + ' creates a custom measurement and preselects just one item for manual node registration', async t => {
    const page = await browser.newPage({locale:'ja-JP'});
    t.after(() => page.close());
    page.setDefaultTimeout(6000);
    await page.goto(pathToFileURL(path.join(mockup, file)).href + '#new-metric=water-level');
    assert.ok(await page.isVisible('#sensorDialog'));
    assert.deepEqual(await page.locator('#sensorChecks input:checked').evaluateAll(xs=>xs.map(x=>x.value)), ['water-level']);
    await page.click('#sensorDialog .modal-close');
    await page.click('#addSensor');
    await page.fill('#metricSearch','鉄分濃度');
    await page.click('#modelManual');
    assert.equal(await page.inputValue('#typeName'),'鉄分濃度');
    await page.fill('#typeOtherUnit','mg/L');
    await page.click('#typeForm [type=submit]');
    const key = await page.inputValue('#partType');
    assert.match(key,/^type-/);
    assert.equal(await page.inputValue('#partUnitView'),'mg/L');
    assert.ok(!await page.isVisible('#partConfigure'));
    await page.click('#partForm [type=submit]');
    assert.equal(await page.locator('[data-part-edit="'+key+'"]').count(),1);
    await page.click('#addSensor');
    assert.ok(await page.isDisabled('[data-metric="'+key+'"]'));
  });

  test(file + ' counts model IDs, permits edits at capacity and frees a slot on removal', async t => {
    const page = await browser.newPage({locale:'ja-JP'});
    t.after(() => page.close());
    await page.goto(pathToFileURL(path.join(mockup, file)).href);
    const dialog = page.locator('#modelDialog');
    const save = dialog.locator('#modelSave');
    async function select(id) {
      await page.locator('#addSensor').click();
      await page.locator('#byModel').click();
      await dialog.locator('#modelChoice').selectOption(id);
    }
    await select('soil-orp');
    assert.equal(await page.evaluate(() => typeof window.TanokamiWiringReference), 'undefined');
    const link = new URL(await dialog.locator('#modelGuide').getAttribute('href'));
    assert.equal(new URLSearchParams(link.hash.slice(1)).get('model'), 'soil-orp');
    assert.equal(link.searchParams.get('theme'), file.includes('dark') ? 'dark' : null);
    await dialog.locator('[data-dismiss]').first().click();
    for (const [i,id] of models.entries()) {
      await select(id);
      assert.ok((await dialog.locator('#modelNode').innerText()).includes('空き '+(16-i)+' / 16枠'));
      if (id === 'ltr390') {
        await dialog.locator('#modelChoice').selectOption('soil-orp'); // same I²C address as SCD41
        assert.ok(await save.isDisabled());
        assert.match(await dialog.locator('#modelError').innerText(), /SCD41.*重なり/);
        await dialog.locator('#modelChoice').selectOption(id);
      }
      assert.ok(await save.isEnabled(), id);
      if (id === 'mb7040-tank') {
        await dialog.locator('#modelParam0').fill('100');
        await dialog.locator('#modelParam1').fill('50');
      }
      await save.click();
    }
    // Even a fully populated node must expand the detail panel, not scroll inside it.
    for (const width of [1440, 1280, 375]) {
      await page.setViewportSize({width, height: 800});
      const layout = await page.locator('#sensorInstalled').evaluate(list => {
        const card = list.closest('.sensor-detail-card');
        const rows = [...list.querySelectorAll('.installed-row')];
        return {
          count: rows.length,
          clipped: [card, list, ...rows].filter(el =>
            el.scrollHeight > el.clientHeight + 1 || el.scrollWidth > el.clientWidth + 1
          ).map(el => el.className),
          overlaps: rows.at(-1).getBoundingClientRect().bottom > document.querySelector('#sensorGap').getBoundingClientRect().top
        };
      });
      assert.ok(layout.count >= models.length);
      assert.deepEqual(layout.clipped, [], 'clipped sensor content at ' + width);
      assert.equal(layout.overlaps, false);
    }
    await page.setViewportSize({width: 1280, height: 720});
    await select('ezo-ec');
    assert.ok(await save.isDisabled(), 'the seventeenth model must be blocked');
    assert.match(await dialog.locator('#modelError').innerText(), /16枠/);
    await dialog.locator('#modelChoice').selectOption('mb7040-tank');
    assert.ok(await save.isEnabled(), 'an installed model can be edited');
    await dialog.locator('#modelParam1').fill('65');
    await save.click();
    await page.locator('[data-part-edit="tank-level"]').click();
    assert.equal(await dialog.locator('#modelParam1').inputValue(), '65');
    await save.click();
    await page.locator('[data-part-del="air-temp"]').click();
    await page.locator('#confirmPartRemove').click();
    await select('ezo-ec');
    await save.click();
    assert.equal(await page.locator('[data-part-edit="water-ec"]').count(), 1);
  });

  test(file + ' selects several outputs from a single probe and keeps previous registrations', async t => {
    const dark=file.includes('dark');
    const page=await browser.newPage({locale:'ja-JP',viewport:{width:dark?375:1140,height:dark?740:840}});
    t.after(()=>page.close());
    page.setDefaultTimeout(12000);
    const errors=[], writes=[];
    page.on('pageerror',e=>errors.push(e.message));
    await page.goto(pathToFileURL(path.join(mockup,file)).href);
    const seed=await page.evaluate(()=>({data:window.TANOKAMI_DATA,models:window.TANOKAMI_MODELS}));
    const n=seed.data.nodes.find(n=>n.id==='node-01');
    n.sensors=n.sensors.filter(s=>s.type==='temp');
    const keys=['moist','temp','ec','ph','n','p','k'];
    const choices=[2,1].flatMap(address=>keys.map((metric,i)=>({
      metric,method:'soil8',address,source:'rs485:'+address,register:0,gain:1,offset:0,
      value:(address===2?[24.1,22.3,0,6,45,61,null]:[31,25,684,6.1,30,45,89])[i],
      installed:metric==='temp'
    })));
    let state={state:'idle'};
    await page.route('http://receiver.test/**',async r=>{
      const request=r.request(),url=new URL(request.url());
      if(!url.pathname.startsWith('/api/'))return r.fulfill({path:path.join(mockup,path.basename(url.pathname))});
      if(url.pathname.endsWith('/data.js'))return r.fulfill({body:'window.TANOKAMI_DATA = '+JSON.stringify(seed.data)+';'});
      if(url.pathname.endsWith('/sensor-models'))return r.fulfill({json:{models:seed.models,config_version:2,probe_version:1,probe_groups:true}});
      if(request.method()==='GET')return r.fulfill({json:{}});
      assert.match(url.pathname,/\/probe$/);
      const body=request.postDataJSON();
      writes.push(body);
      if(body.action==='start')state={metric:body.metric,group:true,id:'a',free:8,received:Date.now(),state:'ready',choices};
      if(body.action==='confirm')state={ok:true,parts:body.choices.map(i=>({
        metric:choices[i].metric,reader:choices[i],config:'r~'+choices[i].metric+'~soil8~2~0~1~0@0123456789abcdef',source:'rs485:2'
      }))};
      return r.fulfill({json:state});
    });
    await page.goto('http://receiver.test/'+file+'?node=node-01#probe-metric=moist');
    await page.click('#probeSubmit');
    await page.waitForSelector('#probeSource');
    assert.equal(writes.at(-1).group,true);
    assert.ok(await page.isDisabled('#probeSubmit'));
    await page.selectOption('#probeSource','rs485:1');
    assert.match(await page.innerText('#probeResults'),/31 %/);
    await page.locator('.probe-tools button').click();
    await page.selectOption('#probeSource','rs485:2');
    const output=page.locator('.probe-output');
    assert.equal(await output.count(),7);
    assert.equal(await page.locator('.probe-output input:enabled:checked').count(),1);
    assert.ok(await output.nth(1).locator('input').isDisabled());
    assert.ok(await output.nth(6).locator('input').isDisabled());
    assert.match(await output.nth(2).innerText(),/0 /);
    assert.match(await output.nth(4).innerText(),/EC由来の参考値/);
    assert.match(await output.nth(6).innerText(),/欠測/);
    assert.doesNotMatch(await page.innerText('#probeResults'),/塩分/);
    await page.locator('.probe-tools button').click();
    assert.equal(await page.locator('.probe-output input:enabled:checked').count(),5);
    await page.locator('.probe-tools button').click();
    assert.ok(await page.isDisabled('#probeSubmit'));
    await output.nth(0).click();await output.nth(2).click();
    await output.nth(3).locator('input').press('Space');
    assert.equal(await page.innerText('#probeSubmit'),'3項目を登録');
    assert.ok(await page.locator('#probeDialog').evaluate(d=>[d,...d.querySelectorAll('.modal-body,.probe-output')].every(x=>x.scrollWidth<=x.clientWidth)));
    assert.equal(await page.innerText('#installedCount'),'1');
    await page.click('#probeSubmit');
    await page.waitForSelector('[data-part-edit="moist"]');
    assert.deepEqual(writes.at(-1).choices,[0,2,3]);
    assert.equal(writes.filter(w=>w.action==='confirm').length,1);
    assert.equal(await page.innerText('#installedCount'),'4');
    assert.equal(await page.locator('[data-part-edit="p"]').count(),0);
    // A completed trial on a fully registered device is review-only.
    state={state:'ready',id:'b',metric:'moist',group:true,free:1,received:Date.now(),
      choices:choices.slice(0,7).map((c,i)=>({...c,installed:true,value:c.value??153,
        received:Date.now()-Math.floor((6-i)/3)*300000}))};
    await page.click('[data-part-edit="moist"]');
    await page.click('#partProbe');
    await page.waitForSelector('.probe-output');
    assert.equal(await page.innerText('#probeTitle'),'測定値を確認');
    assert.equal(await page.locator('.probe-output input:checked:disabled').count(),7);
    assert.equal(await page.innerText('#probeSubmit'),'完了');
    await page.click('#probeSubmit');
    await page.waitForSelector('#probeDialog',{state:'hidden'});
    assert.equal(writes.at(-1).action,'cancel');
    assert.equal(writes.filter(w=>w.action==='confirm').length,1);
    assert.deepEqual(errors,[]);
  });

  test(file + ' checks the live preview, manual scaling, endpoint choice and explicit registration', async t => {
    const page = await browser.newPage({locale:'ja-JP',viewport:{width:file.includes('dark')?375:1120,height:820}});
    t.after(()=>page.close());
    page.setDefaultTimeout(11000);
    const errors=[], writes=[];
    page.on('pageerror',e=>errors.push(e.message));
    await page.goto(pathToFileURL(path.join(mockup,file)).href);
    const seed=await page.evaluate(()=>({data:window.TANOKAMI_DATA,models:window.TANOKAMI_MODELS}));
    for(const [key,name,unit] of [['illuminance','照度','lx'],['water-level','水位','cm']]){
      if(!seed.data.sensorTypes.some(t=>t.key===key))seed.data.sensorTypes.push({key,name,unit,units:[unit],calDays:0,builtin:true});
    }
    const choices=[35,92].map((address,i)=>({metric:'illuminance',method:'lux',address,register:0,gain:1,offset:0,value:i?42:0}));
    let state={state:'idle'};
    await page.route('http://receiver.test/**',async r=>{
      const request=r.request(),url=new URL(request.url());
      if (!url.pathname.startsWith('/api/'))return r.fulfill({path:path.join(mockup,path.basename(url.pathname))});
      if (url.pathname.endsWith('/data.js'))return r.fulfill({body:'window.TANOKAMI_DATA = '+JSON.stringify(seed.data)+';'});
      if (url.pathname.endsWith('/sensor-models'))return r.fulfill({json:{models:seed.models,config_version:2,probe_version:1}});
      if (request.method()==='GET')return r.fulfill({json:{}});
      assert.match(url.pathname,/\/probe$/);
      const body=request.postDataJSON();
      writes.push(body);
      if(body.action==='start')state={metric:body.metric,id:'a',received:Date.now(),state:body.manual?'empty':'ready',choices};
      if(body.action==='cancel')state={state:'idle'};
      if(body.action==='confirm')state={metric:body.metric,reader:choices[body.choice],config:'r~illuminance~lux~35~0~1~0@1234567890abcdef',source:'i2c:23'};
      return r.fulfill({json:state});
    });
    await page.goto('http://receiver.test/'+file+'?node=node-01#probe-metric=illuminance');
    await page.waitForSelector('#probeMethod');
    assert.equal(await page.inputValue('#probeMethod'),'auto');
    await page.click('#probeSubmit');
    await page.waitForSelector('#probeResults input');
    assert.match(await page.innerText('#probeResults'),/0 lx/);
    assert.ok(await page.isDisabled('#probeSubmit'));
    assert.equal(await page.locator('[data-part-edit="illuminance"]').count(),0);
    assert.ok(await page.locator('#probeDialog').evaluate(d=>d.scrollWidth<=d.clientWidth));
    await page.locator('#probeResults label').first().click();
    await page.click('#probeSubmit');
    await page.waitForSelector('[data-part-edit="illuminance"]');
    assert.equal(writes.at(-1).choice,0);
    assert.match(await page.innerText('#sensorInstalled'),/0x23/);
    await page.click('#addSensor');
    await page.click('[data-metric="water-level"]');
    state={state:'idle'};
    await page.click('#partProbe');
    // The dialog is inert until the asynchronous status check has completed.
    await page.locator('#probeForm:not([inert]) #probeMethod').waitFor();
    await page.selectOption('#probeMethod','s16');
    await page.fill('#probeAddress','7');await page.fill('#probeRegister','12');
    await page.fill('#probeGain','0.1');await page.fill('#probeOffset','-3');
    assert.equal(await page.inputValue('#probeAddress'),'7');
    await page.click('#probeSubmit');
    await page.locator('#probeState').filter({hasText:'値を取得できません'}).waitFor();
    assert.deepEqual(writes.at(-1).manual,{metric:'water-level',method:'s16',address:7,register:12,gain:0.1,offset:-3});
    assert.ok(!await page.isVisible('#probeSubmit'));
    await page.click('#probeCancel');
    assert.equal(await page.inputValue('#probeRegister'),'12');
    assert.equal(writes.filter(w=>w.action==='confirm').length,1);
    assert.deepEqual(errors,[]);
  });

  test(file + ' retains the selection and form on a failed write, then retries once', async t => {
    const page = await browser.newPage({locale:'ja-JP'});
    t.after(() => page.close());
    await page.goto(pathToFileURL(path.join(mockup, file)).href);
    const seed = await page.evaluate(() => ({data: window.TANOKAMI_DATA, models: window.TANOKAMI_MODELS}));
    seed.data.sensorTypes.push({key: 'qa-type', name: 'QA', unit: 'none', units: ['none'], calDays: 30, builtin: false});
    const attempts = [];
    let pendingResponse;
    let pendingRefresh;
    await page.route('http://receiver.test/**', async route => {
      const req = route.request();
      const url = new URL(req.url());
      if (!url.pathname.startsWith('/api/')) {
        return route.fulfill({path: path.join(mockup, path.basename(url.pathname))});
      }
      if (req.method() !== 'GET') {
        attempts.push([req.method(), url.pathname, req.postData()]);
        await pendingResponse;
        return route.fulfill(attempts.length % 2
          ? {status: 503, json: {detail: 'QA 保存失敗'}}
          : {json: {ok: true}});
      }
      if (url.pathname.endsWith('/data.js')) {
        if (pendingRefresh && req.resourceType() === 'fetch') await pendingRefresh;
        return route.fulfill({body: 'window.TANOKAMI_DATA = ' + JSON.stringify(seed.data) + ';'});
      }
      if (url.pathname.endsWith('/sensor-models')) return route.fulfill({json: {models: seed.models, config_version: 2}});
      return route.fulfill({json: {}});
    });
    await page.goto('http://receiver.test/' + file);
    assert.equal(await page.evaluate(() => window.TANOKAMI_SENSORS_API.live), true);
    async function retry(dialogId, submit, method, endpoint, unchanged, staysOpen = false) {
      const dialog = page.locator(dialogId);
      const start = attempts.length;
      let release;
      pendingResponse = new Promise(resolve => { release = resolve; });
      try {
        const sent = page.waitForRequest(req => req.method() === method && new URL(req.url()).pathname.endsWith(endpoint));
        await submit.click();
        await sent;
        assert.ok(await submit.isDisabled());
        await submit.evaluate(button => button.click());
        await page.keyboard.press('Escape');
        assert.ok(await dialog.isVisible());
      } finally { release(); }
      await dialog.getByRole('alert').filter({hasText: 'QA 保存失敗'}).waitFor();
      assert.ok(await dialog.isVisible());
      await unchanged();
      await submit.click();
      if (staysOpen) await submit.waitFor({state: 'detached'});
      else await dialog.waitFor({state: 'hidden'});
      assert.equal(attempts.length, start + 2);
      assert.deepEqual(attempts[start], attempts[start + 1]);
      assert.equal(attempts[start][0], method);
      assert.ok(attempts[start][1].endsWith(endpoint), attempts[start][1]);
    }
    await page.locator('#recordCal').click();
    const cal = page.locator('#calDialog');
    await cal.locator('input[name="calTarget"]').first().check();
    await cal.locator('#calDate').fill('2025-01-01');
    await cal.locator('#calBy').fill('QA');
    await cal.locator('#calNote').fill('校正再試行');
    await retry('#calDialog', cal.locator('[type=submit]'), 'POST', '/calibrations', async () => {
      assert.equal(await cal.locator('#calNote').inputValue(), '校正再試行');
      assert.equal(await page.locator('#calHistoryCount').innerText(), '0件');
    });
    assert.equal(await page.locator('#calHistoryCount').innerText(), '1件');
    const firstCalibration = seed.data.nodes.find(n => n.id === 'node-01').sensors.find(s => s.type === 'moist').cal;
    await page.locator('[data-part-edit="moist"]').click();
    assert.equal(await page.locator('#partCal').inputValue(), firstCalibration, 'a backdated record keeps the latest calibration date');
    await page.keyboard.press('Escape');

    const part = page.locator('[data-part-del="moist"]');
    await part.click();
    await retry('#partRemoveDialog', page.locator('#confirmPartRemove'), 'DELETE', '/sensors/moist',
      async () => assert.equal(await part.count(), 1));
    assert.equal(await part.count(), 0);

    await page.locator('#manageTypes').click();
    const type = page.locator('[data-type-del="qa-type"]');
    await retry('#typeDialog', type, 'DELETE', '/sensor-types/qa-type', async () => assert.equal(await type.count(), 1), true);
    await page.keyboard.press('Escape');

    const row = page.locator('[data-del="node-01"]');
    let releaseRefresh;
    pendingRefresh = new Promise(resolve => { releaseRefresh = resolve; });
    try {
      const loading = page.waitForRequest(req => req.resourceType() === 'fetch' && req.url().endsWith('/data.js'));
      await page.locator('#refreshReadings').click();
      await loading;
      await row.click();
      await retry('#deleteDialog', page.locator('#confirmDelete'), 'DELETE', '/node-01',
        async () => assert.equal(await row.count(), 1));
    } finally { releaseRefresh(); }
    await page.waitForFunction(() => !document.querySelector('#refreshReadings').disabled);
    assert.equal(await row.count(), 0);
  });
}
