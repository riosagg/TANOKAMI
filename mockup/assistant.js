(function () {
  if (document.getElementById('odAssistPanel')) return;

  // Only construct known elements. Treat every part of the reply as untrusted text.
  window.tanokamiRenderAnswer = function (area, text, highlight) {
    const lines = String(text || '').split(/\r?\n/).map(line => line.trim()).filter(Boolean);
    area.translate = false;
    area.replaceChildren();
    let list;
    const lead = highlight && lines.length >= 2 && lines[0].length <= 65 && !/^[-*] /.test(lines[0]);
    lines.forEach((line, i) => {
      const bullet = /^[-*]\s+/.test(line);
      const heading = /^#{1,6}\s+/.test(line);
      if (!bullet) list = null;
      if (bullet && !list) {
        list = document.createElement('ul');
        area.append(list);
      }
      const part = document.createElement(bullet ? 'li' : heading || (lead && !i) ? 'h3' : 'p');
      if (lead && i === 1 && lines.length > 2 && !heading && !bullet) part.className = 'observation';
      const pieces = line.replace(/^(?:#{1,6}|[-*])\s+/, '').split('**');
      pieces.forEach((piece, j) => {
        if (j % 2 && j < pieces.length - 1) {
          const strong = document.createElement('strong');
          strong.textContent = piece;
          part.append(strong);
        } else part.append((j % 2 ? '**' : '') + piece);
      });
      (list || area).append(part);
    });
  };

  var STORAGE_KEY = 'tanokami.assistant.v1';
  var MIN_WIDTH = 320;
  var MAX_WIDTH = 720;
  var DEFAULT_WIDTH = 380;
  var pageMap = {
    index: { label: '概要', chip: 'node-04 停止', warn: true },
    history: { label: '時系列', chip: 'node-04 欠測', warn: true },
    devices: { label: '子機', chip: 'node-04 停止', warn: true },
    sensors: { label: '子機とセンサー', chip: 'pH校正 12/12', warn: false },
    alerts: { label: 'アラート', chip: '未解決 2件', warn: true },
    llm: { label: 'LLM設定', chip: '', warn: false },
    settings: { label: '設定', chip: '圃場と表示', warn: false }
  };

  function readJSON(key) {
    try {
      var raw = window.localStorage.getItem(key);
      return raw ? JSON.parse(raw) : null;
    } catch (e) {
      return null;
    }
  }

  // プレビューと同じ通信処理を使う。
  var requestJSON = window.tanokamiRequest;

  // 起動時にサーバの LLM 設定を読む（同期）。
  // 定型文はファイルで開いた操作見本だけに使う。
  //
  // **同期 XHR には timeout を設定できない**（InvalidAccessError になる）。
  // サーバが同じ PC 上にある前提なので、同期でも待ち時間は無視できる。
  function bootLive() {
    if (location.protocol === 'file:') return;
    var sub = document.querySelector('.od-assist-sub');
    if (sub) sub.textContent = 'AI設定を取得できません';
    var foot = document.querySelector('.od-assist-foot span');
    if (foot) foot.textContent = '接続を確認してください';
    try {
      var xhr = new XMLHttpRequest();
      xhr.open('GET', 'api/v1/llm/config', false);
      xhr.send(null);
      if (xhr.status !== 200) return;
      var data = JSON.parse(xhr.responseText || '{}');
      if (!data || !data.settings) return;
      live.on = true;
      live.provider = data.settings.provider || '';
      live.model = data.settings.model || '';
      // 画面の表示を実データに合わせる
      if (sub) {
        sub.innerHTML = '<span class="dot live"></span>相談先<span class="od-assist-sep">・</span>' +
          '<span id="odAssistModel"></span>';
      }
      var modelEl = document.getElementById('odAssistModel');
      if (modelEl) modelEl.textContent = live.model || live.provider;
      if (foot) foot.textContent = '実AIの回答 / センサー値と資料を参照';
      // LLM の設定（プロンプト等）も引き継ぐ
      if (data.settings.prompt) llm.prompt = data.settings.prompt;
      if (data.settings.node_scope) llm.nodeScope = data.settings.node_scope;
    } catch (e) {
      live.on = false;
    }
  }

  function currentPageKey() {
    var file = window.location.pathname.split('/').pop().toLowerCase();
    if (!file || file === 'index.html' || file === 'index-dark.html') return 'index';
    return file.replace(/-dark\.html$/, '').replace(/\.html$/, '');
  }

  function nowIso() {
    return new Date().toISOString();
  }

  function uid(prefix) {
    return prefix + '-' + Date.now().toString(36) + '-' + Math.random().toString(36).slice(2, 7);
  }

  function cleanText(value, max) {
    return typeof value === 'string' ? value.replace(/\s+/g, ' ').trim().slice(0, max) : '';
  }

  function validIso(value) {
    var date = new Date(value);
    return isNaN(date.getTime()) ? nowIso() : date.toISOString();
  }

  function sanitizeMessages(list) {
    if (!Array.isArray(list)) return [];
    return list.filter(function (message) {
      return message && (message.role === 'user' || message.role === 'assistant') && typeof message.text === 'string';
    }).slice(-40).map(function (message) {
      return {
        role: message.role,
        text: message.text.slice(0, 4000),
        refs: Array.isArray(message.refs) ? message.refs.filter(function (ref) { return typeof ref === 'string'; }).slice(0, 4) : []
      };
    });
  }

  function titleFromMessages(messages) {
    var first = messages.filter(function (message) { return message.role === 'user'; })[0];
    return first ? cleanText(first.text, 28) : '';
  }

  function sanitizeProject(raw) {
    if (!raw || typeof raw !== 'object') return null;
    var name = cleanText(raw.name, 40);
    if (!name) return null;
    return {
      id: cleanText(raw.id, 60) || uid('p'),
      name: name,
      note: cleanText(raw.note, 120),
      scope: cleanText(raw.scope, 40),
      createdAt: validIso(raw.createdAt),
      updatedAt: validIso(raw.updatedAt)
    };
  }

  function sanitizeThread(raw, projectIds) {
    if (!raw || typeof raw !== 'object') return null;
    var projectId = cleanText(raw.projectId, 60);
    if (projectIds.indexOf(projectId) === -1) return null;
    var messages = sanitizeMessages(raw.messages);
    return {
      id: cleanText(raw.id, 60) || uid('t'),
      projectId: projectId,
      title: cleanText(raw.title, 40) || titleFromMessages(messages) || '新しい会話',
      messages: messages,
      createdAt: validIso(raw.createdAt),
      updatedAt: validIso(raw.updatedAt)
    };
  }

  function sortByUpdated(a, b) {
    return new Date(b.updatedAt).getTime() - new Date(a.updatedAt).getTime();
  }

  function defaultProject() {
    return {
      id: 'p-default',
      name: '水管理',
      note: 'B-2の通信停止と水管理',
      scope: '圃場全体',
      createdAt: nowIso(),
      updatedAt: nowIso()
    };
  }

  function makeThread(projectId, messages, title) {
    var safeMessages = sanitizeMessages(messages);
    return {
      id: uid('t'),
      projectId: projectId,
      title: title || titleFromMessages(safeMessages) || '新しい会話',
      messages: safeMessages,
      createdAt: nowIso(),
      updatedAt: nowIso()
    };
  }

  function loadState() {
    var saved = readJSON(STORAGE_KEY) || {};
    var projects = [];

    if (Array.isArray(saved.projects)) {
      saved.projects.forEach(function (raw) {
        var project = sanitizeProject(raw);
        if (project && !projects.some(function (item) { return item.id === project.id; })) projects.push(project);
      });
    }
    if (!projects.length) projects.push(defaultProject());

    var projectIds = projects.map(function (project) { return project.id; });
    var activeProjectId = projectIds.indexOf(saved.activeProjectId) !== -1 ? saved.activeProjectId : projects[0].id;
    var threads = [];

    if (Array.isArray(saved.threads)) {
      saved.threads.forEach(function (raw) {
        var thread = sanitizeThread(raw, projectIds);
        if (thread && !threads.some(function (item) { return item.id === thread.id; })) threads.push(thread);
      });
    }

    var legacyMessages = sanitizeMessages(saved.messages);
    if (!threads.length && legacyMessages.length) {
      threads.push(makeThread(activeProjectId, legacyMessages, '以前の会話'));
    }
    if (!threads.length) threads.push(makeThread(activeProjectId, []));

    var activeThread = threads.filter(function (thread) {
      return thread.id === saved.activeThreadId && thread.projectId === activeProjectId;
    })[0];

    if (!activeThread) {
      activeThread = threads.filter(function (thread) {
        return thread.projectId === activeProjectId;
      }).sort(sortByUpdated)[0];
    }
    if (!activeThread) {
      activeThread = makeThread(activeProjectId, []);
      threads.push(activeThread);
    }

    return {
      v: 2,
      open: !!saved.open,
      unread: !!saved.unread,
      width: typeof saved.width === 'number' && isFinite(saved.width) ? Math.min(Math.max(Math.round(saved.width), MIN_WIDTH), MAX_WIDTH) : DEFAULT_WIDTH,
      activeProjectId: activeProjectId,
      activeThreadId: activeThread.id,
      projects: projects,
      threads: threads
    };
  }

  var key = currentPageKey();
  var page = pageMap[key] || pageMap.index;
  var llm = readJSON('tanokami.llm.v1') || {};
  var model = typeof llm.model === 'string' && llm.model ? llm.model : 'gpt-5.1';
  var state = loadState();
  var view = 'chat';
  var historyFilter = 'all';
  var historyQuery = '';
  var editingProjectId = null;
  var pending = {};
  var els = {};

  // 実 API 接続の状態。
  //   live=true  : サーバの /api/v1/llm/chat を呼ぶ（LM Studio / クラウド）
  var live = { on: false, model: '', provider: '' };

  function saveState() {
    try {
      window.localStorage.setItem(STORAGE_KEY, JSON.stringify({
        v: 2,
        open: state.open,
        unread: state.unread,
        width: state.width,
        activeProjectId: state.activeProjectId,
        activeThreadId: state.activeThreadId,
        projects: state.projects,
        threads: state.threads
      }));
    } catch (e) {}
  }

  function projectById(id) {
    return state.projects.filter(function (project) { return project.id === id; })[0] || null;
  }

  function activeProject() {
    return projectById(state.activeProjectId) || state.projects[0];
  }

  function threadById(id) {
    return state.threads.filter(function (thread) { return thread.id === id; })[0] || null;
  }

  function activeThread() {
    var thread = threadById(state.activeThreadId);
    if (!thread) {
      thread = state.threads.filter(function (item) {
        return item.projectId === state.activeProjectId;
      }).sort(sortByUpdated)[0];
      if (!thread) {
        thread = makeThread(state.activeProjectId, []);
        state.threads.push(thread);
      }
      state.activeThreadId = thread.id;
    }
    return thread;
  }

  function isBusy(threadId) {
    return !!pending[threadId || state.activeThreadId];
  }

  function stats() {
    var data = window.TANOKAMI_DATA || {};
    var nodes = Array.isArray(data.nodes) ? data.nodes : [];
    var online = nodes.filter(function (node) { return node.status !== 'offline'; }).length;
    var updated = typeof data.updated === 'string' && data.updated.length >= 16 ? data.updated.slice(11, 16) : '06:00';
    return {
      online: nodes.length ? online : 11,
      total: nodes.length || 12,
      updated: updated
    };
  }

  function buildChips() {
    if (location.protocol !== 'file:') return [{ label: page.label, warn: false }];
    var info = stats();
    var chips = [
      { label: page.label, warn: false },
      { label: '最終受信 ' + info.updated, warn: false },
      { label: 'オンライン ' + info.online + '/' + info.total, warn: false }
    ];
    if (key === 'llm') chips.push({ label: model, warn: false });
    else if (page.chip) chips.push({ label: page.chip, warn: page.warn });
    return chips;
  }

  function iconSparkle(size) {
    return '<svg width="' + size + '" height="' + size + '" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M12 3l1.7 5.3L19 10l-5.3 1.7L12 17l-1.7-5.3L5 10l5.3-1.7L12 3z"/><path d="M19 16l.7 2.3L22 19l-2.3.7L19 22l-.7-2.3L16 19l2.3-.7L19 16z"/></svg>';
  }

  function iconGear() {
    return '<svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.7 1.7 0 0 0 .3 1.9l.1.1a2 2 0 1 1-2.8 2.8l-.1-.1a1.7 1.7 0 0 0-1.9-.3 1.7 1.7 0 0 0-1 1.5V21a2 2 0 1 1-4 0v-.1a1.7 1.7 0 0 0-1.1-1.5 1.7 1.7 0 0 0-1.9.3l-.1.1a2 2 0 1 1-2.8-2.8l.1-.1a1.7 1.7 0 0 0 .3-1.9 1.7 1.7 0 0 0-1.5-1H3a2 2 0 1 1 0-4h.1a1.7 1.7 0 0 0 1.5-1.1 1.7 1.7 0 0 0-.3-1.9l-.1-.1a2 2 0 1 1 2.8-2.8l.1.1a1.7 1.7 0 0 0 1.9.3H9a1.7 1.7 0 0 0 1-1.5V3a2 2 0 1 1 4 0v.1a1.7 1.7 0 0 0 1 1.5 1.7 1.7 0 0 0 1.9-.3l.1-.1a2 2 0 1 1 2.8 2.8l-.1.1a1.7 1.7 0 0 0-.3 1.9V9a1.7 1.7 0 0 0 1.5 1H21a2 2 0 1 1 0 4h-.1a1.7 1.7 0 0 0-1.5 1z"/></svg>';
  }

  function iconChevron() {
    return '<svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M9 6l6 6-6 6"/></svg>';
  }

  function iconPaperclip() {
    return '<svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M20 11l-8.5 8.5a5.5 5.5 0 0 1-7.8-7.8L12 3.5a3.7 3.7 0 0 1 5.2 5.2L9 16.9a1.9 1.9 0 0 1-2.7-2.7l7.6-7.6"/></svg>';
  }

  function iconSend() {
    return '<svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M12 19V5"/><path d="M6 11l6-6 6 6"/></svg>';
  }

  function iconRef() {
    return '<svg width="10" height="10" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true"><path d="M5 12h14"/></svg>';
  }

  function iconArrow() {
    return '<svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M5 12h14"/><path d="M13 6l6 6-6 6"/></svg>';
  }

  function iconHistory() {
    return '<svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M4 12a8 8 0 1 0 2.3-5.7"/><path d="M4 4v4h4"/><path d="M12 8v4l3 2"/></svg>';
  }

  function iconPencil() {
    return '<svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M4 20h4l10.5-10.5a2.8 2.8 0 0 0-4-4L4 16v4z"/><path d="M13.5 6.5l4 4"/></svg>';
  }

  function iconPlus() {
    return '<svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" aria-hidden="true"><path d="M12 5v14"/><path d="M5 12h14"/></svg>';
  }

  function iconBack() {
    return '<svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M15 6l-6 6 6 6"/></svg>';
  }

  function iconSearch() {
    return '<svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" aria-hidden="true"><circle cx="11" cy="11" r="6"/><path d="M16 16l4 4"/></svg>';
  }

  function iconClose() {
    return '<svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" aria-hidden="true"><path d="M6 6l12 12"/><path d="M18 6L6 18"/></svg>';
  }

  // The file:// mock keeps its standalone assistant. The receiver has one dialog.
  if (location.protocol !== 'file:' && window.TanokamiConsult) {
    window.tanokamiLegacyChats = () => {
      const rows=[];
      for(const t of loadState().threads){
        const turns=[];
        let prior='';
        for(const m of t.messages){
          if(m.role==='user')prior=m.text;
          else if(prior&&m.text){
            turns.push({question:prior,answer:m.text,refs:m.refs.join('　')});
            prior='';
          }
        }
        if(turns.length)rows.push({id:t.id,legacy:true,updatedAt:t.updatedAt,turns});
      }
      return rows;
    };
    window.tanokamiDeleteLegacy = id => {
      const saved=readJSON(STORAGE_KEY);
      if(!saved)return;
      if(saved.threads?.length)saved.threads=saved.threads.filter(t=>t.id!==id);
      else delete saved.messages;
      localStorage.setItem(STORAGE_KEY,JSON.stringify(saved));
    };
    const fab=document.createElement('button');
    fab.type='button';
    fab.className='od-assist-fab';
    fab.id='odAssistFab';
    fab.setAttribute('aria-label',fab.title='AIに相談');
    fab.setAttribute('aria-haspopup','dialog');
    fab.setAttribute('aria-controls','fieldConsult');
    fab.setAttribute('aria-expanded','false');
    fab.innerHTML=iconSparkle(22);
    document.body.append(fab);
    const launch=()=>{window.TanokamiConsult();window.openFieldConsult();};
    fab.onclick=launch;
    document.querySelectorAll('[data-assist-open]').forEach(b=>b.addEventListener('click',launch));
    return;
  }

  var markup = '' +
    '<div class="od-assist-panel" id="odAssistPanel" role="dialog" aria-label="圃場アシスタント" aria-modal="false" aria-hidden="true">' +
      '<div class="od-assist-resize" id="odAssistResize" role="separator" aria-orientation="vertical" aria-label="幅を調整" aria-valuemin="' + MIN_WIDTH + '" aria-valuemax="' + MAX_WIDTH + '" aria-valuenow="' + DEFAULT_WIDTH + '" tabindex="0" title="ドラッグで幅を調整 / ダブルクリックで既定に戻す"><span></span></div>' +
      '<div class="od-assist-head">' +
        '<span class="od-assist-mark" aria-hidden="true">' + iconSparkle(17) + '</span>' +
        '<div class="od-assist-head-copy">' +
          '<strong class="od-assist-title">圃場アシスタント</strong>' +
          '<span class="od-assist-sub"><span class="dot live"></span>接続中<span class="od-assist-sep">・</span><span id="odAssistModel"></span></span>' +
        '</div>' +
        '<div class="od-assist-head-actions">' +
          '<button class="od-assist-icon" type="button" id="odAssistHistoryBtn" aria-label="履歴とプロジェクト" aria-expanded="false" title="履歴とプロジェクト">' + iconHistory() + '</button>' +
          '<button class="od-assist-icon" type="button" id="odAssistSettings" aria-label="LLM設定を開く" title="LLM設定">' + iconGear() + '</button>' +
          '<button class="od-assist-icon" type="button" id="odAssistCollapse" aria-label="たたむ" title="たたむ">' + iconChevron() + '</button>' +
        '</div>' +
      '</div>' +
      '<div class="od-assist-projectbar">' +
        '<span class="od-assist-project-label">プロジェクト</span>' +
        '<div class="od-assist-select-wrap">' +
          '<select id="odAssistProjectSelect" aria-label="プロジェクトを切り替え"></select>' +
          '<svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M7 9l5 5 5-5"/></svg>' +
        '</div>' +
        '<button class="od-assist-project-btn" type="button" id="odAssistProjectEdit" aria-label="プロジェクトを編集" title="プロジェクトを編集">' + iconPencil() + '</button>' +
        '<button class="od-assist-project-btn" type="button" id="odAssistProjectAdd" aria-label="新規プロジェクト" title="新規プロジェクト">' + iconPlus() + '</button>' +
      '</div>' +
      '<div class="od-assist-context" id="odAssistContext">' +
        '<span class="od-assist-context-label">この画面の文脈</span>' +
        '<div class="od-assist-chips" id="odAssistChips"></div>' +
      '</div>' +
      '<div class="od-assist-log" id="odAssistLog" role="log" aria-live="polite" aria-relevant="additions"></div>' +
      '<div class="od-assist-history" id="odAssistHistory" hidden>' +
        '<div class="od-assist-history-head">' +
          '<button class="od-assist-icon" type="button" id="odAssistHistoryBack" aria-label="会話に戻る">' + iconBack() + '</button>' +
          '<div class="od-assist-history-title"><strong>履歴とプロジェクト</strong><span>会話をまとめて整理</span></div>' +
        '</div>' +
        '<div class="od-assist-history-actions">' +
          '<button class="od-assist-history-new" type="button" id="odAssistNewThread">新しい会話</button>' +
          '<button class="od-assist-history-new sage" type="button" id="odAssistNewProject">＋ プロジェクト</button>' +
        '</div>' +
        '<label class="od-assist-search">' + iconSearch() + '<input id="odAssistHistorySearch" type="search" placeholder="会話を検索" aria-label="会話を検索" autocomplete="off"></label>' +
        '<div class="od-assist-filter" id="odAssistProjectFilters"></div>' +
        '<div class="od-assist-thread-list" id="odAssistThreadList"></div>' +
      '</div>' +
      '<form class="od-assist-compose" id="odAssistForm">' +
        '<div class="od-assist-input">' +
          '<button class="od-assist-attach" type="button" id="odAssistAttach" aria-label="資料を添付" title="資料を添付">' + iconPaperclip() + '</button>' +
          '<textarea id="odAssistInput" rows="1" placeholder="圃場のことを聞いてください" aria-label="質問" enterkeyhint="send" autocomplete="off"></textarea>' +
          '<button class="od-assist-send" type="submit" id="odAssistSend" aria-label="送信" disabled>' + iconSend() + '</button>' +
        '</div>' +
        '<div class="od-assist-foot"><span>センサー値と資料を参照して回答</span><span class="od-assist-hint">Enterで送信</span></div>' +
        '<input type="file" id="odAssistFile" accept=".pdf,.txt,.md,.csv" hidden>' +
      '</form>' +
    '</div>' +
    '<button class="od-assist-fab" id="odAssistFab" type="button" aria-label="圃場アシスタントを開く" aria-controls="odAssistPanel" aria-expanded="false" title="圃場アシスタント">' +
      '<span class="od-assist-dot" aria-hidden="true"></span>' +
      iconSparkle(22) +
    '</button>' +
    '<dialog class="od-assist-modal" id="odAssistProjectDialog" aria-labelledby="odAssistProjectDialogTitle">' +
      '<form id="odAssistProjectForm">' +
        '<div class="od-assist-modal-head">' +
          '<div><h2 id="odAssistProjectDialogTitle">新規プロジェクト</h2><p>会話をまとめる単位です。あとから編集できます。</p></div>' +
          '<button class="od-assist-modal-close" type="button" id="odAssistProjectClose" aria-label="閉じる">' + iconClose() + '</button>' +
        '</div>' +
        '<div class="od-assist-modal-body">' +
          '<label class="od-assist-field"><span>プロジェクト名</span><input id="odAssistProjectName" maxlength="40" placeholder="例: 水管理 / B-2の通信停止" autocomplete="off"></label>' +
          '<label class="od-assist-field"><span>目的メモ（任意）</span><textarea id="odAssistProjectNote" rows="2" maxlength="120" placeholder="このプロジェクトで扱うこと"></textarea></label>' +
          '<label class="od-assist-field"><span>対象（任意）</span><input id="odAssistProjectScope" maxlength="40" placeholder="圃場全体 / B-2" autocomplete="off"></label>' +
          '<p class="od-assist-modal-error" id="odAssistProjectError" role="alert"></p>' +
        '</div>' +
        '<div class="od-assist-modal-foot">' +
          '<button class="od-assist-modal-btn danger" type="button" id="odAssistProjectDelete" hidden>削除</button>' +
          '<span class="od-assist-spacer"></span>' +
          '<button class="od-assist-modal-btn" type="button" id="odAssistProjectCancel">キャンセル</button>' +
          '<button class="od-assist-modal-btn primary" type="submit" id="odAssistProjectSave">作成</button>' +
        '</div>' +
      '</form>' +
    '</dialog>';

  document.body.insertAdjacentHTML('beforeend', markup);

  els.panel = document.getElementById('odAssistPanel');
  els.resize = document.getElementById('odAssistResize');
  els.fab = document.getElementById('odAssistFab');
  els.historyBtn = document.getElementById('odAssistHistoryBtn');
  els.context = document.getElementById('odAssistContext');
  els.chips = document.getElementById('odAssistChips');
  els.log = document.getElementById('odAssistLog');
  els.history = document.getElementById('odAssistHistory');
  els.historyBack = document.getElementById('odAssistHistoryBack');
  els.historySearch = document.getElementById('odAssistHistorySearch');
  els.projectFilters = document.getElementById('odAssistProjectFilters');
  els.threadList = document.getElementById('odAssistThreadList');
  els.form = document.getElementById('odAssistForm');
  els.input = document.getElementById('odAssistInput');
  els.send = document.getElementById('odAssistSend');
  els.attach = document.getElementById('odAssistAttach');
  els.file = document.getElementById('odAssistFile');
  els.projectSelect = document.getElementById('odAssistProjectSelect');
  els.projectEdit = document.getElementById('odAssistProjectEdit');
  els.projectAdd = document.getElementById('odAssistProjectAdd');
  els.dialog = document.getElementById('odAssistProjectDialog');
  els.dialogForm = document.getElementById('odAssistProjectForm');
  els.dialogTitle = document.getElementById('odAssistProjectDialogTitle');
  els.projectName = document.getElementById('odAssistProjectName');
  els.projectNote = document.getElementById('odAssistProjectNote');
  els.projectScope = document.getElementById('odAssistProjectScope');
  els.projectError = document.getElementById('odAssistProjectError');
  els.projectDelete = document.getElementById('odAssistProjectDelete');
  els.projectCancel = document.getElementById('odAssistProjectCancel');
  els.projectClose = document.getElementById('odAssistProjectClose');
  els.projectSave = document.getElementById('odAssistProjectSave');

  document.getElementById('odAssistModel').textContent = model;

  function renderChips() {
    els.chips.innerHTML = '';
    buildChips().forEach(function (item) {
      var chip = document.createElement('span');
      chip.className = 'od-assist-chip';
      if (item.warn) {
        var dot = document.createElement('span');
        dot.className = 'dot warn';
        chip.appendChild(dot);
      }
      chip.appendChild(document.createTextNode(item.label));
      els.chips.appendChild(chip);
    });
  }

  function renderProjectSelect() {
    els.projectSelect.innerHTML = '';
    state.projects.forEach(function (project) {
      var option = document.createElement('option');
      option.value = project.id;
      option.textContent = project.name;
      option.title = project.note || project.scope || project.name;
      els.projectSelect.appendChild(option);
    });
    els.projectSelect.value = state.activeProjectId;
  }

  function appendMessage(message, greeting) {
    var row = document.createElement('div');
    row.className = 'od-assist-msg ' + message.role + (greeting ? ' greeting' : '');
    var bubble = document.createElement('div');
    bubble.className = 'od-assist-bubble';
    bubble.textContent = message.text;
    row.appendChild(bubble);

    if (message.refs && message.refs.length) {
      var refs = document.createElement('div');
      refs.className = 'od-assist-refs';
      message.refs.forEach(function (label) {
        var ref = document.createElement('span');
        ref.className = 'od-assist-ref';
        ref.innerHTML = iconRef();
        ref.appendChild(document.createTextNode(label));
        refs.appendChild(ref);
      });
      row.appendChild(refs);
    }
    els.log.appendChild(row);
  }

  function appendSuggestions() {
    var wrap = document.createElement('div');
    wrap.className = 'od-assist-suggests';
    ['今日の水やりは？', '気になる変化は？', 'pH校正はいつまで？'].forEach(function (text) {
      var button = document.createElement('button');
      button.type = 'button';
      button.className = 'od-assist-suggest';
      var label = document.createElement('span');
      label.textContent = text;
      button.appendChild(label);
      button.insertAdjacentHTML('beforeend', iconArrow());
      button.addEventListener('click', function () { sendMessage(text); });
      wrap.appendChild(button);
    });
    els.log.appendChild(wrap);
  }

  function appendTyping() {
    var row = document.createElement('div');
    row.className = 'od-assist-msg assistant';
    var bubble = document.createElement('div');
    bubble.className = 'od-assist-bubble od-assist-typing';
    bubble.setAttribute('aria-label', '入力中');
    bubble.innerHTML = '<span></span><span></span><span></span>';
    row.appendChild(bubble);
    els.log.appendChild(row);
  }

  function renderChat() {
    var thread = activeThread();
    var busy = isBusy(thread.id);
    els.log.innerHTML = '';
    els.log.setAttribute('aria-busy', busy ? 'true' : 'false');
    appendMessage({
      role: 'assistant',
      text: 'こんにちは。圃場のセンサー値とアラートを見ながら回答します。いまは「' + activeProject().name + '」の会話です。'
    }, true);
    thread.messages.forEach(function (message) {
      appendMessage(message, false);
    });
    if (!thread.messages.length && !busy) appendSuggestions();
    if (busy) appendTyping();
    window.requestAnimationFrame(function () {
      els.log.scrollTop = els.log.scrollHeight;
    });
  }

  function formatDate(value) {
    var date = new Date(value);
    if (isNaN(date.getTime())) return '';
    var now = new Date();
    var sameDay = date.getFullYear() === now.getFullYear() && date.getMonth() === now.getMonth() && date.getDate() === now.getDate();
    if (sameDay) {
      return '今日 ' + String(date.getHours()).padStart(2, '0') + ':' + String(date.getMinutes()).padStart(2, '0');
    }
    return (date.getMonth() + 1) + '/' + date.getDate();
  }

  function renderProjectFilters() {
    els.projectFilters.innerHTML = '';
    var filters = [{ id: 'all', name: 'すべて', count: state.threads.length }].concat(state.projects.map(function (project) {
      return {
        id: project.id,
        name: project.name,
        count: state.threads.filter(function (thread) { return thread.projectId === project.id; }).length
      };
    }));

    if (!filters.some(function (item) { return item.id === historyFilter; })) historyFilter = 'all';

    filters.forEach(function (item) {
      var button = document.createElement('button');
      button.type = 'button';
      button.className = 'od-assist-filter-btn' + (historyFilter === item.id ? ' on' : '');
      button.appendChild(document.createTextNode(item.name));
      var count = document.createElement('span');
      count.textContent = item.count;
      button.appendChild(count);
      button.addEventListener('click', function () {
        historyFilter = item.id;
        renderHistory();
      });
      els.projectFilters.appendChild(button);
    });
  }

  function renderHistoryList() {
    els.threadList.innerHTML = '';
    var query = historyQuery.toLowerCase();
    var threads = state.threads.filter(function (thread) {
      if (historyFilter !== 'all' && thread.projectId !== historyFilter) return false;
      if (!query) return true;
      var project = projectById(thread.projectId);
      var haystack = thread.title + ' ' + (project ? project.name : '') + ' ' + thread.messages.map(function (message) { return message.text; }).join(' ');
      return haystack.toLowerCase().indexOf(query) !== -1;
    }).sort(sortByUpdated);

    if (!threads.length) {
      var empty = document.createElement('p');
      empty.className = 'od-assist-history-empty';
      empty.textContent = query ? '一致する会話がありません。' : 'まだ会話がありません。新しい会話を始めてください。';
      els.threadList.appendChild(empty);
      return;
    }

    threads.forEach(function (thread) {
      var project = projectById(thread.projectId);
      var button = document.createElement('button');
      button.type = 'button';
      button.className = 'od-assist-thread' + (thread.id === state.activeThreadId ? ' is-current' : '');
      var main = document.createElement('span');
      main.className = 'od-assist-thread-main';
      var title = document.createElement('strong');
      title.textContent = thread.title;
      var meta = document.createElement('span');
      meta.textContent = (project ? project.name : '') + ' ・ ' + formatDate(thread.updatedAt);
      main.appendChild(title);
      main.appendChild(meta);
      button.appendChild(main);
      var count = document.createElement('span');
      count.className = 'od-assist-thread-count';
      count.textContent = thread.messages.length + '件';
      button.appendChild(count);
      button.addEventListener('click', function () { openThread(thread.id); });
      els.threadList.appendChild(button);
    });
  }

  function renderHistory() {
    renderProjectFilters();
    renderHistoryList();
    els.historySearch.value = historyQuery;
  }

  function render() {
    var historyMode = view === 'history';
    els.context.hidden = historyMode;
    els.log.hidden = historyMode;
    els.form.hidden = historyMode;
    els.history.hidden = !historyMode;
    els.historyBtn.classList.toggle('is-active', historyMode);
    els.historyBtn.setAttribute('aria-expanded', historyMode ? 'true' : 'false');
    renderChips();
    renderProjectSelect();
    if (historyMode) renderHistory();
    else renderChat();
  }

  function updateSend() {
    els.send.disabled = isBusy() || !els.input.value.trim();
  }

  function resizeInput() {
    els.input.style.height = 'auto';
    els.input.style.height = Math.min(els.input.scrollHeight, 88) + 'px';
  }

  function addMessageTo(threadId, role, text, refs) {
    var thread = threadById(threadId);
    if (!thread) return;
    thread.messages.push({ role: role, text: text, refs: refs || [] });
    if (thread.messages.length > 40) thread.messages = thread.messages.slice(-40);
    if (role === 'user' && (!thread.title || thread.title === '新しい会話')) {
      thread.title = cleanText(text, 28) || thread.title;
    }
    thread.updatedAt = nowIso();
    var project = projectById(thread.projectId);
    if (project) project.updatedAt = thread.updatedAt;
  }

  function scheduleReply(text, threadId) {
    pending[threadId] = true;
    updateSend();
    if (state.activeThreadId === threadId && view === 'chat') renderChat();

    if (location.protocol === 'file:') {
      var fallback = buildReply(text);
      window.setTimeout(function () {
        finishReply(threadId, fallback.text, fallback.refs);
      }, 650);
      return;
    }

    if (!live.on) bootLive();
    if (!live.on) {
      finishReply(threadId, 'AI設定を取得できません。受信機との接続を確認して、もう一度質問してください。', []);
      return;
    }
    // 実 API。応答に数秒〜数十秒かかるので、待機中は「入力中」を出す。
    requestJSON('POST', 'api/v1/llm/chat', {
      question: text,
      use_sensors: true,
      use_rag: true,
      prompt: llm.prompt || undefined,
      node_scope: llm.nodeScope || undefined
    }).then(function (data) {
      var answer = String((data && data.answer) || '').trim();
      var refs = [];
      if (data && Array.isArray(data.citations)) {
        data.citations.forEach(function (citation) {
          if (!citation) return;
          var name = citation.document_name || '資料';
          var chunk = citation.chunk != null ? '#' + citation.chunk : '';
          refs.push(name + chunk);
        });
      }
      if (!answer) {
        answer = '回答を取得できませんでした。LLM設定の接続先とモデルを確認してください。';
      }
      if (data && data.used_sensors) {
        var labels = { trend: '最新値＋過去の推移', '24h': '過去24時間', '7d': '過去7日' };
        var label = labels[data.sensor_period] || 'センサー最新値';
        if (data.sensor_period === 'trend' && !data.used_trends) label = '最新値（比較データ不足）';
        refs.unshift(label);
      }
      finishReply(threadId, answer, refs.slice(0, 4));
    }).catch(function (err) {
      var reason = err && err.message ? err.message : '通信エラー';
      if (/待ち時間を超え|秒以内に応答がありません|推論に時間がかかり|タイムアウト/.test(reason)) {
        finishReply(threadId, reason + '\n\n質問を短くするか、LLM設定の「思考の深さ」を「なし（速い）」にして再度お試しください。',
          ['LLM設定', '時間切れ']);
        return;
      }
      finishReply(threadId,
        '回答を取得できませんでした（' + reason + '）。\n\n' +
        'LLM設定で接続先とモデル名を確認してください。ローカルの場合は、サーバーの起動とモデルの読み込みも確認してください。',
        ['LLM設定', '接続エラー']);
    });
  }

  function finishReply(threadId, text, refs) {
    delete pending[threadId];
    if (!threadById(threadId)) {
      updateSend();
      return;
    }
    addMessageTo(threadId, 'assistant', text, refs);
    if (!state.open || view !== 'chat' || state.activeThreadId !== threadId) {
      state.unread = true;
    }
    updateFab();
    updateSend();
    saveState();
    if (state.open) {
      if (view === 'history') renderHistory();
      else if (state.activeThreadId === threadId) renderChat();
    }
  }

  function sendMessage(text) {
    var value = String(text || '').trim();
    if (!value || isBusy()) return;
    var thread = activeThread();
    addMessageTo(thread.id, 'user', value, []);
    els.input.value = '';
    resizeInput();
    state.unread = false;
    saveState();
    scheduleReply(value, thread.id);
  }

  function buildReply(text) {
    var t = text.toLowerCase();
    var info = stats();
    var projectName = activeProject().name;

    if (/水やり|灌水|水分|乾燥|水を|水くれ/.test(t)) {
      return {
        text: 'この例では土壌水分は32.5%で、設定範囲は30〜35%です。この値だけでは水やりの要否は分かりません。測定位置の土の状態と、前回の水やりからの変化を見比べてください。',
        refs: ['土壌水分 32.5%', 'node-04 停止']
      };
    }
    if (/ph|ペーハー|校正|電極/.test(t)) {
      return {
        text: 'この例では土壌pHは6.4（参考値）です。画面の12/12は登録した校正日から計算した目安です。機器の校正方法は説明書で確認してください。',
        refs: ['pH 6.4', '校正期限 12/12']
      };
    }
    if (/node-?04|停止|通信|欠測/.test(t)) {
      return {
        text: 'node-04は05:30から通信停止です。最後の値は土壌水分29.4%、地温17.8℃。電源、アンテナ、ゲートウェイの順に確認し、復旧後は時系列で欠測区間を見てください。',
        refs: ['node-04', '最終受信 05:30']
      };
    }
    if (/アラート|警報|優先|未解決/.test(t)) {
      return {
        text: 'この例の未解決アラートは、node-04の通信停止とpHの校正期限の2件です。通信が戻ったら、停止中の記録が届いたか履歴で確認できます。',
        refs: ['未解決 2件', 'アラート一覧']
      };
    }
    if (/llm|モデル|接続|api|設定/.test(t)) {
      return {
        text: '「LLM設定」で接続先とモデル名を設定できます。ローカルで使う場合は、サーバーでモデルを読み込んでから接続テストを実行してください。',
        refs: ['LLM設定']
      };
    }
    if (/履歴|プロジェクト|まとめ|使い方|何ができ|こんにちは|はじめまして/.test(t)) {
      return {
        text: 'ヘッダーの履歴アイコンから、過去の会話を開いたりプロジェクトでまとめたりできます。いまは「' + projectName + '」の会話です。新しい会話は履歴画面の「新しい会話」から始められます。',
        refs: [projectName, '履歴とプロジェクト']
      };
    }
    return {
      text: 'この画面（' + page.label + '）とプロジェクト「' + projectName + '」の文脈で回答します。水やり、pH校正、node-04の停止、アラートの優先順位から聞いてください。',
      refs: [projectName, 'オンライン ' + info.online + '/' + info.total]
    };
  }

  function updateFab() {
    els.fab.classList.toggle('has-unread', !!state.unread && !state.open);
    els.historyBtn.classList.toggle('has-unread', !!state.unread);
    els.fab.setAttribute('aria-expanded', state.open ? 'true' : 'false');
  }

  function setView(next, focus) {
    view = next;
    if (view !== 'chat') state.unread = false;
    saveState();
    render();
    updateFab();
    if (focus) {
      window.setTimeout(function () {
        if (view === 'history') els.historySearch.focus();
        else els.input.focus();
      }, 80);
    }
  }

  function setOpen(open, focus) {
    state.open = !!open;
    if (state.open) state.unread = false;
    els.panel.classList.toggle('is-open', state.open);
    els.panel.setAttribute('aria-hidden', state.open ? 'false' : 'true');
    els.panel.setAttribute('aria-modal', state.open && window.innerWidth <= 760 ? 'true' : 'false');
    document.body.classList.toggle('od-assist-lock', state.open && window.innerWidth <= 760);
    updateFab();
    saveState();
    if (state.open) {
      render();
      if (focus) {
        window.setTimeout(function () {
          if (view === 'history') els.historySearch.focus();
          else els.input.focus();
        }, 80);
      }
    } else if (document.activeElement && els.panel.contains(document.activeElement)) {
      els.fab.focus();
    }
  }

  function openProject(projectId) {
    if (!projectById(projectId)) return;
    state.activeProjectId = projectId;
    var threads = state.threads.filter(function (thread) {
      return thread.projectId === projectId;
    }).sort(sortByUpdated);
    var thread = threads[0];
    if (!thread) {
      thread = makeThread(projectId, []);
      state.threads.push(thread);
    }
    state.activeThreadId = thread.id;
    if (view === 'history') historyFilter = projectId;
    saveState();
    render();
  }

  function openThread(threadId) {
    var thread = threadById(threadId);
    if (!thread) return;
    state.activeProjectId = thread.projectId;
    state.activeThreadId = thread.id;
    state.unread = false;
    saveState();
    setView('chat', true);
  }

  function newThread() {
    var current = activeThread();
    if (current && !current.messages.length) {
      setView('chat', true);
      return;
    }
    var thread = makeThread(state.activeProjectId, []);
    state.threads.push(thread);
    state.activeThreadId = thread.id;
    saveState();
    setView('chat', true);
  }

  function openProjectDialog(projectId) {
    editingProjectId = projectId || null;
    var project = projectId ? projectById(projectId) : null;
    els.dialogTitle.textContent = project ? 'プロジェクトを編集' : '新規プロジェクト';
    els.projectName.value = project ? project.name : '';
    els.projectNote.value = project ? project.note : '';
    els.projectScope.value = project ? project.scope : '';
    els.projectError.textContent = '';
    els.projectDelete.hidden = !project || state.projects.length <= 1;
    els.projectSave.textContent = project ? '保存' : '作成';
    if (!els.dialog.open) els.dialog.showModal();
    window.setTimeout(function () { els.projectName.focus(); }, 60);
  }

  function saveProject(event) {
    event.preventDefault();
    var name = cleanText(els.projectName.value, 40);
    if (!name) {
      els.projectError.textContent = 'プロジェクト名を入力してください。';
      els.projectName.focus();
      return;
    }
    var note = cleanText(els.projectNote.value, 120);
    var scope = cleanText(els.projectScope.value, 40);

    if (editingProjectId) {
      var project = projectById(editingProjectId);
      if (!project) return;
      project.name = name;
      project.note = note;
      project.scope = scope;
      project.updatedAt = nowIso();
      saveState();
      els.dialog.close();
      render();
      return;
    }

    var created = {
      id: uid('p'),
      name: name,
      note: note,
      scope: scope,
      createdAt: nowIso(),
      updatedAt: nowIso()
    };
    state.projects.push(created);
    state.activeProjectId = created.id;
    historyFilter = created.id;
    var thread = makeThread(created.id, []);
    state.threads.push(thread);
    state.activeThreadId = thread.id;
    saveState();
    els.dialog.close();
    setView('chat', true);
  }

  function deleteProject() {
    if (!editingProjectId || state.projects.length <= 1) return;
    var project = projectById(editingProjectId);
    if (!project) return;
    if (!window.confirm(window.TANOKAMI_I18N.en ? 'Delete “' + project.name + '” and all its chats?' : '「' + project.name + '」と、このプロジェクトの会話を削除しますか？')) return;

    state.projects = state.projects.filter(function (item) { return item.id !== project.id; });
    state.threads = state.threads.filter(function (thread) { return thread.projectId !== project.id; });

    if (state.activeProjectId === project.id) {
      state.activeProjectId = state.projects[0].id;
      var threads = state.threads.filter(function (thread) {
        return thread.projectId === state.activeProjectId;
      }).sort(sortByUpdated);
      if (!threads.length) {
        var thread = makeThread(state.activeProjectId, []);
        state.threads.push(thread);
        threads = [thread];
      }
      state.activeThreadId = threads[0].id;
    }

    if (historyFilter === project.id) historyFilter = 'all';
    saveState();
    els.dialog.close();
    render();
  }

  function availableMaxWidth() {
    return Math.max(MIN_WIDTH, Math.min(MAX_WIDTH, window.innerWidth - 44));
  }

  function clampWidth(value) {
    return Math.round(Math.min(Math.max(value, MIN_WIDTH), availableMaxWidth()));
  }

  function applyWidth() {
    var compact = window.innerWidth <= 760;
    if (compact) {
      els.panel.style.width = '';
      els.resize.setAttribute('aria-hidden', 'true');
      els.resize.tabIndex = -1;
      return;
    }
    var width = clampWidth(state.width);
    els.panel.style.width = width + 'px';
    els.resize.setAttribute('aria-hidden', 'false');
    els.resize.tabIndex = 0;
    els.resize.setAttribute('aria-valuenow', String(width));
    els.resize.setAttribute('aria-valuemax', String(availableMaxWidth()));
    els.resize.setAttribute('data-width', width + 'px');
  }

  var dragResize = null;

  function startResize(event) {
    if (window.innerWidth <= 760 || event.button > 0) return;
    dragResize = {
      pointerId: event.pointerId,
      startX: event.clientX,
      startWidth: els.panel.getBoundingClientRect().width
    };
    els.panel.classList.add('is-resizing');
    document.body.classList.add('od-assist-resizing');
    try { els.resize.setPointerCapture(event.pointerId); } catch (e) {}
    event.preventDefault();
  }

  function moveResize(event) {
    if (!dragResize || event.pointerId !== dragResize.pointerId) return;
    var width = clampWidth(dragResize.startWidth + (dragResize.startX - event.clientX));
    els.panel.style.width = width + 'px';
    els.resize.setAttribute('aria-valuenow', String(width));
    els.resize.setAttribute('data-width', width + 'px');
    event.preventDefault();
  }

  function endResize(event) {
    if (!dragResize) return;
    if (event && event.pointerId !== dragResize.pointerId) return;
    var pointerId = dragResize.pointerId;
    dragResize = null;
    els.panel.classList.remove('is-resizing');
    document.body.classList.remove('od-assist-resizing');
    try { els.resize.releasePointerCapture(pointerId); } catch (e) {}
    state.width = clampWidth(els.panel.getBoundingClientRect().width);
    applyWidth();
    saveState();
  }

  function nudgeWidth(delta) {
    state.width = clampWidth(els.panel.getBoundingClientRect().width + delta);
    applyWidth();
    saveState();
  }

  function onResizeKey(event) {
    var step = event.shiftKey ? 64 : 16;
    if (event.key === 'ArrowLeft') {
      event.preventDefault();
      nudgeWidth(step);
    } else if (event.key === 'ArrowRight') {
      event.preventDefault();
      nudgeWidth(-step);
    } else if (event.key === 'Home') {
      event.preventDefault();
      state.width = MIN_WIDTH;
      applyWidth();
      saveState();
    } else if (event.key === 'End') {
      event.preventDefault();
      state.width = availableMaxWidth();
      applyWidth();
      saveState();
    }
  }

  els.resize.addEventListener('pointerdown', startResize);
  els.resize.addEventListener('pointermove', moveResize);
  els.resize.addEventListener('pointerup', endResize);
  els.resize.addEventListener('pointercancel', endResize);
  els.resize.addEventListener('keydown', onResizeKey);
  els.resize.addEventListener('dblclick', function () {
    state.width = DEFAULT_WIDTH;
    applyWidth();
    saveState();
  });

  window.openAssistantHistory = () => setOpen(true, true);
  function openConsultation() {
    if (!window.openFieldConsult?.()) window.openAssistantHistory();
  }
  els.fab.addEventListener('click', openConsultation);
  els.historyBtn.addEventListener('click', function () {
    setView(view === 'history' ? 'chat' : 'history', true);
  });
  els.historyBack.addEventListener('click', function () { setView('chat', true); });
  document.getElementById('odAssistCollapse').addEventListener('click', function () { setOpen(false); });
  document.getElementById('odAssistSettings').addEventListener('click', function () {
    window.location.href = document.documentElement.getAttribute('data-theme') === 'dark' ? 'llm-dark.html' : 'llm.html';
  });

  document.querySelectorAll('[data-assist-open]').forEach(function (button) {
    button.addEventListener('click', openConsultation);
  });

  els.projectSelect.addEventListener('change', function () { openProject(this.value); });
  els.projectEdit.addEventListener('click', function () { openProjectDialog(state.activeProjectId); });
  els.projectAdd.addEventListener('click', function () { openProjectDialog(null); });
  document.getElementById('odAssistNewThread').addEventListener('click', newThread);
  document.getElementById('odAssistNewProject').addEventListener('click', function () { openProjectDialog(null); });

  els.historySearch.addEventListener('input', function () {
    historyQuery = this.value.trim();
    renderHistoryList();
  });

  els.form.addEventListener('submit', function (event) {
    event.preventDefault();
    sendMessage(els.input.value);
    els.input.focus();
  });

  els.input.addEventListener('input', function () {
    resizeInput();
    updateSend();
  });

  els.input.addEventListener('keydown', function (event) {
    if (event.key === 'Enter' && !event.shiftKey && !event.isComposing) {
      event.preventDefault();
      sendMessage(els.input.value);
    }
  });

  els.attach.addEventListener('click', function () { els.file.click(); });

  els.file.addEventListener('change', function () {
    var file = this.files && this.files[0];
    this.value = '';
    if (!file || isBusy()) return;
    var thread = activeThread();
    addMessageTo(thread.id, 'user', '「' + file.name + '」を添付しました。', []);
    state.unread = false;
    saveState();
    pending[thread.id] = true;
    updateSend();
    renderChat();

    // 実 API 時は LLM設定の「追加資料」に取り込む（回答の参照元になる）
    var reader = new FileReader();
    reader.onload = function () {
      var dataUrl = String(reader.result || '');
      var base64 = dataUrl.indexOf(',') >= 0 ? dataUrl.slice(dataUrl.indexOf(',') + 1) : '';
      requestJSON('POST', 'api/v1/llm/documents', {
        name: file.name,
        content_base64: base64
      }, 60000).then(function (result) {
        var doc = (result && result.document) || {};
        var suffix = doc.embedded
          ? '（' + doc.chunks + 'チャンクに分割）'
          : '（キーワード検索で参照）';
        finishReply(thread.id, '「' + file.name + '」を参照資料に追加しました' + suffix +
          '。以後の回答で参照します。', ['追加資料', file.name]);
        if (doc.error) {
          addMessageTo(thread.id, 'assistant', '取り込みの注意: ' + doc.error, []);
        }
      }).catch(function (err) {
        finishReply(thread.id,
          '「' + file.name + '」を取り込めませんでした（' + (err.message || 'エラー') + '）。' +
          'PDF は文字が埋め込まれたものだけ対応しています（スキャンPDFは不可）。',
          ['追加資料']);
      });
    };
    reader.onerror = function () {
      finishReply(thread.id, 'ファイルを読み込めませんでした。', ['追加資料']);
    };
    reader.readAsDataURL(file);
  });

  els.dialogForm.addEventListener('submit', saveProject);
  els.projectClose.addEventListener('click', function () { els.dialog.close(); });
  els.projectCancel.addEventListener('click', function () { els.dialog.close(); });
  els.projectDelete.addEventListener('click', deleteProject);
  els.dialog.addEventListener('click', function (event) {
    if (event.target === els.dialog) els.dialog.close();
  });
  els.dialog.addEventListener('close', function () {
    editingProjectId = null;
    els.projectError.textContent = '';
  });

  document.addEventListener('keydown', function (event) {
    if (event.key === 'Escape' && state.open && !els.dialog.open) setOpen(false);
    if (event.key !== 'Tab' || !state.open || window.innerWidth > 760) return;
    var focusable = els.panel.querySelectorAll('button:not([disabled]), textarea, input:not([type="hidden"]), select');
    var list = Array.prototype.filter.call(focusable, function (element) {
      return element.offsetParent !== null;
    });
    if (!list.length) return;
    var first = list[0];
    var last = list[list.length - 1];
    if (event.shiftKey && document.activeElement === first) {
      event.preventDefault();
      last.focus();
    } else if (!event.shiftKey && document.activeElement === last) {
      event.preventDefault();
      first.focus();
    }
  });

  document.addEventListener('pointerdown', function (event) {
    if (!state.open || els.dialog.open) return;
    if (els.panel.contains(event.target) || els.fab.contains(event.target)) return;
    if (event.target.closest('[data-goto], a[href]')) return;
    if (window.innerWidth > 760) setOpen(false);
  });

  window.addEventListener('resize', function () {
    applyWidth();
    document.body.classList.toggle('od-assist-lock', state.open && window.innerWidth <= 760);
    els.panel.setAttribute('aria-modal', state.open && window.innerWidth <= 760 ? 'true' : 'false');
  });

  // 実 API の設定を読む（描画より前。モデル名の表示に使う）
  bootLive();

  applyWidth();
  render();
  updateSend();
  updateFab();
  if (state.open) setOpen(true, false);
})();
