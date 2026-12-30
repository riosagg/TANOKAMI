(function () {
  if (window.TANOKAMI_LOAD_FAILED) return;
  if (location.protocol !== 'file:' && !window.TANOKAMI_LIVE) return window.tanokamiReceiverError();
  var toast = window.showToast;
  // 実データ時は「サーバの未解決アラート総数」。表示カードは最大2枚に絞るため、
  // DOM のカード数では件数が合わない（他 N 件の分を数えられない）。
  var liveAlertTotal = null;
  var liveAlertMore = null;   // 「他 N 件」を出す要素（実データ時に用意する）
  function updateAlertCounts() {
    var unresolved = (window.TANOKAMI_LIVE && liveAlertTotal !== null)
      ? liveAlertTotal
      : document.querySelectorAll('.alert-card:not(.is-resolved)').length;
    document.querySelectorAll('[data-alert-count]').forEach(function (el) { el.textContent = unresolved; });
    var headerCount = document.getElementById('alertsHeaderCount');
    if (headerCount) headerCount.hidden = unresolved === 0;
    var navCount = document.querySelector('[data-alert-nav]');
    if (navCount) {
      navCount.textContent = unresolved;
      navCount.style.display = unresolved ? 'inline-flex' : 'none';
    }
    var alertCount = document.getElementById('alertsCount');
    var alertText = document.getElementById('alertsCountText');
    var systemAlert = document.getElementById('systemAlertValue');
    var heroAlert = document.getElementById('heroAlertStatus');
    var heroAlertText = document.getElementById('heroAlertText');
    if (alertCount) alertCount.classList.toggle('is-clear', unresolved === 0);
    if (alertText) alertText.textContent = unresolved ? '要対応' : '異常なし';
    if (systemAlert) systemAlert.classList.toggle('is-clear', unresolved === 0);
    if (heroAlert) heroAlert.classList.toggle('is-clear', unresolved === 0);
    if (heroAlertText) heroAlertText.textContent = unresolved ? '要対応 ' + unresolved + '件' : '異常なし';
  }

  if (!window.TANOKAMI_LIVE) document.querySelectorAll('.alert-card').forEach(function (card) {
    var confirm = card.querySelector('[data-action="confirm"]');
    var hold = card.querySelector('[data-action="hold"]');
    confirm.addEventListener('click', function () {
      card.classList.add('is-resolved');
      card.classList.remove('is-held');
      confirm.textContent = '確認済み';
      confirm.disabled = true;
      confirm.setAttribute('aria-label', '確認済み');
      hold.hidden = true;
      updateAlertCounts();
      toast('アラートを確認済みにしました。');
    });
    hold.addEventListener('click', function () {
      if (card.classList.contains('is-resolved')) return;
      var held = card.classList.toggle('is-held');
      hold.setAttribute('aria-pressed', held ? 'true' : 'false');
      toast(held ? 'アラートを対応中にしました。' : '対応中の保留を解除しました。');
    });
  });

  var DATA = window.TANOKAMI_DATA;
  var allNodes = DATA.nodes;
  var metrics = window.TanokamiDashboardMetrics(DATA, !!window.TANOKAMI_LIVE);
  var selectedId, onNodeChange;
  function selectedNode() {
    return allNodes.find(function (n) { return n.id === selectedId; }) || allNodes[0] || null;
  }
  var mapBeds = document.getElementById('mapBeds');
  var mapPhotoLayer = document.getElementById('mapPhoto');
  var mapNodesLayer = document.getElementById('mapNodes');
  var mapSvg = document.querySelector('.map-svg');
  var MAP_BLOCKS = ['A', 'B', 'C', 'D', 'E', 'F'];
  var MAP_PX0 = 7, MAP_PY0 = 5, MAP_PW = 399, MAP_PH = 150;
  var MAP_STORE_KEY = 'tanokami.mapLayout.v2';
  var MAP_LEGACY_KEY = 'tanokami.mapLayout.v1';
  function readMapLayout() {
    var saved = window.TanokamiMapStore.loadLayout();
    var isSample = false;
    if ((!saved || typeof saved !== 'object') && window.TANOKAMI_MAP_SAMPLE) {
      saved = window.TANOKAMI_MAP_SAMPLE;
      isSample = true;
    }
    if (!saved || typeof saved !== 'object') return null;
    var rows = Math.min(6, Math.max(1, parseInt(saved.rows, 10) || 3));
    var cols = Math.min(8, Math.max(1, parseInt(saved.cols, 10) || 4));
    var positions = {};
    if (saved.positions && typeof saved.positions === 'object') {
      Object.keys(saved.positions).forEach(function (id) {
        var p = saved.positions[id];
        var px = parseFloat(p && p.x), py = parseFloat(p && p.y);
        if (!isFinite(px) || !isFinite(py)) return;
        positions[id] = { x: Math.min(96, Math.max(4, px)), y: Math.min(94, Math.max(6, py)) };
      });
    }
    return {
      v: saved.v || 1,
      imageId: typeof saved.imageId === 'string' ? saved.imageId : null,
      rows: rows,
      cols: cols,
      positions: positions,
      isSample: isSample
    };
  }
  var mapLayout = readMapLayout();
  var mapRows = mapLayout ? mapLayout.rows : 3;
  var mapCols = mapLayout ? mapLayout.cols : 4;
  var axisMarkup = '';
  for (var ri = 0; ri < mapRows; ri++) {
    var axisY = MAP_PY0 + (ri + 0.5) / mapRows * MAP_PH + 3;
    axisMarkup += '<text class="map-axis" x="16" y="' + axisY.toFixed(1) + '" text-anchor="middle">' + (MAP_BLOCKS[ri] || (ri + 1)) + '</text>';
  }
  for (var ci = 0; ci < mapCols; ci++) {
    var axisX = MAP_PX0 + (ci + 0.5) / mapCols * MAP_PW;
    axisMarkup += '<text class="map-axis" x="' + axisX.toFixed(1) + '" y="17" text-anchor="middle">' + (ci + 1) + '</text>';
  }
  var bedPad = 4, bedGap = 5;
  var bedW = (MAP_PW - bedPad * 2 - bedGap * (mapCols - 1)) / mapCols;
  var bedH = (MAP_PH - bedPad * 2 - bedGap * (mapRows - 1)) / mapRows;
  var bedMarkup = '';
  for (var br = 0; br < mapRows; br++) {
    for (var bc = 0; bc < mapCols; bc++) {
      var bx = MAP_PX0 + bedPad + bc * (bedW + bedGap);
      var by = MAP_PY0 + bedPad + br * (bedH + bedGap);
      bedMarkup += '<rect class="bed" x="' + bx.toFixed(1) + '" y="' + by.toFixed(1) + '" width="' + bedW.toFixed(1) + '" height="' + bedH.toFixed(1) + '" rx="9"/>';
    }
  }
  mapBeds.innerHTML = bedMarkup + axisMarkup;
  window.addEventListener('storage', function (e) {
    if (e.key === MAP_STORE_KEY || e.key === MAP_LEGACY_KEY) window.location.reload();
  });
  window.addEventListener('pageshow', function (e) { if (e.persisted) window.location.reload(); });
  var mapNoteEl = document.querySelector('.map-note');
  if (mapNoteEl && mapLayout) {
    mapNoteEl.textContent = mapLayout.isSample
      ? 'サンプル農場の画像に配置。番号は子機No。ダブルクリックで子機詳細。'
      : mapLayout.imageId
        ? '背景画像に配置。番号は子機No。ダブルクリックで子機詳細。'
        : '設定した配置を表示。番号は子機No。ダブルクリックで子機詳細。';
  }
  function defaultMapPos(n) {
    var bedNum = parseInt(String(n.bed).split('-')[1], 10);
    if (!isFinite(bedNum)) bedNum = 1;
    var col = Math.min(mapCols - 1, Math.max(0, bedNum - 1));
    var row = MAP_BLOCKS.indexOf(n.block);
    if (row < 0) row = Math.max(0, String(n.block || 'A').charCodeAt(0) - 65);
    row = Math.min(mapRows - 1, row);
    return { x: (col + 0.5) / mapCols * 100, y: (row + 0.5) / mapRows * 100 };
  }
  var mapPositions = Object.create(null);
  var mapPhoto;
  function applyMapPhoto(photo) {
    mapPhoto = photo;
    var rect = window.TanokamiMapStore.containRect(MAP_PW, MAP_PH, photo.width, photo.height);
    var ix = MAP_PX0 + rect.x;
    var iy = MAP_PY0 + rect.y;
    var iw = rect.w;
    var ih = rect.h;
    mapPhotoLayer.innerHTML =
      '<defs><filter id="mapPhotoBlur" x="-15%" y="-15%" width="130%" height="130%"><feGaussianBlur stdDeviation="9"/></filter>' +
      '<clipPath id="mapPhotoClip"><rect x="' + MAP_PX0 + '" y="' + MAP_PY0 + '" width="' + MAP_PW + '" height="' + MAP_PH + '" rx="14"/></clipPath></defs>' +
      '<g clip-path="url(#mapPhotoClip)">' +
      '<image href="' + photo.src + '" x="' + MAP_PX0 + '" y="' + MAP_PY0 + '" width="' + MAP_PW + '" height="' + MAP_PH + '" preserveAspectRatio="xMidYMid slice" filter="url(#mapPhotoBlur)" opacity=".5"/>' +
      '<image class="map-photo" href="' + photo.src + '" x="' + ix.toFixed(1) + '" y="' + iy.toFixed(1) + '" width="' + iw.toFixed(1) + '" height="' + ih.toFixed(1) + '" preserveAspectRatio="none"/>' +
      '<rect class="map-photo-tint" x="' + MAP_PX0 + '" y="' + MAP_PY0 + '" width="' + MAP_PW + '" height="' + MAP_PH + '" rx="14"/>' +
      '<rect x="' + MAP_PX0 + '" y="' + MAP_PY0 + '" width="' + MAP_PW + '" height="' + MAP_PH + '" rx="14" fill="none" stroke="var(--map-line)"/>' +
      '</g>';
    mapBeds.style.display = 'none';
    mapSvg.classList.add('has-photo');
    mapNodesLayer.querySelectorAll('.map-node').forEach(function (g) {
      var id = g.getAttribute('data-node');
      var pos = mapPositions[id];
      if (!pos) return;
      var x = ix + pos.x / 100 * iw;
      var y = iy + pos.y / 100 * ih;
      var hit = g.querySelector('.node-hit');
      var halo = g.querySelector('.halo');
      var dot = g.querySelector('.node-dot');
      var label = g.querySelector('.node-index');
      if (hit) { hit.setAttribute('cx', x); hit.setAttribute('cy', y); }
      if (halo) { halo.setAttribute('cx', x); halo.setAttribute('cy', y); }
      if (dot) { dot.setAttribute('cx', x); dot.setAttribute('cy', y); }
      if (label) { label.setAttribute('x', x); label.setAttribute('y', y + 2.8); }
    });
    if (mapNoteEl) mapNoteEl.textContent = (photo.id === 'farm-map-demo' || (mapLayout && mapLayout.isSample))
      ? 'サンプル農場の画像に配置。番号は子機No。ダブルクリックで子機詳細。'
      : '背景画像に配置。番号は子機No。ダブルクリックで子機詳細。';
  }

  if (mapLayout && mapLayout.imageId) {
    window.TanokamiMapStore.getPhoto(mapLayout.imageId).then(function (photo) {
      if (photo) applyMapPhoto(photo);
      else if (mapNoteEl) mapNoteEl.textContent = '背景画像が見つかりません。ベッド表示に戻しました。';
    }).catch(function () {
      if (mapNoteEl) mapNoteEl.textContent = '背景画像を読み込めません。ベッド表示に戻しました。';
    });
  }

  function setText(id, value) { var el = document.getElementById(id); if (el) el.textContent = value; }
  var onlineNodes, offlineNodes, avgMoist;
  function renderSummary() {
    onlineNodes = allNodes.filter(function (n) { return n.status !== 'offline'; });
    offlineNodes = allNodes.filter(function (n) { return n.status === 'offline'; });
    var moistVals = onlineNodes.map(function (n) { return n.values.moist; }).filter(function (v) { return typeof v === 'number'; });
    avgMoist = moistVals.length ? moistVals.reduce(function (a, b) { return a + b; }, 0) / moistVals.length : null;
    var tempVals = onlineNodes.map(function (n) { return n.values.temp; }).filter(function (v) { return typeof v === 'number'; });
    var avgTemp = tempVals.length ? tempVals.reduce(function (a, b) { return a + b; }, 0) / tempVals.length : null;
    setText('heroOnline', onlineNodes.length);
    setText('heroTotal', allNodes.length);
    setText('sysOnline', onlineNodes.length);
    setText('sysTotal', allNodes.length);
    setText('heroAvg', avgMoist === null ? '—' : avgMoist.toFixed(1));
    setText('heroAvgCount', moistVals.length);
    if (window.TANOKAMI_I18N.en) {
      setText('heroTotalUnit', allNodes.length === 1 ? 'node' : 'nodes');
      setText('heroAvgUnit', moistVals.length === 1 ? 'node' : 'nodes');
    }
    setText('heroTemp', avgTemp === null ? '—' : avgTemp.toFixed(1));
    setText('mapCount', allNodes.length);
    if (window.TANOKAMI_I18N.en) setText('mapMetric', (allNodes.length === 1 ? ' location' : ' locations') + ' · Soil moisture');
    setText('heroLabel', '正常 ' + onlineNodes.length + '地点 ・ 土壌水分は目安内 ・ ' + (offlineNodes[0] ? offlineNodes[0].id + ' は通信停止' : '通信は正常'));
  }
  renderSummary();

  var mapNodes;
  var mapSelectedName = document.getElementById('mapSelectedName');
  var mapInfo = document.getElementById('mapInfo');
  var mapDetailNode = document.getElementById('mapDetailNode');
  var mapDetailValue = document.getElementById('mapDetailValue');
  var mapDetailTime = document.getElementById('mapDetailTime');
  var mapDetailState = document.getElementById('mapDetailState');
  // The compact list never overwrites a saved field photo or layout.
  var mapCard = mapSvg.closest('.map');
  var tiles = document.createElement('div');
  tiles.className = 'map-tiles';
  var viewSwitch = document.createElement('button');
  viewSwitch.type = 'button';
  viewSwitch.className = 'alerts-link';
  var useTiles = !mapLayout || mapLayout.isSample;
  var tilePage = 0;
  var pager = document.createElement('div');
  pager.className = 'map-pager';
  function mapMode() {
    viewSwitch.textContent = useTiles ? '配置図を見る' : '一覧を見る';
    tiles.hidden = !useTiles;
    mapSvg.toggleAttribute('hidden', useTiles);
    mapCard.classList.toggle('tile-mode',useTiles);
    pager.hidden = !useTiles || mapNodes.length <= 12;
  }
  function renderTiles() {
    tiles.replaceChildren();
    pager.replaceChildren();
    var pages = Math.max(1, Math.ceil(mapNodes.length / 12));
    tilePage = Math.min(tilePage, pages - 1);
    var group = Array.from(mapNodes).slice(tilePage * 12, tilePage * 12 + 12);
    tiles.style.setProperty('--map-columns', Math.min(4,Math.max(group.length,1)));
    group.forEach(function (pin) {
      var tile = document.createElement('button');
      tile.type = 'button';
      var label = document.createElement('span');
      label.textContent = group.length <= 3 ? pin.dataset.node : pin.dataset.node.replace(/^node-/, '');
      var value = document.createElement('b');
      value.textContent = !pin.dataset.time || pin.dataset.time === '—' ? '未受信' :
        pin.dataset.status === 'offline' ? '停止' : pin.dataset.value;
      tile.append(label, value);
      tile.dataset.node = pin.dataset.node;
      tile.title = pin.dataset.node + ' ・ ' + pin.dataset.bed + ' ・ ' + value.textContent;
      tile.setAttribute('aria-label',tile.title);
      tile.setAttribute('aria-pressed',String(pin.dataset.node === selectedId));
      tile.classList.toggle('offline',pin.dataset.status === 'offline');
      tile.onclick = function () { selectNode(pin); };
      tile.ondblclick = function () { openNodeDetail(pin.dataset.node); };
      tiles.append(tile);
    });
    if (pages > 1) {
      function turn(text, delta) {
        var b = document.createElement('button');
        b.type = 'button';
        b.className = 'alerts-link';
        b.textContent = text;
        b.disabled = tilePage + delta < 0 || tilePage + delta >= pages;
        b.onclick = function () {
          tilePage += delta;
          renderTiles();
          tiles.firstElementChild.focus();
        };
        return b;
      }
      pager.append(turn('前へ',-1), (tilePage+1)+' / '+pages, turn('次へ',1));
    }
    viewSwitch.hidden = !mapNodes.length;
    mapMode();
    if (overview) overview.tiles();
  }
  viewSwitch.onclick = function () {
    useTiles = !useTiles;
    tilePage = Math.max(0,Math.floor(allNodes.findIndex(function (n) { return n.id === selectedId; }) / 12));
    renderTiles();
  };
  mapCard.querySelector('.card-head').append(viewSwitch);
  mapSvg.after(tiles,pager);
  function selectNode(node, initial) {
    mapNodes.forEach(function (n) {
      n.classList.remove('is-selected');
      n.setAttribute('aria-pressed', 'false');
    });
    node.classList.add('is-selected');
    node.setAttribute('aria-pressed', 'true');
    var id = node.getAttribute('data-node');
    var value = node.getAttribute('data-value');
    var time = node.getAttribute('data-time');
    var bed = node.getAttribute('data-bed');
    var offline = node.getAttribute('data-status') === 'offline';
    var changed = selectedId !== id;
    selectedId = id;
    Array.from(tiles.children).forEach(function (tile,i) {
      tile.setAttribute('aria-pressed',String(mapNodes[tilePage * 12 + i] === node));
    });

    mapSelectedName.textContent = '選択中 ' + id;
    mapInfo.innerHTML = '<b>選択中 ' + esc(id) + '</b> ・ ' + esc(bed) + ' ・ ' + esc(value) + ' ・ 最終受信 ' + esc(time);
    if (!initial && changed && onNodeChange) onNodeChange();
    mapDetailNode.textContent = id;
    mapDetailValue.textContent = value;
    mapDetailValue.classList.toggle('is-offline', offline);
    mapDetailTime.textContent = time;
    mapDetailState.textContent = !time || time === '—' ? '未受信' : (offline ? '通信停止' : '正常');
    mapDetailState.classList.toggle('is-offline', offline);
  }
  function openNodeDetail(id) {
    if (!id) return;
    window.location.href = document.getElementById('devicesNav').dataset.goto + '?node=' + encodeURIComponent(id);
  }
  function bindMapNode(node) {
    var lastTapAt = 0;
    var lastEnterAt = 0;
    var tapX = 0;
    var tapY = 0;
    node.addEventListener('click', function () { selectNode(node); });
    node.addEventListener('dblclick', function (event) {
      event.preventDefault();
      openNodeDetail(node.getAttribute('data-node'));
    });
    node.addEventListener('pointerdown', function (event) {
      if (event.pointerType === 'mouse') return;
      tapX = event.clientX;
      tapY = event.clientY;
    });
    node.addEventListener('pointerup', function (event) {
      if (event.pointerType === 'mouse') return;
      if (Math.abs(event.clientX - tapX) > 12 || Math.abs(event.clientY - tapY) > 12) {
        lastTapAt = 0;
        return;
      }
      var now = Date.now();
      if (now - lastTapAt < 380) {
        lastTapAt = 0;
        openNodeDetail(node.getAttribute('data-node'));
      } else {
        lastTapAt = now;
      }
    });
    node.addEventListener('keydown', function (event) {
      if (event.key === 'Enter' || event.key === ' ') {
        event.preventDefault();
        if (event.key === 'Enter') {
          var now = Date.now();
          if (now - lastEnterAt < 500) {
            lastEnterAt = 0;
            openNodeDetail(node.getAttribute('data-node'));
            return;
          }
          lastEnterAt = now;
        }
        selectNode(node);
      }
    });
  }
  function renderMapNodes() {
    var selected = mapNodesLayer.querySelector('.is-selected');
    var active = document.activeElement;
    mapPositions = Object.create(null);
    mapNodesLayer.innerHTML = allNodes.map(function (n) {
      var pos = (mapLayout && mapLayout.positions[n.id]) || defaultMapPos(n);
      mapPositions[n.id] = pos;
      var x = MAP_PX0 + pos.x / 100 * MAP_PW;
      var y = MAP_PY0 + pos.y / 100 * MAP_PH;
      var offline = n.status === 'offline';
      var value = offline || n.values.moist == null ? '—' : Number(n.values.moist).toFixed(1) + '%';
      var num = n.id.replace('node-', '');
      return '<g class="map-node' + (offline ? ' is-offline' : '') + '" data-node="' + esc(n.id) + '" data-bed="' + esc(n.bed) + '" data-value="' + esc(value) + '"' +
        ' data-time="' + esc(n.time) + '" data-status="' + esc(n.status) + '" tabindex="0" role="button" title="ダブルクリックで子機の詳細"' +
        ' aria-label="' + esc(n.id) + ' ' + esc(n.bed) + ' ' + esc(offline ? '通信停止 最終受信' + n.time : value) + '。ダブルクリックかEnterキー2回で子機の詳細を開く">' +
        '<circle class="node-hit" cx="' + x + '" cy="' + y + '" r="23"/>' +
        '<circle class="halo" cx="' + x + '" cy="' + y + '" r="14" fill="' + (offline ? 'var(--amber)' : 'var(--sage)') + '" fill-opacity=".16"/>' +
        '<circle class="node-dot" cx="' + x + '" cy="' + y + '" r="8.5" stroke-width="1.5"/>' +
        '<text class="node-index" x="' + x + '" y="' + (y + 2.8) + '" text-anchor="middle">' + esc(num) + '</text>' +
        '</g>';
    }).join('');
    mapNodes = mapNodesLayer.querySelectorAll('.map-node');
    mapNodes.forEach(bindMapNode);
    if (mapPhoto) applyMapPhoto(mapPhoto);
    var current = selected && Array.from(mapNodes).find(function (n) { return n.dataset.node === selected.dataset.node; });
    var initialNode = current || mapNodes[0];
    mapSelectedName.closest('.map-now').hidden = !initialNode;
    if (initialNode) selectNode(initialNode, true);
    else {
      mapInfo.textContent = '登録された子機はまだありません。';
      mapDetailNode.textContent = mapDetailValue.textContent = mapDetailTime.textContent = '—';
      mapDetailState.textContent = '受信待ち';
    }
    var focusedTile = Array.from(tiles.children).indexOf(active);
    renderTiles();
    if (focusedTile >= 0) tiles.children[focusedTile]?.focus({preventScroll:true});
    if (active && active.classList.contains('map-node')) {
      var focused = Array.from(mapNodes).find(function (n) { return n.dataset.node === active.dataset.node; });
      if (focused) focused.focus({preventScroll: true});
    }
  }
  renderMapNodes();

  // ---- 実データ（TANOKAMI_LIVE）で使うヘルパー ----
  function livePad2(n) { return (n < 10 ? '0' : '') + n; }
  function liveTsParts(ts) {
    var m = /^(\d{4})-(\d{2})-(\d{2})[T ](\d{2}):(\d{2})/.exec(String(ts || ''));
    return m ? { mo: +m[2], d: +m[3], h: +m[4], mi: +m[5] } : null;
  }
  function liveDateText(ts) {
    var p = liveTsParts(ts);
    return p ? p.mo + '/' + p.d + ' ' + livePad2(p.h) + ':' + livePad2(p.mi) : '—';
  }
  // アラートは**サーバの判定**をそのまま使う。
  // 「一度も受信していない子機」を通信停止として扱わないため（サーバ側は comm_stop を出さない）。
  // 表示は最大2枚に絞り、残りはヘッダのリンクで件数を示す（レイアウト崩れ防止）。
  var ALERT_CARDS_MAX = 2;
  function renderLiveAlerts(alerts, protoWarn, protoInfo) {
    var alertList = document.querySelector('.alert-list');
    if (!alertList) return;
    alertList.innerHTML = '';
    liveAlertTotal = alerts.length;
    document.getElementById('alertsCount').hidden = false;
    document.getElementById('alertsTitle').textContent = 'アラート';

    if (!alerts.length) {
      alertList.innerHTML = '<div class="alert-empty"><strong>未対応のアラートはありません</strong></div>';
      liveAlertMore.textContent = '';
      updateAlertCounts();
      overview.compare();
      return;
    }

    var nodesById = {};
    allNodes.forEach(function (n) { nodesById['soil-' + n.id] = n; nodesById[n.id] = n; });
    var shown = alerts.slice(0, ALERT_CARDS_MAX);
    shown.forEach(function (a) {
      var isWarn = a.severity === '注意';
      var proto = isWarn ? protoWarn : protoInfo;
      if (!proto) return;
      var card = proto.cloneNode(true);
      card.hidden = false;
      card.classList.remove('is-resolved', 'is-held');
      card.classList.toggle('is-held', a.state === 'holding');
      card.classList.toggle('attention-card', isWarn);
      card.classList.toggle('info', !isWarn);
      card.setAttribute('data-alert-id', a.id);

      var node = nodesById[a.device_id];
      var label = node ? node.id : String(a.display_id || a.device_id || '').replace(/^soil-/, '');
      var chip = card.querySelector('.alert-chip');
      var title = card.querySelector('.alert-title');
      var detail = card.querySelector('.alert-detail');
      var timestamp = card.querySelector('.alert-time');
      var resolvedChip = card.querySelector('.alert-chip.resolved');
      var confirm = card.querySelector('[data-action="confirm"]');
      var hold = card.querySelector('[data-action="hold"]');

      if (chip) chip.textContent = isWarn ? '注意' : '情報';
      if (title) {
        title.textContent = label + ' ' + window.TANOKAMI_I18N.t(a.title || '');
        title.title = [title.textContent, a.detail].filter(Boolean).join('　');
      }
      if (a.detail && title) {
        var hint = document.createElement('span');
        hint.className = 'alert-fact';
        hint.textContent = a.detail;
        title.appendChild(hint);
      }
      if (detail) detail.textContent = a.detail || '内容を確認してください。';
      if (timestamp) timestamp.textContent = liveDateText(a.detected_at);
      if (resolvedChip) resolvedChip.hidden = true;
      if (confirm) {
        confirm.textContent = '確認済みにする';
        confirm.disabled = false;
        confirm.setAttribute('aria-label', label + 'のアラートを確認済みにする');
      }
      if (hold) {
        hold.hidden = false;
        hold.setAttribute('aria-pressed', String(a.state === 'holding'));
        hold.setAttribute('aria-label', label + 'のアラートを一時的に保留して対応中にする');
      }
      alertList.appendChild(card);
      card.addEventListener('click', function (event) {
        var button = event.target.closest('button[data-action]');
        if (!button || button.disabled) return;
        var state = button.dataset.action === 'confirm' ? 'resolved' : (a.state === 'holding' ? 'unconfirmed' : 'holding');
        var buttons = alertList.querySelectorAll('button[data-action]');
        buttons.forEach(function (el) { el.disabled = true; });
        window.tanokamiSetAlertState(a.id, state).then(function () {
          a.state = state;
          renderLiveAlerts(alerts.filter(function (item) { return item.state !== 'resolved'; }), protoWarn, protoInfo);
          toast('アラートを更新しました。');
        }).catch(function (err) {
          buttons.forEach(function (el) { el.disabled = false; });
          toast('アラートの更新に失敗しました: ' + err.message);
        });
      });
    });
    alertList.style.gridTemplateColumns = shown.length === 1 ? '1fr' : '';

    var rest = alerts.length - shown.length;
    liveAlertMore.textContent = rest > 0 ? '他 ' + rest + ' 件' : '';
    updateAlertCounts();
  }

  // ---- 環境の推移（/api/v1/history の実データで描く）----
  var TREND = { x0: 38, x1: 396, y0: 8, y1: 92 };
  function trendNums(values) {
    return values.filter(function (v) { return v !== null && v !== undefined && isFinite(v); });
  }
  function trendScale(values, fallbackSpan) {
    var nums = trendNums(values);
    if (!nums.length) return null;
    var lo = Math.min.apply(null, nums);
    var hi = Math.max.apply(null, nums);
    var span = hi - lo;
    var pad = span > 0 ? span * 0.18 : fallbackSpan;
    return { lo: lo - pad, hi: hi + pad };
  }
  function trendRuns(values) {
    var runs = [], run = [];
    values.forEach(function (v, i) {
      if (v !== null && v !== undefined && isFinite(v)) {
        run.push({ i: i, v: v });
      } else if (run.length) {
        runs.push(run);
        run = [];
      }
    });
    if (run.length) runs.push(run);
    return runs;
  }
  function renderMiniTrend(container, values, tsList, opts) {
    var svg = container && container.querySelector('svg');
    if (!svg || !values.length) return;
    var scale = trendScale(values, opts.fallbackSpan);
    if (!scale) return;
    var yOf = function (v) {
      return TREND.y1 - (v - scale.lo) / (scale.hi - scale.lo) * (TREND.y1 - TREND.y0);
    };
    var xOf = function (i) {
      return values.length === 1
        ? (TREND.x0 + TREND.x1) / 2
        : TREND.x0 + (TREND.x1 - TREND.x0) * i / (values.length - 1);
    };
    var out = [];
    var ticks = [scale.hi, (scale.hi + scale.lo) / 2, scale.lo];

    // 目安帯（土壌水分のみ）。domain に収まるときだけ描く
    if (opts.band) {
      var bandTop = opts.band[1], bandBottom = opts.band[0];
      if (bandTop >= scale.lo && bandBottom <= scale.hi) {
        var by1 = yOf(Math.min(scale.hi, bandTop)), by2 = yOf(Math.max(scale.lo, bandBottom));
        out.push('<rect x="' + TREND.x0 + '" y="' + by1.toFixed(1) + '" width="' + (TREND.x1 - TREND.x0) +
          '" height="' + Math.abs(by2 - by1).toFixed(1) +
          '" fill="var(--sage)" fill-opacity=".10" stroke="var(--sage)" stroke-opacity=".26" stroke-dasharray="3 3"/>');
      }
    }

    out.push('<g stroke="var(--chart-grid)" stroke-width="1">');
    ticks.forEach(function (t) {
      var y = yOf(t).toFixed(1);
      out.push('<line x1="' + TREND.x0 + '" y1="' + y + '" x2="' + TREND.x1 + '" y2="' + y + '"/>');
    });
    out.push('</g>');

    if (opts.band) opts.band.forEach(function (limit) {
      if (limit < scale.lo || limit > scale.hi) return;
      var y = yOf(limit).toFixed(1);
      out.push('<line x1="' + TREND.x0 + '" x2="' + TREND.x1 + '" y1="' + y + '" y2="' + y + '" stroke="var(--amber)" stroke-dasharray="5 4"/>');
    });
    out.push('<g font-family="Segoe UI, sans-serif" font-size="10" fill="var(--chart-text)">');
    ticks.forEach(function (t) {
      out.push('<text x="30" y="' + (yOf(t) + 4).toFixed(1) + '" text-anchor="end">' +
        t.toFixed(opts.decimals) + '</text>');
    });
    if (tsList && tsList.length) {
      var marks = [
        { i: 0, anchor: 'start' },
        { i: Math.floor((tsList.length - 1) / 2), anchor: 'middle' },
        { i: tsList.length - 1, anchor: 'end' }
      ];
      marks.forEach(function (mark) {
        out.push('<text x="' + xOf(mark.i).toFixed(1) + '" y="122" text-anchor="' + mark.anchor + '">' +
          TrendView.tick(tsList, mark.i) + '</text>');
      });
    }
    out.push('</g>');

    var runs = trendRuns(values);
    var linePaths = [];
    runs.forEach(function (run) {
      var d = run.map(function (pt, k) {
        return (k === 0 ? 'M ' : 'L ') + xOf(pt.i).toFixed(1) + ',' + yOf(pt.v).toFixed(1);
      }).join(' ');
      linePaths.push(d);
    });

    // 面（1本につながっているときだけ）
    if (opts.gradient && runs.length === 1 && runs[0].length > 1) {
      var areaD = linePaths[0] + ' L ' + xOf(runs[0][runs[0].length - 1].i).toFixed(1) + ',' + TREND.y1 +
        ' L ' + xOf(runs[0][0].i).toFixed(1) + ',' + TREND.y1 + ' Z';
      out.push('<defs><linearGradient id="' + opts.gradient + '" x1="0" y1="0" x2="0" y2="1">' +
        '<stop offset="0" stop-color="' + opts.color + '" stop-opacity=".16"/>' +
        '<stop offset="1" stop-color="' + opts.color + '" stop-opacity=".01"/>' +
        '</linearGradient></defs>');
      out.push('<path d="' + areaD + '" fill="url(#' + opts.gradient + ')"/>');
    }
    linePaths.forEach(function (d) {
      out.push('<path d="' + d + '" fill="none" stroke="' + opts.color + '" stroke-width="' +
        opts.strokeWidth + '" stroke-linecap="round" stroke-linejoin="round"/>');
    });

    // 最新点のマーカー
    var lastRun = runs[runs.length - 1];
    if (lastRun && lastRun.length) {
      var lastPt = lastRun[lastRun.length - 1];
      var cx = xOf(lastPt.i), cy = yOf(lastPt.v);
      if (opts.marker === 'circle') {
        out.push('<circle cx="' + cx.toFixed(1) + '" cy="' + cy.toFixed(1) + '" r="4.5" fill="' +
          opts.color + '" stroke="var(--halo)" stroke-width="2.5"/>');
      } else {
        out.push('<rect x="' + (cx - 3.8).toFixed(1) + '" y="' + (cy - 3.8).toFixed(1) +
          '" width="7.6" height="7.6" transform="rotate(45 ' + cx.toFixed(1) + ' ' + cy.toFixed(1) +
          ')" fill="' + opts.color + '" stroke="var(--halo)" stroke-width="2"/>');
      }
    }

    svg.innerHTML = out.join('');
    svg.setAttribute('aria-label', opts.ariaLabel);
    TrendView.readout(svg, tsList, TREND.x0, TREND.x1, TREND.y0, TREND.y1, function (i) {
      return values[i] == null ? '—' : values[i].toFixed(opts.decimals) + opts.unit;
    });
  }
  function trendDelta(values, times, unit) {
    var first = values.findIndex(Number.isFinite);
    var last = values.length - 1;
    while (last > first && !Number.isFinite(values[last])) last--;
    if (first < 0 || last <= first) return '—';
    var minutes = Math.round((Date.parse(times[last]) - Date.parse(times[first])) / 60000);
    if (!(minutes > 0)) return '—';
    var span = (minutes >= 1440 ? Math.floor(minutes / 1440) + '日' : '') +
      (minutes % 1440 >= 60 ? Math.floor(minutes % 1440 / 60) + '時間' : '') +
      (minutes % 60 ? (minutes % 60) + '分' : '');
    var diff = values[last] - values[first];
    var change = Math.abs(diff) < 0.05 ? '±0.0' : (diff > 0 ? '+' : '−') + Math.abs(diff).toFixed(1);
    if (window.TANOKAMI_I18N.en) return change + ' ' + unit + ' over ' + window.TANOKAMI_I18N.t(span.replace(/(日|時間)(?=\d)/g,'$1 '));
    return span + 'で ' + change + ' ' + unit;
  }
  // 履歴が無いときは参考波形（デモの線）を消す。実データと誤認させない。
  function clearMiniTrend(container, message) {
    if (!container) return;
    var svg = container.querySelector('svg');
    if (svg) {
      TrendView.clear(svg);
      svg.innerHTML = '';
      svg.setAttribute('aria-label', message);
    }
    var delta = container.querySelector('.mini-delta');
    if (delta) delta.textContent = '—';
  }

  if (window.TANOKAMI_LIVE) {
    // 原型カードは消す前に確保しておく。
    var alertListEl = document.querySelector('.alert-list');
    var protoWarn = alertListEl && alertListEl.querySelector('.alert-card.attention-card');
    var protoInfo = alertListEl && alertListEl.querySelector('.alert-card.info');
    // 保存処理や通信基盤の稼働判定は取得していない。
    document.querySelector('.system').hidden = true;
    function clearAlertStatus() {
      document.querySelector('[data-alert-nav]').style.display = 'none';
      document.getElementById('alertsCount').hidden = true;
      var heroAlertText = document.getElementById('heroAlertText');
      if (heroAlertText) heroAlertText.textContent = '—';
      if (liveAlertMore) liveAlertMore.textContent = '';
    }
    clearAlertStatus();
    alertListEl.replaceChildren();
    if (!liveAlertMore) {
      liveAlertMore = document.createElement('span');
      liveAlertMore.setAttribute('data-alert-more', '');
      liveAlertMore.className = 'alert-more';
      var alertsHead = document.querySelector('.alerts-head');
      if (alertsHead) alertsHead.appendChild(liveAlertMore);
    }

    var trendRequest = 0;
    var trendControl = document.querySelector('[data-od-id="environment-trend"] .seg');
    trendControl.className = 'trend-controls';
    trendControl.setAttribute('aria-label', '環境の推移の表示設定');
    trendControl.innerHTML = '<select id="trendRange" aria-label="グラフの表示期間"></select>' +
      '<select id="trendInterval" aria-label="グラフの表示間隔"></select>';
    var trendRange = document.getElementById('trendRange');
    var trendInterval = document.getElementById('trendInterval');
    Object.keys(TrendView.ranges).forEach(function (key) {
      trendRange.add(new Option(TrendView.ranges[key].label, key));
    });
    trendRange.value = '24h';
    trendControl.addEventListener('change', loadTrend);

    var trendDevice, primaryRanges;
    var trendMeta = document.querySelector('[data-od-id="environment-trend"] .card-meta');
    var cropReady = TanokamiCrops.load();
    var overview = window.TanokamiOverview(metrics);
    var snapshotId = 0;
    function renderLive() {
      var generation = ++snapshotId;
      TanokamiCrops.header(allNodes);
      var primary = selectedNode();
      metrics.update(primary);
      overview.select(primary, allNodes, DATA);
      // 「一度も受信していない子機」は通信停止ではない（未設置・初期状態）。
      // これを通信停止扱いすると、初回起動で全台ぶんの偽アラートが出る。
      function hasEverReceived(n) {
        return !(n.time === '—' || n.time === '' || n.time == null || n.quality === '未受信');
      }
      var offlineList = offlineNodes.filter(hasEverReceived);
      var neverList = offlineNodes.filter(function (n) { return !hasEverReceived(n); });
      var hasReadings = allNodes.some(hasEverReceived);
      var primaryValues = primary && primary.values ? primary.values : {};
      var updatedTime = String(DATA.updated || '').split(' ')[1] || '—';
      var today = DATA.today || String(DATA.updated || '').split(' ')[0] || '—';

      var heroDelta = document.querySelector('.hero-delta');
      if (heroDelta && heroDelta.querySelector('svg')) {
        if (offlineList.length) {
          heroDelta.hidden = false;
          heroDelta.innerHTML = heroDelta.querySelector('svg').outerHTML + offlineList.length + '地点 停止';
        } else {
          heroDelta.hidden = true;
        }
      }
      primaryRanges = {};
      // 未受信の子機は「未設置」として別に伝える（通信停止と混同しない）
      var neverNote = neverList.length ? ' ・ ' + neverList.length + '台は未受信' : '';
      var stopNote = offlineList.length ? ' ・ ' + offlineList[0].id + ' は通信停止' : ' ・ 通信は正常';
      if (!offlineList.length && neverList.length === allNodes.length) {
        stopNote = ' ・ 子機からの受信待ち';
      }
      function applyCropRanges(profiles) {
        primaryRanges = TanokamiCrops.ranges(profiles, primary ? [primary] : []);
        var band = TanokamiCrops.ranges(profiles, onlineNodes).moist;
        var state = avgMoist === null ? '未取得' : !band ? '未設定' :
          (avgMoist >= band[0] && avgMoist <= band[1] ? '目安内' : '目安外');
        setText('heroMoistState', state);
        document.querySelector('#heroMoistState + small').textContent = band ? TanokamiCrops.format('moist', band) : '';
        var moistureNote = state === '未設定' ? '水分の目安なし' : '土壌水分は' + state;
        setText('heroLabel', !allNodes.length ? '登録された子機はまだありません。' :
          '正常 ' + onlineNodes.length + '地点 ・ ' + moistureNote + stopNote + neverNote);
        var target = document.querySelector('.mini.primary .mini-target');
        target.hidden = !primaryRanges.moist;
        target.textContent = '目安 ' + TanokamiCrops.format('moist', primaryRanges.moist);
        document.querySelector('.trend-note').textContent = primaryRanges.moist ? '網掛けは土壌水分の目安です。' : '';
      }

      var priority = document.querySelector('.hero-priority');
      if (priority) {
        priority.hidden = false;
        var resetBtn = priority.querySelector('.hero-priority-btn');
        if (resetBtn) resetBtn.hidden = false;
        if (window.TANOKAMI_PC_ONLY || !allNodes.length) {
          priority.querySelector('.hero-priority-text strong').textContent = window.TANOKAMI_PC_ONLY ? 'このPCだけで使用中' : '最初の子機を追加できます';
          priority.querySelector('.hero-priority-text p').textContent = window.TANOKAMI_PC_ONLY ?
            (window.TANOKAMI_UNIX ? '展開先でWi-Fiは ./install.sh --lan、LoRaは ./install.sh --lora を実行します。' : 'スタートメニューで「TANOKAMI」を検索し、子機の接続設定を開きます。') :
            '［子機とセンサー］からUSBで設定できます。';
          if (resetBtn) {
            resetBtn.hidden = !!window.TANOKAMI_PC_ONLY;
            resetBtn.firstChild.textContent = '子機を追加 ';
            resetBtn.dataset.goto = document.querySelector('[data-nav="子機とセンサー"]').dataset.goto;
          }
        } else if (offlineList.length) {
          if (resetBtn) {
            resetBtn.firstChild.textContent = '子機を確認 ';
            resetBtn.dataset.goto = document.getElementById('devicesNav').dataset.goto;
          }
          var priorityStrong = priority.querySelector('.hero-priority-text strong');
          var priorityMeta = priority.querySelector('.hero-priority-text p');
          if (priorityStrong) priorityStrong.textContent = offlineList[0].id + ' の通信が停止';
          if (priorityMeta) priorityMeta.textContent = '最終受信 ' + offlineList[0].time + (offlineList.length > 1 ? ' ・ 他 ' + (offlineList.length - 1) + '台も停止' : ' ・ 電池と設置状態を確認');
        } else if (!onlineNodes.length) {
          // 1台も受信できていない: 通信停止ではなく「受信待ち」として案内する
          var waitStrong = priority.querySelector('.hero-priority-text strong');
          var waitMeta = priority.querySelector('.hero-priority-text p');
          var waitBtn = priority.querySelector('.hero-priority-btn');
          if (waitStrong) waitStrong.textContent = '子機からの受信待ちです';
          if (waitMeta) waitMeta.textContent = '子機がデータを送信すると、ここに最新の状態が表示されます。';
          if (waitBtn) waitBtn.hidden = true;
        } else {
          priority.hidden = true;
        }
      }

      var mapAlertEl = document.querySelector('.map-alert-text');
      if (mapAlertEl) {
        if (offlineList.length) mapAlertEl.textContent = offlineList[0].id + ' 停止';
        else if (!onlineNodes.length) mapAlertEl.textContent = '受信待ち';
        else mapAlertEl.textContent = '通信正常';
      }

      // アラートは /api/v1/alerts の**サーバ判定**を使う（未受信の子機を通信停止にしない）。
      fetch('api/v1/alerts', { cache: 'no-store' })
        .then(function (res) { if (!res.ok) throw new Error('alerts'); return res.json(); })
        .then(function (json) {
          if (generation !== snapshotId) return;
          if (!Array.isArray(json.alerts)) throw new Error('alerts');
          var open = json.alerts.filter(function (a) { return a.state !== 'resolved'; });
          renderLiveAlerts(open, protoWarn, protoInfo);
        })
        .catch(function () {
          // 取得できなくても画面は壊さない（空状態を出す）
          if (generation === snapshotId && alertListEl) {
            clearAlertStatus();
            alertListEl.innerHTML = '<div class="alert-empty unavailable"><strong>アラートを取得できません</strong><span>通信を確認してください。</span></div>';
          }
        });

      var systemMeta = document.querySelector('.system-title p');
      if (systemMeta) systemMeta.textContent = '最終描画 ' + updatedTime;

      var dataMeta = document.querySelector('[data-od-id="measurements"] .card-head .card-meta');
      if (dataMeta) {
        dataMeta.hidden = !primary;
        dataMeta.textContent = primary && hasEverReceived(primary) ? primary.id + ' ・ 最終受信 ' + primary.time +
          (primary.status === 'offline' ? '（通信停止中の最終値）' : '') + ' ・ ' + (primary.cropLabel || primary.crop || '作物未設定') : '子機からの受信待ち';
      }

      // 環境の推移: 選択した期間で基準子機の履歴を集計する。
      var primaryMini = document.querySelector('.mini.primary .mini-value');
      var secondaryMini = document.querySelector('.mini.secondary .mini-value');
      if (primaryMini) primaryMini.innerHTML = (primaryValues.moist == null ? '—' : Number(primaryValues.moist).toFixed(1)) + '<small>%</small>';
      if (secondaryMini) secondaryMini.innerHTML = (primaryValues.temp == null ? '—' : Number(primaryValues.temp).toFixed(1)) + '<small>°C</small>';

      var switched = trendDevice !== (primary ? primary.id : '');
      if (switched || generation === 1) {
        ++trendRequest;
        clearMiniTrend(document.querySelector('.mini.primary'), '履歴を取得中');
        clearMiniTrend(document.querySelector('.mini.secondary'), '履歴を取得中');
        trendMeta.textContent = '履歴を取得中…';
      }
      applyCropRanges([]);
      cropReady.then(function (profiles) {
        if (generation !== snapshotId) return;
        applyCropRanges(profiles);
        overview.ranges(profiles);
        loadTrend(!switched && generation > 1);
      });
      trendDevice = primary ? primary.id : '';
      var todayEl = document.querySelector('.today');
      if (todayEl && /^\d{4}-\d{2}-\d{2}$/.test(today)) {
        var dateParts = today.split('-');
        var weekday = '日月火水木金土'.charAt(new Date(today + 'T00:00:00').getDay());
        todayEl.innerHTML = '<strong>' + Number(dateParts[1]) + '/' + Number(dateParts[2]) + ' ' + weekday + '</strong><span>' +
          (hasReadings ? esc(updatedTime.slice(0, 5)) + ' 時点' : '受信待ち') + '</span>';
      }

      var footerCopy = document.querySelector('.footer-left span:not(.demo-pill)');
      if (footerCopy) footerCopy.textContent = 'APIの最新値。履歴・しきい値アラートも実データ。';
      var footerRight = document.querySelector('.footer-right');
      if (footerRight) {
        var next = '—';
        if (primary && primary.status === 'online' && primary.intervalMinutes > 0 && /^\d\d:\d\d/.test(primary.time)) {
          var minutes = (Number(primary.time.slice(0,2))*60 + Number(primary.time.slice(3,5)) + Number(primary.intervalMinutes)) % 1440;
          next = String(Math.floor(minutes/60)).padStart(2,'0') + ':' + String(minutes%60).padStart(2,'0');
        }
        footerRight.textContent = 'データ基準 ' + today + ' ' + updatedTime + ' ・ 次回測定の目安 ' + next;
      }
      document.querySelector('[data-csv]').disabled = !primary || !hasEverReceived(primary);
    }
    function loadTrend(background) {
      var request = ++trendRequest;
      var range = TrendView.ranges[trendRange.value];
      var minutes = TrendView.interval(trendInterval, trendRange.value);
      var stepLabel = TrendView.stepLabel(minutes) + '平均';
      var period = '過去' + range.label;
      if (background !== true) {
        if (trendMeta) trendMeta.textContent = '履歴を取得中…';
        clearMiniTrend(document.querySelector('.mini.primary'), '履歴を取得中');
        clearMiniTrend(document.querySelector('.mini.secondary'), '履歴を取得中');
      }
      if (!trendDevice) {
        trendMeta.textContent = '子機からの受信待ち';
        return;
      }
      var trendUrl = 'api/v1/history?hours=' + range.hours + '&interval=' + minutes + (trendDevice ? '&device=' + encodeURIComponent(trendDevice) : '');
      fetch(trendUrl + '&dashboard=1', { cache: 'no-store' })
        .then(function (res) { if (!res.ok) throw new Error('history'); return res.json(); })
        .then(function (json) {
          if (request !== trendRequest) return;
          overview.previous(json.comparison);
          var points = TrendView.visiblePoints(json.points || [], minutes);
          var tsList = points.map(function (p) { return p.ts; });
          var moistSeries = points.map(function (p) {
            return p.count > 0 && p.soil_moisture_pct != null ? Number(p.soil_moisture_pct) : null;
          });
          var tempSeries = points.map(function (p) {
            return p.count > 0 && p.soil_temperature_c != null ? Number(p.soil_temperature_c) : null;
          });
          var moistCount = trendNums(moistSeries).length;
          var tempCount = trendNums(tempSeries).length;

          if (trendMeta) {
            const source = (window.TANOKAMI_I18N.en ? '' : '子機 ') + trendDevice;
            trendMeta.textContent = moistCount || tempCount
              ? source + ' ・ ' + period + ' ・ ' + stepLabel
              : source + ' ・ 履歴はまだありません';
          }

          if (moistCount) {
            renderMiniTrend(document.querySelector('.mini.primary'), moistSeries, tsList, {
              color: 'var(--sage)',
              gradient: 'moistFill',
              unit: '%',
              band: primaryRanges.moist,
              decimals: 1,
              strokeWidth: 2.2,
              marker: 'circle',
              fallbackSpan: 4,
              ariaLabel: period + 'の土壌水分。' + stepLabel
            });
          } else {
            // 履歴が無いときは**参考波形を消す**（実データと誤認させない）
            clearMiniTrend(document.querySelector('.mini.primary'), '履歴がまだありません');
          }
          if (tempCount) {
            renderMiniTrend(document.querySelector('.mini.secondary'), tempSeries, tsList, {
              color: 'var(--slate)',
              decimals: 1,
              strokeWidth: 1.8,
              marker: 'square',
              unit: '°C',
              fallbackSpan: 4,
              ariaLabel: period + 'の土壌温度。' + stepLabel
            });
          } else {
            clearMiniTrend(document.querySelector('.mini.secondary'), '履歴がまだありません');
          }

          var deltas = document.querySelectorAll('.mini-delta');
          if (deltas.length >= 1) {
            deltas[0].textContent = trendDelta(moistSeries, tsList, 'pt');
          }
          if (deltas.length >= 2) {
            deltas[1].textContent = trendDelta(tempSeries, tsList, '°C');
          }
        })
        .catch(function () {
          if (request !== trendRequest) return;
          lastCount = null;
          if (trendMeta) trendMeta.textContent = '履歴を取得できません';
          if (background === true) return;
          clearMiniTrend(document.querySelector('.mini.primary'), '履歴を取得できません');
          clearMiniTrend(document.querySelector('.mini.secondary'), '履歴を取得できません');
        });
    }
    onNodeChange = renderLive;
    renderLive();

    // 履歴の再送では最新の測定時刻が変わらない。保存件数の変化でもグラフを更新する。
    var lastCount = null, lastCheck = 0, checking = false;
    var dataStatus = document.querySelector('.demo-pill');
    if (dataStatus) dataStatus.setAttribute('role', 'status');
    async function checkReadings() {
      if (checking || document.hidden) return;
      checking = true;
      var controller = new AbortController();
      var timer = setTimeout(function () { controller.abort(); }, 12000);
      try {
        var response = await fetch('/api/v1/health', {cache: 'no-store', signal: controller.signal});
        if (!response.ok) throw new Error('Receiver unavailable');
        var health = await response.json();
        if (!health.ok || !Number.isInteger(health.readings)) throw new Error('Invalid health');
        var changed = lastCount !== health.readings;
        if (!changed && Date.now() - lastCheck < 60000) return;
        var fresh = await window.tanokamiSnapshot(controller.signal);
        var different = JSON.stringify(fresh.nodes) !== JSON.stringify(allNodes);
        if (different) {
          DATA = window.TANOKAMI_DATA = fresh;
          allNodes = DATA.nodes;
          renderMapNodes();
          renderSummary();
          renderLive();
        } else if (changed) {
          loadTrend(true);
        }
        lastCheck = Date.now();
        lastCount = health.readings;
        if (dataStatus) dataStatus.textContent = '実データ';
      } catch (error) {
        if (dataStatus) dataStatus.textContent = '更新停止・前回の値を表示中';
        // 接続が戻るまで最後の表示を保つ。再起動後も同じページで再試行する。
        lastCount = null;
      } finally {
        clearTimeout(timer);
        checking = false;
      }
    }
    setInterval(checkReadings, 15000);
    document.addEventListener('visibilitychange', checkReadings);
  } else {
    onNodeChange = function () {
      var n = selectedNode();
      metrics.update(n);
      if (!n) return;
      document.querySelector('.data .card-meta').textContent = n.id + ' ・ 最終受信 ' + n.time +
        (n.status === 'offline' ? '（通信停止中の最終値）' : '');
      var demoPrimary = n === allNodes[0];
      document.querySelector('.trend .card-meta').textContent = demoPrimary ? n.id + ' ・ 1時間ごとの代表値' : n.id + ' ・ 履歴の見本なし';
      document.querySelector('.trend-grid').hidden = !demoPrimary;
      document.querySelector('.trend-note').hidden = !demoPrimary;
    };
    onNodeChange();
  }


  document.querySelector('[data-csv]').addEventListener('click', function () {
    var rows = [['項目', '現在値', '単位', '24時間前', '変化', '品質']];
    rows = rows.concat(metrics.csvRows());
    // セキュリティレビュー指摘9: 表計算ソフトの数式インジェクションを防ぐ。
    var csvSafe = function (cell) {
      var text = String(cell);
      if (!text) return text;
      if ('=+-@\t\r\n'.indexOf(text.charAt(0)) === -1) return text;
      if (!isNaN(Number(text))) return text;
      return "'" + text;
    };
    var csv = '\uFEFF' + rows.map(function (row) {
      return row.map(function (cell) { return '"' + csvSafe(cell).replaceAll('"', '""') + '"'; }).join(',');
    }).join('\r\n');
    var blob = new Blob([csv], { type: 'text/csv;charset=utf-8;' });
    var url = URL.createObjectURL(blob);
    var a = document.createElement('a');
    a.href = url;
    a.download = 'tanokami_' + (selectedNode() ? selectedNode().id : 'node-01') + '_' + (DATA.today || '2026-11-20') + '.csv';
    document.body.appendChild(a);
    a.click();
    document.body.removeChild(a);
    URL.revokeObjectURL(url);
    toast((selectedNode() ? selectedNode().id : 'node-01') + ' の測定値をCSVで出力しました。');
  });

})();
