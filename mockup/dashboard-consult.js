// Shared consultation for the overview and the floating assistant.
// Resolve locally before consent. Only the chosen number of days is needed for the chart.
function consultationDays(question) {
  const q=question.normalize('NFKC').toLowerCase().replace(/\s+/g,'');
  const duration=question.match(/\b(\d+)\s*(hours?|days?|weeks?|months?)\b/i);
  if(duration && Number(duration[1])>0){
    const scale={h:1/24,d:1,w:7,m:30}[duration[2][0].toLowerCase()];
    return Math.min(90,Math.ceil(Number(duration[1])*scale));
  }
  if(/season|long.term|quarter|year/i.test(q))return 90;
  if(/month|fertili[sz]|howoften|frequency/i.test(q))return 30;
  if(/lastweek|fortnight/i.test(q))return 14;
  if(/today|sudden|rightafter/i.test(q))return 1;
  if(/dryingrate|howfast/i.test(q))return 3;
  const explicit=q.match(/(?:過去|直近|ここ|この|最近|さかのぼって)?(\d+)(日間|週間?|か月|カ月|ヶ月|ヵ月|時間|日(?!おき|ごと|毎|に|前|目|後|[0-9]))/);
  if(explicit){
    const unit=explicit[2];
    const days=Number(explicit[1])*(unit==='時間'?1/24:unit.startsWith('週')?7:unit.endsWith('月')?30:1);
    if(days>0)return Math.min(90,Math.ceil(days));
  }
  if(/季節|長期|生育期間|四半期|半年|年間/.test(q))return 90;
  if(/今月|先月|月間|ひと月|肥料|施肥|追肥|頻度|周期|何日おき|何日ごと|何日に|前月|水やり.*間隔/.test(q))return 30;
  if(/乾きやす|乾きにく|乾き方が変|乾燥しやす|先週|二週間|2週/.test(q))return 14;
  if(/急変|急に|異常|今日の|一日間|水やり直後|直後の/.test(q))return 1;
  if(/乾燥速度|乾く速さ|乾き具合|三日/.test(q))return 3;
  return 7;
}
const consultationLabel=days=>days===1?'24時間':days+'日間';

