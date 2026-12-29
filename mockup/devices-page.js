(function () {
  if (window.TANOKAMI_LOAD_FAILED) return;
  if (location.protocol !== 'file:' && !window.TANOKAMI_LIVE) return window.tanokamiReceiverError();
  var PAGE_SIZE = 6;
  var allNodes = window.TANOKAMI_DATA.nodes;
  var grid = document.getElementById('deviceGrid');
  var emptyEl = document.getElementById('deviceEmpty');
  var pagerEl = document.getElementById('devicePager');
  var searchEl = document.getElementById('deviceSearch');
  var bedEl = document.getElementById('deviceBed');
  var cropEl = document.getElementById('deviceCrop');
  if (window.TANOKAMI_LIVE) {
    bedEl.replaceChildren(new Option('区画: すべて', 'all'));
    new Set(allNodes.map(function (n) { return n.block; }).filter(Boolean)).forEach(function (name) {
      bedEl.add(new Option(name, name));
    });
    cropEl.replaceChildren(new Option('作物: すべて', 'all'));
    new Set(allNodes.map(function (n) { return n.cropLabel; }).filter(Boolean)).forEach(function (name) {
      cropEl.add(new Option(name, name));
    });
  }
  var sortEl = document.getElementById('deviceSort');
  var countEl = document.getElementById('deviceCount');
  var pageLabel = document.getElementById('devicePageLabel');
  var prevBtn = document.getElementById('devicePrev');
  var nextBtn = document.getElementById('deviceNext');
  var summaryEl = document.getElementById('deviceSummary');
  var state = { status: 'all', bed: 'all', crop: 'all', sort: 'id', q: '', page: 0 };
  var selectedNode = 'node-01';
  var deepLinkNode = (function () {
    var match = /[?&]node=([^&#]+)/.exec(window.location.search || '');
    var raw = match ? match[1] : (window.location.hash || '').replace('#', '');
    var id = raw;
    try { id = decodeURIComponent(raw); } catch (e) { id = raw; }
    if (!/^(?:node-[A-Za-z0-9_-]+|[a-z0-9][a-z0-9-]{1,62})$/.test(id)) return '';
    for (var i = 0; i < allNodes.length; i++) {
      if (allNodes[i].id === id) return id;
    }
    var displayID = id.replace(/^soil-/, '');
    return allNodes.some(function (n) { return n.id === displayID; }) ? displayID : '';
  })();
  if (deepLinkNode) {
    selectedNode = deepLinkNode;
    var deepIds = filtered().map(function (n) { return n.id; });
    var deepIndex = deepIds.indexOf(deepLinkNode);
    if (deepIndex > -1) state.page = Math.floor(deepIndex / PAGE_SIZE);
  }
  var checkIco = '<svg class="status-ico small" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><circle cx="12" cy="12" r="9"/><path d="M8 12l3 3 5-6"/></svg>';
  var warnIco = '<svg class="status-ico small" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M12 3l9 18H3z"/><path d="M12 9v5"/><circle cx="12" cy="17" r=".9"/></svg>';
  var detail = {
    title: document.getElementById('deviceDetailTitle'), bed: document.getElementById('detailBed'),
    bed2: document.getElementById('detailBed2'), moist: document.getElementById('detailMoist'),
    temp: document.getElementById('detailTemp'), battery: document.getElementById('detailBattery'),
    signal: document.getElementById('detailSignal'), time: document.getElementById('detailTime'),
    cal: document.getElementById('detailCal'), quality: document.getElementById('detailQuality'),
    state: document.getElementById('detailState'), sync: document.getElementById('syncLast')
  };

  function fmt1(value) { return Number(value).toFixed(1); }
  function moistText(n) { return n.status === 'offline' || n.values.moist == null ? '—' : fmt1(n.values.moist) + '%'; }
  function tempText(n) { return n.status === 'offline' || n.values.temp == null ? '—' : fmt1(n.values.temp) + '°C'; }
  function readingMarkup(value, unit) { return esc(value).replace(unit, '<small>' + unit + '</small>'); }
  function timeValue(t) { var p = String(t).split(':'); return (+p[0] || 0) * 3600 + (+p[1] || 0) * 60 + (+p[2] || 0); }

  function filtered() {
    var q = state.q.trim().toLowerCase();
    var list = allNodes.filter(function (n) {
      if (state.status !== 'all' && n.quality === '未受信') return false;
      if (state.status === 'offline' && n.status !== 'offline') return false;
      if (state.status === 'online' && n.status === 'offline') return false;
      if (state.bed !== 'all' && n.block !== state.bed) return false;
      if (state.crop !== 'all' && n.cropLabel !== state.crop) return false;
      if (q && (n.id + ' ' + n.bed + ' ' + n.cropLabel).toLowerCase().indexOf(q) === -1) return false;
      return true;
    });
    if (state.sort === 'time') {
      list.sort(function (a, b) { return timeValue(b.time) - timeValue(a.time) || a.id.localeCompare(b.id); });
    } else if (state.sort === 'battery') {
      list.sort(function (a, b) { return (parseInt(b.battery, 10) || 0) - (parseInt(a.battery, 10) || 0) || a.id.localeCompare(b.id); });
    } else {
      list.sort(function (a, b) { return a.id.localeCompare(b.id); });
    }
    return list;
  }

  function cardMarkup(n) {
    var offline = n.status === 'offline';
    var moist = moistText(n);
    var temp = tempText(n);
    var stateMarkup = offline
      ? '<span class="device-state warn">' + warnIco + '通信停止</span>'
      : '<span class="device-state">' + checkIco + '正常</span>';
    if (n.quality === '未受信') stateMarkup = '<span class="device-state">受信待ち</span>';
    var readingClass = offline ? ' class="is-offline"' : '';
    var readMarkup = '<div><p>土壌水分</p><strong' + readingClass + '>' + readingMarkup(moist, '%') + '</strong></div>' +
      '<div><p>地温</p><strong' + readingClass + '>' + readingMarkup(temp, '°C') + '</strong></div>';
    return '<article class="device-card' + (offline ? ' is-offline' : '') + (n.id === selectedNode ? ' is-selected' : '') + '"' +
      ' data-node="' + esc(n.id) + '" data-bed="' + esc(n.bed) + '" data-crop="' + esc(n.cropLabel) + '"' +
      ' data-moist="' + esc(moist) + '" data-temp="' + esc(temp) + '"' +
      ' data-battery="' + esc(n.battery) + '" data-signal="' + esc(n.signal) + '" data-time="' + esc(n.time) + '"' +
      ' data-cal="' + esc(n.cal) + '" data-quality="' + esc(n.quality) + '" data-status="' + esc(n.status) + '"' +
      ' tabindex="0" role="button" aria-pressed="' + (n.id === selectedNode ? 'true' : 'false') + '">' +
      '<div class="device-top"><div><p class="device-name">' + esc(n.id) + '</p>' +
      '<p class="device-bed">' + esc(n.bed) + ' ・ ' + esc(n.cropLabel) + '</p></div>' + stateMarkup + '</div>' +
      '<div class="device-read' + (offline ? ' is-offline' : '') + '">' + readMarkup + '</div>' +
      '<div class="device-meta">' +
      '<div><p>電池</p><strong' + (offline ? ' class="warn"' : '') + '>' + esc(n.battery) + '</strong></div>' +
      '<div><p>電波</p><strong>' + esc(n.signal) + '</strong></div>' +
      '<div><p>最終受信</p><strong' + (offline ? ' class="warn"' : '') + '>' + esc(n.time) + '</strong></div>' +
      '<div><p>最終校正</p><strong>' + esc(n.cal) + '</strong></div>' +
      '</div></article>';
  }

  function selectCard(card) {
    if (!card) return;
    grid.querySelectorAll('.device-card').forEach(function (c) {
      c.classList.remove('is-selected');
      c.setAttribute('aria-pressed', 'false');
    });
    card.classList.add('is-selected');
    card.setAttribute('aria-pressed', 'true');
    selectedNode = card.getAttribute('data-node');
    var d = card.dataset;
    detail.title.textContent = d.node;
    detail.bed.textContent = d.bed + ' ・ ' + d.crop;
    detail.bed2.textContent = d.bed;
    detail.moist.innerHTML = readingMarkup(d.moist, '%');
    detail.temp.innerHTML = readingMarkup(d.temp, '°C');
    detail.battery.textContent = d.battery + (d.status === 'offline' ? '（最終）' : '');
    detail.signal.textContent = d.signal;
    detail.time.textContent = d.time;
    detail.cal.textContent = d.cal;
    detail.quality.textContent = d.quality;
    detail.sync.textContent = d.time;
    if (window.TANOKAMI_LIVE) {
      window.tanokamiNodeLinks(document.querySelector('.device-detail'), selectedNode);
      var node = allNodes.find(function (n) { return n.id === selectedNode; });
      document.querySelector('.device-sync .qchip').textContent = node.intervalMinutes ? node.intervalMinutes + '分間隔' : '—';
      document.querySelector('#detailAlert span').textContent = d.time === '—' ? 'まだ受信していません。' :
        '最終受信 ' + d.time + ' 以降、値が更新されていません。';
    }
    detail.state.classList.toggle('warn', d.status === 'offline');
    detail.state.innerHTML = d.quality === '未受信' ? '受信待ち' : (d.status === 'offline' ? warnIco + '通信停止' : checkIco + '正常');
    document.getElementById('detailAlert').classList.toggle('show', d.status === 'offline' && d.quality !== '未受信');
    if (d.status === 'offline') {
      detail.moist.classList.add('is-offline');
      detail.temp.classList.add('is-offline');
    } else {
      detail.moist.classList.remove('is-offline');
      detail.temp.classList.remove('is-offline');
    }
  }

  function render() {
    var list = filtered();
    var total = list.length;
    var pages = Math.max(1, Math.ceil(total / PAGE_SIZE));
    if (state.page > pages - 1) state.page = pages - 1;
    var start = state.page * PAGE_SIZE;
    var items = list.slice(start, start + PAGE_SIZE);
    grid.innerHTML = items.map(cardMarkup).join('');
    var waiting = allNodes.filter(function (n) { return n.quality === '未受信'; }).length;
    var online = allNodes.filter(function (n) { return n.quality !== '未受信' && n.status !== 'offline'; }).length;
    summaryEl.textContent = '正常 ' + online + ' ・ 通信停止 ' + (allNodes.length - online - waiting) +
      (waiting ? ' ・ 受信待ち ' + waiting : '');
    document.getElementById('deviceSummary').classList.toggle('warn', online !== allNodes.length);
    document.getElementById('deviceDescCount').textContent = allNodes.length;
    countEl.textContent = total ? (start + 1) + '–' + (start + items.length) + ' / 合計' + total + '台' : '0台';
    pageLabel.textContent = (state.page + 1) + ' / ' + pages;
    prevBtn.disabled = state.page === 0;
    nextBtn.disabled = state.page >= pages - 1;
    emptyEl.classList.toggle('show', total === 0);
    grid.hidden = total === 0;
    pagerEl.hidden = total === 0;
    document.querySelector('.device-side').hidden = !items.length;
    if (items.length) selectCard(grid.querySelector('.device-card.is-selected') || grid.querySelector('.device-card'));
  }

  grid.addEventListener('click', function (event) {
    var card = event.target.closest('.device-card');
    if (card) selectCard(card);
  });
  grid.addEventListener('keydown', function (event) {
    if (event.key !== 'Enter' && event.key !== ' ') return;
    var card = event.target.closest('.device-card');
    if (!card) return;
    event.preventDefault();
    selectCard(card);
  });

  document.querySelectorAll('[data-filter]').forEach(function (btn) {
    btn.addEventListener('click', function () {
      state.status = btn.getAttribute('data-filter');
      state.page = 0;
      document.querySelectorAll('[data-filter]').forEach(function (b) { b.classList.toggle('on', b === btn); });
      render();
    });
  });
  searchEl.addEventListener('input', function () { state.q = searchEl.value; state.page = 0; render(); });
  bedEl.addEventListener('change', function () { state.bed = bedEl.value; state.page = 0; render(); });
  cropEl.addEventListener('change', function () { state.crop = cropEl.value; state.page = 0; render(); });
  sortEl.addEventListener('change', function () { state.sort = sortEl.value; state.page = 0; render(); });
  prevBtn.addEventListener('click', function () { if (state.page > 0) { state.page -= 1; render(); } });
  nextBtn.addEventListener('click', function () { state.page += 1; render(); });

  var refresh = document.querySelector('[data-resync]');
  var action = document.querySelector('[data-action="resync"]');
  if (window.TANOKAMI_LIVE) {
    refresh.textContent = '一覧を更新';
    refresh.addEventListener('click', function () {
      var url = new URL(location.href);
      url.hash = '';
      if (!document.querySelector('.device-side').hidden) url.searchParams.set('node', selectedNode);
      else url.searchParams.delete('node');
      location.replace(url.href);
    });
    action.textContent = '時系列を見る';
    action.dataset.goto = document.querySelector('.nav [data-goto^="history"]').dataset.goto;
    action.addEventListener('click', function () { location.href = action.dataset.goto; });
    var warning = document.getElementById('detailAlert');
    warning.replaceChildren(warning.querySelector('strong'), document.createElement('span'), warning.querySelector('button'));
    document.querySelector('.device-sync .detail-note').textContent = '校正の履歴は「子機とセンサー」で確認できます。';
    document.querySelectorAll('.sync-list .detail-row:not(:first-child)').forEach(function (row) { row.hidden = true; });
  } else {
    refresh.addEventListener('click', function () { window.showToast('全子機に再同期を要求しました（デモ）'); });
    action.addEventListener('click', function () { window.showToast('再同期を要求しました（デモ）'); });
  }

  render();

  if (deepLinkNode) {
    var deepTarget = grid.querySelector('.device-card[data-node="' + deepLinkNode + '"]');
    if (deepTarget) {
      selectCard(deepTarget);
      var detailCard = document.querySelector('.device-detail');
      if (detailCard) {
        detailCard.setAttribute('tabindex', '-1');
        detailCard.classList.add('is-focus');
        window.setTimeout(function () { detailCard.classList.remove('is-focus'); }, 1800);
        if (window.matchMedia('(max-width: 1180px)').matches) {
          window.setTimeout(function () {
            detailCard.scrollIntoView({ behavior: 'smooth', block: 'start' });
            detailCard.focus({ preventScroll: true });
          }, 160);
        } else {
          detailCard.focus({ preventScroll: true });
        }
      }
    }
  }

  if (window.TANOKAMI_LIVE) {
    var liveData = window.TANOKAMI_DATA;
    var liveNodes = liveData.nodes || [];
    var liveToday = String(liveData.today || '');
    var liveTime = String(liveData.updated || '').split(' ')[1] || '';
    var liveTodayEl = document.querySelector('.today');
    if (liveTodayEl && /^\d{4}-\d{2}-\d{2}$/.test(liveToday)) {
      var liveParts = liveToday.split('-');
      var liveWeekday = '日月火水木金土'.charAt(new Date(liveToday + 'T00:00:00').getDay());
      var received = liveNodes.some(function (n) { return n.time && n.time !== '—' && n.quality !== '未受信'; });
      liveTodayEl.innerHTML = '<strong>' + Number(liveParts[1]) + '/' + Number(liveParts[2]) + ' ' + liveWeekday + '</strong><span>' +
        (received ? esc(liveTime.slice(0, 5)) + ' 時点' : '受信待ち') + '</span>';
    }
    var liveNavCount = document.querySelector('[data-alert-nav]');
    if (liveNavCount) {
      liveNavCount.hidden = true;
      fetch('api/v1/alerts', {cache: 'no-store'}).then(function (res) {
        if (!res.ok) throw new Error('alerts');
        return res.json();
      }).then(function (data) {
        var count = data.alerts.filter(function (a) { return a.state !== 'resolved'; }).length;
        liveNavCount.textContent = count;
        liveNavCount.hidden = !count;
      }).catch(function () { liveNavCount.hidden = true; });
    }
    var emptyCopy = emptyEl.querySelector('p');
    if (emptyCopy) emptyCopy.textContent = liveNodes.length
      ? '検索や絞り込みを変更してください。全' + liveNodes.length + '台が登録されています。'
      : '登録された子機はまだありません。';
    var liveFooterCopy = document.querySelector('.footer-left span:not(.demo-pill)');
    if (liveFooterCopy) liveFooterCopy.textContent = 'APIの最新値。履歴・しきい値アラートも実データ。';
    var liveFooterRight = document.querySelector('.footer-right');
    if (liveFooterRight) liveFooterRight.textContent = 'データ基準 ' + liveToday + ' ' + liveTime.slice(0, 5);
  }
})();
