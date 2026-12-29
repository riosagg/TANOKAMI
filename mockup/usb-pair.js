// New devices only. The receiver owns the USB target, keys and write session.
(async () => {
  'use strict';
  const el = id => document.getElementById('pair' + id);
  const form = el(''), picker = window.TanokamiSensorPicker;
  let unix=false, ticket='';
  const wantsRadio=new URLSearchParams(location.search).get('transport')==='lora';
  if (location.protocol === 'https:' && location.hostname === '127.0.0.1') {
    const grant = /^#usb=([a-f0-9]{64})$/.exec(location.hash);
    if (grant) history.replaceState(null, '', location.pathname + location.search);
    const response = await fetch('api/v1/health', {cache:'no-store'}).catch(() => null);
    unix = response?.headers.get('X-Tanokami-Setup') === 'unix';
    if (unix) {
      ticket = grant?.[1] || '';
      document.getElementById('existingSetup').hidden = true;
      const pcOnly = response.headers.get('X-Tanokami-Scope') === 'pc';
      if ((pcOnly && !wantsRadio) || !ticket) {
        const badge = document.getElementById('firstReceiver');
        badge.hidden = false;
        badge.textContent = pcOnly ? '展開先で Wi-Fiは ./install.sh --lan、LoRaは ./install.sh --lora を実行してください。' :
          '展開先で Wi-Fiは ./install.sh --usb、LoRaは ./install.sh --lora を実行してください。';
        return;
      }
    } else if (response?.headers.get('X-Tanokami-Scope') === 'pc') {
      const badge = document.getElementById('firstReceiver');
      badge.textContent = 'このPCだけで使用中です。子機をつなぐには、Windowsのスタートメニューで［TANOKAMI 子機の接続設定］を開いてください。';
      badge.hidden = false;
      document.getElementById('existingSetup').hidden = true;
      return;
    }
  }
  let radioMode=unix && wantsRadio,radioUSB=false;
  let hubs=[],hub,upgrade;
  const models = window.TANOKAMI_MODELS;
  const byId = new Map(models.map(m => [m.id, m]));
  const {conflicts, conflictsWithC3LoRa} = window.TanokamiSensorCompatibility;
  const limit = window.TANOKAMI_MODEL_CATALOG.max_models_per_device;
  const guide = new URLSearchParams(location.hash.slice(1));
  const firstRun = unix || new URLSearchParams(location.search).get('first')==='1';
  const dark = document.documentElement.dataset.theme === 'dark';
  const next = el('Next'), back = el('Back'), error = el('Error');
  const title = chip => 'ESP32-'+chip;
  let hardware='';
  const metric = key => picker.metric(key) || {name:key, unit:''};
  const radio = () => form.elements.pairRadio.value;
  let session, child, gateway, page = 0, pending = false, timer, started, lastPlan;
  let commonAvailable=false, fingerprint='';
  const method=()=>commonAvailable && (radio()==='wifi'||radioMode) ? el('Method').value : 'legacy';
  const list = [];
  // Hidden steps must not participate in the browser's form validation.
  const controls = form.querySelectorAll('section[data-page] input,section[data-page] select');
  controls.forEach(input=>{input.disabled=input.closest('section').hidden;});
  function element(tag, text, cls) {
    const node = document.createElement(tag);
    node.textContent = text;
    if (cls) node.className = cls;
    return node;
  }
  function pairRow(key, value) {
    const row = element('div','');
    row.append(element('dt',key),element('dd',value));
    return row;
  }
  function busy(message = '') {
    pending = !!message;
    el('Busy').hidden = !pending;
    el('Message').textContent = message;
    next.disabled = pending;
    back.disabled = pending;
    el('Transport').disabled = pending;
    el('Method').disabled = el('WebConsent').disabled = pending || page!==1;
    if (page===0){
      form.querySelectorAll('[data-page="0"] input,[data-page="0"] select').forEach(input=>{input.disabled=pending;});
    }
  }
  function show(n, label) {
    page = n;
    error.textContent = '';
    busy();
    form.querySelectorAll('[data-page]').forEach((section,i) => {
      section.hidden = i !== n;
      section.querySelectorAll('input,select').forEach(input => input.disabled = section.hidden);
    });
    [...el('Steps').children].forEach((li,i) => {
      li.removeAttribute('aria-current');
      if (i === n) li.setAttribute('aria-current','step');
      li.classList.toggle('passed',i<n);
    });
    next.hidden = !label;
    if (label) next.textContent = label;
    back.hidden = n===0 || n===4;
    el('View').hidden = true;
    form.querySelector('[data-page="'+n+'"] h2').focus();
  }
  async function api(action, fields = {}) {
    const response = await fetch('api/v1/usb/'+action, {
      method:'POST',cache:'no-store',redirect:'error',
      headers:{'X-Tanokami-UI':'1','Content-Type':'application/json',...(unix ? {'X-Tanokami-USB':ticket} : {})},
      body: JSON.stringify(fields)
    });
    const result = await response.json().catch(()=>({}));
    if (unix && response.status===401) {
      const e=Error('USB設定の期限が切れました。展開先で ./install.sh '+(radioMode?'--lora':'--usb')+' を実行してください。');
      e.expired=true;
      throw e;
    }
    if (!response.ok) throw Error(typeof result.detail==='string' ? result.detail : '受信機でUSBセットアップを利用できません。');
    return result;
  }
  // The receiver owns the gateway port except for a short, explicit update.
  const hubMessage=text=>{el('HubStatus').textContent=text;};
  function selectHub(){
    hub=hubs.find(row=>row.id===el('Hub').value);
    el('HubUpdate').hidden=!hub;
    el('HubStatus').hidden=!hub;
    if(hub){
      el('Later').checked=false;
      form.elements.pairRadio.value='lora';
      hubMessage((hub.online?'接続中':'未接続')+' ・ 子機 '+hub.count+' / '+hub.limit+'台'+
        (hub.version?' ・ v'+hub.version:hub.online?' ・ 追加前に中継機を更新してください。':''));
    }
    radioMode=!!hub||unix&&wantsRadio;
    options();
  }
  async function loadHubs(){
    const data=await api('gateway-list');
    hubs=data.gateways||[];
    const saved=el('Hub').value;
    el('Hub').replaceChildren(new Option(unix?'新しい中継機を設定':'新しい中継機またはWi-Fi',''),
      ...hubs.map(h=>new Option(h.name+' ・ '+h.chip+' ・ '+h.id.slice(-6),h.id)));
    el('Gateways').hidden=!hubs.length;
    el('Hub').value=saved;
    if(hubs.length && page===0)selectHub();
  }
  el('Hub').onchange=selectHub;
  async function releaseHub(){
    const current=upgrade;
    upgrade=null;
    if(current?.info){
      await api('gateway-resume',{gatewayID:current.id,lease:current.info.lease}).catch(()=>{});
    }
    await current?.port?.forget?.().catch(()=>{});
    el('Hub').disabled=false;
    el('HubCancel').hidden=true;
    el('HubUpdate').textContent='中継機を更新';
    next.disabled=false;
  }
  el('HubCancel').onclick=async()=>{await releaseHub();hubMessage('書き込まずに受信を再開します。');};
  el('HubUpdate').onclick=async()=>{
    if(!hub||pending)return;
    const update=el('HubUpdate'),cancel=el('HubCancel');
    const warn=e=>{e.preventDefault();e.returnValue=true;};
    error.textContent='';
    update.disabled=cancel.disabled=el('Hub').disabled=next.disabled=pending=true;
    try{
      if(!upgrade){
        const port=await window.TanokamiPorts.select();
        upgrade={id:hub.id,port};
        hubMessage('受信を一時停止し、登録済みの中継機を照合しています。');
        const info=upgrade.info=await api('gateway-pause',{gatewayID:hub.id});
        const fw=upgrade.fw=await import('./xiao-wifi.js?v=090');
        const live=upgrade.live=await fw.inspectRegistered(port,info);
        const images=upgrade.images=await api('radio-images',{role:'gateway'});
        if(!images?.gateway||!live.gateway||!images.profiles[live.profile])throw Error('中継機用ファームを確認できません。');
        const old=live.version==='single'?'1対1版':'v'+live.version;
        hubMessage(old+' → v'+info.target+' ・ 子機'+hub.count+'台の登録を残します。完了までUSBを抜かないでください。');
        update.textContent=live.version===info.target?'同じ版を再適用':'更新を開始';
        cancel.hidden=false;
        return;
      }
      const {id,port,info,fw,live,images}=upgrade;
      window.addEventListener('beforeunload',warn);
      await fw.updateRegistered(port,info,live,
        fields=>api('gateway-image',{...fields,gatewayID:id,lease:info.lease}),hubMessage,images);
      await releaseHub();
      hubMessage('中継機の登録を確認しています。');
      const count=hub.count;
      for(let i=0;i<15;++i){
        await new Promise(resolve=>setTimeout(resolve,1000));
        const list=await api('gateway-list');
        const restored=list.gateways?.find(v=>v.id===id&&v.online&&v.version===info.target&&v.count===count);
        if(restored){
          await loadHubs();
          hubMessage('v'+info.target+' に更新しました。子機'+count+'台の登録を確認し、受信を再開しました。');
          return;
        }
      }
      throw Error('書き込み済みです。中継機の再接続が確認できません。USBを確認して画面を開き直してください。');
    }catch(e){
      await releaseHub();
      hubMessage(e.name==='NotFoundError'?'USBの選択を中止しました。':e.message);
    }finally{
      window.removeEventListener('beforeunload',warn);
      update.disabled=cancel.disabled=pending=false;
      next.disabled=!!upgrade;
    }
  };
  async function crops() {
    const res=await fetch('api/v1/settings',{cache:'no-store'});
    if (!res.ok) throw Error('受信機の作物一覧を読み込めません。');
    const settings=await res.json();
    el('Crop').replaceChildren(new Option('作物を選ぶ',''),...settings.crops.map(c=>new Option(c.label,c.crop)));
  }
  const model = () => byId.get(el('Model').value);
  function collision(m, slot) {
    const match = list.find(item => conflicts(m, slot, byId.get(item.ID), item.Slot));
    return match && byId.get(match.ID);
  }
  const allMetrics = picker.measurements([...new Set(models.flatMap(m=>m.metrics))].map(key=>({key,...metric(key)})));
  function filter(prefer, keepInputs=false) {
    const metricSelect = el('Metric'), selected = metricSelect.value;
    const query = el('Search').value;
    const candidates = models.filter(m => !list.some(v=>v.ID===m.id) && picker.modelMatches(m,query,k=>metric(k).name));
    const keys = new Set(candidates.flatMap(m=>m.metrics));
    metricSelect.replaceChildren(new Option('すべての項目',''));
    let section;
    for(const item of allMetrics) {
      if(!keys.has(item.key)) continue;
      if(section?.label!==item.group) {
        section=document.createElement('optgroup');
        section.label=item.group;
        metricSelect.append(section);
      }
      const {en, t} = window.TANOKAMI_I18N;
      const label = en ? t(item.name)+' ('+t(item.unit)+')' : item.name+'（'+item.unit+'）';
      section.append(new Option(label,item.key));
    }
    if(keys.has(selected)) metricSelect.value=selected;
    el('Manual').hidden = firstRun || list.length > 0;
    el('Manual').href = (dark ? 'sensors-dark.html' : 'sensors.html') + '#new-metric=' + encodeURIComponent(metricSelect.value);
    el('Model').replaceChildren();
    const groups = new Map();
    for (const m of candidates) {
      if (metricSelect.value && !m.metrics.includes(metricSelect.value)) continue;
      if (!groups.has(m.group)) {
        const group=document.createElement('optgroup');
        group.label=m.group;
        groups.set(m.group,group);
        el('Model').append(group);
      }
      groups.get(m.group).append(new Option(m.name,m.id));
    }
    if ((metricSelect.value || query.trim()) && el('Model').options.length > 1) {
      el('Model').prepend(new Option('型番を選んでください','',true,true));
    }
    if ([...el('Model').options].some(item=>item.value===prefer)) el('Model').value=prefer;
    if (keepInputs && prefer && el('Model').value===prefer) {
      error.textContent='';
      const slot=el('Slot');
      if (slot) picker.fillSlots(slot,model(),collision,slot.value||undefined);
      return;
    }
    options();
  }
  const later = () => !list.length && !!el('Metric').value && el('Later').checked;
  function options() {
    error.textContent='';
    const m=model(), box=el('Options');
    box.replaceChildren();
    el('Later').parentElement.hidden = radioMode || !!list.length || !el('Metric').value;
    if (el('Later').parentElement.hidden) el('Later').checked=false;
    el('Model').parentElement.hidden=later();
    el('Manual').hidden=firstRun || later() || !!list.length;
    el('Another').hidden=later() || list.length>=limit-1;
    if(later()) return;
    if (!m) {
      if (!el('Model').options.length) box.append(element('p','該当するセンサーがありません。検索語を変えてください。'));
      return;
    }
    const desc=element('div','','pair-metrics');
    const metrics=element('strong','');
    desc.append(metrics);
    const inputs=element('div','','pair-grid');
    if (m.id==='soil-kit') {
      const label=element('label','','pair-check');
      const salt=document.createElement('input');
      salt.type='checkbox';salt.id='pairSalt';
      salt.onchange=()=>describe();
      label.append(salt,'塩分にも対応している');
      desc.append(label);
    }
    const describe=()=>{metrics.textContent=m.metrics.filter(k=>k!=='salt'||el('Salt')?.checked).map(k=>metric(k).name).join(' ・ ');};
    const link=element('a','標準配線例を見る');
    link.target='_blank';
    link.rel='noopener noreferrer';
    link.href=referenceURL(m);
    desc.append(link);
    box.append(desc,inputs);
    describe();
    if (['adc','loop','sdi'].includes(m.port)) {
      const label=element('label',m.port==='sdi'?'SDI-12 アドレス':'ADS1115 の端子');
      const select=document.createElement('select');select.id='pairSlot';
      picker.fillSlots(select,m,collision);
      label.append(select);inputs.append(label);
    }
    for (const param of m.params) {
      const label=element('label',param.label);
      const input=document.createElement('input');
      Object.assign(input,{type:'number',min:param.min,max:param.max,step:'any',required:true});
      label.append(input);inputs.append(label);
    }
  }
  function chosen(){
    const m=model();
    if (!m) throw Error('センサーの型番を選んでください。');
    if (el('Metric').value==='salt' && !el('Salt')?.checked) throw Error('土壌計の塩分対応を確認してチェックしてください。');
    const slot=Number(el('Slot')?.value||0);
    const other=collision(m,slot);
    if (other) throw Error(other.name+'と端子または測定項目が重なります。別の型番を選ぶか、追加済みのセンサーを外してください。');
    return {ID:m.id,Slot:slot,Params:[...el('Options').querySelectorAll('input[type=number]')].map(i=>i.valueAsNumber)};
  }
  let salt=false;
  function add(){
    if (pending||!form.reportValidity()) return;
    if (list.length>=limit-1) return;
    try { list.push(chosen()); }
    catch(e) { error.textContent=e.message; return; }
    if(el('Salt'))salt=el('Salt').checked;
    el('Search').value='';
    el('Metric').value='';
    filter();
    savedModels();
  }
  function savedModels(){
    el('Models').replaceChildren();
    list.forEach(({ID},i)=>{
      const row=element('div',models.find(m=>m.id===ID).name);
      const remove=element('button','外す','secondary');
      remove.type='button';
      remove.onclick=()=>{
        if(pending)return;
        if (ID==='soil-kit') salt=false;
        list.splice(i,1);
        savedModels();
        filter(el('Model').value,true);
      };
      row.append(remove);el('Models').append(row);
    });
    el('Another').hidden=list.length>=limit-1;
  }
  el('Another').onclick=add;
  el('Search').oninput=()=>{el('Metric').value='';filter();};
  el('Metric').onchange=()=>filter();
  el('Model').onchange=options;
  el('Later').onchange=()=>{if(later()){form.elements.pairRadio.value='wifi';el('Transport').onchange();}options();};
  form.elements.pairRadio.value=radioMode || !firstRun && guide.get('transport')==='lora'?'lora':'wifi';
  el('Transport').onchange=()=>{
    error.textContent='';
    el('RadioHelp').hidden=radio()!=='lora';
    if(page===1) {
      radioMode=radioUSB && radio()==='lora';
      if(radioMode) el('Method').value='flash';
      el('Steps').children[2].textContent=radioMode?'設置場所':'通信設定';
      el('Overwrite').lastChild.textContent=radioMode?'新しいLoRa子機に書き込みます。':'新しいC3・S3のプログラムを上書きします';
      el('Method').querySelector('[value="legacy"]')?.toggleAttribute('disabled',radioMode);
      el('Method').closest('label').firstChild.textContent=radioMode?'LoRa子機の準備':'Wi-Fi子機の準備';
      updateMethod();
    }
    const link=el('Options').querySelector('a');
    if (link) link.href=referenceURL(model());
  };
  function referenceURL(m) {
    return picker.guideURL(m,{board:guide.get('board'),gateway:guide.get('gateway'),transport:radio()});
  }
  el('Transport').onchange();
  filter(guide.get('model')||'soil-kit');
  function updateMethod() {
    el('MethodBox').hidden=!commonAvailable || (radio()!=='wifi'&&!radioMode);
    error.textContent='';
    el('Steps').children[3].textContent=method()==='legacy'?'書き込み':'設定保存';
    const web=method()==='flash';
    el('Overwrite').hidden=!web;
    el('WebConsent').checked=false;
    next.textContent=web?'USBを選んで書き込む':radioMode&&child?'中継機を確認':'子機を確認';
    el('PlugText').textContent=radioMode?'E220-900T22S(JP)のアンテナを付け、XIAO ESP32C3またはESP32-S3のUSB直結端子を使います。':web && firstRun?'データ転送用ケーブルでつなぎ、次の画面で追加されたUSBポートを選びます。チップと容量は自動で判別します。':
      web?'チップと容量を自動判別します。PCのChromeまたはEdgeで開いてください。':
      method()==='ready'?'共通ファームの入った未登録の子機をつなぎます。':'データ通信対応のケーブルを使います。基板の確認時に一度再起動します。';
  }
  el('Method').onchange=updateMethod;
  el('WebConsent').onchange=()=>{ error.textContent=''; };
  function plug(isGateway) {
    show(1,isGateway?'中継機を確認':'子機を確認');
    el('Transport').hidden=isGateway || (firstRun && (unix || !radioUSB)) || !!hub;
    el('Transport').querySelector('[value="lora"]').disabled=later();
    el('PlugTitle').textContent=isGateway?'続けて中継機をつなぐ':'新しい子機をUSBでつなぐ';
    el('PlugHint').textContent=isGateway?'子機はつないだままにします':'今から新しい子機を1台だけ接続します';
    el('PlugText').textContent=isGateway?'アンテナを付けた中継機を別のUSB端子へ接続してください。':'データ通信対応のケーブルを使います。基板の確認時に一度再起動します。';
    el('RadioHelp').hidden=!!hub||isGateway||radio()!=='lora';
    if(!radioMode){
      el('Method').querySelector('[value="legacy"]')?.removeAttribute('disabled');
      el('Method').closest('label').firstChild.textContent='Wi-Fi子機の準備';
      el('Overwrite').lastChild.textContent='新しいC3・S3のプログラムを上書きします';
    }
    if(radioMode){
      fingerprint='';
      el('Method').querySelector('[value="legacy"]')?.setAttribute('disabled','');
      el('Method').value='flash';
      el('Method').closest('label').firstChild.textContent=isGateway?'中継機の準備':'LoRa子機の準備';
      el('Overwrite').lastChild.textContent=isGateway?'新しい中継機に書き込みます。':'新しいLoRa子機に書き込みます。';
      updateMethod();
    } else if (!isGateway) updateMethod();
    else el('MethodBox').hidden=true;
  }
  function network(){
    const saved=!!el('Profiles').value;
    el('PasswordFields').hidden=saved;
    if(saved)el('Password').value='';
    el('Privacy').textContent=unix?'Wi-Fiのパスワードは子機に保存します。':saved?'このPCに保存したパスワードを使います。':'書き込み時に、このWindowsユーザー用に暗号化して保存します。';
  }
  el('Profiles').onchange=network;
  function configure(){
    show(2,'内容を確認');
    el('Wifi').hidden=radio()!=='wifi';
    network();
  }
  function review(){
    if (!el('Bed').value.trim()||!el('Crop').value) throw Error('設置場所と作物を入力してください。');
    if (radio()==='wifi'&&!el('Profiles').value&&(!el('SSID').value||el('Password').value.length<8)) throw Error('Wi-Fi名と8文字以上のパスワードを入力してください。');
    const summary=el('Summary');
    summary.replaceChildren(pairRow(window.TANOKAMI_I18N.en?'Node':'子機',!radioMode && method()==='ready' && hardware ? hardware : title(child)),pairRow('設置場所',el('Bed').value),pairRow('作物',el('Crop').selectedOptions[0].text));
    if (radio()==='wifi') summary.append(pairRow('Wi-Fi',el('Profiles').value?el('Profiles').selectedOptions[0].text:el('SSID').value));
    else summary.append(pairRow('LoRa中継機',hub?el('Hub').selectedOptions[0].text:title(gateway)));
    summary.append(pairRow('センサー',later()?metric(el('Metric').value).name+'（接続後に試し読み）':lastPlan.map(item=>models.find(m=>m.id===item.ID).name).join('、')));
    el('Consent').checked=false;
    el('Confirm').hidden=false;
    el('Review').textContent='書き込み内容を確認';
    const common=method()!=='legacy';
    el('Confirm').lastChild.textContent=hub?'選んだ中継機にこの子機を追加します。':radioMode?'子機と中継機に同じペア専用の鍵を設定します。':common?'この子機にWi-Fiとセンサーの設定を保存します。':'機種を確認しました。選んだ基板のプログラムを上書きします。';
    if(common) el('Review').textContent='保存する設定を確認';
    show(3,common?'設定を保存':radio()==='wifi'?'子機に書き込む':'中継機と子機に書き込む');
  }
  back.onclick=()=>{
    if (page===3) configure();
    else if(page===2||child) {child=gateway=null;plug(false);}
    else show(0,'USB接続へ');
  };
  form.onsubmit=async event=>{
    event.preventDefault();
    if (pending||upgrade||next.hidden) return;
    error.textContent='';
    try {
      if(page===0) {
        if(hub && hub.count>=hub.limit)throw Error('この中継機の登録上限です。新しい中継機を選んでください。');
        if(hub && !hub.online){
          await loadHubs();
          if(!hub?.online)throw Error('中継機を元のUSB端子につなぎ、もう一度お試しください。');
        }
        if(hub && hub.online && !hub.version)throw Error('子機を追加する前に中継機を更新してください。');
        el('Password').value='';
        lastPlan=later()?[]:[...list,chosen()];
        if(later())salt=false;
        else if(el('Salt'))salt=el('Salt').checked;
        busy(unix?'このPCのUSBを確認しています':'このPCのUSBと保存済みWi-Fiを確認しています');
        const [data]=await Promise.all([api('begin'),crops()]);
        session=data.session;
        commonAvailable=!!data.universal;
        radioUSB=unix||!!data.radioUSB;
        radioMode=radioUSB && radio()==='lora';
        if(radioMode && later()) throw Error('LoRaではセンサーを選んでください。');
        if(firstRun && !commonAvailable) throw Error('USB設定ツールが古いようです。受信機のセットアップを確認してください。');
        hardware='';
        fingerprint='';
        el('Method').value='flash';
        const profiles=new Set();
        el('Profiles').replaceChildren();
        for (const [key,name] of Object.entries(data.profiles||{})){
          if (!profiles.has(name)) el('Profiles').add(new Option(name+'（保存済み）',key));
          profiles.add(name);
        }
        el('Profiles').add(new Option('別のWi-Fiを入力',''));
        child=gateway=null;
        plug(false);
      } else if(page===1) {
        if (method()==='flash') {
          if (!window.isSecureContext||!navigator.serial) throw Error('PCのChromeまたはEdgeでHTTPSのダッシュボードを開いてください。');
          if (!el('WebConsent').checked) throw Error('新しい基板の機種と上書きを確認してください。');
          busy('書き込む基板のUSBポートを選んでください。');
          const port=await window.TanokamiPorts.select()
            .catch(()=>{throw Error('USBが選択されませんでした。');});
          const {flash}=await import('./xiao-wifi.js?v=082').catch(()=>{throw Error('共通ファームを読み込めません。受信機の配布ファイルを確認してください。');});
          const images=radioMode?await api('radio-images',{role:child?'gateway':'child'}):undefined;
          const detected=await flash(port,text=>busy(text),images);
          fingerprint=detected.fingerprint;
          hardware=detected.label;
          el('Method').value='ready';
          updateMethod();
          busy(hardware+'　書き込みを検証しました。基板の再起動を待っています。');
          await new Promise(resolve=>setTimeout(resolve,1800));
        }
        busy('基板を確認しています。USBは抜かずにお待ちください。');
        const probe={session,role:child?'gateway':'child',...(radioMode?{transport:'lora'}:{})};
        if(method()==='ready') Object.assign(probe,{common:true,fingerprint});
        const result=await api('detect',probe);
        if (!child && radio()==='lora' && result.chip==='C3' && lastPlan.some(v=>conflictsWithC3LoRa(byId.get(v.ID)))) {
          throw Error('このセンサーとXIAO ESP32C3のLoRa通信は同じ端子を使います。Wi-Fiを選ぶか、子機をESP32-S3に変更してください。');
        }
        if (!gateway && !child && method()==='ready' && result.profile) {
          const [chip,link,mb]=result.profile.split('-');
          hardware=title(chip)+' ・ '+mb+' MB ・ '+(link==='usb'?'USB直結':'USB-UART');
        }
        if (child) gateway=result.chip;
        else child=result.chip;
        if(hub)gateway=hub.chip;
        if(radio()==='lora'&&!gateway) plug(true);
        else configure();
      } else if(page===2) review();
      else if(page===3) {
        if(!el('Consent').checked)throw Error('機種と書き込み先を確認し、チェックを入れてください。');
        busy('書き込みを準備しています');
        const wifi=radio()==='wifi';
        const profile=wifi?el('Profiles').value:'';
        await api('start',{session,...(radioMode?{common:true,gatewayID:hub?.id||''}:{}),transport:radio(),profile,models:lastPlan,salt,...(later()?{probeMetric:el('Metric').value}:{}),bed:el('Bed').value,crop:el('Crop').value,
          ssid:wifi&&!profile?el('SSID').value:'',password:wifi&&!profile?el('Password').value:''});
        el('Password').value='';
        sessionStorage.setItem('usb-active','1');
        started=Date.now();
        watch();
      }
    } catch(e) {busy();error.textContent=e.message;}
  };

  const progress={
    building:'ファームを準備しています。初回は数分かかります。',
    gateway:'中継機に書き込んでいます。',
    writing:'子機に書き込んでいます。',
    connecting:'Wi-Fi設定を子機に保存しています。'
  };
  const failures={
    gateway_unavailable:'中継機のUSB接続とファームの版を確認し、子機は「書き込み済み」で再確認してください。',
    changed:'USBの接続が変わりました。対象の基板を外し、最初から確認してください。',
    flash_error:'書き込みを確認できません。ケーブルとUSB端子を確認してください。',
    tool_error:'ファームを準備できません。Arduino CLIとボードパッケージの設定を確認してください。',
    wifi_error:'Wi-Fi設定を確認できません。USBの接続を確認し、登録済み子機の設定を開いてください。',
    bridge_error:'中継機を確認できません。USBの接続と中継機の設定を確認してください。'
  };
  el('Resend').onclick=async()=>{
    clearTimeout(timer);
    el('Resend').disabled=true;
    try {
      await api('reconnect',{device:el('Retry').dataset.device,ssid:el('RetrySSID').value,password:el('RetryPassword').value});
      el('RetryPassword').value='';
      el('Retry').open=false;
      el('Retry').hidden=true;
      started=Date.now();
      watch();
    } catch(e) {
      error.textContent=e.message;
      timer=setTimeout(watch,5000);
    } finally {el('Resend').disabled=false;}
  };
  async function watch(initial){
    clearTimeout(timer);
    let state;
    try{state=initial || await api('status');} catch(e){
      if(e.expired){busy();error.textContent=e.message;return;}
      error.textContent='受信機に再接続しています。USBは抜かないでください。';
      timer=setTimeout(watch,4000);return;
    }
    const stage=state.stage;
    if(stage==='radio_retry'){
      show(3,'設定を再送');
      el('Review').textContent='同じ子機と中継機を元のUSB端子につないでください';
      el('Confirm').hidden=back.hidden=true;
      next.onclick=async event=>{
        event.preventDefault();
        busy('ペアを再確認しています');
        try{
          await api('radio-retry',{device:state.device});
          next.onclick=null; await watch();
        }catch(e){busy();error.textContent=e.message;}
      };
      return;
    }
    if (progress[stage]){
      if(page!==3)show(3);
      el('Confirm').hidden=back.hidden=next.hidden=true;
      el('Review').textContent='USBはつないだままにしてください';
      error.textContent='';
      busy(state.transport==='lora' && stage==='gateway' && radioMode?'中継機に子機を登録しています。':state.transport==='lora' && stage==='connecting'?'LoRa子機の設定を保存しています。':progress[stage]);
    } else if (['waiting','wifi_error','sensor','complete'].includes(stage)){
      if(page!==4)show(4);
      const complete=stage==='complete';
      if(firstRun){
        el('Finish').hidden=!complete;
        if(complete){
          el('Finish').textContent=state.transport==='lora'?'初回受信を確認しました。':state.probe_metric?'次に試し読みで値を確認し、測りたい項目を登録してください。':'初回の受信を確認しました。USB電源をつないだままにすると、5分ごとに測定します。';
        }
      }
      el('Result').textContent=state.probe_metric && state.received?'子機の接続を確認しました':complete?'測定を開始しました':stage==='sensor'?'子機は接続済みです。センサーを確認してください':'最初の測定を待っています';
      el('Values').replaceChildren();
      const values=state.values||{};
      const order=allMetrics.map(item=>item.key);
      for(const key of Object.keys(values).sort((a,b)=>order.indexOf(a)-order.indexOf(b))){
        const value=values[key];
        const {name,unit}=metric(key);
        const box=element('div','');
        box.append(element('span',name),element('strong',value+' '+unit));
        if(['n','p','k','salt'].includes(key))box.append(element('span','EC由来の参考値'));
        if(key==='ph')box.append(element('span','参考値'));
        el('Values').append(box);
      }
      const stamp=state.received?' ・ '+new Date(state.received).toLocaleTimeString(window.TANOKAMI_I18N?.locale || 'ja-JP')+' 受信':'';
      el('Receipt').textContent=state.bed+stamp+(state.transport==='lora'?'。中継機はPCにつないだままにしてください。':'');
      const slow=stage==='wifi_error'||Date.now()-started>95000;
      el('Retry').hidden=state.transport!=='wifi'||!slow||!!state.received;
      el('Retry').dataset.device=state.device;
      if (stage==='wifi_error') error.textContent='USBの接続を確認してWi-Fi設定を送り直してください。';
      busy(complete?'':stage==='sensor'?'選んだ項目に欠測があります。電源と配線を確認してください。':'子機からの受信を確認しています');
      if(complete||stage==='sensor'){
        el('View').href='sensors'+(dark?'-dark':'')+'.html?node='+encodeURIComponent(state.device.replace(/^soil-/,''));
        if(state.probe_metric){
          el('View').href+='#probe-metric='+encodeURIComponent(state.probe_metric);
          el('View').textContent=metric(state.probe_metric).name+'の試し読みへ';
        }
        el('View').hidden=false;
      }
      if(complete){sessionStorage.removeItem('usb-active');return;}
      if(slow&&stage==='waiting') error.textContent=state.transport==='wifi'?'Wi-Fiのパスワードと、子機からPCに通信できるかを確認してください。':'中継機のUSB接続とアンテナを確認してください。';
    } else {
      sessionStorage.removeItem('usb-active');
      show(0,'USB接続へ');
      error.textContent=failures[stage]||'セットアップを確認できませんでした。新しい基板を外してやり直してください。';
      return;
    }
    timer=setTimeout(watch,stage==='sensor'?10000:2500);
  }
  form.hidden=false;
  document.getElementById('existingSetup').open=false;
  async function firstSetup(){
    document.body.classList.add('first-setup');
    document.querySelector('.usb-setup h1').textContent=radioMode?'LoRa子機と中継機をつなぐ':'最初の子機をつなぐ';
    document.querySelector('.usb-setup .back-link').hidden=true;
    document.querySelectorAll('.usb-setup > details').forEach(d=>d.hidden=true);
    el('Method').querySelector('[value="legacy"]')?.remove();
    el('Steps').children[2].textContent=radioMode?'設置場所':'Wi-Fi';
    el('Steps').children[3].textContent='設定保存';
    const badge=document.getElementById('firstReceiver');
    badge.hidden=false;
    busy(unix?'USB設定を確認しています':'Windowsの管理設定を確認しています');
    try {
      const settings=await fetch('api/v1/settings',{headers:{'X-Tanokami-UI':'1'},cache:'no-store',redirect:'error'});
      if(!unix && (!settings.ok || settings.headers.get('X-Tanokami-Management')!=='windows'))
        throw Error('受信機を設定したWindowsユーザーでサインインし、スタートメニューの「TANOKAMI」から開き直してください。');
      const state=await api('status');
      if(radioMode||!unix)await loadHubs();
      badge.textContent='このPCで受信できます';
      badge.dataset.ready='';
      busy();
      if(state.stage && !(state.transport==='lora' && ['waiting','complete','sensor'].includes(state.stage)) && !(unix && ((state.stage==='waiting' && state.transport && state.transport!==radio())||state.stage==='complete'||(state.stage==='sensor'&&state.received)))){
        started=Date.now();
        show(3);
        el('Confirm').hidden=back.hidden=true;
        await watch(state);
      } else {
        sessionStorage.removeItem('usb-active');
      }
    } catch(e) {
      badge.textContent='受信機の設定を確認してください';
      busy();
      next.textContent='再確認';
      error.textContent=e.message;
      next.onclick=event=>{event.preventDefault();next.onclick=null;error.textContent='';next.textContent='USB接続へ';firstSetup();};
    }
  }
  if(radioMode){
    el('Later').checked=false;
    el('Later').closest('label').hidden=true;
  }
  if(!unix && location.protocol==='https:' && !firstRun) {
    loadHubs().catch(()=>{});
    if(!sessionStorage.getItem('usb-active'))api('status').then(state=>{
      if(state.stage==='radio_retry'&&page===0)watch(state);
    }).catch(()=>{});
  }
  if(firstRun) firstSetup();
  else if (sessionStorage.getItem('usb-active')){
    started=Date.now();show(3);el('Confirm').hidden=back.hidden=true;busy('進み具合を確認しています');watch();
  }
})();
