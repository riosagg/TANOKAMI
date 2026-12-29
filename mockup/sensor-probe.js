// Measurement, physical endpoint and reader are kept separate. All preview
// values are returned by the receiver and never come from the demo dataset.
window.TanokamiProbe = (() => {
  'use strict';
  const names = {
    soil8: '土壌計・8レジスタ', sht: '温湿度・SHT3x互換', lux: '照度・BH1750互換',
    ds: '温度・DS18B20互換', u16: 'Modbus・符号なし16ビット', s16: 'Modbus・符号付き16ビット',
    adc: 'アナログ・ADS1115'
  };
  const soil = ['temp','moist','ec','n','p','k','ph','salt'];
  const addresses = {sht:[68,69],lux:[35,92],ds:[0],soil8:[2,1],adc:[0,1,2,3]};
  const hex = n => '0x' + Number(n).toString(16).toUpperCase();
  const generic = method => ['s16','u16','adc'].includes(method);
  const grouped = key => window.TANOKAMI_SENSORS_API?.probeGroups &&
    (soil.includes(key) || key==='air-temp' || key==='air-rh');
  function source(p) {
    if (p.method === 'ds') return '1-Wire（1台）';
    if (p.method === 'adc') return 'ADS1115 · A' + p.address;
    if (p.method === 'soil8' || ['s16','u16'].includes(p.method)) return 'RS485 · アドレス ' + p.address;
    return 'I²C · ' + hex(p.address);
  }
  function describe(p) {
    const reg = ['s16','u16'].includes(p.method) ? ' · レジスタ ' + p.register : '';
    return source(p) + ' ／ ' + names[p.method] + reg;
  }
  function methods(key) {
    if (soil.includes(key)) return ['soil8'];
    const builtIn = {illuminance:['lux'],'air-temp':['sht','ds'],'air-rh':['sht'],'water-temp':['ds']};
    return [...(builtIn[key] || []),'u16','s16','adc'];
  }
  const dialog = document.createElement('dialog');
  dialog.className = 'sensor-modal probe-modal';
  dialog.id = 'probeDialog';
  dialog.setAttribute('aria-labelledby','probeTitle');
  dialog.innerHTML = `
    <form id="probeForm">
      <div class="modal-head"><div><h2 id="probeTitle">測定値を確認</h2><p id="probeTarget"></p></div>
        <button type="button" aria-label="閉じる" id="probeClose" class="modal-close">×</button></div>
      <div class="modal-body">
        <div id="probeControls">
          <div class="field"><label for="probeMethod">読み取り方法</label><select id="probeMethod"></select></div>
          <div id="probeFields" class="modal-grid"></div>
          <p id="probeHint" class="catalog-source"></p>
        </div>
        <p id="probeState" role="status"></p>
        <div id="probeResults" role="radiogroup" aria-label="登録するセンサー"></div>
        <p id="probeError" class="modal-error" role="alert"></p>
      </div>
      <div class="modal-foot">
        <button id="probeCancel" type="button" class="btn-soft">戻る</button>
        <button id="probeSubmit" type="submit" class="btn-primary">試し読み</button>
      </div>
    </form>`;
  document.body.append(dialog);
  const el = id => document.getElementById('probe'+id);
  const method = el('Method'), submit = el('Submit'), back = el('Cancel');
  let context, job, timer, pending, done, generation = 0;
  const rpc = data => window.tanokamiRequest('POST', 'api/v1/devices/'+encodeURIComponent(context.node)+'/probe',data,12000);
  function error(text) {
    el('Error').textContent = text;
    el('Error').classList.toggle('show',!!text);
  }
  function field(id, title, value, min, max, step=1) {
    const label = document.createElement('label'), input = document.createElement('input');
    label.className='field'; label.textContent=title;
    Object.assign(input,{id:'probe'+id,type:'number',className:'input',min,max,step,value,required:true});
    label.append(input);
    el('Fields').append(label);
  }
  function inputs(previous) {
    const m=method.value;
    el('Fields').replaceChildren();
    if (m==='auto') {
      const first=methods(context.key)[0];
      const ports=addresses[first].map(address=>source({method:first,address})).join('、');
      el('Hint').textContent=ports+' を確認します。応答は互換性の候補です。';
      if(grouped(context.key))el('Hint').textContent=ports+' を確認し、同じセンサーで測れる項目をまとめて表示します。';
    } else {
      if(m==='soil8') {
        field('Address','RS485アドレス',previous?.address??2,1,247);
      } else if (addresses[m]) {
        const label = document.createElement('label'), select=document.createElement('select');
        label.className='field';label.textContent='接続先';select.id='probeAddress';
        for(const address of addresses[m])select.add(new Option(source({method:m,address}),address));
        select.value=previous?.address??addresses[m][0];
        label.append(select);el('Fields').append(label);
      } else {
        field('Address','子機につないだ機器のアドレス',previous?.address??1,1,247);
        field('Register','レジスタ番号（0始まり）',previous?.register??0,0,65535);
      }
      if (generic(m)) {
        field('Gain','倍率',previous?.gain??1,-1000000,1000000,'any');
        field('Offset','加算値',previous?.offset??0,-1000000,1000000,'any');
        el('Hint').textContent=(m==='adc'?'入力電圧（mV）':'RS485・9600 bps・FC03 の読み取り値')+' × 倍率 ＋ 加算値'+(context.base?' → '+context.base:'');
      } else {
        el('Hint').textContent=m==='ds'?'1-Wire端子に温度計を1台だけ接続してください。':m==='soil8'?'RS485・9600 bps・FC03、先頭から8レジスタを読みます。':'手元の機器のアドレスを確認してください。';
      }
    }
    error('');
  }
  method.onchange=()=>inputs();
  function reset() {
    clearTimeout(timer);job=null;done=false;
    el('Title').textContent='測定値を確認';
    el('Target').textContent=context.node+' ／ '+context.label;
    el('Results').setAttribute('role','radiogroup');
    el('Controls').hidden=false;el('Results').replaceChildren();
    el('State').textContent='';error('');
    back.textContent='戻る';submit.hidden=false;submit.disabled=false;submit.textContent='試し読み';
  }
  function element(tag,text,css) {
    const node=document.createElement(tag);
    if(text)node.textContent=text;
    if(css)node.className=css;
    return node;
  }
  const selectedIndices=()=>Array.from(el('Results').querySelectorAll('input[name="probeMetric"]:enabled:checked'),x=>Number(x.value));
  const clock=ms=>new Date(ms).toLocaleTimeString(window.TANOKAMI_I18N?.locale || 'ja-JP',{hour:'2-digit',minute:'2-digit'});

  function showMetrics(box,rows) {
    box.replaceChildren();
    const list=element('div','','probe-list');
    const tools=element('div','','probe-tools');
    const count=element('span'), all=element('button','すべて選択','mini-action');
    all.type='button';count.setAttribute('aria-live','polite');
    tools.append(count,all);
    const available=[];
    const split=new Set(rows.map(p=>p.received)).size>1;
    for (const p of rows) {
      const label=element('label','','probe-output'), box=element('input');
      const valid=Number.isFinite(p.value);
      box.type='checkbox';box.value=p.i;box.name='probeMetric';
      box.disabled=p.installed || !valid;
      box.checked=!!p.installed || (valid && p.metric===context.key);
      if(!box.disabled)available.push(box);
      const desc=element('span'),title=element('strong',context.metricName(p.metric));
      const notes=[];
      if(p.installed)notes.push('登録済み');
      if(p.metric==='ph')notes.push('参考値');
      if(['n','p','k','salt'].includes(p.metric))notes.push('EC由来の参考値');
      if(split && p.received)notes.push(clock(p.received));
      desc.append(title);
      if(notes.length)desc.append(element('small',notes.join(' ・ ')));
      const val=element('b',valid?context.format(p.value,p.metric):'欠測');
      label.append(box,desc,val);list.append(label);
    }
    box.append(tools,list);
    const update=()=>{
      const n=selectedIndices().length;
      const locked=rows.filter(p=>p.installed).length;
      done=!available.length;
      el('Title').textContent=done?'測定値を確認':'測定項目を選択';
      count.textContent=done?(locked===rows.length?'すべて登録済み':'追加できる項目はありません'):
        n+'項目を選択'+(locked?' ・ 登録済み '+locked+'項目':'');
      all.hidden=available.length<2;
      all.textContent=n===available.length?'選択を解除':'すべて選択';
      submit.disabled=!done && (!n || n>job.free);
      submit.textContent=done?'完了':n?n+'項目を登録':'選択して登録';
      const upgrade=job.limit<window.TANOKAMI_MODEL_CATALOG.max_models_per_device;
      error(n>job.free?'登録できるのはあと'+job.free+'項目です。'+(upgrade?'枠を増やすには子機のファームを更新してください。':''):'');
    };
    list.onchange=update;
    all.onclick=()=>{
      const check=available.some(x=>!x.checked);
      available.forEach(x=>{x.checked=check;});
      update();
    };
    update();
  }
  function renderGroup() {
    const results=el('Results'),groups=new Map();
    results.setAttribute('role','group');
    el('Title').textContent='測定項目を選択';
    for(const [i,p] of job.choices.entries()) {
      if(!groups.has(p.source))groups.set(p.source,[]);
      groups.get(p.source).push({...p,i});
    }
    for(const [key,rows] of groups)if(!rows.some(p=>Number.isFinite(p.value)))groups.delete(key);
    const first=groups.values().next().value[0];
    el('Target').textContent=context.node+' ／ '+(first.method==='soil8'?'土壌計':'温湿度計');
    const times=job.choices.filter(p=>Number.isFinite(p.value)).map(p=>p.received || job.received);
    const from=Math.min(...times),to=Math.max(...times);
    const when=clock(from)+(from===to?'':'〜'+clock(to))+' 受信';
    const box=element('div','','probe-outputs');
    submit.hidden=false;submit.disabled=true;submit.textContent='選択して登録';
    if(groups.size===1) {
      el('State').textContent=source(first)+'　・　'+when;
      results.append(box);
      showMetrics(box,groups.get(first.source));
    } else {
      el('State').textContent=when+'　・　接続先を選んでください。';
      const picker=element('select','','input');
      picker.id='probeSource';picker.setAttribute('aria-label','接続先');
      picker.add(new Option('接続先を選択',''));picker.options[0].disabled=true;
      for(const [key,rows] of groups)picker.add(new Option(source(rows[0]),key));
      picker.onchange=()=>showMetrics(box,groups.get(picker.value));
      results.append(picker,box);
    }
  }
  function render(data) {
    clearTimeout(timer);
    reset();
    if(data.state==='idle')return;
    const state=el('State');
    if(data.state==='unsupported' && !data.id) {
      state.textContent='試し読みにはWi-Fi版の子機の更新が必要です。更新後、最初の受信を待ってください。';
      el('Controls').hidden=true;submit.hidden=true;return;
    }
    job=data;
    el('Controls').hidden=true;
    back.textContent='中止';submit.hidden=true;
    if (job.metric!==context.key) {
      state.textContent='この子機で別の項目を試し読み中です。前の試し読みを中止すると、今回の項目を設定できます。';
      back.textContent='前の試し読みを中止';return;
    }
    if(job.state==='waiting'||job.state==='reading') {
      state.textContent=job.state==='waiting'?'子機の次の通信を待っています。通常は5分以内に始まります。':'子機で測定しています…';
      if(job.group && job.completed)state.textContent=job.completed+' / '+job.choices.length+'項目を確認。次の通信で続きを読み取ります。';
      timer=setTimeout(()=>run('status'),job.state==='waiting'?3500:1600);
      return;
    }
    back.textContent='設定に戻る';
    if(job.state!=='ready') {
      state.textContent=job.state==='unsupported'?'Wi-Fi版の子機を更新してから、もう一度お試しください。':
        job.state==='changed'?'接続設定が変わりました。もう一度確認してください。':'値を取得できませんでした。配線や電源を確認するか、読み取り方法を手動で選んでください。';
      return;
    }
    if(job.group){renderGroup();return;}
    const choices=job.choices.map((p,i)=>({...p,i})).filter(p=>Number.isFinite(p.value));
    state.textContent=new Date(job.received).toLocaleTimeString(window.TANOKAMI_I18N?.locale || 'ja-JP')+' 受信 ・ '+(choices.length===1?'接続先と値を確認してください。':'登録するセンサーを選んでください。');
    submit.textContent='確認して登録';submit.hidden=false;submit.disabled=choices.length!==1;
    for (const p of choices) {
      const label=document.createElement('label'),radio=document.createElement('input'),desc=document.createElement('span');
      const title=document.createElement('strong'),detail=document.createElement('small'),value=document.createElement('b');
      Object.assign(radio,{name:'probeChoice',type:'radio',value:p.i,checked:choices.length===1});
      radio.onchange=()=>{submit.disabled=false;};
      title.textContent=source(p);
      detail.textContent=names[p.method]+(['u16','s16'].includes(p.method)?' · レジスタ '+p.register:'');
      value.textContent=context.format(p.value);
      desc.append(title,detail);label.append(radio,desc,value);el('Results').append(label);
    }
    if(['n','p','k','salt','ph'].includes(context.key))state.textContent+=' '+window.TanokamiSensorPicker.hint(context.key);
  }
  async function run(action) {
    if(pending || !dialog.open)return;
    const version=generation;
    const data={action,id:job?.id||'',metric:context.key};
    if(action==='start' && method.value==='auto' && grouped(context.key))data.group=true;
    if(action==='start' && method.value!=='auto') {
      data.manual={metric:context.key,method:method.value,address:Number(el('Address').value),
        register:Number(el('Register')?.value??0),gain:Number(el('Gain')?.value??1),offset:Number(el('Offset')?.value??0)};
      if(!data.manual.gain){error('倍率は0以外にしてください。');return;}
    }
    if(action==='confirm' && job?.group) {
      data.choices=selectedIndices();
      if(job.state!=='ready'||job.metric!==context.key||!data.choices.length||data.choices.length>job.free)return;
    } else if(action==='confirm') {
      const choice=el('Results').querySelector('input:checked');
      if(!choice || job?.state!=='ready' || job.metric!==context.key)return;
      data.choice=Number(choice.value);
    }
    pending=true;el('Form').inert=true;error('');
    try{
      const reply=await rpc(action==='finish'?{...data,action:'cancel'}:data);
      if(version!==generation || !dialog.open)return;
      if(action==='finish'){dialog.close();return;}
      if(action==='confirm') {
        dialog.close();context.saved(reply);return;
      }
      if(action==='cancel'){reset();method.focus();return;}
      render(reply);
    }catch(e){
      if(version!==generation)return;
      reset();error(e.message);
    }finally{
      if(version===generation){pending=false;el('Form').inert=false;}
    }
  }
  el('Form').onsubmit=e=>{e.preventDefault();if(!submit.hidden&&!submit.disabled)run(done?'finish':job?'confirm':'start');};
  back.onclick=()=>{if(job)run('cancel');else dialog.close();};
  el('Close').onclick=()=>dialog.close();
  dialog.oncancel=e=>{if(pending)e.preventDefault();};
  dialog.onclose=()=>{generation++;clearTimeout(timer);};
  function open(options) {
    generation++;context=options;pending=false;el('Form').inert=false;reset();
    el('Target').textContent=context.node+' ／ '+context.label;
    const optionsList=methods(context.key);
    method.replaceChildren();
    if(!generic(optionsList[0]))method.add(new Option('自動検出','auto'));
    for(const id of optionsList)method.add(new Option(names[id],id));
    if(context.reader)method.value=context.reader.method;
    inputs(context.reader);
    dialog.showModal();
    run('status');
  }
  return {open,describe};
})();
