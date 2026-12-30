// Overview selection is a display preference. It never changes sensor registration.
window.TanokamiDashboardMetrics = function (data, live) {
  'use strict';
  const limit = 8;
  const soil = ['moist','temp','ec','ph','n','p','k','salt'];
  const catalog = new Map();
  const units = new Map(Object.entries({pct:'%', c:'°C', f:'°F', us:'µS/cm', ms:'mS/cm', mgkg:'mg/kg', none:''}));
  function addTypes(types) {
    for (const t of types) if (!catalog.has(t.key)) {
      catalog.set(t.key, [t.name, units.get(t.unit) ?? t.unit ?? '']);
    }
  }
  for (const group of window.TANOKAMI_AGRICULTURE) {
    for (const [key,name,unit] of group.types) catalog.set(key,[name,unit]);
  }
  catalog.set('temp',['土壌温度','°C']);
  catalog.set('ec',['EC','µS/cm']);
  catalog.set('ph',['pH','']);
  catalog.set('salt',['塩分','生値']);
  addTypes(data.sensorTypes || []);
  function syncMeasurements(snapshot) {
    for (const field of snapshot?.measurements || []) {
      if (!soil.includes(field.id)) catalog.set(field.id,[field.name,field.unit]);
    }
  }
  syncMeasurements(data);

  const byId = id => document.getElementById(id);
  const grid = byId('latestMetrics'), open = byId('editFavorites');
  const dialog = byId('favoritesDialog'), list = byId('favoritesList'), save = byId('favoritesSave');
  const storagePrefix = 'tanokami.dashboard.favorites.v1.' + (live ? 'live.' : 'demo.');
  const el = (tag, text) => {
    const item = document.createElement(tag);
    item.textContent = text;
    return item;
  };
  let node, entries = [], selected = [], automatic, loadingTypes = false;
  let previous = {}, ranges = {};
  function delta(m) {
    const before = previous[m.key], now = node?.values?.[m.key];
    if (m.unsupported || !Number.isFinite(now) || !Number.isFinite(before)) return '—';
    const diff = Math.round((now-before)*1000)/1000;
    const unit = m.unit === '%' ? 'pt' : m.unit;
    return ((diff < 0 ? '−' : diff > 0 ? '+' : '±') +
      (['moist','temp','ph'].includes(m.key) ? Math.abs(diff).toFixed(1) : Math.abs(diff)) + ' ' + unit).trim();
  }
  const available = () => entries.filter(m => !m.unsupported).map(m => m.key);
  const defaults = () => available().slice(0,limit);
  function preferences() {
    try {
      const saved = JSON.parse(localStorage.getItem(storagePrefix + node.id));
      if (Array.isArray(saved)) {
        const allowed = new Set(available());
        const valid = [...new Set(saved)].filter(k => allowed.has(k)).slice(0,limit);
        if (valid.length) return valid;
      }
    } catch { /* Use defaults even when the browser blocks storage. */ }
    return null;
  }
  function measure(key, unsupported) {
    const [name,unit] = catalog.get(key) || [key,''];
    const value = unsupported ? null : node.values?.[key];
    const number = !Number.isFinite(value) ? '—' :
      ['moist','temp','ph','salt'].includes(key) ? value.toFixed(1) : String(value);
    let quality = unsupported ? '非対応' : number === '—' ? '未取得' :
      ['n','p','k','salt'].includes(key) ? 'EC由来の参考値' : key === 'ph' ? '参考値' : '未検証';
    if (node.qualityWarnings?.[key] && !unsupported) {
      quality = (quality === '未検証' ? '' : quality+'・') + node.qualityWarnings[key];
    }
    const stamp = node.sensorTimes?.[key];
    const when = stamp ? new Date(stamp).toLocaleString(window.TANOKAMI_I18N?.locale || 'ja-JP', {
      month:'numeric',day:'numeric',hour:'2-digit',minute:'2-digit',timeZone:'Asia/Tokyo'
    }) : '';
    return {key,name,unit,number,quality,when,unsupported};
  }
  function render() {
    grid.replaceChildren();
    const saved = node && preferences();
    const keys = saved || defaults();
    const shown = entries.filter(m => keys.includes(m.key));
    if (!saved && shown.length < limit) shown.push(...entries.filter(m => m.unsupported));
    grid.style.setProperty('--columns', Math.min(limit,Math.max(1,shown.length)));
    open.disabled = !available().length;
    if (!shown.length) {
      grid.append(el('p',node ? '測定項目がまだありません' : '子機からの受信待ち'));
      return;
    }
    for (const m of shown) {
      const label = el('strong',m.name);
      const value = el('div',m.number);
      if (m.unit && m.number !== '—') value.append(el('small',m.unit));
      const item = document.createElement('div');
      item.dataset.metric = m.key;
      item.className = 'latest-item';
      if (m.number.length > 6) value.className = 'long-number';
      item.append(label,value);
      const band = ranges[m.key], raw = node.values?.[m.key];
      if (band && Number.isFinite(raw) && (raw < band[0] || raw > band[1])) {
        item.classList.add('outside');
        label.textContent += raw < band[0] ? ' ↓' : ' ↑';
      }
      if (live) {
        const diff = el('span',delta(m));
        diff.className = 'day-change';
        diff.setAttribute('aria-label','前日同時刻比 ' + diff.textContent);
        item.append(diff);
      }
      item.append(el('small',m.quality));
      if (m.when) item.append(el('small',m.when+' 測定'));
      item.title = [m.name,m.number,m.unit,m.quality,m.when].join(' ');
      grid.append(item);
    }
  }
  function update(current) {
    previous = {};
    ranges = {};
    const previousId = node?.id;
    syncMeasurements(window.TANOKAMI_DATA);
    node = current;
    const sensors = (node?.sensors || []);
    const keys = new Set(sensors.map(s => s.type));
    const seven = !keys.has('salt') && soil.slice(0,7).every(key => keys.has(key));
    if (!sensors.some(s => s.reader?.method === 'soil8')) {
      for (const [k,v] of Object.entries(node?.values || {})) {
        if (Number.isFinite(v) && !(seven && k === 'salt')) keys.add(k);
      }
    }
    const ordered = [...soil.filter(k => keys.has(k)), ...[...keys].filter(k => !soil.includes(k))];
    entries = ordered.map(k => measure(k,false));
    if (seven) entries.push(measure('salt',true));
    render();
    if (dialog.open) {
      if (previousId !== node?.id || open.disabled) dialog.close();
      else {
        selected = automatic ? defaults() : selected.filter(k => keys.has(k));
        refreshChoices();
      }
    }
    if (live && !loadingTypes && ordered.some(k => !catalog.has(k))) {
      loadingTypes = true;
      fetch('api/v1/sensor-types',{cache:'no-store'}).then(r => r.ok ? r.json() : null).then(data => {
        if (!data?.sensor_types) return;
        addTypes(data.sensor_types);
        update(node);
      }).catch(() => {}).finally(() => {loadingTypes = false;});
    }
  }
  function refreshChoices() {
    const focused = document.activeElement?.value;
    list.replaceChildren();
    for (const m of entries) {
      if (m.unsupported) continue;
      const label = document.createElement('label'), input = document.createElement('input');
      input.type = 'checkbox';
      input.value = m.key;
      input.checked = selected.includes(m.key);
      label.append(input,el('span',m.name),el('small',m.number + (m.number === '—' ? '' : ' ' + m.unit)));
      list.append(label);
    }
    count();
    [...list.querySelectorAll('input')].find(i => i.value === focused)?.focus({preventScroll:true});
  }
  function count() {
    const full = selected.length === limit;
    byId('favoritesCount').textContent = selected.length + ' / ' + limit + ' 項目';
    save.disabled = !selected.length;
    for (const input of list.querySelectorAll('input')) input.disabled = full && !input.checked;
    byId('favoritesError').textContent = full && available().length > limit ? '入れ替えるには、選択中の項目を1つ外してください。' :
      !selected.length ? '1項目以上選んでください。' : '';
  }
  list.onchange = () => {
    automatic = false;
    selected = [...list.querySelectorAll('input:checked')].map(i => i.value);
    count();
  };
  open.onclick = () => {
    const saved = preferences();
    automatic = !saved;
    selected = saved || defaults();
    byId('favoritesNode').textContent = node.id;
    refreshChoices();
    dialog.showModal();
    list.scrollTop = 0;
  };
  byId('favoritesDefault').onclick = () => {
    automatic = true;
    selected = defaults();
    refreshChoices();
  };
  dialog.querySelectorAll('[data-dismiss]').forEach(b => b.onclick = () => dialog.close());
  save.onclick = () => {
    try {
      const key = storagePrefix + node.id;
      if (automatic) localStorage.removeItem(key);
      else localStorage.setItem(key,JSON.stringify(selected));
    } catch {
      byId('favoritesError').textContent = '保存できません。このブラウザーのサイトデータ設定を確認してください。';
      return;
    }
    render();
    dialog.close();
    window.showToast('お気に入りを保存しました。');
  };
  window.addEventListener('storage', e => {
    if (node && (e.key === storagePrefix + node.id || e.key === null)) render();
  });
  return {update,
    compare: (values,bands) => { previous=values; ranges=bands; render(); },
    items: () => entries.filter(m=>!m.unsupported).map(m=>({...m,delta:delta(m)})),
    csvRows: () => entries.map(m => m.unsupported
      ? [m.name,'',m.unit,'','',m.quality]
      : [m.name,m.number,m.unit,previous[m.key]??'—',delta(m),m.quality])};
};
