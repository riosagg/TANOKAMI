// Saved conversations belong to this browser and origin. Keep file contents in memory only.
window.TanokamiLibrary = (dialog, onChange, onResume) => {
  const $=s=>dialog.querySelector(s), key='tanokami.consult.v1';
  const make=(tag,text,cls)=>{
    const el=document.createElement(tag);
    el.textContent=text;
    if(cls)el.className=cls;
    return el;
  };
  const button=(label,action,cls='quiet')=>{
    const b=make('button',label,cls);
    b.type='button';
    b.onclick=action;
    return b;
  };
  const save=$('#keepChat'), previous=$('.prior'), pane=$('.consultPane'), list=$('.paneList');
  const picker=$('#consultFiles'), status=$('.libraryStatus');
  let turns=[], files=[], docs=[], mode='auto', ids=[], thread='', generation=0, reading=false;
  let returnTo, external, extraction;
  function read(){
    const data=JSON.parse(localStorage.getItem(key)||'[]');
    if(!Array.isArray(data))throw Error();
    return data.filter(t=>typeof t?.id==='string'&&Array.isArray(t.turns)&&t.turns.length&&
      t.turns.every(p=>typeof p?.question==='string'&&typeof p.answer==='string'));
  }
  function write(rows){
    localStorage.setItem(key,JSON.stringify(rows));
  }
  function persist(){
    if(!save.checked||!turns.length)return;
    try{
      const rows=read();
      thread=thread||crypto.getRandomValues(new Uint32Array(4)).join('-');
      write([{id:thread,turns,mode,ids,updatedAt:new Date().toISOString()},...rows.filter(t=>t.id!==thread)]);
      status.textContent='このブラウザーに保存しました。';
    }catch{
      save.checked=false;
      status.textContent='履歴を保存できません。このブラウザーの空き容量と保存設定を確認してください。';
    }
  }
  save.onchange=()=>{
    status.textContent=save.checked?'質問と回答をこのブラウザーに保存します。':'これまでに保存した履歴は残ります。';
    persist();
  };
  function render(){
    $('.sources').textContent='資料　'+({auto:'自動',manual:'手動 '+ids.length+'件',off:'なし'})[mode]+' ▾';
    const chips=$('.fileChips');
    chips.replaceChildren();
    for(const file of files){
      const remove=button(file.name+(file.pages?'（'+file.pages+'ページ）':'')+'　×',()=>{
        files=files.filter(f=>f!==file);
        render();
        onChange();
      });
      remove.setAttribute('aria-label',file.name+' を外す');
      chips.append(remove);
    }
    previous.hidden=!turns.length;
    previous.querySelector('summary').textContent='これまでの会話（直近'+Math.min(3,turns.length)+'往復を送信）';
    const log=previous.querySelector('div');
    log.replaceChildren();
    for(const t of turns){
      log.append(make('small',t.label||''),make('b',t.question),make('p',t.answer));
      if(t.refs)log.append(make('small',t.refs));
    }
    $('.restart').hidden=!turns.length;
  }
  function dismiss(){
    pane.hidden=true;
    $('.paneAction').onclick=null;
    $('.split').hidden=false;
    $('.conversation').hidden=false;
    $('.saveChat').hidden=false;
    $('.restart').hidden=!turns.length;
    list.replaceChildren();
    dialog.scrollTop=0;
    returnTo?.focus({preventScroll:true});
  }
  function show(title,origin){
    returnTo=origin;
    $('.split').hidden=true;
    $('.conversation').hidden=$('.saveChat').hidden=$('.restart').hidden=true;
    pane.hidden=false;
    $('.paneTitle').textContent=title;
    $('.paneAction').hidden=true;
    $('.paneHint').textContent='';
    list.replaceChildren();
    dialog.scrollTop=0;
    $('.paneTitle').focus({preventScroll:true});
  }
  $('.paneReturn').onclick=dismiss;
  dialog.addEventListener('cancel',event=>{
    if(!pane.hidden){event.preventDefault();dismiss();}
  });
  $('.sources').onclick=()=>{
    show('参照資料',$('.sources'));
    const select=make('div','','sourceTabs');
    const choices=make('div','','docChoices');
    const apply=$('.paneAction');
    const filter=document.createElement('input');
    filter.type='search';
    filter.placeholder='資料名で絞り込み';
    filter.setAttribute('aria-label',filter.placeholder);
    filter.oninput=()=>{
      for(const row of choices.querySelectorAll('label'))row.hidden=!row.textContent.toLowerCase().includes(filter.value.trim().toLowerCase());
    };
    choices.before(filter);
    list.append(select,choices);
    const selected=new Set(ids.filter(id=>docs.some(d=>d.id===id)));
    let next=mode;
    function refresh(){
      for(const b of select.children)b.setAttribute('aria-pressed',b.value===next);
      $('.paneHint').textContent=next==='auto'?'質問に関連する箇所を登録資料から探します。':
        next==='off'?'登録資料は使いません。添付したファイルは使います。':'今回使う資料を選択してください（最大4件）。';
      apply.disabled=next==='manual'&&(!selected.size||selected.size>4);
      choices.hidden=next==='off';
      filter.hidden=choices.hidden||docs.length<=5;
      apply.textContent=next==='manual'?'選択を適用（'+selected.size+' / 4）':'選択を適用';
      for(const box of choices.querySelectorAll('input')){
        box.hidden=next!=='manual';
        box.disabled=box.hidden||(!box.checked&&selected.size>=4);
      }
    }
    for(const [value,label] of [['auto','自動選択'],['manual','手動選択'],['off','使わない']]){
      const b=button(label,()=>{next=value;refresh();});
      b.value=value;
      select.append(b);
    }
    for(const doc of docs){
      const row=make('label',''),box=document.createElement('input');
      box.type='checkbox';
      box.checked=selected.has(doc.id);
      box.onchange=()=>{
        if(box.checked)selected.add(doc.id);else selected.delete(doc.id);
        refresh();
      };
      const docName=make('span',doc.name);
      docName.translate=false;
      row.append(box,docName,make('small',doc.kind||''));
      choices.append(row);
    }
    if(!docs.length)choices.append(make('p','有効な登録資料がありません。'));
    const link=make('a','登録資料を管理 ↗','setupLink');
    link.href=$('.llmLink').href+'#documents';
    link.target='_blank';
    link.rel='noopener';
    list.append(link);
    apply.hidden=false;
    apply.onclick=()=>{
      ids=next==='manual'?[...selected]:[];
      mode=next;
      render();
      dismiss();
      onChange();
    };
    refresh();
  };
  function reset(t){
    generation++;
    extraction?.abort();
    $('.attach').disabled=false;
    reading=false;
    picker.value='';
    files=[];
    turns=t?.turns||[];
    thread=t?.legacy?'':t?.id||'';
    save.checked=!!thread;
    previous.open=!!turns.length;
    mode=['manual','off','auto'].includes(t?.mode)?t.mode:'auto';
    ids=mode==='manual'&&Array.isArray(t.ids)?t.ids:[];
    status.textContent=turns.some(p=>p.attached)?'以前の添付は保存されていません。必要なファイルを再添付してください。':'';
    if(t?.legacy)status.textContent='以前の会話です。保存すると新しい履歴になります。';
    render();
    dismiss();
    if(previous.open){
      const log=previous.querySelector('div');
      log.scrollTop=log.scrollHeight;
    }
    returnTo=null;
  }
  function resume(t){
    if((files.length||turns.length&&!save.checked||$('#question').value&& !$('.topics [aria-pressed=true]:not([data-key=""])'))&&
      !confirm(window.TANOKAMI_I18N.t('保存していない会話、下書き、添付をクリアしますか？')))return;
    reset(t);
    onResume();
  }
  $('.restart').onclick=()=>resume();
  $('.conversation').onclick=()=>{
    show('相談履歴',$('.conversation'));
    const redraw=()=>{
      list.replaceChildren();
      $('.paneHint').textContent='このブラウザーに保存した会話です。再開後は画面で選んだ最新の測定値を使います。';
      let rows;
      try{rows=read();}catch{$('.paneHint').textContent='保存された履歴を読み込めません。';return;}
      rows.push(...(window.tanokamiLegacyChats?.()||[]));
      if(!rows.length)list.append(make('p','保存された会話はありません。'));
      for(const t of rows){
        const row=make('div','','chatRow');
        const last=t.turns.at(-1);
        const open=button('',()=>resume(t));
        open.append(make('b',t.turns[0].question),make('small',[t.legacy?'以前の会話':last.label,new Date(t.updatedAt).toLocaleString(window.TANOKAMI_I18N?.locale || 'ja-JP'),t.turns.length+'往復'].filter(Boolean).join('　')));
        const del=button('削除',()=>{
          if(!confirm(window.TANOKAMI_I18N.t('この会話の保存履歴を削除しますか？')))return;
          try{
            if(t.legacy)window.tanokamiDeleteLegacy(t.id);
            else write(read().filter(x=>x.id!==t.id));
            if(t.id===thread){save.checked=false;thread='';status.textContent='保存履歴を削除しました。';}
            redraw();
          }catch{$('.paneHint').textContent='履歴を削除できませんでした。';}
        },'removeChat');
        row.append(open,del);
        list.append(row);
      }
    };
    redraw();
  };
  $('.attach').onclick=()=>picker.click();
  picker.onchange=async()=>{
    const batch=[...picker.files], token=generation;
    picker.value='';
    if(!batch.length||reading)return;
    reading=true;
    const controller=extraction=new AbortController();
    $('.attach').disabled=true;
    status.textContent='読み込み中…';
    onChange();
    try{
      if(files.length+batch.length>3)throw Error('添付は3件までです。');
      const added=[];
      let plain=files.filter(f=>!f.pages).reduce((n,f)=>n+f.size,0);
      let total=files.reduce((n,f)=>n+f.size,0);
      for(const f of batch){
        controller.signal.throwIfAborted();
        let data;
        if(/\.pdf$/i.test(f.name)){
          const {extractPDF}=await import('./pdf-text.js');
          data=await extractPDF(f,controller.signal,(n,count)=>{
            if(token===generation)status.textContent='PDFを読み込み中　'+n+' / '+count+'ページ';
          });
        }else{
          plain+=f.size;
          if(!/\.(txt|md|csv)$/i.test(f.name)||plain>262144)throw Error('PDF、またはUTF-8のTXT・MD・CSV（テキスト合計256 KiB以内）を選んでください。');
          let text;
          try{text=new TextDecoder('utf-8',{fatal:true}).decode(await f.arrayBuffer());}catch{}
          if(!text?.trim()||text.includes('\0'))throw Error('UTF-8のテキストを選んでください。');
          data={text,size:f.size};
        }
        total+=data.size;
        if(total>1048576)throw Error('添付の本文が合計1 MiBを超えています。必要なページに分けてください。');
        added.push({name:f.name,...data});
      }
      if(token!==generation)return;
      files.push(...added);
      const blank=added.reduce((n,f)=>n+(f.blank||0),0);
      status.textContent='添付はこの会話だけで使います。'+(blank?'文字のない'+blank+'ページは検索対象外です。':'');
      render();
    }catch(err){
      if(token===generation)status.textContent='添付できません。'+err.message;
    }finally{
      if(token===generation){reading=false;$('.attach').disabled=false;onChange();}
    }
  };
  return {
    reset,
    clear(){docs=[];external=null;$('.embeddingConsent span').textContent='';returnTo=null;reset();$('.sourceRefs').textContent='';},
    showDestination(){
      const shown=external&&(files.length||(mode==='manual'?ids.length:mode==='auto'&&docs.length));
      $('.embeddingConsent').hidden=!shown;
      $('.embeddingConsent span').textContent=shown?'質問と添付本文を '+external.endpoint+' の '+external.model+' に送り、ベクトル検索も使う':'';
    },
    documents(data,embed){external=embed;docs=(data||[]).filter(d=>d.enabled&&d.chunk_count>0);},
    issue(){
      if(reading)return '添付ファイルを読み込んでいます。';
      if(mode==='manual'&&(!ids.length||ids.some(id=>!docs.some(d=>d.id===id))))return '使用できない資料があります。参照資料を選び直してください。';
      if(mode==='auto'&&docs.length>500)return '資料が500件を超えています。手動で選んでください。';
      return '';
    },
    snapshot(){
      const consent=external&&!$('.embeddingConsent').hidden&&$('.embeddingConsent input').checked;
      return {...(consent?{embedding_target:external,embedding_consent:true}:{}),mode,document_ids:mode==='auto'?docs.map(d=>d.id):ids,
        attachments:files.map(({name,text,pages})=>({name,text,pages})),
        turns:turns.slice(-3).map(t=>({question:Array.from(t.question).slice(0,1000).join(''),answer:Array.from(t.answer).slice(0,2000).join('')}))};
    },
    add(question,answer,refs,method,note,label){
      const sources=(Array.isArray(refs)?refs:[]).map((r,i)=>'['+(i+1)+'] '+r.document_name+(r.page?'（'+r.page+'ページ）':'（抜粋 '+r.chunk+'）')).join('　');
      const lookup=method==='hybrid'?'キーワード＋ベクトル検索':method==='keyword'?'キーワード検索':'';
      const detail=sources?'AIに渡した資料　'+sources:mode==='auto'&&docs.length?'関連する登録資料は見つかりませんでした。':'';
      $('.sourceRefs').textContent=[lookup,detail,note].filter(Boolean).join(' ・ ');
      turns.push({question,answer,refs:sources,label,attached:files.length>0});
      previous.open=false;
      render();
      persist();
    }
  };
};
