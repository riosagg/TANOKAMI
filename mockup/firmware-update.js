// Updating is intentionally separate from enrollment. Opening the dialog never writes.
(() => {
const grant=location.origin==='https://127.0.0.1:8443' && /^#usb=([a-f0-9]{64})$/.exec(location.hash);
const ticket=grant?.[1];
if(ticket) history.replaceState(null,'',location.pathname+location.search);
window.openFirmwareUpdate = async function(id) {
  const dlg=document.createElement('dialog');
  dlg.className='sensor-modal pin-editor firmware-update';
  dlg.setAttribute('aria-labelledby','fwTitle');
  dlg.innerHTML=`
    <div class="modal-head"><div><h2 id="fwTitle">ファームウェアを更新</h2><p></p></div>
      <button class="modal-close" type="button" aria-label="閉じる">×</button></div>
    <div class="modal-body">
      <strong class="fw-version" hidden></strong>
      <div class="pin-state" role="status"></div>
      <div class="pin-hint">通信設定、センサー設定、未送信の測定履歴を残します。</div>
      <div class="pin-error" role="alert"></div>
    </div>
    <div class="pin-actions">
      <button type="button" class="btn-soft">閉じる</button>
      <button type="button" class="btn-primary" hidden>USBで確認</button>
    </div>`;
  const get=selector=>dlg.querySelector(selector);
  get('.modal-head p').textContent=id;
  const version=get('.fw-version'),action=get('.btn-primary'),error=get('.pin-error');
  const progress=message=>get('.pin-state').textContent=message;
  const close=[get('.modal-close'),get('.btn-soft')];
  let busy=false,port,info,api,observed,images;
  const warn=e=>{if(busy){e.preventDefault();e.returnValue=true;}};
  const lock=value=>{
    busy=value;
    for(const button of close) button.disabled=value;
    action.disabled=value;
    if(value) window.addEventListener('beforeunload',warn);
    else window.removeEventListener('beforeunload',warn);
  };
  const release=()=>{
    port?.forget?.().catch(()=>{});
    port=null;
  };
  dlg.oncancel=e=>{if(busy)e.preventDefault();};
  close.forEach(b=>b.onclick=()=>dlg.close());
  dlg.onclose=()=>{release();dlg.remove();};
  document.body.append(dlg);
  dlg.showModal();
  async function request(name,data){
    const res=await fetch('api/v1/usb/'+(name==='radio-images'?name:'update-'+name),{method:'POST',cache:'no-store',redirect:'error',
      headers:{'Content-Type':'application/json','X-Tanokami-UI':'1',...(ticket?{'X-Tanokami-USB':ticket}:{})},body:JSON.stringify(data)});
    const out=await res.json();
    if(ticket && res.status===401) throw new Error('許可の期限が切れました。展開先で ./install.sh --update を実行してください。');
    if(!res.ok) throw new Error(typeof out.detail==='string'?out.detail:'登録情報を確認できません。');
    return out;
  }
  const prompt='この子機を受信機のPCにUSBでつなぎ、接続先を選んでください。';
  progress('登録情報を確認しています');
  try {
    if(window.TANOKAMI_UNIX&&!ticket) throw new Error('受信機のPCで、展開先の ./install.sh --update を実行してください。');
    if(!navigator.serial||!window.TanokamiPorts) throw new Error('受信機のPCのChromeまたはEdgeで、HTTPSの画面を開いてください。');
    info=await request('info',{device:id});
    if(ticket && !['wifi','lora'].includes(info.transport)) throw new Error('子機の接続方法を確認できません。');
    if(info.transport!=='lora') get('.modal-head p').textContent=id+' ・ Wi-Fi子機';
    if(info.transport==='lora'){
      get('.modal-head p').textContent=id+' ・ LoRa子機';
      get('.pin-hint').textContent='ペアの鍵、センサー設定、未送信の測定履歴を残します。中継機は更新しません。';
      images=await request('radio-images',{role:'child'});
      if(!images?.profiles || !images.parts) throw new Error('LoRa子機のファームを取得できません。');
    }
    if(!dlg.open) return;
    api=await import('./xiao-wifi.js?v=082');
    if(!api.inspectRegistered||!api.updateRegistered) throw new Error();
  } catch(e) {
    progress('更新の準備ができません。');
    error.textContent=e.name==='Error'&&e.message||'受信機と配布ファイルを確認してください。';
    return;
  }
  progress(prompt);
  action.hidden=false;
  action.onclick=async()=>{
    if(busy) return;
    error.textContent='';
    lock(true);
    try {
      if(!observed) {
        port=await window.TanokamiPorts.select();
        progress('子機と保存履歴を確認しています');
        observed=await api.inspectRegistered(port,info);
        version.hidden=false;
        const same=observed.version===observed.target;
        version.textContent=(observed.common?'共通版':'個別版')+'　'+observed.version+(same?'（最新版）':' → '+observed.target);
        progress('更新中は測定が一時停止します。再起動が終わるまでUSBを抜かず、この画面を開いたままにしてください。');
        action.textContent=same?'同じ版を再適用':'更新を開始';
        return;
      }
      let reason;
      const result=await api.updateRegistered(port,info,observed,async data=>{
        try {return await request('image',ticket||info.transport==='lora'?{...data,transport:info.transport}:data);}
        catch(e){reason=e.name==='Error'&&e.message;throw e;}
      },progress,images).catch(e=>{throw reason?new Error(reason):e;});
      version.textContent=result.version+' に更新しました';
      progress(info.transport==='lora'?'再起動後にLoRa子機と測定履歴を確認しました。子機のUSBを外せます。':'再起動後にWi-Fi設定と測定履歴を確認しました。USBを外せます。');
      get('.pin-hint').hidden=true;
      action.hidden=true;
      release();
    } catch(e) {
      const cancelled=e.name==='NotFoundError'&&!port;
      release();
      observed=null;
      version.hidden=true;
      action.textContent='USBで確認';
      progress(cancelled?prompt:'更新は完了していません。');
      if(!cancelled) error.textContent=e instanceof Error?e.message:'USB接続を確認してください。';
    } finally {lock(false);}
  };
};
})();

