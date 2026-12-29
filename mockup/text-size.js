(function () {
  // 受信機では初期化中の HTML に含まれる操作見本を表示しない。
  if (location.protocol !== 'file:' && !/\/(sensor|usb)-setup\.html$/.test(location.pathname)) {
    document.documentElement.dataset.receiverPending = '';
  }
  var TEXT_KEY = 'tanokami.display.v1';
  var TEXT_LEVELS = { md: 1, lg: 1.07, xl: 1.14 };
  var textSize = 'md';

  try {
    var saved = JSON.parse(window.localStorage.getItem(TEXT_KEY) || 'null');
    if (saved && TEXT_LEVELS[saved.textSize]) textSize = saved.textSize;
  } catch (e) {}

  function applyTextSize(level, persist) {
    textSize = TEXT_LEVELS[level] ? level : 'md';
    document.documentElement.style.setProperty('--text-scale', String(TEXT_LEVELS[textSize]));
    document.documentElement.setAttribute('data-textsize', textSize);
    if (persist) {
      try {
        window.localStorage.setItem(TEXT_KEY, JSON.stringify({ v: 1, textSize: textSize }));
      } catch (e) {}
    }
    document.dispatchEvent(new CustomEvent('tanokami:textsize', { detail: { textSize: textSize } }));
  }

  window.TANOKAMI_TEXT = {
    key: TEXT_KEY,
    levels: TEXT_LEVELS,
    get: function () { return textSize; },
    set: function (level) { applyTextSize(level, true); }
  };

  applyTextSize(textSize, false);
})();
