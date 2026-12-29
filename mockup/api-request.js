/* 管理鍵はこのページのメモリだけに置く。 */
(function () {
  var adminKey = '';
  var pendingKey = null;

  function askKey() {
    if (pendingKey) return pendingKey;
    pendingKey = new Promise(function (resolve) {
      var dialog = document.createElement('dialog');
      var form = document.createElement('form');
      var label = document.createElement('label');
      var input = document.createElement('input');
      var submit = document.createElement('button');
      var cancel = document.createElement('button');
      form.method = 'dialog';
      label.textContent = '管理用APIキー ';
      input.type = 'password';
      input.autocomplete = 'off';
      input.required = true;
      submit.textContent = '認証';
      submit.value = 'ok';
      cancel.textContent = 'キャンセル';
      cancel.type = 'button';
      cancel.onclick = function () { dialog.close(); };
      dialog.setAttribute('aria-label', '管理操作の認証');
      label.appendChild(input);
      form.append(label, submit, cancel);
      dialog.appendChild(form);
      document.body.appendChild(dialog);
      dialog.addEventListener('close', function () {
        var value = dialog.returnValue === 'ok' ? input.value : '';
        input.value = '';
        dialog.remove();
        pendingKey = null;
        resolve(value);
      }, { once: true });
      dialog.showModal();
      input.focus();
    });
    return pendingKey;
  }

  var passwordDialog;
  var titles = {
    setup:['管理パスワードを設定','設定する'],
    reset:['管理パスワードを再設定','再設定する'],
    change:['管理パスワードを変更','変更する'],
    login:['管理者としてログイン','ログイン']
  };
  async function submitPassword(action, body) {
    var local = action === 'setup' || action === 'reset';
    var response = await fetch('/api/v1/' + (local ? 'management/' : 'auth/') + action, {
      method:'POST', headers:{'Content-Type':'application/json','X-Tanokami-UI':'1'},
      mode:'same-origin', redirect:'error', cache:'no-store', body:JSON.stringify(body)
    });
    var data = await response.json();
    if (!response.ok) throw new Error(data.detail || 'もう一度お試しください。');
    if (!data.applied) throw new Error('Windowsの確認画面でキャンセルしました。');
    adminKey = '';
    if ((action === 'logout' || action === 'change') && response.headers.get('X-Tanokami-Remote') === '1') {
      location.replace('/');
      return;
    }
    window.dispatchEvent(new CustomEvent('tanokami-auth', {detail:action}));
  }

  // Keep credentials out of URLs, persistent browser storage and the API-key cache.
  window.tanokamiPassword = function (action, firstVisit) {
    if (location.protocol !== 'https:') return Promise.reject(new Error('HTTPSで開いてください。'));
    if (action === 'logout') return submitPassword(action, {});
    if (passwordDialog) return passwordDialog;
    passwordDialog = new Promise(function (resolve) {
      var dialog = document.createElement('dialog');
      dialog.className = 'login-panel';
      dialog.setAttribute('aria-labelledby','loginTitle');
      var form = document.createElement('form');
      form.method = 'dialog';
      function add(tag, text, parent) {
        var el = document.createElement(tag);
        el.textContent = text;
        (parent || form).append(el);
        return el;
      }
      add('h2',titles[action][0]).id = 'loginTitle';
      var login = action === 'login';
      var changing = action === 'change';
      var native = !login && !changing;
      add('p', login ? '受信PCで設定した管理パスワードを入力してください。' :
        action === 'setup' ? '別のPCやスマホで設定の保存やAI相談をするときに使います。' :
        '変更後は、パスワードでログインしたすべての端末で再ログインが必要です。');
      function field(label, kind) {
        var input = add('input','',add('label',label));
        input.type = 'password';
        input.autocomplete = kind + '-password';
        input.required = true;
        return input;
      }
      var current = changing && field('現在のパスワード','current');
      var password = field(login ? '管理パスワード' : '新しいパスワード（15〜128文字）',login ? 'current' : 'new');
      var repeat = !login && field('もう一度入力','new');
      if (login) {
        var help = add('details','');
        add('summary','パスワードを忘れたとき',help);
        add('p','受信PCで［設定］→［管理認証］→［再設定］を開きます。自動認証がオフなら、先にオンにしてください。',help);
      }
      var status = add('p','');
      status.setAttribute('role','status');
      var actions = add('div','');
      var cancel = add('button',firstVisit ? (login ? '閲覧のみ' : 'あとで設定') : 'キャンセル', actions);
      cancel.type = 'button';
      cancel.onclick = function () { dialog.close(); };
      var submit = add('button', titles[action][1], actions);
      submit.type = 'submit';
      form.onsubmit = async function (event) {
        event.preventDefault();
        if (submit.disabled) return;
        if (!login) {
          var n = Array.from(password.value).length;
          if (n < 15 || n > 128 || !password.value.trim()) {
            status.textContent = '空白だけの入力を避け、15〜128文字で入力してください。';
            password.focus();
            return;
          }
          if (password.value !== repeat.value) {
            status.textContent = '確認用のパスワードが一致しません。';
            repeat.focus();
            return;
          }
        }
        submit.disabled = cancel.disabled = true;
        status.textContent = native ? '受信PCのWindows確認画面で許可してください。' : '確認しています…';
        try {
          var body = {password:password.value};
          if (current) body.current = current.value;
          await submitPassword(action,body);
          dialog.close('ok');
        } catch (e) {
          status.textContent = e.message;
          submit.disabled = cancel.disabled = false;
        }
      };
      dialog.oncancel = function (event) { if (submit.disabled) event.preventDefault(); };
      dialog.onclose = function () {
        form.reset();
        dialog.remove();
        passwordDialog = null;
        resolve(dialog.returnValue === 'ok');
      };
      dialog.append(form);
      document.body.append(dialog);
      dialog.showModal();
      (current || password).focus();
    });
    return passwordDialog;
  };

  if (document.documentElement.hasAttribute('data-remote-login')) {
    var remoteLogin = document.getElementById('remoteLogin');
    remoteLogin.onclick = async function () {
      if (await window.tanokamiPassword('login')) location.reload();
    };
    remoteLogin.click();
  }

  window.tanokamiRequest = async function (method, path, body, timeoutMs, signal) {
    var target = new URL(path, document.baseURI);
    if (target.origin !== location.origin || !target.pathname.startsWith('/api/v1/')) {
      throw new Error('API の接続先が正しくありません。');
    }
    // チャットは資料検索・再試行を含めて Go 側で最大5分。エラー応答を受け取る余裕を残す。
    var chat = target.pathname === '/api/v1/llm/chat';
    var waitMs = chat ? 330000 : (timeoutMs || 120000);
    var write = method !== 'GET' && method !== 'HEAD';
    var secure = location.protocol === 'https:' || ['localhost', '127.0.0.1', '[::1]'].includes(location.hostname);
    async function send(key) {
      var headers = { Accept: 'application/json' };
      if (chat) headers['X-Tanokami-Language'] = document.documentElement.lang;
      if (write && location.protocol === 'https:' && !key) headers['X-Tanokami-UI'] = '1';
      if (body != null) headers['Content-Type'] = 'application/json';
      if (write && secure && key) headers['X-Api-Key'] = key;
      var controller = new AbortController();
      if (signal?.aborted) throw new Error('送信を中止しました。');
      var cancel = function () { controller.abort(); };
      signal?.addEventListener('abort', cancel, {once:true});
      var timer = setTimeout(function () { controller.abort(); }, waitMs);
      try {
        var response = await fetch(target, { method: method, headers: headers, redirect: 'error',
          mode: 'same-origin', signal: controller.signal, body: body == null ? undefined : JSON.stringify(body) });
        var parsed = await response.json().catch(function (err) {
          if (controller.signal.aborted) throw err;
          return {};
        });
        return { response: response, data: parsed };
      } catch (err) {
        if (!controller.signal.aborted) throw err;
        throw new Error(chat ? '回答の待ち時間を超えました。' : '通信の待ち時間を超えました。');
      } finally { clearTimeout(timer); signal?.removeEventListener('abort', cancel); }
    }
    var result = await send(adminKey);
    if (write && result.response.status === 401) {
      adminKey = '';
      if (!secure) throw new Error('管理操作は HTTPS または受信PCの localhost から行ってください。');
      if (result.response.headers?.get('X-Tanokami-Password') === 'set') {
        if (!await window.tanokamiPassword('login')) throw new Error('ログインをキャンセルしました。');
        result = await send('');
      } else {
        var entered = await askKey();
        if (!entered) throw new Error('認証をキャンセルしました。');
        result = await send(entered);
        if (result.response.ok) adminKey = entered;
      }
    }
    if (!result.response.ok) {
      var detail = result.data.detail;
      var error = new Error(Array.isArray(detail) ? detail.join(' / ') : detail || 'HTTP ' + result.response.status);
      error.status = result.response.status;
      throw error;
    }
    return result.data;
  };

  window.tanokamiSetAlertState = function (id, state) {
    return window.tanokamiRequest('POST', 'api/v1/alerts/' + encodeURIComponent(id) + '/ack', { state: state });
  };
})();
