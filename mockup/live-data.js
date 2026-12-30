(function () {
  if (location.protocol === 'file:') return;
  function parseSnapshot(text) {
    var match = text.match(/^window\.TANOKAMI_DATA = (.+);[\t ]*\r?$/m);
    if (!match) throw new Error('Invalid dashboard response');
    var data = JSON.parse(match[1]);
    if (!Array.isArray(data.nodes)) throw new Error('Missing nodes');
    return data;
  }
  var sources = ['/api/v1/data.js', 'api/v1/data.js'];
  for (var i = 0; i < sources.length; i++) {
    try {
      var xhr = new XMLHttpRequest();
      var catalog = /\/(index|llm)(-dark)?\.html$|\/$/.test(location.pathname) ? '?catalog=1' : '';
      xhr.open('GET', sources[i]+catalog, false);
      var home = /\/(index(-dark)?\.html)?$/.test(location.pathname);
      if (home && location.protocol === 'https:') xhr.setRequestHeader('X-Tanokami-UI','1');
      xhr.send(null);
      if (xhr.status === 200 && xhr.responseText.indexOf('TANOKAMI_DATA') !== -1) {
        window.TANOKAMI_DATA = parseSnapshot(xhr.responseText);
        window.TANOKAMI_UNIX = xhr.getResponseHeader('X-Tanokami-Setup') === 'unix';
        window.TANOKAMI_PC_ONLY = xhr.getResponseHeader('X-Tanokami-Scope') === 'pc';
        window.tanokamiSnapshot = async function (signal) {
          var res = await fetch('/api/v1/data.js'+catalog, { cache: 'no-store', signal: signal });
          if (!res.ok) throw new Error('Dashboard unavailable');
          return parseSnapshot(await res.text());
        };
        window.TANOKAMI_LIVE = true;
        if (home && window.tanokamiPassword) {
          var state = xhr.getResponseHeader('X-Tanokami-Password');
          var setup = state === 'unset' && xhr.getResponseHeader('X-Tanokami-Controls') === 'active';
          var login = state === 'set' && xhr.getResponseHeader('X-Tanokami-Management') === 'api-key';
          if (setup || login) {
            var skip = 'tanokami-deferred-' + state;
            window.addEventListener('load', async function () {
              try { if (sessionStorage.getItem(skip)) return; } catch (e) {}
              if (!await window.tanokamiPassword(setup ? 'setup' : 'login',true)) {
                try { sessionStorage.setItem(skip,'1'); } catch (e) {}
              }
            }, {once:true});
          }
        }
        var pill = document.querySelector('.demo-pill');
        if (pill && !document.currentScript.hasAttribute('data-nodes-only')) pill.textContent = '実データ';
        return;
      }
    } catch (e) {
    }
  }
  window.TANOKAMI_DATA = { nodes: [] };
  if (!document.currentScript.hasAttribute('data-nodes-only')) {
    window.tanokamiReceiverError();
  }
})();
