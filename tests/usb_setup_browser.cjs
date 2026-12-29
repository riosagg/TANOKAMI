// node tests/usb_setup_browser.cjs [URL of sensor-setup.html]
const assert = require('node:assert/strict');
const {after, before, test} = require('node:test');
const path = require('node:path');
const {pathToFileURL} = require('node:url');
const {chromium} = require(require('node:fs').existsSync(path.join(__dirname,'../webflash/node_modules/playwright-core'))
  ? '../webflash/node_modules/playwright-core' : 'playwright');

const guide = new URL(process.argv[2] || pathToFileURL(path.resolve(__dirname, '../mockup/sensor-setup.html')));
let browser;

before(async () => { browser = await chromium.launch({executablePath: process.env.CHROME_PATH || undefined}); });
after(async () => { if (browser) await browser.close(); });

async function capture(page, name) {
  const dir = process.env.USB_SCREENSHOT_DIR;
  if (dir) await page.screenshot({path: path.join(dir, name + '.png'), fullPage: true});
}

async function checkWidth(page) {
  assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth));
}

for (const scenario of [
  {theme: 'light', transport: 'wifi', width: 1440, board: /XIAO ESP32C3/, model: 'soil-kit', name: '7-in-1土壌計（8レジスタ仕様）', value: /28\.5%/},
  {theme: 'dark', transport: 'lora', width: 390, board: /ESP32-S3 DevKitC-1/, model: 'bh1750', name: 'ROHM BH1750FVI', value: /850lx/}
]) {
  test(scenario.theme + ' completes USB setup without accessing a device and returns to the same wiring guide', async t => {
    const page = await browser.newPage({locale:'ja-JP',viewport: {width: scenario.width, height: 860}, reducedMotion: 'reduce'});
    t.after(() => page.close());
    page.setDefaultTimeout(5000);
    const errors = [];
    page.on('pageerror', error => errors.push(error.message));
    page.on('console', msg => { if (msg.type() === 'error') errors.push(msg.text()); });
    await page.addInitScript(() => {
      if (!location.pathname.endsWith('/usb-setup.html')) return;
      window.unexpectedDemoAccess = [];
      for (const name of ['serial', 'usb', 'bluetooth']) {
        Object.defineProperty(navigator, name, {get() { window.unexpectedDemoAccess.push(name); }});
      }
      for (const name of ['fetch', 'XMLHttpRequest']) {
        window[name] = function () { window.unexpectedDemoAccess.push(name); throw Error(name); };
      }
      Storage.prototype.setItem = function () { window.unexpectedDemoAccess.push('storage'); };
    });

    const entry = new URL(guide);
    if (scenario.theme === 'dark') entry.searchParams.set('theme', 'dark');
    else entry.searchParams.delete('theme');
    entry.hash = new URLSearchParams({node: 'node-01'}).toString();
    await page.goto(entry.href);
    const start = page.getByRole('link', {name: 'USBセットアップへ'});
    assert.equal(await start.count(), 1);
    await page.locator('[data-model="' + scenario.model + '"]').click();
    await page.getByLabel('子機の基板').selectOption('xiao-c3');
    assert.equal(await page.locator('#wifiDiagram').isVisible(), true);
    assert.match(await page.locator('#wiringRows').innerText(), scenario.model === 'soil-kit' ? /MAX3485のDI\s*と\s*D6/ : /SDA\s*と\s*D4/);
    if (scenario.transport === 'lora') {
      const wifiMode = page.getByRole('radio', {name: 'Wi-Fi', exact: true});
      await wifiMode.focus();
      await page.keyboard.press('ArrowRight');
      assert.equal(await page.locator('#wifiDiagram').isVisible(), false);
      assert.match(await page.locator('#loraDiagram').innerText(), /LoRa無線/);
      assert.equal(await page.locator('#gatewayMapPrompt').isVisible(), true);
      await page.getByLabel('中継機の基板').selectOption('devkit-s3');
      assert.deepEqual(await page.locator('#childPinMap tbody tr').nth(2).locator('td').allTextContents(), ['D8 / GPIO8', 'RXD（7）']);
      assert.deepEqual(await page.locator('#childPinMap tbody tr').nth(4).locator('td').allTextContents(), ['D0 / GPIO2', 'M0（5）とM1（6）']);
      assert.deepEqual(await page.locator('#gatewayPinMap tbody tr').nth(2).locator('td').allTextContents(), ['GPIO15', 'RXD（7）']);
      assert.equal(await page.locator('#xiaoLoraNote').isVisible(), true);
      await page.getByLabel('中継機の基板').selectOption('xiao-c3');
      assert.deepEqual(await page.locator('#gatewayPinMap tbody tr').nth(2).locator('td').allTextContents(), ['D6 / GPIO21', 'RXD（7）']);
      await page.getByLabel('中継機の基板').selectOption('devkit-s3');
      await page.getByLabel('子機の基板').selectOption('devkit-s3');
      assert.deepEqual(await page.locator('#childPinMap tbody tr').nth(3).locator('td').allTextContents(), ['GPIO16', 'TXD（8）']);
      assert.equal(await page.locator('#xiaoLoraNote').isVisible(), false);
      await page.getByLabel('子機の基板').selectOption('xiao-c3');
    }
    await checkWidth(page);
    await page.locator('#startCheck').click();
    await page.locator('#nodeChoice').selectOption('nursery');
    await page.locator('#backWire').click();
    assert.equal(await start.count(), 1);
    const setup = new URL(await start.getAttribute('href'), entry);
    const forwarded = new URLSearchParams(setup.hash.slice(1));
    assert.equal(forwarded.get('model'), scenario.model);
    assert.equal(forwarded.get('node'), 'node-01');
    assert.equal(forwarded.get('placement'), 'nursery');
    assert.equal(forwarded.get('transport'), scenario.transport);
    assert.equal(forwarded.get('board'), 'xiao-c3');
    await capture(page, 'usb-guide-' + scenario.theme);
    await start.click();
    await page.waitForURL(setup.href);
    assert.equal(await page.locator('html').getAttribute('data-theme'), scenario.theme === 'dark' ? 'dark' : null);
    assert.equal(await page.locator('.usb-demo input[type="password"]').count(), 0);
    assert.equal(await page.locator('input[type="password"]:visible').count(), 0);
    assert.equal(await page.locator('#pairModel').inputValue(), scenario.model);
    await page.locator('#existingSetup > summary').click();
    const wifi = page.getByRole('radio', {name: /Wi-Fi/});
    const lora = page.getByRole('radio', {name: /LoRa/});
    const wifiOpen = page.getByRole('link', {name: 'WindowsでWi-Fiの設定を開く'});
    const loraOpen = page.getByRole('link', {name: 'WindowsでLoRaの設定を開く'});
    assert.equal(await wifi.isChecked(), scenario.transport === 'wifi');
    assert.equal(await page.locator('#usbBoardSummary').isVisible(), true);
    if (scenario.transport === 'wifi') {
      assert.equal(await wifiOpen.getAttribute('href'), 'tanokami-esp32-wifi:setup');
      assert.equal(await loraOpen.isVisible(), false);
      assert.equal(await page.getByText('Wi-Fiで初回受信を確認しました').isVisible(), true);
      await wifi.focus();
      await page.keyboard.press('ArrowRight');
    } else {
      assert.match(await page.locator('#usbBoardSummary').innerText(), /中継機 ESP32-S3 DevKitC-1/);
      await lora.focus();
    }
    assert.equal(await lora.isChecked(), true);
    assert.equal(await loraOpen.getAttribute('href'), 'tanokami-esp32-lora:setup');
    assert.equal(await wifiOpen.isVisible(), false);
    await page.keyboard.press('Tab');
    assert.equal(await loraOpen.evaluate(el => el === document.activeElement), true);
    assert.equal(await page.getByText('受付完了（計測値あり）').isVisible(), true);
    assert.equal(await page.getByText('Wi-Fiで初回受信を確認しました').isVisible(), false);
    const deviceLink = new URL(await page.getByRole('link', {
      name: scenario.model === 'soil-kit' ? '子機の受信を確認する' : 'センサーの測定値を確認する'
    }).getAttribute('href'));
    assert.equal(path.basename(deviceLink.pathname), scenario.theme === 'dark' ? 'sensors-dark.html' : 'devices.html');
    assert.equal(deviceLink.searchParams.get('node'), 'node-01');
    const register = new URL(await page.getByRole('link', {name: 'この型番の登録に進む'}).getAttribute('href'));
    assert.equal(new URLSearchParams(register.hash.slice(1)).get('model'), scenario.model);
    await checkWidth(page);
    await capture(page, 'usb-transport-' + scenario.theme);
    await page.locator('.usb-launch-help > summary').click();
    assert.equal(await page.getByText('Setup-ESP32.cmd', {exact: true}).isVisible(), true);
    await page.locator('.usb-demo > summary').click();
    assert.equal(await page.locator('#usbModel').innerText(), scenario.name);

    const board = page.getByRole('radio', {name: scenario.board});
    await board.focus();
    await page.keyboard.press('Space');
    assert.equal(await board.isChecked(), true);
    const port = page.getByLabel('USBポート（見本）');
    await port.selectOption('missing');
    await page.getByRole('button', {name: 'USB接続を試す'}).click();
    await page.getByRole('alert').filter({hasText: 'USBケーブル'}).waitFor();
    assert.equal(await port.getAttribute('aria-invalid'), 'true');
    assert.equal(await port.evaluate(el => el === document.activeElement), true);
    await port.selectOption('COM5');
    await page.getByRole('button', {name: 'USB接続を試す'}).click();
    assert.equal(await page.locator('#flashTitle').evaluate(el => el === document.activeElement), true);

    await page.getByRole('button', {name: '書き込みを試す'}).click();
    await page.getByRole('progressbar', {name: /書き込みの進み具合/}).waitFor();
    assert.equal(await page.getByRole('button', {name: '書き込みを試す'}).getAttribute('aria-disabled'), 'true');
    await page.getByRole('status').filter({hasText: '書き込み完了'}).waitFor();
    await capture(page, 'usb-flash-' + scenario.theme);
    await page.getByRole('button', {name: 'Wi-Fi設定へ進む'}).click();
    const network = page.getByLabel('Wi-Fi（見本）');
    await network.selectOption('5g');
    await page.getByRole('button', {name: 'Wi-Fi接続を試す'}).click();
    await page.getByRole('alert').filter({hasText: '2.4 GHz'}).waitFor();
    await network.selectOption('2g');
    await page.getByRole('button', {name: 'Wi-Fi接続を試す'}).click();
    assert.equal(await page.locator('#receiveStatus').innerText(), '受信待ち');
    await page.getByRole('button', {name: '初回受信を試す'}).click();
    assert.equal(await page.locator('#receiveStatus').innerText(), '初回受信（見本）');
    assert.match((await page.locator('#usbReadings').innerText()).replace(/\s/g, ''), scenario.value);
    await checkWidth(page);
    assert.deepEqual(await page.evaluate(() => window.unexpectedDemoAccess), []);
    await capture(page, 'usb-receive-' + scenario.theme);
    if (scenario.theme === 'dark') {
      await page.setViewportSize({width: 320, height: 720});
      await page.addStyleTag({content: 'html { --text-scale: 1.25 !important; }'});
      await checkWidth(page);
    }

    await page.getByRole('link', {name: '導入ガイドに戻る', exact: true}).click();
    await page.locator('#wireModel').filter({hasText: scenario.name}).waitFor();
    assert.equal(await page.locator('#wireModel').innerText(), scenario.name);
    assert.equal(await page.locator('#nodeChoice').inputValue(), 'nursery');
    assert.equal(await page.getByRole('radio', {name: 'LoRa', exact: true}).isChecked(), true);
    assert.equal(await page.getByLabel('子機の基板').inputValue(), 'xiao-c3');
    assert.equal(new URLSearchParams(new URL(page.url()).hash.slice(1)).get('node'), 'node-01');
    assert.deepEqual(errors, []);
  });
}

