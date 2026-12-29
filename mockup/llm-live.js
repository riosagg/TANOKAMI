/* LLM設定画面（llm.html）を実 API に接続する補助スクリプト。
 *
 * - 画面の「変更を保存」→ POST /api/v1/llm/config
 * - 「接続テスト」→ POST /api/v1/llm/test（実際に接続先へ問い合わせる）
 * - 資料の追加・有効/無効・削除 → /api/v1/llm/documents
 * - 「プレビュー」→ POST /api/v1/llm/chat（センサー値＋参照資料で実回答）
 *
 * mockup/llm.html の後に読み込む。操作見本は file: で開いたときに限る。
 */
(function () {
  var api = {};
  var booted = false;

  var request = window.tanokamiRequest;

  function syncJson(path) {
    try {
      var xhr = new XMLHttpRequest();
      xhr.open('GET', path, false);
      xhr.send(null);
      if (xhr.status === 200) return JSON.parse(xhr.responseText);
    } catch (e) {
    }
    return null;
  }

  api.live = false;
  api.config = null;

  api.refresh = function () {
    return request('GET', 'api/v1/llm/config').then(function (data) {
      api.config = data;
      api.live = true;
      return data;
    });
  };

  api.save = function (settings) {
    return request('POST', 'api/v1/llm/config', settings).then(function (data) {
      api.config = data;
      return data;
    });
  };

  api.test = function (target) {
    return request('POST', 'api/v1/llm/test', target || {});
  };

  api.ask = function (question, options) {
    var payload = { question: question };
    Object.keys(options || {}).forEach(function (key) { payload[key] = options[key]; });
    return request('POST', 'api/v1/llm/chat', payload);
  };

  api.addDocument = function (doc) {
    return request('POST', 'api/v1/llm/documents', doc, 165000).then(function (data) {
      return api.refresh().then(function () { return data; });
    });
  };

  api.setDocumentEnabled = function (id, enabled) {
    return request('PATCH', 'api/v1/llm/documents/' + id, { enabled: enabled }).then(function (data) {
      return api.refresh().then(function () { return data; });
    });
  };

  api.deleteDocument = function (id) {
    return request('DELETE', 'api/v1/llm/documents/' + id).then(function (data) {
      return api.refresh().then(function () { return data; });
    });
  };

  // 同期で一度だけ読む（llm.html の初期化より前に config を差し込むため）
  api.boot = function () {
    if (booted || location.protocol === 'file:') return api.config;
    booted = true;
    var data = syncJson('api/v1/llm/config');
    if (data && data.settings) {
      api.config = data;
      api.live = true;
      window.TANOKAMI_LLM = data;
      window.TANOKAMI_LLM_LIVE = true;
      var pill = document.querySelector('.demo-pill');
      if (pill) pill.textContent = '実データ';
      var foot = document.querySelector('.footer-left span:not(.demo-pill)');
      if (foot) foot.textContent = '設定・資料はサーバに保存。接続テストは実際の接続先へ問い合わせます。';
    }
    return api.config;
  };

  window.TANOKAMI_LLM_API = api;

  // 読み込み時に即座にサーバ設定を取得する（画面の初期化より先に走らせる）。
  api.boot();
  if (location.protocol !== 'file:' && !api.live) window.tanokamiReceiverError();
})();
