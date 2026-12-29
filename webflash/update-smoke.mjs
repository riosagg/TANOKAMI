// Run from the repository root after build_webflash.ps1. No physical USB access.
import './check-node.mjs';
import {receiverData} from './receiver-fixture.mjs';
import assert from 'node:assert/strict';
import {chromium} from 'playwright-core';
import {readFileSync as read} from 'node:fs';
import {createHash} from 'node:crypto';
import {parseStatus} from './update-status.mjs';

const info={device:'soil-node-01',common:'0.8.4',legacy:'0.5.7'};
const mac='00:11:22:33:44:55';
const sample='TANOKAMI_C3_READY '+mac+' '+info.device+'\n[history] version=0.6.0 ready=1 first=2 last=7 cursor=4 damaged=0 legacy=0 free=999\n';
assert.equal(parseStatus(sample,info).profile,'C3-usb-4');
assert.equal(parseStatus(sample.replace('TANOKAMI_C3_READY','TANOKAMI_BOARD_READY').replace('soil-node-01','soil-node-01 C3-usb-4').replace('0.6.0','0.8.2'),info).target,'0.8.4');
for(const bad of ['damaged=1','legacy=2','version=0.8.5','ready=0']) {
  const key=bad.split('=')[0];
  assert.throws(()=>parseStatus(sample.replace(new RegExp(key+'=\\S+'),bad),info));
}
const bundle=read('mockup/xiao-wifi.js','utf8');
const wifi=JSON.parse(bundle.split('\n')[1].slice('const PUBLIC_IMAGES='.length,-1));
const hash=(data,alg='sha256')=>createHash(alg).update(data).digest('hex');
const browser=await chromium.launch({executablePath:process.env.CHROME_PATH||'C:/Program Files/Google/Chrome/Application/chrome.exe'});
try {
for(const mode of ['wifi','switched','legacy','legacy-switched','lora','gateway','gateway090']) {
  const legacy=mode.startsWith('legacy'),gateway=mode.startsWith('gateway'),radio=mode==='lora'||gateway;
  const info={device:'soil-node-01',common:radio?'0.8.3':'0.8.4',legacy:'0.5.7'};
  const switched=mode.endsWith('switched');
  const prior=mode==='gateway090'?'0.9.0':'';
  let resumed=false;
  const images=radio?JSON.parse(read('go/internal/api/radio/'+(gateway?'gateway':'child')+'.json','utf8')):wifi;
  const page=await browser.newPage({viewport:{width:legacy?390:1100,height:840}});
  page.setDefaultTimeout(10000);
  const profile=legacy?'C3-usb-4':radio?'S3-usb-16':'S3-uart-16', checks={}, errors=[];
  const parts=images.profiles[profile];
  for(const h of parts) {
    const part=images.parts[h];
    checks[part.address]=hash(Buffer.from(part.encoded,'base64'),'md5');
  }
  const fixture=Buffer.alloc(8192);
  fixture[0]=0xe9;fixture[12]=5;
  if(legacy)checks[65536]=hash(fixture,'md5');
  page.on('pageerror',e=>errors.push(e.message));
  await page.route('**/*',route=>{
    const req=route.request(),file=new URL(req.url()).pathname.slice(1);
    const js=body=>route.fulfill({contentType:'text/javascript',body});
    if(file==='api/v1/data.js')return route.fulfill(receiverData);
    if(file==='xiao-wifi.js')return js("export {inspectRegistered} from './real.js'; import {updateRegistered as run} from './real.js'; export const updateRegistered=(...args)=>run(...args,window.drivers);");
    if(file==='real.js')return js(bundle);
    if(gateway){
      if(file==='api/v1/health')return route.fulfill({headers:{'X-Tanokami-Setup':'unix'},json:{ok:true}});
      if(file==='api/v1/usb/gateway-list')return route.fulfill({json:{gateways:[{id:info.device,name:'東棟',chip:'S3',online:true,count:3,version:resumed?'0.9.1':prior,limit:8}]}});
      if(file==='api/v1/usb/gateway-pause')return route.fulfill({json:{gateway:true,device:info.device,profile,target:'0.9.1',lease:'usb-session'}});
      if(file==='api/v1/usb/gateway-image'){
        const body=req.postDataJSON();
        assert.equal(body.fingerprint,hash(mac).toUpperCase());
        assert.equal(body.firmware,prior||'single');
        assert.equal(body.lease,'usb-session');
        return route.fulfill({json:{device:info.device,target:'0.9.1'}});
      }
      if(file==='api/v1/usb/gateway-resume'){
        resumed=true;
        return route.fulfill({json:{started:true}});
      }
    }
    if(file==='api/v1/usb/update-info') {
      assert.deepEqual(req.postDataJSON(),{device:'node-01'});
      return route.fulfill({json:radio?{...info,transport:'lora'}:info});
    }
    if(file==='api/v1/usb/radio-images'){
      assert.ok(radio);
      assert.equal(req.headers()['x-tanokami-usb'],'e'.repeat(64));
      assert.deepEqual(req.postDataJSON(),{role:gateway?'gateway':'child'});
      return route.fulfill({json:images});
    }
    if(file==='api/v1/usb/update-image') {
      assert.deepEqual(req.postDataJSON(),{device:info.device,firmware:legacy?(switched?'0.5.6':'0.5.4'):switched?info.common:'0.8.2',common:!legacy,boardProfile:profile,fingerprint:hash(mac).toUpperCase(),...(radio?{transport:'lora'}:{})});
      const result={device:info.device,target:legacy?info.legacy:info.common};
      if(legacy) Object.assign(result,{table:parts[1],app:fixture.toString('base64'),sha256:hash(fixture)});
      return route.fulfill({json:result});
    }
    if(file.startsWith('api/'))return route.fulfill({json:{}});
    return route.fulfill({path:'mockup/'+file});
  });
  await page.addInitScript(({mac,info,checks,profile,legacy,gateway,prior,switched})=>{
    window.writes=0;
    const port={
      getInfo:()=>profile.includes('usb')?{usbVendorId:0x303a,usbProductId:0x1001}:{usbVendorId:0x1a86,usbProductId:0x55d3},
      setSignals:async()=>{},close:async()=>{port.readable=null;},
      open:async()=>{
        let ctrl;
        port.readable=new ReadableStream({start(c){ctrl=c;}});
        port.writable=new WritableStream({write(data){
          if(new TextDecoder().decode(data).includes('_SET ')) throw Error('settings changed');
          const id=window.wrong?'soil-node-02':info.device;
          if(gateway){
            if(!new TextDecoder().decode(data).includes('TANOKAMI_RADIO_HELLO'))throw Error('unexpected query');
            ctrl.enqueue(new TextEncoder().encode('TANOKAMI_RADIO_READY gateway '+mac+' '+id+' '+profile+(window.writes?' 0.9.1':prior?' '+prior:'')+'\r\n'));
            return;
          }
          const version=window.writes?(legacy?info.legacy:info.common):legacy?(switched?'0.5.6':'0.5.4'):switched?info.common:'0.8.2';
          const hello=legacy?'TANOKAMI_WIFI_READY '+id:'TANOKAMI_BOARD_READY '+mac+' '+id+' '+profile;
          const text=hello+'\r\n[history] version='+version+' ready=1 first=2 last=7 cursor=4 damaged=0 legacy=0 free=999\n'+
            (switched||window.writes?'TANOKAMI_UPDATE_READY '+id+' '+version+' '+mac+' '+(switched?0x150000:65536)+'\n':'');
          for(const part of [text.slice(0,11),text.slice(11)]) ctrl.enqueue(new TextEncoder().encode(part));
        }});
      }
    };
    Object.defineProperty(navigator,'serial',{value:{requestPort:async()=>port}});
    window.drivers={
      Transport:class {
        async disconnect(){await port.close();}
        async setDTR(){}
        async setRTS(){}
      },
      ESPLoader:class {
        constructor({transport}){this.transport=transport;}
        async detectChip(){
          await this.transport.connect(115200);
          this.chip={CHIP_NAME:'ESP32-'+profile.slice(0,2),EFUSE_BASE:0,readMac:async()=>mac};
        }
        async getSecurityInfo(){return {parsedFlags:{},flashCryptCnt:0};}
        async readReg(){return 0;}
        async runStub(){this.IS_STUB=true;}
        async detectFlashSize(){return legacy?'4MB':'16MB';}
        async flashMd5sum(addr){
          if(window.corrupt&&window.writes&&addr===0x290000)return '2'.repeat(32);
          if(window.mismatch&&addr===0x8000)return '3'.repeat(32);
          if(switched&&addr===0x150000)return checks[65536];
          return checks[addr]||'1'.repeat(32);
        }
        async writeFlash(o){
          const file=o.fileArray[0];
          if(o.eraseAll!==false||o.fileArray.length!==1||file.address!==(switched?0x150000:65536)||o.calculateMD5Hash(file.data)!==checks[65536]) throw Error('unexpected write');
          window.writes++;
        }
      }
    };
  },{mac,info,checks,profile,legacy,gateway,prior,switched});
  if(gateway){
    await page.goto('https://127.0.0.1:8443/usb-setup.html?first=1&transport=lora&theme=dark#usb='+'e'.repeat(64));
    await page.selectOption('#pairHub',info.device);
    const update=page.locator('#pairHubUpdate');
    await update.click();
    await update.filter({hasText:'更新を開始'}).waitFor();
    assert.equal(await page.evaluate(()=>window.writes),0);
    await update.click();
    await page.locator('#pairHubStatus').filter({hasText:'子機3台の登録を確認'}).waitFor();
    assert.ok(resumed);
    assert.equal(await page.evaluate(()=>window.writes),1);
    assert.deepEqual(errors,[]);
    console.log('Gateway',prior||'single','to 0.9.1, storage retained OK');
    await page.close();
    continue;
  }
  await page.goto(radio?'https://127.0.0.1:8443/sensors-dark.html#usb='+'e'.repeat(64):'https://setup.test/sensors'+(legacy?'-dark':'')+'.html');
  await page.click('#sensorFirmware');
  const button=page.locator('.firmware-update .btn-primary');
  const confirmLabel=switched&&!legacy?'同じ版を再適用':'更新を開始';
  const warning=page.locator('.firmware-update .pin-error');
  await page.evaluate(()=>window.wrong=true);
  await button.click();
  await warning.filter({hasText:'違います'}).waitFor();
  await page.evaluate(()=>{window.wrong=false;window.mismatch=true;});
  await button.click();
  await button.filter({hasText:confirmLabel}).click();
  await warning.filter({hasText:'配置'}).waitFor();
  await page.evaluate(()=>window.mismatch=false);
  await button.click();
  await button.filter({hasText:confirmLabel}).waitFor();
  assert.equal(await page.evaluate(()=>window.writes),0);
  assert.ok(await page.locator('.firmware-update').evaluate(el=>el.scrollWidth<=el.clientWidth));
  await page.screenshot({path:'logs/tmp/update-'+profile+'.png'});
  if(!legacy) {
    await page.evaluate(()=>window.corrupt=true);
    await button.click();
    await warning.filter({hasText:'書き込み後の検証に失敗'}).waitFor();
    assert.equal(await page.evaluate(()=>window.writes),1);
    await page.evaluate(()=>{window.writes=0;window.corrupt=false;});
    await button.click();
    await button.filter({hasText:confirmLabel}).waitFor();
  }
  await button.click();
  await page.locator('.fw-version').filter({hasText:'に更新しました'}).waitFor();
  assert.equal(await page.evaluate(()=>window.writes),1);
  assert.deepEqual(errors,[]);
  console.log(mode,profile,'registered update OK');
  await page.close();
}
} finally {await browser.close();}