test('changing the board requires a new demo write and repeating clears the selections', async t => {
  const page = await browser.newPage({locale:'ja-JP'});
  t.after(() => page.close());
  await page.goto(new URL('usb-setup.html', guide).href);
  await page.locator('.usb-demo > summary').click();
  await page.getByRole('radio', {name: /XIAO ESP32C3/}).check();
  await page.getByLabel('USBポート（見本）').selectOption('COM5');
  await page.getByRole('button', {name: 'USB接続を試す'}).click();
  await page.getByRole('button', {name: '書き込みを試す'}).click();
  await page.getByRole('status').filter({hasText: '書き込み完了'}).waitFor();
  await page.getByRole('button', {name: 'USB接続に戻る'}).click();
  await page.getByRole('radio', {name: /ESP32-S3 DevKitC-1/}).check();
  await page.getByRole('button', {name: 'USB接続を試す'}).click();
  assert.equal(await page.getByRole('button', {name: '書き込みを試す'}).isVisible(), true);
  await page.getByRole('button', {name: '書き込みを試す'}).click();
  await page.getByRole('button', {name: 'Wi-Fi設定へ進む'}).click();
  await page.getByLabel('Wi-Fi（見本）').selectOption('2g');
  await page.getByRole('button', {name: 'Wi-Fi接続を試す'}).click();
  await page.getByRole('button', {name: '初回受信を試す'}).click();
  await page.getByRole('button', {name: 'もう一度試す'}).click();
  assert.equal(await page.locator('input[name="board"]:checked').count(), 0);
  assert.equal(await page.getByLabel('USBポート（見本）').inputValue(), '');
});

