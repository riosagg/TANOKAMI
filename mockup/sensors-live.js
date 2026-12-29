/* 子機とセンサー画面（sensors.html）を実データ API に接続する補助スクリプト。
 *
 * mockup/field-data.js の後に読み込まれ、window.TANOKAMI_DATA を
 * サーバ（/api/v1/data.js + /api/v1/sensor-types + /api/v1/calibrations）で置き換える。
 * 操作見本は file: で開いたときに限る。
 */
(function () {
  var LIVE_KEY = 'TANOKAMI_LIVE';
  var api = {};

  function syncText(path) {
    try {
      var xhr = new XMLHttpRequest();
      xhr.open('GET', path, false);
      xhr.send(null);
      if (xhr.status === 200) return xhr.responseText;
    } catch (e) {
    }
    return null;
  }

  function syncJson(path) {
    var text = syncText(path);
    if (!text) return null;
    try {
      return JSON.parse(text);
    } catch (e) {
      return null;
    }
  }

  // api/v1/data.js は JS（window.TANOKAMI_DATA = {...};）なので JSON 部分を取り出す
  function loadLiveData() {
    var text = syncText('api/v1/data.js');
    if (!text) return null;
    return parseLiveData(text);
  }

  function parseLiveData(text) {
    var match = text.match(/^window\.TANOKAMI_DATA = (.+);[\t ]*\r?$/m);
    if (!match) return null;
    try { return JSON.parse(match[1]); } catch (e) { return null; }
  }

  function updateReceiptDate(data) {
    // 校正の実施日には最終受信日ではなく今日を使う。
    window.TANOKAMI_TODAY = new Date().toLocaleDateString('sv-SE', {timeZone: 'Asia/Tokyo'});
    var header = document.querySelector('.today');
    if (!header || !data.today) return;
    var date = new Date(data.today + 'T00:00:00');
    var hasReading = data.nodes.some(function (node) { return node.time && node.time !== '—'; });
    header.querySelector('strong').textContent = (date.getMonth() + 1) + '/' + date.getDate() + ' ' + '日月火水木金土'.charAt(date.getDay());
    header.querySelector('span').textContent = hasReading && data.updated ? data.updated.slice(11, 16) + ' 受信' : '受信待ち';
  }

  function toDeviceId(displayId) {
    var id = String(displayId || '').trim();
    return id;
  }

  var request = window.tanokamiRequest;

  // --- 起動時の差し込み -----------------------------------------------------
  if (location.protocol === 'file:') return;
  var data = loadLiveData();
  if (!data || !Array.isArray(data.nodes)) return window.tanokamiReceiverError();

  var types = syncJson('api/v1/sensor-types');
  if (types && types.sensor_types && types.sensor_types.length) {
    data.sensorTypes = types.sensor_types;
  }

  var calibrations = syncJson('api/v1/calibrations?limit=1000');
  var historyByNode = {};
  ((calibrations && calibrations.calibrations) || []).forEach(function (row) {
    var displayId = String(row.device_id || '').replace(/^soil-/, '');
    if (!historyByNode[displayId]) historyByNode[displayId] = [];
    historyByNode[displayId].push({
      date: row.performed_at,
      types: row.types || [],
      by: row.performed_by || '',
      note: row.note || ''
    });
  });

  data.nodes.forEach(function (node) {
    node.history = historyByNode[node.id] || [];
  });

  var settings = syncJson('api/v1/settings');
  if (!settings || !calibrations || !types) return window.tanokamiReceiverError();
  window.TANOKAMI_SETTINGS = settings;
  data.crops = settings.crops || [];
  window.TANOKAMI_DATA = data;
  updateReceiptDate(data);
  window[LIVE_KEY] = true;

  var pill = document.querySelector('.demo-pill');
  if (pill) pill.textContent = '実データ';

  // --- 書き込み API --------------------------------------------------------
  api.live = true;
  api.saveCrop = function (payload) {
    return request('POST', 'api/v1/settings/crops', payload);
  };
  var modelData = syncJson('api/v1/sensor-models');
  api.models = modelData && modelData.config_version === 2 ? modelData.models : [];
  api.probe = modelData?.probe_version === 1;
  api.probeGroups = api.probe && modelData.probe_groups === true;
  api.configureModel = function (id, model, payload) {
    var path = 'api/v1/devices/' + encodeURIComponent(toDeviceId(id)) + '/models/' + encodeURIComponent(model);
    return request(payload ? 'PUT' : 'DELETE', path, payload || undefined);
  };
  api.refresh = async function () {
    var response = await fetch('api/v1/data.js', {cache: 'no-store'});
    if (!response.ok) throw new Error('受信機に接続できません。');
    var fresh = parseLiveData(await response.text());
    if (!fresh || !Array.isArray(fresh.nodes)) throw new Error('受信機の応答を読み取れません。');
    updateReceiptDate(fresh);
    return fresh.nodes;
  };
  api.toDeviceId = toDeviceId;

  api.addNode = function (node, sensorTypes) {
    return request('POST', 'api/v1/devices', {
      display_id: node.id,
      bed: node.bed,
      crop: node.crop,
      depth_cm: parseFloat(String(node.depth).replace(/[^0-9.]/g, '')) || null,
      calibrated_at: node.cal || null,
      note: node.note || '',
      sensors: (sensorTypes || []).slice()
    });
  };

  api.patchNode = function (id, node) {
    return request('PATCH', 'api/v1/devices/' + encodeURIComponent(toDeviceId(id)), {
      bed: node.bed,
      crop: node.crop,
      depth_cm: parseFloat(String(node.depth).replace(/[^0-9.]/g, '')) || null,
      note: node.note || ''
    });
  };

  api.addPart = function (id, type, depth, cal, note) {
    return request('POST', 'api/v1/devices/' + encodeURIComponent(toDeviceId(id)) + '/sensors', {
      type: type,
      depth: depth || null,
      cal: cal || null,
      note: note || ''
    });
  };

  api.patchPart = function (id, type, depth, cal, note, previousType) {
    var base = 'api/v1/devices/' + encodeURIComponent(toDeviceId(id)) + '/sensors/';
    if (previousType && previousType !== type) {
      // 種別の変更は「外して付け直す」
      return request('DELETE', base + encodeURIComponent(previousType)).then(function () {
        return request('POST', 'api/v1/devices/' + encodeURIComponent(toDeviceId(id)) + '/sensors', {
          type: type, depth: depth || null, cal: cal || null, note: note || ''
        });
      });
    }
    return request('PATCH', base + encodeURIComponent(type), {
      depth: depth || null,
      cal: cal || null,
      note: note || ''
    });
  };

  api.removePart = function (id, type) {
    return request('DELETE', 'api/v1/devices/' + encodeURIComponent(toDeviceId(id)) + '/sensors/' + encodeURIComponent(type));
  };

  api.addCalibration = function (id, date, types, by, note) {
    return request('POST', 'api/v1/devices/' + encodeURIComponent(toDeviceId(id)) + '/calibrations', {
      performed_at: date,
      types: types,
      performed_by: by,
      note: note || ''
    });
  };

  api.deleteNode = function (id) {
    return request('DELETE', 'api/v1/devices/' + encodeURIComponent(toDeviceId(id)));
  };

  api.addType = function (type) {
    var key = String(type.key || '');
    if (!/^[a-z0-9][a-z0-9-]{0,46}$/.test(key)) key = 'type-' + Date.now().toString(36);
    return request('POST', 'api/v1/sensor-types', {
      key: key,
      name: type.name,
      units: type.units || ['none'],
      unit: type.unit || 'none',
      cal_days: type.calDays || 180
    });
  };

  api.deleteType = function (key) {
    return request('DELETE', 'api/v1/sensor-types/' + encodeURIComponent(key));
  };

  window.TANOKAMI_SENSORS_API = api;
})();
