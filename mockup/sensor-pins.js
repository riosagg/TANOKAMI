// One dialog shared by both themes. Bind every operation to the node at open time.
window.openSensorPins = async function(id) {
  const path='api/v1/devices/'+encodeURIComponent(id)+'/pins';
  const signals=['RS485 送信 TX','RS485 受信 RX','RS485 方向 DE / RE','I²C データ SDA','I²C クロック SCL','1-Wire / SDI-12','パルス / 接点'];
  const dlg=document.createElement('dialog');
  dlg.className='sensor-modal pin-editor';
  dlg.setAttribute('aria-labelledby','pinsTitle');
  dlg.innerHTML=`
    <form>
      <div class="modal-head">
        <div><h2 id="pinsTitle">センサーの接続ピン</h2><p class="pin-board"></p></div>
        <button class="modal-close" type="button" aria-label="閉じる">×</button>
      </div>
      <div class="modal-body">
        <div class="pin-state" role="status"></div>
        <div class="pin-fields"></div>
        <p class="pin-hint" hidden>基板のGPIO番号を選びます。内蔵部品や配線に使われている端子は避けてください。</p>
        <p class="pin-error" role="alert"></p>
      </div>
      <div class="pin-actions">
        <button type="button" class="mini-action pin-reset" hidden>初期値に戻す</button>
        <button type="button" class="btn-soft pin-reload">再読込</button>
        <button type="submit" class="btn-primary" hidden>設定を保存</button>
      </div>
    </form>`;
  document.body.append(dlg);
  const find=s=>dlg.querySelector(s), board=find('.pin-board'), state=find('.pin-state'),
    fields=find('.pin-fields'), error=find('.pin-error'), hint=find('.pin-hint'),
    reset=find('.pin-reset'), reload=find('.pin-reload'), save=find('[type=submit]');
  let data,inputs=[],pending=false,timer;
  const equal=(a,b)=>a.join()===b.join();
  const values=()=>inputs.map(s=>Number(s.value));
  function busy(value){
    pending=value;
    reload.disabled=reset.disabled=save.disabled=value;
    inputs.forEach(el=>el.disabled=value);
  }
  function validate(){
    const pins=values(),duplicate=pins.find((p,i)=>pins.indexOf(p)!==i);
    error.textContent=duplicate===undefined?'':'GPIO '+duplicate+' が重複しています。接続先を分けてください。';
    inputs.forEach(el=>el.setAttribute('aria-invalid',String(pins.filter(p=>p===Number(el.value)).length>1)));
    save.disabled=pending||duplicate!==undefined||equal(pins,data.desired);
    reload.disabled=pending||!equal(pins,data.desired);
    reset.disabled=pending||equal(pins,data.defaults);
  }
  function display(result){
    data=result;
    fields.replaceChildren();
    inputs=[];
    reset.hidden=hint.hidden=save.hidden=!data.supported;
    board.textContent=id;
    if(!data.supported){
      state.textContent='ピン変更には共通Wi-Fiファーム 0.7.0 以降からの初回受信が必要です。';
      return;
    }
    const [chip,link,mb]=data.profile.split('-');
    board.textContent=id+'　・　ESP32-'+chip+'　'+mb+' MB　'+(link==='usb'?'USB直結':'USB-UART');
    const waiting=!equal(data.staged,data.desired),restart=!equal(data.applied,data.desired);
    state.textContent=waiting?'送信待ち。子機からの次の通信で設定を渡します。まだ配線を変えないでください。':
      restart?'子機に保存済み。子機とセンサーの電源を切って配線を変更し、電源を入れると反映されます。':
      '反映済み。変更を保存すると、子機は次の通信で設定を受け取ります。';
    const line=document.createElement('div');
    line.className='pin-row pin-labels';
    for(const label of ['信号','使用中','設定先']){
      const text=document.createElement('span');text.textContent=label;line.append(text);
    }
    fields.append(line);
    signals.forEach((name,i)=>{
      const row=document.createElement('label'),now=document.createElement('span'),select=document.createElement('select');
      row.className='pin-row';
      now.textContent='GPIO '+data.applied[i];
      select.setAttribute('aria-label',name);
      for(const p of data.allowed) select.add(new Option('GPIO '+p,p));
      select.value=String(data.desired[i]);
      select.onchange=validate;
      inputs.push(select);
      row.append(name,now,select);
      fields.append(row);
    });
    if(waiting||restart) timer=setTimeout(()=>{if(dlg.open&&!pending&&equal(values(),data.desired))load(true);},20000);
  }
  async function load(auto=false){
    clearTimeout(timer);
    busy(true);error.textContent='';
    if(!auto)state.textContent='受信状況を確認しています…';
    try{
      const result=await window.tanokamiRequest('GET',path);
      if(dlg.open)display(result);
    }catch(e){
      state.textContent='設定を取得できません。再読込してください。';
      error.textContent=e.message;
      data=null;fields.replaceChildren();inputs=[];reset.hidden=hint.hidden=save.hidden=true;
    }finally{busy(false);if(data?.supported) validate();}
  }
  reset.onclick=()=>{inputs.forEach((el,i)=>el.value=String(data.defaults[i]));validate();};
  reload.onclick=()=>load();
  find('.modal-close').onclick=()=>dlg.close();
  dlg.onclose=()=>{clearTimeout(timer);dlg.remove();};
  find('form').onsubmit=async e=>{
    e.preventDefault();
    if(!data?.supported||pending||save.disabled)return;
    const pins=values();
    busy(true);
    try {
      await window.tanokamiRequest('PUT',path,{profile:data.profile,revision:data.revision,pins});
      if(dlg.open)await load();
    } catch(e){
      busy(false);validate();reload.disabled=false;
      error.textContent=e.message;
    }
  };
  board.textContent=id;
  dlg.showModal();
  await load();
};
