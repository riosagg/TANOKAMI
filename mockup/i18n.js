// The existing Japanese UI is the source locale. Use t() for strings that are
// needed before rendering (presets, native dialogs, search, chart labels).
(() => {
  'use strict';
  const key = 'tanokami.language.v1';
  let preference = 'auto';
  try {
    const saved = localStorage.getItem(key);
    if (['ja', 'en'].includes(saved)) preference = saved;
  } catch (_) { /* Storage may be disabled in private browsing. */ }
  const lang = preference === 'auto' ? (/^ja\b/i.test(navigator.language) ? 'ja' : 'en') : preference;
  document.documentElement.lang = lang;
  const en = lang === 'en';
  const catalogue = window.TANOKAMI_EN || {};
  const japanese = /[ぁ-ヿ一-龯]/;
  const normal = s => s.trim().replace(/\s+/g, ' ');
  const lookup = s => Object.hasOwn(catalogue, s) ? catalogue[s] : undefined;

  // Match only complete phrases or labelled fields (including counts and
  // dates). Unknown text is retained. No HTML parsing or third-party service.
  // Names can coincide with source phrases. They remain as registered.
  function isName(s) {
    if (!window.TANOKAMI_LIVE) return false;
    const settings = window.TANOKAMI_SETTINGS;
    return s === settings?.farm?.farm_name || settings?.crops?.some(c => c.label === s) ||
      window.TANOKAMI_DATA?.nodes?.some(n => n.cropLabel === s || n.bed === s || n.id === s);
  }
  function part(s) {
    if (isName(s)) return s;
    const direct = lookup(s);
    if (direct !== undefined) return direct;
    return s.replace(/(\d+)日超過/g, '$1 days overdue').replace(/(\d+)(分|時間)ごとの平均/g, '$1$2平均')
      .replace(/(\d+(?:\.\d+)?)(日間|時間平均|時間|分間隔|分ごと|分平均|分前|分|か月|台|項目|件|日|秒|年|月|時|枠|週間)/g,
      (_, n, unit) => n + ' ' + ({
        '日間':'days','時間平均':'h avg','時間':'h','分間隔':'min interval','分ごと':'min intervals',
        '分平均':'min avg','分前':'min ago','分':'min','か月':'mo','台':n==='1'?'node':'nodes',
        '項目':n==='1'?'metric':'metrics','件':n==='1'?'record':'records','日':'d','秒':'s',
        '年':'yr','月':'mo','時':'h','枠':'slots','週間':'weeks'
      })[unit]).replace(/[ぁ-ヿ一-龯々ー]+/g, word => {
        if (word.length === 1 && !['件','台','全','計','約','前','後','他'].includes(word)) return word;
        return lookup(word) ?? word;
      });
  }
  // Dynamic details from the receiver's alert rules. The receiver owns
  // severity, thresholds and rounding. Only substitute the captured text.
  const alerts = [
    [/^土壌水分 ([-.\d]+%) が目安(下|上)限 ([-.\d]+%) を[上下]回っています(?:（差は([.\d]+)ポイント超）)?。$/,
      (_, reading, side, limit, delta) => 'Soil moisture ' + reading + (side === '下' ? ' is below ' : ' is above ') + limit +
        (delta ? ' by more than ' + delta + ' percentage points.' : '.')],
    [/^EC ([.\d]+) µS\/cm が目安 ([.\d]+)〜([.\d]+) µS\/cm の範囲外です。$/, 'EC $1 µS/cm is outside the range of $2–$3 µS/cm.'],
    [/^pH ([.\d]+) が目安 ([.\d]+)〜([.\d]+) の範囲外です。土壌pHは参考値です。$/, 'pH $1 is outside the range of $2–$3. Soil pH is indicative.'],
    [/^最終受信 (.+?)。([.\d]+)(時間|分)受信がありません。電池と設置状態を確認してください。$/,
      (_, at, wait, unit) => 'Last received ' + at + '. No data for ' + wait + (unit === '分' ? ' min' : ' h') + '. Check the battery and installation.'],
    [/^電池残量 (\d+%)。交換時期を計画してください。$/, 'Battery at $1. Plan a replacement.'],
    [/^電池残量 (\d+%)。直ちに交換してください。$/, 'Battery at $1. Replace immediately.'],
    [/^pH の校正から (\d+)日経過しています（目安 (\d+)日）。$/, '$1 days since pH calibration (interval $2 days).']
  ];
  function t(value) {
    if (!en || typeof value !== 'string' || !japanese.test(value)) return value;
    const trimmed = normal(value);
    const exact = lookup(trimmed);
    if (exact !== undefined) return value.replace(value.trim(), () => exact);
    if (value.length > 1500) return value;
    if (value.endsWith(' → 条件解消のため自動復旧。')) {
      return t(value.slice(0, -' → 条件解消のため自動復旧。'.length)) + ' → Resolved automatically.';
    }
    for (const [pattern, message] of alerts) {
      if (pattern.test(value)) return value.replace(pattern, message);
    }
    const output = value.split(/(\s*[／｜、。〜]\s*)/).flatMap(field => {
      // A catalogue label may itself contain a middle dot, e.g. EC salinity.
      return lookup(normal(field)) !== undefined ? [field] : field.split(/(\s*・\s*)/);
    }).map(field => {
      if (!japanese.test(field) || isName(field.trim())) return field;
      const full = lookup(normal(field));
      if (full !== undefined) return field.replace(field.trim(), () => full);
      return field.split(/(\s+|[（）「」：])/).map(s => japanese.test(s) ? part(s) : s).join('');
    }).join('');
    if (output === value) return value;
    return output.replace(/・/g,' · ').replace(/（/g,' (').replace(/）/g,')').replace(/：/g,': ')
      .replace(/〜/g,'–').replace(/／/g,'/').replace(/。/g,'. ').replace(/、/g,', ').replace(/[ \u3000]+/g,' ');
  }
  // Match the month/day and 24-hour labels printed on the charts.
  window.TANOKAMI_I18N = Object.freeze({lang, preference, en, locale: en ? 'en-US-u-hc-h23' : 'ja-JP', t});

  function setup() {
    const select = document.getElementById('displayLanguage');
    if (!select) return;
    select.value = preference;
    select.addEventListener('input', event => event.stopPropagation());
    select.addEventListener('change', event => {
      event.stopPropagation();
      const status = document.getElementById('languageStatus');
      if (document.querySelector('#saveState.dirty')) {
        select.value = preference;
        status.textContent = t('変更を保存してから表示言語を切り替えてください。');
        return;
      }
      try {
        localStorage.setItem(key, select.value);
      } catch (_) {
        select.value = preference;
        status.textContent = t('ブラウザーの保存設定を確認してください。');
        return;
      }
      location.reload();
    });
  }
  document.addEventListener('DOMContentLoaded', setup);
  if (!en) return;

  // Legacy pages render the same labels in static HTML, live API updates,
  // and dialogs. Translate only display nodes. Preserve form/API values and
  // mark user content, document titles and chat history with translate="no".
  const excluded = 'script,style,textarea,pre,code,[translate="no"],[contenteditable],#advice,.bubble,.prior div,.fileChips,.chatRow b,.wx-question,.wx-answer,.wx-place strong,.device-bed,.bed-name,.bed-sub';
  const attrs = ['alt','placeholder','title','aria-label','aria-description','aria-valuetext','data-tip','data-label'];
  function attribute(el, name) {
    const value = el.getAttribute(name);
    if (!value || !japanese.test(value) || el.closest(excluded)) return;
    const translated = t(value);
    if (translated !== value) el.setAttribute(name, translated);
  }
  function localize(node) {
    if (node.nodeType === Node.TEXT_NODE) {
      const parent = node.parentElement;
      if (!parent || !japanese.test(node.data) || parent.closest(excluded)) return;
      if (!parent.matches('button,a,label,h1,h2,th') && isName(node.data.trim())) return;
      const translated = t(node.data);
      if (translated === node.data) return;
      if (parent.tagName === 'OPTION' && !parent.hasAttribute('value')) parent.setAttribute('value', parent.value);
      node.data = translated;
    } else if (node.nodeType === Node.ELEMENT_NODE && !node.matches(excluded)) {
      for (const name of attrs) if (node.hasAttribute(name)) attribute(node, name);
      for (const child of node.childNodes) localize(child);
    }
  }
  const observer = new MutationObserver(records => {
    for (const entry of records) {
      if (entry.type === 'attributes') attribute(entry.target, entry.attributeName);
      else if (entry.type === 'characterData') localize(entry.target);
      else for (const node of entry.addedNodes) if (node.isConnected) localize(node);
    }
  });
  document.addEventListener('DOMContentLoaded', () => {
    localize(document.documentElement);
    observer.observe(document.documentElement, {
      subtree:true, childList:true, characterData:true, attributes:true, attributeFilter:attrs
    });
  });
})();
