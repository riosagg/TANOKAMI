/*
 * config.h — TANOKAMI 土壌センサーノード（ESP32-S3 / XIAO ESP32C3）設定
 *
 * ここに書く Wi-Fi / PC の値は「ダミーのプレースホルダ」。
 * 実ネットワークの SSID・パスワード・API キーはこのファイルに書かず、
 * 同ディレクトリに config_local.h を作って上書きする（コミット対象外にする）。
 *
 * Wi-Fi・子機鍵・公開 CA を含む設定例は firmware/README.md §2 を参照。
 *
 * config_local.h が無ければ、このファイルのダミー値がそのまま使われる。
 */
#pragma once

#define TANOKAMI_WIFI 1
#define TANOKAMI_LORA 2

// 個人用設定を先に読み、未定義の項目だけに既定値を使う。
#if __has_include("config_local.h")
#include "config_local.h"
#endif

#ifndef TANOKAMI_TRANSPORT
#define TANOKAMI_TRANSPORT TANOKAMI_WIFI
#endif
#if TANOKAMI_TRANSPORT != TANOKAMI_WIFI && TANOKAMI_TRANSPORT != TANOKAMI_LORA
#error "Set TANOKAMI_TRANSPORT to TANOKAMI_WIFI or TANOKAMI_LORA"
#endif

// ============================================================
// 1. ネットワーク（★ダミー値。実値は config_local.h へ）
// ============================================================
#ifndef WIFI_SSID
#define WIFI_SSID "YOUR_WIFI_SSID"        // 例: "tanokami-2g"
#endif
#ifndef WIFI_PASS
#define WIFI_PASS "YOUR_WIFI_PASSWORD"    // 例: "********"（実値は書かない）
#endif
#ifndef SERVER_HOST
#define SERVER_HOST "192.168.1.100"       // 受信サーバー。HTTPS では証明書に記載された名前または IP
#endif
#ifndef SERVER_PORT
#define SERVER_PORT 8000                  // 受信サーバーの待受ポート
#endif
#ifndef API_PATH
#define API_PATH "/api/v1/readings"       // API_CONTRACT.md §4.1
#endif
#ifndef API_KEY
#define API_KEY ""                        // この子機だけに割り当てた鍵
#endif

// ============================================================
// HTTPS is mandatory when API_KEY is set. Put the public CA certificate in config_local.h.
#ifndef SERVER_CA_PEM
#define SERVER_CA_PEM ""
#endif

// 2. ノード識別子（API_CONTRACT.md §4.1）
// ============================================================
#ifndef DEVICE_ID
#define DEVICE_ID "soil-node-01"          // ^[a-z0-9][a-z0-9-]{1,62}$
#endif
#ifndef SITE_ID
#define SITE_ID "field-01"
#endif
#ifndef SENSOR_ID
#define SENSOR_ID "soil-rs485-01"
#endif
#ifndef FIRMWARE_VERSION
#define FIRMWARE_VERSION "0.5.4"
#endif

// ============================================================
// 3. ピン割当（Arduino IDE で選択したボードに合わせる）
// ============================================================
// MAX3485（3.3V の RS485 トランシーバ）との接続
#if defined(ARDUINO_XIAO_ESP32C3)
#ifndef MODBUS_TX_PIN
#define MODBUS_TX_PIN 21                  // D6 -> DI
#endif
#ifndef MODBUS_RX_PIN
#define MODBUS_RX_PIN 20                  // D7 <- RO
#endif
#ifndef LED_PIN
#if TANOKAMI_TRANSPORT == TANOKAMI_LORA
#define LED_PIN -1                        // LoRa RX が D3 を使用
#else
#define LED_PIN 5                         // D3、外付け LED（任意）
#endif
#endif
#endif

