(function () {
  if (window.TANOKAMI_LOAD_FAILED) return;
  var $ = function (id) { return document.getElementById(id); };
  var STORAGE_KEY = 'tanokami.llm.v1';
  var liveApi = window.TANOKAMI_LLM_LIVE ? window.TANOKAMI_LLM_API : null;
  if (location.protocol !== 'file:' && !liveApi) return window.tanokamiReceiverError();
  var stamp = liveApi ? '' : '06:02:18';

  var providers = {
    openai: { mode: 'cloud', label: 'OpenAI', endpoint: 'https://api.openai.com/v1', models: ['gpt-5.1', 'gpt-5-mini', 'gpt-4.1', 'gpt-4o-mini'], auth: true },
    anthropic: { mode: 'cloud', label: 'Anthropic', endpoint: 'https://api.anthropic.com/v1', models: ['claude-sonnet-4-5', 'claude-haiku-4-5'], auth: true },
    google: { mode: 'cloud', label: 'Google Gemini', endpoint: 'https://generativelanguage.googleapis.com/v1beta/openai', models: ['gemini-2.5-pro', 'gemini-2.5-flash'], auth: true },
    azure: { mode: 'cloud', label: 'Azure OpenAI', endpoint: 'https://your-resource.openai.azure.com/openai/deployments/your-deployment', models: ['gpt-5.1', 'gpt-4.1'], auth: true },
    ollama: { mode: 'local', label: 'Ollama', endpoint: 'http://localhost:11434/v1', models: ['llama3.3:70b', 'qwen2.5:32b', 'mistral-small3.1'], auth: false },
    lmstudio: { mode: 'local', label: 'LM Studio', endpoint: 'http://127.0.0.1:1234/v1', models: ['ternary-bonsai-2.5-27b', 'lfm2.5-24b-a2b', 'd1-3b'], auth: false },
    vllm: { mode: 'local', label: 'vLLM', endpoint: 'http://localhost:8000/v1', models: ['Qwen2.5-32B-Instruct', 'Llama-3.3-70B-Instruct'], auth: false },
    custom: { mode: 'custom', label: 'OpenAI互換', endpoint: '', models: ['custom-model'], auth: true }
  };

  // ローカル接続（LM Studio）の既定値。実際の値はサーバ設定（/api/v1/llm/config）から読み込む。
  var LOCAL_DEFAULT_ENDPOINT = 'http://127.0.0.1:1234/v1';

  var metricLabels = {
    moist: '土壌水分', temp: '地温', ph: 'pH', ec: 'EC',
    n: 'N', p: 'P', k: 'K', co2: 'CO₂'
  };

  var defaultDocs = [
    { name: '栽培マニュアル_2026.pdf', meta: 'PDF ・ 2.4 MB', type: 'pdf', enabled: true },
    { name: '病害虫メモ.md', meta: 'MD ・ 18 KB', type: 'md', enabled: true },
    { name: '圃場メモ_11月.txt', meta: 'TXT ・ 6 KB', type: 'txt', enabled: false }
  ];

  var defaults = {
    // 既定はローカル（LM Studio）。クラウドは設定で切り替える。
    mode: 'local',
    provider: 'lmstudio',
    model: 'ternary-bonsai-2.5-27b',
    endpoint: LOCAL_DEFAULT_ENDPOINT,
    key: '',
    // 推論型モデルは本文の前に思考でトークンを使うため、既定を大きめにする
    timeout: 90,
    tokens: 4096,
    temp: 0.2,
    effort: 'none',
    localPriority: true,
    fallback: 'openai',
    nodeScope: 'online',
    metrics: ['moist', 'temp', 'ph', 'ec', 'n', 'p', 'k'],
    period: 'latest',
    agg: 'raw',
    prompt: $('llmPrompt').value,
    tone: '簡潔な箇条書き',
    citations: true,
    docs: defaultDocs.slice()
  };

  var state = loadState();
  var dirty = false;

  function loadState() {
    var base = JSON.parse(JSON.stringify(defaults));
    if (liveApi) {
      base.docs = [];
      // 旧版のローカル設定には鍵が含まれる場合がある。実運用では読み戻さない。
      try {
        var previous = JSON.parse(window.localStorage.getItem(STORAGE_KEY));
        if (previous?.key) {
          delete previous.key;
          window.localStorage.setItem(STORAGE_KEY, JSON.stringify(previous));
        }
      } catch (e) {}
      return base;
    }
    try {
      var raw = window.localStorage.getItem(STORAGE_KEY);
      if (raw) {
        var saved = JSON.parse(raw);
        Object.keys(saved).forEach(function (key) { base[key] = saved[key]; });
      }
    } catch (e) { /* ignore broken demo state */ }
    if (!providers[base.provider]) base.provider = defaults.provider;
    if (!Array.isArray(base.docs)) base.docs = defaultDocs.slice();
    if (!Array.isArray(base.metrics)) base.metrics = defaults.metrics.slice();
    return base;
  }

  function saveState() {
    // セキュリティレビュー指摘10: APIキーはブラウザーに残さない。
    // サーバーは環境変数から読むため、画面側で保存する必要がない。
    // 旧バージョンが残した値もここで消す。
    state.key = '';
    try {
      window.localStorage.setItem(STORAGE_KEY, JSON.stringify(state));
    } catch (e) {
      if (window.showToast) window.showToast('設定を保存できませんでした');
      return false;
    }
    return true;
  }

  function markDirty() {
    dirty = true;
    $('llmSave').disabled = false;
    $('llmSaveState').textContent = '未保存の変更あり';
    $('llmSaveState').classList.add('dirty');
  }

  function markSaved() {
    dirty = false;
    $('llmSave').disabled = true;
    $('llmSaveState').textContent = stamp ? '最終保存 ' + stamp : '';
    $('llmSaveState').classList.remove('dirty');
  }

  function nodeData() {
    var data = window.TANOKAMI_DATA;
    if (!data || !Array.isArray(data.nodes) || (liveApi && !window.TANOKAMI_LIVE)) {
      return { all: '—', online: '—', selected: '—', total: '—' };
    }
    var online = data.nodes.filter(function (node) { return node.status === 'online'; }).length;
    // 受信機の「選択中」は代表3台のうち登録済みの子機。各スコープの上限は12台。
    var selected = data.nodes.filter(function (node) { return ['node-01', 'node-07', 'node-12'].includes(node.id); }).length;
    return { all: Math.min(data.nodes.length, 12), online: Math.min(online, 12), selected: selected, total: data.nodes.length };
  }

  function scopeLabel() {
    if (state.nodeScope === 'all') return 'すべて';
    if (state.nodeScope === 'selected') return liveApi ? '旧設定の対象子機' : '選択中';
    return 'オンライン';
  }

  function scopeCount() {
    var nodes = nodeData();
    if (state.nodeScope === 'all') return nodes.all;
    if (state.nodeScope === 'selected') return nodes.selected;
    return nodes.online;
  }

  function periodLabel() {
    var map = { latest: '最新値', trend: '最新値＋24時間・7日・30日の推移', '24h': '24時間', '7d': '7日' };
    return map[state.period] || '最新値';
  }

  function buildProviderOptions() {
    var select = $('llmProvider');
    select.innerHTML = '';
    [['cloud', 'クラウド'], ['local', 'ローカル'], ['custom', 'カスタム']].forEach(function (group) {
      var og = document.createElement('optgroup');
      og.label = group[1];
      Object.keys(providers).forEach(function (key) {
        if (providers[key].mode !== group[0]) return;
        var option = document.createElement('option');
        option.value = key;
        option.textContent = providers[key].label;
        og.appendChild(option);
      });
      select.appendChild(og);
    });
  }

  function buildFallbackOptions() {
    var select = $('llmFallback');
    select.innerHTML = '';
    Object.keys(providers).forEach(function (key) {
      if (key === state.provider) return;
      var option = document.createElement('option');
      option.value = key;
      option.textContent = providers[key].label + '（' + (providers[key].mode === 'local' ? 'ローカル' : providers[key].mode === 'custom' ? 'カスタム' : 'クラウド') + '）';
      select.appendChild(option);
    });
    if (!providers[state.fallback] || state.fallback === state.provider) {
      state.fallback = select.options.length ? select.options[0].value : '';
    }
    select.value = state.fallback;
    select.disabled = !state.localPriority;
  }

  var modelDrafts = new Map();
  var testRevision = 0;
  var choice = $('llmModelChoice'), manual = $('llmModel'), discoverButton = $('llmDiscover');
  function modelOptions(discovered) {
    var ids = Array.from(new Set((discovered || []).filter(m => typeof m === 'string' && m.trim())));
    choice.replaceChildren();
    if (state.model && !ids.includes(state.model)) {
      choice.add(new Option(state.model + (discovered ? '（一覧外）' : ''), state.model));
    } else if (!state.model) {
      var prompt = new Option(ids.length ? 'モデルを選択' : '一覧を取得してください', '');
      prompt.disabled = true;
      choice.add(prompt);
    }
    for (var id of ids) choice.add(new Option(id, id));
    var other = new Option('モデル名を手入力…','');
    other.dataset.manual = 'true';
    choice.add(other);
    choice.value = state.model || '';
    manual.hidden = true;
    choice.title = state.model || '';
    return ids;
  }
  function requireModel() {
    state.model = manual.value.trim();
    manual.value = state.model;
    if (!state.model) {
      setTest('error','モデルを取得して選択するか、手入力してください。','—');
      (manual.hidden ? choice : manual).focus();
      return false;
    }
    syncConn();
    return true;
  }
  function resetTest() {
    testRevision++;
    discoverButton.disabled = false;
    discoverButton.textContent = 'モデルを取得';
    setTest('idle', '未テスト。接続先を確認してテストしてください。', '—');
  }
  choice.onchange = function () {
    var byHand = !!choice.selectedOptions[0]?.dataset.manual;
    manual.hidden = !byHand;
    if (byHand) { choice.title = ''; resetTest(); manual.focus(); manual.select(); return; }
    state.model = manual.value = choice.value;
    choice.title = state.model;
    resetTest();
    syncConn();
    markDirty();
  };
  discoverButton.onclick = function () { runTest(true); };
  function syncMode() {
    Array.prototype.forEach.call($('llmMode').querySelectorAll('button'), function (button) {
      var on = button.getAttribute('data-mode') === state.mode;
      button.classList.toggle('on', on);
      button.setAttribute('aria-pressed', on ? 'true' : 'false');
    });
    var label = state.mode === 'local' ? 'ローカル' : state.mode === 'custom' ? 'カスタム' : 'クラウド';
    $('enginePill').textContent = label;
  }

  function syncProvider(reset) {
    var provider = providers[state.provider];
    state.mode = provider.mode;
    $('llmProvider').value = state.provider;
    document.querySelector('label[for="llmTimeout"]').textContent =
      ['lmstudio', 'unsloth'].includes(state.provider) ? '接続確認の待ち時間（秒）' : 'タイムアウト（秒）';
    var studio = state.provider === 'unsloth';
    $('llmEffort').closest('.field').hidden = studio;
    discoverButton.hidden = !liveApi;
    if (reset) {
      var draft = modelDrafts.get(state.provider);
      state.endpoint = draft?.endpoint ?? provider.endpoint;
      state.model = draft?.model ?? (liveApi ? '' : provider.models?.[0] || '');
      resetTest();
    }
    $('llmModel').value = state.model;
    $('llmModel').setCustomValidity('');
    modelOptions(liveApi ? null : provider.models);
    $('llmEndpoint').value = state.endpoint || '';
    $('llmKeyField').hidden = !provider.auth || !!liveApi;
    var keyNote = 'ローカル接続ではAPIキーの設定は不要です。';
    if (provider.auth) keyNote = liveApi
      ? 'APIキーは受信機の環境変数で設定します。'
      : 'デモにはダミーのキーを入力してください。';
    $('llmKeyNote').textContent = studio ? 'Unsloth Studioでモデルを読み込んでから、［モデルを取得］を押してください。' : keyNote;
    $('llmStatusProvider').textContent = provider.label;
    syncConn();
    syncMode();
    buildFallbackOptions();
    updateAuthStatus();
  }

  function syncConn() {
    var provider = providers[state.provider];
    $('llmConnName').textContent = provider.label + ' ・ ' + (state.model || 'モデル未選択');
    $('llmConnName').title = $('llmConnName').textContent;
    $('llmConnEndpoint').textContent = state.endpoint || 'エンドポイント未設定';
  }

  function updateAuthStatus() {
    var provider = providers[state.provider];
    var hasKey = liveApi ? (liveApi.config.key_configured || {})[state.provider] : !!$('llmKey').value.trim();
    $('llmStatusAuth').textContent = !provider.auth ? '不要（ローカル）' : hasKey ? '設定済み' : '未設定';
  }

  function updateDataSummary() {
    $('llmStatusData').textContent = scopeCount() + '台 / ' + state.metrics.length + '項目';
    $('llmPayloadNote').textContent = scopeCount() + '台 ・ ' + state.metrics.length + '項目 ・ ' + periodLabel();
    $('llmPayload').textContent = JSON.stringify({
      source: 'tanokami/field',
      nodes: window.TANOKAMI_I18N.t(scopeLabel()) + ' (' + scopeCount() + '/' + nodeData().total + ')',
      metrics: state.metrics.slice(),
      period: state.period,
      aggregate: state.agg,
      include_alerts: true
    }, null, 2);
  }

  function setTest(kind, text, latency) {
    var box = $('llmTestResult');
    var dot = $('llmTestDot');
    box.classList.remove('is-ok', 'is-error');
    dot.className = 'dot ' + (kind === 'ok' ? 'live' : kind === 'error' ? 'warn' : 'slate');
    if (kind === 'ok') box.classList.add('is-ok');
    if (kind === 'error') box.classList.add('is-error');
    $('llmTestText').textContent = text;
    var tested = liveApi ? new Date().toLocaleTimeString(window.TANOKAMI_I18N?.locale || 'ja-JP') : stamp;
    $('llmTestTime').textContent = kind === 'idle' ? '—' : tested;
    $('llmStatusTest').textContent = kind === 'idle' ? '未テスト' : tested;
    $('llmStatusLatency').textContent = latency || '—';
    var pill = $('llmConnPill');
    pill.className = 'pill ' + (kind === 'ok' ? 'sage' : kind === 'error' ? 'alert' : 'neutral');
    pill.textContent = kind === 'ok' ? '接続済み' : kind === 'error' ? '要確認' : '未テスト';
  }

  function runTest(listOnly) {
    var discover = listOnly === true || !manual.value.trim();
    if (!discover && !requireModel()) return;
    resetTest();
    var revision = testRevision;
    var endpoint = $('llmEndpoint').value.trim();
    var provider = providers[state.provider];
    var key = $('llmKey').value.trim();
    if (!endpoint) {
      setTest('error', 'エンドポイントを入力してください。', '—');
      if (window.showToast) window.showToast('接続先を確認してください');
      return;
    }
    if (!/^https?:\/\//.test(endpoint)) {
      setTest('error', 'http:// または https:// で始まるURLを入力してください。', '—');
      if (window.showToast) window.showToast('URLの形式を確認してください');
      return;
    }
    if (!liveApi && provider.auth && !key) {
      setTest('error', 'ダミーのキーを入力してください。', '—');
      return;
    }
    if (provider.mode === 'local' && !/localhost|127\.0\.0\.1/.test(endpoint)) {
      setTest('error', 'ローカルのエンドポイントに接続できません。', '—');
      if (window.showToast) window.showToast('ローカル接続を確認してください');
      return;
    }
    if (liveApi) {
      if (discover) {
        modelOptions();
        discoverButton.disabled = true;
        discoverButton.textContent = '取得中…';
      }
      setTest('idle', discover ? 'モデル一覧を取得しています…' : '接続を確認しています…', '—');
      liveApi.test({
        provider: state.provider,
        model: discover ? '' : state.model,
        ...(discover ? {models_only:true} : {}),
        endpoint: endpoint,
        timeout_sec: Number($('llmTimeout').value) || 30
      }).then(function (result) {
        if (revision !== testRevision) return;
        if (result.ok) {
          var ms = (result.latency_ms || 0) + ' ms';
          var ids = modelOptions(result.models || []);
          if (discover) {
            if (!ids.length) {
              setTest('error', '候補がありません。モデルの読み込みを確認するか、手入力してください。', ms);
              return;
            }
            if (ids.length === 1 && !state.model) {
              choice.value = ids[0];
              choice.onchange();
            }
            setTest('ok', ids.length + '件のモデルを取得しました。' + (ids.includes(state.model) ? '' : ' モデルを選択してください。'), ms);
            choice.focus();
            return;
          }
          if (result.model_available === false) {
            setTest('error', '現在のモデルは一覧にありません。候補から選択してください。', ms);
            return;
          }
          var note = '接続できました';
          if (result.method === 'chat') note += '（チャットでの疎通確認）';
          setTest('ok', provider.label + ' ・ ' + state.model + ' に' + note + '（' + (result.models || []).length + 'モデル）', ms);
          if (window.showToast) window.showToast('接続テストに成功しました');
        } else {
          setTest('error', '接続できません: ' + (result.error || '原因不明'), '—');
          if (window.showToast) window.showToast('接続先を確認してください');
        }
      }).catch(function (err) {
        if (revision !== testRevision) return;
        setTest('error', '接続できません: ' + err.message, '—');
        if (window.showToast) window.showToast('接続先を確認してください');
      }).finally(function () {
        if (revision !== testRevision) return;
        discoverButton.disabled = false;
        discoverButton.textContent = 'モデルを取得';
      });
      return;
    }
    var latency = provider.mode === 'local' ? '38 ms' : '412 ms';
    setTest('ok', provider.label + ' ・ ' + state.model + ' のデモ応答です。', latency);
    if (window.showToast) window.showToast('デモの接続テストが完了しました');
  }

  function renderDocs() {
    var list = $('llmDocList');
    list.innerHTML = '';
    if (!state.docs.length) {
      var empty = document.createElement('p');
      empty.className = 'llm-empty';
      empty.textContent = '追加資料はまだありません。';
      list.appendChild(empty);
    }
    state.docs.forEach(function (doc, index) {
      var row = document.createElement('div');
      row.className = 'llm-doc';

      var icon = document.createElement('span');
      icon.className = 'llm-doc-icon';
      icon.setAttribute('aria-hidden', 'true');
      icon.innerHTML = '<svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><path d="M6 3h8l4 4v14H6z"/><path d="M14 3v5h4"/></svg>';
      row.appendChild(icon);

      var copy = document.createElement('div');
      copy.className = 'llm-doc-copy';
      var name = document.createElement('strong');
      name.translate = !liveApi;
      name.textContent = doc.name;
      var meta = document.createElement('span');
      meta.textContent = doc.meta;
      copy.appendChild(name);
      copy.appendChild(meta);
      row.appendChild(copy);

      var toggle = document.createElement('button');
      toggle.type = 'button';
      toggle.className = 'llm-doc-toggle' + (doc.enabled ? ' on' : '');
      toggle.textContent = doc.enabled ? '有効' : '無効';
      toggle.setAttribute('aria-pressed', doc.enabled ? 'true' : 'false');
      toggle.setAttribute('aria-label', doc.name + ' を' + (doc.enabled ? '無効' : '有効') + 'にする');
      toggle.addEventListener('click', function () {
        doc.enabled = !doc.enabled;
        renderDocs();
        markDirty();
        if (liveApi && doc.id) {
          liveApi.setDocumentEnabled(doc.id, doc.enabled).catch(function (err) {
            if (window.showToast) window.showToast('資料の切替に失敗しました: ' + err.message);
          });
        }
      });
      row.appendChild(toggle);

      var del = document.createElement('button');
      del.type = 'button';
      del.className = 'llm-doc-del';
      del.setAttribute('aria-label', doc.name + ' を削除');
      del.innerHTML = '<svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round"><path d="M5 7h14"/><path d="M9 7V5h6v2"/><path d="M7 7l1 13h8l1-13"/></svg>';
      del.addEventListener('click', function () {
        state.docs.splice(index, 1);
        renderDocs();
        markDirty();
        if (liveApi && doc.id) {
          liveApi.deleteDocument(doc.id).catch(function (err) {
            if (window.showToast) window.showToast('資料の削除に失敗しました: ' + err.message);
          });
        }
      });
      row.appendChild(del);

      list.appendChild(row);
    });
    $('llmDocCount').textContent = state.docs.length + '件';
  }

  async function addFile(file) {
    var ext = (file.name.split('.').pop() || 'file').toLowerCase();
    if (file.size > 10 * 1024 * 1024) {
      throw Error('1件10 MiB以内のファイルを選んでください。');
    }
    var size = file.size >= 1024 * 1024
      ? (file.size / (1024 * 1024)).toFixed(1) + ' MB'
      : Math.max(1, Math.round(file.size / 1024)) + ' KB';
    if (liveApi) {
      const note=$('llmDocumentNote');
      let data,info='';
      if(ext==='pdf'){
        note.textContent='PDFを読み込んでいます…';
        const {extractPDF}=await import('./pdf-text.js');
        const pdf=await extractPDF(file,null,(n,total)=>{note.textContent='PDFを読み込み中　'+n+' / '+total+'ページ';});
        data={name:file.name,kind:'pdf',text:pdf.text,pages:pdf.pages};
        info='（'+pdf.pages+'ページ）'+(pdf.blank?'　文字のない'+pdf.blank+'ページは検索対象外です。':'');
      }else{
        const base64=await new Promise((resolve,reject)=>{
          const reader=new FileReader();
          reader.onload=()=>resolve(String(reader.result).split(',')[1]);
          reader.onerror=()=>reject(Error('ファイルを読み込めませんでした。'));
          reader.readAsDataURL(file);
        });
        data={name:file.name,content_base64:base64};
      }
      note.textContent='資料を登録しています…';
      const result=await liveApi.addDocument(data);
      applyServerDocs(liveApi.config);
      const doc=result.document||{};
      const msg=(doc.enabled===false?'登録済みの資料は無効です。一覧で有効にしてください。':
        result.created===false?'すでに登録済みです。':'登録しました。')+info;
      note.textContent=msg+(doc.error?' '+doc.error:'');
      window.showToast?.(file.name+'　'+msg);
      return;
    }
    state.docs.push({
      name: file.name,
      meta: ext.toUpperCase() + ' ・ ' + size,
      type: ext,
      enabled: true
    });
    renderDocs();
    markDirty();
  }

  function initSearch(){
    if(!liveApi?.config?.settings?.embedding)return;
    const dialog=$('ragDialog'), provider=$('ragProvider'),endpoint=$('ragEndpoint'),model=$('ragModel');
    const status=$('ragStatus'),result=$('ragResult'),choice=$('ragSelect'),consent=$('ragConsent');
    const catalog=liveApi.config.providers;
    let busy=false;
    const saved=()=>liveApi.config.settings.embedding;
    const current=()=>({provider:provider.value,endpoint:endpoint.value.trim().replace(/\/+$/,''),model:model.value.trim()});
    const changed=()=>Object.entries(current()).some(([k,v])=>v!==saved()[k]);
    function external(){
      try{
        const name=new URL(endpoint.value).hostname;
        return !['localhost','127.0.0.1','[::1]'].includes(name);
      }catch{return false;}
    }
    function update(){
      const off=provider.value==='off';
      const docs=liveApi.config.documents.filter(d=>d.enabled);
      const ready=docs.filter(d=>d.chunk_count>0&&d.chunk_count===d.vector_count).length;
      $('ragFields').hidden=off;
      $('ragCloud').hidden=off||!external();
      $('ragSave').disabled=busy||!changed()||(!off&&(!model.value.trim()||!endpoint.value.trim()||external()&&!consent.checked));
      $('ragReindex').hidden=off||!docs.length;
      $('ragReindex').disabled=busy||changed();
      status.textContent=off?'キーワードだけで検索します。':changed()?
        (docs.length?'保存してから、登録済みの資料を再索引してください。':'キーワードとベクトルの両方で検索します。'):
        docs.length?'ベクトル検索の準備済み　'+ready+' / '+docs.length+'件':'登録資料はありません。添付ファイルも検索できます。';
    }
    function resetList(){
      model.hidden=false;
      choice.hidden=true;
      choice.replaceChildren();
    }
    function edit(){
      consent.checked=false;
      result.textContent='';
      update();
    }
    function load(e){
      provider.value=e.provider;
      endpoint.value=e.endpoint;
      model.value=e.model;
      resetList();
      edit();
      consent.checked=!changed()&&external();
      update();
    }
    async function perform(label,action){
      if(busy)return;
      busy=true;
      const controls=dialog.querySelectorAll('input,select,button');
      controls.forEach(el=>el.disabled=true);
      result.textContent=label;
      status.textContent=label;
      let failure='';
      try{await action();}
      catch(err){failure=err.message||'処理に失敗しました。';result.textContent=failure;}
      finally{
        busy=false;
        controls.forEach(el=>el.disabled=false);
        update();
        if(failure&&provider.value==='off')status.textContent=failure;
      }
    }
    provider.add(new Option('使わない（キーワード検索のみ）','off'));
    for(const [id,p] of Object.entries(catalog).filter(([,p])=>p.embedding_model)
      .sort((a,b)=>Number(a[1].auth)-Number(b[1].auth))){
      provider.add(new Option(p.label||id,id));
    }
    $('ragOpen').hidden=false;
    $('ragOpen').onclick=()=>{load(saved());dialog.showModal();};
    dialog.oncancel=ev=>{if(busy)ev.preventDefault();};
    $('ragClose').onclick=$('ragCancel').onclick=()=>dialog.close();
    provider.onchange=()=>{
      const p=catalog[provider.value];
      load(provider.value===saved().provider?saved():{provider:provider.value,endpoint:p?.endpoint||'',model:p?.embedding_model||''});
    };
    endpoint.oninput=()=>{resetList();edit();};
    model.oninput=()=>{choice.value=model.value;edit();};
    choice.onchange=()=>{
      if(!choice.value){resetList();model.focus();model.select();return;}
      model.value=choice.value;
      edit();
    };
    consent.onchange=update;
    $('ragDiscover').onclick=()=>perform('モデルを取得中…',async()=>{
      resetList();
      const e=current();
      if(!e.endpoint)throw Error('接続先を入力してください。');
      const data=await liveApi.test({provider:e.provider,endpoint:e.endpoint,models_only:true});
      if(!data.ok||!data.models?.length)throw Error(data.error||'モデルが見つかりません。手入力もできます。');
      const likely=id=>/embed|bge-|e5-|gte-/i.test(id);
      const ids=[...new Set(data.models)].sort((a,b)=>Number(likely(b))-Number(likely(a)));
      if(e.model&&!ids.includes(e.model))choice.add(new Option(e.model+'（現在の入力）',e.model));
      if(!e.model){const placeholder=new Option('モデルを選択','',true,true);placeholder.disabled=true;choice.add(placeholder);}
      for(const id of ids)choice.add(new Option(id,id));
      choice.add(new Option('モデル名を手入力…',''));
      if(e.model)choice.value=e.model;
      choice.hidden=false;
      model.hidden=true;
      result.textContent='取得した候補には回答用モデルも含まれます。';
    });
    $('ragTest').onclick=()=>perform('埋め込みを確認中…',async()=>{
      const data=await window.tanokamiRequest('POST','api/v1/llm/test',{embedding:current()},40000);
      if(!data.ok)throw Error(data.error||'埋め込みを取得できません。');
      result.textContent='接続成功　'+data.dimension+'次元';
    });
    $('ragSave').onclick=()=>perform('保存中…',async()=>{
      const data=await liveApi.save({embedding:current(),embedding_consent:consent.checked});
      applyServerDocs(data);
      load(saved());
      result.textContent='検索設定を保存しました。';
      if($('ragReindex').hidden)dialog.close();
      window.showToast?.('資料の検索設定を保存しました');
    });
    $('ragReindex').onclick=()=>{
      if(!confirm(window.TANOKAMI_I18N.t('有効な登録資料の本文を ')+saved().endpoint+window.TANOKAMI_I18N.t(' に送り、検索用のデータを作り直しますか？')))return;
      perform('再索引中…',async()=>{
        const response=await window.tanokamiRequest('POST','api/v1/llm/reindex',{},320000);
        applyServerDocs(await liveApi.refresh());
        const failed=response.documents.filter(d=>!d.embedded);
        result.textContent=failed.length?failed.length+'件を再索引できませんでした。'+(failed[0].error||''):'再索引が完了しました。';
      });
    };

  }

  function applyServerDocs(data) {
    if (!data || !data.documents) return;
    if(data.settings?.embedding){
      const hybrid=data.settings.embedding.provider!=='off';
      const missing=data.documents.filter(d=>d.enabled&&(!d.chunk_count||d.vector_count!==d.chunk_count)).length;
      $('ragSummary').textContent=hybrid?'キーワード＋ベクトル'+(missing?' ・ 要再索引 '+missing+'件':''):'キーワード検索';
    }
    state.docs = data.documents.map(function (doc) {
      var size = doc.size_bytes != null
        ? (doc.size_bytes >= 1024 * 1024
          ? (doc.size_bytes / (1024 * 1024)).toFixed(1) + ' MB'
          : Math.max(1, Math.round(doc.size_bytes / 1024)) + ' KB')
        : '—';
      return {
        id: doc.id,
        name: doc.name,
        meta: String(doc.kind || '').toUpperCase() + ' ・ ' + size + (doc.chunk_count ? ' ・ ' + doc.chunk_count + 'チャンク' : ''),
        type: doc.kind,
        enabled: !!doc.enabled,
        error: doc.error || null
      };
    });
    renderDocs();
  }

  function bootFromServer() {
    if (!liveApi) return false;
    var data = liveApi.boot();
    if (!data || !data.settings) return false;
    var s = data.settings;
    state.mode = s.mode || state.mode;
    state.provider = s.provider || state.provider;
    state.model = s.model || '';
    state.endpoint = s.endpoint || data.providers?.[state.provider]?.endpoint || providers[state.provider]?.endpoint || '';
    state.timeout = s.timeout_sec || state.timeout;
    state.tokens = s.max_tokens || state.tokens;
    state.effort = s.reasoning_effort || state.effort;
    state.temp = s.temperature != null ? s.temperature : state.temp;
    state.localPriority = !!s.local_priority;
    state.fallback = s.fallback || state.fallback;
    state.nodeScope = s.node_scope || state.nodeScope;
    state.metrics = Array.isArray(s.metrics) ? s.metrics : state.metrics;
    state.period = s.period || state.period;
    state.agg = s.aggregate || state.agg;
    state.prompt = s.prompt || state.prompt;
    state.tone = s.tone || state.tone;
    state.citations = s.citations != null ? !!s.citations : state.citations;
    if (data.providers) {
      Object.keys(data.providers).forEach(function (key) {
        if (!providers[key]) {
          providers[key] = {
            mode: data.providers[key].mode,
            label: data.providers[key].label,
            endpoint: data.providers[key].endpoint,
            models: data.providers[key].models,
            auth: data.providers[key].auth
          };
        }
      });
    }
    applyServerDocs(data);
    return true;
  }

  function openUrlDialog() {
    $('llmUrlName').value = '';
    $('llmUrlValue').value = '';
    $('llmUrlDialog').showModal();
    $('llmUrlName').focus();
  }

  function closeUrlDialog() {
    $('llmUrlDialog').close();
  }

  function addUrl() {
    var name = $('llmUrlName').value.trim();
    var url = $('llmUrlValue').value.trim();
    if (!url || !/^https?:\/\//.test(url)) {
      if (window.showToast) window.showToast('http:// または https:// のURLを入力してください');
      return;
    }
    // 未指定の資料名にはホスト名だけを使い、URLのクエリを含めない。
    try {
      var hostname = new URL(url).hostname;
      if (!name) name = hostname;
    } catch (e) {
      if (window.showToast) window.showToast('URLの形式を確認してください');
      return;
    }
    if (liveApi) {
      if (window.showToast) window.showToast('URLを取り込んでいます…');
      liveApi.addDocument({ name: name, url: url, kind: 'url' })
        .then(function (result) {
          var doc = result.document || {};
          if (window.showToast) window.showToast((name || 'URL') + ' を取り込みました');
          if (doc.error && window.showToast) window.showToast(doc.error);
          applyServerDocs(liveApi.config);
        })
        .catch(function (err) {
          if (window.showToast) window.showToast('URLの取り込みに失敗しました: ' + err.message);
        });
      closeUrlDialog();
      return;
    }
    state.docs.push({
      name: name,
      meta: 'URL ・ リンク',
      type: 'url',
      enabled: true
    });
    renderDocs();
    markDirty();
    closeUrlDialog();
  }

  function buildPreviewAnswer() {
    var nodes = scopeCount();
    var first = state.metrics[0] ? metricLabels[state.metrics[0]] : 'センサー値';
    var lines = [];
    lines.push('対象: ' + nodes + '台 / ' + state.metrics.length + '項目 / ' + periodLabel());
    lines.push('');
    lines.push('【表示例・模擬データ】');
    lines.push('・node-04の最終受信は05:30です。');
    lines.push('・通信が戻ったら、' + first + 'の記録が途切れていないか履歴で確認できます。');
    return lines.join('\n');
  }

  // Display the built-in prompt in this browser's language. A settings save
  // must not replace the shared default unless the prompt was actually edited.
  const localDefault = window.TANOKAMI_I18N.t(defaults.prompt);
  function promptValue() {
    const value = $('llmPrompt').value;
    return value === localDefault && state.prompt === defaults.prompt ? defaults.prompt : value;
  }
  function openPreview() {
    if (!requireModel()) return;
    $('llmPreviewPayload').textContent = $('llmPayload').textContent;
    if (liveApi) {
      $('llmPreviewAnswer').translate = true;
      $('llmPreviewAnswer').textContent = '回答を生成しています…';
      $('llmPreviewDialog').showModal();
      liveApi.ask(previewQuestion(), {
        provider: state.provider,
        model: state.model,
        endpoint: $('llmEndpoint').value.trim(),
        use_sensors: true,
        use_rag: true,
        prompt: promptValue(),
        node_scope: state.nodeScope,
        metrics: state.metrics.slice(), period: state.period, aggregate: state.agg,
        timeout_sec: ['lmstudio', 'unsloth'].includes(state.provider) ? undefined : Number($('llmTimeout').value) || 90,
        max_tokens: Number($('llmTokens').value) || 4096,
        temperature: Number($('llmTemp').value) || 0.2,
        reasoning_effort: $('llmEffort').value || 'none'
      }).then(function (result) {
        var lines = [result.answer || '（空の回答）'];
        if (result.citations && result.citations.length) {
          lines.push('', '参照資料:');
          result.citations.forEach(function (cite) {
            lines.push('  [' + cite.index + '] ' + cite.document_name + (cite.page ? '　'+cite.page+'ページ' : ' #'+cite.chunk));
          });
        }
        lines.push('', '（' + result.provider + ' / ' + result.model + ' / ' + (result.latency_ms || 0) + ' ms）');
        $('llmPreviewAnswer').translate = false;
        $('llmPreviewAnswer').textContent = lines.join('\n');
      }).catch(function (err) {
        $('llmPreviewAnswer').textContent = '回答を取得できませんでした: ' + err.message;
      });
      return;
    }
    $('llmPreviewAnswer').textContent = buildPreviewAnswer();
    $('llmPreviewDialog').showModal();
  }

  function previewQuestion() {
    return window.TANOKAMI_I18N.t('測定記録から分かることと、現地で確認したいことを理由とともに教えてください。');
  }

  function closePreview() {
    $('llmPreviewDialog').close();
  }

  /* events */
  $('llmMode').addEventListener('click', function (event) {
    var button = event.target.closest('button[data-mode]');
    if (!button) return;
    var mode = button.getAttribute('data-mode');
    if (mode === state.mode) return;
    var first = Object.keys(providers).filter(function (key) { return providers[key].mode === mode; })[0];
    modelDrafts.set(state.provider, {model:state.model, endpoint:state.endpoint});
    state.provider = first;
    state.mode = mode;
    syncProvider(true);
    updateDataSummary();
    markDirty();
  });

  $('llmProvider').addEventListener('change', function () {
    modelDrafts.set(state.provider, {model:state.model, endpoint:state.endpoint});
    state.provider = $('llmProvider').value;
    syncProvider(true);
    updateDataSummary();
    markDirty();
  });

  $('llmModel').addEventListener('input', function () {
    this.setCustomValidity('');
    state.model = this.value.trim();
    resetTest();
    syncConn();
    markDirty();
  });

  $('llmEndpoint').addEventListener('input', function () {
    state.endpoint = $('llmEndpoint').value;
    resetTest();
    if (liveApi) state.model = manual.value = '';
    modelOptions();
    syncConn();
    markDirty();
  });

  $('llmKey').addEventListener('input', function () {
    state.key = $('llmKey').value;
    updateAuthStatus();
    markDirty();
  });

  $('llmKeyToggle').addEventListener('click', function () {
    var input = $('llmKey');
    var show = input.type === 'password';
    input.type = show ? 'text' : 'password';
    this.textContent = show ? '隠す' : '表示';
    this.setAttribute('aria-label', show ? 'APIキーを隠す' : 'APIキーを表示');
  });

  ['llmTimeout', 'llmTokens', 'llmTemp'].forEach(function (id) {
    $(id).addEventListener('input', function () {
      if (id === 'llmTimeout') state.timeout = this.value;
      if (id === 'llmTokens') state.tokens = this.value;
      if (id === 'llmTemp') state.temp = this.value;
      markDirty();
    });
  });

  $('llmEffort').addEventListener('change', function () {
    state.effort = this.value;
    markDirty();
  });

  $('llmNodeScope').addEventListener('click', function (event) {
    var button = event.target.closest('button[data-scope]');
    if (!button) return;
    state.nodeScope = button.getAttribute('data-scope');
    Array.prototype.forEach.call(this.querySelectorAll('button'), function (item) {
      var on = item === button;
      item.classList.toggle('on', on);
      item.setAttribute('aria-pressed', on ? 'true' : 'false');
    });
    updateDataSummary();
    markDirty();
  });

  $('llmChips').addEventListener('click', function (event) {
    var button = event.target.closest('button[data-metric]');
    if (!button) return;
    var metric = button.getAttribute('data-metric');
    var index = state.metrics.indexOf(metric);
    if (index === -1) state.metrics.push(metric);
    else state.metrics.splice(index, 1);
    var on = state.metrics.indexOf(metric) !== -1;
    button.classList.toggle('on', on);
    button.setAttribute('aria-pressed', on ? 'true' : 'false');
    updateDataSummary();
    markDirty();
  });

  function syncAggregation() {
    var select = $('llmAgg');
    var trend = state.period === 'trend';
    select.disabled = trend;
    if (trend) {
      if (!select.querySelector('[value="auto"]')) select.add(new Option('自動集計', 'auto'));
      state.agg = 'auto';
    } else {
      var automatic = select.querySelector('[value="auto"]');
      if (automatic) automatic.remove();
      if (state.agg === 'auto') state.agg = {latest: 'raw', '24h': 'hourly', '7d': 'daily'}[state.period];
    }
    select.value = state.agg;
  }

  $('llmPeriod').addEventListener('change', function () {
    state.period = this.value;
    syncAggregation();
    updateDataSummary();
    markDirty();
  });

  $('llmAgg').addEventListener('change', function () {
    state.agg = this.value;
    updateDataSummary();
    markDirty();
  });

  $('llmLocalPriority').addEventListener('change', function () {
    state.localPriority = this.checked;
    $('llmFallback').disabled = !this.checked;
    markDirty();
  });

  $('llmFallback').addEventListener('change', function () {
    state.fallback = this.value;
    markDirty();
  });

  $('llmPrompt').addEventListener('input', function () {
    state.prompt = this.value;
    markDirty();
  });

  $('llmTone').addEventListener('change', function () {
    state.tone = this.value;
    markDirty();
  });

  $('llmCitations').addEventListener('change', function () {
    state.citations = this.checked;
    markDirty();
  });

  $('llmAddFile').addEventListener('click', function () { $('llmFileInput').click(); });
  $('llmFileInput').addEventListener('change',async function(){
    const files=Array.from(this.files);
    this.value='';
    $('llmAddFile').disabled=true;
    const failures=[];
    try{
      for(const file of files){
        try{await addFile(file);}
        catch(err){failures.push(file.name+'　'+err.message);}
      }
      if(failures.length){
        $('llmDocumentNote').textContent='登録できません。'+failures.join(' / ');
        window.showToast?.('登録できません。'+failures[0]);
      }
    }finally{$('llmAddFile').disabled=false;}
  });

  $('llmAddUrl').addEventListener('click', openUrlDialog);
  $('llmUrlClose').addEventListener('click', closeUrlDialog);
  $('llmUrlCancel').addEventListener('click', closeUrlDialog);
  $('llmUrlAdd').addEventListener('click', addUrl);

  $('llmPreview').addEventListener('click', openPreview);
  $('llmPreviewClose').addEventListener('click', closePreview);
  $('llmPreviewDone').addEventListener('click', closePreview);

  $('llmTestTop').addEventListener('click', runTest);

  $('llmForm').addEventListener('submit', function (event) {
    event.preventDefault();
    $('llmSave').click();
  });

  $('llmSave').addEventListener('click', function (event) {
    event.preventDefault();
    if (!requireModel()) return;
    state.prompt = promptValue();
    if (liveApi) {
      var payload = {
        mode: state.mode,
        provider: state.provider,
        model: state.model,
        endpoint: $('llmEndpoint').value.trim(),
        timeout_sec: Number($('llmTimeout').value) || 90,
        max_tokens: Number($('llmTokens').value) || 4096,
        temperature: Number($('llmTemp').value) || 0.2,
        reasoning_effort: $('llmEffort').value || 'none',
        node_scope: state.nodeScope,
        metrics: state.metrics,
        period: state.period,
        aggregate: state.agg,
        prompt: state.prompt,
        tone: $('llmTone').value,
        citations: !!$('llmCitations').checked
      };
      liveApi.save(payload).then(function () {
        stamp = new Date().toLocaleTimeString(window.TANOKAMI_I18N?.locale || 'ja-JP');
        markSaved();
        if (window.showToast) window.showToast('LLM設定を保存しました');
      }).catch(function (err) {
        if (window.showToast) window.showToast('保存に失敗しました: ' + err.message);
      });
      return;
    }
    if (saveState()) {
      markSaved();
      if (window.showToast) window.showToast('デモ設定をこのブラウザーに保存しました');
    }
  });

  /* init */
  if (bootFromServer()) {
    // Include installed channels, numeric readings and any saved selection.
    var snapshot = window.TANOKAMI_DATA || {};
    var relevant = new Set(state.metrics);
    for (const n of snapshot.nodes || []) {
      for (const part of n.sensors || []) relevant.add(part.type);
      for (const [key,value] of Object.entries(n.values || {})) if (Number.isFinite(value)) relevant.add(key);
    }
    for (const field of snapshot.measurements || []) {
      if (!relevant.has(field.id) || $('llmChips').querySelector('[data-metric="'+field.id+'"]')) continue;
      metricLabels[field.id]=field.name;
      var chip = document.createElement('button');
      chip.type='button';
      chip.className='llm-chip';
      chip.dataset.metric=field.id;
      chip.textContent=field.name;
      $('llmChips').append(chip);
    }
    // 自動切替は未実装。旧設定で対象 ID が固定の範囲は新たに選ばせない。
    document.querySelector('.llm-fallback').hidden = true;
    document.querySelector('.llm-status .card-meta').textContent = '現在の接続先';
    document.querySelector('#llmPreviewTitle + p').textContent = '送信範囲と接続先からの応答を確認します。';
    var legacyScope = document.querySelector('[data-scope="selected"]');
    legacyScope.hidden = state.nodeScope !== 'selected';
    legacyScope.textContent = '旧設定（node-01・07・12）';
  } else {
    $('llmConnectionNote').textContent = 'デモでは接続テストの結果を見本で表示します。';
    $('llmDocumentNote').textContent = 'デモでは資料名を登録できます。';
    $('llmPreviewNote').textContent = 'デモでは回答の見本を表示します。';
  }
  initSearch();
  buildProviderOptions();
  $('llmProvider').value = state.provider;
  $('llmEndpoint').value = state.endpoint || '';
  $('llmKey').value = '';
  // 旧バージョンが localStorage に残した鍵を消す（指摘10）
  if (state.key) {
    state.key = '';
    try { window.localStorage.setItem(STORAGE_KEY, JSON.stringify(state)); } catch (e) {}
  }
  $('llmTimeout').value = state.timeout;
  $('llmTokens').value = state.tokens;
  $('llmTemp').value = state.temp;
  $('llmEffort').value = state.effort || 'none';
  $('llmLocalPriority').checked = !!state.localPriority;
  $('llmPrompt').value = state.prompt === defaults.prompt ? localDefault : state.prompt;
  $('llmLanguage').textContent = window.TANOKAMI_I18N.en ? 'English · Change in Settings' : '日本語 · 設定で変更';
  $('llmTone').value = state.tone;
  $('llmCitations').checked = !!state.citations;
  if (liveApi && liveApi.config.supports_sensor_trends) {
    $('llmPeriod').add(new Option('最新値＋過去の推移', 'trend'), 1);
  } else if (state.period === 'trend') {
    state.period = 'latest';
    state.agg = 'raw';
  }
  $('llmPeriod').value = state.period;
  syncAggregation();
  Array.prototype.forEach.call($('llmChips').querySelectorAll('button'), function (button) {
    var on = state.metrics.indexOf(button.getAttribute('data-metric')) !== -1;
    button.classList.toggle('on', on);
    button.setAttribute('aria-pressed', on ? 'true' : 'false');
  });
  Array.prototype.forEach.call($('llmNodeScope').querySelectorAll('button'), function (button) {
    var on = button.getAttribute('data-scope') === state.nodeScope;
    button.classList.toggle('on', on);
    button.setAttribute('aria-pressed', on ? 'true' : 'false');
  });
  syncProvider(false);
  renderDocs();
  updateDataSummary();
  updateAuthStatus();
  setTest('idle', '未テスト。接続先を確認してテストしてください。', '—');
  markSaved();
})();