(() => {
const states={
  current:'最新版', ready:'更新できます', waiting:'測定・履歴の送信待ち',
  queued:'予約済み', installing:'転送・再起動を確認中', offline:'オフライン',
  failed:'更新に失敗しました', rollback:'元の版で再接続', timeout:'確認時間を超えました'
};
window.openWifiUpdate = function(id) {
  const dialog=document.createElement('dialog');
  dialog.className='sensor-modal pin-editor ota-editor';
  dialog.setAttribute('aria-labelledby','otaTitle');
  dialog.innerHTML=`
    <div class="modal-head"><h2 id="otaTitle">Wi-Fiで更新</h2>
      <button class="modal-close" type="button" aria-label="閉じる">×</button></div>
    <div class="modal-body">
      <div class="pin-state" role="status">子機の状態を確認しています</div>
      <div class="ota-list"></div>
      <div class="pin-error" role="alert"></div>
    </div>
    <div class="pin-actions">
      <button type="button" class="btn-soft pin-reset" data-usb hidden>USBで更新</button>
      <button type="button" class="btn-soft" data-close>閉じる</button>
      <button type="button" class="btn-primary" data-go hidden></button>
    </div>`;
  const get=q=>dialog.querySelector(q);
  const list=get('.ota-list'),note=get('.pin-state'),error=get('.pin-error');
  const submit=get('[data-go]'),usb=get('[data-usb]');
  const selected=new Set();
  let timer,busy=false,first=true,confirming=false,rows=[],last='';
  const mine=row=>row.device===id||row.device==='soil-'+id;
  function controls(){
    submit.hidden=!selected.size;
    submit.textContent=confirming?'更新を開始':selected.size+'台の更新を確認';
    submit.disabled=busy;
    get('[data-close]').textContent=confirming?'戻る':'閉じる';
    usb.hidden=confirming||rows.some(mine)||!window.openFirmwareUpdate;
    if(confirming) note.textContent='選択した子機の測定が一時停止します。再起動後の受信まで電源を切らないでください。';
    else if(!rows.some(mine)) note.textContent='選んだ子機からWi-Fi更新の通知が届いていません。初回はUSBで対応版を書き込み、測定再開後に確認してください。';
    else if(rows.some(r=>['queued','installing'].includes(r.state))) note.textContent='子機からの問い合わせを待って更新します。電源を切らずにお待ちください。';
    else note.textContent=rows.some(r=>r.eligible)?'更新する子機を選んでください。':'子機の状態を自動で確認しています。';
  }
  function render(){
    list.replaceChildren();
    for(const row of rows){
      if(confirming&&!selected.has(row.device))continue;
      const line=document.createElement('div');
      line.className='ota-row';
      const label=document.createElement('label');
      if(row.eligible&&!confirming) {
        const box=document.createElement('input');
        box.type='checkbox'; box.checked=selected.has(row.device);
        box.onchange=()=>{if(box.checked) selected.add(row.device);else selected.delete(row.device);controls();};
        label.append(box);
      }
      const group=document.createElement('span'),detail=document.createElement('small');
      group.textContent=row.device.replace(/^soil-/,'');
      detail.textContent=row.profile+'　'+row.version+(row.eligible||['queued','installing'].includes(row.state)?' → '+row.target:'');
      group.append(detail); label.append(group);line.append(label);
      const badge=document.createElement('span');
      badge.textContent=states[row.state]||'確認中';line.append(badge);
      if(row.state==='queued'){
        const cancel=document.createElement('button');
        cancel.type='button';cancel.className='btn-soft';cancel.textContent='予約を取り消す';
        cancel.onclick=()=>request('cancel',[row.device]);line.append(cancel);
      }
      list.append(line);
    }
    controls();
  }
  async function request(action,devices){
    if(busy||!dialog.open)return;
    clearTimeout(timer);busy=true;submit.disabled=true;
    try{
      const data=await window.tanokamiRequest('POST','api/v1/ota/'+action,{devices});
      if(!dialog.open)return;
      const newRows=data.nodes.sort((a,b)=>Number(mine(b))-Number(mine(a)));
      const key=JSON.stringify(newRows.map(({seen,...rest})=>rest));
      const redraw=last!==key||action!=='status'||!!error.textContent;
      error.textContent='';last=key;rows=newRows;
      if(action!=='status'){selected.clear();confirming=false;}
      for(const device of selected)if(!rows.some(r=>r.device===device&&r.eligible)){selected.delete(device);confirming=false;}
      if(first)for(const row of rows)if(mine(row)&&row.eligible)selected.add(row.device);
      first=false;
      if(redraw)render();
    }catch(e){
      error.textContent=e.message||'受信機に接続できません。';
      note.textContent='状態を確認できませんでした。もう一度開いてください。';
      list.replaceChildren();submit.hidden=true;return;
    }finally{busy=false;submit.disabled=false;}
    if(dialog.open)timer=setTimeout(()=>request('status',[]),5000);
  }
  submit.onclick=()=>{
    if(!selected.size||busy)return;
    if(confirming)request('start',[...selected]);
    else{confirming=true;render();}
  };
  usb.onclick=()=>{dialog.close();window.openFirmwareUpdate(id);};
  get('[data-close]').onclick=()=>{if(confirming){confirming=false;render();}else dialog.close();};
  get('.modal-close').onclick=()=>dialog.close();
  dialog.onclose=()=>{clearTimeout(timer);dialog.remove();};
  document.body.append(dialog);dialog.showModal();
  request('status',[]);
};
})();
