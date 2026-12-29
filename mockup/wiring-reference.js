// 導入ガイド専用の標準配線例。型番の登録・競合判定からは参照しない。
window.TanokamiWiringReference = (function () {
  'use strict';
  const s3LoRaPins = ['GPIO15', 'GPIO16', 'GPIO10', 'GPIO11'];
  // E220_SETUP.md の順序に合わせて TX、RX、M0/M1、AUX を記載する。
  const loraPins = {
    child: {'xiao-c3': ['D8 / GPIO8', 'D3 / GPIO5', 'D0 / GPIO2', 'D10 / GPIO10'], 'devkit-s3': s3LoRaPins},
    gateway: {'xiao-c3': ['D6 / GPIO21', 'D7 / GPIO20', 'D2 / GPIO4', 'D3 / GPIO5'], 'devkit-s3': s3LoRaPins}
  };

  // ピン割り当ては firmware/README.md の「型番から測定を始める」に対応する。
  function modelConnection(port, board) {
    const pin = (xiao, s3) => {
      if (board === 'xiao-c3') return xiao;
      if (board === 'devkit-s3') return s3;
      return 'XIAO ' + xiao + ' ／ S3 ' + s3;
    };
    const i2c = [['SDA', pin('D4', 'GPIO8')], ['SCL', pin('D5', 'GPIO9')]];
    const pullup = 'SDA・SCLは3.3 Vにプルアップします。';
    const aux1 = pin('D1', 'GPIO6');
    const aux2 = pin('D10', 'GPIO7');
    if (port.startsWith('i2c:')) return {
      rows: [...i2c, ['センサー基板の電源端子', '子機の3V3'], ['GND', '子機のGND']],
      note: '3.3 V給電に対応した基板を使います。I²Cアドレスは0x' + port.slice(4).toUpperCase() + '。' + pullup
    };
    if (['adc', 'diff', 'loop'].includes(port)) {
      const rows = port === 'diff' ? [['差動出力', 'ADS1115のA0・A1']] :
        [[port === 'loop' ? '電流受信器の電圧出力' : '測定回路の電圧出力', 'ADS1115の選択端子（A0〜A3）']];
      return {
        rows: rows.concat(i2c.map(([signal, boardPin]) => ['ADS1115の' + signal, boardPin]),
          [['ADS1115のVDD', '子機の3V3'], ['ADS1115のGND', '子機のGND']]),
        note: 'ADS1115は3.3 V給電、アドレス0x48です。' + pullup + (port === 'loop' ?
          ' 4–20 mAは低圧側の150 Ω精密抵抗で0.60〜3.00 Vに変換します。接地条件が異なる場合は絶縁受信器を使います。' : '')
      };
    }
    if (port === 'sdi' || port === 'sdi-pair') return {
      rows: [['計器のSDI-12データ線', 'SDI-12変換器'], ['変換器の子機側', aux1]],
      note: '双方向・非反転の3.3 V対応変換器と、計器指定の電源を使います。アドレスは計器の設定に合わせます。'
    };
    if (port === 'onewire') return {
      rows: [['DQ（データ）', aux1], ['DQ', '4.7 kΩを介して3.3 V'],
        ['VDD', '子機の3V3'], ['GND', '子機のGND']],
      note: '外部給電の3線式です。プローブの電源線・GND・DQを現物で照合してください。'
    };
    if (port === 'pulse') return {rows: [['3.3 Vに変換したパルス出力', aux2]], note: 'AUX2の入力電圧は3.3 Vです。'};
    if (port === 'contact') return {rows: [['無電圧接点の片側', aux2], ['無電圧接点のもう片側', '子機のGND']], note: 'AUX2は3.3 Vの入力です。'};
    if (port === 'rs485') return {
      rows: [['センサーのA', 'MAX3485のA'], ['センサーのB', 'MAX3485のB'],
        ['センサーの電源＋', '定格に合う別電源の＋'], ['センサーのGND', '別電源の−・MAX3485・子機と共通のGND'],
        ['MAX3485のVCC', '子機の3V3'], ['MAX3485のDI', pin('D6', 'GPIO17')],
        ['MAX3485のRO', pin('D7', 'GPIO18')], ['MAX3485のDEと/RE', pin('D2', 'GPIO4')]],
      note: '3.3 V品のMAX3485を使います。センサーの線色は現物の説明書で確認してください。'
    };
    return {rows: [], note: ''};
  }

  return Object.freeze({modelConnection, loraPins});
})();
