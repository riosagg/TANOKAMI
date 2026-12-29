import {ESPLoader, Transport} from 'esptool-js';
import {md5} from 'js-md5';

const digest = async data => Array.from(new Uint8Array(await crypto.subtle.digest('SHA-256',data)),
  n=>n.toString(16).padStart(2,'0')).join('');
const quiet = {clean(){},write(){},writeLine(){}};
import {SetupError,readStatus,sameData} from './update-status.mjs';

async function identify(loader,link,images) {
  const chip=loader.chip?.CHIP_NAME?.replace(/^ESP32-/,'');
  if(!['C3','S3'].includes(chip)) throw new SetupError('ESP32-C3 または ESP32-S3 を選んでください。書き込みを中止しました。');
  const security=await loader.getSecurityInfo();
  if(loader.secureDownloadMode || security.parsedFlags.SECURE_BOOT_EN ||
     security.parsedFlags.SECURE_DOWNLOAD_ENABLE || security.flashCryptCnt!==0)
    throw new SetupError('保護設定のある基板への書き込みを中止しました。');
  // ESP32-S3 EFUSE_RD_REPEAT_DATA3_REG.FLASH_TYPE (ESP-IDF soc/efuse_reg.h).
  if(chip==='S3' && (await loader.readReg(loader.chip.EFUSE_BASE+0x3c)) & (1<<9))
    throw new SetupError('8線式フラッシュ（OPI）には対応していません。書き込みを中止しました。');
  await loader.chip.postConnect?.(loader);
  await loader.runStub();
  if(!loader.IS_STUB) throw new SetupError('書き込みの準備ができません。');
  const size=await loader.detectFlashSize();
  const profile=chip+'-'+link+'-'+parseInt(size,10);
  const hashes=images.profiles[profile];
  if(!hashes || !['4MB','8MB','16MB'].includes(size))
    throw new SetupError('ESP32-'+chip+' の容量が未対応か判別できません。書き込みを中止しました。');
  const label='ESP32-'+chip+' ・ '+size+' ・ '+(link==='usb'?'USB直結':'USB-UART');
  return {chip,profile,hashes,label};
}