// ESP32-S3 DevKitC-1 の従来値。DE と /RE は両基板とも GPIO4（XIAO は D2）。
#ifndef MODBUS_TX_PIN
#define MODBUS_TX_PIN 17                  // ESP32 TX -> MAX3485 DI（基板表記 RXD/TXD は現物確認）
#endif
#ifndef MODBUS_RX_PIN
#define MODBUS_RX_PIN 18                  // ESP32 RX <- MAX3485 RO
#endif
#ifndef RS485_DE_PIN
#define RS485_DE_PIN 4                    // DE（送信イネーブル）HIGH=送信
#endif
#ifndef RS485_RE_PIN
#define RS485_RE_PIN 4                    // RE（受信イネーブル）LOW=受信。DE と結線済み基板なら同じ番号でよい
#endif

// AUX1 is shared by SDI-12 and OneWire. AUX2 is shared by contacts and pulses.
#ifndef SENSOR_AUX1
#if defined(ARDUINO_XIAO_ESP32C3)
#define SENSOR_AUX1 3
#else
#define SENSOR_AUX1 6
#endif
#endif
#ifndef SENSOR_AUX2
#if defined(ARDUINO_XIAO_ESP32C3)
#define SENSOR_AUX2 10
#else
#define SENSOR_AUX2 7
#endif
#endif

// I²C modules on the board's SDA/SCL pins. Override for a module with ADDR high.
#ifndef BH1750_ADDRESS
#define BH1750_ADDRESS 0x23
#endif
#ifndef SHT3X_ADDRESS
#define SHT3X_ADDRESS 0x44
#endif

// 状態 LED（外付け LED＋電流制限抵抗。ESP32-S3-DevKitC-1 の RGB LED は使わない）
#ifndef LED_PIN
#define LED_PIN 2
#endif
#ifndef LED_ON_LEVEL
#define LED_ON_LEVEL HIGH                 // カソード接地なら HIGH で点灯
#endif

#if TANOKAMI_TRANSPORT == TANOKAMI_LORA
#ifndef LORA_NODE_ADDRESS
#define LORA_NODE_ADDRESS 2
#endif
#ifndef LORA_GATEWAY_ADDRESS
#define LORA_GATEWAY_ADDRESS 1
#endif
#ifndef LORA_CHANNEL
#define LORA_CHANNEL 0
#endif
#ifndef LORA_KEY_HEX
#define LORA_KEY_HEX ""
#endif
#ifndef LORA_REWRITE_RADIO_CONFIG
#define LORA_REWRITE_RADIO_CONFIG false
#endif
#if defined(ARDUINO_XIAO_ESP32C3)
#define LORA_DEFAULT_PINS 5, 8, 2, 10       // RX, TX, M0/M1, AUX
#elif defined(CONFIG_IDF_TARGET_ESP32S3)
#define LORA_DEFAULT_PINS 16, 15, 10, 11
#else
#error "The LoRa node supports XIAO ESP32C3 or ESP32-S3"
#endif
constexpr int loraDefaultPins[] = {LORA_DEFAULT_PINS};
#ifndef LORA_RX_PIN
#define LORA_RX_PIN loraDefaultPins[0]
#endif
#ifndef LORA_TX_PIN
#define LORA_TX_PIN loraDefaultPins[1]
#endif
#ifndef LORA_MODE_PIN
#define LORA_MODE_PIN loraDefaultPins[2]
#endif
#ifndef LORA_AUX_PIN
#define LORA_AUX_PIN loraDefaultPins[3]
#endif
constexpr bool loraUsesPin(int pin) {
  return pin == LORA_RX_PIN || pin == LORA_TX_PIN || pin == LORA_MODE_PIN || pin == LORA_AUX_PIN;
}
#endif

// DE と RE が同じピンかどうかをここで判定する（スケッチ側の分岐に使う）
#if RS485_DE_PIN == RS485_RE_PIN
#define RS485_DE_RE_SHARED 1              // 1本の GPIO で DE/RE をまとめて制御
#else
#define RS485_DE_RE_SHARED 0              // 2本を個別に制御
#endif

