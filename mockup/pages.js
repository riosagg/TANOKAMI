// 通信に失敗したときは、HTML内の見本を実測値として表示しない。
window.tanokamiReceiverError = function () {
  var page = document.querySelector('.page');
  if (!page || document.getElementById('receiverError')) return;
  window.TANOKAMI_LOAD_FAILED = true;
  page.style.display = 'none';
  var panel = document.createElement('main');
  panel.id = 'receiverError';
  panel.style.cssText = 'max-width:32rem;margin:12vh auto;padding:24px;line-height:1.7';
  var message = document.createElement('p');
  message.setAttribute('role','alert');
  message.textContent = '受信機からデータを取得できません。受信機の起動と接続を確認してください。';
  var retry = document.createElement('button');
  retry.type = 'button';
  retry.className = 'btn';
  retry.textContent = '再読み込み';
  retry.onclick = function () { location.reload(); };
  panel.append(message, retry);
  page.after(panel);
};

// 作物の目安は子機の割り当てから取得。異なる作物の平均に単一の目安を適用しない。
window.TanokamiCrops = (function () {
  function farmName(name) {
    var value = name || '圃場';
    document.querySelectorAll('.site-text strong, .settings-farm .pill').forEach(function (el) {
      el.translate = !name;
      el.textContent = value;
    });
    var title = document.querySelector('.eyebrow');
    if (title && title.dataset.farmTitle) {
      const namePart = document.createElement('span');
      namePart.translate = !name;
      namePart.textContent = value;
      title.replaceChildren(title.dataset.farmTitle + ' ・ ', namePart);
    }
  }
  function header(nodes) {
    var label = document.querySelector('.site-text span');
    if (!label) return;
    var names = new Set(nodes.map(function (n) { return n.cropLabel || n.crop_label || n.crop; }).filter(Boolean));
    label.translate = names.size !== 1;
    label.textContent = names.size > 1 ? '複数の作物' : (Array.from(names)[0] || '作物未設定');
  }
  const originalTitle = document.querySelector('.eyebrow');
  if (originalTitle?.textContent.endsWith('第一圃場')) originalTitle.dataset.farmTitle = originalTitle.textContent.split(' ・ ')[0];
  document.addEventListener('DOMContentLoaded', function () {
    if (location.protocol === 'file:' || window.TANOKAMI_LOAD_FAILED) return;
    if (window.TANOKAMI_DATA) header(window.TANOKAMI_DATA.nodes);
    farmName(window.TANOKAMI_SETTINGS?.farm?.farm_name);
    if (!window.TANOKAMI_SETTINGS) load();
    if (document.querySelector('#llmSaveState, #saveState, #sensorDetailTitle')) {
      document.querySelector('.footer-right').hidden = true;
      var badge = document.querySelector('.nav .count');
      if (badge) badge.hidden = true;
      if (!document.getElementById('sensorDetailTitle')) document.querySelector('.today').hidden = true;
    }
    // 履歴とアラートは API 応答を受けてから各画面で表示する。
    if (!document.querySelector('#alertRows, #chartNode')) {
      if (window.TANOKAMI_LIVE || window.TANOKAMI_SETTINGS_LIVE || window.TANOKAMI_LLM_LIVE) {
        delete document.documentElement.dataset.receiverPending;
      } else window.tanokamiReceiverError();
    }
  });
  var loading;
  function load() {
    if (!loading) loading = fetch('api/v1/settings', { cache: 'no-store' }).then(function (res) {
      if (!res.ok) throw new Error('settings');
      return res.json();
    }).catch(function () { return {}; });
    return loading.then(function (data) {
      farmName(data.farm?.farm_name);
      return data.crops || [];
    });
  }
  function ranges(profiles, nodes) {
    if (!nodes.length || !nodes.every(function (n) { return n.crop === nodes[0].crop; })) return {};
    var profile = profiles.find(function (c) { return c.crop === nodes[0].crop; });
    return profile && profile.ranges || {};
  }
  function format(key, pair) {
    if (!pair) return '未設定';
    return pair.map(function (v) { return key === 'ph' ? v.toFixed(1) : String(v); }).join('–') +
      ({moist: '%', temp: '°C'}[key] || '');
  }
  return { header: header, farmName: farmName, load: load, ranges: ranges, format: format };
})();

// 詳細欄から移動するときだけ、選択中の子機を引き継ぐ。
window.tanokamiNodeLinks = function (container, id) {
  container.querySelectorAll('[data-goto]').forEach(function (button) {
    var path = button.dataset.goto.split('?')[0];
    if (/^(sensors|history|alerts)(-dark)?\.html$/.test(path)) {
      button.dataset.goto = path + (id ? '?node=' + encodeURIComponent(id) : '');
    }
  });
};

(function () {
  document.querySelectorAll('[data-goto]').forEach(function (el) {
    el.addEventListener('click', function () {
      var target = el.getAttribute('data-goto');
      if (target && !el.classList.contains('active')) window.location.href = target;
    });
  });

  var toastEl = document.getElementById('toast');
  var toastTimer = null;
  window.showToast = function (message) {
    if (!toastEl) return;
    toastEl.textContent = message;
    toastEl.classList.add('show');
    window.clearTimeout(toastTimer);
    toastTimer = window.setTimeout(function () { toastEl.classList.remove('show'); }, 2600);
  };

  document.querySelectorAll('[data-refresh]').forEach(function (el) {
    el.addEventListener('click', function () {
      if (window.TANOKAMI_LIVE || window.TANOKAMI_SETTINGS_LIVE || window.TANOKAMI_LLM_LIVE) {
        window.location.reload();
        return;
      }
      var stamp = document.querySelector('.today span');
      if (stamp) stamp.textContent = '06:00 受信';
      window.showToast('最新の状態に更新しました（デモ）');
    });
  });

  document.querySelectorAll('[data-site]').forEach(function (el) {
    el.addEventListener('click', function () {
      window.showToast('この画面で表示できる圃場は1件です。');
    });
  });
})();