// Check a running node before resetting it. A silent bootloader is normal on a fresh board.
async function checkRunning(port) {
  await port.open({baudRate:115200});
  try {
    await port.setSignals({dataTerminalReady:true});
    const writer=port.writable.getWriter();
    try { await writer.write(new TextEncoder().encode('TANOKAMI_BOARD_HELLO\nTANOKAMI_C3_HELLO\nTANOKAMI_WIFI_HELLO\n')); }
    finally { writer.releaseLock(); }
    const reader=port.readable.getReader();
    let text='';
    const timer=setTimeout(()=>reader.cancel().catch(()=>{}),1700);
    try {
      while (text.length<8192) {
        const {value,done}=await reader.read();
        if (done) break;
        text+=new TextDecoder().decode(value);
        if (/TANOKAMI|\[sample\]|\[history\]|# E220/.test(text))
          throw new SetupError('TANOKAMIの基板を検出しました。書き込みを中止しました。未登録の共通ファームは「書き込み済み」で設定できます。');
      }
    } finally { clearTimeout(timer);reader.releaseLock(); }
  } finally { await port.close(); }
}

// esptool-js 0.7.1 HardReset only releases RTS. Pulse EN on a USB-UART
// bridge with BOOT released, so the board boots the app instead of staying
// in the download stub. USB Serial/JTAG uses a different reset mechanism.
async function bootViaUart(transport) {
  await transport.setDTR(false);
  try {
    await transport.setRTS(true);
    await new Promise(resolve=>setTimeout(resolve,120));
  } finally {
    await transport.setRTS(false);
  }
}

// No network access, config, or device credentials here. The build supplies four immutable images.
export async function flash(port,progress,images=PUBLIC_IMAGES,drivers={ESPLoader,Transport}) {
  let transport,loader,connected=false,verifiedUart=false;
  try {
    const link=window.TanokamiPorts.link(port.getInfo());
    if(!link) throw new SetupError('対応するUSB端子を選んでください。');
    progress('基板を確認しています');
    await checkRunning(port);
    transport=new drivers.Transport(port,false);
    loader=new drivers.ESPLoader({transport,baudrate:115200,terminal:quiet});
    await loader.detectChip();
    connected=true;
    const {profile,hashes,label}=await identify(loader,link,images);
    progress(label+' を検出しました');
    const files=[];
    for (const hash of hashes) {
      const {address,encoded}=images.parts[hash];
      const data=Uint8Array.from(atob(encoded),c=>c.charCodeAt(0));
      if(await digest(data)!==hash) throw new SetupError('ファームの確認に失敗しました。ページを再読み込みしてください。');
      files.push({data,address});
    }
    const mac=(await loader.chip.readMac(loader)).toLowerCase();
    if(!/^([0-9a-f]{2}:){5}[0-9a-f]{2}$/.test(mac)) throw new SetupError('基板を識別できません。');
    const fingerprint=(await digest(new TextEncoder().encode(mac))).toUpperCase();
    const sizes=files.map(f=>f.data.length),sum=a=>a.reduce((x,y)=>x+y,0);
    await loader.writeFlash({fileArray:files,flashSize:'keep',flashMode:'keep',flashFreq:'keep',
      eraseAll:false,compress:true,calculateMD5Hash:data=>md5(data),
      reportProgress:(i,n,total)=>{
        const pct=Math.floor(100*(sum(sizes.slice(0,i))+sizes[i]*n/total)/sum(sizes));
        progress(label+'　'+(pct>=100?'書き込みを検証しています':'書き込み中　'+pct+'%'),pct);
      }});
    verifiedUart=link==='uart';
    return {fingerprint,profile,label};
  } catch(e) {
    if (e instanceof SetupError) throw e;
    throw new Error('USB通信を確認できません。ほかのUSB接続アプリを閉じ、必要ならBOOTボタンを押したままUSBを挿し直し、離してから再試行してください。');
  } finally {
    if(verifiedUart) await bootViaUart(transport).catch(()=>loader.after('hard_reset').catch(()=>{}));
    else if(connected) await loader.after('hard_reset').catch(()=>{});
    if(transport) await transport.disconnect().catch(()=>{});
    if(port.forget) await port.forget().catch(()=>{});
  }
}

// Registered Wi-Fi nodes use a separate, app-only path. Never fall back to flash().
export async function inspectRegistered(port,info) {
  try {
    await port.open({baudRate:115200});
    try { return await readStatus(port,info); }
    finally { await port.close(); }
  } catch(e) {
    if(e instanceof SetupError) throw e;
    throw new SetupError('USBを開けません。ほかのアプリで使用していないか確認してください。');
  }
}

async function checkedPart(part,hash,address) {
  const data=Uint8Array.from(atob(part.encoded),c=>c.charCodeAt(0));
  if(part.address!==address||await digest(data)!==hash) throw new SetupError('更新ファイルの検証に失敗しました。');
  return data;
}
async function checksum(loader,address,length) {
  const value=await loader.flashMd5sum(address,length);
  if(!/^[a-f0-9]{32}$/i.test(value)) throw new SetupError('保存領域の検査に失敗しました。');
  return value.toLowerCase();
}
async function storage(loader,profile) {
  const end=parseInt(profile.split('-')[2],10)*0x100000-0x10000;
  const sums=[await checksum(loader,0x9000,0x5000)];
  for(let pos=0x290000;pos<end;pos+=0x100000)
    sums.push(await checksum(loader,pos,Math.min(end-pos,0x100000)));
  return sums.join('/');
}

export async function updateRegistered(port,info,observed,authorize,progress,images=PUBLIC_IMAGES,drivers={ESPLoader,Transport}) {
  let transport,loader,opened=false,connected=false,writing=false,verified=false,mac,before;
  const link=window.TanokamiPorts.link(port.getInfo());
  try {
    if(info.gateway && (!images.gateway || !observed.gateway)) throw new SetupError('中継機用ファームを確認できません。');
    progress(info.gateway?'中継機を再確認しています':'子機と基板を再確認しています');
    await port.open({baudRate:115200});
    opened=true;
    before=await readStatus(port,info);
    if(before.version!==observed.version||before.address!==observed.address||!sameData(observed,before))
      throw new SetupError('子機または保存状態が変わりました。もう一度確認してください。');
    // Adopt the open port without an intervening close/reopen, even on 0.5.0
    // which can identify itself only by device ID before entering the ROM.
    transport=new drivers.Transport(port,false);
    transport.connect=async baud=>{
      if(baud!==115200||!port.readable) throw new SetupError('USBが切断されました。');
      transport.baudrate=baud;
    };
    loader=new drivers.ESPLoader({transport,baudrate:115200,terminal:quiet});
    await loader.detectChip();
    connected=true;
    const {chip,profile,hashes,label}=await identify(loader,link,images);
    mac=(await loader.chip.readMac(loader)).toLowerCase();
    if(!/^([0-9a-f]{2}:){5}[0-9a-f]{2}$/.test(mac)||(before.mac&&before.mac!==mac)||
       (before.common?before.profile!==profile:!['C3-usb-4','S3-usb-4'].includes(profile)))
      throw new SetupError('基板またはUSB端子が登録時の構成と一致しません。');
    progress(label+' の保存領域を確認しています');
    const otaAware=!info.gateway && info.transport!=='lora' && ['0.8.4','0.5.6','0.5.7'].includes(before.version);
    const appAddress=otaAware?before.address:0x10000;
    if(![0x10000,0x150000].includes(appAddress)||(!otaAware&&before.address===0x150000))
      throw new SetupError('起動領域を確認できません。');
    const bootState=otaAware?await checksum(loader,0xe000,8192):null;
    for(const [i,address] of (otaAware?[[1,0x8000]]:[[1,0x8000],[2,0xe000]])) {
      const part=await checkedPart(images.parts[hashes[i]],hashes[i],address);
      if(await checksum(loader,address,part.length)!==md5(part))
        throw new SetupError('保存領域の配置または起動設定が対応版と異なるため、中止しました。');
    }
    progress(before.common?'登録情報を照合しています':'個別版を準備しています。初回は数分かかります');
    const fingerprint=(await digest(new TextEncoder().encode(mac))).toUpperCase();
    const image=await authorize({device:info.device,common:before.common,firmware:before.version,boardProfile:profile,fingerprint});
    if(image.device!==info.device||image.target!==before.target||(!before.common&&image.table!==hashes[1]))
      throw new SetupError('更新ファイルがこの子機に対応していません。');
    const app=before.common?await checkedPart(images.parts[hashes[3]],hashes[3],0x10000):
      await checkedPart({encoded:image.app,address:0x10000},image.sha256,0x10000);
    if(app.length<1024||app.length>0x140000||app[0]!==0xe9||app[12]!==({C3:5,S3:9})[chip]||app[13]!==0||
       (await loader.chip.readMac(loader)).toLowerCase()!==mac) throw new SetupError('更新対象を確認できません。');
    const saved=await storage(loader,profile);
    writing=true;
    await loader.writeFlash({fileArray:[{address:appAddress,data:app}],flashSize:'keep',flashMode:'keep',flashFreq:'keep',
      eraseAll:false,compress:true,calculateMD5Hash:data=>md5(data),
      reportProgress:(_,n,total)=>progress('書き込み中　'+Math.floor(100*n/total)+'%')});
    progress('ファームと保存データを検証しています');
    if(await checksum(loader,appAddress,app.length)!==md5(app)||await storage(loader,profile)!==saved||
       (otaAware&&await checksum(loader,0xe000,8192)!==bootState))
      throw new SetupError('書き込み後の検証に失敗しました。初期化せず、接続と保存状態を確認してください。');
    verified=true;
  } catch(e) {
    if(e instanceof SetupError) throw e;
    throw new SetupError(writing?'書き込みを確認できません。初期化せず、USB接続を確認してください。':'USB通信または更新の準備に失敗しました。書き込みはしていません。');
  } finally {
    if(connected) await bootViaUart(transport).catch(()=>loader.after('hard_reset').catch(()=>{}));
    if(transport) await transport.disconnect().catch(()=>{});
    if(opened&&port.readable) await port.close().catch(()=>{});
  }
  if(verified) {
    progress(info.gateway?'中継機の再起動と登録情報を確認しています':'再起動と保存履歴を確認しています');
    await new Promise(resolve=>setTimeout(resolve,1800));
    const after=await inspectRegistered(port,info).catch(()=>null);
    if(!after||after.mac!==mac||after.version!==before.target||!sameData(before,after))
      throw new SetupError('書き込みと保存領域の照合は完了しました。起動後の確認ができません。USBを挿し直して「USBで確認」を選んでください。');
    return after;
  }
}