test('LoRa wiring flags the shared XIAO pin for a pulse sensor and guides use of the other board', async t => {
  const page = await browser.newPage({locale:'ja-JP',viewport: {width: 320, height: 740}});
  t.after(() => page.close());
  await page.goto(guide.href);
  await page.locator('[data-model="sen0217"]').click();
  await page.getByRole('radio', {name: 'LoRa', exact: true}).check();
  await page.getByLabel('子機の基板').selectOption('xiao-c3');
  assert.equal(await page.locator('#wiringConflict').isVisible(), true);
  assert.equal(await page.locator('#wiringRows').isVisible(), false);
  await page.getByLabel('子機の基板').selectOption('devkit-s3');
  assert.equal(await page.locator('#wiringConflict').isVisible(), false);
  assert.match(await page.locator('#wiringRows').innerText(), /GPIO7/);
  await checkWidth(page);
});

test('the Windows launch choice works with scripts disabled', async t => {
  const page = await browser.newPage({locale:'ja-JP',javaScriptEnabled: false});
  t.after(() => page.close());
  await page.goto(new URL('usb-setup.html', guide).href);
  assert.equal(await page.getByRole('link', {name: /WindowsでWi-Fi/}).getAttribute('href'), 'tanokami-esp32-wifi:setup');
  await page.getByRole('radio', {name: /LoRa/}).check();
  assert.equal(await page.getByRole('link', {name: /WindowsでLoRa/}).getAttribute('href'), 'tanokami-esp32-lora:setup');
  assert.equal(await page.getByRole('link', {name: /WindowsでWi-Fi/}).isVisible(), false);
  assert.equal(await page.getByText('受付完了（計測値あり）').isVisible(), true);
  assert.equal(await page.getByRole('link', {name: '子機の受信を確認する'}).getAttribute('href'), 'devices.html');
});

