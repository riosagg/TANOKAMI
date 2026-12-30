// Windows-only dashboard extensions. All dynamic labels are inserted as text.
window.tanokamiWeatherTools = ({call,configure,dark,names,time,openCredit,regionalCredit,panel,brief}) => {
  const $ = (q,root=document) => root.querySelector(q);
  const el = (tag,cls,text) => {
    const e=document.createElement(tag);
    if(cls) e.className=cls;
    if(text!=null) e.textContent=text;
    return e;
  };
  const button = (text,fn,cls='') => {
    const b=el('button',cls,text);
    b.type='button';
    b.onclick=fn;
    return b;
  };
  const date = at => new Date(at).toLocaleDateString(window.TANOKAMI_I18N?.locale || 'ja-JP',{timeZone:'Asia/Tokyo',month:'numeric',day:'numeric'});
  const fmt = (v,u='') => Number.isFinite(v) ? Number(v.toFixed(1)) + u : '—';
  const skin = 'wx-ui' + (dark?' wx-dark':'');
  const warn = '気象情報は参考値で、地点や時刻により誤差があります。安全に関わる判断にはこの情報だけを使わず、気象庁など公的機関の情報を確認してください。';
  const source = (host,id) => {
    const credit=el('small','wx-credit');
    credit.innerHTML=id==='weatherapi'?regionalCredit:openCredit;
    host.append(credit);
    if(id==='weatherapi') host.append(el('small','wx-warning',warn));
  };
  const soilFields = {
    soil_moisture_pct:['土壌水分','%'], soil_temperature_c:['地温','℃'],soil_ph:['pH（参考）',''],
    soil_ec_us_cm:['EC','µS/cm'],nitrogen_est_mg_kg:['窒素（参考）','mg/kg'],phosphorus_est_mg_kg:['リン（参考）','mg/kg'],
    potassium_est_mg_kg:['カリウム（参考）','mg/kg'],salt_est_raw:['塩分（参考）','']
  };
  const weather={temperature_c:'気温',humidity_pct:'湿度',wind_ms:'風速',precipitation_mm:'降水量',probability_pct:'確率'};
  const api = async path => {
    const r=await fetch('api/v1/'+path,{cache:'no-store',mode:'same-origin',redirect:'error',signal:AbortSignal.timeout(15000)});
    if(!r.ok) throw Error('子機のデータを取得できません。');
    return r.json();
  };
  const timeline = (version,period) => period==='forecast' ?
    call('forecast',{version,consent:true,hours:24}) : call('history',{version,consent:true,period});
  let modal,sequence=0,expires,rendered='',page=0,forecastVersion;
  const strip=el('section',skin);
  strip.id='wxForecast';
  strip.hidden=true;
  panel?.after(strip);
  const reset=()=>{
    sequence++;
    clearTimeout(expires);
    modal?.close();
    strip.replaceChildren();
    strip.hidden=true;
    rendered='';
    page=0;
  };
  function forecast(data) {
    const id=++sequence;
    const show=data.provider && data.state!=='off';
    if(data.version!==forecastVersion||!show){strip.replaceChildren();rendered='';page=0;}
    forecastVersion=data.version;
    strip.hidden=!show;
    if (!show) return;
    if(!data.forecast_enabled){
      strip.replaceChildren(button('時間別予報を表示',()=>configure('forecast')));
      if(data.provider==='weatherapi')strip.append(el('small','wx-warning',warn));
      return;
    }
    if(!rendered) strip.replaceChildren(el('span','wx-muted','時間別予報を確認しています…'));
    timeline(data.version,'forecast').then(d=>{
      if(id!==sequence||d.version!==data.version)return;
      brief?.(data,d);
      const key=[d.version,d.fetched_at,d.start_at,d.state].join('/');
      if(key===rendered)return;
      rendered=key;
      strip.replaceChildren();
      const head=el('div','wx-line');
      head.append(el('h3','','時間別予報'));
      if(d.total_mm!=null) head.append(el('span','wx-total','24時間の予想降水量  '+fmt(d.total_mm,' mm')));
      strip.append(head);
      if(d.count){
        const grid=el('div','wx-hours');
        d.points.forEach(p=>{
          const cell=el('div','wx-hour');
          const title=date(p.start_at)+'  '+time(p.start_at)+'〜'+time(p.end_at);
          cell.append(el('small','',title),el('div','wx-figure',fmt(p.temperature_c,' ℃')),
            el('span','',names[p.condition]||'—'),
            el('span','wx-rain',(d.probability_kind==='rain'?'降雨 ':'降水 ')+fmt(p.probability_pct,'%')+
              (d.provider==='open-meteo'?'  ·  '+fmt(p.precipitation_mm,' mm'):'')),
            el('small','', '風 '+fmt(p.wind_ms,' m/s')+'　湿度 '+fmt(p.humidity_pct,'%')));
          grid.append(cell);
        });
        const periods=el('div','wx-periods');
        periods.setAttribute('role','group');
        periods.setAttribute('aria-label','予報の時間帯（日本時間）');
        const select=index=>{
          page=index;
          Array.from(periods.children).forEach((b,i)=>b.setAttribute('aria-pressed',String(i===index)));
          Array.from(grid.children).forEach((cell,i)=>cell.hidden=Math.floor(i/6)!==index);
        };
        for(let i=0;i<d.points.length;i+=6){
          const from=d.points[i].start_at, to=d.points[Math.min(i+5,d.points.length-1)].end_at;
          const label=(date(from)!==date(d.points[0].start_at)?'翌 ':'')+
            Number(time(from).split(':')[0])+'〜'+(Number(time(to).split(':')[0])||24)+'時';
          periods.append(button(label,()=>select(i/6)));
        }
        select(Math.max(0,Math.min(page,periods.childElementCount-1)));
        head.append(periods);
        strip.append(grid);
      }
      strip.append(el('small','wx-muted',[d.reason,d.count+'/24時間',d.fetched_at&&date(d.fetched_at)+' '+time(d.fetched_at)+' 取得（日本時間）'].filter(Boolean).join('　')));
      source(strip,d.provider);
      clearTimeout(expires);
      if(d.expires_at) expires=setTimeout(()=>{strip.replaceChildren();strip.hidden=true;rendered='';},Math.max(0,Date.parse(d.expires_at)-Date.now()));
    }).catch(e=>{
      if(id!==sequence)return;
      rendered='';
      strip.replaceChildren(el('span','wx-muted','予報を取得できません。'+(e instanceof TypeError?'受信機を確認してください。':e.message)));
      source(strip,data.provider);
    });
  }
  async function open(kind, seed) {
    if(modal?.open)return;
    const dialog=el('dialog',skin);
    modal=dialog;
    dialog.id='wxWorkspace';
    dialog.setAttribute('aria-labelledby','wxHeading');
    const head=el('header','wx-line'),heading=el('h2','',kind==='history'?'過去の天気と比較':'天気を含めて相談');
    heading.id='wxHeading';
    const close=button('閉じる',()=>dialog.close());
    head.append(heading,close);
    const body=el('div','wx-body'),msg=el('p','wx-muted','設定を確認しています…');
    msg.setAttribute('role','status');
    const controls=el('footer','wx-line');
    dialog.append(head,body,msg,controls);
    const abort=new AbortController();
    let token,timer,working=false;
    function discard(){
      clearTimeout(timer);
      if(token) call('discard',{preview_id:token}).catch(()=>{});
      token=null;
    }
    dialog.onclose=()=>{abort.abort();discard();dialog.replaceChildren();dialog.remove();};
    document.body.append(dialog);
    dialog.showModal();
    const notice=(text,error=false)=>{msg.textContent=text;msg.classList.toggle('wx-failure',error);};
    const perform=async (label,job)=>{
      if(working||!dialog.open)return;
      working=true;
      body.inert=controls.inert=true;
      notice(label);
      try{await job();}
      catch(e){notice(e instanceof TypeError?'受信機への接続を確認してください。':e.message,true);}
      finally{working=false;body.inert=controls.inert=false;}
    };
    const expire=(at,fn)=>{
      clearTimeout(timer);
      timer=setTimeout(fn,Math.max(0,Date.parse(at)-Date.now()));
    };
    const settings=feature=>{dialog.close();configure(feature);};
    const select=(parent,label,options,initial)=>{
      const wrap=el('label','wx-select',label);
      const sel=el('select');
      for(const [key,name] of Object.entries(options))sel.add(new Option(name,key));
      if(initial&&options[initial])sel.value=initial;
      wrap.append(sel);parent.append(wrap);return sel;
    };
    const check=(parent,label,checked=false)=>{
      const wrap=el('label','wx-check'),input=el('input');
      input.type='checkbox';input.checked=checked;
      wrap.append(input,el('span','',label));parent.append(wrap);return input;
    };
    const options=(parent,title,items,defaults)=>{
      const group=el('fieldset','wx-options');
      group.append(el('legend','',title));parent.append(group);
      const inputs=Object.entries(items).map(([key,label])=>[key,check(group,label,defaults.includes(key))]);
      return ()=>inputs.filter(([,input])=>input.checked).map(([k])=>k);
    };
    await perform('設定を確認しています…',async()=>{
      const st=await call('status');
      if(!dialog.open)return;
      dialog.dataset.version=String(st.version);
      const caps=st.capabilities?.[st.provider];
      if(!caps||st.paused||(kind==='history'&&!st.history_enabled)){
        notice(!caps?'天気を表示する地点と提供元を設定してください。':st.paused?'天気の設定を確認してください。':'天気の設定で「過去の天気と比較」を有効にしてください。');
        controls.append(button('天気の設定',()=>settings(kind),'wx-main'));
        return;
      }
      const {nodes,measurements=[]}=await api('nodes?catalog=1');
      const sensors={...soilFields};
      for(const m of measurements)if(m.key.startsWith('sensor:'))sensors[m.key]=[m.name,m.unit];
      if(!dialog.open)return;
      if(!nodes?.length){notice('子機を登録してから利用できます。');return;}
      const place=el('div','wx-place-line',st.label+'　·　'+(st.provider==='open-meteo'?'Open-Meteo':'WeatherAPI.com'));
      const form=el('div','wx-fields');
      body.append(place,form);
      const row=el('div','wx-controls');form.append(row);
      if(seed?.node && !nodes.some(n=>n.display_id===seed.node))throw Error('選んだ子機が見つかりません。');
      const node=select(row,'子機',Object.fromEntries(nodes.map(n=>[n.display_id,[n.display_id,n.crop_label].filter(Boolean).join('　')])), seed?.node || $('#chartNode')?.value);
      const available=()=>{
        const current=nodes.find(n=>n.display_id===node.value);
        const parts=current?.sensors||[];
        const installed=new Set(parts.map(p=>p.type));
        const keys={soil_moisture_pct:'moist',soil_temperature_c:'temp',soil_ph:'ph',soil_ec_us_cm:'ec',
          nitrogen_est_mg_kg:'n',phosphorus_est_mg_kg:'p',potassium_est_mg_kg:'k',salt_est_raw:'salt'};
        const selective=parts.some(p=>p.reader?.method==='soil8') ||
          ['moist','temp','ph','ec','n','p','k'].every(k=>installed.has(k));
        return Object.keys(sensors).filter(k=>Number.isFinite(current?.values?.[k]) && (!selective||installed.has(keys[k]??k.slice(7))));
      };
      if(kind==='history'){
        const metric=select(row,'測定項目',Object.fromEntries(Object.entries(sensors).map(([k,v])=>[k,v[0]])));
        const period=select(row,'期間',{'24h':'過去24時間','7d':'過去7日間'});
        const step=select(row,'表示間隔',{5:'5分',15:'15分',60:'1時間'},15);
        const plot=el('div','wx-plot');
        body.append(plot);
        const draw=()=>perform('測定値と天気を取得しています…',async()=>{
          plot.replaceChildren();
          const hours=period.value==='7d'?168:24;
          const [d,history]=await Promise.all([timeline(st.version,period.value),
            api('history?catalog=1&hours='+(hours+1)+'&interval='+step.value+'&device='+encodeURIComponent(node.value))]);
          if(!dialog.open)return;
          if(!d.count){source(plot,st.provider);throw Error(d.reason||'この期間の天気を取得できません。');}
          const title=d.kind==='past_model'?'過去のモデル推定':'地域の履歴';
          notice('');
          plot.append(el('strong','',title+'　'+d.count+' / '+hours+'時間'),
            el('small','wx-muted',date(d.start_at)+' '+time(d.start_at)+' 〜 '+date(d.end_at)+' '+time(d.end_at)+'（日本時間） '+(d.reason||'')));
          chart(plot,d,history.points,metric.value,+step.value,sensors,fmt,date,time);
          source(plot,d.provider);
          if (dialog.scrollHeight>dialog.clientHeight) dialog.scrollTop=plot.offsetTop-head.offsetHeight-10;
          expire(d.expires_at,()=>{plot.replaceChildren();notice('期限が切れました。もう一度取得してください。');});
        });
        row.onchange=()=>{plot.replaceChildren();notice('表示する条件を確認して、もう一度取得してください。');};
        notice('この地点の概略位置を提供元に送り、設置日以降の天気を取得します。最大'+caps.history_days+'日分。');
        controls.append(button('地点の設定',()=>settings('history')),button('過去の天気を重ねる',draw,'wx-main'));
        return;
      }
      const target=st.target;
      if(!target||(!target.local&&!caps.cloud_ai)){
        notice(target?'この提供元はローカルモデルのみ利用できます。LLM設定を確認してください。':'LLM設定で接続先とモデルを確認してください。');
        return;
      }
      const env=select(row,'栽培環境',{unknown:'不明',field:'露地',house:'ハウス',indoor:'室内'});
      const question=el('textarea');
      question.placeholder='例　今日はいつ土の乾き具合を確認すればいい？';
      question.setAttribute('aria-label','今回の質問');
      question.value=seed?.question||$('#odAssistInput')?.value||'';
      question.maxLength=850;
      form.append(question);
      const settingsGroup=el('details','wx-options-group'),summary=el('summary');
      const sensorFields=el('div');
      settingsGroup.append(summary,sensorFields);
      form.append(settingsGroup);
      let metrics;
      const changeNode=()=>{
        sensorFields.replaceChildren();
        const keys=available();
        if(!keys.length)sensorFields.append(el('p','wx-note','この子機に相談できる測定値がありません。'));
        metrics=options(sensorFields,'測定項目',Object.fromEntries(keys.map(k=>[k,sensors[k][0]])),seed && node.value===seed.node ? seed.metrics : keys.slice(0,2));
      };
      node.onchange=()=>{changeNode();summarize();};
      changeNode();
      const periods={current:'現在','24h':'過去24時間','7d':'過去7日間',forecast:'今後24時間'};
      const range=el('div','wx-controls');settingsGroup.append(range);
      const past=select(range,seed?.analysisDays?'過去の天気':'過去の天気と測定履歴',st.history_enabled?{none:'含めない','24h':'24時間','7d':'7日間'}:{none:'天気の設定で有効にできます'});
      past.disabled=!st.history_enabled;
      const chosenNow=options(range,'天気の期間',st.forecast_enabled?{current:'現在',forecast:'今後24時間'}:{current:'現在'},['current']);
      const chosen=()=>[...chosenNow(),...(past.value==='none'?[]:[past.value])];
      const items={...weather};
      if(!caps.hourly_rain)delete items.precipitation_mm;
      if(!st.forecast_enabled)delete items.probability_pct;
      else items.probability_pct=st.provider==='weatherapi'?'降雨確率':'降水確率';
      const chosenWeather=options(settingsGroup,'気象項目',items,['temperature_c','humidity_pct']);
      const sensorDays=()=>seed?.automatic?consultationDays(question.value):seed?.analysisDays;
      question.oninput=summarize;
      function summarize(){
        const duration=sensorDays();
        summary.textContent='測定 '+metrics().length+'項目'+(duration?'（'+consultationLabel(duration)+'）':'')+' ・ 天気 '+chosenWeather().length+'項目　'+
          (chosen().map(k=>periods[k]).join(' / ')||'期間未選択');
      }
      settingsGroup.onchange=summarize;
      summarize();
      const destination=(target.local?'受信PC内':'外部モデル')+'　'+target.model+(target.local?'':'　'+target.endpoint);
      form.append(el('p','wx-note','一時相談 · 履歴に残りません。質問に書いた内容も送信されます。'),el('strong','wx-target',destination));
      const cloud=target.local?null:check(form,'外部モデルの送信先とデータ保持条件を確認しました');
      const consent=check(form,'この子機の地点を確認し、概略位置を天気の提供元へ送って取得する');
      const review=el('div','wx-review');
      body.append(review);
      function edit(){
        discard();
        review.replaceChildren();form.hidden=false;
        controls.replaceChildren(button('天気の設定',()=>settings('')),button('送信内容を確認',prepare,'wx-main'));
        notice('');
      }
      function prepare(){
        perform('天気と測定値を確認しています…',async()=>{
          const selection=chosen(),fields=chosenWeather(),measures=metrics();
          if(!question.value.trim()||!selection.length||!fields.length||!measures.length)throw Error('質問、測定項目、天気の期間と気象項目を指定してください。');
          if(fields.includes('probability_pct')&&!selection.includes('forecast'))throw Error('確率を見るには「今後24時間」を選んでください。');
          if(!consent.checked||cloud&&!cloud.checked)throw Error('送信先と地点を確認してチェックしてください。');
          for(const period of selection){
            if(!dialog.open)return;
            const d=period==='current'?await call('current'):await timeline(st.version,period);
            if(!['fresh','partial'].includes(d.state)||d.version!==st.version)throw Error(periods[period]+'の新しい天気がありません。期間を外すか、再取得してください。');
          }
          if(!dialog.open)return;
          const p=await call('preview',{consultation:seed?.consultation,analysis_days:sensorDays(),version:st.version,node:node.value,metrics:measures,weather_metrics:fields,
            environment:env.value,periods:selection,question:question.value.trim(),consent:true,cloud_consent:!!cloud?.checked});
          token=p.preview_id;
          if(!dialog.open){discard();return;}
          if(p.target.endpoint!==target.endpoint||p.target.model!==target.model||p.target.provider!==target.provider){
            discard();throw Error('LLM設定が変わりました。相談画面を開き直してください。');
          }
          form.hidden=true;
          const instructions=el('details');
          const original=el('p','',p.system);
          original.translate=false;
          instructions.append(el('summary','','モデルへの指示'),original);
          const data=el('details');
          data.append(el('summary','',seed?.consultation?'送信するデータと資料':'送信する測定値と天気'),el('pre','',p.content));
          if(target.local)instructions.append(el('p','wx-muted',target.endpoint));
          review.append(el('strong','wx-question',question.value.trim()),
            el('p','wx-muted',node.selectedOptions[0].textContent+' ・ '+env.selectedOptions[0].textContent),
            el('p','',summary.textContent),el('strong','wx-target',destination),data,instructions);
          source(review,p.source);
          const send=button('この内容で相談',()=>perform('回答を待っています…',async()=>{
            clearTimeout(timer);
            const once=token;token=null;
            controls.replaceChildren();
            expire(p.retain_until,()=>dialog.close());
            try{
              const res=await fetch('api/v1/llm/chat',{method:'POST',mode:'same-origin',cache:'no-store',redirect:'error',
                headers:{'Content-Type':'application/json','X-Tanokami-UI':'1','X-Tanokami-Language':document.documentElement.lang},signal:abort.signal,
                body:JSON.stringify({weather_preview_id:once,weather_consent:true})});
              const result=await res.json();
              if(!res.ok||!result.used_weather)throw Error(typeof result.detail==='string'?result.detail:'回答を取得できません。');
              if(!dialog.open)return;
              review.replaceChildren(el('strong','wx-question',question.value),el('div','wx-answer',result.answer),
                el('p','wx-muted',result.weather_periods.map(k=>periods[k]).join(' · ')));
              window.tanokamiRenderAnswer(review.querySelector('.wx-answer'),result.answer);
              source(review,result.weather_provider);
              notice('この相談は閉じると消えます。');
              dialog.scrollTop=0;
            }catch(e){review.replaceChildren();controls.append(button('入力に戻る',edit));throw e;}
          }),'wx-main');
          controls.replaceChildren(button('修正する',edit),send);
          expire(p.expires_at,()=>{edit();notice('確認期限が切れました。再度内容を確認してください。',true);});
          notice('確認期限 '+time(p.expires_at)+'（日本時間）');
          dialog.scrollTop=0;
        });
      }
      edit();
    });
  }
  const compare=$('#wxCompare');
  if(compare){compare.hidden=false;compare.onclick=()=>open('history');}
  if(panel||document.getElementById('odAssistFab')){
    window.TanokamiWeatherConsult=seed=>open('chat',seed);
    window.dispatchEvent(new Event('tanokami-weather-ready'));
  }
  const compose=$('#odAssistForm');
  if(compose){
    const b=button('天気を含めて相談',()=>open('chat'),'wx-consult');
    b.setAttribute('aria-haspopup','dialog');compose.prepend(b);
  }
  document.addEventListener('visibilitychange',async()=>{
    const current=modal;
    if(document.hidden||!current?.open)return;
    try{
      const st=await call('status');
      if(st.paused||current.dataset.version!==String(st.version))current.close();
    }catch{current.close();}
  });
  return {forecast,reset};

  function chart(host,d,history,key,step,metrics,fmt,date,time){
    const canvas=el('canvas');
    const output=el('output','wx-readout');
    const slider=el('input');
    slider.type='range';slider.min='0';slider.step='1';slider.setAttribute('aria-label','比較する時刻');
    const start=Date.parse(d.start_at),end=Date.parse(d.end_at),ms=step*60000;
    const n=(end-start)/ms;
    slider.max=String(n-1);slider.value=String(n-1);
    const sensor=Array(n).fill(null);
    for(const p of history){
      const at=(Date.parse(p.ts)-start)/ms;
      if(Number.isInteger(at)&&at>=0&&at<n&&Number.isFinite(p[key]))sensor[at]=p[key];
    }
    const [name,unit]=metrics[key];
    const rain=d.provider==='open-meteo';
    const series=[
      [name,sensor,unit,'#328861'],
      ['屋外気温',d.points.map(p=>p.temperature_c),'℃','#b17831']
    ];
    if(rain)series.push(['降水量',d.points.map(p=>p.precipitation_mm),'mm','#4682b7']);
    const labels=series.map(s=>s[0]).join('・');
    canvas.setAttribute('role','img');canvas.setAttribute('aria-label',labels+'の比較。下のスライダーで時刻別に確認できます。');
    host.append(output,canvas,slider);
    if(!rain)host.append(el('small','wx-muted','この提供元の降水量は積算期間が不明のため非表示です。'));
    const left=55,right=12;
    const draw=()=>{
      if(!canvas.isConnected)return;
      const i=+slider.value,at=start+i*ms;
      const w=canvas.clientWidth,h=series.length*100+30;
      if(w<100)return;
      const ratio=window.devicePixelRatio||1;
      canvas.width=w*ratio;canvas.height=h*ratio;canvas.style.height=h+'px';
      const ctx=canvas.getContext('2d');
      ctx.scale(ratio,ratio);
      const width=w-left-right;
      const color=getComputedStyle(host).color;
      const x=t=>left+width*t;
      ctx.font='11px system-ui';
      const str=[date(at)+' '+time(at)];
      series.forEach(([label,data,unit,tint],index)=>{
        const bar=index===2;
        const vals=data.filter(Number.isFinite);
        const top=index*100+25;
        const lo=bar||!vals.length?0:Math.min(...vals);
        const hi=vals.length?Math.max(...vals):1;
        const y=v=>top+(hi===lo?(bar?70:35):70*(hi-v)/(hi-lo));
        const j=Math.floor(i*data.length/n);
        str.push(label+' '+fmt(data[j],unit));
        ctx.fillStyle=color;ctx.textAlign='left';ctx.fillText(window.TANOKAMI_I18N.t(label)+'  '+unit+'  '+window.TANOKAMI_I18N.t(index?'1時間':step+'分'),0,top-9);
        ctx.textAlign='right';
        if(!vals.length)ctx.fillText(window.TANOKAMI_I18N.t('欠測'),w-right,top-9);
        else {
          ctx.fillText(fmt(hi),left-7,top+4);
          if(hi!==lo)ctx.fillText(fmt(lo),left-7,top+70);
        }
        ctx.strokeStyle=color;ctx.globalAlpha=.14;
        ctx.strokeRect(left,top,width,70);
        ctx.globalAlpha=1;ctx.fillStyle=ctx.strokeStyle=tint;ctx.lineWidth=1.8;
        ctx.beginPath();
        data.forEach((v,k)=>{
          const a=x(k/data.length);
          if(!Number.isFinite(v)){
            ctx.globalAlpha=.09;ctx.fillRect(a,top,width/data.length,70);ctx.globalAlpha=1;return;
          }
          if(bar)ctx.fillRect(a,y(v),Math.max(.5,width/data.length-1),top+70-y(v));
          else if(Number.isFinite(data[k-1]))ctx.lineTo(a,y(v));
          else{ctx.moveTo(a,y(v));ctx.fillRect(a-1,y(v)-1,2,2);}
        });
        ctx.stroke();
        if(Number.isFinite(data[j])){ctx.beginPath();ctx.arc(x(j/data.length),y(data[j]),3,0,Math.PI*2);ctx.fill();}
      });
      ctx.fillStyle=color;ctx.globalAlpha=.55;
      ctx.fillRect(x(i/n),22,1,h-52);
      ctx.globalAlpha=1;
      for(const k of [0,.5,1]){
        ctx.textAlign=k===0?'left':k===1?'right':'center';
        const t=start+(end-start)*k;
        ctx.fillText(date(t)+' '+time(t),x(k),h-8);
      }
      output.textContent=str.join('　');
    };
    canvas.onpointermove=canvas.onpointerdown=e=>{
      slider.value=String(Math.floor(n*(e.offsetX-left)/(canvas.clientWidth-left-right)));draw();
    };
    slider.oninput=draw;
    const resize=new ResizeObserver(draw);
    resize.observe(canvas);
    host.closest('dialog').addEventListener('close',()=>resize.disconnect(),{once:true});
    draw();
  }
};