// ============================================================
#ifdef TANOKAMI_COMMON_WIFI
#include "sensor_pins.h"
#endif

// 4. Modbus RTU（PDF 5ページ・API_CONTRACT.md §3）
// ============================================================
#ifndef MODBUS_SLAVE_ADDR
#define MODBUS_SLAVE_ADDR 0x02            // 暫定値。受領品の個別アドレスに合わせる
#endif
#ifndef MODBUS_BAUD
#define MODBUS_BAUD 9600                  // 9600bps
#endif
#ifndef MODBUS_START_REG
#define MODBUS_START_REG 0x0000           // 開始レジスタ
#endif
#ifndef MODBUS_REG_COUNT
#define MODBUS_REG_COUNT 8                // 8レジスタ（FC03）
#endif
static_assert(MODBUS_REG_COUNT == 8, "The soil sensor decoder requires exactly 8 registers");
#ifndef MODBUS_TIMEOUT_MS
#define MODBUS_TIMEOUT_MS 1000            // 応答待ち（モード0なら実測 100ms 未満で返る）
#endif
#ifndef MODBUS_TX_GUARD_US
#define MODBUS_TX_GUARD_US 1200           // DE を落とす前の最終バイト送出待ち（9600bps で 1 文字 ≒ 1040µs）
#endif
#ifndef MODBUS_INTER_FRAME_MS
#define MODBUS_INTER_FRAME_MS 50          // 連続読取時のフレーム間隔
#endif

// ============================================================
// 5. 送信・周期（API_CONTRACT.md §4.1）
// ============================================================
#ifndef SAMPLE_INTERVAL_MS
#define SAMPLE_INTERVAL_MS (5UL * 60UL * 1000UL)  // 5分周期
#endif
#ifndef FIRST_SAMPLE_DELAY_MS
#define FIRST_SAMPLE_DELAY_MS 15000UL             // 起動後、Wi-Fi 接続と NTP を待つ
#endif
#ifndef HTTP_TIMEOUT_MS
#define HTTP_TIMEOUT_MS 5000
#endif
#ifndef HTTP_MAX_ATTEMPTS
#define HTTP_MAX_ATTEMPTS 3                       // 最大3試行（待ち 500ms → 1000ms）
#endif
#ifndef HTTP_RETRY_BASE_MS
#define HTTP_RETRY_BASE_MS 500
#endif
#ifndef PENDING_CAPACITY
#define PENDING_CAPACITY 50                       // 未送信リングバッファ件数（要件: 最低50）
#endif
#ifndef PREFS_NAMESPACE
#define PREFS_NAMESPACE "soilnode"                // NVS(Preferences) 名前空間
#endif

// ============================================================
// 6. Wi-Fi / 時刻
// ============================================================
#ifndef WIFI_CONNECT_TIMEOUT_MS
#define WIFI_CONNECT_TIMEOUT_MS 20000UL   // 起動時の接続待ち
#endif
#ifndef WIFI_RETRY_INTERVAL_MS
#define WIFI_RETRY_INTERVAL_MS 30000UL    // 切断時の再接続試行間隔
#endif
#ifndef NTP_SERVER1
#define NTP_SERVER1 "ntp.nict.jp"
#endif
#ifndef NTP_SERVER2
#define NTP_SERVER2 "pool.ntp.org"
#endif
#ifndef JST_OFFSET_SEC
#define JST_OFFSET_SEC (9 * 3600)         // タイムスタンプは epoch から +9h して手計算
#endif
#ifndef TIME_VALID_EPOCH
#define TIME_VALID_EPOCH 1700000000UL     // これ未満は「時刻未同期」として timestamp を省略
#endif

// ============================================================
// 7. デバッグ
// ============================================================
#ifndef DEBUG_MODBUS
#define DEBUG_MODBUS 0                    // 1 にすると送受信フレームを16進でシリアル出力
#endif