// Serve the actual UI from a local fixture. No request may reach a real USB API.
for (const scenario of ['wifi','lora','preview']) {
  const preview = scenario==='preview', mode=preview?'wifi':scenario;
  test('new node: '+scenario+' requires confirmation and actual readings', async t => {
    const dark = mode === 'lora';
    const page = await browser.newPage({locale:'ja-JP',viewport:{width:dark?375:1280,height:900}});
    t.after(() => page.close());
    const errors = [], roles = [];
    let sent, state = 'writing';
    page.on('pageerror', e => errors.push(e.message));
    await page.route('**/*', route => {
      const request = route.request(), url = new URL(request.url());
      if (url.origin !== 'https://setup.test') return route.abort();
      if (!url.pathname.startsWith('/api/')) {
        return route.fulfill({path:path.join(__dirname,'../mockup',path.basename(url.pathname))});
      }
      const action = path.basename(url.pathname);
      if (action === 'detect') roles.push(request.postDataJSON().role);
      if (action === 'start') sent = request.postDataJSON();
      const results = {
        settings:{crops:[{crop:'fixture',label:'テーブルヤシ'}]},
        begin:{session:'test',profiles:{test:'保存したWi-Fi'}}, detect:{chip:'C3'},
        start:{started:true}, status:{stage:state,device:'soil-node-test',bed:'窓辺',
          transport:mode,values:preview?{}:{moist:0,temp:22.4},received:Date.now(),probe_metric:preview?'air-temp':undefined}
      };
      if (action === 'status') state = 'complete';
      return route.fulfill({json:results[action]});
    });
    await page.goto('https://setup.test/usb-setup.html'+(dark?'?theme=dark#transport=lora':''));
    const next = page.locator('#pairNext');
    assert.equal(await page.evaluate(() => typeof window.TanokamiWiringReference), 'undefined');
    const ref = new URL(await page.locator('#pairOptions a').getAttribute('href'));
    assert.equal(new URLSearchParams(ref.hash.slice(1)).get('model'), 'soil-kit');
    assert.equal(ref.searchParams.get('theme'), dark ? 'dark' : null);
    if(preview){
      await page.selectOption('#pairMetric','air-temp');
      await page.check('#pairLater');
      assert.ok(!await page.isVisible('#pairModel'));
    } else {
    await page.click('#pairAnother');
    await page.selectOption('#pairModel','sht3x');
    await page.click('#pairAnother');
    await page.selectOption('#pairModel','atmos41'); // shares air temperature with SHT3x
    await next.click();
    assert.match(await page.locator('#pairError').innerText(), /重なり/);
    assert.ok(await page.locator('#pairModel').isVisible());
    await page.selectOption('#pairModel','bh1750');
    }
    await next.click();
    await page.locator('[data-page="1"]').waitFor();
    await next.click();
    if (dark) {
      await page.getByRole('button',{name:'中継機を確認'}).click();
    }
    await page.fill('#pairBed','窓辺');
    await page.selectOption('#pairCrop','fixture');
    await checkWidth(page);
    await next.click();
    await next.click();
    assert.equal(sent,undefined);
    await page.check('#pairConsent');
    await next.click();
    await page.locator('#pairView').waitFor({timeout:8000});
    assert.equal(sent.transport,mode);
    assert.equal(sent.profile,dark?'':'test');
    assert.equal(sent.password,'');
    assert.deepEqual(roles,dark?['child','gateway']:['child']);
    assert.deepEqual(sent.models.map(m => m.ID), preview?[]:['soil-kit','sht3x','bh1750']);
    if(preview){
      assert.equal(sent.probeMetric,'air-temp');
      assert.match(await page.getAttribute('#pairView','href'),/node=node-test#probe-metric=air-temp/);
    }
    assert.equal(sent.salt,false);
    if(!preview)assert.match(await page.locator('#pairValues').innerText(),/0 %/);
    assert.deepEqual(errors,[]);
    await checkWidth(page);
  });
}

test('conflicts are checked before USB and C3 LoRa is checked before detecting a gateway', async t => {
  const page = await browser.newPage({locale:'ja-JP'});
  t.after(() => page.close());
  const calls = [];
  await page.route('**/*', route => {
    const url = new URL(route.request().url());
    if (url.origin !== 'https://setup.test') return route.abort();
    if (!url.pathname.startsWith('/api/')) {
      return route.fulfill({path:path.join(__dirname,'../mockup',path.basename(url.pathname))});
    }
    const action = path.basename(url.pathname);
    calls.push(action);
    return route.fulfill({json: {settings:{crops:[]},begin:{session:'test'},detect:{chip:'C3'}}[action]});
  });
  await page.goto('https://setup.test/usb-setup.html#transport=lora');
  const select = id => page.selectOption('#pairModel',id);
  const add = () => page.click('#pairAnother');
  const next = () => page.click('#pairNext');
  await select('sq110');
  await add();
  await select('sp110');
  // Check the native option state directly. Playwright 1.57 isDisabled() consults the parent select.
  const firstSlot=page.locator('#pairSlot option[value="0"]');
  assert.ok(await firstSlot.evaluate(o=>o.disabled && o.matches(':disabled')));
  assert.equal(await page.inputValue('#pairSlot'),'1');
  await page.selectOption('#pairSlot','2');
  await page.click('#pairModels button');
  assert.ok(await firstSlot.evaluate(o=>!o.disabled && o.matches(':enabled')));
  assert.equal(await page.inputValue('#pairSlot'),'2');
  await select('sen0217');
  await add();
  await select('reed375');
  await add();
  assert.match(await page.innerText('#pairError'),/重なり/);
  await next();
  // Reading saved gateway metadata is allowed. No USB inventory or write before conflict checks.
  assert.deepEqual(calls.sort(),['gateway-list','status']);
  await select('sht3x');
  await next();
  await page.locator('#pairTransport').waitFor({timeout:4000});
  await next();
  await page.locator('#pairError').filter({hasText:'LoRa'}).waitFor({timeout:4000});
  assert.equal(calls.filter(a=>a==='detect').length,1);
  await page.check('#pairTransport input[value="wifi"]');
  await next();
  await page.locator('#pairBed').waitFor({timeout:4000});
  assert.ok(!calls.includes('start'));
});

test('USB setup filters hardware by measurement and keeps the salt channel opt-in', async t=>{
  const p=await browser.newPage({locale:'ja-JP',viewport:{width:375,height:840}});
  t.after(()=>p.close());
  p.setDefaultTimeout(6000);
  await p.goto(new URL('usb-setup.html',guide).href);
  const options=()=>p.locator('#pairModel option').evaluateAll(rows=>rows.map(o=>o.value));
  assert.equal(await p.locator('#pairMetric option').count(),60);
  assert.doesNotMatch(await p.innerText('#pairModel'), /同梱|付属/);
  await p.selectOption('#pairMetric','air-rh');
  assert.match(await p.getAttribute('#pairManual','href'), /sensors\.html#new-metric=air-rh$/);
  assert.deepEqual(await options(),['','sht3x','atmos41']);
  assert.equal(await p.inputValue('#pairModel'),'');
  await p.selectOption('#pairModel','sht3x');
  await p.click('#pairAnother');
  assert.equal(await p.inputValue('#pairMetric'),'');
  assert.ok(!await p.isVisible('#pairManual'));
  await p.selectOption('#pairMetric','illuminance');
  assert.deepEqual(await options(),['bh1750']);
  await p.fill('#pairSearch','成分量');
  assert.deepEqual(await options(),['soil-kit']);
  await p.selectOption('#pairMetric','salt');
  assert.ok(!await p.isChecked('#pairSalt'));
  await p.click('#pairAnother');
  assert.match(await p.innerText('#pairError'),/塩分/);
  assert.equal(await p.locator('#pairModels button').count(),1);
  assert.ok(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
});

for (const variant of ['wifi','lora','add','win-add']) for (const dark of [false,true]) {
  const lora=variant!=='wifi',win=variant==='win-add',add=variant.endsWith('add'),hub='soil-node-1111111111';
  test('USB session from the local launcher '+variant+' '+(dark?'dark':'light'), async t => {
    const page = await browser.newPage({locale:'ja-JP',viewport:{width:dark?390:1366,height:820}});
    t.after(()=>page.close());
    page.setDefaultTimeout(5000);
    const errors=[];
    page.on('pageerror',e=>errors.push(e.message));
    const ticket='a'.repeat(64);
    let sent, scoped=!win;
    const roles=[];
    if(lora) await page.addInitScript(()=>{
      Object.defineProperty(navigator,'serial',{value:{requestPort:async()=>({})}});
    });
    const origin='https://127.0.0.1:8443';
    await page.route('**/*',route=>{
      const req=route.request(), url=new URL(req.url());
      if(url.origin!==origin) return route.abort();
      if(lora && url.pathname==='/xiao-wifi.js')return route.fulfill({contentType:'text/javascript',body:
        "export async function flash(port,progress,images){return {label:images.role,fingerprint:(images.role==='child'?'a':'b').repeat(64)}}"
      });
      if(!url.pathname.startsWith('/api/')) {
        return route.fulfill({path:path.join(__dirname,'../mockup',path.basename(url.pathname))});
      }
      const action=path.basename(url.pathname);
      const grant=req.headers()['x-tanokami-usb'];
      if(url.pathname.startsWith('/api/v1/usb/')) assert.equal(grant,win?undefined:ticket);
      else assert.equal(grant,undefined);
      if(action==='gateway-list')return route.fulfill({json:{gateways:add?[{id:hub,version:'0.9.0',chip:'C3',name:'試験農場',limit:8,count:2,online:true}]:[]}});
      if(action==='health') return route.fulfill({json:{ok:true},headers:{'X-Tanokami-Setup':win?'windows':'unix',...(scoped?{'X-Tanokami-Scope':'pc'}:{})}});
      if(action==='radio-images')return route.fulfill({json:{role:req.postDataJSON().role}});
      if(action==='detect')roles.push(req.postDataJSON());
      if(action==='start')sent=req.postDataJSON();
      const reply={
        settings:{crops:[{crop:'fixture',label:'試験'}]},begin:{session:'s',universal:true,radioUSB:true},
        status:sent?{stage:'complete',device:'soil-node-0000000001',bed:'試験',transport:sent.transport,values:{moist:0,temp:22.4},received:Date.now()}:{stage:''},
        start:{started:true},detect:{chip:'C3',profile:'C3-usb-4'}
      };
      return route.fulfill({json:reply[action]||{}});
    });
    const pathName=origin+'/usb-setup.html';
    if(win)await page.goto(pathName+(dark?'?theme=dark':''));
    else{
    await page.goto(pathName);
    await page.locator('#firstReceiver:visible').waitFor();
    assert.match(await page.innerText('#firstReceiver'), /--lan/);
    scoped=false;
    await page.reload();
    await page.locator('#firstReceiver:visible').waitFor();
    assert.match(await page.innerText('#firstReceiver'), /--usb/);
    scoped=lora;
    await page.goto(pathName+'?first=1'+(lora?'&transport=lora':'')+(dark?'&theme=dark':'')+'#usb='+ticket);
    }
    if(add){await page.selectOption('#pairHub',hub);await checkWidth(page);}
    await page.locator('#pairNext:enabled').waitFor();
    assert.equal(new URL(page.url()).hash,'');
    const next=()=>page.click('#pairNext');
    await next();
    await page.waitForSelector('#pairMethod');
    assert.equal(await page.inputValue('#pairMethod'),'flash');
    assert.equal(await page.locator('#pairMethod option:enabled').count(),2);
    assert.ok(!await page.isVisible('#pairTransport'));
    if(lora){
      await page.evaluate(()=>{window.TanokamiPorts={select:async()=>({})};});
      for (const title of add?['新しい子機']:['新しい子機','続けて中継機']){
        await page.getByText(title,{exact:false}).filter({visible:true}).first().waitFor();
        await page.check('#pairWebConsent');
        await next();
      }
    } else {
      await page.selectOption('#pairMethod','ready');
      await next();
    }
    await page.fill('#pairBed','試験');
    await page.selectOption('#pairCrop','fixture');
    if(lora){
      assert.ok(!await page.isVisible('#pairSSID'));
      assert.deepEqual(roles.map(v=>[v.role,v.transport,v.common,v.fingerprint]),[
        ['child','lora',true,'a'.repeat(64)],['gateway','lora',true,'b'.repeat(64)]].slice(0,add?1:2));
    } else {
      await page.fill('#pairSSID','test');
      await page.fill('#pairPassword','test-network');
    }
    await checkWidth(page);
    await next();
    await page.check('#pairConsent');
    await next();
    await page.waitForSelector('#pairView');
    if(add){assert.equal(sent.gatewayID,hub);assert.equal(sent.common,true);}
    assert.equal(sent.transport,lora?'lora':'wifi');
    assert.ok(!JSON.stringify(await page.evaluate(()=>[sessionStorage,localStorage])).includes(ticket));
    assert.deepEqual(errors,[]);
  });
}

for(const transport of ['wifi','lora']){
  test('Unix app-only update '+transport,async t=>{
    const p=await browser.newPage({locale:'ja-JP'});
    t.after(()=>p.close());
    p.setDefaultTimeout(4000);
    const origin='https://127.0.0.1:8443',ticket='e'.repeat(64),calls=[];
    const device='soil-node-aabbccddee';
    await p.route('**/*',route=>{
      const req=route.request(),url=new URL(req.url()),action=path.basename(url.pathname);
      if(url.origin!==origin)return route.abort();
      if(action==='sensors.html')return route.fulfill({contentType:'text/html',body:
        '<meta charset="utf-8"><script>window.TANOKAMI_UNIX=true; window.TanokamiPorts={select:async()=>({})}; Object.defineProperty(navigator,"serial",{value:{}})</script><script src="firmware-update.js"></script>'});
      if(action==='firmware-update.js')return route.fulfill({path:path.join(__dirname,'../mockup',action)});
      if(action==='xiao-wifi.js') return route.fulfill({contentType:'text/javascript',body:
        "export async function inspectRegistered(){return {version:'0.8.2',target:'0.8.3',common:true}}; export async function updateRegistered(port,info,before,auth,progress,images){if((images?.role==='child')!==(info.transport==='lora')) throw Error('wrong image'); await auth({device:info.device});return {version:before.target}}"});
      if(!url.pathname.startsWith('/api/v1/usb/')) return route.abort();
      assert.equal(req.headers()['x-tanokami-usb'],ticket);
      calls.push(action);
      if(action==='update-image')assert.equal(req.postDataJSON().transport,transport);
      return route.fulfill({json:{device,transport,profiles:{},parts:{},role:req.postDataJSON().role}});
    });
    await p.goto(origin+'/sensors.html#usb='+ticket);
    assert.equal(new URL(p.url()).hash,'');
    await p.evaluate(id=>window.openFirmwareUpdate(id),device);
    assert.equal(await p.innerText('.pin-error'),'');
    await p.getByText('USBで確認').click();
    await p.getByText('更新を開始').click();
    await p.getByText('0.8.3 に更新しました').waitFor();
    assert.deepEqual(calls,transport==='wifi'?['update-info','update-image']:['update-info','radio-images','update-image']);
  });
}
