(function () {
  var data = {
    a1: { title: 'node-04 通信停止', meta: 'B-2 ・ 検知 11/20 05:30', sev: '注意', sevClass: '', state: 'unconfirmed', stateLabel: '未確認', stateClass: '', timeLabel: '最終受信', time: '05:30', target: 'node-04 / B-2', impact: 'B-2の水分・地温が更新されていません。他の5台は正常に受信しています。', action: '子機の電源とアンテナを確認し、再同期を試してください。改善しない場合は設置位置の電波状況を確認します。', timeline: [['05:30', '通信が停止。最終受信値を保持。'], ['06:00', '未確認アラートとして記録。']] },
    a2: { title: 'pH電極の校正期限', meta: '全子機 ・ 期限 12/12', sev: '情報', sevClass: 'info', state: 'holding', stateLabel: '対応中', stateClass: 'hold', timeLabel: '期限', time: '12/12', target: '全6台 / pH電極', impact: '登録した校正日をもとに、次の校正の目安を表示しています。', action: '校正の記録と機器の説明書を確認してください。', timeline: [['11/19', '期限接近として検出。'], ['11/20', '対応中に変更。担当: 佐藤。']] },
    a3: { title: 'node-02 土壌水分が下限未満', meta: 'A-2 ・ 検知 11/19 14:20', sev: '注意', sevClass: '', state: 'resolved', stateLabel: '解決済み', stateClass: 'ok', timeLabel: '検知', time: '11/19 14:20', target: 'node-02 / A-2', impact: '土壌水分は29.8%で、設定した下限の30%を下回りました。', action: '前後の測定値と比べて、下限を下回った状態が続いているか確認してください。', timeline: [['11/19 14:20', '29.8%を検知。'], ['11/19 16:10', '推移を確認し、対応不要と判断。'], ['11/20 06:00', '32.5%まで回復。解決済み。']] },
    a4: { title: '記録・保存の一時遅延', meta: '基盤 ・ 検知 11/18 02:10', sev: '情報', sevClass: 'info', state: 'resolved', stateLabel: '解決済み', stateClass: 'ok', timeLabel: '検知', time: '11/18 02:10', target: '記録基盤', impact: '保存処理が最大12分遅延しました。計測値の欠測はありません。', action: '基盤の再起動後に復旧を確認。追加対応は不要です。', timeline: [['11/18 02:10', '保存遅延を検知。'], ['11/18 02:22', '処理が追いつき、復旧。']] },
    a5: { title: 'node-05 電池残量の低下', meta: 'C-1 ・ 検知 11/17 09:00', sev: '情報', sevClass: 'info', state: 'resolved', stateLabel: '解決済み', stateClass: 'ok', timeLabel: '検知', time: '11/17 09:00', target: 'node-05 / C-1', impact: '電池残量が70%を下回りました。測定は継続しています。', action: '次回の定期交換に合わせて電池を交換します。', timeline: [['11/17 09:00', '電池68%を検知。'], ['11/17 11:30', '交換計画に追加。解決済み。']] },
    a6: { title: 'node-06 電波品質の低下', meta: 'C-2 ・ 検知 11/16 18:40', sev: '情報', sevClass: 'info', state: 'resolved', stateLabel: '解決済み', stateClass: 'ok', timeLabel: '検知', time: '11/16 18:40', target: 'node-06 / C-2', impact: '一時的に電波品質が低下しました。欠測はありません。', action: '設置位置の見直しは不要。経過を確認します。', timeline: [['11/16 18:40', '電波品質の低下を検知。'], ['11/16 20:10', '品質が回復。解決済み。']] }
  };
  var current = 'a1';
  var activeFilter = 'all';
  var resetBtn = document.getElementById('alertReset');
  var stateButtons = document.querySelectorAll('[data-new-state]');
  var stateMap = { unconfirmed: ['未確認', 'alert-status'], holding: ['対応中', 'alert-status hold'], resolved: ['解決済み', 'alert-status ok'] };
  var filterLabels = { all: 'すべて', unconfirmed: '未確認', holding: '対応中', resolved: '解決済み' };
  var live = false;
  var liveAlerts = [];
  var nodesMap = {};
  var ACTION_BY_TYPE = {
    comm_stop: '子機の電源とアンテナを確認し、次の送信時刻を過ぎたら子機一覧を更新してください。',
    moist_low: '測定位置の土の状態を確かめ、直近の水分の推移と見比べてください。',
    moist_warn_low: '前後の測定値と比べて、下限を下回った状態が続いているか確認してください。',
    moist_high: '測定位置の土の状態と、水分が上限を超えた時刻を確認してください。',
    ec_out: 'ECの推移と同じ時間帯の土壌水分を見比べてください。ECだけでは肥料の過不足は分かりません。',
    ph_out: '土壌pHは参考値です。測定の推移と、最後に校正した日を確認してください。',
    cal_expired: '画面の期限は登録した校正日から計算した目安です。機器の説明書で校正方法を確認してください。'
  };
  function pad2(n) { return String(n).padStart(2, '0'); }
  function tsParts(ts) {
    var m = /^(\d{4})-(\d{2})-(\d{2})[T ](\d{2}):(\d{2})(?::(\d{2}))?/.exec(String(ts || ''));
    return m ? { y: +m[1], mo: +m[2], d: +m[3], h: +m[4], mi: +m[5] } : null;
  }
  function shortTs(ts) {
    var p = tsParts(ts);
    return p ? (p.mo + '/' + p.d + ' ' + pad2(p.h) + ':' + pad2(p.mi)) : '—';
  }
  function timeOnly(ts) {
    var p = tsParts(ts);
    return p ? (pad2(p.h) + ':' + pad2(p.mi)) : '—';
  }
  function displayId(deviceId) { return String(deviceId || '').replace(/^soil-/, '') || '基盤'; }
  function rows() { return Array.prototype.slice.call(document.querySelectorAll('.alert-row')); }
  function counts() {
    var out = { unconfirmed: 0, warn: 0, resolved: 0, holding: 0 };
    Object.keys(data).forEach(function (id) {
      var d = data[id];
      out[d.state] += 1;
      if (d.state === 'unconfirmed' && d.sev === '注意') out.warn += 1;
    });
    return out;
  }
  function updateLiveCards() {
    if (!live) return;
    var now = Date.now();
    var week = 0, prev = 0;
    liveAlerts.forEach(function (a) {
      var t = Date.parse(a.detected_at);
      if (!isFinite(t)) return;
      var age = now - t;
      if (age <= 7 * 86400000) week += 1;
      else if (age <= 14 * 86400000) prev += 1;
    });
    var weekLabel = document.querySelector('[data-od-id="alert-summary-week"] .summary-label');
    if (weekLabel) weekLabel.textContent = '直近7日';
    var weekValue = document.getElementById('sumWeek');
    if (weekValue) weekValue.textContent = week;
    if (weekValue && window.TANOKAMI_I18N.en) weekValue.nextElementSibling.textContent = week === 1 ? 'alert' : 'alerts';
    var weekMeta = document.querySelector('[data-od-id="alert-summary-week"] .summary-meta');
    if (weekMeta) {
      var diff = week - prev;
      weekMeta.textContent = '先週 ' + (diff === 0 ? '±0' : (diff > 0 ? '+' : '−') + Math.abs(diff)) + '件';
    }
    var resolved = liveAlerts.filter(function (a) { return a.resolved_at && a.detected_at; });
    var hours = resolved.map(function (a) {
      var d = (Date.parse(a.resolved_at) - Date.parse(a.detected_at)) / 3600000;
      return isFinite(d) && d >= 0 ? d : null;
    }).filter(function (v) { return v !== null; });
    var avgEl = document.getElementById('sumAvgTime');
    var avgUnit = document.getElementById('sumAvgUnit');
    if (avgEl) {
      avgEl.textContent = hours.length
        ? (hours.reduce(function (a, b) { return a + b; }, 0) / hours.length).toFixed(1)
        : '—';
    }
    if (avgUnit) avgUnit.hidden = hours.length === 0;
  }
  function updateSummary() {
    var c = counts();
    const unconfirmed = document.getElementById('sumUnconfirmed');
    unconfirmed.textContent = c.unconfirmed;
    if (window.TANOKAMI_I18N.en) unconfirmed.nextElementSibling.textContent = c.unconfirmed === 1 ? 'alert' : 'alerts';
    document.getElementById('sumUnconfirmedMeta').textContent = c.unconfirmed ? 'うち注意 ' + c.warn + '件' : '対応待ちなし';
    document.getElementById('sumResolvedMeta').textContent = '解決済み ' + c.resolved + '件';
    var openAll = c.unconfirmed + c.holding;
    var nav = document.querySelector('.nav .count');
    if (nav) { nav.textContent = openAll; nav.hidden = openAll === 0; nav.title = '未解決 ' + openAll + '件'; }
    var pill = document.getElementById('alertHeaderPill');
    pill.classList.toggle('alert', openAll > 0);
    pill.classList.toggle('sage', openAll === 0);
    document.getElementById('alertHeaderIcoWarn').hidden = openAll === 0;
    document.getElementById('alertHeaderIcoClear').hidden = openAll > 0;
    document.getElementById('alertHeaderText').textContent = openAll ? '未解決 ' + openAll + '件' : '未解決なし';
    updateLiveCards();
  }
  function updateListMeta(visible) {
    var c = counts();
    document.getElementById('alertCount').textContent = visible + '件' + (activeFilter === 'all' ? ' ・ 未確認 ' + c.unconfirmed + '件' : ' ・ ' + filterLabels[activeFilter]);
    var empty = document.getElementById('alertEmpty');
    empty.classList.toggle('show', visible === 0);
    empty.querySelector('strong').textContent = activeFilter === 'unconfirmed' ? '未確認のアラートはありません' : '該当するアラートはありません';
    empty.querySelector('p').textContent = activeFilter === 'unconfirmed' ? '対応が必要な異常はありません。' : '別の状態に切り替えると一覧が表示されます。';
  }
  function applyFilter() {
    var visible = 0;
    rows().forEach(function (row) {
      var show = activeFilter === 'all' || row.getAttribute('data-state') === activeFilter;
      row.hidden = !show;
      if (show) visible += 1;
    });
    document.getElementById('alertRows').hidden = visible === 0;
    document.getElementById('alertDetailCard').hidden = !visible;
    document.querySelector('.alert-related').hidden = !visible;
    updateListMeta(visible);
    if (!visible) return;
    if (!document.querySelector('.alert-row.is-selected:not([hidden])')) {
      var first = document.querySelector('.alert-row:not([hidden])');
      if (first) render(first.getAttribute('data-alert'));
    }
  }
  function render(id) {
    current = id;
    var d = data[id];
    if (!d) return;
    document.getElementById('alertDetailCard').hidden = false;
    document.querySelector('.alert-related').hidden = false;
    if (live) window.tanokamiNodeLinks(document.querySelector('.alert-related'), d.node);
    document.getElementById('alertDetailTitle').textContent = d.title;
    document.getElementById('alertDetailMeta').textContent = d.meta;
    var sev = document.getElementById('alertDetailSev');
    sev.textContent = d.sev;
    sev.className = 'alert-sev' + (d.sevClass ? ' ' + d.sevClass : '');
    var st = document.getElementById('alertDetailState');
    st.textContent = d.stateLabel;
    st.className = stateMap[d.state][1];
    document.getElementById('alertTimeLabel').textContent = d.timeLabel;
    document.getElementById('alertDetailTime').textContent = d.time;
    document.getElementById('alertDetailTarget').textContent = d.target;
    document.getElementById('alertImpact').textContent = d.impact;
    document.getElementById('alertAction').textContent = d.action;
    document.getElementById('alertTimeline').innerHTML = d.timeline.map(function (item) {
      return '<div class="timeline-item"><span class="timeline-time">' + esc(item[0]) + '</span><span class="timeline-text">' + esc(item[1]) + '</span></div>';
    }).join('');
    rows().forEach(function (row) {
      var on = row.getAttribute('data-alert') === id;
      row.classList.toggle('is-selected', on);
      row.setAttribute('aria-pressed', on ? 'true' : 'false');
    });
    resetBtn.hidden = d.state === 'unconfirmed';
    stateButtons.forEach(function (btn) {
      btn.disabled = btn.getAttribute('data-new-state') === d.state;
    });
  }
  function applyState(id, state) {
    if (!data[id]) return;
    data[id].state = state;
    data[id].stateLabel = stateMap[state][0];
    data[id].stateClass = stateMap[state][1];
    var row = document.querySelector('.alert-row[data-alert="' + id + '"]');
    if (row) {
      row.setAttribute('data-state', state);
      var chip = row.querySelector('.alert-status');
      chip.textContent = stateMap[state][0];
      chip.className = stateMap[state][1];
      if (state === 'resolved') row.classList.remove('is-warn');
    }
    if (current === id) render(id);
    applyFilter();
    updateSummary();
  }
  function ackAlert(id, state) {
    window.tanokamiSetAlertState(id, state).then(function () {
      liveAlerts.forEach(function (a) {
        if (String(a.id) !== String(id)) return;
        a.state = state;
        a.resolved_at = state === 'resolved' ? new Date().toISOString() : null;
      });
      applyState(id, state);
      window.showToast('アラートを「' + stateMap[state][0] + '」に更新しました');
    }).catch(function () {
      window.showToast('アラートの更新に失敗しました（API）');
    });
  }
  function setRowState(id, state) {
    if (!data[id] || data[id].state === state) return;
    if (live) { ackAlert(id, state); return; }
    applyState(id, state);
    window.showToast('アラートを「' + stateMap[state][0] + '」に更新しました（デモ）');
  }
  function bindRow(row) {
    row.addEventListener('click', function () { render(row.getAttribute('data-alert')); });
    row.addEventListener('keydown', function (event) {
      if (event.key === 'Enter' || event.key === ' ') { event.preventDefault(); render(row.getAttribute('data-alert')); }
    });
  }
  rows().forEach(bindRow);
  document.querySelectorAll('#alertSeg [data-filter]').forEach(function (btn) {
    btn.addEventListener('click', function () {
      activeFilter = btn.getAttribute('data-filter');
      document.querySelectorAll('#alertSeg [data-filter]').forEach(function (b) { b.classList.toggle('on', b === btn); });
      applyFilter();
    });
  });
  stateButtons.forEach(function (btn) {
    btn.addEventListener('click', function () { setRowState(current, btn.getAttribute('data-new-state')); });
  });
  resetBtn.addEventListener('click', function () { setRowState(current, 'unconfirmed'); });
  function trimRowMeta() {
    if (window.innerWidth > 560) return;
    document.querySelectorAll('.alert-row-meta').forEach(function (el) {
      el.textContent = el.textContent.replace(/\s*・\s*(未確認|対応中|解決済み)\s*$/, '');
    });
  }
  function detailFrom(a) {
    var node = nodesMap[a.device_id];
    var disp = node ? node.display_id : displayId(a.device_id);
    var bed = node && node.bed ? node.bed : '—';
    var sev = a.severity === '注意' ? '注意' : '情報';
    var st = stateMap[a.state] ? a.state : 'unconfirmed';
    var timeline = [[shortTs(a.detected_at), 'アラートを検知。']];
    if (a.resolved_at) timeline.push([shortTs(a.resolved_at), '解決済みに更新。']);
    else timeline.push(['現在', stateMap[st][0] + '。']);
    return {
      node: node && disp,
      title: disp + ' ' + window.TANOKAMI_I18N.t(a.title),
      meta: bed + ' ・ 検知 ' + shortTs(a.detected_at),
      sev: sev,
      sevClass: sev === '情報' ? 'info' : '',
      state: st,
      stateLabel: stateMap[st][0],
      stateClass: stateMap[st][1],
      timeLabel: '検知',
      time: shortTs(a.detected_at),
      target: disp + ' / ' + bed,
      impact: a.detail || '—',
      action: ACTION_BY_TYPE[a.type] || '内容を確認し、必要に応じて現地を確認してください。',
      timeline: timeline
    };
  }
  function rowHtml(a) {
    var node = nodesMap[a.device_id];
    var disp = node ? node.display_id : displayId(a.device_id);
    var bed = node && node.bed ? node.bed : '—';
    var sev = a.severity === '注意' ? '注意' : '情報';
    var sevCls = sev === '情報' ? ' info' : '';
    var st = stateMap[a.state] ? a.state : 'unconfirmed';
    var cls = 'alert-row' + (st !== 'resolved' && sev === '注意' ? ' is-warn' : '');
    return '<div class="' + cls + '" data-alert="' + esc(a.id) + '" data-state="' + st + '" data-sev="' + (sev === '注意' ? 'warn' : 'info') + '" tabindex="0" role="button" aria-pressed="false">' +
      '<span class="alert-sev' + sevCls + '">' + sev + '</span>' +
      '<div><p class="alert-row-title">' + esc(disp) + ' ' + esc(window.TANOKAMI_I18N.t(a.title)) + '</p><p class="alert-row-meta">' + esc(bed) + ' ・ 検知 ' + esc(shortTs(a.detected_at)) + '</p></div>' +
      '<span class="' + stateMap[st][1] + '">' + stateMap[st][0] + '</span>' +
      '<span class="alert-arrow">›</span>' +
      '</div>';
  }
  function emptyLive() {
    document.getElementById('alertRows').hidden = true;
    var empty = document.getElementById('alertEmpty');
    empty.classList.add('show');
    empty.querySelector('strong').textContent = 'アラートはありません';
    empty.querySelector('p').textContent = '異常は検出されていません。';
    document.getElementById('alertDetailTitle').textContent = 'アラートはありません';
    document.getElementById('alertDetailMeta').textContent = '異常は検出されていません';
    var sev = document.getElementById('alertDetailSev');
    sev.textContent = '情報';
    sev.className = 'alert-sev info';
    var st = document.getElementById('alertDetailState');
    st.textContent = '—';
    st.className = 'alert-status';
    document.getElementById('alertTimeLabel').textContent = '検知';
    document.getElementById('alertDetailTime').textContent = '—';
    document.getElementById('alertDetailTarget').textContent = '—';
    document.getElementById('alertImpact').textContent = '—';
    document.getElementById('alertAction').textContent = '—';
    document.getElementById('alertTimeline').innerHTML = '';
    document.getElementById('alertNote').value = '';
    document.getElementById('alertNote').closest('.alert-note').hidden = true;
    document.querySelector('.alert-actions').hidden = true;
    resetBtn.hidden = true;
    document.getElementById('alertCount').textContent = '0件 ・ 未確認 0件';
  }
  function mountLive(alerts, nodes) {
    TanokamiCrops.header(nodes);
    live = true;
    window.TANOKAMI_LIVE = true;
    liveAlerts = alerts.slice();
    nodesMap = {};
    nodes.forEach(function (n) { nodesMap[n.device_id] = n; });
    data = {};
    liveAlerts.forEach(function (a) { data[String(a.id)] = detailFrom(a); });
    var container = document.getElementById('alertRows');
    // 対応メモは保存先がないため、操作見本にだけ表示する。
    document.querySelector('.alert-note').hidden = true;
    container.innerHTML = liveAlerts.map(rowHtml).join('');
    liveAlerts.forEach(function (a) {
      var row = container.querySelector('.alert-row[data-alert="' + a.id + '"]');
      if (row) bindRow(row);
    });
    var pill = document.querySelector('.demo-pill');
    if (pill) pill.textContent = '実データ';
    var notes = document.querySelector('.footer-left span:not(.demo-pill)');
    if (notes) notes.textContent = '表示値はAPIの受信データ。灌水・施肥の自動判断には使用しません。';
    var latest = 0;
    liveAlerts.forEach(function (a) { var t = Date.parse(a.detected_at); if (isFinite(t)) latest = Math.max(latest, t); });
    var d = new Date(latest || Date.now());
    var wd = ['日', '月', '火', '水', '木', '金', '土'][d.getDay()];
    var today = document.querySelector('.topbar .today');
    if (today) today.innerHTML = '<strong>' + (d.getMonth() + 1) + '/' + d.getDate() + ' ' + wd + '</strong><span>' + pad2(d.getHours()) + ':' + pad2(d.getMinutes()) + ' 時点</span>';
    var foot = document.querySelector('.footer-right');
    if (foot) foot.textContent = 'アラート基準 ' + shortTs(new Date(latest || Date.now()).toISOString());
    if (liveAlerts.length) {
      container.hidden = false;
      var requested = new URLSearchParams(location.search).get('node');
      var matching = liveAlerts.filter(function (a) { return data[a.id].node === requested; });
      var target = matching.find(function (a) { return a.state !== 'resolved'; }) || matching[0];
      if (requested && !target) {
        current = null;
        document.getElementById('alertDetailCard').hidden = true;
        document.querySelector('.alert-related').hidden = true;
        updateListMeta(liveAlerts.length);
        window.showToast('この子機のアラートはありません。全件を表示しています。');
      } else {
        render(String((target || liveAlerts[0]).id));
        applyFilter();
      }
    } else {
      emptyLive();
    }
    trimRowMeta();
    updateSummary();
    delete document.documentElement.dataset.receiverPending;
  }
  function bootLive() {
    Promise.all([
      fetch('api/v1/nodes', { cache: 'no-store' }),
      fetch('api/v1/alerts', { cache: 'no-store' })
    ]).then(function (res) {
      if (!res[0].ok || !res[1].ok) throw new Error('api');
      return Promise.all([res[0].json(), res[1].json()]);
    }).then(function (out) {
      if (!Array.isArray(out[0].nodes) || !Array.isArray(out[1].alerts)) throw new Error('api');
      mountLive(out[1].alerts, out[0].nodes);
    }).catch(window.tanokamiReceiverError);
  }
  if (location.protocol !== 'file:') bootLive();
  else {
    trimRowMeta();
    updateSummary();
    applyFilter();
    render('a1');
  }
})();
