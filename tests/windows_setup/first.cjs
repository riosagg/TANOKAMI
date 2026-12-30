'use strict';
const {chromium}=require('../../webflash/node_modules/playwright-core');
const assert=require('node:assert/strict');
const fs=require('node:fs'), path=require('node:path'), crypto=require('node:crypto');

async function walkthrough() {
  const folder=fs.realpathSync(process.argv[2]);
  assert.match(path.basename(folder),/^setup-test-[a-f0-9]{32}$/);
  const root=path.join(folder,'Receiver');
  const origin='https://127.0.0.1:18169';
  const local=process.argv[3]==='local';
  const leaf=new crypto.X509Certificate(fs.readFileSync(path.join(root,local?'pc/tls/server.cer':'tls/server.cer')));
  const pin=crypto.createHash('sha256').update(leaf.publicKey.export({type:'spki',format:'der'})).digest('base64');
  const browser=await chromium.launch({executablePath:process.env.CHROME_PATH||'C:/Program Files/Google/Chrome/Application/chrome.exe',
    args:['--ignore-certificate-errors-spki-list='+pin]});
  const page=await browser.newPage({viewport:{width:1120,height:920},locale:'ja-JP'});
  page.setDefaultTimeout(12000);
  let errors=0;
  page.on('pageerror',()=>errors++);
  page.on('response',r=>{if(r.status()>=400)console.log(r.status(),new URL(r.url()).pathname);});
  try {
    await page.route('**/*',r=>{
      const u=new URL(r.request().url());
      if(u.origin!==origin)return r.abort();
      if(u.pathname==='/xiao-wifi.js')return r.fulfill({contentType:'text/javascript',body:'export async function flash(){return {label:"ESP32-C3",fingerprint:"B".repeat(64)}}'});
      if(u.pathname==='/usb-ports.js')return r.fulfill({contentType:'text/javascript',body:'window.TanokamiPorts={select:async()=>({})}'});
      return r.continue();
    });
    if(local){
      for(const file of ['index.html','index-dark.html']){
        await page.goto(origin+'/'+file);
        await page.getByText('このPCだけで使用中',{exact:true}).waitFor();
        assert.equal(await page.locator('#heroTotal').innerText(),'0');
        assert.equal(await page.locator('[data-csv]').isDisabled(),true);
        assert.equal(await page.locator('#mapInfo').innerText(),'登録された子機はまだありません。');
        await page.screenshot({path:path.join(folder,file+'.png')});
      }
      await page.goto(origin+'/usb-setup.html');
      await page.getByText(/スタートメニューで.*子機の接続設定/).waitFor();
      assert.equal(await page.isVisible('#pair'),false);
      const status=await page.evaluate(async()=> (await fetch('api/v1/usb/status',{method:'POST',body:'{}',headers:{'Content-Type':'application/json','X-Tanokami-UI':'1'}})).status);
      assert.equal(status,503);
      await page.evaluate(()=>localStorage.setItem('tanokami.language.v1','en'));
      for(const file of ['index.html','index-dark.html','usb-setup.html']){
        await page.goto(origin+'/'+file);
        await page.getByText(/Search for TANOKAMI in Start/).waitFor();
        assert.equal(await page.locator('html').getAttribute('lang'),'en');
        if(file.startsWith('index')){
          assert.equal(await page.locator('#heroTotalUnit').innerText(),'nodes');
          assert.equal(await page.locator('#heroAvgUnit').innerText(),'nodes');
        }
      }
      assert.equal(errors,0);
      return;
    }
    await page.goto(origin+'/usb-setup.html?first=1');
    for(const file of ['firmware-notices.txt','firmware-source.zip']){
      const link=page.locator('a[href="'+file+'"]');
      assert.equal(await link.count(),1);
      const bytes=await link.evaluate(async a=>{
        const res=await fetch(a.href);
        if(!res.ok)throw Error('Firmware download failed: '+res.status);
        return Array.from(new Uint8Array(await crypto.subtle.digest('SHA-256',await res.arrayBuffer())));
      });
      assert.deepEqual(Buffer.from(bytes),crypto.createHash('sha256').update(fs.readFileSync(path.join('mockup',file))).digest());
    }
    await page.waitForSelector('#firstReceiver[data-ready]');
    assert.equal(await page.isVisible('#pairManual'),false);
    await page.setViewportSize({width:375,height:810});
    assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true);
    await page.setViewportSize({width:1120,height:920});
    await page.screenshot({path:path.join(folder,'first.png'),fullPage:true});
    await page.click('#pairNext');
    await page.waitForSelector('#pairWebConsent',{timeout:45000});
    const toolsPath=path.join(root,'usb-tools.json');
    const config=JSON.parse(fs.readFileSync(toolsPath));
    config.Script=path.resolve(__dirname,'usb_dashboard.ps1');
    fs.writeFileSync(toolsPath,JSON.stringify(config));
    await page.check('#pairWebConsent');
    await page.click('#pairNext');
    await page.fill('#pairSSID','fixture');
    await page.fill('#pairPassword',crypto.randomBytes(12).toString('hex'));
    await page.fill('#pairBed','テスト鉢');
    await page.selectOption('#pairCrop',{index:1});
    await page.click('#pairNext');
    await page.check('#pairConsent');
    assert.equal(await page.isVisible('#pairFinish'),false);
    // Hold one polling response to check the waiting screen and refresh recovery.
    await page.route(origin+'/api/v1/usb/status',r=>r.fulfill({json:{stage:'waiting',transport:'wifi',bed:'テスト鉢'}}),{times:1});
    await page.click('#pairNext');
    await page.waitForSelector('#pairResult:visible');
    assert.equal(await page.isVisible('#pairFinish'),false);
    assert.equal(await page.isVisible('#pairView'),false);
    await page.reload();
    await page.waitForSelector('#pairFinish:visible',{timeout:30000});
    assert.equal(await page.locator('#pairValues div').count(),7);
    assert.match(await page.textContent('#pairValues'),/23\.4/);
    assert.match(await page.textContent('#pairValues'),/0 mg/);
    assert.equal(await page.getByText('EC由来の参考値',{exact:true}).count(),3);
    await page.screenshot({path:path.join(folder,'received.png'),fullPage:true});
    await page.click('#pairView');
    await page.waitForURL('**/sensors.html?node=*');
    // Use the installed UI, real Windows authorization and an isolated, populated Go DB.
    await page.goto(origin+'/settings.html');
    await page.click('#openData');
    await page.click('#dataSave');
    await page.getByText('このPCにバックアップを保存しました。').waitFor();
    const download = page.waitForEvent('download');
    await page.click('#dataList .data-actions button:first-child');
    const file = await (await download).path();
    assert.ok(fs.statSync(file).size>0);
    await page.setInputFiles('#dataFile',file);
    await page.waitForSelector('#dataConfirm:enabled');
    assert.match(await page.innerText('#dataPreview'),/1件/);
    await page.click('#dataConfirm');
    await page.getByText(/復元しました。復元直前/).waitFor();
    await page.click('#openData');
    await page.locator('.data-row p').filter({hasText:/復元直前/}).waitFor();
    assert.equal(await page.locator('.data-row').count(),2);
    console.log('PASS downloaded, imported and restored a real measurement with automatic safety copy');
    assert.equal(errors,0);
  }catch(e){
    console.error(e.message.slice(0,200),await page.locator('#pairError').textContent({timeout:1000}).catch(()=>'no page'),errors);
    process.exitCode=1;
  }finally{await browser.close();}
}
walkthrough().catch(e=>{ console.error(e.message.slice(0,200));process.exitCode=1; });
