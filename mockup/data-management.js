// Shared by both settings themes. Only explicit user actions create files.
(() => {
  const open = document.getElementById('openData');
  const dialog = document.createElement('dialog');
  dialog.id = 'dataManager';
  dialog.className = 'sensor-modal';
  dialog.setAttribute('aria-labelledby', 'dataTitle');
  dialog.innerHTML = `
    <div class="modal-head">
      <h2 id="dataTitle">データ管理</h2>
      <button type="button" class="modal-close" aria-label="閉じる" id="dataClose">×</button>
    </div>
    <div class="modal-body">
      <div id="dataStatus" role="status" aria-live="polite"></div>
      <div id="dataHome" hidden>
        <div class="data-now">
          <div><h3>現在のデータ</h3><p id="dataCount"></p></div>
          <button type="button" class="btn-primary" id="dataSave">バックアップを作成</button>
        </div>
        <div class="data-heading">
          <h3>このPCのバックアップ</h3>
          <button type="button" class="btn-soft" id="dataImport">ファイルから復元…</button>
          <input id="dataFile" type="file" accept=".tanokami" hidden>
        </div>
        <div id="dataList"></div>
        <details><summary>保存される内容と保管方法</summary>
          <p>測定履歴、子機・センサーの登録と校正、圃場・作物、アラートを保存します。接続用の鍵やWi-Fi情報、AI設定・資料、ブラウザー内の画像や配置は含みません。</p>
          <p>PCの故障に備え、［ダウンロード］から別のドライブにも保存してください。ファイルは暗号化されていません。</p>
        </details>
      </div>
      <div id="dataPreview" hidden>
        <p id="dataSource"></p>
        <table><thead><tr><th scope="col">項目</th><th scope="col">現在</th><th scope="col">復元後</th></tr></thead><tbody></tbody></table>
        <p class="data-warning" id="dataWarning">測定履歴、子機・センサー、圃場・作物、アラートを置き換えます。接続用の鍵、AI・天気の設定は変わりません。復元直前の状態は自動保存されます。</p>
        <p>子機の読み取り設定も戻ります。接続用の鍵は変わりません。ご自身で作成したファイルだけを復元してください。</p>
        <div class="data-actions">
          <button type="button" class="btn-soft" id="dataCancel">キャンセル</button>
          <button type="button" class="btn-primary" id="dataConfirm" aria-describedby="dataWarning">この内容で復元</button>
        </div>
      </div>
      <button type="button" class="btn-soft" id="dataRetry" hidden>再読み込み</button>
    </div>`;
  document.body.append(dialog);
  const el = id => dialog.querySelector('#data' + id);
  const fmt = n => Number(n).toLocaleString(window.TANOKAMI_I18N?.locale || 'ja-JP');
  const date = t => t == null ? '記録なし' : new Date(t).toLocaleString(window.TANOKAMI_I18N?.locale || 'ja-JP', {
    year:'numeric', month:'2-digit', day:'2-digit', hour:'2-digit', minute:'2-digit', second:'2-digit', hour12:false
  });
  const count = b => '子機 ' + fmt(b.devices) + '台　測定 ' + fmt(b.readings) + '件';
  let busy = false, token = '';
  function status(text, warning = false) {
    el('Status').textContent = text;
    el('Status').classList.toggle('data-error', warning);
  }
  function home() {
    el('Preview').hidden = true;
    el('Home').hidden = false;
    el('Title').textContent = 'データ管理';
  }
  async function request(action, {id, file, confirm} = {}) {
    const headers = {'X-Tanokami-UI':'1'};
    if (id) headers['X-Tanokami-Backup'] = id;
    if (confirm) headers['X-Tanokami-Confirm'] = confirm;
    const res = await fetch('api/v1/backups/' + action, {
      method:'POST', headers, body:file || null, cache:'no-store', redirect:'error'
    });
    if (!res.ok) {
      const json = await res.json().catch(() => ({}));
      throw new Error(json.detail || '受信機でデータ管理を利用できません。Windows版を確認してください。');
    }
    if (action === 'download') return res.blob();
    if (res.status !== 204) return res.json();
  }
  async function run(label, action) {
    if (busy) return;
    busy = true;
    status(label);
    el('Retry').hidden = true;
    const focused = document.activeElement;
    dialog.querySelectorAll('button').forEach(b => b.disabled = true);
    let focus;
    try {
      focus = await action();
    } catch (error) {
      status(error instanceof TypeError ? '受信機との通信が途切れました。再読み込みして結果を確認してください。' : error.message, true);
      el('Retry').hidden = false;
      focus = el('Retry');
    } finally {
      busy = false;
      dialog.querySelectorAll('button').forEach(b => b.disabled = false);
      if (focus) focus.focus({preventScroll:true});
      else if (focused.isConnected) focused.focus({preventScroll:true});
      dialog.querySelector('.modal-body').scrollTop = 0;
    }
  }
  function button(name, handler) {
    const b = document.createElement('button');
    b.type = 'button';
    b.className = 'btn-soft';
    b.textContent = name;
    b.onclick = handler;
    return b;
  }
  async function refresh(message) {
    const {current,items} = await request('list');
    home();
    el('Count').textContent = count(current);
    const list = el('List');
    list.replaceChildren();
    if (!items.length) list.textContent = 'まだバックアップはありません。';
    for (const item of items) {
      const row = document.createElement('div');
      row.className = 'data-row';
      const text = document.createElement('div');
      const title = document.createElement('strong');
      title.textContent = date(item.created);
      const detail = document.createElement('p');
      detail.textContent = (item.safety ? '復元直前　' : '') + count(item);
      text.append(title, detail);
      const actions = document.createElement('div');
      actions.className = 'data-actions';
      actions.append(button('ダウンロード', () => run('ファイルを確認しています…', async () => {
        const blob = await request('download', item);
        const a = document.createElement('a');
        if (blob.size !== item.size) throw new Error('ファイルを最後まで受け取れませんでした。もう一度ダウンロードしてください。');
        a.href = URL.createObjectURL(blob);
        a.download = 'TANOKAMI-' + date(item.created).replace(/[^0-9]/g,'') + '.tanokami';
        a.click();
        setTimeout(() => URL.revokeObjectURL(a.href), 60000);
        status('ダウンロードを開始しました。ファイルは安全な場所に保管してください。');
      })), button('復元…', () => preview({id:item.id})));
      row.append(text,actions);
      list.append(row);
    }
    list.scrollTop = 0;
    status(message);
  }
  function preview(source) {
    run('バックアップを検証しています…', async () => {
      const data = await request('preview', source);
      token = data.token;
      const body = dialog.querySelector('tbody');
      body.replaceChildren();
      for (const [name, format] of [
        ['圃場', b => b.farm || '未設定'], ['子機', b => fmt(b.devices) + '台'],
        ['測定履歴', b => fmt(b.readings) + '件'], ['最終測定', b => date(b.latest)]
      ]) {
        const row = body.insertRow();
        const th = document.createElement('th');
        th.scope = 'row';
        th.textContent = name;
        row.append(th);
        for (const b of [data.current, data.backup]) row.insertCell().textContent = format(b);
      }
      el('Title').textContent = '復元内容の確認';
      el('Source').textContent = date(data.backup.created) + ' のバックアップ';
      el('Home').hidden = true;
      el('Preview').hidden = false;
      status('');
      return el('Cancel');
    });
  }
  function discard() {
    if (token) request('cancel',{confirm:token}).catch(() => {});
    token = '';
  }
  open.onclick = () => {
    dialog.showModal();
    el('Home').hidden = el('Preview').hidden = el('Retry').hidden = true;
    el('Title').textContent = 'データ管理';
    if (!window.TANOKAMI_SETTINGS_LIVE || window.TANOKAMI_SETTINGS_API.management !== 'windows') {
      status('受信機を設定したWindowsユーザーでサインインし、そのPCのダッシュボードから開いてください。');
      return;
    }
    if (document.getElementById('saveState').classList.contains('dirty')) {
      status('未保存の変更があります。設定を保存するか、ページを再読み込みしてから開いてください。');
      return;
    }
    run('履歴を確認しています…', () => refresh(''));
  };
  el('Save').onclick = () => run('保存して内容を検証しています…',async () => {
    await request('create');
    await refresh('このPCにバックアップを保存しました。');
    return el('Save');
  });
  el('Import').onclick = () => el('File').click();
  el('File').onchange = () => {
    const file = el('File').files[0];
    el('File').value = '';
    if (!file) return;
    if (file.size > 256 * 1024 * 1024) return status('256 MiBまでのファイルを選んでください。',true);
    preview({file});
  };
  el('Confirm').onclick = () => run('現在のデータを退避して復元しています…', async () => {
    if (!token) return;
    try {
      const result = await request('restore',{confirm:token});
      if (!result?.safety) throw new TypeError();
    } catch (error) {
      discard();
      home();
      throw error instanceof SyntaxError ? new TypeError() : error;
    }
    token = '';
    try { sessionStorage.setItem('tanokami-restored','1'); } catch {}
    location.reload();
  });
  el('Cancel').onclick = () => {discard();home();status('');el('Retry').hidden = true;el('Save').focus();};
  el('Retry').onclick = () => {discard();run('履歴を確認しています…', () => refresh(''));};
  el('Close').onclick = () => dialog.close();
  dialog.oncancel = e => {if (busy) e.preventDefault();};
  dialog.onclose = discard;
  try {
    if (sessionStorage.getItem('tanokami-restored')) {
      sessionStorage.removeItem('tanokami-restored');
      window.showToast('復元しました。復元直前のデータは［データ管理］に保存しました。');
    }
  } catch {}
})();
