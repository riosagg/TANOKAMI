(() => {
  'use strict';
  const panel = document.getElementById('weatherPanel');
  const overview = document.getElementById('weatherOverview');
  const statusLine = document.getElementById('weatherStatus');
  const opener = document.getElementById('openWeather');
  if (location.protocol !== 'https:') return;
  const dark = location.pathname.includes('-dark');
  const headers = { 'X-Tanokami-UI': '1' };
  const local = { mode: 'same-origin', redirect: 'error', cache: 'no-store' };
  const names = { clear: '晴れ', partly_cloudy: '晴れ時々曇り', cloudy: '曇り', fog: '霧', rain: '雨', snow: '雪', sleet: 'みぞれ', thunder: '雷' };
  const time = value => new Date(value).toLocaleTimeString(window.TANOKAMI_I18N?.locale || 'ja-JP', { timeZone: 'Asia/Tokyo', hour: '2-digit', minute: '2-digit' });
  const link = (url, text) => '<a target="_blank" rel="noreferrer" href="' + url + '">' + text + '</a>';
  const openCredit = link('https://open-meteo.com/', 'Open-Meteo') + ' · ' +
    link('https://creativecommons.org/licenses/by/4.0/', 'CC BY 4.0') + '（日本語化・丸め）';
  const regionalCredit = link('https://www.weatherapi.com/', 'WeatherAPI.com') + '（日本語化・風速換算）';
  let generation = 0, loading = false;
  const sync = window.BroadcastChannel ? new BroadcastChannel('tanokami-weather') : null;
  let tools;
  const weatherButton = document.getElementById('showWeather');
  const pinnedKey = 'tanokami.weather.summary';
  let pin, expiry;
  function brief(data, forecast) {
    if (!weatherButton) return;
    clearTimeout(expiry);
    const label = document.createElement('span');
    const v = data?.values;
    label.textContent = v && data.state==='fresh' ?
      [names[v.condition]||'天気', Number.isFinite(v.temperature_c)?v.temperature_c+'°C':''].join(' ') : '天気';
    weatherButton.replaceChildren(weatherButton.querySelector('svg'),label);
    if (!v || data.state!=='fresh') return;
    const rain = forecast?.points?.find(p=>Date.parse(p.end_at)>Date.now() && ['rain','thunder'].includes(p.condition));
    if (rain) {
      const info=document.createElement('span');
      info.className='wx-brief';
      const stamp=new Date(rain.start_at).toLocaleString(window.TANOKAMI_I18N?.locale || 'ja-JP',{timeZone:'Asia/Tokyo',day:'numeric',hour:'numeric'});
      info.textContent=stamp+' 雨予報'+(Number.isFinite(rain.probability_pct)?' '+rain.probability_pct+'%':'');
      weatherButton.append(info);
    }
    const end=Math.min(Date.now()+900000,...[data.expires_at,forecast?.expires_at].filter(Boolean).map(Date.parse));
    expiry=setTimeout(()=>brief(null),Math.max(0,end-Date.now()));
  }
  function invalidate() {
    generation++;
    brief(null);
    if (panel) { panel.hidden = true; panel.replaceChildren(); }
    tools?.reset();
    refresh();
  }

  async function call(action, body = {}) {
    const res = await fetch('api/v1/weather/' + action, { ...local, method: 'POST', signal: AbortSignal.timeout(15000),
      headers: { ...headers, 'Content-Type': 'application/json',
        ...(action === 'preview' ? {'X-Tanokami-Language': document.documentElement.lang} : {}) }, body: JSON.stringify(body) });
    const data = await res.json();
    if (!res.ok) throw new Error(typeof data.detail === 'string' ? data.detail : '天気の設定を確認してください。');
    return data;
  }
  function render(data) {
    if (!panel) return;
    statusLine.replaceChildren();
    brief(data);
    tools?.forecast(data);
    panel.hidden = data.state === 'off' && !data.paused;
    if (panel.hidden) {
      panel.replaceChildren();
      statusLine.textContent = '天気の表示はオフです。';
      const setup = document.createElement('button');
      setup.type = 'button';
      setup.textContent = '天気を設定';
      setup.onclick = configure;
      statusLine.append(setup);
      return;
    }
    if (!panel.childElementCount) {
      panel.classList.toggle('wx-dark', dark);
      panel.innerHTML = '<div class="wx-place"><small></small><strong></strong></div><div class="wx-values"></div>' +
        '<div class="wx-meta"><span></span><small></small></div><button type="button" aria-haspopup="dialog">天気の設定</button>';
      panel.querySelector('button').onclick = configure;
    }
    const values = panel.querySelector('.wx-values');
    const v = data.values;
    const isModel = data.kind === 'model';
    values.replaceChildren();
    panel.querySelector('.wx-place small').textContent = data.state === 'stale' ? '前回の天気' : '屋外の天気';
    panel.querySelector('.wx-place strong').textContent = data.paused ? '取得を停止中' : data.label || '';
    const metric = (label, value) => {
      const item = document.createElement('div');
      const title = document.createElement('small');
      title.textContent = label;
      const figure = document.createElement('strong');
      figure.textContent = value;
      item.append(title, figure);
      values.append(item);
    };
    const fmt = (n, unit) => Number.isFinite(n) ? Number(n.toFixed(1)) + ' ' + unit : '—';
    if (v) {
      metric(names[v.condition] || '気温', fmt(v.temperature_c, '℃'));
      metric('湿度', fmt(v.humidity_pct, '%'));
      metric('風速', fmt(v.wind_ms, 'm/s'));
      if (v.interval_seconds && v.precipitation_mm != null) metric('直前' + v.interval_seconds / 60 + '分の降水量', fmt(v.precipitation_mm, 'mm'));
    } else {
      values.textContent = data.paused ? '商用への切り替えを完了してください。' : '天気を取得できません';
    }
    const stamp = v ? (isModel ? 'モデル推定 · ' : '地域の天気 · ') + time(data.valid_at) +
      (data.time_kind === 'updated' ? ' 更新' : ' 対象') + '（日本時間）' : '';
    panel.querySelector('.wx-meta span').textContent = data.needs_attention ? stamp + ' キーと利用枠を確認' :
      stamp || (data.next_attempt_at ? '次の確認 ' + time(data.next_attempt_at) + '（日本時間）' : '');
    panel.querySelector('.wx-meta small').innerHTML = data.provider ? (isModel ? openCredit : regionalCredit) : '';
  }
  async function refresh() {
    if ((!overview?.open && !pin?.checked) || loading || document.hidden) return;
    if (panel.hidden) statusLine.textContent = '天気を確認しています…';
    const id = generation;
    loading = true;
    try {
      const data = await call('current');
      if (id === generation) render(data);
    } catch {
      if (id === generation) render({state: 'unavailable'});
    } finally {
      loading = false;
      if (id !== generation && overview.open && panel.hidden) refresh();
    }
  }

  async function configure(feature) {
    const dialog = document.createElement('dialog');
    dialog.id = 'weatherDialog';
    dialog.classList.toggle('wx-dark', dark);
    dialog.setAttribute('aria-labelledby', 'wxTitle');
    dialog.innerHTML = `
      <header><h2 id="wxTitle">屋外の天気</h2><button type="button" id="wxClose" aria-label="閉じる">×</button></header>
      <form autocomplete="off">
        <fieldset hidden>
          <div class="wx-pair">
            <label>利用目的<select id="wxUsage" required>
              <option value="">選択してください</option><option value="noncommercial">非商用</option><option value="commercial">商用</option>
            </select></label>
            <label>天気の提供元<select id="wxProvider" required></select></label>
          </div>
          <div id="wxTerms"></div>
          <label id="wxAuth" hidden>APIキー<input type="password" id="wxKey" autocomplete="new-password" maxlength="256" spellcheck="false"></label>
          <label>天気を表示する地点<select id="wxSource">
            <option value="city">市区町村から選ぶ</option><option value="browser">現在地を使う</option>
          </select></label>
          <div id="wxCity">
            <div class="wx-row"><input id="wxName" placeholder="例　松本市" aria-label="市区町村名" maxlength="50"><button type="button" id="wxSearch">検索</button></div>
            <select id="wxChoices" aria-label="検索結果" hidden></select>
          </div>
          <div id="wxBrowser" hidden><button type="button" id="wxLocate">現在地を取得</button> <span id="wxPoint"></span></div>
          <div id="wxExtras" hidden>
            <label class="wx-consent"><input type="checkbox" id="wxFuture">時間別予報を表示（24時間）</label>
            <label class="wx-consent"><input type="checkbox" id="wxPast"><span></span></label>
            <label id="wxInstallation" hidden>設置日（空欄なら設定時点から）<input id="wxSince" type="date"></label>
          </div>
          <label class="wx-consent"><input type="checkbox" id="wxConsent" required><span></span></label>
        </fieldset>
        <p role="status" id="wxMessage">設定を確認しています…</p>
        <footer hidden><button type="button" id="wxDisable">オフにする</button><button type="submit">確認して保存</button></footer>
      </form>`;
    const $ = selector => dialog.querySelector(selector);
    const fields = $('fieldset'), message = $('#wxMessage'), key = $('#wxKey');
    const usage = $('#wxUsage'), provider = $('#wxProvider'), source = $('#wxSource'), consent = $('#wxConsent');
    const city = $('#wxName'), choices = $('#wxChoices');
    let status, position, busy = false;
    const active = () => status.providers.find(p => p.id === provider.value);
    function notice(text, error = false) {
      message.textContent = text;
      message.classList.toggle('wx-error', error);
    }
    function clearChoices() {
      choices.hidden = true;
      choices.replaceChildren();
    }
    function changePlace() {
      clearChoices();
      position = null;
      $('#wxPoint').textContent = '';
      $('#wxCity').hidden = source.value !== 'city';
      $('#wxBrowser').hidden = source.value !== 'browser';
      consent.checked = false;
      const p = active();
      const caps = status.capabilities?.[p?.id];
      $('#wxExtras').hidden = !caps;
      const keep = p?.id === status.provider && usage.value === status.usage && source.value === 'saved';
      $('#wxFuture').checked = feature === 'forecast' || (keep && status.forecast_enabled);
      $('#wxPast').checked = feature === 'history' || (keep && status.history_enabled);
      $('#wxPast + span').textContent = window.TANOKAMI_I18N.en ? 'Compare past weather (up to ' + caps?.history_days + ' days)' : '過去の天気と比較（最大' + caps?.history_days + '日）';
      $('#wxSince').value = '';
      $('#wxSince').max = new Date().toLocaleDateString('sv-SE',{timeZone:'Asia/Tokyo'});
      $('#wxPast').onchange = () => {
        $('#wxInstallation').hidden = !$('#wxPast').checked || (source.value === 'saved' && !!status.place_since);
        consent.checked = false;
      };
      $('#wxPast').onchange();
      $('#wxFuture').onchange = () => { consent.checked = false; };
      $('#wxConsent + span').textContent = p && window.TANOKAMI_I18N.en ?
        'I agree to send ' + (source.value === 'city' ? 'the place name when searching and ' : '') +
        'approximate coordinates (two decimal places) when saving or refreshing to ' + p.name + '.' :
        p ? p.name + ' に' +
        (source.value === 'city' ? '検索時に地名、' : '') + '保存時と更新時に概略位置（小数2桁）を送信することに同意します。' : '先に利用目的を選んでください。';
      notice(status.paused || (status.provider === 'open-meteo' && usage.value === 'commercial') ?
        '商用で検索または保存すると、切り替えが完了するまで無料版の取得を停止します。' : '');
    }
    function changeProvider() {
      const p = active();
      key.value = '';
      $('#wxAuth').hidden = !p?.needs_key;
      key.required = !!p?.needs_key && !(status.has_key && p.id === status.provider);
      key.placeholder = key.required ? '提供元で発行したキー' : '空欄で保存済みのキーを使用';
      $('#wxTerms').innerHTML = !p ? '' : p.id === 'open-meteo' ?
        '非商用限定・キー不要　' + link('https://open-meteo.com/en/terms', '利用条件') + '　地名 © ' + link('https://www.geonames.org/', 'GeoNames') :
        link('https://www.weatherapi.com/pricing', '利用条件とAPIキーの取得') + '　契約の利用範囲をご確認ください。';
      changePlace();
    }
    function changeUsage() {
      const keep = provider.value || status.provider;
      provider.replaceChildren();
      for (const p of status.providers) {
        if (usage.value && (usage.value !== 'commercial' || p.commercial)) provider.add(new Option(p.name, p.id));
      }
      if ([...provider.options].some(o => o.value === keep)) provider.value = keep;
      provider.disabled = !usage.value;
      changeProvider();
    }
    function request() {
      if (!active() || !usage.value) throw new Error('利用目的と提供元を選んでください。');
      if (!consent.checked) throw new Error('送信内容を確認し、同意にチェックしてください。');
      if (key.required && !key.value) throw new Error('APIキーを入力してください。');
      const req = { version: status.version, provider: provider.value, usage: usage.value, consent: true };
      if (active().needs_key) {
        if (key.value) req.api_key = key.value;
        else req.reuse_key = true;
      }
      return req;
    }
    async function perform(label, action) {
      if (busy) return;
      busy = fields.disabled = true;
      dialog.querySelectorAll('button').forEach(b => b.disabled = true);
      notice(label);
      try {
        await action();
      } catch (e) {
        notice(e.name === 'TimeoutError' || e instanceof TypeError ? '受信機の応答がありません。設定を開き直してください。' : e.message, true);
        if (status && usage.value === 'commercial' && status.provider === 'open-meteo') refresh();
      } finally {
        busy = fields.disabled = false;
        dialog.querySelectorAll('button').forEach(b => b.disabled = false);
      }
    }
    function finish(data, text) {
      generation++;
      sync?.postMessage('reset');
      tools?.reset();
      render(data);
      key.value = '';
      fields.hidden = $('footer').hidden = true;
      notice(text);
      $('#wxClose').focus();
    }
    $('#wxClose').onclick = () => dialog.close();
    dialog.oncancel = e => { if (busy) e.preventDefault(); };
    dialog.onclose = () => { key.value = ''; dialog.remove(); };
    usage.onchange = changeUsage;
    provider.onchange = changeProvider;
    source.onchange = changePlace;
    city.oninput = clearChoices;
    $('#wxLocate').onclick = () => perform('現在地を確認しています…', async () => {
      position = null;
      $('#wxPoint').textContent = '';
      const coords = await new Promise((resolve, reject) => {
        const fail = () => reject(new Error('現在地を取得できません。市区町村からも選べます。'));
        if (!navigator.geolocation) return fail();
        navigator.geolocation.getCurrentPosition(p => resolve(p.coords), fail, {timeout: 10000, maximumAge: 0});
      });
      position = {lat: +coords.latitude.toFixed(2), lon: +coords.longitude.toFixed(2)};
      $('#wxPoint').textContent = position.lat + ', ' + position.lon;
      notice(coords.accuracy > 2000 ? '位置の誤差が大きいため、市区町村からの選択をおすすめします。' : 'この位置を登録できます。移動しても追跡しません。');
    });
    function search() {
      perform('市区町村を検索しています…', async () => {
        clearChoices();
        if (city.value.trim().length < 2) throw new Error('市区町村名を2文字以上入力してください。');
        const result = await call('search', {...request(), name:city.value.trim()});
        for (const c of result.choices) choices.add(new Option(c.label, c.id));
        choices.hidden = !choices.length;
        notice(choices.length ? '保存する地点を確認してください。' : '候補がありません。地名やローマ字表記をお試しください。');
        if (status.provider === 'open-meteo' && usage.value === 'commercial') { generation++; refresh(); }
      });
    }
    $('#wxSearch').onclick = search;
    city.onkeydown = e => { if (e.key === 'Enter' && !e.isComposing) { e.preventDefault(); search(); } };
    $('form').onsubmit = e => {
      e.preventDefault();
      perform('天気を確認しています…', async () => {
        const req = {...request(), source:source.value};
        if (!$('#wxExtras').hidden) {
          req.forecast_enabled = $('#wxFuture').checked;
          req.history_enabled = $('#wxPast').checked;
          if (!$('#wxInstallation').hidden && $('#wxSince').value) req.place_since = $('#wxSince').value;
        }
        if (req.source === 'browser') {
          if (!position) throw new Error('現在地を取得してください。');
          Object.assign(req, position);
        } else if (req.source === 'city') {
          if (!choices.value) throw new Error('市区町村を検索してください。');
          req.candidate_id = choices.value;
        }
        const saved = await call('save', req);
        finish(saved.current, saved.status.label + ' の天気を保存しました。概要の［天気］から確認できます。');
      });
    };
    $('#wxDisable').onclick = () => {
      if (!confirm(window.TANOKAMI_I18N.t('登録地点と天気のAPIキーを削除し、天気の取得を停止しますか？'))) return;
      perform('停止しています…', async () => {
        await call('disable', {version:status.version});
        finish({state:'off'}, '登録地点とキーを削除し、天気の取得を停止しました。');
      });
    };
    document.body.append(dialog);
    dialog.showModal();
    await perform('設定を確認しています…', async () => {
      status = await call('status');
      if (status.label) source.add(new Option('登録済み · ' + status.label, 'saved'), 0);
      source.value = status.label ? 'saved' : 'city';
      usage.value = status.paused ? 'commercial' : status.usage;
      changeUsage();
      $('#wxDisable').hidden = !status.provider;
      fields.hidden = $('footer').hidden = false;
    });
  }
  async function start() {
    const mode = opener ? window.TANOKAMI_SETTINGS_API?.management :
      (await fetch('api/v1/settings', {...local, headers})).headers.get('X-Tanokami-Management');
    if (mode !== 'windows') return;
    tools = window.tanokamiWeatherTools?.({call, configure, dark, names, time, openCredit, regionalCredit, panel, brief});
    if (sync) sync.onmessage = invalidate;
    window.addEventListener('pagehide', () => { tools?.reset(); if (panel) panel.hidden = true; });
    if (opener) {
      opener.onclick = configure;
      opener.hidden = false;
    } else if (panel) {
      const button = document.getElementById('showWeather');
      const option = document.createElement('label');
      pin = document.createElement('input');
      pin.type='checkbox';
      try { pin.checked=localStorage.getItem(pinnedKey)==='1'; } catch {}
      option.append(pin,' 概要にも天気を表示して更新する');
      overview.querySelector('header').after(option);
      pin.onchange=()=>{
        try {localStorage.setItem(pinnedKey,pin.checked?'1':'0');} catch {}
        if(pin.checked) refresh();
      };
      if(pin.checked) refresh();
      button.hidden = false;
      button.onclick = () => {
        overview.showModal();
        refresh();
      };
      overview.querySelector('header button').onclick = () => overview.close();
      overview.addEventListener('click', e => {
        const r = overview.getBoundingClientRect();
        if (e.target === overview && (e.clientX < r.left || e.clientX > r.right ||
            e.clientY < r.top || e.clientY > r.bottom)) overview.close();
      });
      overview.addEventListener('close', () => {
        generation++;
        panel.hidden = true;
        panel.replaceChildren();
        statusLine.replaceChildren();
        tools?.reset();
        if(!pin.checked) brief(null);
        else refresh();
      });
      setInterval(refresh, 60000);
      document.addEventListener('visibilitychange', refresh);
      window.addEventListener('pageshow', e => { if (e.persisted) refresh(); });
    }
  }
  start().catch(() => {});
})();
