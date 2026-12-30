(function () {
  var ranges = {
    '24h': {
      label: '24時間', short: '24h', start: '06:00', mid: '18:00', end: '06:00', step: '1時間ごと',
      moist: [31.8, 31.9, 32.0, 32.3, 32.5, 32.6, 32.4, 32.2, 32.5],
      temp: [17.8, 18.0, 18.5, 19.2, 19.6, 19.3, 18.8, 18.2, 18.6],
      kpi: ['32.4', '18.6', '0.0', '19.6']
    },
    '7d': {
      label: '7日', short: '7日', start: '11/14', mid: '11/17', end: '11/20', step: '1時間ごと',
      moist: [32.0, 32.4, 32.9, 33.1, 32.8, 33.0, 32.7, 32.9, 32.8, 33.0, 32.6, 32.8, 32.5],
      temp: [18.0, 18.4, 18.7, 19.0, 19.6, 19.2, 18.6, 18.2, 18.5, 18.9, 18.3, 17.9, 18.6],
      kpi: ['32.8', '18.4', '2.1', '19.6']
    },
    '30d': {
      label: '30日', short: '30日', start: '10/22', mid: '11/05', end: '11/20', step: '3日ごと',
      moist: [33.2, 33.5, 33.1, 32.6, 32.9, 33.3, 33.7, 33.4, 33.0, 32.8, 33.1, 32.9],
      temp: [18.8, 19.1, 19.4, 18.9, 18.2, 17.8, 18.1, 18.7, 19.2, 18.6, 18.0, 18.2],
      kpi: ['33.1', '18.2', '1.8', '19.8']
    },
    '3m': {
      label: '3か月', short: '3か月', start: '08/20', mid: '10/05', end: '11/20', step: '週ごと',
      moist: [35.6, 35.1, 34.4, 34.7, 35.2, 34.8, 34.1, 33.6, 33.2, 33.5, 32.9, 33.1, 32.8],
      temp: [24.6, 24.2, 23.5, 22.8, 21.9, 20.7, 19.4, 18.6, 17.9, 18.2, 18.8, 18.1, 18.4],
      kpi: ['34.1', '20.5', '0.6', '24.6']
    },
    '6m': {
      label: '半年', short: '半年', start: '05/20', mid: '08/20', end: '11/20', step: '2週ごと',
      moist: [34.2, 34.8, 35.4, 35.1, 34.6, 34.9, 35.3, 34.7, 34.1, 33.5, 33.0, 32.7, 32.8],
      temp: [22.4, 23.6, 24.6, 24.1, 23.4, 22.7, 21.8, 20.6, 19.5, 18.7, 18.2, 17.9, 18.4],
      kpi: ['34.2', '21.2', '0.3', '24.6']
    }
  };
  var TODAY = '2026-11-20';
  var FARM = '第一圃場';
  var nodeMeta = {
    'node-01': { bed: 'A-1', crop: 'ほうれん草', moisture: 32.5, temp: 18.6, ph: 6.4, ec: 832, hasPh: true, hasEc: true },
    'node-02': { bed: 'A-2', crop: 'ほうれん草', moisture: 35.2, temp: 18.9, ph: 6.4, ec: 858, hasPh: true, hasEc: true },
    'node-03': { bed: 'B-1', crop: 'ほうれん草', moisture: 33.8, temp: 18.4, ph: 6.3, ec: 826, hasPh: true, hasEc: true },
    'node-04': { bed: 'B-2', crop: 'ほうれん草', moisture: 29.4, temp: 17.8, ph: 6.5, ec: null, hasPh: true, hasEc: false },
    'node-05': { bed: 'C-1', crop: 'ほうれん草', moisture: 34.7, temp: 18.7, ph: 6.4, ec: 884, hasPh: true, hasEc: true },
    'node-06': { bed: 'C-2', crop: 'ほうれん草', moisture: 33.9, temp: 18.5, ph: null, ec: null, hasPh: false, hasEc: false }
  };
  var exportIntervals = {
    '5m': { label: '5分', minutes: 5 },
    '10m': { label: '10分', minutes: 10 },
    '15m': { label: '15分', minutes: 15 },
    '1h': { label: '1時間', minutes: 60 },
    '3h': { label: '3時間', minutes: 180 },
    '1d': { label: '1日', minutes: 1440 }
  };
  var defaultInterval = { '24h': '10m', '7d': '1h', '30d': '3h', '3m': '1d', '6m': '1d' };
  var gapStart = Date.UTC(2026, 10, 17, 18, 0);
  var gapEnd = Date.UTC(2026, 10, 18, 6, 0);
  var rangeBounds = {
    '24h': [2026, 10, 19, 6, 0, 2026, 10, 20, 6, 0],
    '7d': [2026, 10, 14, 6, 0, 2026, 10, 20, 6, 0],
    '30d': [2026, 9, 22, 6, 0, 2026, 10, 20, 6, 0],
    '3m': [2026, 7, 20, 6, 0, 2026, 10, 20, 6, 0],
    '6m': [2026, 4, 20, 6, 0, 2026, 10, 20, 6, 0]
  };
  var current = location.protocol === 'file:' ? '7d' : '24h';
  var LIVE_RANGE = TrendView.ranges;
  var LIVE_COL = { moisture: 'soil_moisture_pct', temp: 'soil_temperature_c', ph: 'soil_ph', ec: 'soil_ec_us_cm', n: 'nitrogen_est_mg_kg', p: 'phosphorus_est_mg_kg', k: 'potassium_est_mg_kg', salt: 'salt_est_raw' };
  var live = { on: false, nodes: [], ranges: {}, today: '', updated: '', lastAt: 0, primary: null };

  function tsParts(ts) {
    var m = /^(\d{4})-(\d{2})-(\d{2})[T ](\d{2}):(\d{2})(?::(\d{2}))?/.exec(String(ts || ''));
    return m ? { y: +m[1], mo: +m[2], d: +m[3], h: +m[4], mi: +m[5], s: +(m[6] || 0) } : null;
  }
  function liveFetchJson(path) {
    return fetch(path, { cache: 'no-store' }).then(function (res) {
      if (!res.ok) throw new Error('api');
      return res.json();
    });
  }
  function liveNodeId(node) {
    return node ? node.display_id || node.id || String(node.device_id || '').replace(/^soil-/, '') : '';
  }
  function liveNodeValue(node, metricKey) {
    if (!node || !node.values) return null;
    var v = node.values[LIVE_COL[metricKey]];
    return v === null || v === undefined ? null : v;
  }
  function liveSeries(metricKey, key) {
    var r = live.ranges[key];
    if (!r || !r.series) return null;
    return r.series[metricKey] || null;
  }
  function liveHasValues(series) {
    return (series || []).some(function (v) { return v !== null && v !== undefined && isFinite(v); });
  }
  function liveSeriesAt(metricKey, key, atMs) {
    var r = live.ranges[key];
    if (!r || !r.series || !r.series[metricKey]) return null;
    var i = r.points.findIndex(function (p) { return Date.parse(p.ts) === atMs; });
    return i < 0 ? null : r.series[metricKey][i];
  }
  function liveMissingPct(key) {
    var r = live.ranges[key];
    if (!r || !r.series || !r.series.moisture || !r.series.moisture.length) return '—';
    if ((LIVE_RANGE[key] || {}).hours > 168) return '—';
    var channels = chartState.slots.filter(slot => slot.visible).map(slot => r.series[slot.key]).filter(Boolean);
    if (!channels.length) return '—';
    var s = r.series.moisture;
    var start = -1;
    for (var i = 0; i < s.length; i += 1) {
      if (channels.some(values => values[i] != null)) { start = i; break; }
    }
    if (start < 0) return '—';
    var seg = channels.flatMap(values => values.slice(start));
    var miss = seg.filter(v => v == null).length;
    return ((miss / seg.length) * 100).toFixed(1);
  }
  var intervalSelect = document.getElementById('chartInterval');
  var historyRequest = 0;

  function loadHistory(key) {
    current = key;
    var request = ++historyRequest;
    var cfg = LIVE_RANGE[key];
    var selected = envState.scope === 'node' ? live.nodes.filter(function (n) {
      return liveNodeId(n) === envState.node;
    }) : live.nodes;
    var targets = TanokamiCrops.ranges(live.profiles || [], selected);
    ['moisture', 'temp', 'ph', 'ec'].forEach(function (name) {
      var metric = envMetrics[name];
      var type = name === 'moisture' ? 'moist' : name;
      metric.target = targets[type] || null;
      metric.targetText = TanokamiCrops.format(type, metric.target);
      metric.showBand = !!metric.target;
      metric.hasScore = !!metric.target && name !== 'temp';
    });
    var minutes = TrendView.interval(intervalSelect, key);
    var device = envState.scope === 'node' ? '&device=' + encodeURIComponent(envState.node) : '';
    function history(hours, step) {
      return liveFetchJson('api/v1/history?hours=' + hours + '&interval=' + step + device + '&chart=1&catalog=1')
        .then(json => ({points:TrendView.visiblePoints(json.points || [], step), end:json.end_ms, measurements:json.measurements}));
    }
    // 前日比較は表示中の子機と揃え、間隔変更で別の子機の値を混ぜない。
    live.pending = live.nodes.length > 0;
    live.error = false;
    liveRangesFromPoints(key, [], minutes);
    var dayStep = LIVE_RANGE['24h'].interval;
    if (key !== '24h') liveRangesFromPoints('24h', [], dayStep);
    syncSeriesSelection();
    render(key);
    if (!live.pending) return;
    var day = key === '24h' ? null : history(24, dayStep).catch(function () { return []; });
    return Promise.all([history(cfg.hours, minutes), day]).then(function (results) {
      if (request !== historyRequest) return;
      registerMeasurements(results[0].measurements);
      if (day) liveRangesFromPoints('24h', results[1].points || [], dayStep);
      liveRangesFromPoints(key, results[0].points, minutes);
      live.ranges[key].end = results[0].end;
      live.ranges[key].minutes = minutes;
      live.pending = false;
      render(key);
      syncSeriesSelection();
    }).catch(function () {
      if (request !== historyRequest) return;
      live.pending = false;
      live.error = true;
      render(key);
    });
  }
  intervalSelect.addEventListener('change', function () {
    loadHistory(current);
  });
  function liveUpdatedText() {
    var d = new Date(live.lastSeenMs || live.lastAt || Date.now());
    return d.getFullYear() + '-' + pad2(d.getMonth() + 1) + '-' + pad2(d.getDate()) + ' ' + pad2(d.getHours()) + ':' + pad2(d.getMinutes());
  }
  function liveShell() {
    var pill = document.querySelector('.demo-pill');
    if (pill) pill.textContent = '実データ';
    var d = new Date(live.lastSeenMs || live.lastAt || Date.now());
    var today = document.querySelector('.topbar .today');
    if (today) {
      var wd = ['日', '月', '火', '水', '木', '金', '土'][d.getDay()];
      var received = live.lastSeenMs ? pad2(d.getHours()) + ':' + pad2(d.getMinutes()) + ' 受信' : '受信待ち';
      today.innerHTML = '<strong>' + (d.getMonth() + 1) + '/' + d.getDate() + ' ' + wd + '</strong><span>' + received + '</span>';
    }
    var foot = document.querySelector('.footer-right');
    if (foot) foot.textContent = live.lastSeenMs ? '最終受信 ' + live.updated : '受信待ち';
    var exportNote = document.querySelector('#histExportDialog .modal-note');
    if (exportNote) exportNote.textContent = '指定した間隔ごとの平均値を書き出します。欠測はCSVでは空欄、JSONではnullです。';
    var notes = document.querySelector('.footer-left span:not(.demo-pill)');
    if (notes) notes.textContent = '表示値はAPIの受信データ（SQLite）を集計。灌水・施肥の自動判断には使用しません。';
  }
  function liveRangesFromPoints(key, points, minutes) {
    var series = Object.fromEntries(Object.keys(LIVE_COL).map(key => [key,[]]));
    points.forEach(function (p) {
      Object.keys(series).forEach(function (mk) {
        var v = p[LIVE_COL[mk]];
        series[mk].push(p.count === 0 || v == null ? null : v);
      });
    });
    var r = ranges[key];
    var times = points.map(function (p) { return p.ts; });
    var firstDataMs = 0;
    for (var fi = 0; fi < points.length; fi += 1) {
      if (Object.values(series).some(values => values[fi] != null)) { firstDataMs = Date.parse(points[fi].ts); break; }
    }
    r.start = TrendView.tick(times, 0);
    r.mid = TrendView.tick(times, Math.floor((times.length - 1) / 2));
    r.end = TrendView.tick(times, times.length - 1);
    r.step = TrendView.stepLabel(minutes) + 'ごと';
    r.moist = series.moisture;
    r.temp = series.temp;
    var lastMs = 0, lastDataMs = 0;
    for (var i = points.length - 1; i >= 0; i -= 1) {
      var t = Date.parse(points[i].ts);
      if (!isFinite(t)) continue;
      if (!lastMs) lastMs = t;
      if (Object.values(series).some(values => values[i] != null)) { lastDataMs = t; break; }
    }
    live.ranges[key] = { points: points, times: times, series: series, lastAt: lastMs, lastDataAt: lastDataMs, firstDataAt: firstDataMs };
  }
  function setupLivePeriods() {
    var periods = document.getElementById('rangeSeg');
    var exportRange = document.getElementById('histExportRange');
    periods.replaceChildren();
    periods.setAttribute('role', 'group');
    exportRange.replaceChildren();
    Object.keys(LIVE_RANGE).forEach(function (key) {
      var cfg = LIVE_RANGE[key];
      ranges[key] = { label: cfg.label, short: cfg.label, moist: [], temp: [] };
      var button = document.createElement('button');
      button.type = 'button';
      button.dataset.range = key;
      button.textContent = cfg.label;
      periods.appendChild(button);
      exportRange.add(new Option(cfg.label, key));
    });
    intervalSelect.hidden = false;
    setDisplay('chartRangePill', false);
  }

  function bootLive() {
    liveFetchJson('api/v1/nodes?catalog=1').then(function (nj) {
      registerMeasurements(nj.measurements);
      if (!Array.isArray(nj.nodes)) throw new Error('nodes');
      var nodes = nj.nodes.filter(function (n) { return liveNodeId(n); });
      live.nodes = nodes;
      live.primary = nodes[0];
      window.TANOKAMI_LIVE = true;
      nodeMeta = {};
      nodes.forEach(function (n) {
        var id = liveNodeId(n);
        nodeMeta[id] = {
          bed: n.bed || '—',
          crop: n.crop_label || n.cropLabel || n.crop || '',
          moisture: liveNodeValue(n, 'moisture'),
          temp: liveNodeValue(n, 'temp'),
          ph: liveNodeValue(n, 'ph'),
          ec: liveNodeValue(n, 'ec'),
          hasPh: liveNodeValue(n, 'ph') !== null,
          hasEc: liveNodeValue(n, 'ec') !== null
        };
      });
      var now = new Date();
      live.today = now.getFullYear() + '-' + pad2(now.getMonth() + 1) + '-' + pad2(now.getDate());
      envState.node = liveNodeId(live.primary);
      live.lastSeenMs = live.nodes.reduce(function (latest, node) {
        return Math.max(latest, Date.parse(node.last_seen || node.measured_at) || 0);
      }, 0);
      live.updated = liveUpdatedText();
      TanokamiCrops.header(nodes);
      return Promise.all([liveFetchJson('api/v1/alerts').catch(function () { return null; }), TanokamiCrops.load()]);
    }).then(function (result) {
      var aj = result[0];
      live.profiles = result[1];
      var open = ((aj && aj.alerts) || []).filter(function (a) { return a.state !== 'resolved'; }).length;
      var nav = document.querySelector('.nav .count');
      if (nav) { nav.textContent = aj ? open : '—'; nav.hidden = !!aj && open === 0; }
      live.on = true;
      document.getElementById('histGap').removeAttribute('aria-label');
      document.getElementById('histGap').replaceChildren();
      setupLivePeriods();
      liveShell();
      liveQualityCard();
      renderChartNodeOptions();
      document.querySelector('#seriesTitle + .card-meta').textContent = '行を選ぶと、その子機の推移を表示します。';
      renderSeriesLive();
      var requested = new URLSearchParams(location.search).get('node');
      var selected = live.nodes.find(function (n) { return liveNodeId(n) === requested; });
      if (selected) envState.node = liveNodeId(selected);
      var history = selected ? setScope('node') : loadHistory(current);
      delete document.documentElement.dataset.receiverPending;
      return history;
    }).catch(function () {
      window.tanokamiReceiverError();
    });
  }
  function liveQualityCard() {
    var d = new Date();
    var chip = document.getElementById('qualityChip');
    if (chip) chip.textContent = '最終描画 ' + pad2(d.getHours()) + ':' + pad2(d.getMinutes()) + ':' + pad2(d.getSeconds());
    var valid = document.getElementById('qValid');
    var online = live.nodes.filter(function (node) { return node.status === 'online'; }).length;
    if (valid) valid.textContent = online + ' / ' + live.nodes.length + ' 台';
    var received = document.getElementById('qNext');
    if (received) {
      var last = new Date(live.lastSeenMs);
      received.textContent = live.lastSeenMs ? pad2(last.getMonth() + 1) + '/' + pad2(last.getDate()) + ' ' + pad2(last.getHours()) + ':' + pad2(last.getMinutes()) : '—';
    }
    var cal = document.getElementById('qCal');
    if (cal) cal.textContent = '—';
    var note = document.getElementById('qualityNote');
    if (note) note.textContent = '土壌pHは参考値です。校正の記録は［子機とセンサー］で確認できます。';
  }
  function fmtLiveNum(v, dec, unit) {
    if (v === null || v === undefined) return '—';
    return (dec ? Number(v).toFixed(dec) : String(Math.round(v))) + (unit || '');
  }
  function live24Delta(node) {
    var r = live.ranges['24h'];
    if (!r || !r.lastAt) return '—';
    var cur = liveNodeValue(node, 'moisture');
    var prev = liveSeriesAt('moisture', '24h', r.lastAt - 86400000);
    if (cur === null || prev === null) return '—';
    var d = cur - prev;
    return (Math.abs(d) < 0.05 ? '0.0' : (d > 0 ? '+' : '−') + Math.abs(d).toFixed(1)) + ' pt';
  }
  function syncSeriesSelection() {
    var id = envState.scope === 'node' ? envState.node : '';
    setText('seriesSelection', id ? id + ' を選択中' : '圃場平均を表示中');
    var miss = liveMissingPct('24h');
    document.querySelectorAll('.series-table tbody tr[data-node]').forEach(function (row, index) {
      var selected = row.dataset.node === id;
      row.classList.toggle('is-selected', selected);
      // 複数台の平均を個別の子機の変化・欠測として表示しない。
      var available = selected || live.nodes.length === 1;
      row.cells[3].textContent = available ? live24Delta(live.nodes[index]) : '—';
      row.cells[4].textContent = available && miss !== '—' ? miss + '%' : '—';
    });
  }
  function renderSeriesLive() {
    var tbody = document.querySelector('.series-table tbody');
    if (!tbody) return;
    if (!live.nodes.length) {
      tbody.innerHTML = '<tr><td colspan="7">登録された子機はまだありません。</td></tr>';
      return;
    }
    var rowsHtml = [];
    live.nodes.forEach(function (n) {
      var id = liveNodeId(n);
      var p = tsParts(n.last_seen || n.measured_at);
      var online = n.status === 'online';
      var status = online
        ? '<span class="mini-status"><i class="dot live"></i>正常</span>'
        : '<span class="mini-status offline"><i class="dot warn"></i>通信停止</span>';
      if (!p) status = '<span class="mini-status offline"><i class="dot"></i>未受信</span>';
      rowsHtml.push('<tr data-node="' + esc(id) + '"><td><span class="row-mark"></span><span class="node-cell">' + esc(id) + '</span></td>' +
        '<td class="num">' + fmtLiveNum(liveNodeValue(n, 'moisture'), 1, '%') + '</td>' +
        '<td class="num">' + fmtLiveNum(liveNodeValue(n, 'temp'), 1, '°C') + '</td>' +
        '<td class="num">—</td><td class="num">—</td>' +
        '<td>' + status + '</td>' +
        '<td class="dim">' + (p ? pad2(p.h) + ':' + pad2(p.mi) + ':' + pad2(p.s) : '—') + '</td></tr>');
    });
    tbody.innerHTML = rowsHtml.join('');
    tbody.querySelectorAll('tr[data-node]').forEach(bindSeriesRow);
    applySeriesLabels();
  }
  var x0 = 48, x1 = 724, y0 = 280, top = 30, height = 250;
  var chartResizeFrame = 0;

  function layoutChart() {
    var svg = document.querySelector('.chart-svg');
    if (!svg) return;
    var rect = svg.getBoundingClientRect();
    var width = Math.round(rect.width);
    var heightPx = Math.round(rect.height);
    if (width < 240 || heightPx < 140) return;
    x0 = 48;
    x1 = width - (chartState.mode === 'stack' || svg.classList.contains('normalized') ? 12 : 52);
    top = 30;
    y0 = heightPx - 40;
    height = Math.max(60, y0 - top);
    svg.setAttribute('viewBox', '0 0 ' + width + ' ' + heightPx);
    var bg = document.getElementById('histPlotBg');
    if (bg) {
      bg.setAttribute('x', x0);
      bg.setAttribute('y', top);
      bg.setAttribute('width', x1 - x0);
      bg.setAttribute('height', height);
    }
    var base = document.getElementById('histBaseline');
    if (base) {
      base.setAttribute('x1', x0);
      base.setAttribute('x2', x1);
      base.setAttribute('y1', y0);
      base.setAttribute('y2', y0);
    }
    var gap = document.getElementById('histGap');
    if (gap) {
      var gapX = Math.round(x0 + (x1 - x0) * 0.766);
      var line = gap.querySelector('line');
      var pill = gap.querySelector('rect');
      var label = gap.querySelector('text');
      if (line) {
        line.setAttribute('x1', gapX);
        line.setAttribute('x2', gapX);
        line.setAttribute('y1', top);
        line.setAttribute('y2', y0);
      }
      if (pill) {
        pill.setAttribute('x', gapX - 44);
        pill.setAttribute('y', top + 4);
      }
      if (label) {
        label.setAttribute('x', gapX);
        label.setAttribute('y', top + 19);
      }
    }
    var labels = [
      ['histXStart', x0],
      ['histXMid', Math.round((x0 + x1) / 2)],
      ['histXEnd', x1]
    ];
    labels.forEach(function (item) {
      var el = document.getElementById(item[0]);
      if (!el) return;
      el.setAttribute('x', item[1]);
      el.setAttribute('y', heightPx - 10);
    });
  }
  function relayoutChart() {
    if (chartResizeFrame) return;
    chartResizeFrame = window.requestAnimationFrame(function () {
      chartResizeFrame = 0;
      // Mode changes already set the viewBox. Do not clear a new pointer
      // selection when the resulting ResizeObserver notification arrives.
      const svg = document.querySelector('.chart-svg');
      const rect = svg.getBoundingClientRect();
      const box = svg.viewBox.baseVal;
      if (box.width !== Math.round(rect.width) || box.height !== Math.round(rect.height)) renderChart(current);
    });
  }

  function point(v, min, max, i, count, bottom = y0, size = height) {
    var x = x0 + (count === 1 ? 0.5 : i / (count - 1)) * (x1 - x0);
    var y = max === min ? (bottom - size / 2) : bottom - ((v - min) / (max - min)) * size;
    return [x, y];
  }
  function linePath(values, min, max, bottom, size) {
    var started = false;
    var parts = [];
    values.forEach(function (v, i) {
      if (v === null || v === undefined || !isFinite(v)) { started = false; return; }
      var p = point(v, min, max, i, values.length, bottom, size);
      parts.push((started ? 'L ' : 'M ') + p[0].toFixed(1) + ',' + p[1].toFixed(1));
      if (!started && values[i+1] == null) parts.push('l 0.01,0');
      started = true;
    });
    return parts.join(' ');
  }
  function setText(id, text) {
    var el = document.getElementById(id);
    if (el) el.textContent = text;
  }
  function pad2(n) { return String(n).padStart(2, '0'); }
  function fmtDateTime(ms) {
    var d = new Date(ms);
    return d.getUTCFullYear() + '-' + pad2(d.getUTCMonth() + 1) + '-' + pad2(d.getUTCDate()) + ' ' + pad2(d.getUTCHours()) + ':' + pad2(d.getUTCMinutes());
  }
  function rangeBoundsMs(key) {
    var b = rangeBounds[key];
    return [Date.UTC(b[0], b[1], b[2], b[3], b[4]), Date.UTC(b[5], b[6], b[7], b[8], b[9])];
  }
  function selectedExportNode() {
    var row = document.querySelector('.series-table tbody tr.is-selected');
    return row ? row.getAttribute('data-node') : (live.on ? '—' : 'node-01');
  }
  function scopeIds(scope) {
    return scope === 'node' ? [selectedExportNode()] : Object.keys(nodeMeta);
  }
  function recordCount(key, intervalKey, scope) {
    if (live.on) {
      var cfg = LIVE_RANGE[key];
      var stepMs = exportIntervals[intervalKey].minutes * 60000;
      var slots = Math.floor((cfg.hours * 3600000) / stepMs) + 1;
      var nodeCount = scope === 'node' ? (nodeMeta[selectedExportNode()] ? 1 : 0) : live.nodes.length;
      return slots * nodeCount;
    }
    var b = rangeBoundsMs(key);
    var step = exportIntervals[intervalKey].minutes * 60000;
    return (Math.floor((b[1] - b[0]) / step) + 1) * scopeIds(scope).length;
  }
  function recordNoise(nodeIndex, t, salt) {
    var x = Math.sin((nodeIndex + 1) * 12.9898 + (t / 3600000) * 0.017 + salt * 7.13) * 43758.5453;
    return x - Math.floor(x);
  }
  function trendAt(values, b, t) {
    var x = (t - b[0]) / (b[1] - b[0]) * (values.length - 1);
    var i = Math.floor(x);
    if (i >= values.length - 1) return values[values.length - 1];
    return values[i] + (values[i + 1] - values[i]) * (x - i);
  }
  function makeRecord(id, nodeIndex, t, key, b) {
    var base = nodeMeta[id];
    var range = ranges[key];
    var d = new Date(t);
    var hour = d.getUTCHours() + d.getUTCMinutes() / 60;
    var missing = id === 'node-04' && t >= gapStart && t <= gapEnd;
    var moistTrend = trendAt(range.moist, b, t) - range.moist[range.moist.length - 1];
    var tempTrend = trendAt(range.temp, b, t) - range.temp[range.temp.length - 1];
    var moisture = null, temp = null, ph = null, ec = null;
    if (!missing) {
      moisture = Number((base.moisture + moistTrend + Math.sin((hour - 6) / 24 * Math.PI * 2) * 0.7 + (recordNoise(nodeIndex, t, 1) - 0.5) * 0.5).toFixed(1));
      temp = Number((base.temp + tempTrend + Math.sin((hour - 14) / 24 * Math.PI * 2) * 1.1 + (recordNoise(nodeIndex, t, 2) - 0.5) * 0.6).toFixed(1));
      if (base.hasPh) ph = Number((base.ph + (recordNoise(nodeIndex, t, 3) - 0.5) * 0.08).toFixed(2));
      if (base.hasEc) ec = Math.round(base.ec + (recordNoise(nodeIndex, t, 4) - 0.5) * 14);
    }
    return {
      at: fmtDateTime(t),
      nodeId: id,
      bed: base.bed,
      crop: base.crop,
      moisture: moisture,
      temp: temp,
      ph: ph,
      ec: ec,
      quality: missing ? '欠測' : '正常'
    };
  }
  function rawRecords(key, intervalKey, scope) {
    var b = rangeBoundsMs(key);
    var step = exportIntervals[intervalKey].minutes * 60000;
    var ids = scopeIds(scope);
    var records = [];
    for (var t = b[0]; t <= b[1]; t += step) {
      ids.forEach(function (id) {
        records.push(makeRecord(id, Object.keys(nodeMeta).indexOf(id), t, key, b));
      });
    }
    return records;
  }
  // セキュリティレビュー指摘9: 表計算ソフトの数式インジェクションを防ぐ。
  function histCsvSafe(text) {
    if (!text) return text;
    if (!/^[\t\r\n]|^\s*[=+@-]/.test(text)) return text;
    if (!isNaN(Number(text))) return text;
    return "'" + text;
  }
  function histCsvField(value) {
    var text = value === null || value === undefined ? '' : String(value);
    return '"' + histCsvSafe(text).replace(/"/g, '""') + '"';
  }
  function histNumber(value, dec) {
    return value === null || value === undefined ? '' : value.toFixed(dec);
  }
  function rawCsv(rows) {
    var lines = [['日時', '子機ID', 'ベッド', '作物', '土壌水分(%)', '地温(°C)', 'pH', 'EC(µS/cm)', '品質'].map(histCsvField).join(',')];
    rows.forEach(function (r) {
      lines.push([r.at, r.nodeId, r.bed, r.crop, histNumber(r.moisture, 1), histNumber(r.temp, 1), histNumber(r.ph, 2), r.ec === null ? '' : r.ec, r.quality].map(histCsvField).join(','));
    });
    return '\ufeff' + lines.join('\r\n') + '\r\n';
  }
  function rawJson(key, intervalKey, scope, rows) {
    var b = rangeBoundsMs(key);
    var data = {
      generatedAt: TODAY,
      farm: FARM,
      mode: 'raw-records',
      demo: true,
      period: { key: key, label: ranges[key].label, start: fmtDateTime(b[0]), end: fmtDateTime(b[1]) },
      interval: { key: intervalKey, label: exportIntervals[intervalKey].label, minutes: exportIntervals[intervalKey].minutes },
      scope: scope === 'node' ? { type: 'node', nodeId: selectedExportNode() } : { type: 'all', nodes: Object.keys(nodeMeta).length },
      count: rows.length,
      note: '時刻ごとのデモ計測記録。欠測・未搭載はnullで、0補完しません。',
      records: rows.map(function (r) {
        return { at: r.at, nodeId: r.nodeId, bed: r.bed, crop: r.crop, moisturePct: r.moisture, tempC: r.temp, ph: r.ph, ecUsCm: r.ec, quality: r.quality };
      })
    };
    return JSON.stringify(data, null, 2) + '\n';
  }
  function histDownload(filename, text, mime) {
    try {
      var blob = new Blob([text], { type: mime });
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
  var envState = { scope: 'all', node: 'node-01' };
  var chartState = {
    mode: 'overlay',
    slots: [
      { key: 'moisture', unit: '%', visible: true },
      { key: 'temp', unit: '°C', visible: true }
    ]
  };
  var envOrder = ['temp', 'moisture', 'ec', 'ph', 'n', 'p', 'k'];
  var envBase = { moisture: 32.5, temp: 18.6, ec: 420, ph: 6.4, n: 85, p: 42, k: 110 };
  var envMetrics = {
    temp: { label: '土壌温度', short: '地温', sub: '地温', unit: '°C', units: ['°C', '°F'], dec: 1, target: [15, 25], targetText: '参考表示', showBand: false, hasScore: false, quality: 'unverified', basis: '地温' },
    moisture: { label: '土壌水分', short: '水分', sub: '土壌水分率', unit: '%', units: ['%'], dec: 1, target: [30, 35], targetText: '30–35%', showBand: true, hasScore: true, quality: 'unverified', basis: '水分' },
    ec: { label: 'EC', short: 'EC', sub: '電気伝導度', unit: 'µS/cm', units: ['µS/cm', 'mS/cm'], dec: 0, target: [300, 600], targetText: '300–600', showBand: true, hasScore: true, quality: 'ref', basis: 'EC' },
    ph: { label: 'pH', short: 'pH', sub: '土壌pH・参考値', unit: '', units: [''], dec: 2, target: [6.3, 7.0], targetText: '6.3–7.0', showBand: true, hasScore: true, quality: 'ref', basis: 'pH' },
    n: { label: '窒素 N', short: 'N', sub: 'EC換算・参考', unit: 'mg/kg', units: ['mg/kg'], dec: 0, target: [60, 100], targetText: '目標帯なし', showBand: false, hasScore: false, quality: 'derived', basis: 'N' },
    p: { label: 'リン P', short: 'P', sub: 'EC換算・参考', unit: 'mg/kg', units: ['mg/kg'], dec: 0, target: [30, 60], targetText: '目標帯なし', showBand: false, hasScore: false, quality: 'derived', basis: 'P' },
    k: { label: 'カリ K', short: 'K', sub: 'EC換算・参考', unit: 'mg/kg', units: ['mg/kg'], dec: 0, target: [80, 150], targetText: '目標帯なし', showBand: false, hasScore: false, quality: 'derived', basis: 'K' }
  };
  var envHistory = {
    '24h': { ec: 52, ph: 0 },
    '7d': { ec: 38, ph: -0.05 },
    '30d': { ec: 26, ph: 0.03 },
    '3m': { ec: 14, ph: -0.07 },
    '6m': { ec: 6, ph: -0.02 }
  };
  function envNpk(ec) {
    if (ec === null || ec === undefined) return { n: null, p: null, k: null };
    var d = ec - 420;
    return { n: Math.round(85 + d * 0.058), p: Math.round(42 + d * 0.019), k: Math.round(110 - d * 0.038) };
  }
  function envIsMissing(metricKey, scope) {
    if (live.on) {
      var arr = liveSeries(metricKey, current);
      return !arr || !liveHasValues(arr);
    }
    if (scope !== 'node') return false;
    var m = nodeMeta[envState.node];
    if (metricKey === 'ph') return !m.hasPh;
    if (metricKey === 'ec' || metricKey === 'n' || metricKey === 'p' || metricKey === 'k') return !m.hasEc;
    return false;
  }
  function envCurrent(metricKey, scope) {
    if (live.on) {
      var selected = scope === 'node' ? live.nodes.find(function (node) {
        return liveNodeId(node) === envState.node;
      }) : live.primary;
      return liveNodeValue(selected, metricKey);
    }
    if (scope === 'node') {
      var m = nodeMeta[envState.node];
      if (metricKey === 'moisture') return m.moisture;
      if (metricKey === 'temp') return m.temp;
      if (metricKey === 'ph') return m.hasPh ? m.ph : null;
      if (metricKey === 'ec') return m.hasEc ? m.ec : null;
      return envNpk(m.hasEc ? m.ec : null)[metricKey];
    }
    return envBase[metricKey];
  }
  function envPrev(metricKey, scope) {
    if (live.on) {
      var r24 = live.ranges['24h'];
      if (!r24 || !r24.lastAt) return null;
      return liveSeriesAt(metricKey, '24h', r24.lastAt - 86400000);
    }
    var cur = envCurrent(metricKey, scope);
    if (cur === null) return null;
    if (metricKey === 'moisture') return Number((cur + 0.7).toFixed(1));
    if (metricKey === 'temp') return Number((cur + 0.6).toFixed(1));
    if (metricKey === 'ph') return cur;
    if (metricKey === 'ec') return Math.round(cur + 52);
    var baseEc = scope === 'node' ? nodeMeta[envState.node].ec : envBase.ec;
    return envNpk(Math.round(baseEc + 52))[metricKey];
  }
  function envSeries(metricKey, key, scope) {
    var r = ranges[key];
    var count = r.moist.length;
    if (live.on) {
      var arr = liveSeries(metricKey, key);
      return arr ? arr.slice() : new Array(count).fill(null);
    }
    var metric = envMetrics[metricKey];
    var targetCurrent = envCurrent(metricKey, scope);
    if (targetCurrent === null) return new Array(count).fill(null);
    if (metricKey === 'moisture' || metricKey === 'temp') {
      var seriesKey = metricKey === 'moisture' ? 'moist' : 'temp';
      var last = r[seriesKey][count - 1];
      var shift = targetCurrent - last;
      return r[seriesKey].map(function (v) { return Number((v + shift).toFixed(metric.dec)); });
    }
    if (metricKey === 'ec') {
      var ecBase = targetCurrent;
      var ecOff = envHistory[key].ec * (ecBase / 420);
      var ecAmp = 7 * (ecBase / 420);
      return new Array(count).fill(0).map(function (_, i) {
        var t = i / (count - 1);
        return Math.round(ecBase + ecOff * (1 - t) + Math.sin(t * Math.PI * 2) * ecAmp);
      });
    }
    if (metricKey === 'ph') {
      var phBase = targetCurrent;
      var phOff = envHistory[key].ph;
      return new Array(count).fill(0).map(function (_, i) {
        var t = i / (count - 1);
        return Number((phBase + phOff * (1 - t) + Math.sin(t * Math.PI * 2) * 0.04).toFixed(2));
      });
    }
    var ecSeries = envSeries('ec', key, scope);
    return ecSeries.map(function (v) { return envNpk(v)[metricKey]; });
  }
  function envAverage(series) {
    var valid = series.filter(function (v) { return v !== null && v !== undefined; });
    if (!valid.length) return null;
    return valid.reduce(function (a, b) { return a + b; }, 0) / valid.length;
  }
  function envNum(metric, value) {
    if (value === null || value === undefined) return '—';
    return metric.id ? String(Number(value.toFixed(metric.dec))) : metric.dec ? value.toFixed(metric.dec) : String(Math.round(value));
  }
  function envDelta(cur, prev, dec) {
    if (cur === null || prev === null) return '—';
    var d = cur - prev;
    if (Math.abs(d) < Math.pow(10, -dec) / 2) return Number(0).toFixed(dec);
    return (d > 0 ? '+' : '−') + Math.abs(d).toFixed(dec);
  }
  function envScore(metric, value) {
    if (!metric.hasScore || value === null || value === undefined) return null;
    var lo = metric.target[0], hi = metric.target[1];
    var span = hi - lo;
    if (value >= lo && value <= hi) return 100;
    var dist = value < lo ? lo - value : value - hi;
    return Math.max(0, Math.round(100 - (dist / span) * 100));
  }
  function envOverall(scope) {
    var parts = envOrder.filter(function (key) { return envMetrics[key].hasScore && !envIsMissing(key, scope); });
    var values = parts.map(function (key) { return envScore(envMetrics[key], envCurrent(key, scope)); }).filter(function (v) { return v !== null; });
    if (!values.length) return { value: null, basis: '—' };
    var avg = Math.round(values.reduce(function (a, b) { return a + b; }, 0) / values.length);
    return { value: avg, basis: parts.map(function (key) { return envMetrics[key].basis; }).join('・') };
  }
  function envSparkSvg(values, metric) {
    var valid = values.filter(function (v) { return v !== null && v !== undefined; });
    if (valid.length < 2) return '<span class="env-spark-empty">—</span>';
    var min = Math.min.apply(null, valid);
    var max = Math.max.apply(null, valid);
    if (min === max) { min -= 1; max += 1; }
    var w = 100, h = 24, p = 3;
    var points = values.map(function (v, i) {
      if (v === null || v === undefined) return '';
      var x = p + (i / (values.length - 1)) * (w - p * 2);
      var y = h - p - ((v - min) / (max - min)) * (h - p * 2);
      const start = values[i-1] == null;
      return (start?'M':'L') + x.toFixed(1) + ',' + y.toFixed(1) + (start && values[i+1]==null?'h0':'');
    }).join(' ');
    return '<svg class="env-spark" viewBox="0 0 100 24" preserveAspectRatio="none" aria-hidden="true"><path d="' + points + '" fill="none" stroke="var(--sage)" stroke-width="1.4" stroke-linejoin="round" stroke-linecap="round" vector-effect="non-scaling-stroke"/></svg>';
  }
  function envQuality(metricKey, scope) {
    if (envIsMissing(metricKey, scope)) return '<span class="qchip env-qchip none">'+(live.on?'記録なし':'未搭載')+'</span>';
    if (live.on) {
      const node = scope==='node' ? live.nodes.find(n=>liveNodeId(n)===envState.node) : live.primary;
      const flag = node?.quality_flags?.[LIVE_COL[metricKey]];
      const warning = {crc_error:'CRC異常',out_of_range:'範囲外',stale:'古いデータ',low_battery:'電池低下',calibration_expired:'校正期限切れ'}[flag];
      if (warning) return '<span class="qchip env-qchip ref">'+esc(warning)+'</span>';
    }
    var quality = envMetrics[metricKey].quality;
    if (quality === 'ref') return '<span class="qchip env-qchip ref">参考値</span>';
    if (quality === 'derived') return '<span class="qchip env-qchip ref">EC由来</span>';
    if (quality === 'unverified') return '<span class="qchip env-qchip">未検証</span>';
    return '<span class="qchip env-qchip">正常</span>';
  }
  function renderChartNodeOptions() {
    var select = document.getElementById('chartNode');
    var html = Object.keys(nodeMeta).map(function (id) {
      return '<option value="' + esc(id) + '">' + esc(id) + '・' + esc(nodeMeta[id].bed || '—') + '</option>';
    }).join('');
    select.innerHTML = html;
    document.querySelector('[data-chart-scope="node"]').disabled = live.on && !live.nodes.length;
    select.value = nodeMeta[envState.node] ? envState.node : (Object.keys(nodeMeta)[0] || '');
    select.onchange = function () { setNode(select.value); };
  }
  function setNode(node) {
    envState.node = node;
    var select = document.getElementById('chartNode');
    if (select) select.value = node;
    if (live.on) return loadHistory(current);
    normalizeChartState();
    renderChart(current);
    renderEnvTable(current);
  }
  function setScope(scope) {
    envState.scope = scope;
    document.querySelectorAll('[data-chart-scope]').forEach(function (btn) {
      var on = btn.getAttribute('data-chart-scope') === scope;
      btn.classList.toggle('on', on);
      btn.setAttribute('aria-pressed', on ? 'true' : 'false');
    });
    var select = document.getElementById('chartNode');
    select.disabled = scope !== 'node';
    select.hidden = scope !== 'node';
    if (scope === 'node') select.value = envState.node;
    if (live.on) return loadHistory(current);
    normalizeChartState();
    renderChart(current);
    renderEnvTable(current);
  }
  function setDisplay(id, show) {
    var el = document.getElementById(id);
    if (el) el.style.display = show ? '' : 'none';
  }
  var chartFallbackKeys = ['moisture', 'temp', 'ec', 'ph', 'n', 'p', 'k'];
  // Use the API column as the internal key for extras. A user-defined
  // 'moisture' must not overwrite the old chart alias for 'moist'.
  function registerMeasurements(fields) {
    const list = fields || [{id:'salt',key:'salt_est_raw',name:'塩分',unit:'',decimals:0,derived:true}];
    for (const f of list) {
      if (f.id !== 'salt' && !/^sensor:[a-z0-9-]+$/.test(f.key)) continue;
      const k = f.id === 'salt' ? 'salt' : f.key;
      LIVE_COL[k] = f.key;
      envMetrics[k] = {id:f.id,label:f.name,short:f.name,sub:f.unit || '—',unit:f.unit,units:[f.unit],
        dec:f.decimals,target:null,targetText:'—',showBand:false,hasScore:false,quality:f.derived?'derived':'unverified'};
      if (!envOrder.includes(k)) {envOrder.push(k); chartFallbackKeys.push(k);}
    }
  }
  function relevantMetric(k) {
    if (!live.on || chartMetricAvailable(k)) return true;
    const id = envMetrics[k].id || (k==='moisture'?'moist':k);
    return live.nodes.some(node=>(envState.scope!=='node'||liveNodeId(node)===envState.node) &&
      (node.sensors?.some(s=>s.type===id) || Number.isFinite(liveNodeValue(node,k))));
  }
  var SVG_NS = 'http://www.w3.org/2000/svg';
  function metricUnits(key) { return envMetrics[key].units; }
  function metricUnitDec(key, unit) {
    if (key === 'ec' && unit === 'mS/cm') return 3;
    return envMetrics[key].dec;
  }
  function convertMetricValue(key, value, unit) {
    if (value === null || value === undefined || !isFinite(value)) return value;
    if (key === 'temp' && unit === '°F') return value * 9 / 5 + 32;
    if (key === 'ec' && unit === 'mS/cm') return value / 1000;
    return value;
  }
  function convertMetricTarget(key, unit) {
    return envMetrics[key].target.map(function (v) { return convertMetricValue(key, v, unit); });
  }
  function formatMetricValue(key, value, unit) {
    if (value === null || value === undefined || !isFinite(value)) return '—';
    var dec = metricUnitDec(key, unit);
    return envMetrics[key].id ? String(Number(value.toFixed(dec))) : dec ? value.toFixed(dec) : String(Math.round(value));
  }
  function formatChartTarget(key, unit) {
    var t = convertMetricTarget(key, unit);
    var dec = key === 'ph' ? 1 : (key === 'ec' && unit === 'mS/cm' ? 1 : 0);
    return t[0].toFixed(dec) + '–' + t[1].toFixed(dec) + (unit ? ' ' + unit : '');
  }
  function chartMetricAvailable(key) {
    if (live.on) {
      if (envState.scope === 'node' && !nodeMeta[envState.node]) return false;
      var arr = liveSeries(key, current);
      return !!arr && liveHasValues(arr);
    }
    if (envState.scope === 'all') return true;
    var m = nodeMeta[envState.node];
    if (key === 'ph') return m.hasPh;
    if (key === 'ec' || key === 'n' || key === 'p' || key === 'k') return m.hasEc;
    return true;
  }
  function chartStorageKey() {
    return 'tanokami.history.v2.' + (envState.scope === 'node' ? 'node.' + envState.node : 'all');
  }
  function normalizeChartState() {
    if (live.pending || live.error || (!live.on && location.protocol !== 'file:')) return;
    var available = chartFallbackKeys.filter(chartMetricAvailable);
    if (!available.length) return;
    var storage = chartStorageKey();
    if (storage !== chartState.source) {
      try {
        const saved = JSON.parse(localStorage.getItem(storage));
        if (Array.isArray(saved?.slots) && ['stack','overlay'].includes(saved.mode) &&
            saved.slots.every(s => chartFallbackKeys.includes(s?.key) && metricUnits(s.key).includes(s.unit) && typeof s.visible === 'boolean') &&
            new Set(saved.slots.map(s => s.key)).size === saved.slots.length && !selectionError(saved)) chartState = saved;
      } catch {}
    }
    chartState.source = storage;
    if (chartState.slots.some(s => !available.includes(s.key))) chartState.source = null;
    chartState.slots = chartState.slots.filter(s => available.includes(s.key));
    if (!chartState.slots.length) chartState.slots = available.slice(0,2).map(key => ({key,unit:envMetrics[key].unit,visible:true}));
    if (!chartState.slots.some(s => s.visible)) chartState.slots[0].visible = true;
  }
  function roundNum(value, dec) {
    var factor = Math.pow(10, dec);
    return Math.round(value * factor) / factor;
  }
  function niceStep(value) {
    if (!isFinite(value) || value <= 0) return 1;
    var exp = Math.floor(Math.log10(value));
    var f = value / Math.pow(10, exp);
    var nf = f <= 1 ? 1 : f <= 2.2 ? 2 : f <= 3 ? 2.5 : f <= 5 ? 5 : 10;
    return nf * Math.pow(10, exp);
  }
  function chartDomain(values, key, unit) {
    var metric = envMetrics[key];
    var vals = values.filter(function (v) { return v !== null && v !== undefined && isFinite(v); });
    var lo = vals.length ? Math.min.apply(null, vals) : 0;
    var hi = vals.length ? Math.max.apply(null, vals) : 1;
    if (metric.showBand && metric.target) {
      var target = convertMetricTarget(key, unit);
      lo = Math.min(lo, target[0]);
      hi = Math.max(hi, target[1]);
    }
    var span = hi - lo;
    if (span <= 0) {
      var padUnit = Math.pow(10, -metricUnitDec(key, unit));
      lo -= padUnit;
      hi += padUnit;
      span = hi - lo;
    }
    lo -= span * 0.12;
    hi += span * 0.12;
    var step = niceStep((hi - lo) / 4);
    lo = Math.floor(lo / step) * step;
    hi = Math.ceil(hi / step) * step;
    var dec = Math.max(0, Math.ceil(-Math.log10(step)));
    var ticks = [];
    for (var v = lo, n = 0; v <= hi + step / 2 && n < 12; v += step, n += 1) {
      ticks.push(roundNum(v, dec));
    }
    return { min: lo, max: hi, step: step, ticks: ticks, dec: dec };
  }
  function chartSlotSeries(slot, key) {
    var count = ranges[key].moist.length;
    if (!slot || !slot.key) return new Array(count).fill(null);
    if (live.on) {
      var arr = liveSeries(slot.key, key);
      if (!arr) return new Array(count).fill(null);
      return arr.map(function (v) { return convertMetricValue(slot.key, v, slot.unit); });
    }
    var raw = envSeries(slot.key, key, envState.scope);
    return raw.map(function (v) { return convertMetricValue(slot.key, v, slot.unit); });
  }
  function chartHasData(series) {
    return series.some(function (v) { return v !== null && v !== undefined && isFinite(v); });
  }
  function chartGapVisible(key) {
    return key === '7d' && (envState.scope === 'all' || envState.node === 'node-04');
  }
  function nodeMissingPct(key) {
    if (live.on) return liveMissingPct(key);
    if (envState.node !== 'node-04') return '0.0';
    var b = rangeBoundsMs(key);
    var overlap = Math.max(0, Math.min(b[1], gapEnd) - Math.max(b[0], gapStart));
    if (!overlap) return '0.0';
    return ((overlap / (b[1] - b[0])) * 100).toFixed(1);
  }
  function addSvgText(group, x, y, text, anchor, size) {
    var el = document.createElementNS(SVG_NS, 'text');
    el.setAttribute('x', x);
    el.setAttribute('y', y);
    el.setAttribute('text-anchor', anchor);
    el.setAttribute('font-family', 'Segoe UI, sans-serif');
    el.setAttribute('font-size', size || 11);
    el.setAttribute('fill', 'var(--chart-text)');
    el.textContent = text;
    group.appendChild(el);
  }
  function drawChartGrid(domain) {
    var group = document.getElementById('histGrid');
    group.innerHTML = '';
    if (!domain) return;
    domain.ticks.forEach(function (t, i) {
      if (i === 0 || i === domain.ticks.length - 1) return;
      var y = y0 - ((t - domain.min) / (domain.max - domain.min)) * height;
      var line = document.createElementNS(SVG_NS, 'line');
      line.setAttribute('x1', x0);
      line.setAttribute('x2', x1);
      line.setAttribute('y1', y.toFixed(1));
      line.setAttribute('y2', y.toFixed(1));
      line.setAttribute('stroke', 'var(--line)');
      line.setAttribute('stroke-dasharray', '3 5');
      group.appendChild(line);
    });
  }
  function drawChartAxis(groupId, domain, title, side) {
    var group = document.getElementById(groupId);
    group.innerHTML = '';
    group.style.display = domain ? '' : 'none';
    if (!domain) return;
    domain.ticks.forEach(function (t) {
      var y = y0 - ((t - domain.min) / (domain.max - domain.min)) * height;
      var label = roundNum(t, domain.dec).toFixed(domain.dec);
      addSvgText(group, side === 'left' ? x0 - 8 : x1 + 8, (y + 4).toFixed(1), label, side === 'left' ? 'end' : 'start', 11);
    });
    addSvgText(group, side === 'left' ? x0 : x1, 18, title, side === 'left' ? 'start' : 'end', 11);
  }
  function plotElement(parent, name, attrs) {
    const el = document.createElementNS(SVG_NS, name);
    for (const [key,value] of Object.entries(attrs)) el.setAttribute(key, value);
    parent.append(el);
    return el;
  }
  function normalizeOverlay(mode, slots) {
    return mode === 'overlay' && new Set(slots.map(s => s.unit)).size >= 3;
  }
  const relativeAxis = {min:0, max:100, dec:0, ticks:[0,25,50,75,100]};
  function measuredRange(series) {
    const valid = series.filter(Number.isFinite);
    return valid.length ? {min:Math.min(...valid), max:Math.max(...valid)} : null;
  }
  function drawPlot(active, stacked, normalized, band) {
    const layer = document.getElementById('histPlots');
    layer.replaceChildren();
    const axes = new Map();
    if (normalized) {
      axes.set('relative', {domain:relativeAxis, title:'正規化（0〜100）'});
    } else if (!stacked) {
      for (const item of active) {
        const unit = item.slot.unit;
        if (axes.has(unit)) continue;
        const members = active.filter(m => m.slot.unit === unit);
        const domain = chartDomain(members.flatMap(m => m.series),item.key,unit);
        for (const m of members) m.domain = domain;
        const names = members.map(m => envMetrics[m.key].short).join('・');
        axes.set(unit, {domain, title:names + (unit ? ' ' + unit : '')});
      }
    }
    const [left,right] = axes.values();
    drawChartGrid(left?.domain);
    drawChartAxis('histAxisLeft',left?.domain,left?.title,'left');
    drawChartAxis('histAxisRight',right?.domain,right?.title,'right');
    setDisplay('histPlotBg',!stacked);
    setDisplay('histBaseline',!stacked);
    drawChartBand(band);
    const rowHeight = (y0 - top) / Math.max(1,active.length);
    active.forEach((item,i) => {
      // Only the pixel transform changes. point() centers constant series.
      const domain = normalized ? item.range || relativeAxis : item.domain;
      const color = colors[item.index];
      const row = plotElement(layer, 'g', {'data-series': item.key});
      const unit = item.slot.unit;
      const bottom = stacked ? top + (i+1)*rowHeight - 5 : y0;
      const size = stacked ? rowHeight-29 : height;
      if (stacked) {
        const start = bottom-size;
        plotElement(row,'rect',{x:x0,y:start,width:x1-x0,height:size,rx:4,fill:'var(--surface-soft)'});
        plotElement(row,'line',{x1:x0,x2:x1,y1:start+size/2,y2:start+size/2,stroke:'var(--line)','stroke-dasharray':'3 4'});
        const title = envMetrics[item.key].label + (unit ? '  '+unit : '');
        addSvgText(row,x0,start-6,title,'start',12);
        row.lastChild.setAttribute('fill',color);
        row.lastChild.setAttribute('font-weight','600');
        addSvgText(row,x0-6,start+8,domain.max.toFixed(domain.dec),'end');
        addSvgText(row,x0-6,bottom,domain.min.toFixed(domain.dec),'end');
        addSvgText(row,x1,start-6,'','end',12);
        item.reading = row.lastChild;
      }
      const line = linePath(item.series,domain.min,domain.max,bottom,size);
      plotElement(row,'path',{id:'histLine'+(i+1),d:line,fill:'none',stroke:color,'stroke-width':2,'stroke-linecap':'round','stroke-linejoin':'round'});
      const last = item.series.findLastIndex(Number.isFinite);
      if (last>=0) {
        const [cx,cy] = point(item.series[last],domain.min,domain.max,last,item.series.length,bottom,size);
        plotElement(row,'circle',{cx,cy,r:3.5,fill:color,stroke:'var(--surface)','stroke-width':1.5});
      }
    });
  }
  function chartBand(rendered) {
    for (var i = 0; i < rendered.length; i += 1) {
      var item = rendered[i];
      if (!item.slot || !item.slot.visible || !item.key || !item.domain) continue;
      var metric = envMetrics[item.key];
      if (!metric.showBand || !metric.target) continue;
      return { item: item, key: item.key, unit: item.slot.unit, target: convertMetricTarget(item.key, item.slot.unit) };
    }
    return null;
  }
  function drawChartBand(band) {
    var el = document.getElementById('histTargetBand');
    el.style.display = band ? '' : 'none';
    if (!band) {
      el.hidden = true;
      return;
    }
    var domain = band.item.domain;
    var yTop = y0 - ((band.target[1] - domain.min) / (domain.max - domain.min)) * height;
    var yBottom = y0 - ((band.target[0] - domain.min) / (domain.max - domain.min)) * height;
    el.hidden = false;
    el.setAttribute('x', x0);
    el.setAttribute('width', x1 - x0);
    el.setAttribute('y', Math.min(yTop, yBottom).toFixed(1));
    el.setAttribute('height', Math.abs(yBottom - yTop).toFixed(1));
  }
  function refreshChartLegend(band, rendered, normalized) {
    const bandEl = document.getElementById('chartBandKey');
    const legend = bandEl.parentElement;
    legend.querySelectorAll('[data-chart-slot]').forEach((btn,i) => {
      if (i >= chartState.slots.length) btn.remove();
    });
    chartState.slots.forEach((slot, i) => {
      let btn = legend.querySelector('[data-chart-slot="'+i+'"]');
      if (!btn) {
        btn = document.createElement('button');
        btn.type = 'button';
        btn.dataset.chartSlot = i;
        btn.innerHTML = '<i></i><span></span><b></b><small></small>';
        legend.insertBefore(btn, bandEl);
      }
      btn.firstChild.style.background = colors[i];
      btn.querySelector('span').textContent = envMetrics[slot.key].label;
      btn.classList.toggle('is-on', slot.visible);
      btn.classList.toggle('is-off', !slot.visible);
      btn.setAttribute('aria-pressed', String(slot.visible));
      const range = normalized && slot.visible && rendered[i].range;
      const limits = btn.querySelector('small');
      limits.textContent = '';
      if (range) {
        const format = v => String(Number(v.toFixed(Math.max(3, metricUnitDec(slot.key, slot.unit)))));
        limits.textContent = range.min === range.max ? '変動なし' :
          format(range.min)+'〜'+format(range.max)+slot.unit;
      }
      btn.setAttribute('aria-label', envMetrics[slot.key].label+'の表示を切り替え');
      btn.title = limits.textContent;
      btn.querySelector('b').textContent = slot.visible && !normalized && chartState.mode === 'overlay' ? '—' : '';
    });
    bandEl.hidden = !band;
    if (band) bandEl.innerHTML = '<i class="band"></i>' + envMetrics[band.key].short + 'の目安 ' + formatChartTarget(band.key, band.unit);
  }
  function bindPlotReadout(svg, active, range) {
    const stamp = document.getElementById('chartStamp');
    const cells = active.map(item => item.reading || document.querySelector('[data-chart-slot="'+item.index+'"] b'));
    function show(index) {
      stamp.textContent = index == null ? '期間末' : '選択時';
      const parts = active.map((item,i) => {
        const value = item.series[index ?? item.series.length-1];
        const text = value == null ? '—' : formatMetricValue(item.key,value,item.slot.unit)+item.slot.unit;
        cells[i].textContent = text;
        return envMetrics[item.key].short + ' ' + text;
      });
      return parts.join('  ');
    }
    show(null);
    if (range?.times.length && active.some(m => chartHasData(m.series))) {
      TrendView.readout(svg,range.times,x0,x1,top,y0,show,() => show(null));
    }
  }
  function kpiStateFor(item) {
    if (!item || !item.key) return { text: '—', cls: '' };
    if (envIsMissing(item.key, envState.scope)) return { text: '未搭載', cls: 'warn' };
    var metric = envMetrics[item.key];
    var avg = envAverage(item.series);
    if (avg === null || avg === undefined) return { text: 'データなし', cls: '' };
    if (!metric.hasScore || !metric.target) return { text: '参考', cls: '' };
    var target = convertMetricTarget(item.key, item.slot.unit);
    var inBand = avg >= target[0] && avg <= target[1];
    return { text: inBand ? '目安内' : '目安外', cls: inBand ? 'good' : 'warn' };
  }
  function updateKpiLive(key, rendered) {
    var r = ranges[key];
    setText('chartRangePill', r.short);
    setText('kpiRangePill', r.short);
    var visible = rendered.filter(function (item) { return item.slot && item.slot.key && item.slot.visible; });
    const missingCell = document.getElementById('kpiMissing').closest('.kpi-cell');
    const stack = missingCell.parentElement;
    const first = document.getElementById('kpiLabel1').closest('.kpi-cell');
    const second = document.getElementById('kpiLabel2').closest('.kpi-cell');
    stack.querySelectorAll('[data-extra]').forEach(el => el.remove());
    second.hidden = visible.length < 2;
    visible.forEach((item,i) => {
      let cell = i === 0 ? first : second;
      if (i > 1) {
        cell = first.cloneNode(true);
        cell.querySelectorAll('[id]').forEach(el => el.removeAttribute('id'));
        cell.dataset.extra = item.key;
        stack.insertBefore(cell, missingCell);
      }
      const state = kpiStateFor(item);
      cell.querySelector('.kpi-label').textContent = '平均 ' + envMetrics[item.key].label;
      cell.querySelector('.kpi-value').textContent = formatMetricValue(item.key,envAverage(item.series),item.slot.unit);
      cell.querySelector('.kpi-unit').textContent = item.slot.unit;
      const note = cell.querySelector('.kpi-delta');
      note.className = 'kpi-delta ' + state.cls;
      note.textContent = !chartHasData(item.series) ? '—' : envMetrics[item.key].quality === 'derived' ? 'EC由来の参考値' : state.text;
    });
    // Count only visible series, starting at the first interval with any selected measurement.
    const start = visible[0].series.findIndex((_,i) => visible.some(m => m.series[i] != null));
    const cells = start < 0 ? [] : visible.flatMap(m => m.series.slice(start));
    const missing = cells.length ? (100*cells.filter(v => v == null).length/cells.length).toFixed(1) : '—';
    const missingNote = document.getElementById('kpiMissingNote');
    missingNote.classList.remove('warn');
    missingCell.querySelector('.kpi-label').textContent = '表示項目の欠測率';
    setText('kpiMeta', envState.scope === 'all'
      ? '圃場代表値 ・ 対象 ' + live.nodes.length + '台'
      : envState.node + ' ' + (nodeMeta[envState.node] ? nodeMeta[envState.node].bed : '') + ' ・ 1台の値');
    setText('kpiMissing', missing);
    var unitEl = document.getElementById('kpiMissing').nextElementSibling;
    if (unitEl) unitEl.hidden = missing === '—';
    if (missing === '—') { setText('kpiMissingNote', 'データ不足'); }
    else if (Number(missing) > 0) { missingNote.classList.add('warn'); setText('kpiMissingNote', '欠測あり'); }
    else setText('kpiMissingNote', '欠測なし');
    const selected = envState.scope === 'all' ? live.nodes : live.nodes.filter(n => liveNodeId(n) === envState.node);
    const lastSeen = Math.max(0,...selected.map(node => Date.parse(node.last_seen || node.measured_at) || 0));
    const offline = selected.filter(node => node.status === 'offline').length;
    const note4 = document.getElementById('kpiNote4');
    note4.className = 'kpi-delta';
    setText('kpiLabel4', '最終受信');
    setText('kpiUnit4', '');
    if (!lastSeen) {
      setText('kpiLatest', '—');
      setText('kpiNote4', '受信待ち');
      return;
    }
    const ld = new Date(lastSeen);
    setText('kpiLatest', pad2(ld.getHours()) + ':' + pad2(ld.getMinutes()) + ':' + pad2(ld.getSeconds()));
    note4.textContent = offline ? '通信停止 ' + offline + '台' : selected.every(n => n.status === 'online') ? '正常' : '—';
    note4.classList.toggle('warn', offline > 0);
  }
  function updateKpi(key, rendered) {
    if (live.on) { updateKpiLive(key, rendered); return; }
    var r = ranges[key];
    setText('chartRangePill', r.short);
    setText('kpiRangePill', r.short);
    var visible = rendered.filter(function (item) { return item.slot && item.slot.key && item.slot.visible; });
    var first = visible[0] || rendered[0];
    var second = visible[1] || null;
    var secondKnown = second || rendered.find(item => item !== first);
    var missing = envState.scope === 'all' ? r.kpi[2] : nodeMissingPct(key);
    var missingNote = document.getElementById('kpiMissingNote');
    var state1 = document.getElementById('kpiState1');
    var note2 = document.getElementById('kpiNote2');
    state1.classList.remove('good', 'warn');
    missingNote.classList.remove('warn');

    setText('kpiMeta', envState.scope === 'all' ? '圃場平均 ・ 5台の有効データ' : envState.node + ' ' + nodeMeta[envState.node].bed + ' ・ 1台の値');
    setText('kpiMissing', missing);
    if (envState.scope === 'all') {
      setText('kpiMissingNote', 'node-04');
      missingNote.classList.add('warn');
    } else {
      setText('kpiMissingNote', missing === '0.0' ? '欠測なし' : '欠測');
      if (missing !== '0.0') missingNote.classList.add('warn');
    }

    if (first && first.key) {
      var metric1 = envMetrics[first.key];
      var avg1 = envAverage(first.series);
      var state = kpiStateFor(first);
      setText('kpiLabel1', '平均 ' + metric1.label);
      setText('kpiAvg1', formatMetricValue(first.key, avg1, first.slot.unit));
      setText('kpiUnit1', first.slot.unit);
      setText('kpiState1', state.text);
      if (state.cls) state1.classList.add(state.cls);
    } else {
      setText('kpiLabel1', '平均 系列1');
      setText('kpiAvg1', '—');
      setText('kpiUnit1', '');
      setText('kpiState1', '—');
    }

    if (secondKnown) {
      var metric2 = envMetrics[secondKnown.key];
      setText('kpiLabel2', '平均 ' + metric2.label);
      if (second) {
        setText('kpiAvg2', formatMetricValue(second.key, envAverage(second.series), second.slot.unit));
        setText('kpiNote2', kpiStateFor(second).text);
      } else {
        setText('kpiAvg2', '—');
        setText('kpiNote2', '非表示');
      }
      setText('kpiUnit2', secondKnown.slot.unit);
    } else {
      setText('kpiLabel2', '第2系列');
      setText('kpiAvg2', '—');
      setText('kpiUnit2', '');
      setText('kpiNote2', '未選択');
    }
    note2.classList.remove('good', 'warn');

    var note4 = document.getElementById('kpiNote4');
    note4.classList.remove('good', 'warn');
    setText('kpiLabel4', '最終受信');
    setText('kpiUnit4', '');
    if (envState.scope === 'all') {
      setText('kpiLatest', '06:00:12');
      setText('kpiNote4', 'node-04 05:30');
      note4.classList.add('warn');
    } else if (envState.node === 'node-04') {
      setText('kpiLatest', '05:30');
      setText('kpiNote4', '通信停止');
      note4.classList.add('warn');
    } else {
      setText('kpiLatest', '06:00:12');
      setText('kpiNote4', '正常');
      note4.classList.add('good');
    }
  }
  function bindChartConsult(active, range) {
    const ready = live.on && !live.pending && !live.error && active.every(item => chartHasData(item.series));
    chartConsult.hidden = !live.on;
    chartConsult.disabled = !ready || !range?.end;
    chartConsult.title = !ready ? '記録のある項目を選んでください' : !range.end ? '受信機を更新してください' : '';
    document.getElementById('chartSettingsBtn').disabled = live.on && !chartFallbackKeys.some(chartMetricAvailable);
    chartConsult.onclick = () => {
      if (chartConsult.disabled) return;
      const scope = envState.scope === 'all' ? '' : envState.node;
      const items = active.map(({key,slot,series}) => {
        const m = envMetrics[key];
        const count = series.filter(Number.isFinite).length;
        return {
          key:m.id || (key === 'moisture' ? 'moist' : key), name:m.label, unit:slot.unit,
          number:formatMetricValue(key,envAverage(series),slot.unit),
          delta:count+'/'+series.length, series, raw:range.series[key],
          quality:m.quality === 'derived' ? 'EC由来の参考値' : key === 'ph' ? '参考値' : '未検証'
        };
      });
      window.TanokamiConsult().openChart({
        node:{id:scope},available:items,chosen:items,
        chart:{hours:LIVE_RANGE[current].hours,interval_minutes:range.minutes,end_ms:range.end},
        period:ranges[current].label, step:TrendView.stepLabel(range.minutes),
        first:range.times[0], last:range.end
      });
    };
  }
  function renderChart(key) {
    normalizeChartState();
    var r = ranges[key];
    var count = r.moist.length;
    var rendered = chartState.slots.map(function (slot) {
      var series = slot && slot.key ? chartSlotSeries(slot, key) : new Array(count).fill(null);
      var domain = slot && slot.key ? chartDomain(series, slot.key, slot.unit) : null;
      return { slot: slot, key: slot && slot.key ? slot.key : null, series: series, domain: domain };
    });
    rendered.forEach((item,i) => {item.index = i;});
    const active = rendered.filter(item => item.slot.visible);
    const stacked = chartState.mode === 'stack';
    const normalized = normalizeOverlay(chartState.mode,active.map(item => item.slot));
    if (normalized) active.forEach(item => {item.range = measuredRange(item.series);});
    const svg = document.querySelector('.chart-svg');
    TrendView.clear(svg);
    toggleMode(document.querySelectorAll('[data-plot]'),chartState.mode);
    svg.style.height = stacked ? Math.max(278, active.length * 100 + 70) + 'px' : '';
    const band = stacked || normalized ? null : chartBand(active);
    svg.classList.toggle('normalized',normalized);
    const note = document.querySelector('.chart-note');
    note.textContent = normalized
      ? '項目ごとに期間内の最小値を0、最大値を100に換算。変動がない項目は50に表示します。凡例は実測単位です。'
      : '凡例で表示を切り替えられます。欠測は「—」で表示します。';
    refreshChartLegend(band, rendered, normalized);

    setText('histXStart', r.start);
    setText('histXMid', r.mid);
    setText('histXEnd', r.end);
    var scopeLabel = envState.scope === 'all'
      ? (live.on ? '圃場代表値' : '圃場平均')
      : (envState.node + ' ' + (nodeMeta[envState.node] ? nodeMeta[envState.node].bed : ''));
    var spanLabel = r.label + (/日$/.test(r.label) ? '間' : '');
    if (live.on) {
      var hasAny = active.some(item => chartHasData(item.series));
      var startNote = '';
      var lr = live.ranges[key];
      if (hasAny && lr && lr.firstDataAt && LIVE_RANGE[key].hours <= 168) {
        var s0 = new Date(lr.firstDataAt);
        startNote = ' ・ ' + (s0.getMonth() + 1) + '/' + s0.getDate() + '以降';
      }
      var meta = hasAny ? spanLabel + ' ・ ' + r.step + 'の平均 ・ ' + scopeLabel + startNote : 'この期間のデータはありません';
      if (live.pending) meta = '履歴を取得中…';
      if (live.error) meta = '履歴を取得できません。期間を選び直してください';
      setText('historyMeta', meta);
    } else {
      setText('historyMeta', spanLabel + ' ・ ' + r.step + 'の代表値 ・ ' + scopeLabel);
    }

    setText('historyTitle', active.length ? active.map(function (item) { return envMetrics[item.key].short; }).join('・') : '表示項目なし');
    updateKpi(key, rendered);
    bindChartConsult(active,lr);
    layoutChart();
    drawPlot(active,stacked,normalized,band);
    document.getElementById('histGap').style.display = (!stacked && !live.on && chartGapVisible(key)) ? '' : 'none';
    var label = document.querySelector('.chart-svg');
    if (label) {
      var parts = active.map(function (item) {
        return envMetrics[item.key].label + (item.slot.unit ? '（' + item.slot.unit + '）' : '');
      });
      var bandText = band ? '目安帯は' + envMetrics[band.key].short + 'の' + formatChartTarget(band.key, band.unit) + '。' : '';
      label.setAttribute('aria-label', '過去' + spanLabel + 'の' + (parts.length ? parts.join('と') : '表示項目') + '。' + r.step + '。' + (normalized ? '正規化。'+note.textContent : bandText) + '欠測は—で表示。');
      bindPlotReadout(label,active,lr);
    }
  }
  function renderEnvTable(key) {
    var r = ranges[key];
    var overall = envOverall(envState.scope);
    setText('envScoreValue', overall.value === null ? '—' : String(overall.value));
    setText('envScoreBasis', overall.basis);
    document.getElementById('envScoreValue').classList.toggle('warn', overall.value !== null && overall.value < 80);
    if (live.on) {
      setText('envMeta', envState.scope === 'all'
        ? '圃場代表値 ・ ' + live.nodes.length + '台 ・ ' + r.label
        : envState.node + ' ' + (nodeMeta[envState.node] ? nodeMeta[envState.node].bed : '') + ' ' + (nodeMeta[envState.node] ? nodeMeta[envState.node].crop : '') + ' ・ ' + r.label);
    } else if (envState.scope === 'all') {
      setText('envMeta', '圃場代表値 ・ ' + r.label + ' ・ 対応子機のみ');
    } else {
      var m = nodeMeta[envState.node];
      setText('envMeta', envState.node + ' ' + m.bed + ' ・ ' + m.crop + ' ・ ' + r.label);
    }
    var body = document.getElementById('envBody');
    body.innerHTML = envOrder.filter(relevantMetric).map(function (metricKey) {
      var metric = envMetrics[metricKey];
      var missing = envIsMissing(metricKey, envState.scope);
      var cur = missing ? null : envCurrent(metricKey, envState.scope);
      var prev = missing ? null : envPrev(metricKey, envState.scope);
      var series = missing ? [] : envSeries(metricKey, key, envState.scope);
      var avg = series.length ? envAverage(series) : null;
      var valueUnit = cur === null ? '' : metric.unit ? '<small class="env-unit">' + esc(metric.unit) + '</small>' : '';
      var change = envDelta(cur, prev, metric.dec);
      var score = envScore(metric, cur);
      var scoreClass = score === null ? ' muted' : (score < 40 ? ' warn' : '');
      return '<tr data-env-row="' + metricKey + '">' +
        '<td class="env-metric" title="' + esc(metric.sub) + '"><strong>' + esc(metric.label) + '</strong><span>' + esc(metric.sub) + '</span></td>' +
        '<td class="num env-current" data-label="現在値">' + envNum(metric, cur) + valueUnit + '</td>' +
        '<td class="num env-prev" data-label="24h前">' + envNum(metric, prev) + '</td>' +
        '<td class="num env-change" data-label="変化">' + change + '</td>' +
        '<td class="num env-avg" data-label="期間平均">' + envNum(metric, avg) + '</td>' +
        '<td class="env-target" data-label="目安">' + metric.targetText + '</td>' +
        '<td class="env-quality">' + envQuality(metricKey, envState.scope) + '</td>' +
        '<td class="num env-score-cell" data-label="スコア"><span class="env-score-val' + scoreClass + '">' + (score === null ? '—' : score) + '</span></td>' +
        '<td class="env-spark-cell" data-label="推移">' + envSparkSvg(series, metric) + '</td>' +
        '</tr>';
    }).join('');
  }
  var chartDraft = null;
  var chartDialog = document.getElementById('chartSettingsDialog');
  var choices = document.getElementById('metricChoices');
  var chartConsult = document.getElementById('chartConsult');
  var colors = ['var(--sage)', 'var(--slate)', 'var(--amber)', 'var(--violet-line)', 'var(--red-line)', 'var(--cyan-line)'];
  function selectionError(state) {
    if (!state.slots.length) return '項目を1つ以上選んでください。';
    if (state.slots.length > 6) return '表示できるのは6項目までです。';
    return '';
  }
  function toggleMode(buttons, mode) {
    buttons.forEach(btn => {
      var on = (btn.dataset.mode || btn.dataset.plot) === mode;
      btn.classList.toggle('on', on);
      btn.setAttribute('aria-pressed', String(on));
    });
  }
  function updateDraft() {
    toggleMode(chartDialog.querySelectorAll('[data-mode]'), chartDraft.mode);
    const normalized = normalizeOverlay(chartDraft.mode, chartDraft.slots);
    setText('chartGuide', chartDraft.mode === 'stack' ? '時間軸は共通' :
      normalized ? '自動正規化（0〜100）' : '単位が3種類以上で自動正規化');
    setText('chartCount', chartDraft.slots.length + ' / 6 項目');
    var issue = selectionError(chartDraft);
    setText('chartSettingsError', issue);
    document.getElementById('chartSettingsError').hidden = !issue;
    chartDialog.querySelector('[type="submit"]').disabled = !!issue;
    for (const row of choices.children) {
      const i = chartDraft.slots.findIndex(s => s.key === row.dataset.metric);
      const box = row.querySelector('input');
      box.checked = i >= 0;
      row.classList.toggle('chosen', box.checked);
      row.style.setProperty('--series', colors[i] || 'var(--ink-3)');
      row.querySelector('select').disabled = !box.checked;
    }
  }
  function openChartSettings() {
    chartDraft = {mode: chartState.mode, slots: chartState.slots.map(s => ({...s}))};
    choices.replaceChildren();
    for (const key of chartFallbackKeys.filter(relevantMetric)) {
      const metric = envMetrics[key], available = chartMetricAvailable(key);
      const row = document.createElement('div');
      row.dataset.metric = key;
      row.innerHTML = '<label><input type="checkbox"><span></span></label><select></select><small></small>';
      const box = row.querySelector('input'), select = row.querySelector('select');
      row.querySelector('span').textContent = metric.label;
      box.value = key;
      box.disabled = !available;
      select.setAttribute('aria-label', metric.label + 'の単位');
      metric.units.forEach(u => select.add(new Option(u || '単位なし', u)));
      select.value = chartDraft.slots.find(s => s.key === key)?.unit ?? metric.unit;
      select.hidden = !available || metric.units.length === 1;
      row.querySelector('small').textContent = !available ? '記録なし' : select.hidden ? metric.unit || '単位なし' : '';
      box.onchange = () => {
        if (box.checked) chartDraft.slots.push({key, unit:select.value, visible:true});
        else chartDraft.slots = chartDraft.slots.filter(s => s.key !== key);
        updateDraft();
      };
      select.onchange = () => {
        chartDraft.slots.find(s => s.key === key).unit = select.value;
        updateDraft();
      };
      choices.append(row);
    }
    updateDraft();
    chartDialog.showModal();
  }
  function saveChart() {
    chartState.source = chartStorageKey();
    try { localStorage.setItem(chartState.source, JSON.stringify({mode:chartState.mode,slots:chartState.slots})); } catch {}
    renderChart(current);
  }
  function applyChartSettings() {
    if (selectionError(chartDraft)) return;
    chartState = chartDraft;
    chartState.slots.forEach(s => { s.visible = true; });
    chartDialog.close();
    saveChart();
  }
  chartDialog.querySelectorAll('[data-mode]').forEach(button => button.onclick = () => {
    chartDraft.mode = button.dataset.mode;
    updateDraft();
  });
  document.querySelectorAll('[data-plot]').forEach(button => button.onclick = () => {
    const mode = button.dataset.plot;
    chartState.mode = mode;
    saveChart();
  });

  function histTarget() {
    var checked = document.querySelector('input[name="histExportTarget"]:checked');
    return checked ? checked.value : 'all';
  }
  function histFormat() {
    var checked = document.querySelector('input[name="histExportFormat"]:checked');
    return checked ? checked.value : 'csv';
  }
  function histInterval() {
    return document.getElementById('histExportInterval').value;
  }
  function updateHistExport() {
    var key = document.getElementById('histExportRange').value;
    var interval = histInterval();
    var target = histTarget();
    var count = document.getElementById('histExportCount');
    var run = document.getElementById('histExportRun');
    var total = recordCount(key, interval, target);
    run.textContent = histFormat() === 'csv' ? 'CSVをダウンロード' : 'JSONをダウンロード';
    if (live.on && target === 'node' && !nodeMeta[selectedExportNode()]) {
      count.textContent = 'この子機のデータはありません（未設置）。';
      count.classList.add('warn');
      run.disabled = true;
      return;
    }
    if (!total) {
      count.textContent = '書き出せるデータがありません。';
      count.classList.add('warn');
      run.disabled = true;
    } else {
      count.textContent = total + '件（' + (target === 'node' ? selectedExportNode() + '・' : '全' + Object.keys(nodeMeta).length + '台・') + ranges[key].label + '・' + exportIntervals[interval].label + '間隔）を書き出します。';
      count.classList.remove('warn');
      run.disabled = false;
    }
  }
  function setExportInterval(key) {
    var select = document.getElementById('histExportInterval');
    if (!live.on) {
      select.value = defaultInterval[key];
      return;
    }
    var cfg = LIVE_RANGE[key];
    var minutes = key === current ? TrendView.interval(intervalSelect, key) : cfg.interval;
    select.replaceChildren();
    TrendView.steps(cfg, true).forEach(function (step) {
      var id = step % 1440 === 0 ? step / 1440 + 'd' : step % 60 === 0 ? step / 60 + 'h' : step + 'm';
      exportIntervals[id] = { label: TrendView.stepLabel(step), minutes: step };
      select.add(new Option(exportIntervals[id].label, id, false, step === minutes));
    });
  }
  function openHistExport() {
    hideHistError();
    var key = current;
    document.getElementById('histExportRange').value = key;
    setExportInterval(key);
    setText('histExportNodeLabel', selectedExportNode());
    setText('histExportAllLabel', Object.keys(nodeMeta).length + '台');
    document.querySelectorAll('input[name="histExportTarget"]').forEach(function (r) {
      r.disabled = live.on && r.value === 'node' && envState.scope !== 'node';
      r.checked = r.value === (live.on ? envState.scope : 'all');
    });
    document.querySelectorAll('input[name="histExportFormat"]').forEach(function (r) { r.checked = r.value === 'csv'; });
    updateHistExport();
    document.getElementById('histExportDialog').showModal();
  }
  function hideHistError() { document.getElementById('histExportError').classList.remove('show'); }
  function showHistError(message) {
    var el = document.getElementById('histExportError');
    el.textContent = message;
    el.classList.add('show');
  }
  // Export every recorded or installed channel, independently of the six
  // visible plots. Quality is supplied by the receiver, never inferred as OK.
  function liveCsv(rows, fields) {
    const header = ['日時','子機ID','ベッド','作物','品質'];
    for (const m of fields) header.push(m.name+(m.unit?' ('+m.unit+')':'')+' ['+m.id+']','品質 ['+m.id+']');
    const lines = [header.map(histCsvField).join(',')];
    for (const r of rows) {
      const cells = [r.at,r.nodeId,r.bed,r.crop,r.quality];
      for (const m of fields) cells.push(r.values[m.id],r.qualityFlags[m.id]);
      lines.push(cells.map(histCsvField).join(','));
    }
    return '\ufeff'+lines.join('\r\n')+'\r\n';
  }
  function rawJsonLive(key, intervalKey, scope, rows, fields) {
    return JSON.stringify({
      generatedAt:live.today, farm:FARM, mode:'aggregated-points', demo:false,
      period:{key,label:ranges[key].label,start:rows[0]?.at,end:rows.at(-1)?.at},
      interval:{key:intervalKey,label:exportIntervals[intervalKey].label,minutes:exportIntervals[intervalKey].minutes},
      scope:scope==='node'?{type:'node',nodeId:rows[0]?.nodeId}:{type:'all',nodes:live.nodes.length},
      count:rows.length, measurements:fields, records:rows
    },null,2)+'\n';
  }
  async function liveExportRows(key, interval, target) {
    const cfg=LIVE_RANGE[key], rows=[], definitions=new Map(), included=new Set();
    const jobs=target==='node'?live.nodes.filter(n=>liveNodeId(n)===selectedExportNode()):live.nodes;
    for (const node of jobs) {
      const url='api/v1/history?hours='+cfg.hours+'&interval='+exportIntervals[interval].minutes+'&catalog=1&device='+encodeURIComponent(node.device_id);
      const data=await liveFetchJson(url);
      const fields=data.measurements || Object.entries(LIVE_COL).map(([k,column])=>({
        key:column,id:envMetrics[k].id||(k==='moisture'?'moist':k),name:envMetrics[k].label,unit:envMetrics[k].unit
      }));
      for (const m of fields) {
        definitions.set(m.id,m);
        if (!m.key.startsWith('sensor:') || node.sensors?.some(s=>s.type===m.id)) included.add(m.id);
      }
      for (const p of data.points) {
        const values=Object.create(null),qualityFlags=Object.create(null);
        for (const m of fields) {
          if (!Number.isFinite(p[m.key]) || p.count===0) continue;
          included.add(m.id);
          values[m.id]=p[m.key];
          qualityFlags[m.id]=p.quality_flags?.[m.id] || p.quality || 'unverified';
        }
        rows.push({at:p.ts.slice(0,16).replace('T',' '),nodeId:liveNodeId(node),bed:node.bed,crop:node.crop_label||node.cropLabel||node.crop||'',
          moisturePct:values.moist??null,tempC:values.temp??null,ph:values.ph??null,ecUsCm:values.ec??null,
          quality:Object.keys(values).length?(p.quality||'unverified'):'missing',values,qualityFlags});
      }
    }
    const fields=[...definitions.values()].filter(m=>included.has(m.id));
    for (const r of rows) for (const m of fields) {
      r.values[m.id]??=null;
      r.qualityFlags[m.id]??='missing';
    }
    rows.sort((a,b)=>a.at.localeCompare(b.at));
    return {rows,fields};
  }
  function runLiveExport(key, interval, target) {
    var runBtn = document.getElementById('histExportRun');
    runBtn.disabled = true;
    liveExportRows(key, interval, target).then(function ({rows,fields}) {
      runBtn.disabled = false;
      if (!rows.length) { showHistError('書き出せるデータがありません。'); return; }
      var nodePart = target === 'node' ? selectedExportNode() : 'all';
      var base = 'tanokami-sensing-' + key + '-' + interval + '-' + nodePart + '-' + live.today;
      var isCsv = histFormat() === 'csv';
      var ok = isCsv
        ? histDownload(base + '.csv', liveCsv(rows,fields), 'text/csv;charset=utf-8')
        : histDownload(base + '.json', rawJsonLive(key, interval, target, rows,fields), 'application/json;charset=utf-8');
      if (!ok) { showHistError('書き出しに失敗しました。'); return; }
      document.getElementById('histExportDialog').close();
      window.showToast(rows.length + '件の計測記録を' + (isCsv ? 'CSV' : 'JSON') + 'で書き出しました（実データ）');
    }).catch(function () {
      runBtn.disabled = false;
      showHistError('APIから書き出しデータを取得できませんでした。');
    });
  }
  function render(key) {
    current = key;
    renderChart(key);
    document.querySelectorAll('[data-range]').forEach(function (b) {
      var active = b.getAttribute('data-range') === key;
      b.classList.toggle('on', active);
      b.setAttribute('aria-pressed', String(active));
    });
    renderEnvTable(key);
  }
  document.getElementById('rangeSeg').addEventListener('click', function (event) {
    var btn = event.target.closest('[data-range]');
    if (!btn) return;
    if (live.on) loadHistory(btn.dataset.range);
    else render(btn.dataset.range);
  });
  document.querySelector('[data-export]').addEventListener('click', openHistExport);
  document.querySelectorAll('input[name="histExportTarget"], input[name="histExportFormat"]').forEach(function (radio) {
    radio.addEventListener('change', updateHistExport);
  });
  document.getElementById('histExportRange').addEventListener('change', function () {
    setExportInterval(this.value);
    updateHistExport();
  });
  document.getElementById('histExportInterval').addEventListener('change', updateHistExport);
  document.getElementById('histExportForm').addEventListener('submit', function (event) {
    event.preventDefault();
    var target = histTarget();
    var key = document.getElementById('histExportRange').value;
    var interval = histInterval();
    if (live.on) { runLiveExport(key, interval, target); return; }
    var rows = rawRecords(key, interval, target);
    if (!rows.length) { showHistError('書き出せるデータがありません。'); return; }
    var nodePart = target === 'node' ? selectedExportNode() : 'all';
    var base = 'tanokami-sensing-' + key + '-' + interval + '-' + nodePart + '-' + TODAY;
    var isCsv = histFormat() === 'csv';
    var ok = isCsv
      ? histDownload(base + '.csv', rawCsv(rows), 'text/csv;charset=utf-8')
      : histDownload(base + '.json', rawJson(key, interval, target, rows), 'application/json;charset=utf-8');
    if (!ok) { showHistError('書き出しに失敗しました。'); return; }
    document.getElementById('histExportDialog').close();
    window.showToast(rows.length + '件の計測記録を' + (isCsv ? 'CSV' : 'JSON') + 'で書き出しました（デモ）');
  });
  document.querySelectorAll('#histExportDialog [data-close]').forEach(function (btn) {
    btn.addEventListener('click', function () {
      document.getElementById('histExportDialog').close();
    });
  });
  function bindSeriesRow(row) {
    if (row.getAttribute('aria-disabled') === 'true') return;
    row.setAttribute('tabindex', '0');
    row.addEventListener('click', function () {
      if (row.getAttribute('aria-disabled') === 'true') return;
      if (live.on) {
        envState.node = row.dataset.node;
        return setScope('node');
      }
      document.querySelectorAll('.series-table tbody tr').forEach(function (r) { r.classList.remove('is-selected'); });
      row.classList.add('is-selected');
      setText('seriesSelection', row.getAttribute('data-node') + ' を選択中');
      if (envState.scope === 'node') {
        setNode(row.getAttribute('data-node'));
      }
    });
    row.addEventListener('keydown', function (event) {
      if (event.key === 'Enter' || event.key === ' ') { event.preventDefault(); row.click(); }
    });
  }
  document.querySelectorAll('.series-table tbody tr').forEach(bindSeriesRow);
  renderChartNodeOptions();
  document.querySelectorAll('[data-chart-scope]').forEach(function (btn) {
    btn.addEventListener('click', function () { setScope(btn.getAttribute('data-chart-scope')); });
  });
  document.querySelector('.chart-legend').addEventListener('click', function (event) {
    const button = event.target.closest('[data-chart-slot]');
    if (!button) return;
    const slot = chartState.slots[Number(button.dataset.chartSlot)];
    if (slot.visible && chartState.slots.filter(s => s.visible).length === 1) {
      window.showToast('系列は1つ以上表示してください');
      return;
    }
    slot.visible = !slot.visible;
    saveChart();
  });
  document.getElementById('chartSettingsBtn').onclick = () => openChartSettings();
  document.getElementById('chartSettingsForm').addEventListener('submit', function (event) {
    event.preventDefault();
    applyChartSettings();
  });
  document.querySelectorAll('#chartSettingsDialog [data-close]').forEach(function (btn) {
    btn.addEventListener('click', function () {
      document.getElementById('chartSettingsDialog').close();
    });
  });
  function applySeriesLabels() {
    document.querySelectorAll('.series-table').forEach(function (table) {
      var labels = Array.prototype.map.call(table.querySelectorAll('thead th'), function (th) {
        return th.textContent.trim();
      });
      table.querySelectorAll('tbody td').forEach(function (cell) {
        if (labels[cell.cellIndex]) cell.setAttribute('data-label', labels[cell.cellIndex]);
      });
    });
  }
  applySeriesLabels();
  if (window.ResizeObserver) {
    new ResizeObserver(relayoutChart).observe(document.querySelector('.chart-svg'));
  }
  window.addEventListener('resize', relayoutChart);
  render(current);
  if (location.protocol !== 'file:') bootLive();
})();
