// Only accept complete response lines. Ignore other serial diagnostics.
export class SetupError extends Error {}
const query=new TextEncoder().encode('\nTANOKAMI_BOARD_HELLO\nTANOKAMI_C3_HELLO\nTANOKAMI_WIFI_HELLO\nTANOKAMI_HISTORY_STATUS\nTANOKAMI_UPDATE_INFO\n');
const macFormat=/^(?:[\da-f]{2}:){5}[\da-f]{2}$/;

export function parseStatus(text,info) {
  if(info.gateway){
    const hello=/^TANOKAMI_RADIO_READY gateway (\S+) (\S+) (\S+)(?: (\S+))?$/m.exec(text);
    if(!hello) return;
    const [,mac,id,profile,version='single']=hello;
    if(id!==info.device || !macFormat.test(mac) || profile!==info.profile ||
       !['single','0.9.0','0.9.1'].includes(version) || info.target!=='0.9.1')
      throw new SetupError('登録した中継機と一致しません。USB端子と機種を確認してください。');
    return {id,mac,profile,version,target:info.target,common:true,gateway:true};
  }
  const board=/^TANOKAMI_BOARD_READY (\S+) (\S+) (\S+)$/m.exec(text);
  const c3=/^TANOKAMI_C3_READY (\S+) (\S+)$/m.exec(text);
  const old=/^TANOKAMI_WIFI_READY (\S+)$/m.exec(text);
  const proof=/^TANOKAMI_UPDATE_READY (\S+) (\S+) (\S+) (\d+)$/m.exec(text);
  const history=/^\[history\] version=(\S+) ready=(\d+) first=(\d+) last=(\d+) cursor=(\d+) damaged=(\d+) legacy=(\d+) free=\d+$/m.exec(text);
  const hello=board||c3||old;
  if(!hello) return;
  const common=hello!==old, id=common?hello[2]:hello[1];
  if(id!==info.device || id==='new') throw new SetupError('選んだ子機とUSBの子機が違います。接続を確認してください。');
  if(!history) return;
  const version=history[1], target=common?info.common:info.legacy;
  const profile=board?board[3]:c3?'C3-usb-4':'';
  const mac=(common?hello[1]:proof?.[3])?.toLowerCase();
  if(info.common!==(info.transport==='lora'?'0.8.3':'0.8.4')||info.legacy!=='0.5.7'||
     !(board?['0.7.0','0.7.1','0.8.0','0.8.1','0.8.2','0.8.3',info.common]:c3?['0.6.0']:['0.5.0','0.5.1','0.5.2','0.5.3','0.5.4','0.5.5','0.5.6',info.legacy]).includes(version))
    throw new SetupError('この版は更新対象外です。ページを再読み込みして対応版を確認してください。');
  if(history[2]!=='1'||history[6]!=='0'||history[7]!=='0'||+history[3]>+history[4])
    throw new SetupError('保存履歴に異常または旧形式の未送信データがあります。先に履歴と受信状態を確認してください。');
  if(version===target&&!proof) return;
  if((common||proof)&&!macFormat.test(mac) || proof&&(proof[1]!==id||proof[2]!==version||proof[3].toLowerCase()!==mac||!['65536','1376256'].includes(proof[4])))
    throw new SetupError('基板の識別情報または起動領域を確認できません。');
  return {id,version,target,common,profile,mac,address:proof?Number(proof[4]):65536,first:+history[3],last:+history[4],cursor:+history[5]};
}

export async function readStatus(port,info,timeout=30000) {
  const link=window.TanokamiPorts.link(port.getInfo());
  if(!link) throw new SetupError('対応するUSB端子を選んでください。');
  await port.setSignals({dataTerminalReady:link==='usb',requestToSend:false});
  const reader=port.readable.getReader(),writer=port.writable.getWriter();
  const request=info.gateway?new TextEncoder().encode('\nTANOKAMI_RADIO_HELLO\n'):query;
  const send=()=>writer.write(request).catch(()=>reader.cancel().catch(()=>{}));
  const retry=setInterval(send,1100),timer=setTimeout(()=>reader.cancel().catch(()=>{}),timeout);
  try {
    let text='';
    await send();
    while(true) {
      const {value,done}=await reader.read();
      if(done) break;
      text=(text+new TextDecoder().decode(value)).slice(-8192);
      const status=parseStatus(text.slice(0,text.lastIndexOf('\n')+1).replaceAll('\r',''),info);
      if(status) return status;
    }
    throw new SetupError(info.gateway?'中継機の応答を確認できません。USB接続を確認してください。':'子機の応答を確認できません。USB接続を確認してください。');
  } finally {
    clearInterval(retry);clearTimeout(timer);
    reader.releaseLock();writer.releaseLock();
  }
}

export function sameData(before,after) {
  if(before.gateway||after.gateway)
    return before.gateway===true && after.gateway===true && before.id===after.id &&
           before.profile===after.profile && before.mac===after.mac;
  // The node may take another reading or acknowledge a delivery during the check.
  return before.id===after.id && before.common===after.common && before.profile===after.profile &&
    (!before.mac||before.mac===after.mac) && after.last>=before.last && after.cursor>=before.cursor &&
    (!before.first || (after.first>0 && after.first<=before.first));
}
