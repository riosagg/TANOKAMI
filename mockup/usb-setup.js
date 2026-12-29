// 導入ガイドの選択を引き継ぐ。画面内の操作見本は、このページだけで再現する。
(() => {
  'use strict';

  const byId = id => document.getElementById(id);
  const models = window.TANOKAMI_MODELS;
  const samples = window.TANOKAMI_SETUP_SAMPLES;
  const catalog = window.TanokamiSensorPicker;
  const context = new URLSearchParams(location.hash.slice(1));
  const fromGuide = models.find(model => model.id === context.get('model'));
  const model = fromGuide ?? models.find(model => model.id === 'soil-kit');
  const guide = new URL('sensor-setup.html', location.href);
  const dark = document.documentElement.dataset.theme === 'dark';
  if (dark) guide.searchParams.set('theme', 'dark');
  const returnContext = new URLSearchParams();
  const node = context.get('node');
  const placement = context.get('placement');
  const boardNames = new Map([['xiao-c3', 'XIAO ESP32C3'], ['devkit-s3', 'ESP32-S3 DevKitC-1']]);
  const childName = boardNames.get(context.get('board'));
  const gatewayName = boardNames.get(context.get('gateway'));
  const transportRadios = document.querySelectorAll('input[name="transport"]');
  if (node && /^[a-z0-9][a-z0-9-]{1,62}$/.test(node)) {
    returnContext.set('node', node);
  }
  if (fromGuide) returnContext.set('model', fromGuide.id);
  if (placement === 'house' || placement === 'nursery') returnContext.set('placement', placement);
  if (childName) returnContext.set('board', context.get('board'));
  if (gatewayName) returnContext.set('gateway', context.get('gateway'));
  if (context.get('transport') === 'lora') document.querySelector('input[name="transport"][value="lora"]').checked = true;

  function updateLaunchContext() {
    const transport = document.querySelector('input[name="transport"]:checked').value;
    returnContext.set('transport', transport);
    guide.hash = returnContext.toString();
    document.querySelectorAll('[data-guide-link]').forEach(link => { link.href = guide.href; });
    const labels = [];
    if (childName) labels.push('子機 ' + childName);
    if (transport === 'lora' && gatewayName) labels.push('中継機 ' + gatewayName);
    byId('usbBoardSummary').textContent = labels.join(' ／ ');
    byId('usbBoardSummary').hidden = !labels.length;
  }
  transportRadios.forEach(radio => radio.addEventListener('change', updateLaunchContext));
  updateLaunchContext();

  const otherSensor = model.id !== 'soil-kit';
  const valuesPage = otherSensor ? 'sensors' : 'devices';
  const devicePage = new URL(valuesPage + (dark ? '-dark.html' : '.html'), location.href);
  if (returnContext.has('node')) devicePage.searchParams.set('node', node);
  byId('usbDeviceLink').href = devicePage.href;
  if (otherSensor) {
    byId('usbDeviceLink').textContent = 'センサーの測定値を確認する';
    byId('usbSoilCheck').hidden = true;
    byId('usbSensorCheck').hidden = false;
  }
  if (fromGuide) {
    const register = new URL(dark ? 'sensors-dark.html' : 'sensors.html', location.href);
    const selection = new URLSearchParams({model: fromGuide.id});
    if (returnContext.has('node')) selection.set('node', node);
    register.hash = selection.toString();
    byId('usbRegisterLink').href = register.href;
    byId('usbRegisterLink').hidden = false;
  }
  if (location.protocol !== 'file:') {
    document.querySelector('.usb-demo').remove();
    return;
  }
  byId('usbModel').textContent = model.name;

  const panels = ['connect', 'flash', 'wifi', 'receive'].map(name => byId(name + 'Step'));
  const steps = Array.from(document.querySelectorAll('.usb-steps li'));
  const connectForm = byId('connectForm');
  const wifiForm = byId('wifiForm');
  const usbPort = byId('usbPort');
  const network = byId('demoNetwork');
  const flashAction = byId('flashAction');
  const flashBack = byId('flashStep').querySelector('[data-back]');
  const flashFeedback = byId('flashFeedback');
  const flashStatus = byId('flashStatus');
  const flashProgress = byId('flashProgress');
  const readings = byId('usbReadings');
  let step = 0;
  let board = '';
  let firmwareWritten = false;
  let writing = false;
  let received = false;

  function updateSteps() {
    steps.forEach((item, index) => {
      const complete = index < step || received;
      item.toggleAttribute('data-complete', complete);
      item.firstElementChild.textContent = complete ? '✓' : index + 1;
      if (index === step && !received) item.setAttribute('aria-current', 'step');
      else item.removeAttribute('aria-current');
    });
  }

  function goTo(next) {
    step = next;
    panels.forEach((panel, index) => { panel.hidden = index !== next; });
    updateSteps();
    panels[next].querySelector('h2').focus();
  }

  function clearError(field) {
    field.removeAttribute('aria-invalid');
    byId(field === usbPort ? 'usbError' : 'wifiError').textContent = '';
  }

  function showError(field, message) {
    byId(field === usbPort ? 'usbError' : 'wifiError').textContent = message;
    field.setAttribute('aria-invalid', 'true');
    field.focus();
  }

  function updateFlash() {
    flashAction.textContent = firmwareWritten ? 'Wi-Fi設定へ進む' : '書き込みを試す';
    if (writing || firmwareWritten) {
      flashFeedback.hidden = false;
      flashStatus.textContent = writing ? '書き込み中…' : '書き込み完了';
    } else {
      flashFeedback.hidden = true;
      flashStatus.textContent = '';
    }
    flashProgress.hidden = !writing;
    flashBack.disabled = writing;
    if (writing) flashAction.setAttribute('aria-disabled', 'true');
    else flashAction.removeAttribute('aria-disabled');
  }

  connectForm.addEventListener('submit', event => {
    event.preventDefault();
    if (usbPort.value !== 'COM5') {
      showError(usbPort, 'USBケーブルを差し直す場面です。試しに「COM5」を選んで続けます。');
      return;
    }
    const choice = connectForm.querySelector('input[name="board"]:checked');
    if (choice.value !== board) {
      firmwareWritten = false;
      wifiForm.reset();
      clearError(network);
    }
    board = choice.value;
    byId('chosenBoard').textContent = choice.closest('label').querySelector('strong').textContent;
    byId('chosenPort').textContent = usbPort.selectedOptions[0].textContent;
    updateFlash();
    goTo(1);
  });
  usbPort.addEventListener('change', () => clearError(usbPort));

  flashAction.addEventListener('click', async () => {
    if (writing) return;
    if (firmwareWritten) {
      goTo(2);
      return;
    }
    writing = true;
    flashProgress.value = 0;
    updateFlash();
    for (const value of [35, 75, 100]) {
      await new Promise(resolve => setTimeout(resolve, 240));
      flashProgress.value = value;
    }
    writing = false;
    firmwareWritten = true;
    updateFlash();
  });

  wifiForm.addEventListener('submit', event => {
    event.preventDefault();
    if (network.value !== '2g') {
      showError(network, 'ESP32の接続用に「TANOKAMI-2G（2.4 GHz）」を選んでください。');
      return;
    }
    goTo(3);
  });
  network.addEventListener('change', () => clearError(network));

  byId('receiveAction').addEventListener('click', () => {
    const entries = [];
    for (const key of model.metrics.slice(0, 2)) {
      const metric = catalog.metric(key);
      const value = samples[key]?.[0];
      if (!metric || value == null) continue;
      const entry = document.createElement('div');
      const name = document.createElement('dt');
      const measurement = document.createElement('dd');
      const number = document.createElement('span');
      const quality = ['n', 'p', 'k', 'salt'].includes(key) ? '（EC由来・参考）' : key === 'ph' ? '（参考）' : '';
      name.textContent = metric.name + quality;
      number.className = 'usb-reading-value';
      number.textContent = value.toLocaleString(window.TANOKAMI_I18N?.locale || 'ja-JP');
      measurement.append(number, metric.unit);
      entry.append(name, measurement);
      entries.push(entry);
    }
    readings.replaceChildren(...entries);
    readings.hidden = !entries.length;
    byId('usbReceipt').dataset.state = 'ok';
    byId('receiveHint').hidden = true;
    byId('receiveStatus').textContent = '初回受信（見本）';
    byId('receiveActions').hidden = true;
    byId('doneActions').hidden = false;
    byId('doneActions').querySelector('a').focus();
    received = true;
    updateSteps();
  });

  document.querySelectorAll('[data-back]').forEach(button => {
    button.addEventListener('click', () => goTo(step - 1));
  });
  byId('redoSetup').addEventListener('click', () => {
    connectForm.reset();
    wifiForm.reset();
    clearError(usbPort);
    clearError(network);
    board = '';
    firmwareWritten = received = false;
    byId('usbReceipt').dataset.state = 'waiting';
    byId('receiveStatus').textContent = '受信待ち';
    byId('receiveHint').hidden = false;
    readings.hidden = true;
    byId('receiveActions').hidden = false;
    byId('doneActions').hidden = true;
    goTo(0);
  });

  byId('usbSetup').hidden = false;
})();
