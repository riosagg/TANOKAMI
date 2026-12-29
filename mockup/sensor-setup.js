// 配線とUSBセットアップの案内、初回受信の操作見本。
(() => {
  'use strict';

  const byId = id => document.getElementById(id);
  const catalog = window.TanokamiSensorPicker;
  const models = window.TANOKAMI_MODELS;
  const groups = new Map();
  for (const model of models) {
    if (!groups.has(model.group)) {
      groups.set(model.group, []);
      byId('modelGroup').add(new Option(model.group, model.group));
    }
    groups.get(model.group).push(model);
  }

  const samples = window.TANOKAMI_SETUP_SAMPLES;
  const cumulative = new Set(['dli', 'sunshine', 'water-volume', 'leaf-wetness']);
  const panels = ['choose', 'wire', 'check'];
  const steps = document.querySelectorAll('.step-track li');
  const dialog = byId('candidateDialog');
  const childBoard = byId('childBoard');
  const gatewayBoard = byId('gatewayBoard');
  const transportOptions = document.querySelectorAll('input[name="guide-transport"]');
  const {modelConnection, loraPins} = window.TanokamiWiringReference;
  const draftKey = 'tanokami.sensor-setup.candidates.v1';
  const sampleHistory = [];
  let model;
  let sampleNumber = 0;
  let editedModel = '';
  let countTimer;

  if (document.documentElement.dataset.theme === 'dark') {
    byId('dashboardLink').href = byId('returnLink').href = 'sensors-dark.html';
  }
  const dashboard = new URL(byId('returnLink').href);
  const usb = new URL('usb-setup.html', location.href);
  const usbLinks = document.querySelectorAll('[data-usb-link]');
  if (document.documentElement.dataset.theme === 'dark') usb.searchParams.set('theme', 'dark');
  const selectedTransport = () => document.querySelector('input[name="guide-transport"]:checked').value;
  function updateNavigation() {
    const target = new URL(dashboard);
    const sourceNode = new URLSearchParams(location.hash.slice(1)).get('node');
    const selection = new URLSearchParams();
    if (sourceNode) selection.set('node', sourceNode);
    target.hash = selection.toString();
    byId('dashboardLink').href = byId('returnLink').href = target.href;
    if (model) {
      selection.set('model', model.id);
      target.hash = selection.toString();
      byId('registerModel').href = target.href;
      selection.set('placement', byId('nodeChoice').value);
    }
    selection.set('transport', selectedTransport());
    if (childBoard.value) selection.set('board', childBoard.value);
    if (gatewayBoard.value) selection.set('gateway', gatewayBoard.value);
    usb.hash = selection.toString();
    usbLinks.forEach(link => { link.href = usb.href; });
  }
  window.addEventListener('hashchange', updateNavigation);
  byId('nodeChoice').addEventListener('change', () => {
    updateSampleTarget();
    updateNavigation();
  });
  if (location.protocol === 'file:') byId('registerModel').textContent = 'この型番で登録を試す →';

  function element(tag, text, className) {
    const node = document.createElement(tag);
    if (text != null) node.textContent = text;
    if (className) node.className = className;
    return node;
  }

  function goTo(step) {
    panels.forEach((id, index) => {
      byId(id).hidden = id !== step;
      if (id === step) steps[index].setAttribute('aria-current', 'step');
      else steps[index].removeAttribute('aria-current');
    });
    byId('registerModel').hidden = step === 'choose';
    byId('usbFromGuide').hidden = step === 'wire';
    byId(step + 'Title').focus();
  }

  function metricName(key) {
    const metric = catalog.metric(key);
    return metric ? window.TANOKAMI_I18N.t(metric.name) : key;
  }

  function sampleMetricName(key) {
    if (['n', 'p', 'k'].includes(key)) return metricName(key) + window.TANOKAMI_I18N.t('（EC由来・参考）');
    if (key === 'ph') return metricName(key) + window.TANOKAMI_I18N.t('（参考）');
    return metricName(key);
  }

  function selectModel(selected) {
    model = selected;
    byId('wireModel').textContent = model.name;
    byId('wireEquipment').textContent = model.wiring;
    const params = byId('wireParams');
    params.hidden = !model.params.length;
    params.textContent = model.params.length ? '登録時に用意する値　' + model.params.map(p => p.label).join('、') : '';
    const source = byId('wireSource');
    source.hidden = !model.source.startsWith('https://');
    if (source.hidden) source.removeAttribute('href');
    else source.href = model.source;
    renderWiring();
    goTo('wire');
  }

  function renderLoRaPins(role, board) {
    const pins = loraPins[role][board];
    const table = byId(role + 'PinMap');
    table.hidden = !pins;
    byId(role + 'MapPrompt').hidden = !!pins;
    if (!pins) {
      table.tBodies[0].replaceChildren();
      return;
    }
    const [tx, rx, mode, aux] = pins;
    const connections = [
      ['5V', 'VCC（10）'], ['GND', 'GND（共通）'],
      [tx, 'RXD（7）'], [rx, 'TXD（8）'],
      [mode, 'M0（5）とM1（6）'], [aux, 'AUX（9）']
    ];
    table.tBodies[0].replaceChildren(...connections.map(([esp, radio]) => {
      const row = document.createElement('tr');
      row.append(element('td', esp), element('td', radio));
      return row;
    }));
  }

  function renderWiring() {
    const isLoRa = selectedTransport() === 'lora';
    byId('wifiDiagram').hidden = isLoRa;
    byId('loraDiagram').hidden = !isLoRa;
    byId('loraWiring').hidden = !isLoRa;
    byId('gatewayBoardField').hidden = !isLoRa;

    const conflict = isLoRa && childBoard.value !== 'devkit-s3' && window.TanokamiSensorCompatibility.conflictsWithC3LoRa(model);
    byId('wiringConflict').hidden = !conflict;
    byId('wiringRows').hidden = conflict;
    byId('wireNote').hidden = conflict;
    const connection = modelConnection(model.port, childBoard.value);
    byId('wireNote').textContent = connection.note;
    byId('wiringRows').replaceChildren(...connection.rows.map(([from, to]) => {
      const row = element('div', null, 'wire-row');
      row.append(element('span', from, 'terminal'), element('span', 'と', 'connection'), element('span', to, 'terminal'));
      return row;
    }));
    if (isLoRa) {
      renderLoRaPins('child', childBoard.value);
      renderLoRaPins('gateway', gatewayBoard.value);
      byId('xiaoLoraNote').hidden = childBoard.value !== 'xiao-c3';
    }
    updateNavigation();
  }

  transportOptions.forEach(input => input.addEventListener('change', renderWiring));
  childBoard.addEventListener('change', renderWiring);
  gatewayBoard.addEventListener('change', renderWiring);

  const normalize = value => value.normalize('NFKC').trim().toLowerCase();

  function readCandidates() {
    const rows = JSON.parse(localStorage.getItem(draftKey) || '[]');
    if (!Array.isArray(rows)) throw new TypeError('candidate list');
    return rows.filter(row => row && typeof row.model === 'string' && typeof row.manual === 'string');
  }

  function filterModels(event) {
    const query = byId('modelSearch').value;
    const group = byId('modelGroup').value;
    const sections = [];
    let count = 0;
    for (const [category, entries] of groups) {
      if (group && group !== category) continue;
      const cards = element('div', null, 'models');
      for (const item of entries) {
        if (!catalog.modelMatches(item, query, metricName)) continue;
        const card = element('button', null, 'model-card');
        card.type = 'button';
        card.dataset.model = item.id;
        const copy = element('span', null, 'model-copy');
        copy.append(element('span', item.name, 'model-name'), element('span', item.metrics.map(metricName).join(window.TANOKAMI_I18N.en ? ', ' : '、'), 'model-detail'));
        const arrow = element('span', '→', 'card-arrow');
        arrow.setAttribute('aria-hidden', 'true');
        card.append(copy, arrow);
        card.addEventListener('click', () => selectModel(item));
        cards.append(card);
        count++;
      }
      if (cards.childElementCount) {
        const section = element('section', null, 'model-group');
        section.append(element('h3', category), cards);
        sections.push(section);
      }
    }
    byId('modelList').replaceChildren(...sections);
    const countText = window.TANOKAMI_I18N.en
      ? count + ' of ' + models.length + ' profiles'
      : count === models.length ? '全' + count + '件' : models.length + '件中' + count + '件';
    const showCount = () => { if (byId('modelCount').textContent !== countText) byId('modelCount').textContent = countText; };
    clearTimeout(countTimer);
    if (event?.type === 'input') countTimer = setTimeout(showCount, 250);
    else showCount();
    byId('searchEmpty').hidden = count > 0;
    const list = byId('drafts');
    list.replaceChildren();
    try {
      for (const item of readCandidates()) {
        if (group || !normalize(item.model).includes(normalize(query))) continue;
        const row = element('div', null, 'draft-row');
        const button = element('button', item.model, 'text-button');
        button.type = 'button';
        button.addEventListener('click', () => openCandidate(item));
        row.append(button, element('span', 'このブラウザーの候補・対応未確認'));
        list.append(row);
      }
    } catch {
      list.append(element('p', 'このブラウザーでは保存済みの候補を読み出せません。', 'muted'));
    }
  }

  function openCandidate(item) {
    editedModel = item ? item.model : '';
    byId('candidateTitle').textContent = item ? '候補の登録内容' : '型番を候補に追加';
    byId('candidateModel').value = item ? item.model : byId('modelSearch').value.trim();
    byId('candidateManual').value = item ? item.manual : '';
    byId('candidateError').textContent = '';
    byId('candidateMessage').textContent = '';
    byId('removeCandidate').hidden = !item;
    dialog.showModal();
  }

  function changeCandidate(remove) {
    const name = byId('candidateModel').value.trim();
    const manual = byId('candidateManual').value.trim();
    const error = byId('candidateError');
    if (!remove && !name) {
      error.textContent = '箱や本体の型番を入力してください。';
      byId('candidateModel').focus();
      return;
    }
    if (!remove && manual) {
      let url;
      try { url = new URL(manual); } catch { /* 入力欄に戻す */ }
      if (!url || !['http:', 'https:'].includes(url.protocol) || url.username || url.password) {
        error.textContent = '説明書の公開URLを http:// または https:// から入力してください。';
        byId('candidateManual').focus();
        return;
      }
    }
    try {
      const rows = readCandidates().filter(row => normalize(row.model) !== normalize(editedModel));
      if (!remove) {
        if (rows.some(row => normalize(row.model) === normalize(name))) {
          error.textContent = 'この型番はすでに候補にあります。一覧から登録内容を編集できます。';
          return;
        }
        rows.push({model: name, manual});
      }
      localStorage.setItem(draftKey, JSON.stringify(rows));
    } catch {
      error.textContent = '候補を保存できません。ブラウザーの保存設定や空き容量を確認してからやり直してください。';
      return;
    }
    byId('modelSearch').value = '';
    byId('modelGroup').value = '';
    dialog.close();
    filterModels();
    byId('candidateMessage').textContent = remove ? 'このブラウザーの候補から外しました。' : name + ' をこのブラウザーの候補に保存しました。';
    const saved = Array.from(byId('drafts').querySelectorAll('button')).find(button => button.textContent === name);
    (saved || byId('addCandidate')).focus();
  }

  const scenarios = {
    waiting: ['子機からの受信待ち', '本番では次の測定を待ちます。届かない場合は、子機の電源と接続を確認します。'],
    receiver: ['親機に接続できません', '親機のPCで受信機が起動しているか、同じネットワークにいるかを確認します。'],
    missing: ['子機は通信しています。測定値は欠測です', '電源を切ってセンサーの接続を見直し、次の測定を待ちます。']
  };

  function selectedKey() { return byId('metricChoice').value; }
  function unitFor(key) { return catalog.metric(key)?.unit || ''; }

  function sampleValue(key, index) {
    if (index === null || !samples[key]) return null;
    const series = samples[key];
    return series[cumulative.has(key) ? Math.min(index, series.length - 1) : index % series.length];
  }

  function displayReceipt(state) {
    const key = selectedKey();
    const ok = state === 'ok' && !!samples[key];
    byId('receipt').dataset.state = state;
    byId('receiptTitle').textContent = state === 'ok' ? 'サンプルを受信しました' : scenarios[state][0];
    byId('receiptHelp').textContent = !samples[key] ? 'この項目の数値見本は準備中です。' :
      ok ? sampleMetricName(key) + '（見本）' : scenarios[state][1];
    byId('sampleLine').hidden = !ok;
    byId('sampleValue').textContent = ok ? sampleValue(key, sampleHistory[sampleHistory.length - 1].index).toLocaleString(window.TANOKAMI_I18N?.locale || 'ja-JP') : '';
    byId('sampleUnit').textContent = ok ? unitFor(key) : '';
    byId('sampleNext').disabled = !samples[key];
    byId('sampleNext').textContent = ok ? '次のサンプルを受信' : 'サンプルを受信';
  }

  function renderHistory() {
    const key = selectedKey(), series = samples[key];
    byId('sampleHistory').hidden = !sampleHistory.length || !series;
    if (byId('sampleHistory').hidden) return;
    const unit = unitFor(key);
    const low = Math.min(0, ...series);
    const high = key === 'illuminance' ? 1000 : unit === '%' ? 100 : Math.max(1, ...series);
    const dots = [];
    const rows = sampleHistory.map((sample, index) => {
      const value = sampleValue(key, sample.index);
      if (value !== null) {
        const dot = element('span', null, 'sample-dot');
        dot.style.left = (100 * index / Math.max(1, sampleHistory.length - 1)) + '%';
        dot.style.bottom = (5 + 90 * (value - low) / (high - low)) + '%';
        dots.push(dot);
      }
      const row = element('tr');
      row.append(element('td', sample.time), element('td', value === null ? '欠測' : value.toLocaleString(window.TANOKAMI_I18N?.locale || 'ja-JP') + ' ' + unit));
      return row;
    });
    byId('metricHeading').textContent = sampleMetricName(key);
    byId('plotLabel').textContent = sampleMetricName(key) + ' · ' + low + '〜' + high + ' ' + unit + ' · 5分間隔';
    byId('plotArea').replaceChildren(...dots);
    const times = [element('span', sampleHistory[0].time)];
    if (sampleHistory.length > 1) times.push(element('span', sampleHistory[sampleHistory.length - 1].time));
    byId('plotTimes').replaceChildren(...times);
    byId('sampleRows').replaceChildren(...rows.reverse());
  }

  function recordSample(missing) {
    const minutes = 9 * 60 + sampleNumber * 5;
    const time = String(Math.floor(minutes / 60) % 24).padStart(2, '0') + ':' + String(minutes % 60).padStart(2, '0');
    sampleHistory.push({index: missing ? null : sampleNumber, time});
    sampleNumber++;
    if (sampleHistory.length > 6) sampleHistory.shift();
    renderHistory();
    displayReceipt(missing ? 'missing' : 'ok');
  }

  function updateSampleTarget() {
    const node = byId('nodeChoice').selectedOptions[0].textContent;
    byId('checkTarget').textContent = node + ' ／ ' + model.name;
  }

  function startCheck() {
    updateSampleTarget();
    byId('metricChoice').replaceChildren(...model.metrics.map(key => new Option(sampleMetricName(key), key)));
    byId('metricField').hidden = model.metrics.length === 1;
    sampleHistory.length = 0;
    sampleNumber = 0;
    renderHistory();
    document.querySelector('.troubleshooting').open = false;
    displayReceipt('waiting');
    goTo('check');
  }

  byId('metricChoice').addEventListener('change', () => {
    renderHistory();
    displayReceipt(byId('receipt').dataset.state);
  });
  byId('backChoose').addEventListener('click', () => {
    goTo('choose');
    Array.from(byId('modelList').querySelectorAll('[data-model]')).find(card => card.dataset.model === model.id)?.focus();
  });
  byId('restart').addEventListener('click', () => {
    byId('modelSearch').value = '';
    byId('modelGroup').value = '';
    filterModels();
    goTo('choose');
  });
  if (location.protocol === 'file:') byId('startCheck').addEventListener('click', startCheck);
  else {
    byId('startCheck').remove();
    byId('wire').append(document.querySelector('.troubleshooting'));
    document.querySelector('.step-track li:last-child').textContent = 'USBセットアップへ';
  }
  byId('backWire').addEventListener('click', () => goTo('wire'));
  byId('sampleNext').addEventListener('click', () => recordSample(false));
  document.querySelectorAll('[data-scenario]').forEach(button => button.addEventListener('click', () => {
    if (button.dataset.scenario === 'missing') recordSample(true);
    else displayReceipt(button.dataset.scenario);
  }));
  byId('modelSearch').addEventListener('input', filterModels);
  byId('modelGroup').addEventListener('change', filterModels);
  byId('addCandidate').addEventListener('click', () => openCandidate(null));
  byId('closeCandidate').addEventListener('click', () => dialog.close());
  byId('candidateForm').addEventListener('submit', event => { event.preventDefault(); changeCandidate(false); });
  byId('removeCandidate').addEventListener('click', () => changeCandidate(true));
  filterModels();
  const context = new URLSearchParams(location.hash.slice(1));
  if (context.get('transport') === 'lora') document.querySelector('input[name="guide-transport"][value="lora"]').checked = true;
  if (Object.hasOwn(loraPins.child, context.get('board'))) childBoard.value = context.get('board');
  if (Object.hasOwn(loraPins.gateway, context.get('gateway'))) gatewayBoard.value = context.get('gateway');
  const selectedModel = models.find(item => item.id === context.get('model'));
  if (selectedModel) {
    const placement = context.get('placement');
    if (Array.from(byId('nodeChoice').options).some(option => option.value === placement)) {
      byId('nodeChoice').value = placement;
    }
    selectModel(selectedModel);
  } else updateNavigation();
})();
