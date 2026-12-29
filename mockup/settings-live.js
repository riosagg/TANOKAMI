/* 設定画面（settings.html）を実データ API に接続する補助スクリプト。
 *
 * - 圃場名・面積・定植日・メモ・作物・更新間隔・表示単位 → PATCH /api/v1/settings/farm
 * - 目安帯（水分/地温/pH/EC）→ POST /api/v1/settings/crops（作物プロファイル）
 * - しきい値（余裕幅など）→ PATCH /api/v1/settings/thresholds
 *
 * mockup/settings.html の後に読み込む。操作見本は file: で開いたときに限る。
 */
(function () {
  var api = {};
  var remote = null;
  var booted = false;

  var request = window.tanokamiRequest;

  function syncJson(path) {
    try {
      var xhr = new XMLHttpRequest();
      xhr.open('GET', path, false);
      if (location.protocol === 'https:') xhr.setRequestHeader('X-Tanokami-UI', '1');
      xhr.send(null);
      api.management = xhr.getResponseHeader('X-Tanokami-Management');
      api.password = xhr.getResponseHeader('X-Tanokami-Password');
      api.remote = xhr.getResponseHeader('X-Tanokami-Remote') === '1';
      api.controls = xhr.getResponseHeader('X-Tanokami-Controls');
      if (xhr.status === 200) return JSON.parse(xhr.responseText);
    } catch (e) {
    }
    return null;
  }

  // 圃場名・作物・目安帯をフォームへ流し込む
  api.hydrate = function () {
    if (!remote || !remote.farm) return false;
    var farm = remote.farm;
    function set(id, value) {
      var el = document.getElementById(id);
      if (el) el.value = value ?? '';
    }
    set('farmName', farm.farm_name);
    // 旧版の初期値が3つ揃っているときのみ未入力扱い。表示時にはDBを更新しない。
    var sample = farm.area_text === '1,250 m²' && farm.planted_at === '2026-10-18' &&
      farm.farm_note === '北区画は排水良好。南側は午後に強い日差しが入る。';
    set('area', sample ? '' : farm.area_text);
    set('planted', sample ? '' : farm.planted_at);
    set('farmNote', sample ? '' : farm.farm_note);
    // 更新間隔は「5分/10分/30分」の選択肢なので、値の一致する option を選ぶ
    var intervalSelect = document.getElementById('interval');
    if (intervalSelect && farm.interval_minutes) {
      var wanted = String(farm.interval_minutes) + '分';
      var matched = Array.from(intervalSelect.options).some(function (option) {
        if (option.value === wanted) {
          intervalSelect.value = option.value;
          return true;
        }
        return false;
      });
      if (!matched) {
        var extra = document.createElement('option');
        extra.textContent = wanted;
        intervalSelect.appendChild(extra);
        intervalSelect.value = extra.value;
      }
    }
    if (farm.units) set('units', farm.units);

    var cropSelect = document.getElementById('crop');
    if (cropSelect && Array.isArray(remote.crops)) {
      var currentKey = farm.default_crop;
      cropSelect.innerHTML = '';
      remote.crops.forEach(function (crop) {
        var option = document.createElement('option');
        option.value = crop.crop;
        option.translate = false;
        option.textContent = crop.label;
        if (crop.crop === currentKey) option.selected = true;
        cropSelect.appendChild(option);
      });
    }
    api.applyRanges(cropSelect.value);
    return true;
  };

  // 作物の目安帯をフォームへ反映
  api.applyRanges = function (cropKey) {
    if (!remote || !Array.isArray(remote.crops)) return;
    var crop = remote.crops.filter(function (item) { return item.crop === cropKey; })[0];
    var ranges = crop?.ranges || {};
    function pair(key, minId, maxId) {
      var pairValues = ranges[key] || ['', ''];
      var low = document.getElementById(minId);
      var high = document.getElementById(maxId);
      [low, high].forEach(function (input, i) {
        if (!input) return;
        input.value = pairValues[i];
        input.placeholder = ranges[key] ? '' : '未設定';
        input.dataset.unset = String(!ranges[key]);
      });
    }
    pair('moist', 'moistMin', 'moistMax');
    pair('temp', 'tempMin', 'tempMax');
    pair('ph', 'phMin', 'phMax');
    pair('ec', 'ecMin', 'ecMax');
  };

  api.live = false;
  api.remote = null;

  api.refresh = function () {
    return request('GET', 'api/v1/settings').then(function (data) {
      remote = data;
      api.remote = data;
      api.live = true;
      return data;
    });
  };

  // 圃場設定の保存
  api.saveFarm = function (payload) {
    return request('PATCH', 'api/v1/settings/farm', payload).then(function (data) {
      remote = data;
      api.remote = data;
      return data;
    });
  };

  // 目安帯の保存（作物プロファイルを更新）
  api.saveCropRanges = function (cropKey, label, ranges) {
    return request('POST', 'api/v1/settings/crops', {
      crop: cropKey,
      label: label,
      ranges: ranges
    }).then(function (data) {
      remote = data;
      api.remote = data;
      return data;
    });
  };

  // しきい値の保存
  api.saveThresholds = function (payload) {
    return request('PATCH', 'api/v1/settings/thresholds', payload).then(function (data) {
      remote = data;
      api.remote = data;
      return data;
    });
  };

  // 起動時に同期取得（画面の初期化より前に値を差し込むため）
  api.boot = function () {
    if (booted || location.protocol === 'file:') return remote;
    booted = true;
    var data = syncJson('api/v1/settings');
    if (data && data.farm && Array.isArray(data.crops)) {
      remote = data;
      api.remote = data;
      api.live = true;
      window.TANOKAMI_SETTINGS = data;
      window.TANOKAMI_SETTINGS_LIVE = true;
      api.hydrate();
      var pill = document.querySelector('.demo-pill');
      if (pill) pill.textContent = '実データ';
      var foot = document.querySelector('.footer-left span:not(.demo-pill)');
      if (foot) foot.textContent = '設定はサーバ（SQLite）に保存。目安帯はアラート判定に反映されます。';
    }
    return remote;
  };

  window.TANOKAMI_SETTINGS_API = api;
  api.boot();
  if (location.protocol !== 'file:' && !api.live) window.tanokamiReceiverError();
})();
