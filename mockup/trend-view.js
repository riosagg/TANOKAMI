// ダッシュボードと履歴で、表示間隔の選択とグラフ上の値の読み取りを共有する。
window.TrendView = (function () {
  'use strict';
  // APIの期間は時間、表示間隔は分。子機の測定設定とは独立して扱う。
  var ranges = {
    '1h':  { label: '1時間', hours: 1, interval: 5 },
    '6h':  { label: '6時間', hours: 6, interval: 5 },
    '24h': { label: '24時間', hours: 24, interval: 15 },
    '3d':  { label: '3日', hours: 72, interval: 30 },
    '7d':  { label: '7日', hours: 168, interval: 60 },
    '30d': { label: '30日', hours: 720, interval: 360 },
    '3m':  { label: '3か月', hours: 2160, interval: 1440 },
    '6m':  { label: '半年', hours: 4320, interval: 1440 },
    '1y':  { label: '1年', hours: 8760, interval: 1440 }
  };

  function stepLabel(minutes) {
    if (minutes % 1440 === 0) return minutes / 1440 + '日';
    return minutes % 60 === 0 ? minutes / 60 + '時間' : minutes + '分';
  }

  function steps(range, forExport) {
    var choices = [5, 15, 30, 60, 180, 240, 360, 720, 1440, 2880];
    if (forExport) choices.splice(1, 0, 10);
    return choices.filter(function (step) {
      return step <= range.hours * 60 && Math.floor(range.hours * 60 / step) + 1 <= 5000;
    });
  }

  function interval(select, key) {
    var range = ranges[key];
    if (select.dataset.period !== key) {
      var previous = select.value;
      select.replaceChildren(new Option('自動（' + stepLabel(range.interval) + '）', 'auto'));
      steps(range).forEach(function (minutes) {
        select.add(new Option(stepLabel(minutes) + 'ごと', String(minutes)));
      });
      select.value = previous;
      if (select.selectedIndex < 0) select.value = 'auto';
      select.dataset.period = key;
    }
    return select.value === 'auto' ? range.interval : Number(select.value);
  }

  function tick(times, i) {
    var ts = times[i];
    if (!ts) return '—';
    var hours = (Date.parse(times[times.length - 1]) - Date.parse(times[0])) / 3600000;
    if (hours <= 24) return ts.slice(11, 16);
    if (hours > 4320) return ts.slice(2, 10).replace(/-/g, '/');
    return ts.slice(5, 10).replace('-', '/');
  }

  // 初回設置直後も最低1時間分を表示。途中と末尾の欠測はそのまま残す。
  function visiblePoints(points, step) {
    if (step !== 5 || points.length <= 13) return points;
    var first = points.findIndex(function (p) { return p.count > 0; });
    return first > 0 ? points.slice(Math.min(first, points.length - 13)) : points;
  }

  function clear(svg) {
    if (svg.removeReadout) svg.removeReadout();
  }

  function readout(svg, times, left, right, top, bottom, valueAt, resetValues) {
    clear(svg);
    if (!times.length) return;
    var ns = 'http://www.w3.org/2000/svg';
    var group = document.createElementNS(ns, 'g');
    group.setAttribute('pointer-events', 'none');
    group.setAttribute('visibility', 'hidden');
    group.innerHTML = '<line stroke="var(--ink)" stroke-dasharray="3 3" opacity=".6"/>' +
      '<rect rx="5" height="20" fill="var(--ink)"/>' +
      '<text text-anchor="middle" fill="var(--surface)" font-size="12"></text>';
    svg.appendChild(group);
    var line = group.children[0], box = group.children[1], label = group.children[2];
    var index = times.length - 1;
    var original = svg.getAttribute('aria-label') || '';
    function show(i) {
      index = Math.max(0, Math.min(times.length - 1, i));
      var x = left + (right - left) * (times.length === 1 ? 0.5 : index / (times.length - 1));
      var includeYear = String(times[0]).slice(0, 4) !== String(times[times.length - 1]).slice(0, 4);
      var stamp = String(times[index]).slice(includeYear ? 0 : 5, 16).replace(/-/g, '/').replace('T', ' ');
      var values = valueAt(index);
      label.textContent = resetValues ? stamp : stamp + ' ・ ' + values;
      group.setAttribute('visibility', 'visible');
      var limit = right - left;
      label.removeAttribute('textLength');
      var needed = label.getComputedTextLength() + 18;
      var width = Math.min(limit, needed);
      if (needed > limit) {
        label.setAttribute('lengthAdjust', 'spacingAndGlyphs');
        label.setAttribute('textLength', width - 18);
      }
      var start = Math.max(left, Math.min(right - width, x - width / 2));
      line.setAttribute('x1', x);
      line.setAttribute('x2', x);
      line.setAttribute('y1', top);
      line.setAttribute('y2', bottom);
      box.setAttribute('x', start);
      box.setAttribute('y', top);
      box.setAttribute('width', width);
      label.setAttribute('x', start + width / 2);
      label.setAttribute('y', top + 14);
      svg.setAttribute('aria-label', original + ' ' + stamp + ' ' + values);
    }
    function hide() {
      if (resetValues) resetValues();
      group.setAttribute('visibility', 'hidden');
      svg.setAttribute('aria-label', original);
    }
    function pointer(event) {
      var matrix = svg.getScreenCTM();
      if (!matrix) return;
      var x = new DOMPoint(event.clientX, event.clientY).matrixTransform(matrix.inverse()).x;
      show(Math.round((x - left) / (right - left) * (times.length - 1)));
    }
    function move(event) {
      if (event.key === 'Escape') hide();
      if (event.key !== 'ArrowLeft' && event.key !== 'ArrowRight') return;
      event.preventDefault();
      show(index + (event.key === 'ArrowLeft' ? -1 : 1));
    }
    function leave(event) { if (event.pointerType !== 'touch') hide(); }
    function focus() { show(index); }
    svg.setAttribute('tabindex', '0');
    var events = { pointerdown: pointer, pointermove: pointer, pointerleave: leave, focus: focus, blur: hide, keydown: move };
    Object.keys(events).forEach(function (name) { svg.addEventListener(name, events[name]); });
    svg.removeReadout = function () {
      Object.keys(events).forEach(function (name) { svg.removeEventListener(name, events[name]); });
      svg.removeAttribute('tabindex');
      group.remove();
      delete svg.removeReadout;
    };
  }

  return { ranges: ranges, interval: interval, stepLabel: stepLabel, tick: tick, steps: steps,
    visiblePoints: visiblePoints, readout: readout, clear: clear };
})();
