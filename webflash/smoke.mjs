// Run after build_webflash.ps1. Chrome never opens a physical USB device.
import './check-node.mjs';
import {receiverData} from './receiver-fixture.mjs';
import {chromium} from 'playwright-core';
import assert from 'node:assert/strict';
import {mkdirSync, readFileSync as read} from 'node:fs';
import {fileURLToPath} from 'node:url';

mkdirSync('logs/tmp',{recursive:true});
const chrome=await chromium.launch({executablePath:process.env.CHROME_PATH || 'C:/Program Files/Google/Chrome/Application/chrome.exe'});
try {
for(const flow of ['pages','dashboard','ready']) {
  const standalone=flow==='pages';
  const root=new URL(standalone?'../dist/xiao-pages/':'../mockup/',import.meta.url);
  const page=await chrome.newPage({viewport:{width:flow==='dashboard'?1120:390,height:920}});
  page.setDefaultTimeout(8000);
  const errors=[],calls=[];
  page.on('pageerror',err=>errors.push(err.message));
  page.on('console',msg=>{if(msg.type()==='error') errors.push(msg.text());});
  await page.addInitScript(()=>{
    window.writes=0;
    window.chip='ESP32-C3';
    window.pickCount=0;
    Object.defineProperty(navigator,'serial',{value:{requestPort:async()=>{
      window.pickCount++;
      if(window.cancelPick) throw new DOMException('cancel','NotFoundError');
      return {getInfo:()=>window.bridge?{usbVendorId:0x1a86,usbProductId:0x55d3}:({usbVendorId:0x303a,usbProductId:0x1001}),
        open:async()=>{},setSignals:async()=>{},close:async()=>{},
        readable:new ReadableStream({start(ctrl){ctrl.close();}}),writable:new WritableStream()};
    }}});
    window.drivers={
      Transport:class {
        constructor(){window.events=[];}
        async setDTR(value){window.events.push('D'+Number(value));}
        async setRTS(value){window.events.push('R'+Number(value));}
        async disconnect(){window.events.push('close');window.released=true;}
      },
      ESPLoader:class {
        async detectChip(){this.chip={EFUSE_BASE:0x60007000,CHIP_NAME:window.chip,readMac:async()=>'00:11:22:33:44:55'};}
        async runStub(){this.IS_STUB=true;}
        async getSecurityInfo(){return {parsedFlags:{SECURE_BOOT_EN:window.protectedBoard},flashCryptCnt:0};}
        async readReg(addr){if(addr!==0x6000703c)throw Error("efuse");return window.opi?512:0;}
        async detectFlashSize(){return window.size||'4MB';}
        async after(mode){window.events.push(mode);}
        async writeFlash(o){
          if(o.eraseAll || o.fileArray.map(f=>f.address).join()!=='0,32768,57344,65536')throw Error('offsets');
          if(o.fileArray[3].data.length<1000000||o.calculateMD5Hash(new Uint8Array()).length!==32)throw Error('invalid image');
          const [boot,table,,app]=o.fileArray.map(f=>f.data);
          const mb=parseInt(window.size||'4'),id=window.chip==='ESP32-S3'?9:5;
          if(boot[12]!==id||app[12]!==id||boot[3]>>4!==Math.log2(mb)||
             new DataView(table.buffer).getUint32(164,true)!==mb*0x100000-0x10000) throw Error('wrong image');
          o.reportProgress(3,1,1);
          window.events.push('verified');
          window.writes++;
        }
      }
    };
  });
  await page.route('**/*',route=>{
    const req=route.request(),u=new URL(req.url()),file=u.pathname.slice(1);
    if(u.origin!=='https://setup.test') {errors.push('external request');return route.abort();}
    if(file.startsWith('api/')){
      assert.ok(!standalone);
      const op=file.split('/').pop();
      calls.push([op,req.postDataJSON()]);
      const responses={begin:{session:'fixture',profiles:{saved:'テスト用'},commonC3:true,universal:true},settings:{crops:[{crop:'plant',label:'テーブルヤシ'}]},
        detect:{chip:'S3',profile:'S3-uart-16'},start:{started:true},status:{stage:'complete',transport:'wifi',bed:'窓辺',device:'soil-node-1234567890',values:{moist:0},received:Date.now()}};
      return route.fulfill({json:responses[op]});
    }
    if(file==='xiao-wifi.js')return route.fulfill({contentType:'text/javascript',body:
      "import {flash as run} from './real.js';export function flash(port,cb){return run(port,cb,undefined,window.drivers)}"});
    const path=fileURLToPath(new URL(file==='real.js'?'xiao-wifi.js':file,root));
    const headers={};
    if(file==='index.html')headers['Content-Security-Policy']=read(new URL('_headers',root),'utf8').split('Content-Security-Policy: ')[1].split('\n')[0];
    return route.fulfill({path,headers});
  });
  await page.goto('https://setup.test/'+(standalone?'index.html':'usb-setup.html'+(flow==='ready'?'?theme=dark':'')));
  for(const file of ['firmware-notices.txt','firmware-source.zip','xiao-licenses.txt']){
    const link=page.locator('footer a[href$="'+file+'"]');
    assert.equal(await link.evaluate(a=>a.href),'https://setup.test/'+file);
    assert.ok(await link.isVisible(),file);
    assert.deepEqual(read(new URL(file,root)),read(new URL('../mockup/'+file,import.meta.url)));
  }
  if(standalone){
    await page.check('#consent');
    await page.evaluate(()=>window.cancelPick=true);
    await page.click('#flash');
    await page.getByText(/取り消し/).waitFor();
    await page.evaluate(()=>{window.cancelPick=false;window.chip='ESP32-S2';});
    await page.check('#consent');await page.click('#flash');
    await page.getByText(/中止/).waitFor();
    assert.equal(await page.evaluate(()=>window.writes),0);
    await page.evaluate(()=>window.chip='ESP32-C3');
    await page.check('#consent');
    await page.screenshot({path:'logs/tmp/xiao-pages.png',fullPage:true});
    await page.click('#flash');
    await page.locator('#next').waitFor();
  } else {
    await page.evaluate(()=>{window.chip='ESP32-S3';window.size='16MB';window.bridge=true;});
    await page.click('.pair-pins summary');
    assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
    await page.click('.pair-pins summary');
    const next=page.locator('#pairNext');
    await next.click();await page.locator('#pairMethod').waitFor();
    if(flow==='ready') await page.selectOption('#pairMethod','ready');
    else {
      await next.click();assert.equal(await page.evaluate(()=>window.pickCount),0);
      await page.check('#pairWebConsent');
    }
    assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
    await page.screenshot({path:'logs/tmp/xiao-'+flow+'.png',fullPage:true});
    await next.click();
    await page.fill('#pairBed','窓辺');await page.selectOption('#pairCrop','plant');await next.click();
    await page.check('#pairConsent');await next.click();await page.locator('#pairView').waitFor();
    const probe=calls.find(c=>c[0]==='detect')[1];
    assert.equal(probe.common,true);
    assert.equal(probe.fingerprint.length,flow==='ready'?0:64);
    assert.equal(calls.find(c=>c[0]==='start')[1].profile,'saved');
    assert.match(await page.locator('#pairValues').innerText(),/0/);
  }
  assert.equal(await page.evaluate(()=>window.writes),flow==='ready'?0:1);
  if(flow!=='ready') assert.equal(await page.evaluate(()=>window.released),true);
  assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
  if(standalone) {
    const results=await page.evaluate(async()=>{
      const {flash}=await import('./real.js');
      const passed=[];
      for(const chip of ['C3','S3']) for(const bridge of [false,true]) for(const mb of [4,8,16]){
        window.chip='ESP32-'+chip;window.bridge=bridge;window.size=mb+'MB';
        try {
          const out=await flash(await navigator.serial.requestPort(),()=>{},undefined,window.drivers);
          if(out.profile!==chip+(bridge?'-uart-':'-usb-')+mb) throw Error('bad profile');
          const expected=bridge?'verified,D0,R1,R0,close':'verified,hard_reset,close';
          if(window.events.join()!==expected)throw Error(out.profile+' reset: '+window.events.join());
          passed.push(out.profile);
        }catch(e){if(chip!=='C3'||mb!==16||!e.message.includes('容量'))throw e;}
      }
      for(const [key,value,reason] of [['size','32MB','容量'],['size','unknown','容量'],['opi',true,'OPI'],['protectedBoard',true,'保護']]){
        window.size='8MB';window.opi=window.protectedBoard=false;window[key]=value;
        try{await flash(await navigator.serial.requestPort(),()=>{},undefined,window.drivers);throw Error('unexpected write');}
        catch(e){if(!e.message.includes(reason))throw e;}
      }
      window.protectedBoard=false;
      const corrupt={profiles:{'S3-uart-8':['bad']},parts:{bad:{address:0,encoded:'AAAA'}}};
      try{await flash(await navigator.serial.requestPort(),()=>{},corrupt,window.drivers);throw Error('corrupt image accepted');}
      catch(e){if(!e.message.includes('ファームの確認'))throw e;}
      return {passed,writes:window.writes};
    });
    assert.equal(results.passed.length,10);
    assert.equal(results.writes,11);
    console.log('10 firmware profiles + rejection checks OK');
  }
  assert.deepEqual(errors,[]);
  await page.close();console.log(flow+' OK');
}
for(const dark of [false,true]) {
  const page=await chrome.newPage({viewport:{width:dark?390:1100,height:860}});
  const errors=[],defaults=[17,18,4,8,9,6,7];
  const state={supported:false,profile:'S3-uart-16',revision:1,defaults,desired:defaults,staged:defaults,
    applied:defaults,allowed:[1,2,4,5,6,7,8,9,17,18]};
  page.setDefaultTimeout(5000);
  page.on('pageerror',e=>errors.push(e.message));
  page.on('console',msg=>{if(msg.type()==='error') errors.push(msg.text());});
  await page.route('**/*',route=>{
    const req=route.request(),file=new URL(req.url()).pathname.slice(1);
    if(file==='api/v1/data.js')return route.fulfill(receiverData);
    if(file==='api/v1/devices/node-01/pins'){
      if(req.method()==='PUT'){
        const body=req.postDataJSON();
        assert.deepEqual(body,{profile:state.profile,revision:1,pins:[5,...defaults.slice(1)]});
        state.desired=body.pins;state.revision++;
        return route.fulfill({json:{ok:true}});
      }
      return route.fulfill({json:state});
    }
    if(file.startsWith('api/'))return route.fulfill({json:{}});
    return route.fulfill({path:fileURLToPath(new URL('../mockup/'+file,import.meta.url))});
  });
  await page.goto('https://setup.test/sensors'+(dark?'-dark':'')+'.html');
  await page.click('#sensorPins');
  const status=page.locator('.pin-state'),save=page.locator('.pin-editor [type=submit]');
  await status.filter({hasText:'初回受信'}).waitFor();
  assert.ok(await save.isHidden());
  state.supported=true;
  await page.click('.pin-reload');
  const tx=page.locator('.pin-row select').first();
  await tx.selectOption('18');
  assert.ok(await save.isDisabled());
  await page.click('.pin-reset');
  assert.equal(await tx.inputValue(),'17');
  await tx.selectOption('5');
  await save.click();
  await status.filter({hasText:'送信待ち'}).waitFor();
  state.staged=state.desired;
  await page.click('.pin-reload');
  await status.filter({hasText:'電源を切って'}).waitFor();
  assert.ok(await page.locator('.pin-editor').evaluate(el=>el.scrollWidth<=el.clientWidth));
  await page.screenshot({path:'logs/tmp/pins-'+(dark?'dark':'light')+'.png'});
  state.applied=state.desired;
  await page.click('.pin-reload');
  await status.filter({hasText:'反映済み'}).waitFor();
  assert.deepEqual(errors,[]);
  await page.close();console.log((dark?'dark':'light')+' pins OK');
}
}finally{await chrome.close();}
