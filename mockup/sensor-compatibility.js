// 登録時の事前チェック。最終判定は Go の config.SetupsConflict と usbPlan が行う。
window.TanokamiSensorCompatibility = (function () {
  'use strict';
  function resources(m, slot) {
    if (['adc','loop'].includes(m.port)) return ['adc' + slot];
    if (m.port === 'diff') return ['adc0','adc1'];
    if (m.port === 'sdi') return ['sdi' + slot];
    if (m.port === 'sdi-pair') return ['sdi0','sdi1'];
    if (['pulse','contact'].includes(m.port)) return ['aux2'];
    return [m.port];
  }

  function conflicts(a, slotA, b, slotB) {
    if (a.metrics.some(key => b.metrics.includes(key))) return true;
    if ((a.port === 'onewire' && b.port.startsWith('sdi')) ||
        (b.port === 'onewire' && a.port.startsWith('sdi'))) return true;
    const used = resources(b, slotB);
    return resources(a, slotA).some(key => used.includes(key));
  }

  function conflictsWithC3LoRa(model) {
    return ['pulse', 'contact'].includes(model.port);
  }

  return Object.freeze({conflicts, conflictsWithC3LoRa});
})();
