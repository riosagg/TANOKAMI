/* One physical unit can supply several measurements. The receiver applies them together. */
window.createSensorModelPicker = function (hooks) {
  'use strict';
  const local = location.protocol === 'file:';
  const api = window.TANOKAMI_SENSORS_API;
  const models = local ? window.TANOKAMI_MODELS : (api && api.models || []);
  const byId = new Map(models.map(m => [m.id, m]));
  const dialog = document.createElement('dialog');
  dialog.className = 'sensor-modal model-modal';
  dialog.id = 'modelDialog';
  dialog.setAttribute('aria-labelledby', 'modelTitle');
  dialog.innerHTML = `<form id="modelForm">
    <div class="modal-head"><div><h2 id="modelTitle">センサーを追加</h2><p id="modelNode"></p></div>
      <button type="button" class="modal-close" aria-label="閉じる" data-dismiss>×</button></div>
    <div class="modal-body">
      <div class="field" id="modelTargetField" hidden><label for="modelTarget">取り付ける子機</label><select id="modelTarget"></select></div>
      <div id="modelModes" role="group" aria-label="探し方">
        <button type="button" id="byMetric" aria-pressed="true">測定項目から</button>
        <button type="button" id="byModel" aria-pressed="false">型番から</button>
      </div>
      <section id="metricBrowser" aria-label="測りたい項目">
        <div class="metric-filters field">
          <input class="input" id="metricSearch" type="search" autocomplete="off" aria-label="測定項目を検索" placeholder="水分量、成分量、照度など">
          <select id="metricGroup" aria-label="測定項目の分類"></select>
        </div>
        <div id="metricList"></div>
        <p class="catalog-source" id="metricEmpty" role="status" hidden>該当する項目がありません。検索語や分類を変えてください。</p>
      </section>
      <div id="metricSelection" hidden><strong id="metricLabel"></strong><button type="button" class="mini-action" id="metricBack">選び直す</button></div>
      <div class="field" id="modelSearchField"><label for="modelSearch">型番・測定項目を検索</label><input class="input" id="modelSearch" type="search" autocomplete="off" placeholder="例　SHT31、照度、水温"></div>
      <div class="field" id="modelChoiceField"><label for="modelChoice" id="modelChoiceLabel">センサーの型番</label><select id="modelChoice" required></select></div>
      <p class="catalog-source" id="modelEmpty" role="status" hidden></p>
      <section class="model-details" id="modelDetails" hidden>
        <div><h3>登録する測定項目</h3><p id="modelMetrics"></p></div>
        <div id="modelInputs" class="modal-grid"></div>
        <div class="model-links">
          <a id="modelGuide" target="_blank" rel="noopener noreferrer">標準配線例を見る</a>
          <a id="modelSource" target="_blank" rel="noopener noreferrer">メーカーの資料を開く</a>
        </div>
      </section>
      <p class="modal-error" id="modelError" role="alert"></p>
    </div>
    <div class="modal-foot">
      <button type="button" class="mini-action" id="modelManual">新しい測定項目を作成</button>
      <button type="button" class="btn-soft" data-dismiss>キャンセル</button>
      <button type="submit" class="btn-primary" id="modelSave">この型番を追加</button></div></form>`;
  document.body.append(dialog);
  const el = id => dialog.querySelector('#' + id);
  const name = key => (hooks.type(key) || {}).name || key;
  const catalog = window.TanokamiSensorPicker;
  let mode = 'metric', selectedMetric = null;
  let node, editing = '', busy = false, justCreated = false;
  function modelOf(token) { return byId.get((token || '').split(',')[0]); }
  function modelParts() { return node ? node.sensors.filter(s => s.modelConfig) : []; }
  function capacity(n) {
    const installed = new Set(n.sensors.filter(p => p.modelConfig).map(p => p.modelConfig.split(',')[0]));
    const {max_models_per_device:max,legacy_max_models_per_device:legacy}=window.TANOKAMI_MODEL_CATALOG;
    const limit=local ? max : n.modelLimit ?? legacy;
    return {installed,limit,max,free:Math.max(0,limit-installed.size)};
  }
  function showCapacity() {
    const label = el('modelTargetField').hidden && node ? node.id : !hooks.nodes().length ? '最初の子機' : '';
    const slots = node && capacity(node);
    const note = slots ? '読み取り設定の空き ' + slots.free + ' / ' + slots.limit + '枠' : '';
    el('modelNode').textContent = [label,note,local ? 'デモ画面' : ''].filter(Boolean).join(' ・ ');
  }
  function capacityError(n, model) {
    if (!n) return '';
    const {installed,limit,max,free} = capacity(n);
    if (free || (installed.has(model.id) && installed.size<=limit)) return '';
    return limit<max ? '子機のファームを更新し、次の受信後にもう一度開いてください。'
      : '読み取り設定は子機1台につき' + limit + '枠までです。';
  }
  function collision(m, slot) {
    for (const part of modelParts()) {
      const other = modelOf(part.modelConfig);
      if (!other || other.id === m.id) continue;
      const otherSlot = Number(part.modelConfig.split('@')[0].split(',')[1]);
      if (window.TanokamiSensorCompatibility.conflicts(m, slot, other, otherSlot)) return other.name;
    }
    return '';
  }
  function field(label, input, id) {
    const wrap = document.createElement('div'), caption = document.createElement('label');
    wrap.className = 'field'; input.id = id; caption.htmlFor = id; caption.textContent = label;
    wrap.append(caption, input); el('modelInputs').append(wrap);
  }
  function details() {
    const m = byId.get(el('modelChoice').value);
    const needsTarget = !node && hooks.nodes().length > 0;
    el('modelError').classList.remove('show');
    el('modelInputs').replaceChildren();
    el('modelDetails').hidden = !m || needsTarget;
    el('modelSave').disabled = !m || busy || needsTarget;
    if (!m || needsTarget) {
      el('modelSave').textContent = '追加する';
      return;
    }
    const part = modelParts().find(p => modelOf(p.modelConfig) === m);
    const saved = part ? part.modelConfig.split('@')[0].split(',').map(Number) : [];
    el('modelSave').textContent = !hooks.nodes().length ? '子機の登録へ' : part ? '設定を保存' : selectedMetric ? '追加する' : 'この型番を追加';
    el('modelMetrics').parentElement.hidden = !!selectedMetric && m.metrics.length === 1;
    el('modelMetrics').textContent = m.metrics.map(key => catalog.metric(key)?.name || name(key)).join('、');
    el('modelGuide').href = catalog.guideURL(m, {node: node?.id});
    el('modelSource').hidden = !m.source.startsWith('https://');
    if (!el('modelSource').hidden) el('modelSource').href = m.source;
    let slot = null;
    if (m.port === 'sdi' || ['adc','loop'].includes(m.port)) {
      slot = document.createElement('select');
      const sdi = m.port === 'sdi';
      catalog.fillSlots(slot, m, collision, part ? saved[1] : undefined);
      field(sdi ? '計器のSDI-12アドレス' : 'ADS1115の入力端子', slot, 'modelSlot');
    }
    m.params.forEach((p, i) => {
      const input = document.createElement('input');
      input.type = 'number'; input.className = 'input'; input.step = 'any';
      input.min = p.min; input.max = p.max; input.required = true;
      if (part) input.value = saved[i + 2];
      field(p.label, input, 'modelParam' + i);
    });
    const other = collision(m, slot && slot.value !== '' ? Number(slot.value) : 0);
    const problem = capacityError(node, m) || (other
      ? other + 'と端子または測定項目が重なります。別の子機に接続してください。' : '');
    if (problem) {
      fail(problem);
      el('modelSave').disabled = true;
    }
  }
  function fill(preferred, reset = false) {
    const query = mode === 'model' ? el('modelSearch').value : '';
    const select = el('modelChoice'), groups = new Map();
    const previous = select.value;
    select.replaceChildren();
    for (const m of models) {
      if (selectedMetric && !m.metrics.includes(selectedMetric.key)) continue;
      if (editing && m.id !== editing || !catalog.modelMatches(m, query, name)) continue;
      if (!groups.has(m.group)) {
        const group = document.createElement('optgroup'); group.label = m.group;
        groups.set(m.group, group); select.append(group);
      }
      groups.get(m.group).append(new Option(m.name, m.id));
    }
    const multiple = selectedMetric && select.options.length > 1;
    el('modelChoiceLabel').textContent = multiple ? 'お手元のセンサーを選択' : selectedMetric ? '対応センサー' : 'センサーの型番';
    if (multiple) select.prepend(new Option('型番を選んでください', '', true, true));
    if (Array.from(select.options).some(o => o.value === preferred)) select.value = preferred;
    el('modelEmpty').hidden = select.options.length > 0;
    el('modelEmpty').textContent = models.length ? '該当する型番がありません。型番の一部や測定項目でも検索できます。' : '型番カタログを読み込めません。受信機への接続とバージョンを確認してください。';
    if (reset || select.value !== previous) details();
  }
  function drawMetrics() {
    const group = el('metricGroup').value;
    const installed = new Set((node?.sensors || []).map(s => s.type));
    const list = el('metricList');
    list.replaceChildren();
    let currentGroup, section;
    const items = catalog.measurements(hooks.types(), el('metricSearch').value);
    for (const item of items) {
      if (group && group !== item.group) continue;
      if (currentGroup !== item.group) {
        currentGroup = item.group;
        const heading = document.createElement('h3');
        heading.textContent = currentGroup;
        section = document.createElement('div');
        section.className = 'metric-grid';
        list.append(heading, section);
      }
      const button = document.createElement('button');
      button.type = 'button';
      button.dataset.metric = item.key;
      button.disabled = installed.has(item.key) || (!node && hooks.nodes().length > 0);
      const label = document.createElement('span'), meta = document.createElement('small');
      label.textContent = item.name;
      meta.textContent = installed.has(item.key) ? '登録済み' : item.unit;
      button.append(label, meta);
      button.onclick = () => {
        // A measurement never implies a product, even for a single matching model.
        // The soil driver already sends its fields; keep its salt channel opt-in.
        const canConfigure = models.some(m => m.driver !== 'soil' && m.metrics.includes(item.key));
        dialog.close();
        hooks.manual(node, item.key, canConfigure ? () => {
          showMode('metric', item);
          dialog.showModal();
          el('modelChoice').focus();
        } : null);
      };
      if (installed.has(item.key)) section.append(button);
      else section.insertBefore(button, section.querySelector(':disabled'));
    }
    el('metricEmpty').hidden = !!list.childElementCount;
    list.scrollTop = 0;
  }
  function showMode(next, item = null, preferred) {
    mode = next;
    selectedMetric = item;
    const browsing = mode === 'metric' && !item;
    el('modelModes').hidden = !!editing;
    el('byMetric').setAttribute('aria-pressed', String(mode === 'metric'));
    el('byModel').setAttribute('aria-pressed', String(mode === 'model'));
    el('metricBrowser').hidden = !browsing;
    el('metricSelection').hidden = !item;
    if (item) el('metricLabel').textContent = item.name + '　' + item.unit;
    el('modelSearchField').hidden = mode !== 'model' || !!editing;
    el('modelChoiceField').hidden = browsing;
    el('modelChoice').disabled = browsing || !!editing;
    el('modelSave').hidden = browsing;
    el('modelManual').hidden = !browsing || (!node && hooks.nodes().length > 0);
    if (browsing) {
      el('modelEmpty').hidden = true;
      el('modelChoice').replaceChildren();
      details();
      drawMetrics();
    } else fill(preferred, true);
  }
  el('byMetric').onclick = () => showMode('metric');
  el('byModel').onclick = () => { if (mode !== 'model') showMode('model'); };
  el('metricBack').onclick = () => {
    const key = selectedMetric.key;
    showMode('metric');
    [...el('metricList').querySelectorAll('button')].find(b => b.dataset.metric === key)?.focus();
  };
  el('metricSearch').oninput = drawMetrics;
  el('metricSearch').onkeydown = e => {
    if (e.key === 'Enter' && !e.isComposing) {
      e.preventDefault();
      el('metricList').querySelector('button:enabled')?.focus();
    }
  };
  el('metricGroup').onchange = drawMetrics;
  function fail(message) { el('modelError').textContent = message; el('modelError').classList.add('show'); }
  function open(n, token, preferred) {
    if (preferred != null && !byId.has(preferred)) {
      window.showToast(models.length ? 'この型番は受信機のカタログにありません。' : '型番カタログを読み込めません。受信機への接続を確認してください。');
      return;
    }
    node = n; editing = token && token.split(',')[0] || ''; justCreated = false;
    const available = hooks.nodes();
    const showTarget = !editing && (available.length > 1 || (!node && available.length > 0));
    el('modelTargetField').hidden = !showTarget;
    const target = el('modelTarget');
    target.replaceChildren(new Option('子機を選んでください', ''), ...available.map(n => new Option([n.id, n.bed].filter(Boolean).join(' ／ '), n.id)));
    target.value = node ? node.id : '';
    el('modelTitle').textContent = editing ? '型番の設定' : 'センサーを追加';
    showCapacity();
    el('modelSearch').value = ''; el('modelSearch').disabled = !!editing;
    el('metricSearch').value = '';
    const items = catalog.measurements(hooks.types());
    const groups = new Set(items.map(item => item.group));
    el('metricGroup').replaceChildren(new Option('すべて（' + items.length + '項目）', ''), ...Array.from(groups, group => new Option(group, group)));
    showMode(editing || preferred ? 'model' : 'metric', null, editing || preferred);
    dialog.showModal();
    if (showTarget && !node) target.focus();
  }
  el('modelTarget').onchange = () => {
    node = hooks.nodes().find(n => n.id === el('modelTarget').value);
    showCapacity();
    justCreated = false;
    showMode(mode, null, el('modelChoice').value);
  };
  dialog.addEventListener('cancel', event => { if (busy) event.preventDefault(); });
  dialog.querySelectorAll('[data-dismiss]').forEach(b => b.onclick = () => dialog.close());
  el('modelManual').onclick = () => {
    dialog.close();
    hooks.createMetric(node, el('metricSearch').value.trim());
  };
  el('modelSearch').oninput = () => fill(el('modelChoice').value);
  el('modelSearch').onkeydown = e => { if (e.key === 'Enter' && !e.isComposing) { e.preventDefault(); el('modelChoice').focus(); } };
  el('modelChoice').onchange = details;
  el('modelInputs').addEventListener('input', () => {
    if (el('modelParam1')) el('modelParam1').setCustomValidity('');
  });
  async function save(n, m, payload) {
    const limit = capacityError(n, m);
    if (limit) throw Error(limit);
    const conflict = collision(m, payload.slot);
    if (conflict) throw Error(conflict + 'と端子または測定項目が重なります。');
    const token = local ? [m.id, payload.slot, ...payload.params].join(',') : (await api.configureModel(n.id, m.id, payload)).config;
    m.metrics.forEach(key => {
      let p = n.sensors.find(s => s.type === key);
      if (!p) { p = {type: key}; n.sensors.push(p); }
      if (p.modelConfig !== token) {
        delete (n.values || {})[key]; delete (n.sensorTimes || {})[key];
      }
      p.modelConfig = token;
    });
    hooks.render(n.id);
    window.showToast(local ? '型番を追加しました（デモ）' : '設定を保存しました。次の子機通信で反映されます。');
  }
  el('modelForm').onsubmit = async e => {
    e.preventDefault();
    const m = byId.get(el('modelChoice').value);
    if (!m || busy || el('modelSave').disabled) return;
    const payload = {slot: Number(el('modelSlot') ? el('modelSlot').value : 0), params: m.params.map((_, i) => el('modelParam' + i).valueAsNumber)};
    const [first, second] = payload.params;
    const error = m.driver === 'loop' && first >= second ? '20 mAの値を4 mAの値より大きくしてください。' :
      m.driver === 'level' && second > first - 21 ? '満水時もセンサー面から21 cm以上空けてください。' : '';
    if (error) {
      const input = el('modelParam1');
      input.setCustomValidity(error);
      input.reportValidity();
      return;
    }
    if (!node) {
      dialog.close();
      hooks.newNode(m.metrics, n => {
        open(n, null, m.id);
        if (el('modelSlot')) el('modelSlot').value = String(payload.slot);
        payload.params.forEach((value, i) => { el('modelParam' + i).value = value; });
        justCreated = true;
        el('modelForm').requestSubmit();
      });
      return;
    }
    busy = true; el('modelSave').disabled = true;
    el('modelForm').inert = true;
    try {
      await save(node, m, payload);
      dialog.close();
    } catch (err) {
      el('modelForm').inert = false;
      fail((justCreated ? '子機は登録済みです。型番の設定を保存できませんでした。' : '') + err.message);
    } finally {
      busy = false; el('modelForm').inert = false; el('modelSave').disabled = false;
      if (dialog.open) el('modelSave').focus();
    }
  };
  function fromGuide() {
    if (busy) return;
    const url = new URL(location.href);
    const selection = new URLSearchParams(url.hash.slice(1));
    const available = hooks.nodes();
    const source = available.find(n => n.id === selection.get('node'));
    if (source) hooks.render(source.id);
    if (selection.has('model')) {
      const target = source || (!selection.has('node') && available.length === 1 ? available[0] : null);
      open(target, null, selection.get('model'));
      selection.delete('model');
    } else if (selection.has('new-metric')) {
      const key = selection.get('new-metric');
      hooks.newNode(hooks.type(key) ? key : null, null);
      selection.delete('new-metric');
    } else return;
    url.hash = selection.toString();
    history.replaceState(history.state, '', url);
  }
  window.addEventListener('hashchange', fromGuide);
  return {
    modelOf,
    open, fromGuide,
    async remove(n, token) {
      const m = modelOf(token);
      if (!m) throw Error('登録されている型番が見つかりません。');
      if (!local) await api.configureModel(n.id, m.id, null);
      n.sensors = n.sensors.filter(p => p.modelConfig !== token);
      hooks.render(); window.showToast(m.name + 'を外しました' + (local ? '（デモ）' : ''));
    }
  };
};
