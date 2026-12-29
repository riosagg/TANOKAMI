(function(){
  'use strict';
  const byId = id => document.getElementById(id);
  const dialog = byId('remoteDialog');
  const status = byId('remoteBadge');
  const hint = byId('remoteHint');
  const guide = byId('remoteGuide');
  const phone = byId('remotePhone');
  const url = byId('remoteURL');
  const qr = byId('remoteQR');
  const result = byId('remoteResult');
  const download = 'https://tailscale.com/download';
  const states = {
    password:['パスワード未設定','管理認証で先に管理パスワードを設定してください。'],
    missing:['未インストール','受信PCとスマホにTailscaleをインストールし、同じアカウントでログインしたら［再確認］を押します。','Tailscaleを入手 ↗',download],
    offline:['未接続','受信PCでTailscaleにログインし、接続をオンにしてください。'],
    https:['HTTPSの準備が必要','TailscaleのDNS設定でMagicDNSとHTTPSを有効にします。証明書を取得すると、このPCのDNS名は公開記録に残ります。','DNS設定を開く ↗','https://login.tailscale.com/admin/dns'],
    off:['オフ','有効にすると、Tailscaleで接続を許可した端末からアクセスできます。閲覧にも管理パスワードが必要です。証明書の公開記録にはPCのDNS名が残ります。'],
    conflict:['ポート使用中','10443を使う別のTailscale設定があります。既存の設定を確認してください。'],
    changed:['端末名が変わりました','接続を停止してから、新しい接続先で有効にし直してください。'],
    failed:['接続できません','受信PCのTailscaleを更新し、ServeとHTTPSの利用が許可されているか確認してください。','Serveの使い方 ↗','https://tailscale.com/docs/features/tailscale-serve'],
    connected:['接続済み','スマホで同じTailscaleネットワークに接続します。カメラでQRコードを読み取り、管理パスワードでログインしてください。','スマホ用Tailscaleを入手 ↗',download]
  };
  function clearPhone(){
    phone.hidden = true;
    qr.removeAttribute('src');
    url.value = '';
  }
  function render(data){
    const state = states[data.state] || states.failed;
    status.textContent = state[0];
    status.classList.toggle('connected',data.state === 'connected');
    hint.textContent = state[1];
    guide.hidden = !state[2];
    guide.textContent = state[2] || '';
    if (state[3]) guide.href = state[3];
    else guide.removeAttribute('href');
    byId('remoteOn').hidden = data.state !== 'off' || data.enabled;
    byId('remoteOff').hidden = !data.enabled;
    clearPhone();
    if (data.state === 'connected' && data.enabled && /^https:\/\/[a-z0-9-]+\.[a-z0-9-]+\.ts\.net:10443\/$/.test(data.url)) {
      url.value = data.url;
      qr.hidden = !data.qr;
      if (data.qr) qr.src = 'data:image/png;base64,' + data.qr;
      phone.hidden = false;
    }
  }
  let busy = false;
  async function run(action){
    if (busy) return;
    busy = true;
    const controls = dialog.querySelectorAll('button:not(#remoteClose)');
    controls.forEach(b => b.disabled = true);
    clearPhone();
    result.textContent = action === 'status' ? '接続を確認しています…' : '受信PCのWindows確認画面で許可してください。';
    try{
      const res = await fetch('/api/v1/management/remote-'+action,{
        method:'POST',mode:'same-origin',redirect:'error',cache:'no-store',headers:{'X-Tanokami-UI':'1'}
      });
      const data = await res.json();
      if (!res.ok || data.applied === false){
        result.textContent = data.applied === false ? 'キャンセルしました。' : data.detail || '接続を確認できません。';
        if (action !== 'status') {
          const message = result.textContent;
          busy = false;
          await run('status');
          result.textContent = message;
        } else render({state:'failed'});
      } else {
        render(data);
        result.textContent = '';
      }
    } catch {
      render({state:'failed'});
      result.textContent = '受信機に接続できません。再確認してください。';
    } finally {
      if (!dialog.open) clearPhone();
      busy = false;
      controls.forEach(b => b.disabled = false);
    }
  }
  byId('openRemote').onclick = () => {
    dialog.showModal();
    run('status');
  };
  byId('remoteClose').onclick = () => dialog.close();
  dialog.addEventListener('close',clearPhone);
  byId('remoteRefresh').onclick = () => run('status');
  byId('remoteOn').onclick = () => run('on');
  byId('remoteOff').onclick = () => run('off');
  byId('remoteCopy').onclick = async () => {
    try {
      await navigator.clipboard.writeText(url.value);
      result.textContent = 'URLをコピーしました。';
    } catch {
      url.select();
      result.textContent = '選択したURLをコピーしてください。';
    }
  };
})();
