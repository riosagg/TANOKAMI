(function () {
  'use strict';
  var DB_NAME = 'tanokami-map';
  var DB_VERSION = 1;
  var STORE = 'photos';
  var LOCAL_KEY = 'tanokami.mapPhoto.v2';
  var LAYOUT_KEY = 'tanokami.mapLayout.v2';
  var LEGACY_LAYOUT_KEY = 'tanokami.mapLayout.v1';
  var NAME_PREFIX = 'tanokami-layout:';
  var ASSET_ID = 'farm-map-demo';
  var MAX_INPUT = 12 * 1024 * 1024;
  var MAX_DIM = 1600;
  var QUALITY = 0.82;
  var useLocal = window.location.protocol === 'file:';
  var dbPromise = null;
  var srcCache = {};

  function openDb() {
    if (dbPromise) return dbPromise;
    dbPromise = new Promise(function (resolve, reject) {
      if (!window.indexedDB) { reject(new Error('no-idb')); return; }
      var req;
      try { req = window.indexedDB.open(DB_NAME, DB_VERSION); }
      catch (err) { reject(err); return; }
      var timer = setTimeout(function () { reject(new Error('idb-timeout')); }, 2500);
      req.onupgradeneeded = function () {
        if (!req.result.objectStoreNames.contains(STORE)) req.result.createObjectStore(STORE);
      };
      req.onsuccess = function () { clearTimeout(timer); resolve(req.result); };
      req.onerror = function () { clearTimeout(timer); reject(req.error || new Error('idb-error')); };
      req.onblocked = function () { clearTimeout(timer); reject(new Error('idb-blocked')); };
    });
    return dbPromise;
  }

  function idbGet(id) {
    return openDb().then(function (db) {
      return new Promise(function (resolve, reject) {
        var tx = db.transaction(STORE, 'readonly');
        var req = tx.objectStore(STORE).get(id);
        req.onsuccess = function () { resolve(req.result || null); };
        req.onerror = function () { reject(req.error); };
      });
    });
  }

  function idbPut(record) {
    return openDb().then(function (db) {
      return new Promise(function (resolve, reject) {
        var tx = db.transaction(STORE, 'readwrite');
        tx.objectStore(STORE).put(record, record.id);
        tx.oncomplete = function () { resolve(record); };
        tx.onerror = function () { reject(tx.error); };
        tx.onabort = function () { reject(tx.error || new Error('idb-abort')); };
      });
    });
  }

  function idbDelete(id) {
    return openDb().then(function (db) {
      return new Promise(function (resolve, reject) {
        var tx = db.transaction(STORE, 'readwrite');
        tx.objectStore(STORE).delete(id);
        tx.oncomplete = function () { resolve(); };
        tx.onerror = function () { reject(tx.error); };
      });
    });
  }

  function readLocal() {
    try {
      var raw = window.localStorage.getItem(LOCAL_KEY);
      if (!raw) return null;
      var record = JSON.parse(raw);
      if (!record || !record.dataUrl) return null;
      return {
        id: 'local',
        width: record.width,
        height: record.height,
        name: record.name || '背景画像',
        src: record.dataUrl,
        updatedAt: record.updatedAt
      };
    } catch (err) { return null; }
  }

  function blobToDataUrl(blob) {
    return new Promise(function (resolve, reject) {
      var reader = new FileReader();
      reader.onload = function () { resolve(reader.result); };
      reader.onerror = function () { reject(reader.error || new Error('読み込みに失敗しました')); };
      reader.readAsDataURL(blob);
    });
  }

  function loadBitmap(file) {
    if (window.createImageBitmap) {
      return window.createImageBitmap(file, { imageOrientation: 'from-image' }).catch(function () {
        return window.createImageBitmap(file);
      });
    }
    return new Promise(function (resolve, reject) {
      var url = URL.createObjectURL(file);
      var img = new Image();
      img.onload = function () { resolve(img); URL.revokeObjectURL(url); };
      img.onerror = function () { URL.revokeObjectURL(url); reject(new Error('画像を読み込めません')); };
      img.src = url;
    });
  }

  function preparePhoto(file) {
    if (!file) return Promise.reject(new Error('画像を選択してください'));
    if (!/^image\/(jpe?g|pjpeg|png)$/.test(file.type)) {
      return Promise.reject(new Error('JPGまたはPNGを選択してください'));
    }
    if (file.size > MAX_INPUT) {
      return Promise.reject(new Error('画像は12MB以下にしてください'));
    }
    return loadBitmap(file).then(function (bitmap) {
      var width = bitmap.width;
      var height = bitmap.height;
      var scale = Math.min(1, MAX_DIM / Math.max(width, height));
      var cw = Math.max(1, Math.round(width * scale));
      var ch = Math.max(1, Math.round(height * scale));
      var canvas = document.createElement('canvas');
      canvas.width = cw;
      canvas.height = ch;
      var ctx = canvas.getContext('2d');
      ctx.fillStyle = '#eef4ea';
      ctx.fillRect(0, 0, cw, ch);
      ctx.drawImage(bitmap, 0, 0, cw, ch);
      if (bitmap.close) bitmap.close();
      return new Promise(function (resolve, reject) {
        canvas.toBlob(function (blob) {
          if (!blob) { reject(new Error('画像を変換できません')); return; }
          resolve({ blob: blob, width: cw, height: ch, name: file.name || '背景画像' });
        }, 'image/jpeg', QUALITY);
      });
    });
  }

  function assetPhoto(id) {
    var asset = window.TANOKAMI_FARM_MAP;
    if (!asset || !asset.src) return null;
    if (id !== (asset.id || ASSET_ID)) return null;
    return {
      id: asset.id || ASSET_ID,
      width: asset.width,
      height: asset.height,
      name: asset.name || 'サンプル農場マップ',
      src: asset.src
    };
  }

  function getPhoto(id) {
    if (!id) return Promise.resolve(null);
    if (id === 'local') return Promise.resolve(readLocal());
    var asset = assetPhoto(id);
    if (asset) return Promise.resolve(asset);
    if (useLocal) return Promise.resolve(null);
    return idbGet(id).then(function (record) {
      if (!record || !record.blob) return null;
      var src = srcCache[id] || (srcCache[id] = URL.createObjectURL(record.blob));
      return {
        id: id,
        width: record.width,
        height: record.height,
        name: record.name || '背景画像',
        src: src,
        updatedAt: record.updatedAt
      };
    }).catch(function () { return null; });
  }

  function savePhoto(photo) {
    var id = 'bg-' + Date.now().toString(36) + '-' + Math.random().toString(36).slice(2, 7);
    var record = {
      id: id,
      blob: photo.blob,
      width: photo.width,
      height: photo.height,
      name: photo.name || '背景画像',
      updatedAt: new Date().toISOString()
    };
    if (useLocal) return saveLocal(photo);
    return idbPut(record).then(function () {
      srcCache[id] = URL.createObjectURL(photo.blob);
      return {
        id: id,
        width: photo.width,
        height: photo.height,
        name: record.name,
        src: srcCache[id]
      };
    }).catch(function () { return saveLocal(photo); });
  }

  function saveLocal(photo) {
    return blobToDataUrl(photo.blob).then(function (dataUrl) {
      if (dataUrl.length > 4400000) throw new Error('画像が大きすぎます。別の画像を選んでください');
      var local = {
        width: photo.width,
        height: photo.height,
        name: photo.name || '背景画像',
        dataUrl: dataUrl,
        updatedAt: new Date().toISOString()
      };
      try {
        window.localStorage.setItem(LOCAL_KEY, JSON.stringify(local));
      } catch (err) {
        throw new Error('画像を保存できません（容量不足）');
      }
      return {
        id: 'local',
        width: photo.width,
        height: photo.height,
        name: local.name,
        src: dataUrl
      };
    });
  }

  function deletePhoto(id) {
    if (!id) return Promise.resolve();
    if (id === ASSET_ID || (window.TANOKAMI_FARM_MAP && id === window.TANOKAMI_FARM_MAP.id)) return Promise.resolve();
    if (id === 'local') {
      try { window.localStorage.removeItem(LOCAL_KEY); } catch (err) {}
      return Promise.resolve();
    }
    if (srcCache[id]) {
      URL.revokeObjectURL(srcCache[id]);
      delete srcCache[id];
    }
    if (useLocal) return Promise.resolve();
    return idbDelete(id).catch(function () {});
  }

  function containRect(boxW, boxH, imgW, imgH) {
    if (!imgW || !imgH) return { x: 0, y: 0, w: boxW, h: boxH };
    var scale = Math.min(boxW / imgW, boxH / imgH);
    var w = imgW * scale;
    var h = imgH * scale;
    return { x: (boxW - w) / 2, y: (boxH - h) / 2, w: w, h: h };
  }

  var layoutMemory = null;

  function storageOf(kind) {
    try { return window[kind] || null; } catch (err) { return null; }
  }

  function readWindowLayout() {
    try {
      var name = window.name || '';
      if (name.indexOf(NAME_PREFIX) === 0) return name.slice(NAME_PREFIX.length);
    } catch (err) {}
    return null;
  }

  function clearWindowLayout() {
    try {
      if ((window.name || '').indexOf(NAME_PREFIX) === 0) window.name = '';
    } catch (err) {}
  }

  function layoutTime(raw) {
    if (!raw) return -1;
    try {
      var parsed = JSON.parse(raw);
      var at = parsed && parsed.savedAt ? Date.parse(parsed.savedAt) : 0;
      return isFinite(at) ? at : 0;
    } catch (err) { return -1; }
  }

  function readStoredLayout() {
    var rawList = [];
    var stores = [storageOf('localStorage'), storageOf('sessionStorage')];
    for (var i = 0; i < stores.length; i++) {
      var store = stores[i];
      if (!store) continue;
      try {
        var raw = store.getItem(LAYOUT_KEY) || store.getItem(LEGACY_LAYOUT_KEY);
        if (raw) rawList.push(raw);
      } catch (err) {}
    }
    var named = readWindowLayout();
    if (named) rawList.push(named);
    if (layoutMemory) rawList.push(layoutMemory);
    if (!rawList.length) return null;
    var best = rawList[0];
    var bestAt = layoutTime(best);
    for (var j = 1; j < rawList.length; j++) {
      var at = layoutTime(rawList[j]);
      if (at > bestAt) { best = rawList[j]; bestAt = at; }
    }
    return best;
  }

  function loadLayout() {
    var raw = readStoredLayout();
    if (!raw) return null;
    try { return JSON.parse(raw); } catch (err) { return null; }
  }

  function saveLayout(layout) {
    var raw;
    try { raw = JSON.stringify(layout); } catch (err) { return { ok: false, mode: 'memory' }; }
    layoutMemory = raw;
    var local = storageOf('localStorage');
    if (local) {
      try {
        local.setItem(LAYOUT_KEY, raw);
        clearWindowLayout();
        return { ok: true, mode: 'local' };
      } catch (err) {}
    }
    var session = storageOf('sessionStorage');
    if (session) {
      try { session.setItem(LAYOUT_KEY, raw); return { ok: true, mode: 'session' }; } catch (err) {}
    }
    try {
      window.name = NAME_PREFIX + raw;
      return { ok: true, mode: 'window' };
    } catch (err) {}
    return { ok: false, mode: 'memory' };
  }

  window.TanokamiMapStore = {
    preparePhoto: preparePhoto,
    savePhoto: savePhoto,
    getPhoto: getPhoto,
    deletePhoto: deletePhoto,
    containRect: containRect,
    loadLayout: loadLayout,
    saveLayout: saveLayout,
    layoutKey: LAYOUT_KEY,
    localKey: LOCAL_KEY
  };
})();
