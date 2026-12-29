// Browser-only OTA control tests. No USB access or network outside the fixture.
import './check-node.mjs';
import {receiverData} from './receiver-fixture.mjs';
import assert from 'node:assert/strict';
import {chromium} from 'playwright-core';
const browser=await chromium.launch({executablePath:process.env.CHROME_PATH});
try {
  for (const theme of ['','-dark']) {
    const page=await browser.newPage({viewport:theme?{width:375,height:740}:{width:1280,height:800}});
    page.setDefaultTimeout(8000);
    const errors=[],calls=[];
    page.on('pageerror',e=>errors.push(e.message));
    let nodes=[];
    await page.route('**/*',route=>{
      const file=new URL(route.request().url()).pathname.slice(1);
      if(file==='api/v1/data.js')return route.fulfill(receiverData);
      if(file.startsWith('api/v1/ota/')){
        const action=file.split('/').pop(),req=route.request().postDataJSON();
        calls.push([action,req.devices]);
        for(const item of nodes)if(req.devices.includes(item.device)){
          item.state=action==='start'?'queued':'ready';item.eligible=action==='cancel';
        }
        return route.fulfill({json:{nodes}});
      }
      if(file.startsWith('api/'))return route.fulfill({json:{}});
      return route.fulfill({path:'mockup/'+file});
    });
    await page.goto('https://receiver.test/sensors'+theme+'.html');
    const dlg=page.locator('.ota-editor');
    await page.click('#sensorOTA');
    await dlg.locator('[data-usb]').waitFor();
    await dlg.locator('[data-close]').click();
    nodes=['soil-node-01','soil-node-02'].map(device=>({device,state:'ready',eligible:true,version:'0.5.6',target:'0.5.7',profile:'C3-usb-4'}));
    await page.click('#sensorOTA');
    await dlg.locator('input').last().waitFor();
    for(const box of await dlg.locator('input').all())await box.check();
    await dlg.locator('[data-go]').click();
    assert.equal(calls.filter(([a])=>a==='start').length,0);
    await dlg.locator('[data-go]').click();
    await dlg.getByText('予約を取り消す').first().waitFor();
    assert.deepEqual(calls.find(([a])=>a==='start')[1].sort(),['soil-node-01','soil-node-02']);
    assert.ok(await dlg.evaluate(d=>d.scrollWidth<=d.clientWidth&&d.getBoundingClientRect().right<=innerWidth));
    await dlg.getByText('予約を取り消す').first().click();
    await dlg.locator('input').waitFor();
    assert.equal(calls.filter(([a])=>a==='cancel').length,1);
    assert.deepEqual(errors,[]);
    await page.close();
    console.log('OTA',theme||'light','OK');
  }
}finally{await browser.close();}
