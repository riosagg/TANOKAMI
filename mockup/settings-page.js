(function () {
  if (window.TANOKAMI_LOAD_FAILED) return;
  var form = document.getElementById('settingsForm');
  var saveBtn = document.getElementById('saveBtn');
  var saveState = document.getElementById('saveState');
  var dirty = false;
  var revision = 0;
  var saving = false;
  var api = window.TANOKAMI_SETTINGS_LIVE ? window.TANOKAMI_SETTINGS_API : null;
  if (location.protocol !== 'file:' && !api) return window.tanokamiReceiverError();
  if (api) {
    document.getElementById('demoNotifications').remove();
    saveState.textContent = '';
    document.querySelector('.settings-farm .field-hint').textContent = '作物は「子機とセンサー」で追加できます。';
  }
  var modes = {
    windows: ['Windowsで認証済み', 'このPCでは自動でログインします。'],
    session: ['ログイン中', 'このブラウザーで管理操作ができます。'],
    'api-key': ['管理用APIキーが必要です', '閲覧はそのままできます。設定の保存やLLMの接続テスト時にキーを入力してください。'],
    disabled: ['管理認証は無効です', '受信機の起動設定で管理用APIキーを設定してください。'],
    error: ['認証設定に問題があります', '受信機の管理用APIキーと子機鍵の設定を確認してください。']
  };
  if (api && Object.hasOwn(modes, api.management)) {
    var managementButton = document.getElementById('openManagement');
    var managementDialog = document.getElementById('managementDialog');
    managementButton.hidden = false;
    var result = document.getElementById('managementResult');
    var toggle = document.getElementById('toggleLogin');
    var replace = document.getElementById('keyReplace');
    function renderManagement() {
      var active = api.controls === 'active' && api.management === 'windows';
      document.getElementById('remoteEntry').hidden = !active;
      var paused = api.controls === 'paused';
      var session = api.management === 'session';
      var configured = api.password === 'set';
      var unset = api.password === 'unset';
      var broken = api.password === 'error';
      var show = { setup: active && unset, login: configured && !active && !session,
        change: configured && (active || session), reset: active && (configured || broken), logout: session };
      document.getElementById('passwordActions').hidden = !api.password;
      document.getElementById('passwordState').textContent = broken ? '読み込めません。受信PCで再設定してください。' :
        configured ? '設定済み' : '未設定 · 別のPCやスマホで管理するときに使います。';
      managementDialog.querySelectorAll('[data-password]').forEach(function(b) { b.hidden = !show[b.dataset.password]; });
      document.getElementById('managementMode').textContent = modes[api.management][0];
      document.getElementById('managementDetail').textContent = modes[api.management][1];
      if (api.management === 'api-key' && api.password) {
        document.getElementById('managementMode').textContent = '閲覧のみ';
        document.getElementById('managementDetail').textContent = configured ? '設定の保存やAI相談にはログインしてください。' : '管理パスワードは受信PCで設定してください。';
      }
      document.getElementById('managementLocation').hidden = active || paused || api.management !== 'api-key';
      document.getElementById('keyActions').hidden = replace.hidden = !active;
      document.getElementById('autoLogin').hidden = !active && !paused;
      document.getElementById('autoHint').textContent = active ? 'オフにすると、このPCでもログインが必要です。' : '初回設定や再設定には自動認証をオンにしてください。';
      toggle.textContent = active ? 'オフにする' : 'オンにする';
      toggle.dataset.manage = active ? 'disable' : 'enable';
    }
    renderManagement();
    if (api.remote) managementButton.textContent = 'ログイン中';
    window.addEventListener('tanokami-auth',function(event) {
      var action = event.detail;
      if (action !== 'logout') api.password = 'set';
      if (api.management !== 'windows') api.management = action === 'login' ? 'session' : 'api-key';
      renderManagement();
      result.removeAttribute('data-error');
      result.textContent = {setup:'管理パスワードを設定しました。',reset:'再設定しました。',change:'変更しました。',login:'ログインしました。',logout:'ログアウトしました。'}[action];
    });
    managementDialog.querySelectorAll('[data-password]').forEach(function(button) {
      button.onclick = async function () {
        try { await window.tanokamiPassword(button.dataset.password); }
        catch (e) { result.setAttribute('data-error',''); result.textContent = e.message; }
      };
    });
    var actions = managementDialog.querySelectorAll('[data-manage]');
    actions.forEach(function (button) {
      button.onclick = async function () {
        var action = button.dataset.manage;
        actions.forEach(function (b) { b.disabled = true; });
        result.removeAttribute('data-error');
        result.textContent = '受信PCに表示されるWindowsの確認画面で続けてください。';
        try {
          // Always use the verified desktop session. Never send a cached admin key.
          var response = await fetch('api/v1/management/' + action, {
            method:'POST', mode:'same-origin', redirect:'error', cache:'no-store',
            headers:{'X-Tanokami-UI':'1'}
          });
          var data = await response.json();
          if (!response.ok) {
            result.setAttribute('data-error','');
            result.textContent = data.detail || '画面を再読み込みしてからやり直してください。';
          } else if (!data.applied) {
            result.textContent = 'キャンセルしました。';
          } else if (action === 'copy') {
            result.textContent = 'キーをコピーしました。1分以内に貼り付けてください。';
          } else if (action === 'rotate') {
            replace.open = false;
            result.textContent = '再発行しました。「キーをコピー」で新しいキーを取得できます。';
          } else {
            var enabled = action === 'enable';
            api.management = enabled ? 'windows' : 'api-key';
            api.controls = enabled ? 'active' : 'paused';
            replace.open = false;
            renderManagement();
            result.textContent = enabled ? '自動認証をオンにしました。' : '自動認証をオフにしました。';
          }
        } catch (error) {
          result.setAttribute('data-error','');
          result.textContent = '結果を確認できません。画面を再読み込みして設定を確認してください。';
        } finally {
          actions.forEach(function (b) { b.disabled = false; });
        }
      };
    });
    managementButton.onclick = function () { managementDialog.showModal(); };
    document.getElementById('managementClose').onclick = function () { managementDialog.close(); };
    if (location.hash === '#management') managementDialog.showModal();
  }
  var pairs = [
    ['moistMin', 'moistMax', 'moistError'],
    ['tempMin', 'tempMax', 'tempError'],
    ['phMin', 'phMax', 'phError'],
    ['ecMin', 'ecMax', 'ecError']
  ];
  var lastLayout = window.TanokamiMapStore.loadLayout();
  function markDirty() {
    revision++;
    if (dirty) return;
    dirty = true;
    saveBtn.disabled = false;
    saveState.textContent = '未保存の変更';
    saveState.classList.add('dirty');
  }
  function num(id) { return parseFloat(document.getElementById(id).value); }
  function intervalMinutes() { return parseInt(document.getElementById('interval').value, 10); }
  function checkPair(minId, maxId, errId) {
    var input = document.getElementById(minId);
    var err = document.getElementById(errId);
    var bad = !isFinite(num(minId)) || !isFinite(num(maxId)) || num(minId) >= num(maxId);
    if (input.dataset.unset === 'true' && input.value === '' && document.getElementById(maxId).value === '') bad = false;
    input.classList.toggle('is-error', bad);
    document.getElementById(maxId).classList.toggle('is-error', bad);
    err.classList.toggle('show', bad);
    return !bad;
  }
  function validate() {
    var ok = true;
    pairs.forEach(function (p) { if (!checkPair(p[0], p[1], p[2])) ok = false; });
    return ok;
  }
  function updateBands() {
    if (api) {
      var crop = document.getElementById('crop').selectedOptions[0];
      var note = document.querySelector('.impact-note strong');
      if (note && crop) note.textContent = crop.textContent;
      var node = window.TANOKAMI_LIVE && window.TANOKAMI_DATA.nodes[0];
      var heading = document.querySelector('.settings-impact .card-meta');
      if (heading) heading.textContent = node ? node.id + ' ・ 最終受信 ' + node.time : '受信待ち';
      ['moist', 'temp', 'ph'].forEach(function (key, i) {
        var name = ['Moist', 'Temp', 'Ph'][i];
        var band = document.getElementById('impactBand' + name);
        var mark = document.getElementById('impactMark' + name);
        var head = band.closest('.impact-item').querySelector('.impact-head');
        var low = num(key + 'Min'), high = num(key + 'Max');
        var value = node && node.values ? node.values[key] : null;
        var valid = isFinite(low) && isFinite(high) && low < high;
        head.querySelector('span').textContent = ['土壌水分', '地温', 'pH'][i] + ' ' +
          (value == null ? '—' : value + ['%', '°C', ''][i]);
        head.querySelector('strong').textContent = valid ? TanokamiCrops.format(key, [low, high]) : '未設定';
        band.hidden = !valid;
        if (mark) mark.hidden = !valid || value == null;
        if (!valid) return;
        var min = Math.min(low, value == null ? low : value);
        var max = Math.max(high, value == null ? high : value);
        function position(v) { return 10 + (v - min) * 80 / (max - min); }
        band.style.left = position(low) + '%';
        band.style.width = position(high) - position(low) + '%';
        if (mark && value != null) mark.style.left = position(value) + '%';
      });
      return;
    }
    var moistBand = document.getElementById('impactBandMoist');
    var tempBand = document.getElementById('impactBandTemp');
    var mMin = Math.max(25, Math.min(45, num('moistMin')));
    var mMax = Math.max(25, Math.min(45, num('moistMax')));
    var tMin = Math.max(10, Math.min(25, num('tempMin')));
    var tMax = Math.max(10, Math.min(25, num('tempMax')));
    moistBand.style.left = ((mMin - 25) / 20 * 100).toFixed(1) + '%';
    moistBand.style.width = Math.max(0, (mMax - mMin) / 20 * 100).toFixed(1) + '%';
    tempBand.style.left = ((tMin - 10) / 15 * 100).toFixed(1) + '%';
    tempBand.style.width = Math.max(0, (tMax - tMin) / 15 * 100).toFixed(1) + '%';
  }
  form.addEventListener('input', markDirty);
  form.addEventListener('change', markDirty);
  form.addEventListener('input', function (event) {
    if (pairs.some(function (p) { return p.indexOf(event.target.id) !== -1; })) {
      updateBands();
    }
  });
  form.addEventListener('submit', function (event) {
    event.preventDefault();
    if (saving) return;
    if (!validate()) {
      var firstBad = form.querySelector('.input.is-error');
      if (firstBad) firstBad.focus();
      window.showToast('目安帯の下限と上限を確認してください');
      return;
    }
    if (api) {
      var cropKey = document.getElementById('crop').value;
      var cropLabel = document.getElementById('crop').selectedOptions[0]
        ? document.getElementById('crop').selectedOptions[0].textContent.trim()
        : cropKey;
      var ranges = {
        moist: [num('moistMin'), num('moistMax')],
        temp: [num('tempMin'), num('tempMax')],
        ph: [num('phMin'), num('phMax')],
        ec: [num('ecMin'), num('ecMax')]
      };
      Object.keys(ranges).forEach(function (key) {
        if (!ranges[key].every(Number.isFinite)) delete ranges[key];
      });
      var submitted = revision;
      saving = true;
      saveBtn.disabled = true;
      saveState.textContent = '保存中…';
      var farm = {
        farm_name: document.getElementById('farmName').value.trim(),
        area_text: document.getElementById('area').value.trim(),
        planted_at: document.getElementById('planted').value || null,
        farm_note: document.getElementById('farmNote').value.trim(),
        default_crop: cropKey,
        interval_minutes: intervalMinutes(),
        units: document.getElementById('units').value
      };
      // 配置エディターで保存した区画数だけを反映する。閉じたダイアログの初期値や下書きは送らない。
      var layout = window.TanokamiMapStore.loadLayout();
      if (layout && (!lastLayout || layout.rows !== lastLayout.rows || layout.cols !== lastLayout.cols)) {
        farm.map_rows = layout.rows;
        farm.map_cols = layout.cols;
      }
      api.saveFarm(farm).then(function () {
        lastLayout = layout;
        TanokamiCrops.farmName(farm.farm_name);
        return api.saveCropRanges(cropKey, cropLabel, ranges);
      }).then(function () {
        saving = false;
        dirty = revision !== submitted;
        saveBtn.disabled = !dirty;
        saveState.textContent = dirty ? '未保存の変更' : '最終保存 ' + new Date().toLocaleTimeString(window.TANOKAMI_I18N?.locale || 'ja-JP');
        saveState.classList.toggle('dirty', dirty);
        window.showToast('設定を保存しました（目安帯はアラート判定に反映されます）');
      }).catch(function (err) {
        saving = false;
        saveBtn.disabled = false;
        saveState.textContent = '保存に失敗';
        saveState.classList.add('dirty');
        window.showToast('保存に失敗しました: ' + err.message);
      });
      return;
    }
    dirty = false;
    saveBtn.disabled = true;
    saveState.textContent = '最終保存 06:02:18';
    saveState.classList.remove('dirty');
    window.showToast('設定を保存しました（デモ）');
  });
  form.addEventListener('blur', function (event) {
    var target = event.target;
    if (!target || !target.id) return;
    pairs.forEach(function (p) {
      if (p.indexOf(target.id) === -1) return;
      checkPair(p[0], p[1], p[2]);
    });
  }, true);
  window.addEventListener('beforeunload', function (event) {
    if (!dirty) return;
    event.preventDefault();
    event.returnValue = '';
  });
  try {
    var savedCrops = api ? [] : JSON.parse(window.localStorage.getItem('tanokami.customCrops.v1') || '[]');
    var cropSel = document.getElementById('crop');
    if (Array.isArray(savedCrops)) savedCrops.forEach(function (c) {
      if (!c || !c.id || !c.label) return;
      var exists = Array.from(cropSel.options).some(function (o) { return o.value === c.id; });
      if (exists) return;
      var opt = document.createElement('option');
      opt.value = c.id;
      opt.textContent = c.label;
      cropSel.appendChild(opt);
    });
  } catch (e) {}
  // 作物を切り替えると、その作物の目安帯をフォームへ読み込む（実データ時のみ）
  var cropSelect = document.getElementById('crop');
  if (cropSelect) {
    cropSelect.addEventListener('change', function () {
      if (api) {
        api.applyRanges(this.value);
        updateBands();
      }
    });
  }

  // 「更新間隔」は新規子機の既定値。稼働中の子機へ一括適用は明示ボタンで行う
  var applyIntervalRow = document.getElementById('applyIntervalRow');
  var applyIntervalBtn = document.getElementById('applyIntervalBtn');
  if (api) {
    applyIntervalRow.hidden = false;
    applyIntervalBtn.addEventListener('click', function () {
      var minutes = intervalMinutes();
      if (!window.confirm(window.TANOKAMI_I18N.t('稼働中の全子機の更新間隔を ') + minutes + window.TANOKAMI_I18N.t('分 に変更します。よろしいですか？'))) return;
      applyIntervalBtn.disabled = true;
      api.saveFarm({ interval_minutes: minutes, apply_interval_to_devices: true }).then(function (data) {
        var applied = (data && data.applied) || {};
        window.showToast(applied.note || '全子機に適用しました');
      }).catch(function (err) {
        window.showToast('適用に失敗しました: ' + err.message);
      }).finally(function () {
        applyIntervalBtn.disabled = false;
      });
    });
  }
  var textSeg = document.getElementById('textSizeSeg');
  if (textSeg && window.TANOKAMI_TEXT) {
    var markTextSize = function (size) {
      textSeg.querySelectorAll('button[data-textsize]').forEach(function (btn) {
        var on = btn.getAttribute('data-textsize') === size;
        btn.classList.toggle('on', on);
        btn.setAttribute('aria-pressed', on ? 'true' : 'false');
      });
    };
    markTextSize(window.TANOKAMI_TEXT.get());
    textSeg.addEventListener('click', function (event) {
      var btn = event.target.closest('button[data-textsize]');
      if (!btn) return;
      window.TANOKAMI_TEXT.set(btn.getAttribute('data-textsize'));
      markTextSize(window.TANOKAMI_TEXT.get());
      window.showToast('文字サイズを変更しました');
    });
    document.addEventListener('tanokami:textsize', function (event) {
      markTextSize(event.detail.textSize);
    });
  }
  updateBands();
})();

