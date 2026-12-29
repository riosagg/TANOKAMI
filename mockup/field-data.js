(function () {
  var sensor = function (type, depth, cal) { return { type: type, depth: depth, cal: cal, note: '' }; };

  var sensorTypes = [
    { key: 'moist', name: '土壌水分', units: ['pct'], unit: 'pct', calDays: 180 },
    { key: 'temp', name: '地温', units: ['c', 'f'], unit: 'c', calDays: 180 },
    { key: 'ph', name: 'pH', units: ['none'], unit: 'none', calDays: 60 },
    { key: 'ec', name: 'EC', units: ['us', 'ms'], unit: 'us', calDays: 180 },
    { key: 'n', name: '窒素 N', units: ['mgkg'], unit: 'mgkg', calDays: 180 },
    { key: 'p', name: 'リン P', units: ['mgkg'], unit: 'mgkg', calDays: 180 },
    { key: 'k', name: 'カリウム K', units: ['mgkg'], unit: 'mgkg', calDays: 180 },
    { key: 'co2', name: 'CO2', units: ['ppm'], unit: 'ppm', calDays: 180 }
  ];

  var nodes = [
    {
      id: 'node-01', bed: 'A-1', block: 'A', crop: 'spinach', cropLabel: 'ほうれん草',
      sensors: [sensor('moist', '10 cm', '2026-09-12'), sensor('temp', '10 cm', '2026-09-12'), sensor('ph', '10 cm', '2026-09-12'), sensor('ec', '10 cm', '2026-09-12'), sensor('co2', '10 cm', '2026-09-12')],
      depth: '10 cm', cal: '2026-09-12', battery: '82%', signal: '−61 dBm', time: '06:00:12',
      status: 'online', quality: '良好', note: '北区画。日当たり良好。',
      values: { moist: 32.5, temp: 18.6, ph: 6.4, ec: 420, n: 85, p: 42, k: 110, co2: 620 }
    },
    {
      id: 'node-02', bed: 'A-2', block: 'A', crop: 'spinach', cropLabel: 'ほうれん草',
      sensors: [sensor('moist', '10 cm', '2026-09-12'), sensor('temp', '10 cm', '2026-09-12'), sensor('ph', '10 cm', '2026-09-12'), sensor('ec', '10 cm', '2026-09-12')],
      depth: '10 cm', cal: '2026-09-12', battery: '79%', signal: '−64 dBm', time: '06:00:12',
      status: 'online', quality: '良好', note: '北区画。',
      values: { moist: 35.2, temp: 18.9, ph: 6.4, ec: 405, n: 88, p: 43, k: 108 }
    },
    {
      id: 'node-03', bed: 'B-1', block: 'B', crop: 'spinach', cropLabel: 'ほうれん草',
      sensors: [sensor('moist', '10 cm', '2026-10-02'), sensor('temp', '10 cm', '2026-10-02'), sensor('ph', '10 cm', '2026-10-02'), sensor('ec', '10 cm', '2026-10-02')],
      depth: '10 cm', cal: '2026-10-02', battery: '88%', signal: '−58 dBm', time: '06:00:12',
      status: 'online', quality: '良好', note: '中央区画。',
      values: { moist: 33.8, temp: 18.4, ph: 6.3, ec: 388 }
    },
    {
      id: 'node-04', bed: 'B-2', block: 'B', crop: 'spinach', cropLabel: 'ほうれん草',
      sensors: [sensor('moist', '10 cm', '2026-08-28'), sensor('temp', '10 cm', '2026-08-28'), sensor('ph', '10 cm', '2026-08-28')],
      depth: '10 cm', cal: '2026-08-28', battery: '74%', signal: '−78 dBm', time: '05:30',
      status: 'offline', quality: '要校正', note: '通信途絶。最終受信値を保持。',
      values: { moist: 29.4, temp: 17.8, ph: 6.5 }
    },
    {
      id: 'node-05', bed: 'C-1', block: 'C', crop: 'spinach', cropLabel: 'ほうれん草',
      sensors: [sensor('moist', '12 cm', '2026-09-20'), sensor('temp', '12 cm', '2026-09-20'), sensor('ph', '12 cm', '2026-09-20'), sensor('ec', '12 cm', '2026-09-20'), sensor('co2', '12 cm', '2026-09-20')],
      depth: '12 cm', cal: '2026-09-20', battery: '68%', signal: '−71 dBm', time: '06:00:12',
      status: 'online', quality: '良好', note: '南区画。電池交換を計画。',
      values: { moist: 34.7, temp: 18.7, ph: 6.6, ec: 455, co2: 640 }
    },
    {
      id: 'node-06', bed: 'C-2', block: 'C', crop: 'spinach', cropLabel: 'ほうれん草',
      sensors: [sensor('moist', '12 cm', '2026-09-20'), sensor('temp', '12 cm', '2026-09-20')],
      depth: '12 cm', cal: '2026-09-20', battery: '91%', signal: '−60 dBm', time: '06:00:12',
      status: 'online', quality: '良好', note: 'pH・ECは未搭載。',
      values: { moist: 33.9, temp: 18.5 }
    },
    {
      id: 'node-07', bed: 'A-3', block: 'A', crop: 'komatsuna', cropLabel: '小松菜',
      sensors: [sensor('moist', '10 cm', '2026-10-05'), sensor('temp', '10 cm', '2026-10-05'), sensor('ph', '10 cm', '2026-10-05'), sensor('ec', '10 cm', '2026-10-05'), sensor('n', '10 cm', '2026-10-05'), sensor('p', '10 cm', '2026-10-05'), sensor('k', '10 cm', '2026-10-05')],
      depth: '10 cm', cal: '2026-10-05', battery: '76%', signal: '−66 dBm', time: '06:00:12',
      status: 'online', quality: '良好', note: '北区画。養分センサー搭載。',
      values: { moist: 31.2, temp: 18.1, ph: 6.5, ec: 470, n: 92, p: 40, k: 120 }
    },
    {
      id: 'node-08', bed: 'A-4', block: 'A', crop: 'komatsuna', cropLabel: '小松菜',
      sensors: [sensor('moist', '10 cm', '2026-09-28'), sensor('temp', '10 cm', '2026-09-28'), sensor('ph', '10 cm', '2026-09-28'), sensor('ec', '10 cm', '2026-09-28')],
      depth: '10 cm', cal: '2026-09-28', battery: '84%', signal: '−63 dBm', time: '06:00:12',
      status: 'online', quality: '良好', note: '北区画。',
      values: { moist: 32.8, temp: 18.3, ph: 6.6, ec: 455 }
    },
    {
      id: 'node-09', bed: 'B-3', block: 'B', crop: 'komatsuna', cropLabel: '小松菜',
      sensors: [sensor('moist', '10 cm', '2026-08-15'), sensor('temp', '10 cm', '2026-08-15'), sensor('ph', '10 cm', '2026-08-15'), sensor('ec', '10 cm', '2026-08-15'), sensor('co2', '10 cm', '2026-08-15')],
      depth: '10 cm', cal: '2026-08-15', battery: '71%', signal: '−74 dBm', time: '06:00:12',
      status: 'online', quality: '良好', note: '中央区画。電波やや弱。',
      values: { moist: 30.4, temp: 17.9, ph: 6.4, ec: 510, co2: 590 }
    },
    {
      id: 'node-10', bed: 'B-4', block: 'B', crop: 'komatsuna', cropLabel: '小松菜',
      sensors: [sensor('moist', '12 cm', '2026-10-10'), sensor('temp', '12 cm', '2026-10-10')],
      depth: '12 cm', cal: '2026-10-10', battery: '90%', signal: '−57 dBm', time: '06:00:12',
      status: 'online', quality: '良好', note: 'pH・ECは未搭載。',
      values: { moist: 33.1, temp: 18.2 }
    },
    {
      id: 'node-11', bed: 'C-3', block: 'C', crop: 'lettuce', cropLabel: 'リーフレタス',
      sensors: [sensor('moist', '18 cm', '2026-09-30'), sensor('temp', '18 cm', '2026-09-30'), sensor('ph', '18 cm', '2026-09-30'), sensor('ec', '18 cm', '2026-09-30'), sensor('co2', '18 cm', '2026-09-30')],
      depth: '18 cm', cal: '2026-09-30', battery: '66%', signal: '−69 dBm', time: '06:00:12',
      status: 'online', quality: '良好', note: '南区画。深さ18cm。',
      values: { moist: 36.4, temp: 17.6, ph: 6.2, ec: 520, co2: 610 }
    },
    {
      id: 'node-12', bed: 'C-4', block: 'C', crop: 'lettuce', cropLabel: 'リーフレタス',
      sensors: [sensor('moist', '18 cm', '2026-09-30'), sensor('temp', '18 cm', '2026-09-30'), sensor('ph', '18 cm', '2026-09-30'), sensor('ec', '18 cm', '2026-09-30'), sensor('n', '18 cm', '2026-09-30'), sensor('p', '18 cm', '2026-09-30'), sensor('k', '18 cm', '2026-09-30')],
      depth: '18 cm', cal: '2026-09-30', battery: '80%', signal: '−62 dBm', time: '06:00:12',
      status: 'online', quality: '良好', note: '南区画。養分センサー搭載。',
      values: { moist: 35.8, temp: 17.8, ph: 6.1, ec: 540, n: 95, p: 45, k: 125 }
    }
  ];

  window.TANOKAMI_DATA = {
    sensorTypes: sensorTypes,
    nodes: nodes,
    today: '2026-11-20',
    updated: '2026-11-20 06:00'
  };
})();
