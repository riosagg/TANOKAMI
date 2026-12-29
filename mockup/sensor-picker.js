/* センサー追加画面の農業用カタログ。実運用時は受信機の登録可能な種別を優先する。 */
window.TanokamiSensorPicker = (function () {
  'use strict';
  var catalog = new Map();
  window.TANOKAMI_AGRICULTURE.forEach(function (group) {
    group.types.forEach(function (row) {
      catalog.set(row[0], { name: row[1], unit: row[2], group: group.group });
    });
  });

  function types(current, live, unitDefs) {
    var result = current.slice();
    var known = new Set(result.map(function (type) { return type.key; }));
    catalog.forEach(function (item, key) {
      if (!known.has(key) && !live) {
        result.push({key: key, name: item.name, unit: item.unit, units: [item.unit], calDays: 0, builtin: true});
      }
    });
    result.forEach(function (type) {
      type.units.forEach(function (unit) {
        if (!Object.hasOwn(unitDefs, unit)) unitDefs[unit] = {label: unit, kind: 'measurement', dec: 3};
      });
    });
    return result;
  }

  function hint(key) {
    if (key === 'salt') return '塩分に対応した土壌計でのみ追加できます。EC由来の参考値です。';
    if (['n','p','k'].includes(key)) return '土壌計のECから算出した参考値です。';
    if (key === 'ph') return '土壌計のpHは参考値です。';
    if (['moist','temp','ec'].includes(key)) return '接続した土壌計からこの項目を受信します。';
    return '子機からこの項目の値が届くと表示されます。';
  }

  function normalize(value) {
    return value.normalize('NFKC').toLowerCase().replace(/[\s‐‑–-]/g, '');
  }

  function searchTerms(value) {
    const english = window.TANOKAMI_EN?.[value];
    return english ? [normalize(value), normalize(english)] : [normalize(value)];
  }

  const nutrients = '成分量 栄養分 養分量 肥料成分 NPK 三要素';
  const aliases = new Map(Object.entries({
    moist: '土壌水分量 土の水分 含水率 土の湿り気', temp: '土壌温度 土の温度',
    ec: '電気伝導度 肥料濃度', ph: '酸性度 酸度 ペーハー',
    n: nutrients + ' 窒素量 チッソ', p: nutrients + ' リン酸量 りん 燐', k: nutrients + ' カリ量 カリウム量',
    'air-temp': '空気温度 室温 温湿度', 'air-rh': '空気湿度 温湿度',
    illuminance: '光量 明るさ 照度計 lux', 'water-temp': '水の温度',
    'water-ec': '養液の電気伝導度', 'water-ph': '養液の酸度 ペーハー',
    'grain-moisture': '穀物水分量 含水率', rain: '降水量'
  }));
  function metricMatches(key, query, label, unit) {
    const item = catalog.get(key);
    const fields = [key, label, unit, item?.group, item?.name, item?.unit, aliases.get(key)]
      .filter(Boolean).flatMap(searchTerms);
    return query.normalize('NFKC').trim().split(/\s+/).map(normalize)
      .every(term => fields.some(field => field.includes(term)));
  }

  // Keep the order of the agricultural catalog, then include user-defined items.
  function measurements(items, query = '') {
    const result = [], byKey = new Map(items.map(t => [t.key, t]));
    for (const key of new Set([...catalog.keys(), ...byKey.keys()])) {
      const type = byKey.get(key);
      if (!type || !metricMatches(key, query, type.name, type.unit)) continue;
      const meta = catalog.get(key);
      result.push({key, name: meta?.name || type.name, unit: meta?.unit || type.unit,
        group: meta?.group || '独自の測定項目'});
    }
    return result;
  }

  function modelMatches(model, query, metricName) {
    const fields = [model.name, model.id, model.group];
    for (const key of model.metrics) {
      const item = catalog.get(key);
      fields.push(key, metricName(key));
      if (aliases.has(key)) fields.push(aliases.get(key));
      if (item) fields.push(item.name, item.unit);
    }
    if (model.metrics.includes('illuminance')) fields.push('光', '明るさ', '照度計', 'lux');
    if (model.metrics.includes('air-temp') && model.metrics.includes('air-rh')) fields.push('温湿度');
    if (model.port === 'rs485') fields.push('RS485', '485 version');
    const terms = query.normalize('NFKC').trim().split(/\s+/).map(normalize);
    const searchable = fields.flatMap(searchTerms);
    return terms.every(term => searchable.some(field => field.includes(term)));
  }

  function fillSlots(select, model, collision, preferred) {
    const sdi = model.port === 'sdi';
    select.replaceChildren();
    for (let i = 0; i < (sdi ? 10 : 4); i++) {
      const used = collision(model, i);
      const option = new Option((sdi ? '' : 'A') + i + (used ? '（使用中）' : ''), i);
      option.disabled = !!used;
      select.add(option);
    }
    const first = [...select.options].find(option => !option.disabled);
    select.value = preferred ?? first?.value ?? '';
  }

  function guideURL(model, context = {}) {
    const url = new URL('sensor-setup.html', location.href);
    if (document.documentElement.dataset.theme === 'dark') url.searchParams.set('theme', 'dark');
    const selection = new URLSearchParams({model: model.id});
    for (const key of ['node', 'board', 'gateway', 'transport']) {
      if (context[key]) selection.set(key, context[key]);
    }
    url.hash = selection.toString();
    return url.href;
  }

  function fill(select, items, installed, term, preferred) {
    var groups = new Map();
    var first = '';
    function append(type) {
      var meta = catalog.get(type.key);
      var group = meta ? meta.group : '独自の測定項目';
      var aliases = type.key === 'illuminance' ? ' 光 明るさ BH1750 lux' : '';
      if (type.key === 'air-rh' || type.key === 'air-temp') aliases += ' 温湿度 SHT30 SHT31 SHT35';
      var label = meta && type.builtin !== false ? meta.name : type.name;
      if (!metricMatches(type.key, term, type.name + aliases, type.unit)) return;
      if (!groups.has(group)) {
        var section = document.createElement('optgroup');
        section.label = group;
        groups.set(group, section);
      }
      var used = installed.includes(type.key);
      var option = new Option(label + (used ? '（搭載済み）' : ''), type.key);
      option.disabled = used;
      groups.get(group).appendChild(option);
      if (!used && !first) first = type.key;
    }
    var byKey = new Map(items.map(function (item) { return [item.key, item]; }));
    catalog.forEach(function (_, key) { if (byKey.has(key)) append(byKey.get(key)); });
    items.forEach(function (item) { if (!catalog.has(item.key)) append(item); });
    select.replaceChildren(...groups.values());
    select.value = preferred || '';
    if (!select.value || select.selectedOptions[0].disabled) select.value = first;
    return select.value;
  }
  return {types, fill, hint, measurements, modelMatches, fillSlots, guideURL, metric: key => catalog.get(key)};
})();
