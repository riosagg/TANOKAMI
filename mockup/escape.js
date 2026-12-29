/* 画面で共通に使うエスケープ処理。
 *
 * 背景（セキュリティレビュー指摘1）:
 *   子機が送った `site_id` は、区画名が空の子機では `bed` に転記される。
 *   その `bed` / `cropLabel` を画面が文字列連結で innerHTML に埋めていたため、
 *   細工した地点名が運用者のブラウザーで HTML として解釈され得た。
 *
 * 方針:
 *   - 動的な値は必ず esc() を通してから innerHTML に入れる
 *   - 可能なら innerHTML を避け、textContent / dataset を使う
 */
(function () {
  var MAP = {
    '&': '&amp;',
    '<': '&lt;',
    '>': '&gt;',
    '"': '&quot;',
    "'": '&#39;'
  };

  window.esc = function (value) {
    if (value === null || value === undefined) return '';
    return String(value).replace(/[&<>"']/g, function (ch) { return MAP[ch]; });
  };

  /* 属性値用。esc と同じだが、意図を明示するために分けている。 */
  window.escAttr = window.esc;
})();
