(function () {
  if (window.TANOKAMI_LOAD_FAILED) return;
  if (location.protocol !== 'file:' && !window.TANOKAMI_SENSORS_API?.live) return window.tanokamiReceiverError();
  var unitDefs = Object.assign(Object.create(null), {
    pct: { label: '%', kind: 'pct', dec: 1 },
    c: { label: '°C', kind: 'temp', dec: 1 },
    f: { label: '°F', kind: 'temp', dec: 1 },
    us: { label: 'µS/cm', kind: 'ec', dec: 0 },
    ms: { label: 'mS/cm', kind: 'ec', dec: 2 },
    mgkg: { label: 'mg/kg', kind: 'mass', dec: 0 },
    ppm: { label: 'ppm', kind: 'mass', dec: 0 },
    none: { label: '単位なし', kind: 'none', dec: 1 }
  });
  var unitChoices = ['pct', 'c', 'f', 'us', 'ms', 'mgkg', 'ppm', 'none'];
  var picker = window.TanokamiSensorPicker;
  var sensorTypes = picker.types(window.TANOKAMI_DATA.sensorTypes, !!window.TANOKAMI_LIVE, unitDefs);
  var TODAY = window.TANOKAMI_TODAY || window.TANOKAMI_DATA.today;
  var profiles = window.TANOKAMI_LIVE ? Object.create(null) : {
    spinach: { label: 'ほうれん草', required: ['moist', 'temp', 'ph'], recommended: ['ec'], ranges: { moist: [30, 35], temp: [15, 22], ph: [6.3, 7.0], ec: [300, 600] } },
    komatsuna: { label: '小松菜', required: ['moist', 'temp'], recommended: ['ph', 'ec'], ranges: { moist: [30, 38], temp: [15, 22], ph: [6.0, 7.0], ec: [300, 700] } },
    lettuce: { label: 'リーフレタス', required: ['moist', 'temp', 'ec'], recommended: ['ph'], ranges: { moist: [35, 45], temp: [15, 22], ph: [6.0, 7.0], ec: [400, 800] } }
  };
  var nodes = window.TANOKAMI_DATA.nodes.map(function (n) { return JSON.parse(JSON.stringify(n)); });
  var seedHistory = {
    'node-01': [
      { date: '2026-09-12', types: ['moist', 'temp', 'ph', 'ec'], by: '佐藤', note: '定期校正。全センサーのゼロ点を確認。' },
      { date: '2026-06-18', types: ['ph', 'ec'], by: '鈴木', note: 'pH・ECを追加校正。標準液で確認。' },
      { date: '2026-03-12', types: ['moist', 'temp', 'ph', 'ec'], by: '佐藤', note: '春季点検。' }
    ],
    'node-02': [
      { date: '2026-09-12', types: ['moist', 'temp', 'ph', 'ec'], by: '佐藤', note: '定期校正。' },
      { date: '2026-05-30', types: ['moist', 'temp', 'ph', 'ec'], by: '鈴木', note: '全種を再校正。' }
    ],
    'node-03': [
      { date: '2026-10-02', types: ['moist', 'temp', 'ph', 'ec'], by: '鈴木', note: '定期校正。pH電極を清掃。' },
      { date: '2026-06-10', types: ['moist', 'temp', 'ph', 'ec'], by: '佐藤', note: '全種を確認。' },
      { date: '2026-03-01', types: ['ph', 'ec'], by: '鈴木', note: 'pH・ECのみ再校正。' }
    ],
    'node-04': [
      { date: '2026-08-28', types: ['moist', 'temp', 'ph'], by: '佐藤', note: '通信途絶前の最終校正。' },
      { date: '2026-04-18', types: ['moist', 'temp', 'ph'], by: '鈴木', note: '定期点検。' }
    ],
    'node-05': [
      { date: '2026-09-20', types: ['moist', 'temp', 'ph', 'ec'], by: '佐藤', note: '定期校正。' },
      { date: '2026-05-22', types: ['moist', 'temp', 'ph', 'ec'], by: '鈴木', note: '電池交換後に再校正。' }
    ],
    'node-06': [
      { date: '2026-09-20', types: ['moist', 'temp'], by: '鈴木', note: '水分・地温を校正。' },
      { date: '2026-04-10', types: ['moist', 'temp'], by: '佐藤', note: '設置時チェック。' }
    ]
  };
  // デモ時のみサンプル履歴を使う。実データ時は API の校正履歴（sensors-live.js が差し込む）をそのまま使う。
  if (!window.TANOKAMI_LIVE) {
    nodes.forEach(function (n) { n.history = (seedHistory[n.id] || []).slice(); });
  }
  if (window.TANOKAMI_LIVE) {
    nodes.forEach(function (n) { n.history = (n.history || []).slice(); });
    var livePill = document.querySelector('.demo-pill');
    if (livePill) livePill.textContent = '実データ';
    var liveFoot = document.querySelector('.footer-left span:not(.demo-pill)');
    if (liveFoot) liveFoot.textContent = '構成・校正履歴はAPIの保存内容。測定値は最終受信値です。';
  }
  var requestedNode = new URLSearchParams(window.location.search).get('node') || '';
  var selectedNode = nodeById(requestedNode) || nodeById(requestedNode.replace(/^soil-/, ''));
  var selectedId = selectedNode ? selectedNode.id : 'node-01';
  const setupGuide = document.getElementById('setupGuide');
  const guidePath = setupGuide.getAttribute('href');
  var pendingPart = null;
  var previewCrop = 'spinach';
  var pendingDelete = null;
  var editTypeKey = null;
  var partMode = 'add';
  var partTypeKey = null;
  var rowsEl = document.getElementById('sensorRows');
  var emptyEl = document.getElementById('sensorEmpty');
  var searchEl = document.getElementById('sensorSearch');
  var filterCrop = document.getElementById('filterCrop');
  var filterStatus = document.getElementById('filterStatus');
  var filterSensor = document.getElementById('filterSensor');

  function esc(value) {
    return String(value).replace(/[&<>"']/g, function (ch) {
      return ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[ch];
    });
  }
  function sensor(type, depth, cal, note) { return {type: type, depth: depth || '', cal: cal || '', note: note || ''}; }
  function typeByKey(key) { return sensorTypes.filter(function (t) { return t.key === key; })[0]; }
  function nodeById(id) { return nodes.filter(function (n) { return n.id === id; })[0]; }
  function profileOf(node) { return profiles[node.crop]; }
  function sensorOf(node, key) { return node.sensors.filter(function (s) { return s.type === key; })[0]; }
  function hasSensor(node, key) { return node.sensors.some(function (s) { return s.type === key; }); }
  function missingRequired(node, profile) { return profile.required.filter(function (k) { return !hasSensor(node, k); }); }
  function missingRecommended(node, profile) { return profile.recommended.filter(function (k) { return !hasSensor(node, k); }); }
  function dateMs(value) {
    var p = value.split('-').map(Number);
    return Date.UTC(p[0], p[1] - 1, p[2]);
  }
  function latestCalibrationDate(current, recorded) {
    return /^\d{4}-\d{2}-\d{2}$/.test(current) && current > recorded ? current : recorded;
  }
  function calState(sensor, type) {
    if (!type.calDays || !/^\d{4}-\d{2}-\d{2}$/.test(sensor.cal || '')) return null;
    var dueMs = dateMs(sensor.cal) + (type.calDays || 180) * 86400000;
    return { over: Math.floor((dateMs(TODAY) - dueMs) / 86400000) };
  }
  function nodeCalSummary(node) {
    var worst = null;
    var remain = null;
    node.sensors.forEach(function (s) {
      var t = typeByKey(s.type);
      if (!t) return;
      var state = calState(s, t);
      if (!state) return;
      if (state.over > 0) {
        if (!worst || state.over > worst.over) worst = { type: t, over: state.over };
      } else {
        var left = -state.over;
        if (remain === null || left < remain) remain = left;
      }
    });
    return { worst: worst, remain: remain };
  }
  function calNoteMarkup(node) {
    var state = nodeCalSummary(node);
    if (state.worst) return '<span class="cal-note warn">' + esc(state.worst.type.name) + ' ' + state.worst.over + '日超過</span>';
    if (state.remain !== null) return '<span class="cal-note">あと' + state.remain + '日</span>';
    return '';
  }
  function needsCheck(node) { return node.status === 'offline' || missingRequired(node, profileOf(node)).length > 0 || !!nodeCalSummary(node).worst; }
  function renderCalSummary() {
    var count = nodes.filter(function (n) { return nodeCalSummary(n).worst; }).length;
    var el = document.getElementById('calCount');
    el.textContent = '校正期限切れ ' + count + '台';
    el.classList.toggle('show', count > 0);
  }
  function unitLabel(type) {
    var u = unitDefs[type.unit];
    return u && u.kind !== 'none' ? u.label : '';
  }
  function typeMetaText(type) {
    return (unitLabel(type) || '単位なし') + (type.calDays ? ' ・ 校正' + type.calDays + '日' : ' ・ 校正は機種の指定に従う');
  }
  function trimNum(value, decimals) {
    var s = value.toFixed(decimals);
    if (s.indexOf('.') !== -1) s = s.replace(/0+$/, '').replace(/\.$/, '');
    return s;
  }
  function convertedValue(type, base) {
    var u = unitDefs[type.unit];
    if (u.kind === 'temp' && type.unit === 'f') return base * 9 / 5 + 32;
    if (u.kind === 'ec' && type.unit === 'ms') return base / 1000;
    return base;
  }
  function fmtReading(type, base) {
    if (base === null || base === undefined || !isFinite(base)) return '—';
    var u = unitDefs[type.unit];
    var n = trimNum(convertedValue(type, base), u.dec);
    return u.kind === 'none' ? n : n + ' ' + u.label;
  }
  function fmtRange(type, min, max) {
    var u = unitDefs[type.unit];
    var a = trimNum(convertedValue(type, min), u.dec);
    var b = trimNum(convertedValue(type, max), u.dec);
    return u.kind === 'none' ? a + '–' + b : a + '–' + b + ' ' + u.label;
  }
  function shortDate(value) {
    if (!value) return '—';
    var parts = value.split('-');
    return parts.length === 3 ? parts[1] + '/' + parts[2] : value;
  }
  function dateStr(ms) { return new Date(ms).toISOString().slice(0, 10); }
  function historyTypeNames(types) {
    return (types || []).map(function (k) {
      var t = typeByKey(k);
      return t ? t.name : k;
    }).join('・');
  }
  function sortedHistory(node) {
    return (node.history || []).slice().sort(function (a, b) { return dateMs(b.date) - dateMs(a.date); });
  }
  function sensorChip(type, cls) {
    var unit = unitLabel(type);
    const name = window.TANOKAMI_I18N.t(type.name);
    return '<span class="sensor-chip ' + (cls || '') + '">' + esc(name) + (unit ? ' ' + esc(unit) : '') + '</span>';
  }
  function nextId() {
    var max = 0;
    nodes.forEach(function (n) { var num = parseInt(n.id.replace(/[^0-9]/g, ''), 10); if (num > max) max = num; });
    return 'node-' + String(max + 1).padStart(2, '0');
  }
  function statusMarkup(node) {
    if (node.quality === '未受信') return '<span class="sensor-row-status">受信待ち</span>';
    if (node.status === 'offline') return '<span class="sensor-row-status warn"><i class="dot warn"></i>通信停止</span>';
    if (needsCheck(node)) return '<span class="sensor-row-status warn"><i class="dot warn"></i>要確認</span>';
    return '<span class="sensor-row-status"><i class="dot live"></i>正常</span>';
  }
  function rowChips(node) {
    var p = profileOf(node);
    return sensorTypes.map(function (t) {
      if (hasSensor(node, t.key)) return sensorChip(t, '');
      if (p.required.indexOf(t.key) !== -1) return '<span class="sensor-chip missing">' + esc(t.name) + ' 未搭載</span>';
      return '';
    }).join('');
  }
  function renderFilterOptions() {
    var current = filterSensor.value;
    filterSensor.innerHTML = '<option value="all">センサー: すべて</option>' + sensorTypes.map(function (t) {
      return '<option value="' + esc(t.key) + '">' + esc(t.name) + '</option>';
    }).join('');
    filterSensor.value = sensorTypes.some(function (t) { return t.key === current; }) ? current : 'all';
  }
  function visibleNodes() {
    var q = searchEl.value.trim().toLowerCase();
    var crop = filterCrop.value;
    var status = filterStatus.value;
    var sensor = filterSensor.value;
    return nodes.filter(function (n) {
      var hay = (n.id + ' ' + n.bed + ' ' + profiles[n.crop].label).toLowerCase();
      if (q && hay.indexOf(q) === -1) return false;
      if (crop !== 'all' && n.crop !== crop) return false;
      if (sensor !== 'all' && !hasSensor(n, sensor)) return false;
      if (status !== 'all' && n.quality === '未受信') return false;
      if (status === 'offline' && n.status !== 'offline') return false;
      if (status === 'check' && !needsCheck(n)) return false;
      if (status === 'normal' && (needsCheck(n) || n.status === 'offline')) return false;
      return true;
    });
  }
  function renderRows() {
    var list = visibleNodes();
    document.getElementById('sensorCount').textContent = list.length + '台';
    document.getElementById('listCount').textContent = nodes.length + '台';
    renderCalSummary();
    emptyEl.classList.toggle('show', list.length === 0);
    emptyEl.querySelector('strong').textContent = nodes.length ? '条件に合う子機がありません' : '子機はまだ登録されていません';
    emptyEl.querySelector('span').textContent = nodes.length ? '検索や絞り込みを変更してください。' :
      window.TANOKAMI_LIVE ? '初めての子機は「センサーを追加」から登録できます。子機が送信した後は「最新値を更新」を押してください。' : '「センサーを追加」から始められます。';
    rowsEl.innerHTML = list.map(function (n) {
      var p = profileOf(n);
      return '<tr class="sensor-row' + (n.id === selectedId ? ' is-selected' : '') + '" data-id="' + esc(n.id) + '" tabindex="0">' +
        '<td data-label="子機"><span class="node-cell">' + esc(n.id) + '</span></td>' +
        '<td data-label="ベッド・作物"><p class="bed-name">' + esc(n.bed) + '</p><p class="bed-sub">' + esc(p.label) + '</p></td>' +
        '<td data-label="搭載センサー"><div class="sensor-chips">' + rowChips(n) + '</div></td>' +
        '<td data-label="状態">' + statusMarkup(n) + '</td>' +
        '<td data-label="最終校正"><div class="cal-cell"><span class="sensor-cal">' + esc(n.cal) + '</span>' + calNoteMarkup(n) + '</div></td>' +
        '<td data-label="操作"><div class="row-actions"><button class="row-action" type="button" data-edit="' + esc(n.id) + '">編集</button><button class="row-action danger" type="button" data-del="' + esc(n.id) + '">削除</button></div></td>' +
        '</tr>';
    }).join('');
    rowsEl.querySelectorAll('.sensor-row').forEach(function (row) {
      row.addEventListener('click', function (event) {
        if (event.target.closest('button')) return;
        selectedId = row.getAttribute('data-id');
        renderRows(); renderDetail();
      });
      row.addEventListener('keydown', function (event) {
        if (event.key === 'Enter' || event.key === ' ') {
          event.preventDefault();
          selectedId = row.getAttribute('data-id');
          renderRows(); renderDetail();
          var next = rowsEl.querySelector('.sensor-row.is-selected');
          if (next) next.focus();
        }
      });
    });
    rowsEl.querySelectorAll('[data-edit]').forEach(function (btn) {
      btn.addEventListener('click', function () { openSensorDialog(btn.getAttribute('data-edit')); });
    });
    rowsEl.querySelectorAll('[data-del]').forEach(function (btn) {
      btn.addEventListener('click', function () { openDelete(btn.getAttribute('data-del')); });
    });
  }
  function renderDetail() {
    var n = nodeById(selectedId) || nodes[0];
    setupGuide.setAttribute('href', guidePath + (n ? '#' + new URLSearchParams({node: n.id}) : ''));
    document.querySelector('.sensor-detail-card').hidden = !n;
    if (!n) return;
    selectedId = n.id;
    const updateButton = document.getElementById('sensorFirmware');
    if (updateButton && window.TANOKAMI_LIVE && window.openFirmwareUpdate) {
      updateButton.hidden=false;
      updateButton.onclick=()=>window.openFirmwareUpdate(n.id);
    }
    const otaButton = document.getElementById('sensorOTA');
    if (otaButton && window.TANOKAMI_LIVE && window.openWifiUpdate && window.tanokamiRequest) {
      otaButton.hidden=false;
      otaButton.onclick=()=>window.openWifiUpdate(n.id);
    }
    const historyButton = document.getElementById('sensorHistory');
    if (historyButton && window.TANOKAMI_LIVE) {
      historyButton.hidden=false;
      historyButton.onclick=()=>openSensorHistory(n.id);
    }
    const pinButton = document.getElementById('sensorPins');
    if (pinButton && window.TANOKAMI_LIVE && window.openSensorPins) {
      pinButton.hidden=false;
      pinButton.onclick=()=>window.openSensorPins(n.id);
    }
    var p = profileOf(n);
    var req = missingRequired(n, p);
    var rec = missingRecommended(n, p).filter(function (k) { return req.indexOf(k) === -1; });
    var cal = nodeCalSummary(n).worst;
    document.getElementById('sensorDetailTitle').textContent = n.id;
    document.getElementById('sensorDetailSub').textContent = n.bed + ' ・ ' + p.label + ' ・ 最終受信 ' + n.time +
      (n.intervalSource === 'device' && n.intervalMinutes
        ? ' ・ 受信間隔 ' + n.intervalMinutes + '分（子機の申告）'
        : '');
    document.getElementById('metaDepth').textContent = n.depth;
    document.getElementById('metaCal').textContent = n.cal;
    document.getElementById('metaBattery').textContent = n.battery;
    document.getElementById('metaSignal').textContent = n.signal;
    var state = document.getElementById('sensorDetailState');
    var warn = n.status === 'offline' || req.length > 0 || !!cal;
    state.className = 'device-state' + (warn ? ' warn' : '');
    var stateIco = warn
      ? '<svg class="status-ico small" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M12 3l9 18H3z"/><path d="M12 9v5"/><circle cx="12" cy="17" r=".9"/></svg>'
      : '<svg class="status-ico small" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><circle cx="12" cy="12" r="9"/><path d="M8 12l3 3 5-6"/></svg>';
    state.innerHTML = n.quality === '未受信' ? '受信待ち' :
      stateIco + (n.status === 'offline' ? '通信停止' : ((req.length || cal) ? '要確認' : '正常'));
    var order = sensorTypes.map(function (t) { return t.key; });
    var installed = n.sensors.slice().sort(function (a, b) {
      return order.indexOf(a.type) - order.indexOf(b.type);
    });
    document.getElementById('installedCount').textContent = installed.length;
    document.getElementById('sensorInstalled').innerHTML = installed.map(function (s) {
      var t = typeByKey(s.type);
      if (!t) return '';
      var measuredAt = n.sensorTimes && n.sensorTimes[s.type];
      var when = measuredAt ? new Date(measuredAt).toLocaleString(window.TANOKAMI_I18N?.locale || 'ja-JP', {month: 'numeric', day: 'numeric', hour: '2-digit', minute: '2-digit'}) + ' 測定' : '';
      var val = '受信待ち';
      if (n.time !== '—' && n.values && Object.hasOwn(n.values, s.type)) {
        val = n.values[s.type] == null ? '欠測' : fmtReading(t, n.values[s.type]);
      }
      var model = modelPicker.modelOf(s.modelConfig);
      if (model && !measuredAt && window.TANOKAMI_LIVE) val = '受信待ち';
      var st = calState(s, t);
      var over = st && st.over > 0 ? st.over : 0;
      return '<div class="installed-row">' +
        '<span class="installed-name">' + esc(t.name) + '</span>' +
        '<span class="installed-meta' + (over ? ' warn' : '') + '">' + esc([s.reader ? window.TanokamiProbe.describe(s.reader) : model && model.name, s.depth, s.cal && s.cal !== '—' ? shortDate(s.cal) : '', when].filter(function (v) { return v && v !== '—'; }).join(' ・ ')) + (over ? ' ・ ' + over + '日超過' : '') + '</span>' +
        '<span class="installed-value">' + esc(val) + '</span>' +
        '<div class="installed-actions">' +
          '<button class="mini-action" type="button" data-part-edit="' + esc(s.type) + '">編集</button>' +
          '<button class="mini-action danger" type="button" data-part-del="' + esc(s.type) + '">外す</button>' +
        '</div>' +
      '</div>';
    }).join('');
    document.querySelectorAll('[data-part-edit]').forEach(function (btn) {
      btn.addEventListener('click', function () { openPartDialog('edit', btn.getAttribute('data-part-edit')); });
    });
    document.querySelectorAll('[data-part-del]').forEach(function (btn) {
      btn.addEventListener('click', function () { openPartRemove(btn.getAttribute('data-part-del')); });
    });
    var gap = document.getElementById('sensorGap');
    gap.hidden = !p.required.length && !p.recommended.length && !cal;
    if (req.length) {
      gap.className = 'sensor-gap';
      gap.textContent = '必須センサーが未搭載: ' + req.map(function (k) { var t = typeByKey(k); return t ? t.name : k; }).join('、') + '。作物プロファイルを確認してください。';
    } else if (rec.length) {
      gap.className = 'sensor-gap';
      gap.textContent = '推奨センサーが未搭載: ' + rec.map(function (k) { var t = typeByKey(k); return t ? t.name : k; }).join('、') + '。必須は満たしています。' + (cal ? ' 校正期限切れ: ' + cal.type.name + '（' + cal.over + '日超過）。' : '');
    } else if (cal) {
      gap.className = 'sensor-gap';
      gap.textContent = '校正期限切れ: ' + cal.type.name + '（' + cal.over + '日超過）。校正記録と機器の説明書を確認してください。';
    } else {
      gap.className = 'sensor-gap ok';
      gap.textContent = '設定した必須・推奨の項目はすべて登録済みです。';
    }
    renderCalHistory(n);
  }
  function renderCalHistory(node) {
    var hist = sortedHistory(node);
    document.getElementById('calHistoryCount').textContent = hist.length + '件';
    document.getElementById('openCalHistoryBtn').hidden = hist.length === 0;
    var list = document.getElementById('calHistoryList');
    if (!hist.length) {
      list.innerHTML = '<p class="cal-history-empty">この子機の校正記録はまだありません。</p>';
      return;
    }
    list.innerHTML = hist.slice(0, 2).map(function (e) {
      var types = historyTypeNames(e.types);
      return '<div class="cal-history-row" title="' + esc(e.date + ' ・ ' + types + ' ・ ' + e.by + (e.note ? ' ・ ' + e.note : '')) + '">' +
        '<span class="cal-history-date">' + esc(e.date) + '</span>' +
        '<span class="cal-history-types">' + esc(types) + '</span>' +
        '<span class="cal-history-by">' + esc(e.by) + '</span>' +
      '</div>';
    }).join('');
  }
  var CROP_STORE_KEY = 'tanokami.customCrops.v1';
  var cropRangeFields = [
    ['moist', 'cropMoistMin', 'cropMoistMax'],
    ['temp', 'cropTempMin', 'cropTempMax'],
    ['ph', 'cropPhMin', 'cropPhMax'],
    ['ec', 'cropEcMin', 'cropEcMax']
  ];
  function readCustomCrops() {
    try {
      var raw = window.localStorage.getItem(CROP_STORE_KEY);
      if (!raw) return [];
      var list = JSON.parse(raw);
      return Array.isArray(list) ? list : [];
    } catch (e) { return []; }
  }
  function loadCustomCrops() {
    readCustomCrops().forEach(function (c) {
      if (!c || !c.id || !c.label || profiles[c.id]) return;
      var req = (c.required || []).filter(function (k) { return typeByKey(k); });
      if (!req.length) req = ['moist', 'temp'];
      var ranges = {};
      Object.keys(c.ranges || {}).forEach(function (k) {
        var pair = c.ranges[k];
        if (pair && isFinite(pair[0]) && isFinite(pair[1]) && pair[0] < pair[1]) ranges[k] = [Number(pair[0]), Number(pair[1])];
      });
      profiles[c.id] = {
        label: String(c.label).slice(0, 12),
        required: req,
        recommended: (c.recommended || []).filter(function (k) { return typeByKey(k) && req.indexOf(k) === -1; }),
        ranges: ranges,
        custom: true
      };
    });
  }
  function saveCustomCrops() {
    try {
      var list = Object.keys(profiles).filter(function (k) { return profiles[k].custom; }).map(function (k) {
        var p = profiles[k];
        return { id: k, label: p.label, required: p.required, recommended: p.recommended, ranges: p.ranges };
      });
      window.localStorage.setItem(CROP_STORE_KEY, JSON.stringify(list));
    } catch (e) {}
  }
  function cropKeys() { return Object.keys(profiles); }
  function renderCropTabs() {
    var tabs = document.getElementById('cropTabs');
    if (window.TANOKAMI_LIVE) tabs.replaceChildren();
    else tabs.querySelectorAll('[data-crop-custom]').forEach(function (el) { el.remove(); });
    cropKeys().forEach(function (key) {
      if (!profiles[key].custom && !profiles[key].remote) return;
      var btn = document.createElement('button');
      btn.type = 'button';
      btn.setAttribute('data-crop', key);
      btn.setAttribute('data-crop-custom', '1');
      btn.textContent = profiles[key].label;
      tabs.appendChild(btn);
    });
  }
  function renderCropFilterOptions() {
    var current = filterCrop.value;
    filterCrop.innerHTML = '<option value="all">作物: すべて</option>' + cropKeys().map(function (key) {
      return '<option value="' + esc(key) + '">' + esc(profiles[key].label) + '</option>';
    }).join('');
    filterCrop.value = profiles[current] ? current : 'all';
  }
  function renderCropSelect(preferred) {
    var sel = document.getElementById('sensorCrop');
    var cur = preferred || sel.value;
    sel.innerHTML = cropKeys().map(function (key) {
      return '<option value="' + esc(key) + '">' + esc(profiles[key].label) + '</option>';
    }).join('');
    sel.value = profiles[cur] ? cur : cropKeys()[0];
  }
  function syncCropChecks() {
    var req = Array.from(document.querySelectorAll('#cropRequiredChecks input:checked')).map(function (cb) { return cb.value; });
    document.querySelectorAll('#cropRecommendedChecks input').forEach(function (cb) {
      var clash = req.indexOf(cb.value) !== -1;
      if (clash) cb.checked = false;
      cb.disabled = clash;
      cb.closest('.check-item').classList.toggle('is-disabled', clash);
    });
  }
  function setCropRange(minId, maxId, pair) {
    document.getElementById(minId).value = pair ? pair[0] : '';
    document.getElementById(maxId).value = pair ? pair[1] : '';
  }
  function openCropDialog() {
    hideError('cropError');
    document.getElementById('cropName').value = '';
    document.getElementById('cropRequiredChecks').innerHTML = sensorTypes.map(function (t) {
      var on = !window.TANOKAMI_LIVE && (t.key === 'moist' || t.key === 'temp');
      return '<label class="check-item"><input type="checkbox" name="cropRequired" value="' + esc(t.key) + '"' + (on ? ' checked' : '') + '>' + esc(t.name) + '</label>';
    }).join('');
    document.getElementById('cropRecommendedChecks').innerHTML = sensorTypes.map(function (t) {
      var on = !window.TANOKAMI_LIVE && (t.key === 'ph' || t.key === 'ec');
      return '<label class="check-item"><input type="checkbox" name="cropRecommended" value="' + esc(t.key) + '"' + (on ? ' checked' : '') + '>' + esc(t.name) + '</label>';
    }).join('');
    var defaults = window.TANOKAMI_LIVE ? {} : { moist: [30, 35], temp: [15, 22], ph: [6.3, 7.0], ec: [300, 600] };
    cropRangeFields.forEach(function (f) {
      setCropRange(f[1], f[2], defaults[f[0]]);
      document.getElementById(f[1]).classList.remove('is-error');
      document.getElementById(f[2]).classList.remove('is-error');
    });
    syncCropChecks();
    document.getElementById('cropDialog').showModal();
    document.getElementById('cropName').focus();
  }
  function normalizeRangePair(a, b) {
    var min = parseFloat(a);
    var max = parseFloat(b);
    if (!isFinite(min) || !isFinite(max) || min >= max) return null;
    return [min, max];
  }
  function renderProfile() {
    var p = profiles[previewCrop];
    document.querySelector('.crop-profile-card').hidden = !p;
    if (!p) return;
    document.getElementById('profileRequired').innerHTML = p.required.map(function (k) {
      var t = typeByKey(k); return t ? sensorChip(t, 'sage') : '';
    }).join('');
    document.getElementById('profileRecommended').innerHTML = p.recommended.map(function (k) {
      var t = typeByKey(k); return t ? sensorChip(t, '') : '';
    }).join('');
    var rangeTypes = sensorTypes.filter(function (t) {
      return p.ranges[t.key] !== undefined || p.required.indexOf(t.key) !== -1 || p.recommended.indexOf(t.key) !== -1;
    });
    document.getElementById('profileRanges').innerHTML = rangeTypes.length ? rangeTypes.map(function (t) {
      var r = p.ranges[t.key];
      return '<div class="crop-range-row"><span>' + esc(t.name) + '</span><span>' + (r ? esc(fmtRange(t, r[0], r[1])) : '—') + '</span></div>';
    }).join('') : '<p class="profile-note">目安帯は未設定です。</p>';
    var total = nodes.length;
    var impactTotalEl = document.getElementById('cropImpactTotal');
    if (impactTotalEl) impactTotalEl.textContent = total;
    var reqGap = nodes.filter(function (n) { return missingRequired(n, p).length > 0; }).length;
    var recGap = nodes.filter(function (n) { return missingRecommended(n, p).length > 0; }).length;
    document.getElementById('profileImpact').innerHTML =
      '<div class="impact-stat"><strong>' + total + '</strong><span>対象</span></div>' +
      '<div class="impact-stat' + (reqGap ? ' warn' : '') + '"><strong>' + reqGap + '</strong><span>必須不足</span></div>' +
      '<div class="impact-stat' + (recGap ? ' warn' : '') + '"><strong>' + recGap + '</strong><span>推奨不足</span></div>';
    document.querySelectorAll('#cropTabs [data-crop]').forEach(function (b) {
      b.classList.toggle('on', b.getAttribute('data-crop') === previewCrop);
    });
  }
  function renderTypeList() {
    document.getElementById('typeList').innerHTML = sensorTypes.map(function (t) {
      var used = nodes.filter(function (n) { return hasSensor(n, t.key); }).length;
      var opts = t.units.map(function (u) {
        var label = unitDefs[u].label;
        return '<option value="' + esc(u) + '"' + (u === t.unit ? ' selected' : '') + '>' + esc(label) + '</option>';
      }).join('');
      return '<div class="type-row">' +
        '<div class="type-row-name"><strong>' + esc(t.name) + '</strong><span>' + esc(typeMetaText(t)) + '</span></div>' +
        '<select class="type-unit" data-unit="' + esc(t.key) + '" aria-label="' + esc(t.name) + 'の表示単位">' + opts + '</select>' +
        '<span class="type-usage">' + used + '台</span>' +
        '<div class="type-row-actions">' +
        (window.TANOKAMI_LIVE ? '' : '<button class="mini-action" type="button" data-type-edit="' + esc(t.key) + '">編集</button>') +
        (window.TANOKAMI_LIVE && t.builtin ? '' : '<button class="mini-action danger" type="button" data-type-del="' + esc(t.key) + '">削除</button>') + '</div>' +
      '</div>';
    }).join('');
    document.querySelectorAll('.type-unit').forEach(function (sel) {
      sel.addEventListener('change', function () {
        var t = typeByKey(sel.getAttribute('data-unit'));
        if (!t || !unitDefs[sel.value]) return;
        t.unit = sel.value;
        renderRows(); renderDetail(); renderProfile();
        var cell = sel.parentNode.querySelector('.type-row-name span');
        if (cell) cell.textContent = typeMetaText(t);
        window.showToast(t.name + ' の単位を ' + (unitLabel(t) || '単位なし') + ' に変更しました' +
          (window.TANOKAMI_LIVE ? '（この画面のみ）' : '（全子機に反映・デモ）'));
      });
    });
    document.querySelectorAll('[data-type-edit]').forEach(function (btn) {
      btn.addEventListener('click', function () { openTypeForm('edit', btn.getAttribute('data-type-edit')); });
    });
    document.querySelectorAll('[data-type-del]').forEach(function (btn) {
      btn.addEventListener('click', function () { deleteType(btn); });
    });
  }
  function renderNodeChecks() {
    document.getElementById('sensorChecks').innerHTML = sensorTypes.map(function (t) {
      return '<label class="check-item"><input type="checkbox" name="sensorType" value="' + esc(t.key) + '">' + esc(t.name) + '</label>';
    }).join('');
  }
  function renderProfileChecks() {
    document.getElementById('profileChecks').innerHTML = sensorTypes.map(function (t) {
      return '<label class="check-item"><input type="checkbox" name="requiredType" value="' + esc(t.key) + '">' + esc(t.name) + '</label>';
    }).join('');
  }
  function showError(id, message) {
    var el = document.getElementById(id);
    el.textContent = message;
    el.classList.add('show');
  }
  function hideError(id) { document.getElementById(id).classList.remove('show'); }
  let rosterRevision = 0;
  async function runDialogWrite(button, pendingLabel, action) {
    const dialog = button.closest('dialog');
    if (dialog.getAttribute('aria-busy') === 'true') return;
    const error = dialog.querySelector('.modal-error');
    const controls = Array.from(dialog.querySelectorAll('button:enabled, input:enabled, select:enabled, textarea:enabled'));
    const label = button.textContent;
    const holdOpen = event => event.preventDefault();
    error.classList.remove('show');
    dialog.setAttribute('aria-busy', 'true');
    dialog.addEventListener('cancel', holdOpen);
    controls.forEach(control => { control.disabled = true; });
    button.textContent = pendingLabel;
    try {
      const api = window.TANOKAMI_SENSORS_API;
      await action(api && api.live ? api : null);
      rosterRevision++;
    } catch (err) {
      showError(error.id, err.message);
    } finally {
      button.textContent = label;
      controls.forEach(control => { control.disabled = false; });
      dialog.removeEventListener('cancel', holdOpen);
      dialog.removeAttribute('aria-busy');
      if (dialog.open && button.isConnected) button.focus();
    }
  }
  var applyFirstModel = null;
  var modelPicker = window.createSensorModelPicker({
    nodes: function () { return nodes; },
    type: typeByKey,
    types: function () {
      return sensorTypes.map(t => ({key: t.key, name: t.name, unit: unitLabel(t)}));
    },
    render: function (id) { if (id) selectedId = id; renderRows(); renderDetail(); renderProfile(); },
    manual: function (n, key, configure) {
      if (n) { selectedId = n.id; renderRows(); renderDetail(); }
      openPartDialog('add', key, configure);
    },
    createMetric: function (n, query) {
      if (n) { selectedId = n.id; renderRows(); renderDetail(); }
      openPartDialog('add');
      document.getElementById('partSearch').value = query;
      refreshPartOptions();
      createMissingType();
    },
    newNode: function (metrics, apply) { openSensorDialog(null, metrics); applyFirstModel = apply; }
  });
  function openSensorDialog(id, chosenType) {
    applyFirstModel = null;
    hideError('sensorError');
    var n = id ? nodeById(id) : null;
    document.getElementById('editId').value = n ? n.id : '';
    document.getElementById('sensorDialogTitle').textContent = n ? '子機を編集' : '子機を追加';
    document.getElementById('sensorNodeId').value = n ? n.id : nextId();
    document.getElementById('sensorBed').value = n ? n.bed : '';
    renderCropSelect(n ? n.crop : previewCrop);
    document.getElementById('sensorStatus').value = n ? n.status : 'online';
    document.getElementById('sensorStatus').closest('.field').hidden = !!window.TANOKAMI_LIVE;
    document.getElementById('sensorCal').closest('.field').hidden = !!window.TANOKAMI_LIVE && !!n;
    document.getElementById('sensorDepth').value = n ? n.depth : '';
    document.getElementById('sensorCal').value = n && n.cal !== '—' ? n.cal : '';
    document.getElementById('sensorNote').value = n ? n.note : '';
    document.getElementById('sensorChecksWrap').hidden = !!n || Array.isArray(chosenType);
    renderNodeChecks();
    document.querySelectorAll('#sensorChecks input[name="sensorType"]').forEach(function (cb) {
      cb.checked = Array.isArray(chosenType) ? chosenType.includes(cb.value) : cb.value === chosenType;
    });
    document.getElementById('sensorDialog').showModal();
  }
  function openPartDialog(mode, key, configure) {
    var n = nodeById(selectedId);
    hideError('partError');
    partMode = mode;
    partTypeKey = key || null;
    var current = mode === 'edit' ? n.sensors.find(function (part) { return part.type === key; }) : null;
    if (current && current.modelConfig && !current.reader) { modelPicker.open(n, current.modelConfig); return; }
    document.getElementById('partSearch').value = '';
    document.getElementById('partSearch').disabled = !!current || !!key;
    document.getElementById('partSearch').closest('.field').hidden = !!key;
    document.getElementById('partInstallation').open = !!current;
    refreshPartOptions(key);
    document.getElementById('partType').disabled = !!key;
    document.getElementById('partDepth').value = current && current.depth !== '—' ? current.depth : '';
    document.getElementById('partCal').value = current && current.cal !== '—' ? current.cal : '';
    document.getElementById('partNote').value = current ? current.note : '';
    var configureButton = document.getElementById('partConfigure');
    configureButton.hidden = !configure;
    configureButton.onclick = configure ? function () {
      document.getElementById('partDialog').close();
      configure();
    } : null;
    const probeButton = document.getElementById('partProbe');
    const canProbe = !!n && !!window.TANOKAMI_SENSORS_API?.probe;
    probeButton.hidden = !canProbe;
    probeButton.textContent = current?.reader ? '読み取り設定を変更' : '自動検出・試し読み';
    if (current?.reader) {
      const hint = document.getElementById('partSource');
      hint.textContent = window.TanokamiProbe.describe(current.reader) + '。' + hint.textContent;
    }
    probeButton.onclick = () => {
      const t = typeByKey(document.getElementById('partType').value);
      if (!t || !canProbe) return;
      window.TanokamiProbe.open({
        node:n.id, key:t.key, label:t.name, reader:current?.reader,
        base:picker.metric(t.key)?.unit || unitLabel(t),
        metricName:key=>typeByKey(key)?.name || picker.metric(key)?.name || key,
        format:(value,key=t.key)=>fmtReading(typeByKey(key) || t,value),
        saved(result) {
          document.getElementById('partDialog').close();
          const added = result.parts || [result];
          for (const item of added) {
            const part = sensorOf(n,item.metric) || sensor(item.metric);
            if (!n.sensors.includes(part)) n.sensors.push(part);
            Object.assign(part,{modelConfig:item.config,reader:item.reader,source:item.source});
            delete (n.values||{})[item.metric];delete (n.sensorTimes||{})[item.metric];
          }
          renderRows();renderDetail();renderProfile();
          const label = added.length===1 ? typeByKey(added[0].metric).name : added.length+'項目';
          window.showToast(label+'を登録しました。次の通信で子機に反映されます。');
        }
      });
    };
    const installation = document.getElementById('partInstallation');
    const fields = Array.from(installation.querySelectorAll('input,textarea'));
    const initial = fields.map(field=>field.value);
    installation.oninput = () => {
      const dirty = fields.some((field,i)=>field.value!==initial[i]);
      configureButton.hidden = !configure || dirty;
      probeButton.hidden = !canProbe || dirty;
    };
    document.getElementById('partInstallation').hidden = !n;
    document.getElementById('partTitle').textContent = current ? 'センサーを編集' : key ? '測定項目を追加' : '項目だけを手動登録';
    document.getElementById('partSub').textContent = n
      ? n.id + (window.TANOKAMI_LIVE ? '' : ' ・ デモ画面')
      : '測りたい項目を選んで、最初の子機を登録します。';
    document.querySelector('#partForm [type=submit]').textContent = current ? '変更を保存' : canProbe ? '項目だけを追加' : n ? '追加する' : '子機の登録へ';
    document.getElementById('partDialog').showModal();
  }
  function openPartRemove(key) {
    var n = nodeById(selectedId);
    if (!n) return;
    const part = sensorOf(n, key);
    if (!part) return;
    hideError('partRemoveError');
    let label;
    if (part.modelConfig && !part.reader) {
      const model = modelPicker.modelOf(part.modelConfig);
      if (!model) return;
      label = model.name + ' の測定項目' + model.metrics.length + '件';
    } else {
      if (n.sensors.length <= 1) { window.showToast('最後の1センサーは取り外せません'); return; }
      const t = typeByKey(key);
      label = t ? t.name : 'センサー';
    }
    pendingPart = {nodeId: n.id, key: key, modelConfig: part.modelConfig};
    document.getElementById('partRemoveText').textContent = label + ' を ' + n.id + ' から外しますか？';
    document.getElementById('partRemoveDialog').showModal();
  }
  function calCheckedTypes() {
    return Array.from(document.querySelectorAll('#calChecks input[name="calTarget"]:checked')).map(function (cb) { return cb.value; });
  }
  function updateCalPreview() {
    var el = document.getElementById('calPreview');
    var date = document.getElementById('calDate').value;
    var types = calCheckedTypes();
    if (!types.length) {
      el.textContent = '対象センサーを1つ以上選んでください。';
      el.classList.add('warn');
      return;
    }
    if (!date) {
      el.textContent = '実施日を入力すると次回の目安を表示します。';
      el.classList.add('warn');
      return;
    }
    var soon = null;
    types.forEach(function (k) {
      var t = typeByKey(k);
      if (!t || !t.calDays) return;
      var due = dateMs(date) + (t.calDays || 180) * 86400000;
      if (!soon || due < soon.due) soon = { due: due, type: t };
    });
    el.classList.remove('warn');
    el.textContent = soon ? '次回の目安: ' + dateStr(soon.due) + '（' + soon.type.name + ' ' + soon.type.calDays + '日）' : '次回の目安を計算できません。';
  }
  function openCalDialog() {
    var n = nodeById(selectedId);
    if (!n) return;
    if (!n.sensors.length) { window.showToast('先にセンサーを追加してください'); return; }
    document.getElementById('calForm').dataset.nodeId = n.id;
    hideError('calError');
    document.getElementById('calSub').textContent = n.id + ' ・ ' + n.bed + ' ・ ' + profileOf(n).label;
    document.getElementById('calDate').value = TODAY;
    document.getElementById('calDate').max = TODAY;
    document.getElementById('calBy').value = window.TANOKAMI_LIVE ? '' : '佐藤';
    document.getElementById('calNote').value = '';
    var order = sensorTypes.map(function (t) { return t.key; });
    var installed = n.sensors.slice().sort(function (a, b) { return order.indexOf(a.type) - order.indexOf(b.type); });
    var overdue = installed.filter(function (s) {
      var t = typeByKey(s.type);
      var st = t ? calState(s, t) : null;
      return st && st.over > 0;
    });
    var checked = overdue.length ? overdue.map(function (s) { return s.type; }) : installed.map(function (s) { return s.type; });
    document.getElementById('calChecks').innerHTML = installed.map(function (s) {
      var t = typeByKey(s.type);
      if (!t) return '';
      var st = calState(s, t);
      var warn = !!(st && st.over > 0);
      return '<label class="check-item"><input type="checkbox" name="calTarget" value="' + esc(s.type) + '"' + (checked.indexOf(s.type) !== -1 ? ' checked' : '') + '><span>' + esc(t.name) + '</span><span class="cal-check-date' + (warn ? ' warn' : '') + '">' + (warn ? '期限切れ' : '最終 ' + shortDate(s.cal)) + '</span></label>';
    }).join('');
    document.getElementById('calCheckHint').textContent = overdue.length
      ? '期限切れの' + overdue.length + '種を選択しました。対象は変更できます。'
      : '全' + installed.length + '種を選択しています。対象は変更できます。';
    updateCalPreview();
    document.getElementById('calDialog').showModal();
  }
  async function openSensorHistory(id) {
    const dialog=document.getElementById('sensorHistoryDialog');
    const list=document.getElementById('sensorHistoryList');
    const controller=new AbortController();
    dialog.addEventListener('close',()=>controller.abort(),{once:true});
    document.getElementById('sensorHistoryNode').textContent=id;
    list.textContent='構成履歴を読み込んでいます…';
    dialog.showModal();
    try {
      const data=await window.tanokamiRequest('GET','api/v1/devices/'+encodeURIComponent(id)+'/sensor-history',undefined,12000,controller.signal);
      if (controller.signal.aborted) return;
      const fragment=document.createDocumentFragment();
      function add(parent,tag,css,text) {
        const el=document.createElement(tag);
        el.className=css;
        el.textContent=text;
        parent.appendChild(el);
        return el;
      }
      for (const change of data.changes) {
        const row=add(fragment,'section','cal-log','');
        const head=add(row,'div','cal-log-head','');
        const at=change.effective_at;
        const date=at ? new Date(at).toLocaleString('sv-SE',{timeZone:'Asia/Tokyo'})+' JST' : '移行時の構成';
        add(head,'strong','',date);
        function group(title,items) {
          const line=add(row,'div','cal-log-types','');
          add(line,'span','',title);
          const names=add(line,'span','config-names','');
          if (!items.length) names.textContent='搭載項目なし';
          items.forEach(key=>add(names,'span','',typeByKey(key)?.name || key));
        }
        if (at && change.added.length) group('追加した項目',change.added);
        if (change.removed.length) group('取り外した項目',change.removed);
        if (change.changed.length) group('読み取り設定を変更した項目',change.changed);
        if (!at || change.removed.length || change.changed.length || change.added.length!==change.sensors.length)
          group('この時点の構成',change.sensors);
      }
      list.replaceChildren(fragment);
      if (!data.changes.length) list.textContent='この子機には構成履歴がありません。';
    } catch (_) {
      if (!controller.signal.aborted) list.textContent='構成履歴を取得できません。もう一度開いてください。';
    }
  }

  function openCalHistoryDialog() {
    var n = nodeById(selectedId);
    if (!n) return;
    var hist = sortedHistory(n);
    document.getElementById('calHistorySub').textContent = n.id + ' ・ ' + hist.length + '件';
    document.getElementById('calHistoryAll').innerHTML = hist.length ? hist.map(function (e) {
      return '<div class="cal-log">' +
        '<div class="cal-log-head"><strong>' + esc(e.date) + '</strong><span>' + esc(e.by) + '</span></div>' +
        '<p class="cal-log-types">' + esc(historyTypeNames(e.types)) + '</p>' +
        '<p class="cal-log-note' + (e.note ? '' : ' muted') + '">' + esc(e.note || 'メモなし') + '</p>' +
      '</div>';
    }).join('') : '<p class="cal-log-empty">この子機の校正記録はまだありません。</p>';
    document.getElementById('calHistoryDialog').showModal();
  }
  function exportScope() {
    var checked = document.querySelector('input[name="exportScope"]:checked');
    return checked ? checked.value : 'node';
  }
  function exportFormat() {
    var checked = document.querySelector('input[name="exportFormat"]:checked');
    return checked ? checked.value : 'csv';
  }
  function exportPeriod() { return document.getElementById('calExportPeriod').value; }
  function exportPeriodLabel(period) {
    return /^\d{4}$/.test(period) ? period + '年' : period === '90' ? '直近90日' : '全期間';
  }
  function collectExportRows(scope, period) {
    var rows = [];
    var cutoff = dateMs(TODAY) - 90 * 86400000;
    nodes.forEach(function (n) {
      if (scope === 'node' && n.id !== selectedId) return;
      (n.history || []).forEach(function (e) {
        if (period === '90' && dateMs(e.date) < cutoff) return;
        if (/^\d{4}$/.test(period) && e.date.slice(0, 4) !== period) return;
        rows.push({ date: e.date, node: n, types: e.types, by: e.by, note: e.note || '' });
      });
    });
    rows.sort(function (a, b) {
      if (a.date !== b.date) return dateMs(b.date) - dateMs(a.date);
      return a.node.id.localeCompare(b.node.id);
    });
    return rows;
  }
  // セキュリティレビュー指摘9: 表計算ソフトの数式インジェクションを防ぐ。
  // 数値として解釈できる値（負の測定値など）はそのまま。
  function csvSafe(text) {
    if (!text) return text;
    if ('=+-@\t\r\n'.indexOf(String(text).charAt(0)) === -1) return text;
    if (!isNaN(Number(text))) return text;
    return "'" + text;
  }
  function csvField(value) { return '"' + csvSafe(String(value)).replace(/"/g, '""') + '"'; }
  function exportCsv(rows) {
    var lines = [['実施日', '子機ID', 'ベッド', '作物', '対象センサー', '実施者', 'メモ'].map(csvField).join(',')];
    rows.forEach(function (r) {
      lines.push([r.date, r.node.id, r.node.bed, profileOf(r.node).label, historyTypeNames(r.types), r.by, r.note].map(csvField).join(','));
    });
    return '\ufeff' + lines.join('\r\n') + '\r\n';
  }
  function exportText(rows, scope, period) {
    var n = nodeById(selectedId);
    var target = scope === 'node' && n ? n.id + '（' + n.bed + '）' : '全' + nodes.length + '台';
    var head = 'TANOKAMI 校正履歴\n出力日: ' + TODAY + ' ・ 対象: ' + target + ' ・ 期間: ' + exportPeriodLabel(period) + ' ・ ' + rows.length + '件';
    var body = rows.map(function (r) {
      return r.date + '  ' + r.node.id + '（' + r.node.bed + ' / ' + profileOf(r.node).label + '）\n' +
        '  対象: ' + historyTypeNames(r.types) + '\n' +
        '  実施者: ' + r.by + '\n' +
        '  メモ: ' + (r.note || 'なし');
    }).join('\n\n');
    return head + '\n\n' + body + '\n';
  }
  function exportFileName(scope) {
    return 'tanokami-calibration-' + (scope === 'node' ? selectedId : 'all') + '-' + TODAY + '.csv';
  }
  function downloadExport(filename, text) {
    try {
      var blob = new Blob([text], { type: 'text/csv;charset=utf-8' });
      var url = URL.createObjectURL(blob);
      var a = document.createElement('a');
      a.href = url;
      a.download = filename;
      a.style.display = 'none';
      document.body.appendChild(a);
      a.click();
      a.remove();
      setTimeout(function () { URL.revokeObjectURL(url); }, 1200);
      return true;
    } catch (e) { return false; }
  }
  function legacyCopy(text) {
    var ta = document.createElement('textarea');
    ta.value = text;
    ta.setAttribute('readonly', 'readonly');
    ta.style.position = 'fixed';
    ta.style.left = '-9999px';
    document.body.appendChild(ta);
    ta.select();
    var ok = false;
    try { ok = document.execCommand('copy'); } catch (e) { ok = false; }
    ta.remove();
    return ok;
  }
  function copyExport(text, done) {
    if (navigator.clipboard && navigator.clipboard.writeText) {
      navigator.clipboard.writeText(text).then(function () { done(true); }, function () { done(legacyCopy(text)); });
    } else {
      done(legacyCopy(text));
    }
  }
  function updateCalExport() {
    var scope = exportScope();
    var period = exportPeriod();
    var rows = collectExportRows(scope, period);
    var count = document.getElementById('calExportCount');
    var run = document.getElementById('calExportRun');
    run.textContent = exportFormat() === 'csv' ? 'CSVをダウンロード' : 'テキストをコピー';
    if (!rows.length) {
      count.textContent = '条件に合う履歴がありません。範囲や期間を変更してください。';
      count.classList.add('warn');
      run.disabled = true;
    } else {
      count.textContent = rows.length + '件を書き出します。';
      count.classList.remove('warn');
      run.disabled = false;
    }
  }
  function openCalExport() {
    var n = nodeById(selectedId);
    hideError('calExportError');
    document.getElementById('calExportNodeLabel').textContent = n ? n.id : '—';
    document.getElementById('calExportAllLabel').textContent = nodes.length + '台';
    document.querySelectorAll('input[name="exportScope"]').forEach(function (r) { r.checked = r.value === 'node'; });
    document.querySelectorAll('input[name="exportFormat"]').forEach(function (r) { r.checked = r.value === 'csv'; });
    document.getElementById('calExportPeriod').value = 'all';
    updateCalExport();
    document.getElementById('calExportDialog').showModal();
  }
  function deleteType(button) {
    const key = button.getAttribute('data-type-del');
    var t = typeByKey(key);
    if (!t) return;
    var used = nodes.filter(function (n) { return hasSensor(n, key); }).length;
    if (used > 0) {
      window.showToast(t.name + ' は ' + used + '台で搭載中のため削除できません。先に子機から取り外してください');
      return;
    }
    if (sensorTypes.length <= 1) { window.showToast('最後の1種別は削除できません'); return; }
    runDialogWrite(button, '削除中…', async api => {
      if (api) await api.deleteType(key);
      sensorTypes = sensorTypes.filter(function (x) { return x.key !== key; });
      Object.keys(profiles).forEach(function (crop) {
        profiles[crop].required = profiles[crop].required.filter(function (k) { return k !== key; });
        profiles[crop].recommended = profiles[crop].recommended.filter(function (k) { return k !== key; });
        if (profiles[crop].custom && !profiles[crop].required.length && sensorTypes.length) profiles[crop].required = [sensorTypes[0].key];
      });
      saveCustomCrops();
      renderFilterOptions(); renderTypeList(); renderRows(); renderDetail(); renderProfile(); renderProfileChecks(); renderNodeChecks();
      window.showToast('種別「' + t.name + '」を削除しました' + (api ? '' : '（デモ）'));
    });
  }
  function openTypeForm(mode, key) {
    hideError('typeError');
    editTypeKey = mode === 'edit' ? key : null;
    var t = editTypeKey ? typeByKey(editTypeKey) : null;
    document.getElementById('typeFormTitle').textContent = t ? '種別を編集' : '種別を追加';
    document.getElementById('typeName').value = t ? t.name : '';
    document.getElementById('typeCalDays').value = t ? t.calDays : 180;
    document.getElementById('typeOtherUnit').value = t && !unitChoices.includes(t.unit) ? t.unit : '';
    document.getElementById('typeUnitChecks').innerHTML = unitChoices.map(function (u) {
      var checked = t ? t.units.indexOf(u) !== -1 : (u === 'pct');
      return '<label class="check-item"><input type="checkbox" name="unitChoice" value="' + u + '"' + (checked ? ' checked' : '') + '>' + unitDefs[u].label + '</label>';
    }).join('');
    syncDefaultUnit(t ? t.unit : 'pct');
    document.getElementById('typeFormDialog').showModal();
  }
  function syncDefaultUnit(preferred) {
    var checked = Array.from(document.querySelectorAll('#typeUnitChecks input[name="unitChoice"]:checked')).map(function (cb) { return cb.value; });
    var sel = document.getElementById('typeDefault');
    var custom = document.getElementById('typeOtherUnit').value.trim();
    document.querySelectorAll('#typeUnitChecks input').forEach(function (cb) { cb.disabled = !!custom; });
    if (custom) { sel.replaceChildren(new Option(custom, custom)); return; }
    sel.replaceChildren(...checked.map(function (u) { return new Option(unitDefs[u].label, u); }));
    if (checked.indexOf(preferred) !== -1) sel.value = preferred;
    else if (checked.length) sel.value = checked[0];
  }

  function updatePartDescription() {
    var select = document.getElementById('partType');
    var t = typeByKey(select.value);
    document.getElementById('partUnitView').value = t ? unitLabel(t) || '単位なし' : '';
    document.getElementById('partSource').textContent = t ? picker.hint(t.key)
      : select.options.length ? '該当する項目はすべて搭載済みです。' : '該当する項目がありません。測定名や用途で検索できます。';
    document.getElementById('createMissingType').hidden = !!select.options.length;
    document.querySelector('#partForm [type=submit]').disabled = !t;
    document.getElementById('partProbe').disabled = !t;
  }
  function refreshPartOptions(preferred) {
    var n = nodeById(selectedId);
    var select = document.getElementById('partType');
    var installed = (n ? n.sensors : []).map(function (part) { return part.type; }).filter(function (key) {
      return partMode !== 'edit' || key !== partTypeKey;
    });
    picker.fill(select, sensorTypes, installed, document.getElementById('partSearch').value, preferred);
    updatePartDescription();
  }
  document.getElementById('partSearch').addEventListener('input', function () {
    refreshPartOptions(document.getElementById('partType').value);
  });
  document.getElementById('partSearch').addEventListener('keydown', function (event) {
    if (event.key === 'Enter' && !event.isComposing) { event.preventDefault(); document.getElementById('partType').focus(); }
  });
  function createMissingType() {
    openTypeForm('add');
    document.getElementById('typeFormTitle').textContent = '新しい測定項目を作成';
    document.getElementById('typeName').value = document.getElementById('partSearch').value.trim();
    document.getElementById('typeName').focus();
  }
  document.getElementById('createMissingType').addEventListener('click', createMissingType);
  document.getElementById('partType').addEventListener('change', updatePartDescription);
  document.getElementById('sensorForm').addEventListener('submit', async function (event) {
    event.preventDefault();
    var id = document.getElementById('sensorNodeId').value.trim();
    var bed = document.getElementById('sensorBed').value.trim();
    var crop = document.getElementById('sensorCrop').value;
    var depth = document.getElementById('sensorDepth').value.trim();
    var cal = document.getElementById('sensorCal').value;
    var checked = Array.from(document.querySelectorAll('#sensorChecks input[name="sensorType"]:checked')).map(function (cb) { return cb.value; });
    var editId = document.getElementById('editId').value;
    if (!id) { showError('sensorError', '子機IDを入力してください。'); return; }
    if (!bed) { showError('sensorError', 'ベッドを入力してください。'); return; }
    if (!editId && !checked.length) { showError('sensorError', '初期搭載センサーを1つ以上選んでください。'); return; }
    if (!editId && nodes.some(function (n) { return n.id === id; })) { showError('sensorError', '同じ子機IDが既に存在します。'); return; }
    if (editId && nodes.some(function (n) { return n.id === id && n.id !== editId; })) { showError('sensorError', '同じ子機IDが既に存在します。'); return; }
    var data = {
      id: id, bed: bed, crop: crop,
      depth: depth,
      cal: cal,
      status: document.getElementById('sensorStatus').value,
      note: document.getElementById('sensorNote').value.trim(),
      time: editId ? nodeById(editId).time : '—',
      battery: editId ? nodeById(editId).battery : '—',
      signal: editId ? nodeById(editId).signal : '—'
    };
    var api = window.TANOKAMI_SENSORS_API;
    var submit = this.querySelector('[type=submit]');
    if (submit.disabled) return;
    submit.disabled = true;
    this.inert = true;
    try {
      if (api) {
        var saved = editId ? await api.patchNode(editId, data) : await api.addNode(data, checked);
        if (saved.node) {
          data.id = saved.node.display_id;
          data.status = saved.node.status;
          if (!editId) data.quality = '未受信';
        }
      }
      if (editId) Object.assign(nodeById(editId), data);
      else {
        data.sensors = checked.map(function (key) { return sensor(key, depth, cal); });
        data.history = [];
        data.values = {};
        nodes.push(data);
      }
      selectedId = data.id;
      document.getElementById('sensorDialog').close();
      renderRows(); renderDetail(); renderProfile(); renderNodeChecks();
      if (!editId && applyFirstModel) {
        var apply = applyFirstModel; applyFirstModel = null;
        try { await apply(data); } catch (err) { window.showToast('子機を登録しました。型番をもう一度追加してください。' + err.message); }
        return;
      }
      window.showToast((editId ? '子機を更新しました' : '子機を追加しました') + (api ? '' : '（デモ）'));
    } catch (err) {
      this.inert = false;
      showError('sensorError', '保存できませんでした。' + err.message);
    } finally { this.inert = false; submit.disabled = false; }
  });
  document.getElementById('sensorDialog').addEventListener('cancel', function (event) {
    if (document.getElementById('sensorForm').inert) event.preventDefault();
  });
  document.getElementById('partForm').addEventListener('submit', async function (event) {
    event.preventDefault();
    var n = nodeById(selectedId);
    var typeKey = document.getElementById('partType').value;
    var t = typeByKey(typeKey);
    if (!t) { showError('partError', 'センサー種別を選択してください。'); return; }
    if (!n) {
      document.getElementById('partDialog').close();
      openSensorDialog(null, typeKey);
      return;
    }
    var duplicate = n.sensors.some(function (s) { return s.type === typeKey && !(partMode === 'edit' && s.type === partTypeKey); });
    if (duplicate) { showError('partError', 'この種別は既に搭載されています。'); return; }
    var depth = document.getElementById('partDepth').value.trim();
    var cal = document.getElementById('partCal').value;
    var note = document.getElementById('partNote').value.trim();
    var editing = partMode === 'edit';
    var api = window.TANOKAMI_SENSORS_API;
    var submit = this.querySelector('[type=submit]');
    if (submit.disabled) return;
    submit.disabled = true;
    try {
      if (api && api.live) {
        if (editing) await api.patchPart(n.id, typeKey, depth, cal, note, partTypeKey);
        else await api.addPart(n.id, typeKey, depth, cal, note);
      }
      var target = editing && n.sensors.find(function (part) { return part.type === typeKey; });
      if (target) Object.assign(target, sensor(typeKey, depth, cal, note));
      else n.sensors.push(sensor(typeKey, depth, cal, note));
      document.getElementById('partDialog').close();
      renderRows(); renderDetail(); renderProfile();
      window.showToast(t.name + (editing ? 'を更新しました' : 'を追加しました') + (api && api.live ? '' : '（デモ）'));
    } catch (err) {
      showError('partError', '保存できませんでした。' + err.message);
    } finally {
      submit.disabled = false;
    }
  });
  document.getElementById('typeOtherUnit').addEventListener('input', function () { syncDefaultUnit(); });
  document.getElementById('typeUnitChecks').addEventListener('change', function () { syncDefaultUnit(document.getElementById('typeDefault').value); });
  document.getElementById('typeForm').addEventListener('submit', async function (event) {
    event.preventDefault();
    var name = document.getElementById('typeName').value.trim();
    var units = Array.from(document.querySelectorAll('#typeUnitChecks input[name="unitChoice"]:checked')).map(function (cb) { return cb.value; });
    var def = document.getElementById('typeDefault').value;
    var custom = document.getElementById('typeOtherUnit').value.trim();
    if (custom) units = [custom];
    var calDays = Number(document.getElementById('typeCalDays').value);
    if (!name) { showError('typeError', '種別名を入力してください。'); return; }
    if (sensorTypes.some(function (t) { return t.name === name && t.key !== editTypeKey; })) { showError('typeError', '同じ名前の種別が既に存在します。'); return; }
    if (!units.length) { showError('typeError', '使える単位を1つ以上選んでください。'); return; }
    if (!isFinite(calDays) || calDays % 1 !== 0 || calDays < 7 || calDays > 730) { showError('typeError', '校正間隔は7〜730日の整数で入力してください。'); return; }
    if (units.indexOf(def) === -1) def = units[0];
    var editing = !!editTypeKey;
    var item = {key: editTypeKey || 'type-' + Date.now().toString(36), name: name, units: units, unit: def, calDays: calDays};
    var api = window.TANOKAMI_SENSORS_API;
    var submit = this.querySelector('[type=submit]');
    if (submit.disabled) return;
    submit.disabled = true;
    try {
      if (api && api.live) await api.addType(item);
      if (custom && !Object.hasOwn(unitDefs, custom)) unitDefs[custom] = {label: custom, kind: 'measurement', dec: 3};
      if (editing) Object.assign(typeByKey(editTypeKey), item);
      else sensorTypes.push(item);
      document.getElementById('typeFormDialog').close();
      if (document.getElementById('partDialog').open) {
        document.getElementById('partSearch').value = '';
        refreshPartOptions(item.key);
      }
      renderFilterOptions(); renderTypeList(); renderRows(); renderDetail(); renderProfile(); renderNodeChecks(); renderProfileChecks();
      window.showToast((editing ? '種別を更新しました' : '種別を追加しました') + (api && api.live ? '' : '（デモ）'));
    } catch (err) { showError('typeError', '保存できませんでした。' + err.message); }
    finally { submit.disabled = false; }
  });
  document.getElementById('calChecks').addEventListener('change', updateCalPreview);
  document.getElementById('calDate').addEventListener('change', updateCalPreview);
  document.getElementById('calForm').addEventListener('submit', function (event) {
    event.preventDefault();
    var n = nodeById(this.dataset.nodeId);
    if (!n) { showError('calError', 'この子機は一覧にありません。'); return; }
    var date = document.getElementById('calDate').value;
    var by = document.getElementById('calBy').value.trim();
    var note = document.getElementById('calNote').value.trim();
    var types = calCheckedTypes();
    if (!types.length) { showError('calError', '対象センサーを1つ以上選んでください。'); return; }
    if (!date) { showError('calError', '実施日を入力してください。'); return; }
    if (date > TODAY) { showError('calError', '実施日に未来の日付は指定できません。'); return; }
    if (!by) { showError('calError', '実施者を入力してください。'); return; }
    runDialogWrite(this.querySelector('[type=submit]'), '記録中…', async api => {
      if (api) await api.addCalibration(n.id, date, types, by, note);
      types.forEach(function (k) {
        var s = sensorOf(n, k);
        if (s) s.cal = latestCalibrationDate(s.cal, date);
      });
      n.cal = latestCalibrationDate(n.cal, date);
      if (!n.history) n.history = [];
      n.history.unshift({ date: date, types: types, by: by, note: note });
      n.history.sort(function (a, b) { return dateMs(b.date) - dateMs(a.date); });
      document.getElementById('calDialog').close();
      renderRows(); renderDetail(); renderProfile();
      window.showToast(types.length + '種の校正を記録しました' + (api ? '' : '（デモ）'));
    });
  });
  document.getElementById('calExportForm').addEventListener('submit', function (event) {
    event.preventDefault();
    var scope = exportScope();
    var period = exportPeriod();
    var rows = collectExportRows(scope, period);
    if (!rows.length) { showError('calExportError', '条件に合う履歴がありません。'); return; }
    if (exportFormat() === 'csv') {
      if (!downloadExport(exportFileName(scope), exportCsv(rows))) { showError('calExportError', 'CSVの書き出しに失敗しました。'); return; }
      document.getElementById('calExportDialog').close();
      document.getElementById('calHistoryDialog').close();
      window.showToast(rows.length + '件の校正履歴をCSVで書き出しました' + (window.TANOKAMI_LIVE ? '' : '（デモ）'));
      return;
    }
    copyExport(exportText(rows, scope, period), function (ok) {
      if (!ok) { showError('calExportError', 'コピーできませんでした。CSV形式で書き出してください。'); return; }
      document.getElementById('calExportDialog').close();
      document.getElementById('calHistoryDialog').close();
      window.showToast(rows.length + '件の校正履歴をコピーしました' + (window.TANOKAMI_LIVE ? '' : '（デモ）'));
    });
  });
  document.getElementById('confirmDelete').addEventListener('click', function () {
    if (!pendingDelete) return;
    var doomed = pendingDelete;
    if (nodes.length <= 1) { showError('deleteError', '最後の1台は削除できません'); return; }
    runDialogWrite(this, '削除中…', async api => {
      if (api) await api.deleteNode(doomed);
      nodes = nodes.filter(function (n) { return n.id !== doomed; });
      if (!nodeById(selectedId)) selectedId = nodes.length ? nodes[0].id : null;
      pendingDelete = null;
      document.getElementById('deleteDialog').close();
      renderRows(); renderDetail(); renderProfile();
      window.showToast('子機を削除しました' + (api ? '' : '（デモ）'));
    });
  });
  document.getElementById('profileForm').addEventListener('submit', function (event) {
    event.preventDefault();
    var required = Array.from(document.querySelectorAll('#profileChecks input[name="requiredType"]:checked')).map(function (cb) { return cb.value; });
    if (!required.length) { showError('profileError', '必須センサーを1つ以上選んでください。'); return; }
    var crop = previewCrop;
    var profile = profiles[crop];
    var recommended = profile.recommended.filter(function (k) { return !required.includes(k); });
    runDialogWrite(event.currentTarget.querySelector('[type=submit]'), '保存中…', async function (api) {
      if (api) await api.saveCrop({crop: crop, label: profile.label, required: required, recommended: recommended});
      profile.required = required;
      profile.recommended = recommended;
      document.getElementById('profileDialog').close();
      renderRows(); renderDetail(); renderProfile();
      window.showToast('作物プロファイルを更新しました' + (api ? '' : '（デモ）'));
    });
  });
  document.getElementById('cropForm').addEventListener('submit', function (event) {
    event.preventDefault();
    hideError('cropError');
    var label = document.getElementById('cropName').value.trim();
    if (!label) {
      showError('cropError', '作物名を入力してください。');
      document.getElementById('cropName').focus();
      return;
    }
    var duplicate = cropKeys().some(function (k) { return profiles[k].label === label; });
    if (duplicate) {
      showError('cropError', '同じ名前の作物がすでにあります。');
      return;
    }
    var required = Array.from(document.querySelectorAll('#cropRequiredChecks input:checked')).map(function (cb) { return cb.value; });
    if (!required.length) {
      showError('cropError', '必須センサーを1つ以上選んでください。');
      return;
    }
    var recommended = Array.from(document.querySelectorAll('#cropRecommendedChecks input:checked')).map(function (cb) { return cb.value; }).filter(function (k) { return required.indexOf(k) === -1; });
    var ranges = {};
    var bad = false;
    cropRangeFields.forEach(function (f) {
      var a = document.getElementById(f[1]).value.trim();
      var b = document.getElementById(f[2]).value.trim();
      var inputs = [document.getElementById(f[1]), document.getElementById(f[2])];
      inputs.forEach(function (input) { input.classList.remove('is-error'); });
      if (!a && !b) return;
      var pair = normalizeRangePair(a, b);
      if (!pair) {
        bad = true;
        inputs.forEach(function (input) { input.classList.add('is-error'); });
        return;
      }
      ranges[f[0]] = pair;
    });
    if (bad) {
      showError('cropError', '目安帯は下限と上限を両方入力し、下限を小さくしてください。');
      return;
    }
    var id = 'crop-' + Date.now().toString(36);
    runDialogWrite(event.currentTarget.querySelector('[type=submit]'), '保存中…', async function (api) {
      var profile = {label: label, required: required, recommended: recommended, ranges: ranges};
      if (api) await api.saveCrop({crop: id, ...profile});
      profiles[id] = {...profile, custom: !api, remote: !!api};
      if (!api) saveCustomCrops();
      previewCrop = id;
      renderCropTabs();
      renderCropFilterOptions();
      renderCropSelect(id);
      renderRows();
      renderDetail();
      renderProfile();
      document.getElementById('cropDialog').close();
      window.showToast('作物「' + label + '」を追加しました' + (api ? '' : '（デモ）'));
    });
  });
  document.querySelectorAll('[data-close]').forEach(function (btn) {
    btn.addEventListener('click', function () {
      var dialog = btn.closest('dialog');
      if (dialog) dialog.close();
    });
  });
  document.getElementById('addNode').addEventListener('click', function () { openSensorDialog(); });
  var refreshReadings = document.getElementById('refreshReadings');
  if (window.TANOKAMI_SENSORS_API) {
    refreshReadings.hidden = false;
    refreshReadings.addEventListener('click', async function () {
      refreshReadings.disabled = true;
      const revision = rosterRevision;
      try {
        var fresh = await window.TANOKAMI_SENSORS_API.refresh();
        if (revision !== rosterRevision) return;
        TODAY = window.TANOKAMI_TODAY || TODAY;
        nodes = fresh.map(function (row) {
          var n = nodeById(row.id);
          return Object.assign(n || {history: []}, row, {sensorTimes: row.sensorTimes || {}});
        });
        if (!nodeById(selectedId)) selectedId = nodes.length ? nodes[0].id : null;
        renderRows(); renderDetail(); renderProfile();
        window.showToast('最新値を読み込みました');
      } catch (err) { window.showToast(err.message); }
      finally { refreshReadings.disabled = false; }
    });
  }
  document.getElementById('addSensor').addEventListener('click', function () { modelPicker.open(nodeById(selectedId)); });
  document.getElementById('addPart').addEventListener('click', function () { modelPicker.open(nodeById(selectedId)); });
  document.getElementById('manageTypes').addEventListener('click', function () {
    hideError('typeDeleteError');
    renderTypeList();
    document.getElementById('typeDialog').showModal();
  });
  document.getElementById('addType').addEventListener('click', function () { openTypeForm('add'); });
  document.getElementById('editProfile').addEventListener('click', openProfile);
  document.getElementById('addCrop').addEventListener('click', openCropDialog);
  document.getElementById('cropRequiredChecks').addEventListener('change', syncCropChecks);
  document.getElementById('recordCal').addEventListener('click', openCalDialog);
  document.getElementById('openCalHistoryBtn').addEventListener('click', openCalHistoryDialog);
  document.getElementById('calExportOpen').addEventListener('click', openCalExport);
  document.querySelectorAll('input[name="exportScope"], input[name="exportFormat"]').forEach(function (radio) {
    radio.addEventListener('change', updateCalExport);
  });
  document.getElementById('calExportPeriod').addEventListener('change', updateCalExport);
  document.getElementById('detailEdit').addEventListener('click', function () { openSensorDialog(selectedId); });
  document.getElementById('detailDelete').addEventListener('click', function () { openDelete(selectedId); });
  document.getElementById('partRemoveDialog').addEventListener('close', function () { pendingPart = null; });
  document.getElementById('confirmPartRemove').addEventListener('click', function () {
    if (!pendingPart) return;
    const {nodeId, key, modelConfig} = pendingPart;
    const n = nodeById(nodeId);
    const part = n && sensorOf(n, key);
    if (!part || part.modelConfig !== modelConfig) {
      showError('partRemoveError', '子機の構成が変わりました。いったん閉じて選び直してください。');
      return;
    }
    runDialogWrite(this, '取り外し中…', async api => {
      if (part.modelConfig && !part.reader) {
        await modelPicker.remove(n, part.modelConfig);
      } else {
        if (n.sensors.length <= 1) throw Error('最後の1センサーは取り外せません');
        if (api) await api.removePart(n.id, key);
        n.sensors = n.sensors.filter(s => s.type !== key);
        renderRows(); renderDetail(); renderProfile();
        const t = typeByKey(key);
        window.showToast((t ? t.name : 'センサー') + ' を取り外しました' + (api ? '' : '（デモ）'));
      }
      document.getElementById('partRemoveDialog').close();
    });
  });
  searchEl.addEventListener('input', renderRows);
  filterCrop.addEventListener('change', renderRows);
  filterStatus.addEventListener('change', renderRows);
  filterSensor.addEventListener('change', renderRows);
  document.getElementById('cropTabs').addEventListener('click', function (event) {
    var btn = event.target.closest('[data-crop]');
    if (!btn) return;
    previewCrop = btn.getAttribute('data-crop');
    renderProfile();
  });
  function openDelete(id) {
    var n = nodeById(id);
    if (!n) return;
    if (nodes.length <= 1) { window.showToast('最後の1台は削除できません'); return; }
    hideError('deleteError');
    pendingDelete = id;
    document.getElementById('deleteText').textContent = n.id + '（' + n.bed + '）を削除しますか？';
    document.getElementById('deleteDialog').showModal();
  }
  function openProfile() {
    hideError('profileError');
    renderProfileChecks();
    var p = profiles[previewCrop];
    document.getElementById('profileCropName').textContent = p.label + ' の必須センサー';
    document.querySelectorAll('#profileChecks input[name="requiredType"]').forEach(function (cb) {
      cb.checked = p.required.indexOf(cb.value) !== -1;
    });
    document.getElementById('profileDialog').showModal();
  }
  if (window.TANOKAMI_LIVE) {
    document.querySelector('.crop-profile-card .qchip').hidden = true;
    var year = document.getElementById('calExportPeriod').options[2];
    year.value = TODAY.slice(0, 4);
    year.textContent = year.value + '年';
    document.querySelector('.crop-profile-card .card-meta').textContent = '作物ごとの必須・推奨センサーと目安帯';
    document.querySelector('#cropForm .modal-note').textContent = '追加した作物は受信機に保存され、設定画面でも選べます。';
    (window.TANOKAMI_DATA.crops || []).forEach(function (c) {
      profiles[c.crop] = { label: c.label, required: c.required || [], recommended: c.recommended || [],
        ranges: c.ranges || {}, remote: true };
    });
    nodes.forEach(function (n) {
      if (n.crop && !Object.hasOwn(profiles, n.crop)) {
        profiles[n.crop] = { label: n.cropLabel || n.crop, required: [], recommended: [], ranges: {}, remote: true };
      }
    });
    var preferred = selectedNode?.crop || nodes[0]?.crop || window.TANOKAMI_SETTINGS?.farm?.default_crop;
    previewCrop = profiles[preferred] ? preferred : cropKeys()[0];
  } else loadCustomCrops();
  renderCropTabs();
  renderCropFilterOptions();
  renderCropSelect(previewCrop);
  if (!nodeById(selectedId)) selectedId = nodes.length ? nodes[0].id : null;
  renderFilterOptions(); renderNodeChecks(); renderProfileChecks(); renderRows(); renderDetail(); renderProfile();
  modelPicker.fromGuide();
  const selection = new URLSearchParams(location.hash.slice(1));
  const probeKey = selection.get('probe-metric');
  if (selectedNode && probeKey && typeByKey(probeKey) && !sensorOf(selectedNode,probeKey) &&
      window.TANOKAMI_SENSORS_API?.probe && !document.querySelector('dialog[open]')) {
    history.replaceState(history.state,'',location.pathname+location.search);
    openPartDialog('add',probeKey);
    document.getElementById('partProbe').click();
  }
})();