(function () {
  var DATA = window.TANOKAMI_DATA;
  if (!DATA || !Array.isArray(DATA.nodes)) return;
  var KEY = 'tanokami.mapLayout.v2';
  var LEGACY_KEY = 'tanokami.mapLayout.v1';
  var BLOCKS = ['A', 'B', 'C', 'D', 'E', 'F'];
  var dialog = document.getElementById('mapLayoutDialog');
  var editor = document.getElementById('mapEditor');
  var canvas = document.getElementById('mapEditorCanvas');
  var gridEl = document.getElementById('mapEditorGrid');
  var labelsEl = document.getElementById('mapEditorLabels');
  var pinsEl = document.getElementById('mapEditorPins');
  var readout = document.getElementById('mapEditorReadout');
  var rowsSel = document.getElementById('mapRows');
  var colsSel = document.getElementById('mapCols');
  var photoEl = document.getElementById('mapEditorPhoto');
  var photoName = document.getElementById('mapPhotoName');
  var photoPick = document.getElementById('mapPhotoPick');
  var photoRemove = document.getElementById('mapPhotoRemove');
  var photoInput = document.getElementById('mapPhotoInput');
  var sampleBtn = document.getElementById('mapSample');
  if (location.protocol !== 'file:') {
    sampleBtn.hidden = true;
    dialog.querySelector('.modal-note').textContent = '背景画像はJPG・PNG（12 MBまで）に対応し、この端末に保存します。「初期配置に戻す」でピンを格子に整列できます。';
  }
  var openBtn = document.getElementById('openMapLayout');
  var saveBtn = document.getElementById('mapSave');
  var nodes = DATA.nodes;
  var state = { rows: 3, cols: 4, positions: {}, selected: null, dragging: null, photo: null, photoInitialId: null, photoToken: 0 };
  function clamp(value, min, max) { return Math.min(max, Math.max(min, value)); }
  function blockIndex(block) {
    var i = BLOCKS.indexOf(block);
    if (i < 0) i = Math.max(0, String(block || 'A').charCodeAt(0) - 65);
    return i;
  }
  function defaultFor(node, rows, cols) {
    var bedNum = parseInt(String(node.bed).split('-')[1], 10);
    if (!isFinite(bedNum)) bedNum = 1;
    var col = clamp(bedNum - 1, 0, cols - 1);
    var row = clamp(blockIndex(node.block), 0, rows - 1);
    return {
      x: Math.round((col + 0.5) / cols * 1000) / 10,
      y: Math.round((row + 0.5) / rows * 1000) / 10
    };
  }
  function cleanupDraft() {
    if (state.photo && state.photo.isNew && state.photo.src) URL.revokeObjectURL(state.photo.src);
    state.photo = null;
    state.photoToken++;
  }
  function loadState() {
    cleanupDraft();
    var saved = window.TanokamiMapStore.loadLayout();
    var sample = !saved && window.TANOKAMI_MAP_SAMPLE ? window.TANOKAMI_MAP_SAMPLE : null;
    var source = saved || sample;
    state.rows = source ? clamp(parseInt(source.rows, 10) || 3, 1, 6) : 3;
    state.cols = source ? clamp(parseInt(source.cols, 10) || 4, 1, 8) : 4;
    state.photoInitialId = source && typeof source.imageId === 'string' ? source.imageId : null;
    state.positions = {};
    nodes.forEach(function (node) {
      var p = source && source.positions ? source.positions[node.id] : null;
      var px = p ? parseFloat(p.x) : NaN;
      var py = p ? parseFloat(p.y) : NaN;
      state.positions[node.id] = isFinite(px) && isFinite(py)
        ? { x: clamp(px, 4, 96), y: clamp(py, 6, 94) }
        : defaultFor(node, state.rows, state.cols);
    });
    state.selected = null;
    state.dragging = null;
    if (!state.photoInitialId) return;
    var token = state.photoToken;
    window.TanokamiMapStore.getPhoto(state.photoInitialId).then(function (photo) {
      if (token !== state.photoToken) return;
      if (photo) {
        state.photo = photo;
      } else {
        state.photoInitialId = null;
      }
      render();
    }).catch(function () {});
  }
  function nodeById(id) {
    for (var i = 0; i < nodes.length; i++) if (nodes[i].id === id) return nodes[i];
    return null;
  }
  function updateReadout() {
    var node = state.selected ? nodeById(state.selected) : null;
    if (!node) {
      readout.textContent = state.photo ? '画像上のピンを選ぶと座標を表示します。' : 'ピンを選ぶと座標を表示します。';
      return;
    }
    var p = state.positions[node.id];
    readout.textContent = '選択 ' + node.id + ' ・ ' + node.bed + ' ・ ' + (state.photo ? '画像内 ' : '') + 'x ' + Math.round(p.x) + '% / y ' + Math.round(p.y) + '%';
  }
  function render() {
    var hasPhoto = !!state.photo;
    dialog.classList.toggle('has-photo', hasPhoto);
    if (hasPhoto) {
      var ar = state.photo.width / state.photo.height;
      canvas.style.setProperty('--ar', ar.toFixed(5));
      photoEl.src = state.photo.src;
      photoEl.alt = state.photo.name + ' の圃場画像';
      photoEl.hidden = false;
      photoName.textContent = state.photo.name + ' ・ ' + state.photo.width + '×' + state.photo.height;
      photoRemove.disabled = false;
    } else {
      canvas.style.removeProperty('--ar');
      photoEl.hidden = true;
      photoEl.removeAttribute('src');
      photoName.textContent = '未設定（ベッド格子）';
      photoRemove.disabled = true;
    }
    gridEl.style.setProperty('--rows', state.rows);
    gridEl.style.setProperty('--cols', state.cols);
    var labels = '';
    for (var r = 0; r < state.rows; r++) {
      labels += '<span class="map-axis-label is-row" style="top:' + ((r + 0.5) / state.rows * 100).toFixed(1) + '%">' + (BLOCKS[r] || (r + 1)) + '</span>';
    }
    for (var c = 0; c < state.cols; c++) {
      labels += '<span class="map-axis-label is-col" style="left:' + ((c + 0.5) / state.cols * 100).toFixed(1) + '%">' + (c + 1) + '</span>';
    }
    labelsEl.innerHTML = labels;
    pinsEl.innerHTML = nodes.map(function (node) {
      var p = state.positions[node.id];
      var offline = node.status === 'offline';
      var selected = state.selected === node.id;
      var num = node.id.replace('node-', '');
      return '<button type="button" class="map-edit-pin' + (offline ? ' is-offline' : '') + (selected ? ' is-selected' : '') +
        '" data-node="' + esc(node.id) + '" style="left:' + esc(p.x) + '%;top:' + esc(p.y) + '%"' +
        ' aria-label="' + esc(node.id) + ' ' + esc(node.bed) + ' の位置。矢印キーで微調整" title="' + esc(node.id) + ' ' + esc(node.bed) + '">' + esc(num) + '</button>';
    }).join('');
    rowsSel.value = String(state.rows);
    colsSel.value = String(state.cols);
    updateReadout();
  }
  function syncPin(id) {
    var pin = pinsEl.querySelector('.map-edit-pin[data-node="' + id + '"]');
    if (!pin) return;
    var p = state.positions[id];
    pin.style.left = p.x + '%';
    pin.style.top = p.y + '%';
  }
  function move(id, x, y) {
    if (!state.positions[id]) return;
    state.positions[id].x = clamp(Math.round(x), 4, 96);
    state.positions[id].y = clamp(Math.round(y), 6, 94);
    syncPin(id);
    updateReadout();
  }
  function select(id) {
    state.selected = id;
    pinsEl.querySelectorAll('.map-edit-pin').forEach(function (pin) {
      pin.classList.toggle('is-selected', pin.getAttribute('data-node') === id);
    });
    updateReadout();
  }
  function snapPositions() {
    Object.keys(state.positions).forEach(function (id) {
      var p = state.positions[id];
      if (!p) return;
      var c = clamp(Math.floor(p.x / 100 * state.cols), 0, state.cols - 1);
      var r = clamp(Math.floor(p.y / 100 * state.rows), 0, state.rows - 1);
      state.positions[id] = { x: Math.round((c + 0.5) / state.cols * 100), y: Math.round((r + 0.5) / state.rows * 100) };
    });
  }
  for (var i = 1; i <= 6; i++) rowsSel.add(new Option(i + (i === 1 ? ' 区画' : ' 区画'), String(i)));
  for (var j = 1; j <= 8; j++) colsSel.add(new Option(j + (j === 1 ? ' ベッド' : ' ベッド'), String(j)));
  openBtn.addEventListener('click', function () {
    loadState();
    render();
    if (!dialog.open) dialog.showModal();
  });
  document.getElementById('mapLayoutClose').addEventListener('click', function () { dialog.close(); });
  document.getElementById('mapCancel').addEventListener('click', function () { dialog.close(); });
  dialog.addEventListener('close', cleanupDraft);
  photoPick.addEventListener('click', function () {
    photoInput.value = '';
    photoInput.click();
  });
  photoInput.addEventListener('change', function () {
    var file = photoInput.files && photoInput.files[0];
    photoInput.value = '';
    if (!file) return;
    photoPick.disabled = true;
    state.photoToken++;
    var photoToken = state.photoToken;
    window.TanokamiMapStore.preparePhoto(file).then(function (prepared) {
      if (photoToken !== state.photoToken || !dialog.open) return;
      if (state.photo && state.photo.isNew && state.photo.src) URL.revokeObjectURL(state.photo.src);
      state.photo = {
        blob: prepared.blob,
        width: prepared.width,
        height: prepared.height,
        name: prepared.name,
        isNew: true,
        src: URL.createObjectURL(prepared.blob)
      };
      state.selected = null;
      render();
      window.showToast('背景画像を読み込みました。保存で確定します。');
    }).catch(function (err) {
      window.showToast(err && err.message ? err.message : '画像を読み込めません');
    }).then(function () {
      photoPick.disabled = false;
    });
  });
  photoRemove.addEventListener('click', function () {
    if (!state.photo) return;
    if (state.photo.isNew && state.photo.src) URL.revokeObjectURL(state.photo.src);
    state.photoToken++;
    state.photo = null;
    state.selected = null;
    render();
    window.showToast('背景画像を外しました。保存で確定します。');
  });
  sampleBtn.addEventListener('click', function () {
    var sample = window.TANOKAMI_MAP_SAMPLE;
    var asset = window.TANOKAMI_FARM_MAP;
    if (!sample || !asset) return;
    if (state.photo && state.photo.isNew && state.photo.src) URL.revokeObjectURL(state.photo.src);
    state.rows = clamp(parseInt(sample.rows, 10) || 3, 1, 6);
    state.cols = clamp(parseInt(sample.cols, 10) || 4, 1, 8);
    state.positions = {};
    nodes.forEach(function (node) {
      var p = sample.positions ? sample.positions[node.id] : null;
      var px = p ? parseFloat(p.x) : NaN;
      var py = p ? parseFloat(p.y) : NaN;
      state.positions[node.id] = isFinite(px) && isFinite(py)
        ? { x: clamp(px, 4, 96), y: clamp(py, 6, 94) }
        : defaultFor(node, state.rows, state.cols);
    });
    state.selected = null;
    state.photoToken++;
    state.photo = {
      id: asset.id || 'farm-map-demo',
      width: asset.width,
      height: asset.height,
      name: asset.name || 'サンプル農場マップ',
      src: asset.src,
      isNew: false
    };
    render();
    window.showToast('サンプル農場を読み込みました。保存で確定します。');
  });
  rowsSel.addEventListener('change', function () {
    state.rows = clamp(parseInt(this.value, 10) || 3, 1, 6);
    snapPositions();
    render();
  });
  colsSel.addEventListener('change', function () {
    state.cols = clamp(parseInt(this.value, 10) || 4, 1, 8);
    snapPositions();
    render();
  });
  document.getElementById('mapReset').addEventListener('click', function () {
    state.positions = {};
    nodes.forEach(function (node) { state.positions[node.id] = defaultFor(node, state.rows, state.cols); });
    state.selected = null;
    render();
  });
  pinsEl.addEventListener('pointerdown', function (event) {
    var pin = event.target.closest('.map-edit-pin');
    if (!pin) return;
    event.preventDefault();
    var id = pin.getAttribute('data-node');
    state.dragging = id;
    select(id);
    pin.classList.add('is-dragging');
    try { pin.setPointerCapture(event.pointerId); } catch (e) {}
  });
  pinsEl.addEventListener('pointermove', function (event) {
    if (!state.dragging) return;
    var rect = canvas.getBoundingClientRect();
    if (!rect.width || !rect.height) return;
    move(state.dragging, (event.clientX - rect.left) / rect.width * 100, (event.clientY - rect.top) / rect.height * 100);
  });
  function endDrag(event) {
    if (!state.dragging) return;
    var pin = pinsEl.querySelector('.map-edit-pin[data-node="' + state.dragging + '"]');
    if (pin) {
      pin.classList.remove('is-dragging');
      try { pin.releasePointerCapture(event.pointerId); } catch (e) {}
    }
    state.dragging = null;
  }
  pinsEl.addEventListener('pointerup', endDrag);
  pinsEl.addEventListener('pointercancel', endDrag);
  pinsEl.addEventListener('click', function (event) {
    var pin = event.target.closest('.map-edit-pin');
    if (!pin) return;
    select(pin.getAttribute('data-node'));
  });
  pinsEl.addEventListener('keydown', function (event) {
    var pin = event.target.closest('.map-edit-pin');
    if (!pin) return;
    var step = event.shiftKey ? 5 : 1;
    var dx = 0, dy = 0;
    if (event.key === 'ArrowLeft') dx = -step;
    else if (event.key === 'ArrowRight') dx = step;
    else if (event.key === 'ArrowUp') dy = -step;
    else if (event.key === 'ArrowDown') dy = step;
    else return;
    event.preventDefault();
    var id = pin.getAttribute('data-node');
    var p = state.positions[id];
    if (!p) return;
    select(id);
    move(id, p.x + dx, p.y + dy);
    pin.focus();
  });
  saveBtn.addEventListener('click', function () {
    if (saveBtn.disabled) return;
    saveBtn.disabled = true;
    var positions = {};
    nodes.forEach(function (node) {
      var p = state.positions[node.id] || defaultFor(node, state.rows, state.cols);
      positions[node.id] = { x: clamp(Math.round(p.x), 4, 96), y: clamp(Math.round(p.y), 6, 94) };
    });
    var previousId = state.photoInitialId;
    var newId = null;
    var imageId = previousId;
    Promise.resolve().then(function () {
      if (!state.photo) { imageId = null; return null; }
      if (!state.photo.isNew) { imageId = state.photo.id; return null; }
      return window.TanokamiMapStore.savePhoto(state.photo).then(function (stored) {
        newId = stored.id;
        imageId = stored.id;
      });
    }).then(function () {
      var result = window.TanokamiMapStore.saveLayout({
        v: 2,
        imageId: imageId,
        rows: state.rows,
        cols: state.cols,
        positions: positions,
        savedAt: new Date().toISOString()
      });
      if (!result || !result.ok) throw new Error('この環境では配置を保存できません。ブラウザの保存設定を確認してください。');
      var mode = result.mode;
      if (previousId && previousId !== imageId) {
        return window.TanokamiMapStore.deletePhoto(previousId).then(function () { return mode; });
      }
      return mode;
    }).then(function (mode) {
      cleanupDraft();
      dialog.close();
      var suffix = mode && mode !== 'local' ? '（このタブ内に保存）' : '';
      window.showToast((imageId ? '背景画像と配置を保存しました。' : 'マップ配置を保存しました。') + suffix);
    }).catch(function (err) {
      if (newId) window.TanokamiMapStore.deletePhoto(newId);
      window.showToast(err && err.message ? err.message : '配置を保存できませんでした');
    }).then(function () {
      saveBtn.disabled = false;
    });
  });
})();