window.TanokamiConsult = () => {
  if(window.fieldConsultController)return window.fieldConsultController;
  const {en, t} = window.TANOKAMI_I18N;
  const fields = {moist:'soil_moisture_pct',temp:'soil_temperature_c',ph:'soil_ph',ec:'soil_ec_us_cm',
    n:'nitrogen_est_mg_kg',p:'phosphorus_est_mg_kg',k:'potassium_est_mg_kg',salt:'salt_est_raw'};
  const bar = document.createElement('section');
  bar.className='consult-bar';
  bar.innerHTML='<span class="consult-star"></span><div><strong></strong><p></p></div>'+
    '<button type="button" class="change" aria-haspopup="dialog">条件を変更</button>'+
    '<button type="button" class="review" aria-haspopup="dialog">送信内容を確認</button>';
  document.querySelector('.bento')?.append(bar);
  const dialog=document.createElement('dialog');
  dialog.id='fieldConsult';
  dialog.setAttribute('aria-labelledby','consultTitle');
  dialog.innerHTML=`
    <header><div class="head"><div class="ai-logo" data-i="stars"></div><h2 id="consultTitle" tabindex="-1" autofocus>AIに相談</h2></div>
      <label class="saveChat"><input id="keepChat" type="checkbox">履歴に残す</label>
      <button class="quiet restart" hidden>新規</button>
      <button class="quiet conversation">相談履歴</button>
      <button class="close" aria-label="閉じる" data-i="close"></button></header>
    <p class="libraryStatus" role="status"></p>
    <section class="consultPane" hidden>
      <h3 class="paneTitle" tabindex="-1"></h3><p class="paneHint" role="status"></p>
      <div class="paneList"></div>
      <div class="foot"><button class="quiet paneReturn">相談に戻る</button><button class="primary paneAction">選択を適用</button></div>
    </section>
    <div class="split">
      <aside>
        <svg class="botanic" viewBox="0 0 140 100" fill="currentColor" aria-hidden="true"><g id="leaves"></g></svg>
        <div class="location"><i data-i="farm"></i><span></span></div>
        <div class="spread identity"><h3 class="plant"></h3><small class="received"></small></div>
        <div class="spread period">
          <button class="expander" aria-controls="measureBody" aria-expanded="true"><b id="scope"></b></button>
          <button class="quiet selectAll" aria-controls="measures">すべて選択</button>
        </div>
        <p class="selection" hidden></p>
        <div id="measureBody">
          <div class="columns" aria-hidden="true"><span>測定項目</span><span>最新値</span><span class="graphPeriod"></span><span>前日比</span></div>
          <div id="measures"></div>
          <div class="signal"><span class="resolution"></span><span class="dates"></span></div>
          <p class="quality"></p>
        </div>
      </aside>
      <article>
        <section class="content" id="ask">
          <h3>何を相談しますか？</h3>
          <p class="noSample" hidden>測定値なしで相談します。<a class="setupLink homeLink">ダッシュボードへ</a></p>
          <details class="prior" hidden><summary></summary><div></div></details>
          <div class="topics" aria-label="質問を選ぶ"></div>
          <textarea class="question" id="question" aria-label="質問" maxlength="850" placeholder="気になることを入力してください"></textarea>
          <div class="resources">
            <button class="quiet sources" aria-label="参照資料を選択"></button>
            <button class="quiet attach" title="PDF（10 MBまで）・TXT・MD・CSV、3件まで"><svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" aria-hidden="true"><path d="M20 11 11 20a6 6 0 0 1-8-8l9-9a4 4 0 0 1 6 6L9 18a2 2 0 0 1-3-3l8-8"/></svg>添付</button>
            <input type="file" id="consultFiles" accept=".pdf,.txt,.md,.csv" multiple hidden>
            <div class="fileChips"></div>
          </div>
          <div class="analysis">
            <label for="analysisPeriod">分析期間</label>
            <select id="analysisPeriod">
              <option value="auto">自動</option><option value="1">24時間</option>
              <option value="3">3日間</option><option value="7">7日間</option><option value="14">14日間</option>
              <option value="30">30日間</option><option value="90">90日間</option><option value="custom">日数を指定</option>
            </select>
            <label class="customDays" hidden><input type="number" id="analysisDays" min="1" max="90" step="1" value="7" aria-label="分析日数（1〜90日）"> 日間</label>
            <strong id="analysisLabel" aria-live="polite"></strong>
          </div>
          <details class="coverage"><summary></summary><div></div></details>
          <label class="without" hidden><input type="checkbox">測定値なしで相談する</label>
          <p class="with-icon" id="hint" aria-live="polite"></p>
          <button class="quiet refreshValues" hidden>最新値を確認</button>
          <div class="model">
            <div class="model-icon" data-i="computer"></div>
            <details><summary><small></small><span class="hardware"></span></summary><b></b></details>
            <a class="setupLink llmLink">LLM設定</a>
          </div>
          <label class="embeddingConsent" hidden><input type="checkbox"><span></span></label>
          <label class="cloud" hidden><input type="checkbox">表示された外部モデルに質問・選択データ・資料の抜粋・直近の会話を送信する</label>
          <p class="problem" role="alert"></p>
          <div class="foot"><button class="quiet weatherChoice" hidden>天気を含めて相談</button>
            <button class="primary" id="answer">この内容で相談 <i data-i="go"></i></button></div>
        </section>
        <section class="content response" id="reply" hidden>
          <p class="bubble"></p><div class="reply-head"><i data-i="stars"></i>AIの回答</div>
          <div id="advice" tabindex="-1" aria-live="polite"></div><p class="sourceRefs"></p><p class="note"></p>
          <div class="foot"><button class="quiet" id="back"><i data-i="back"></i>質問に戻る</button>
          <button class="quiet" id="finish">閉じる</button><button class="primary" id="follow">続けて質問</button></div>
        </section>
      </article>
    </div>`;
  document.body.append(dialog);
  const $=s=>dialog.querySelector(s), all=s=>Array.from(dialog.querySelectorAll(s));
  const icons={
  stars:'M10 3Q11 11 19 12Q11 13 10 21Q9 13 1 12Q9 11 10 3ZM19 2v6m-3-3h6m-3 11v6m-3-3h6',
  close:'M5 5l14 14M19 5 5 19',go:'M3 12h17m-6-6 6 6-6 6',back:'M21 12H4m6-6-6 6 6 6',
  computer:'M3 4H21V16H3ZM12 16v4m-5 0h10',lock:'M5 10h14v11H5ZM8 10V7a4 4 0 1 1 8 0v3m-4 5v2',
  farm:'M2 21h20M5 21V9l7-6 7 6v12M9 21v-6h6v6M3 10l9-8 9 8',
  chart:'M3 3v17h18M7 14l4-4 4 2 6-7',water:'M12 2Q5 11 5 15a7 7 0 0 0 14 0Q19 11 12 2ZM9 15q0 2 2 3',
  temp:'M15 13V5a3 3 0 1 0-6 0v8a5 5 0 1 0 6 0ZM12 10v8m6-12h3m-3 4h2',
  ph:'M9 3h6M10 3v7l-6 9q-1 2 2 2h12q3 0 2-2l-6-9V3M8 14h8',
  check:'M5 12l5 5L20 7M22 12a10 10 0 1 1-20 0 10 10 0 0 1 20 0'};
  function icon(name,w=17){return '<svg width="'+w+'" height="'+w+'" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="'+icons[name]+'"/></svg>'}
  all('[data-i]').forEach(el=>el.innerHTML=icon(el.dataset.i,el.matches('.ai-logo')?25:el.matches('.model-icon')?22:17));
  function palm(x,y,angle,s,alpha){
  let leaves='<path d="M0 0 Q32 -61 107 -68Q32 -59 1 3Z"/>';
  for(let i=0;i<10;i++){
   const t=i/11+.055, u=1-t, a=64*u*t+107*t*t,b=-122*u*t-68*t*t, r=(.6+.55*Math.sin(t*3.14))*(1.06-t*.55);
   leaves+='<g transform="translate('+a+' '+b+') scale('+r+') rotate('+(t*36-19)+')"><path d="M0 0Q-6 -23 12 -39Q3 -22 0 0M0 0Q25 -4 39 20Q22 5 0 0"/></g>';
  }
  return '<g opacity="'+alpha+'" transform="translate('+x+' '+y+') scale('+s+') rotate('+angle+')">'+leaves+'</g>'}
  $('#leaves').innerHTML=palm(154,97,-87,.89,.25)+palm(148,97,-51,.76,.38)+palm(155,98,-118,.74,.16);
  bar.querySelector('.consult-star').innerHTML=icon('stars',24);
  bar.querySelector('.review').insertAdjacentHTML('beforeend',icon('go'));
  const suffix=document.documentElement.dataset.theme==='dark'?'-dark.html':'.html';
  $('.llmLink').href='llm'+suffix;
  $('.homeLink').href='index'+suffix;

  const templates=[
    ['moist','water','水やり','土の乾き方を踏まえて、水やりの前に現地で確認するポイントを教えてください。'],
    ['temp','temp','温度','土壌温度はどう変わりましたか？ 栽培環境を見直すポイントを教えてください。'],
    ['ph','ph','pH','pHの推移と、土を調整する前に確認することを教えてください。'],
    ['ec','chart','EC','ECの変化をどう読み取ればよいですか？ 現地で確認することを教えてください。']
  ];
  const question=$('#question'), answer=$('#answer'), ask=$('#ask'), reply=$('#reply');
  let current, session, active='', pending=false, target;
  const library=window.TanokamiLibrary(dialog,()=>{
    $('.cloud input').checked=false;
    $('.embeddingConsent input').checked=false;
    validate();
  },()=>{
    period.value='auto';
    continueChat();
  });
  const checked=()=>all('#measures input:checked').map(input=>input.value);
  function update(node,items) {
    const available=items.filter(m=>!m.unsupported&&Number.isFinite(node?.values[m.key]));
    const defaults=available.filter(m=>['moist','temp','ph'].includes(m.key));
    const chosen=defaults.length?defaults:available.slice(0,3);
    current={node,available:[...chosen,...available.filter(item=>!chosen.includes(item))],chosen};
    const label=node?.cropLabel||node?.crop||node?.id;
    bar.querySelector('strong').textContent=label?label+t('の土壌環境について AI に相談'):'AIに相談';
    bar.querySelector('p').textContent=chosen.length?[node.id,chosen.map(m=>m.name).join('・')].join('　／　'):
      '質問や資料だけでも相談できます';
    for(const b of bar.querySelectorAll('button'))b.disabled=false;
    bar.querySelector('.change').hidden=!chosen.length;
    bar.querySelector('.review').firstChild.textContent=chosen.length?'送信内容を確認':'相談を開く';
    const fab=document.getElementById('odAssistFab');
    if(fab){
      fab.setAttribute('aria-controls','fieldConsult');
      fab.setAttribute('aria-label',fab.title='AIに相談');
      fab.setAttribute('aria-haspopup','dialog');
    }
    if(session?.general||session?.chart)return;
    if(session && (node?.id!==session.node.id || node.time!==session.node.time || node.crop!==session.node.crop ||
      node.status!==session.node.status || node.cropLabel!==session.node.cropLabel ||
      session.available.some(item=>!available.some(next=>next.key===item.key)||node.values[item.key]!==session.node.values[item.key]||node.sensorTimes?.[item.key]!==session.node.sensorTimes?.[item.key]))){
      session.changed=true;
      validate();
    }else if(session&&!session.changed){
      // The comparison can arrive after the user opens this same sample.
      for(const row of all('.reading')){
        const input=row.querySelector('input');
        const item=available.find(m=>m.key===input.value);
        row.querySelector('.delta').textContent=item.delta;
        input.setAttribute('aria-label',readingLabel(item));
      }
    }
  }
  const narrow=matchMedia('(max-width: 860px)');
  const expand=show=>{
    $('#measureBody').hidden=!show;
    $('.selection').hidden=show;
    $('.expander').setAttribute('aria-expanded',String(show));
    $('.selectAll').hidden=!show||!reply.hidden;
  };
  $('.expander').onclick=()=>expand($('#measureBody').hidden);
  narrow.addEventListener('change',()=>{if(dialog.open)expand(!narrow.matches);});
  $('.selectAll').onclick=()=>{
    const select=checked().length!==session.available.length;
    for(const box of all('#measures input'))box.checked=select;
    validate();
  };
  function validate() {
    const keys=checked();
    const refreshable=!session.general&&(session.changed||session.failed)&&current?.node?.id===session.node.id&&current.available.length>0;
    $('.refreshValues').hidden=!refreshable||pending;
    $('#scope').textContent=t(reply.hidden?'相談に使う項目':'使用した項目')+'　'+keys.length+' / '+session.available.length;
    $('.selectAll').textContent=keys.length===session.available.length?'すべて解除':'すべて選択';
    $('.selectAll').disabled=pending;
    $('.selection').textContent=session.available.filter(m=>keys.includes(m.key)).map(m=>m.name).join('・')||'未選択';
    $('.selectAll').hidden=$('#measureBody').hidden||!reply.hidden;
    const used=reply.hidden?session.available:session.available.filter(m=>keys.includes(m.key));
    const refs=used.filter(m=>m.quality.includes('EC由来')).map(m=>({n:'N',p:'P',k:'K',salt:'塩分'})[m.key]);
    $('.quality').textContent=[used.some(m=>m.key==='ph')?'pHは参考値':'',
      refs.length?refs.map(t).join(en?', ':'・')+t('はEC由来の参考値'):''].filter(Boolean).map(t).join(en?'. ':'、');
    showCoverage();
    $('.analysis').hidden=!!session.chart||!keys.length;
    library.showDestination();
    $('.without').hidden=!!session.chart||!!keys.length||session.general||!!active;
    if($('.without').hidden)$('.without input').checked=false;
    let issue=library.issue();
    if(!issue&&session.chart&&!keys.length)issue='グラフから相談する項目を選んでください。';
    if(!issue&&!$('.without').hidden&&!$('.without input').checked)issue='測定項目を選ぶか、測定値なしで相談してください。';
    if(!issue&&active&&!keys.includes(active)){
      const name=session.available.find(m=>m.key===active)?.name||'対応する項目';
      issue='「'+name+'」を選択してください。';
    }
    if(!issue&&keys.length){
      if(session.failed)issue='測定履歴を取得できません。最新値を確認してください。';
      else if(session.chart&&session.changed)issue='閉じてグラフを再読み込みしてください。';
      else if(!session.chart&&!session.days)issue='分析期間を1〜90日の整数で指定してください。';
      else if(session.changed)issue=refreshable?'測定データが更新されました。':'子機の状態が変わりました。閉じてもう一度確認してください。';
    }
    if(!issue&&!question.value.trim())issue='質問を入力してください。';
    if(en && !issue) {
      const count=keys.length+(keys.length===1?' metric':' metrics');
      $('#hint').textContent=session.chart ? t(session.period)+' · '+t(session.step)+' intervals. Sends trends for '+count+' in up to 48 intervals.'
        : keys.length ? 'Sends the latest values and trends for '+count+', node ID, crop and checks.'
        : session.general ? '' : 'No new readings will be sent.';
    } else $('#hint').textContent=issue||(session.chart?session.period+'・'+session.step+'ごと、選択した'+keys.length+'項目の推移を最大48区間に集計して送信':!keys.length?(session.general?'':'新しい測定値は送信しません。'):'最新値と推移（'+keys.length+'項目）、子機ID、作物名、判定結果を送信');
    $('#hint').classList.toggle('issue',!!issue);
    answer.disabled=!!issue||pending||(keys.length>0&&session.loading)||!target||(!target.local&&!$('.cloud input').checked);
    $('.weatherChoice').disabled=pending||session.loading||!!library.issue()||!!issue&&!session.general;
  }
  function choose(key,text) {
    active=key;
    if(text!==undefined)question.value=key?window.TANOKAMI_I18N.t(text):text;
    syncPeriod();
    all('.topics button').forEach(b=>b.setAttribute('aria-pressed',String(b.dataset.key===key)));
    validate();
  }
  function renderQuestions() {
    $('.topics').replaceChildren();
    const choices=templates.filter(([k])=>session.available.some(m=>m.key===k));
    for(const [key,name,title,text] of [...choices,['','','自由入力','']]){
      const button=document.createElement('button');
      button.dataset.key=key;
      if(name)button.innerHTML=icon(name);
      button.append(title);
      button.onclick=()=>{
        const box=all('#measures input').find(input=>input.value===key);
        if(box)box.checked=true;
        choose(key,key?text:session.draft);
        if(!key)question.focus();
      };
      $('.topics').append(button);
    }
    const first=choices.find(([key])=>checked().includes(key));
    if(session.chart){
      session.draft=window.TANOKAMI_I18N.t('この期間に目立った変化と、現地で確認したい点を教えてください。欠測や参考値も考慮してください。');
      choose('',session.draft);
    }else choose(first?.[0]||'',first?.[3]||'');
  }
  function readingLabel(item){
    return item.name+' '+item.number+' '+item.unit+' '+item.quality+(session.chart?' 有効枠数 ':' 前日比 ')+item.delta;
  }
  function renderChecks() {
    $('#measures').replaceChildren();
    for(const item of session.available){
      const row=document.createElement('label');
      row.className='reading';
      row.innerHTML='<span class="measureTitle"><input type="checkbox"></span><b class="val"></b><span class="chart"></span><span class="delta"></span>';
      const input=row.querySelector('input');
      input.value=item.key;
      input.checked=session.chosen.includes(item);
      input.setAttribute('aria-label',readingLabel(item));
      row.querySelector('.measureTitle').append(item.name);
      row.title=[item.name,item.quality,item.when].filter(Boolean).join('　');
      if(item.when){
        const time=document.createElement('small');
        time.textContent=item.when;
        row.querySelector('.measureTitle').append(time);
      }
      const unit=document.createElement('small');
      unit.textContent=item.unit;
      row.querySelector('.val').append(item.number,unit);
      row.querySelector('.delta').textContent=item.delta;
      row.querySelector('.chart').textContent='—';
      $('#measures').append(row);
    }
  }
  function spark(values,key) {
    const nums=values.filter(Number.isFinite);
    if(!nums.length)return;
    const low=Math.min(...nums),span=Math.max(0.2,Math.max(...nums)-low);
    const svg=document.createElementNS('http://www.w3.org/2000/svg','svg');
    svg.setAttribute('viewBox','0 0 104 32');
    svg.setAttribute('aria-hidden','true');
    svg.style.color=key==='temp'?'var(--slate)':key==='ph'?'var(--amber)':'var(--sage)';
    // Mark missing hours without joining the observations on either side.
    const step=98/Math.max(1,values.length-1);
    let line='',connected=false,gap=null;
    values.forEach((value,i)=>{
      const x=3+i*step;
      if(!Number.isFinite(value)){
        if(gap===null)gap=Math.max(0,x-step/2);
        connected=false;
        if(i<values.length-1)return;
      }
      if(gap!==null){
        const band=document.createElementNS(svg.namespaceURI,'rect');
        band.setAttribute('x',gap);
        band.setAttribute('width',(Number.isFinite(value)?x-step/2:104)-gap);
        band.setAttribute('height','32');
        svg.append(band);
        gap=null;
      }
      if(!Number.isFinite(value))return;
      const y=28-24*(value-low)/span;
      line+=(connected?'L':'M')+x+' '+y+'l0.01 0';
      connected=true;
    });
    const path=document.createElementNS(svg.namespaceURI,'path');
    path.setAttribute('d',line);
    svg.append(path);
    return svg;
  }
  const period=$('#analysisPeriod'), custom=$('#analysisDays');
  const date=at=>new Date(at).toLocaleString(window.TANOKAMI_I18N?.locale || 'ja-JP',{month:'numeric',day:'numeric',hour:'2-digit',minute:'2-digit',timeZone:'Asia/Tokyo'});
  function showCoverage(){
    const panel=$('.coverage'),data=session.report;
    const metrics=session.available.filter(m=>checked().includes(m.key));
    panel.hidden=!metrics.length||!data;
    if(panel.hidden)return;
    const rows=metrics.map(m=>data.series[m.key]);
    const hours=rows.map(r=>r.hours);
    const least=Math.min(...hours),most=Math.max(...hours);
    const recorded=least===most?least:least+'〜'+most;
    const valid=rows.filter(r=>r.count>0);
    const first=Math.min(...valid.map(r=>Date.parse(r.first)));
    const last=Math.max(...valid.map(r=>Date.parse(r.last)));
    const span=!valid.length?'期間内の実測なし':first===last?'実測1時点':'実測 '+date(first)+'〜'+date(last);
    $('.coverage summary').textContent=span+'　記録 '+recorded+' / '+session.days*24+'時間';
    const list=$('.coverage div');
    list.replaceChildren();
    metrics.forEach((m,i)=>{
      const record=rows[i],line=document.createElement('p');
      line.textContent=m.name+'　'+(record.count?date(record.first)+'〜'+date(record.last)+'　'+record.count+'件':'実測なし')+
        '　記録なし '+(session.days*24-record.hours)+'時間';
      list.append(line);
    });
    const note=document.createElement('p');
    note.textContent='1件以上ある時間を集計。設置前の時間も「記録なし」に含みます。';
    list.append(note);
  }
  function syncPeriod(){
    if(session.chart)return;
    if(session.general){session.days=1;return;}
    const auto=period.value==='auto',manual=period.value==='custom';
    $('.customDays').hidden=!manual;
    const days=auto?consultationDays(question.value):manual?custom.valueAsNumber:Number(period.value);
    const valid=Number.isInteger(days)&&days>=1&&days<=90;
    $('#analysisLabel').textContent=auto?consultationLabel(days):'';
    if(session.days===(valid?days:0))return;
    session.days=valid?days:0;
    session.report=null;
    session.failed=false;
    session.loading=valid;
    session.fetch?.abort();
    $('.graphPeriod').textContent=valid?consultationLabel(days):'推移';
    $('.resolution').textContent='';
    $('.dates').textContent=valid?'履歴を取得しています…':'';
    for(const chart of all('.chart')){
      chart.textContent='—';
      chart.title='';
    }
    if(valid)history(session,days);
  }
  period.onchange=()=>{
    if(period.value==='custom')custom.value=session.days||7;
    syncPeriod();
    validate();
  };
  custom.oninput=()=>{syncPeriod();validate();};
  async function history(view,days) {
    const token=view.fetch=new AbortController();
    try{
      const params=new URLSearchParams({catalog:'1',analysis_days:days,device:view.node.id});
      for(const m of view.available)params.append('metric',m.key);
      const data=await window.tanokamiRequest('GET','api/v1/history?'+params,null,15000,token.signal);
      if(view!==session||token.signal.aborted)return;
      if(data.analysis_days!==days||!view.available.every(m=>Array.isArray(data.series?.[m.key]?.values)))throw Error();
      view.report=data;
      $('.resolution').textContent=data.step_hours+'時間平均';
      $('.dates').textContent=date(data.start)+' 〜 '+date(data.end);
      all('.reading').forEach((row,i)=>{
        const key=view.available[i].key;
        const record=data.series[key],graph=spark(record.values,key);
        const chart=row.querySelector('.chart');
        chart.replaceChildren(graph||'—');
        chart.classList.toggle('noHistory',!graph);
        chart.title='記録あり '+record.hours+' / '+days*24+'時間';
      });
    }catch{
      if(view===session&&!token.signal.aborted){view.failed=true;$('.dates').textContent='履歴を取得できません';}
    }finally{
      if(view===session&&!token.signal.aborted){view.loading=false;validate();}
    }
  }
  async function destination(view) {
    $('.model details').open=false;
    $('.model small').textContent='接続先を確認中…';
    $('.model b').textContent='設定を確認中…';
    $('.hardware').hidden=true;
    $('.cloud').hidden=true;
    $('.embeddingConsent input').checked=false;
    $('.cloud input').checked=false;
    try{
      const config=await window.tanokamiRequest('GET','api/v1/llm/config?dashboard=1',null,12000);
      if(view!==session)return;
      library.documents(config.documents,config.rag?.external?config.settings?.embedding:null);
      target=config.dashboard_target;
      if(!target)throw Error();
      const provider=config.providers?.[target.provider];
      $('.model small').textContent=provider?.label||provider?.name||target.provider;
      $('.model b').textContent=target.local?target.model:target.provider;
      $('.hardware').hidden=false;
      $('.hardware').replaceChildren(target.local?'受信PC内':'外部モデル');
      if(target.local)$('.hardware').insertAdjacentHTML('afterbegin',icon('lock',15));
      else{
        $('.cloud').hidden=false;
        $('.model small').textContent=target.model+'　'+target.endpoint;
      }
      validate();
    }catch{
      if(view!==session)return;
      target=null;
      $('.model small').textContent='接続先を確認できません';
      $('.model details').open=true;
      $('.model b').textContent='LLM設定でモデルと接続先を確認してください。';
      validate();
    }
  }
  function mode(result) {
    if(result&&narrow.matches)expand(false);
    ask.hidden=result;
    reply.hidden=!result;
    for(const row of all('.reading')){
      const box=row.querySelector('input');
      box.disabled=result||pending;
      row.hidden=result&&!box.checked;
    }
    for(const b of all('.topics button,.cloud input,.embeddingConsent input,#question,#analysisPeriod,#analysisDays,.sources,.attach,.fileChips button,.restart,.conversation,#keepChat,.without input'))b.disabled=pending;
    validate();
  }
  function prepare(historyChart) {
    const general=!historyChart&&!current?.chosen.length;
    const info=historyChart||(general?{node:{id:''},chosen:[],available:[]}:current);
    session={...info,general,draft:'',controller:new AbortController()};
    dialog.classList.toggle('general',general);
    $('.noSample').hidden=!general;
    pending=false;
    target=null;
    $('.problem').textContent='';
    $('.location span').translate = !!session.chart;
    $('.location span').textContent=[session.node.bed,session.node.id].filter(Boolean).join('　/　');
    $('.plant').translate = Boolean(session.chart || !session.node.cropLabel && !session.node.crop);
    $('.plant').textContent=session.node.cropLabel||session.node.crop||'作物未設定';
    $('.plant').title=$('.plant').textContent;
    $('.received').textContent='最終受信 '+(session.node.time||'—');
    $('.received').classList.toggle('offline',session.node.status==='offline');
    if(session.node.status==='offline')$('.received').textContent='通信停止 ・ '+$('.received').textContent;
    $('.weatherChoice').hidden=!!session.chart||!window.TanokamiWeatherConsult;
    $('.columns span:nth-child(2)').textContent=session.chart?'期間平均':'最新値';
    $('.columns span:last-child').textContent=session.chart?'有効枠数':'前日比';
    renderChecks();
    if(session.chart){
      $('.location span').textContent='測定履歴　/　'+(session.node.id||'圃場全体');
      $('.plant').textContent=$('.plant').title=session.period+'の推移';
      $('.received').textContent=session.step+'ごと';
      $('.resolution').textContent='';
      $('.graphPeriod').textContent='推移';
      $('.dates').textContent=date(Date.parse(session.first))+' 〜 '+date(session.last);
      all('.reading').forEach((row,i)=>{
        const item=session.available[i];
        row.querySelector('.chart').replaceChildren(spark(item.series,item.key)||'—');
      });
    }
    renderQuestions();
    mode(false);
    destination(session);
  }
  $('.refreshValues').onclick=()=>{
    const keys=checked(), text=question.value, topic=active, draft=session.draft;
    session.fetch?.abort();
    session.controller.abort();
    prepare();
    for(const box of all('#measures input'))box.checked=keys.includes(box.value);
    session.draft=draft;
    choose(topic,text);
  };
  function open(change,historyChart) {
    if(dialog.open)return true;
    $('.without input').checked=false;
    library.reset();
    period.value='auto';
    $('.coverage').open=false;

    prepare(historyChart);
    expand(change||!narrow.matches);
    dialog.showModal();
    dialog.scrollTop=0;
    document.getElementById('odAssistFab')?.setAttribute('aria-expanded','true');
    if(change)$('#measures input')?.focus();
    return true;
  }
  window.openFieldConsult=()=>open(false);
  function continueChat(){
    $('.problem').textContent='';
    $('.cloud input').checked=false;
    $('.embeddingConsent input').checked=false;
    session.draft='';
    choose('','');
    mode(false);
    question.focus();
  }
  $('#follow').onclick=continueChat;
  answer.onclick=async()=>{
    if(answer.disabled)return;
    const view=session;
    const consultation=library.snapshot();
    const metrics=checked(), sensors=metrics.length>0;
    const payload={consultation,question:question.value.trim(),dashboard_node:sensors?view.node.id:'',dashboard_target:target,
      cloud_consent:$('.cloud input').checked,metrics,use_sensors:sensors,
      use_rag:!!(consultation.document_ids.length||consultation.attachments.length)};
    if(view.chart){
      const selected=view.available.filter(m=>metrics.includes(m.key));
      payload.history_chart={...view.chart,
        series:Object.fromEntries(selected.map(m=>[m.key,m.raw])),
        units:Object.fromEntries(selected.map(m=>[m.key,m.unit]))};
    }else if(sensors){
      payload.analysis_days=view.days;
      payload.analysis_end_ms=view.report.end_ms;
      payload.dashboard_sample={time:view.node.time,crop:view.node.cropLabel||'',
        values:Object.fromEntries(metrics.map(k=>[k,view.node.values[k]]))};
      const stamped=metrics.filter(k=>view.node.sensorTimes?.[k]);
      if(stamped.length)payload.dashboard_sample.sensor_times=Object.fromEntries(stamped.map(k=>[k,view.node.sensorTimes[k]]));
    }
    pending=true;
    mode(false);
    $('.problem').textContent='回答を待っています…';
    try{
      const data=await window.tanokamiRequest('POST','api/v1/llm/chat',payload,undefined,view.controller.signal);
      if(session!==view)return;
      if(!data.answer?.trim())throw Error('回答が空です。LLM設定を確認してください。');
      $('.bubble').textContent=payload.question;
      window.tanokamiRenderAnswer($('#advice'),data.answer,true);
      const periodLabel=!sensors?'':view.chart?view.period+'・'+view.step+'ごと':consultationLabel(view.days);
      library.add(payload.question,data.answer,data.citations,data.search_method,data.search_note,!sensors?'測定値なし':[view.node.id||(view.chart?'圃場全体':''),view.node.cropLabel,periodLabel].filter(Boolean).join(' ・ '));
      $('.note').textContent=!sensors||view.chart?periodLabel:
        periodLabel+(en?' selected · ':'を指定 ・ ')+(data.used_trends?$('.coverage summary').textContent:'比較できる履歴が不足しています。');
      pending=false;
      mode(true);
      $('#advice').focus({preventScroll:true});
      dialog.scrollTop=0;
    }catch(e){
      if(session!==view)return;
      pending=false;
      mode(false);
      if(e.status===409){view.changed=true;validate();}
      $('.problem').textContent=e.message||'受信機に接続できません。';
    }
  };
  // Windows management status may arrive after the user has opened the dialog.
  window.addEventListener('tanokami-weather-ready',()=>{
    if(dialog.open && !session?.chart && window.TanokamiWeatherConsult) $('.weatherChoice').hidden=false;
  },{once:true});
  $('.weatherChoice').onclick=()=>{
    const context={consultation:library.snapshot(),analysisDays:session.general?undefined:session.days,automatic:!session.general&&period.value==='auto',node:session.node.id,question:question.value.trim(),metrics:checked().map(k=>Object.hasOwn(fields,k)?fields[k]:'sensor:'+k)};
    window.TanokamiWeatherConsult(context);
  };
  $('#back').onclick=()=>{
    $('.problem').textContent='';
    $('.cloud input').checked=false;
    $('.embeddingConsent input').checked=false;
    mode(false);
    question.focus();
  };
  $('#finish').onclick=$('.close').onclick=()=>dialog.close();
  dialog.onclose=()=>{
    const fab=document.getElementById('odAssistFab');
    if(fab?.getAttribute('aria-controls')==='fieldConsult')fab.setAttribute('aria-expanded','false');
    session?.fetch?.abort();
    session?.controller.abort();
    pending=false;
    library.clear();
    session=null;
    target=null;
    question.value=$('#advice').textContent=$('.bubble').textContent='';
  };
  question.oninput=()=>{session.draft=question.value;choose('');};
  $('.without input').onchange=$('#measures').onchange=$('.cloud input').onchange=validate;
  bar.querySelector('.review').onclick=()=>open(false);
  bar.querySelector('.change').onclick=()=>open(true);
  return window.fieldConsultController={update,openChart:info=>open(false,info)};
};
