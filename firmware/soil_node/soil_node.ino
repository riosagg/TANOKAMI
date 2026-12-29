/*
 * soil_node.ino — TANOKAMI 農業IoT 土壌センサーノード（Arduino-ESP32）
 *
 * 7-in-1 土壌センサー（RS485・Modbus RTU）を MAX3485 経由で読み、
 * 子機の設定に従って Wi-Fi または LoRa で PC の Go 受信機へ送る。
 *
 * 仕様の正: API_CONTRACT.md §3（レジスタ・換算）／§4.1（POST JSON）
 * PDF: Soil multi parameter sensor.pdf 5〜8ページ（FC03・9600 8N1・slave 0x02）
 *
 * 実装方針:
 *  - Modbus はライブラリを使わず自前実装（FC03 のみ・8レジスタ固定）
 *  - DE/RE は GPIO 1本（または2本）で方向制御。送信後は必ず受信へ戻す
 *  - 値の欠測は null。0 で埋めない（API_CONTRACT.md §3 の不変条件）
 *  - 測定を先にLittleFSへ保存。通常送信は最大3試行。未確認分は履歴として再送
 *  - LED で「正常／受信機への送信待ち・失敗／センサー異常」を区別する
 */

#include <Arduino.h>
#include "config.h"
#if TANOKAMI_TRANSPORT == TANOKAMI_WIFI
#include <WiFi.h>
#include <WiFiClient.h>
#include <WiFiClientSecure.h>
#include <HTTPClient.h>
#else
#include <TanokamiLoRa.h>
#include <sys/time.h>
#endif
#include <Wire.h>
#include <Preferences.h>
#include <LittleFS.h>
#include <esp_partition.h>
#include "measurement_log.h"
#include <esp_system.h>
#if __has_include(<esp_random.h>)
#include <esp_random.h>   // Arduino-ESP32 3.x（IDF5）系。2.x は esp_system.h 側に宣言がある
#endif
#include <time.h>

#include "model_reader.h"

#if TANOKAMI_TRANSPORT == TANOKAMI_WIFI
#ifdef TANOKAMI_USB_WIFI_SETUP
void printHistoryStatus();
#include "usb_wifi_setup.h"
static UsbWifiSetup s_usbWifi;
#ifdef TANOKAMI_COMMON_WIFI
SensorPins sensorPins;
#undef DEVICE_ID
#undef SERVER_HOST
#undef SERVER_PORT
#undef SERVER_CA_PEM
#define DEVICE_ID s_usbWifi.record.id
#define SERVER_HOST s_usbWifi.record.host
#define SERVER_PORT atoi(s_usbWifi.record.port)
#define SERVER_CA_PEM s_usbWifi.record.ca
#elif defined(TANOKAMI_OTA_PORTABLE)
static String otaDevice, otaHost, otaCA;
static uint32_t otaPort;
#undef DEVICE_ID
#undef SERVER_HOST
#undef SERVER_PORT
#undef SERVER_CA_PEM
#define DEVICE_ID otaDevice.c_str()
#define SERVER_HOST otaHost.c_str()
#define SERVER_PORT otaPort
#define SERVER_CA_PEM otaCA.c_str()
#endif
static const char* const s_wifiSsid = s_usbWifi.settings.ssid;
static const char* const s_wifiPassword = s_usbWifi.settings.password;
static const char* const s_deviceKey = s_usbWifi.settings.apiKey;
#else
static const char* const s_wifiSsid = WIFI_SSID;
static const char* const s_wifiPassword = WIFI_PASS;
static const char* const s_deviceKey = API_KEY;
#endif
#endif

// ============================================================
// 定数
// ============================================================
static const uint8_t MODBUS_FC_READ_HOLDING = 0x03;
static const size_t MODBUS_REQ_LEN = 8;                       // addr,fc,startH,startL,cntH,cntL,crcL,crcH
static const size_t MODBUS_RESP_OVERHEAD = 5;                 // addr,fc,byteCount,crcL,crcH
// 1件分の JSON を保持する長さ。
//   - **最悪 526B**: 温度レジスタが 0x8000（int16=-32768 → -3276.8℃）で、
//     他のレジスタが 0xFFFF（RS485 のバスノイズ・センサー内部異常）のとき。
//     範囲外でも値は保持する設計（0 埋めしない）ため、桁数が増える。
//   I²C の3項目で最大75B追加。標準IDのテストベクトルは計601B。
//   型番・設置版と追加項目を含めて3,799Bまで保持し、NVSに直近の計測を個別に保存する。
//   **フィールドを増やすときは、この値と firmware/test_vectors.md の最悪長を先に再計算すること。**
static const size_t PENDING_PAYLOAD_MAX = 3800;
static const size_t PENDING_NVS_LIMIT = 8192;                 // 1バンクの計測本文の合計
static const unsigned long PENDING_FLUSH_INTERVAL_MS = 30000UL;  // 未送信バッファの掃出し間隔
static const uint8_t PENDING_NVS_KEEP = 4;                    // NVS へ退避する最大件数（再起動対策・値サイズ上限の都合）
static const uint32_t SEQ_PERSIST_EVERY = 12;                 // sequence を NVS へ書く間隔（フラッシュ消耗対策）

// ============================================================
// エラービット（errors 配列へ変換する）
// ============================================================
enum : uint8_t {
  ERR_TIMEOUT = 0x01,   // 応答なし
  ERR_CRC = 0x02,       // CRC 不一致・フレーム不正
  ERR_RANGE = 0x04,     // 測定範囲外（値は保持する）
};

// 送信結果。4xx は「payload が受け付けられない」ので再送しても無駄 → 破棄する
enum SendResult : uint8_t {
  SEND_OK = 0,
  SEND_RETRY = 1,       // 5xx・通信エラー等。再送 or リングバッファ退避
  SEND_REJECTED = 2,    // 4xx。再送しない
};

// ============================================================
// 型
// ============================================================
struct SensorReading {
  bool commOk;            // Modbus 応答が正常だったか
  uint8_t errors;         // エラービット
  uint16_t raw[MODBUS_REG_COUNT];
  float temperatureC;
  float moisturePct;
  float ph;
  uint16_t ecUsCm;
  uint16_t saltRaw;
  uint16_t nitrogen;
  uint16_t phosphorus;
  uint16_t potassium;
  float illuminance, airTemperature, relativeHumidity;
};

struct PendingItem {
  String payload;
};

// ============================================================
// グローバル状態
// ============================================================
// The old RAM/NVS queue is kept for upgrades and a failed mount only.
static tanokami::MeasurementLog s_log;
static bool s_logReady = false;
#if TANOKAMI_TRANSPORT == TANOKAMI_WIFI
static bool s_replaySupported = false;
#endif
static uint32_t s_ack = 0;
static char s_replayFrame[tanokami::MeasurementLog::MaxJson + 1];
static PendingItem s_pending[PENDING_CAPACITY];
static uint16_t s_pendingHead = 0;    // 最古の位置
static uint16_t s_pendingCount = 0;

enum ExtraSensor : uint8_t { LIGHT = 1, AIR_TEMP = 2, AIR_RH = 4, NO_SOIL = 8 };
static uint8_t s_extraSensors = 0;
static Preferences s_prefs;
static String s_bootId;
static uint32_t s_sequence = 0;
static uint32_t s_nextSampleAt = 0;
static uint32_t s_nextFlushAt = 0;
#if TANOKAMI_TRANSPORT == TANOKAMI_WIFI
static uint8_t legacyProbe = 0;
static uint32_t s_nextWifiRetryAt = 0;
#else
using namespace tanokami_lora;
#if defined(ARDUINO_XIAO_ESP32C3)
#if !defined(ARDUINO_USB_CDC_ON_BOOT) || !ARDUINO_USB_CDC_ON_BOOT
#error "Enable USB CDC On Boot to free UART0 for LoRa on XIAO ESP32C3"
#endif
static HardwareSerial &radioUart = Serial0;
#else
static HardwareSerial &radioUart = Serial2;
#endif
static_assert(!loraUsesPin(MODBUS_RX_PIN) && !loraUsesPin(MODBUS_TX_PIN)
              && !loraUsesPin(RS485_DE_PIN) && !loraUsesPin(RS485_RE_PIN)
              && !loraUsesPin(SDA) && !loraUsesPin(SCL) && !loraUsesPin(LED_PIN),
              "LoRa pins overlap another peripheral");
static_assert(LORA_RX_PIN != LORA_TX_PIN && LORA_MODE_PIN != LORA_AUX_PIN
              && LORA_MODE_PIN != LORA_RX_PIN && LORA_MODE_PIN != LORA_TX_PIN
              && LORA_AUX_PIN != LORA_RX_PIN && LORA_AUX_PIN != LORA_TX_PIN,
              "Each LoRa signal needs its own GPIO");
static_assert(LORA_NODE_ADDRESS > 0 && LORA_NODE_ADDRESS < 0xffff
              && LORA_GATEWAY_ADDRESS > 0 && LORA_GATEWAY_ADDRESS < 0xffff
              && LORA_NODE_ADDRESS != LORA_GATEWAY_ADDRESS
              && LORA_CHANNEL >= 0 && LORA_CHANNEL <= MaxChannel
              && PENDING_PAYLOAD_MAX == MessageLimit + 1, "Invalid LoRa addressing or message limit");
static E220 radio(radioUart, {LORA_RX_PIN, LORA_TX_PIN, LORA_MODE_PIN, LORA_AUX_PIN},
                  LORA_NODE_ADDRESS, LORA_CHANNEL);
static Key loraKey;
static Assembly loraReply;
static bool loraKeyReady = false;
#endif

static bool s_hasSample = false;      // 一度でも読取を試したか（起動直後の誤表示を防ぐ）
static bool s_lastSensingOk = false;
static SendResult s_lastSendResult = SEND_RETRY;
static bool s_pendingDirty = false;   // リングバッファが変わった（NVS へ書く必要あり）
static uint8_t s_ledMode = 1;         // 0=正常, 1=初回・通信待ち, 2=センサー異常

// ============================================================
// プロトタイプ宣言（.ino は自動生成に頼らず明示する）
// ============================================================
// Modbus / RS485
uint16_t modbusCrc16(const uint8_t *buf, size_t len);
void rs485SetTransmit(bool transmit);
bool modbusReadHoldingRegisters(uint8_t slave, uint16_t startReg, uint16_t count,
                                   uint16_t *out, uint8_t *errorBits);
void readSensor(SensorReading *r);
void readExtraSensors(SensorReading *r);
void applySensorConfig(const String &header);
bool inRange(float value, float low, float high);

// 換算
float rawToInt16(uint16_t raw);
void applyCalibration(const uint16_t *regs, SensorReading *r);

// JSON
void appendKey(String &json, const char *key);
void appendFloatOrNull(String &json, const char *key, float value, uint8_t decimals, bool present);
void appendIntOrNull(String &json, const char *key, long value, bool present);
String buildReadingJson(const SensorReading *r);

// 送信
#if TANOKAMI_TRANSPORT == TANOKAMI_WIFI
String buildServerUrl();
int httpPostJson(const String &payload);   // HTTP ステータス。通信失敗は -1
#else
SendResult sendLoRa(const String &payload);
#endif
SendResult sendWithRetry(const String &payload);

// 未送信バッファ（リング）
bool pendingPush(const String &payload);
void pendingPop();
const char *pendingPeek();
bool pendingPersist();
void pendingRestore();
void flushPending();
void persistIfDirty();
bool openMeasurementLog();
void flushMeasurementLog();
void checkpointLog(uint32_t id);

// 時刻・Wi-Fi・LED
bool timeIsValid();
String formatIsoJst(time_t epoch);
#if TANOKAMI_TRANSPORT == TANOKAMI_WIFI
void maintainWifi();
bool wifiConnected();
#endif
void updateLed();
void setLedMode(uint8_t mode);
String makeBootId();

// ============================================================
// setup / loop
// ============================================================
#ifdef TANOKAMI_WIFI_OTA
#include "wifi_ota.h"
#endif
void setup() {
#ifdef TANOKAMI_WIFI_OTA
  WifiOta::begin();
#endif
  Serial.begin(115200);
  delay(200);
  Serial.println();
  Serial.println(F("[boot] TANOKAMI soil node start"));

#ifdef TANOKAMI_COMMON_WIFI
  if (!s_prefs.begin(PREFS_NAMESPACE, false)) return;
  s_usbWifi.load(s_prefs);
  sensorPins.load(s_prefs);
  if (!s_wifiSsid[0]) return;  // USB provisioning only. Do not mount or sample yet.
#endif
  if (LED_PIN >= 0) {
    pinMode(LED_PIN, OUTPUT);
    digitalWrite(LED_PIN, LED_ON_LEVEL == HIGH ? LOW : HIGH); // 消灯
  }
  pinMode(RS485_DE_PIN, OUTPUT);
#if !RS485_DE_RE_SHARED
  pinMode(RS485_RE_PIN, OUTPUT);
#endif
  rs485SetTransmit(false);                                    // 既定は受信

  Serial1.begin(MODBUS_BAUD, SERIAL_8N1, (int8_t)MODBUS_RX_PIN, (int8_t)MODBUS_TX_PIN);
  Serial.printf("[boot] Modbus UART: RX=%d TX=%d %ubps 8N1, slave=0x%02X\n",
                (int)MODBUS_RX_PIN, (int)MODBUS_TX_PIN, (unsigned)MODBUS_BAUD,
                (unsigned)MODBUS_SLAVE_ADDR);

#ifndef TANOKAMI_COMMON_WIFI
  s_prefs.begin(PREFS_NAMESPACE, false);
#endif
#ifdef TANOKAMI_OTA_PORTABLE
  otaDevice=s_prefs.getString("otaId","");
  otaHost=s_prefs.getString("otaHost","");
  otaPort=s_prefs.getUInt("otaPort",0);
  otaCA=s_prefs.getString("otaCA","");
  if (!otaDevice.length() || !otaHost.length() || !otaPort || otaPort>65535 ||
      !otaCA.startsWith("-----BEGIN CERTIFICATE-----")) return;
#endif
  s_sequence = s_prefs.getUInt("seq", 0);
  s_extraSensors = s_prefs.getUChar("extra", 0) & (LIGHT | AIR_TEMP | AIR_RH | NO_SOIL);
#ifdef TANOKAMI_COMMON_WIFI
  Wire.begin(sensorPins.pins[3], sensorPins.pins[4]);
#else
  Wire.begin();
#endif
#ifdef TANOKAMI_INITIAL_MANIFEST
  // The installation revision is generated by the local receiver, not by the browser.
  if (s_prefs.getString("setupId", "") != DEVICE_ID) {
    s_prefs.putString("models", TANOKAMI_INITIAL_MANIFEST);
    s_prefs.putUChar("extra", 0);
    s_prefs.putString("setupId", DEVICE_ID);
  }
#endif
#ifdef TANOKAMI_COMMON_WIFI
  const String savedManifest = s_prefs.getString("models", s_usbWifi.record.models);
#else
  const String savedManifest = s_prefs.getString("models", "");
#endif
  if (savedManifest.length() && !configureModels(savedManifest, s_extraSensors)) {
    s_extraSensors = 0;
    Serial.println(F("[config] saved sensor setup could not be used"));
  }
  s_bootId = makeBootId();
  pendingRestore();
  s_logReady = openMeasurementLog();
  if (!s_logReady) Serial.println(F("[history] storage unavailable, legacy queue only"));
  Serial.printf("[boot] boot_id=%s sequence=%lu pending=%u\n",
                s_bootId.c_str(), (unsigned long)s_sequence, (unsigned)s_pendingCount);

#if TANOKAMI_TRANSPORT == TANOKAMI_WIFI
#ifdef TANOKAMI_USB_WIFI_SETUP
#ifndef TANOKAMI_COMMON_WIFI
  s_usbWifi.load(s_prefs);
#endif
  WiFi.persistent(false);
#endif
  WiFi.mode(WIFI_STA);
  WiFi.setSleep(false);
  if (s_wifiSsid[0]) maintainWifi();     // 初回は待つ（タイムアウトあり）

  configTime(0, 0, NTP_SERVER1, NTP_SERVER2);   // epoch は UTC。JST は表示時に +9h
#else
  loraKeyReady = validDeviceId(DEVICE_ID) && parseKey(LORA_KEY_HEX, loraKey);
  if (!loraKeyReady) Serial.println(F("[lora] configure the device ID and a 32-byte pairing key"));
  else if (!radio.begin(LORA_REWRITE_RADIO_CONFIG)) Serial.println(F("[lora] modem setup failed; check wiring"));
  else Serial.println(F("[lora] modem ready"));
#endif
  Serial.println(F("[boot] setup done"));

  s_nextSampleAt = millis() + FIRST_SAMPLE_DELAY_MS;
  s_nextFlushAt = millis() + PENDING_FLUSH_INTERVAL_MS;
}

void loop() {
#ifdef TANOKAMI_WIFI_OTA
  WifiOta::guard();
#endif
  updateLed();
#if TANOKAMI_TRANSPORT == TANOKAMI_WIFI
#ifdef TANOKAMI_USB_WIFI_SETUP
  s_usbWifi.poll(s_prefs, DEVICE_ID);
  if (!s_wifiSsid[0]) {
    delay(10);
    return;
  }
#endif
  maintainWifi();
#endif

  const uint32_t now = millis();

  if ((int32_t)(now - s_nextSampleAt) >= 0) {
    s_nextSampleAt = now + SAMPLE_INTERVAL_MS;

    SensorReading reading{};
    if (!(s_extraSensors & NO_SOIL)) readSensor(&reading);
    readExtraSensors(&reading);
    readModels();
    s_hasSample = true;
    // 仕様メモ §7: センサー異常 = 応答なし・CRC異常・値の妥当性チェック失敗（範囲外）
    s_lastSensingOk = ((s_extraSensors & NO_SOIL) || (reading.commOk && reading.errors == 0))
        && (!(s_extraSensors & LIGHT) || isfinite(reading.illuminance))
        && (!(s_extraSensors & AIR_TEMP) || isfinite(reading.airTemperature))
        && (!(s_extraSensors & AIR_RH) || isfinite(reading.relativeHumidity)) && modelReadingsAvailable();

    const String payload = buildReadingJson(&reading);
    Serial.printf("[sample] seq=%lu sensor_ok=%s json=%u bytes\n",
                  (unsigned long)(s_sequence + 1), reading.commOk ? "true" : "false",
                  (unsigned)payload.length());

    // Commit before the first network attempt, including readings sent successfully.
    const bool caughtUp = s_ack == s_log.newest();
    uint32_t logged = 0;
    if (s_logReady && payload.endsWith("]}")) {
      logged = s_log.append(payload.c_str(), millis());
      if (!logged) {
        Serial.println(F("[history] write failed, legacy queue only until reboot"));
        s_logReady = false;
      }
    }
    s_lastSendResult = sendWithRetry(payload);
    if (logged && caughtUp && s_lastSendResult == SEND_OK) checkpointLog(logged);
#ifdef TANOKAMI_WIFI_OTA
    WifiOta::reading(logged && s_lastSendResult==SEND_OK && !s_log.corruptSegments());
#endif
#if TANOKAMI_TRANSPORT == TANOKAMI_LORA
    s_nextFlushAt = millis() + PENDING_FLUSH_INTERVAL_MS;
#endif
    if (s_lastSendResult == SEND_OK) {
      Serial.println(F("[send] ok"));
    } else if (s_lastSendResult == SEND_REJECTED) {
      Serial.println(F("[send] rejected by server"));
    } else {
      if (!logged && pendingPush(payload)) {
        Serial.printf("[send] failed -> queued (pending=%u)\n", (unsigned)s_pendingCount);
      }
    }
    s_sequence++;
    // 再起動時は最後に保存した sequence から再開する。boot_id は起動ごとに生成する。
    if ((s_sequence % SEQ_PERSIST_EVERY) == 0) {
      s_prefs.putUInt("seq", s_sequence);
    }
  }

  // 未確認の履歴を再送。予備キューの障害で履歴を止めない。
  if ((int32_t)(now - s_nextFlushAt) >= 0 &&
      (s_pendingCount > 0 || (s_logReady && s_ack < s_log.newest()))) {
#if TANOKAMI_TRANSPORT == TANOKAMI_WIFI
    s_nextFlushAt = now + PENDING_FLUSH_INTERVAL_MS;
#endif
    if (s_logReady && s_ack < s_log.newest()) flushMeasurementLog();
    else if (s_pendingCount) flushPending();
#if TANOKAMI_TRANSPORT == TANOKAMI_LORA
    s_nextFlushAt = millis() + PENDING_FLUSH_INTERVAL_MS;
#endif
  }
  persistIfDirty();
#ifdef TANOKAMI_WIFI_OTA
  WifiOta::poll();
#endif
  delay(10);                                // WDT と Wi-Fi スタックへ譲る
}

// ============================================================
// Modbus RTU マスタ（FC03 固定）
// ============================================================
uint16_t modbusCrc16(const uint8_t *buf, size_t len) {
  uint16_t crc = 0xFFFF;
  for (size_t i = 0; i < len; i++) {
    crc ^= (uint16_t)buf[i];
    for (uint8_t bit = 0; bit < 8; bit++) {
      if (crc & 0x0001) {
        crc = (crc >> 1) ^ 0xA001;
      } else {
        crc >>= 1;
      }
    }
  }
  return crc;
}

void rs485SetTransmit(bool transmit) {
  // MAX3485: DE=HIGH で送信、RE=LOW で受信。DE と RE を結線した基板は同じピン番号。
  digitalWrite(RS485_DE_PIN, transmit ? HIGH : LOW);
#if !RS485_DE_RE_SHARED
  digitalWrite(RS485_RE_PIN, transmit ? HIGH : LOW);
#endif
}

// 戻り値: 応答が正しく取れたら true。errors にはエラービットを積む。
bool modbusReadHoldingRegisters(uint8_t slave, uint16_t startReg, uint16_t count,
                                       uint16_t *out, uint8_t *errorBits) {
  if (count == 0 || count > MODBUS_REG_COUNT) {  // 呼び出し側のバッファ長を超えない
    *errorBits = ERR_CRC;
    return false;
  }
  uint8_t request[MODBUS_REQ_LEN];
  request[0] = slave;
  request[1] = MODBUS_FC_READ_HOLDING;
  request[2] = (uint8_t)(startReg >> 8);
  request[3] = (uint8_t)(startReg & 0xFF);
  request[4] = (uint8_t)(count >> 8);
  request[5] = (uint8_t)(count & 0xFF);
  const uint16_t crc = modbusCrc16(request, 6);
  request[6] = (uint8_t)(crc & 0xFF);          // CRC は下位バイト先
  request[7] = (uint8_t)(crc >> 8);

  while (Serial1.available() > 0) {            // 前回の残骸を捨てる
    Serial1.read();
  }

  rs485SetTransmit(true);
  Serial1.write(request, MODBUS_REQ_LEN);
  Serial1.flush();                             // TX FIFO が空になるまで待つ
  delayMicroseconds(MODBUS_TX_GUARD_US);       // 最終バイトのシフトアウト分
  rs485SetTransmit(false);                     // すぐ受信へ戻す

#if DEBUG_MODBUS
  Serial.print(F("[modbus] tx "));
  for (size_t i = 0; i < MODBUS_REQ_LEN; i++) Serial.printf("%02X ", request[i]);
  Serial.println();
#endif

  const uint8_t expectedDataBytes = (uint8_t)(count * 2);
  const size_t expected = MODBUS_RESP_OVERHEAD + expectedDataBytes;
  uint8_t response[MODBUS_RESP_OVERHEAD + MODBUS_REG_COUNT * 2];
  size_t received = 0;
  const uint32_t deadline = millis() + MODBUS_TIMEOUT_MS;

  while (received < expected) {
    if ((int32_t)(millis() - deadline) >= 0) {
      *errorBits = ERR_TIMEOUT;
      Serial.printf("[modbus] timeout (%u/%u bytes)\n", (unsigned)received, (unsigned)expected);
      return false;
    }
    if (Serial1.available() > 0) {
      response[received++] = (uint8_t)Serial1.read();
      // 例外応答（FC|0x80）や長さ違いは、待ち切らずに打ち切る
      if (received == 2 && (response[1] & 0x80)) {
        break;
      }
      if (received == 3 && response[2] != expectedDataBytes) {
        break;
      }
      continue;
    }
    delay(1);
  }

#if DEBUG_MODBUS
  Serial.print(F("[modbus] rx "));
  for (size_t i = 0; i < received; i++) Serial.printf("%02X ", response[i]);
  Serial.println();
#endif

  // フレーム検証: アドレス・ファンクション・データ長・CRC
  if (received < 3 || response[0] != slave || response[1] != MODBUS_FC_READ_HOLDING) {
    *errorBits = ERR_CRC;                      // 例外応答(0x83)もここに落とす
    Serial.printf("[modbus] bad header (recv=%u)\n", (unsigned)received);
    return false;
  }
  const uint8_t byteCount = response[2];
  if (byteCount != expectedDataBytes) {
    *errorBits = ERR_CRC;
    Serial.printf("[modbus] unexpected byteCount %u\n", (unsigned)byteCount);
    return false;
  }
  const size_t frameLen = MODBUS_RESP_OVERHEAD + byteCount;
  if (received < frameLen) {
    *errorBits = ERR_CRC;
    return false;
  }
  const uint16_t crcReceived = (uint16_t)response[frameLen - 2] |
                               ((uint16_t)response[frameLen - 1] << 8);
  const uint16_t crcCalculated = modbusCrc16(response, frameLen - 2);
  if (crcReceived != crcCalculated) {
    *errorBits = ERR_CRC;
    Serial.printf("[modbus] crc mismatch recv=%04X calc=%04X\n", crcReceived, crcCalculated);
    return false;
  }

  for (uint16_t i = 0; i < count; i++) {
    out[i] = ((uint16_t)response[3 + i * 2] << 8) | (uint16_t)response[4 + i * 2];
  }
  return true;
}

// ============================================================
// 換算（API_CONTRACT.md §3）
// ============================================================
float rawToInt16(uint16_t raw) {
  // 2の補数。0xFFDD = -35 → ÷10 = -3.5℃
  return (float)(int16_t)raw;
}

bool inRange(float value, float low, float high) {
  return value >= low && value <= high;
}

void applyCalibration(const uint16_t *regs, SensorReading *r) {
  // 0x0000 温度（符号付き16bit ÷10）, 0x0001 水分(÷10), 0x0002 EC(そのまま),
  // 0x0003 塩分(そのまま), 0x0004..0x0006 N/P/K(そのまま), 0x0007 pH(÷10)
  r->temperatureC = rawToInt16(regs[0]) / 10.0f;
  r->moisturePct = (float)regs[1] / 10.0f;
  r->ecUsCm = regs[2];
  r->saltRaw = regs[3];
  r->nitrogen = regs[4];
  r->phosphorus = regs[5];
  r->potassium = regs[6];
  r->ph = (float)regs[7] / 10.0f;

  // 測定範囲（API_CONTRACT.md §3）。外れても値は保持し、エラーで知らせる。
  if (!inRange(r->temperatureC, -40.0f, 80.0f) ||
      !inRange(r->moisturePct, 0.0f, 100.0f) ||
      !inRange((float)r->ecUsCm, 0.0f, 20000.0f) ||
      !inRange(r->ph, 3.0f, 9.0f) ||
      !inRange((float)r->nitrogen, 0.0f, 2000.0f) ||
      !inRange((float)r->phosphorus, 0.0f, 2000.0f) ||
      !inRange((float)r->potassium, 0.0f, 2000.0f) ||
      !inRange((float)r->saltRaw, 0.0f, 20000.0f)) {
    r->errors |= ERR_RANGE;
  }
}

// ============================================================
// センサー読取（通信リトライ付き）
// ============================================================
void readSensor(SensorReading *r) {
  memset(r, 0, sizeof(*r));
  r->commOk = false;
  r->errors = 0;

  uint8_t errorBits = 0;
  bool ok = false;
  for (uint8_t attempt = 1; attempt <= 2 && !ok; attempt++) {
    errorBits = 0;
    ok = modbusReadHoldingRegisters(activeSoilAddress(), MODBUS_START_REG, MODBUS_REG_COUNT,
                                    r->raw, &errorBits);
    if (!ok && attempt < 2) {
      Serial.printf("[modbus] retry %u (err=%u)\n", (unsigned)attempt, (unsigned)errorBits);
      delay(MODBUS_INTER_FRAME_MS);
    }
  }

  if (!ok) {
    r->commOk = false;
    r->errors |= errorBits ? errorBits : ERR_TIMEOUT;
    return;
  }

  r->commOk = true;
  applyCalibration(r->raw, r);
}

// ============================================================
// JSON 生成（API_CONTRACT.md §4.1）
// ============================================================
void appendKey(String &json, const char *key) {
  json += ",\"";
  json += key;
  json += "\":";
}

void appendFloatOrNull(String &json, const char *key, float value, uint8_t decimals, bool present) {
  appendKey(json, key);
  if (!present) {
    json += "null";
    return;
  }
  json += String(value, static_cast<unsigned int>(decimals));
}

void appendIntOrNull(String &json, const char *key, long value, bool present) {
  appendKey(json, key);
  if (!present) {
    json += "null";
    return;
  }
  json += String(value);
}

// SHT3x-DIS sends a separate CRC-8 for each big-endian 16-bit sample.
bool shtWordOK(const uint8_t *word) {
  uint8_t crc = 0xff;
  for (unsigned int i = 0; i < 2; ++i) {
    crc ^= word[i];
    for (unsigned int bit = 0; bit < 8; ++bit) {
      crc = (crc & 0x80) ? (crc << 1) ^ 0x31 : crc << 1;
    }
  }
  return crc == word[2];
}

void readExtraSensors(SensorReading *r) {
  r->illuminance = r->airTemperature = r->relativeHumidity = NAN;
  if (!s_extraSensors) return;

  if (s_extraSensors & LIGHT) {
    Wire.beginTransmission(BH1750_ADDRESS);
    Wire.write(0x20); // one-time high-resolution mode, default MTreg
    if (Wire.endTransmission() == 0) {
      delay(180);
      if (Wire.requestFrom((uint8_t)BH1750_ADDRESS, (size_t)2) == 2) {
        const uint8_t high = Wire.read();
        r->illuminance = (high * 256 + Wire.read()) / 1.2f;
      }
    }
  }
  if (s_extraSensors & (AIR_TEMP | AIR_RH)) {
    Wire.beginTransmission(SHT3X_ADDRESS);
    Wire.write(0x24);
    Wire.write(0x00); // single shot, high repeatability, no clock stretching
    if (Wire.endTransmission() != 0) return;
    delay(16);
    if (Wire.requestFrom((uint8_t)SHT3X_ADDRESS, (size_t)6) != 6) return;
    uint8_t data[6];
    for (uint8_t &b : data) b = Wire.read();
    if (shtWordOK(data)) r->airTemperature = -45.0f + 175.0f * (data[0] * 256 + data[1]) / 65535.0f;
    if (shtWordOK(data + 3)) r->relativeHumidity = 100.0f * (data[3] * 256 + data[4]) / 65535.0f;
  }
}

void applySensorConfig(const String &header) {
  if (header.startsWith("v2|")) {
    bool changed = header != activeModelManifest();
    if (configureModels(header, s_extraSensors) && changed) {
      s_prefs.putString("models", header);
      s_prefs.putUChar("extra", s_extraSensors);
    } else if (changed) {
      Serial.println(F("[config] sensor setup could not be applied; check the board and pin assignments"));
    }
    return;
  }
  if (header != "v1" && !header.startsWith("v1,")) return;
  if (header.length() > 64) return;
  uint8_t mask = 0;
  int start = 3;
  while (start <= (int)header.length()) {
    int end = header.indexOf(',', start);
    if (end < 0) end = header.length();
    const String key = header.substring(start, end);
    if (key == "illuminance") mask |= LIGHT;
    else if (key == "air-temp") mask |= AIR_TEMP;
    else if (key == "air-rh") mask |= AIR_RH;
    else if (key == "no-soil") mask |= NO_SOIL;
    else return;
    start = end + 1;
  }
  if (activeModelManifest().length()) {
    uint8_t unused;
    configureModels("v2|0", unused);
    s_prefs.remove("models");
  }
  if (mask != s_extraSensors) {
    s_extraSensors = mask;
    s_prefs.putUChar("extra", mask);
  }
}

String buildReadingJson(const SensorReading *r) {
  String json;
  // 同じバッファに型番の設定版と追加項目を含める。
  json.reserve(PENDING_PAYLOAD_MAX);

  json += "{\"schema_version\":1";
  json += ",\"device_id\":\"";
  json += DEVICE_ID;
  json += "\",\"site_id\":\"";
  json += SITE_ID;
  json += "\",\"sensor_id\":\"";
  json += SENSOR_ID;
  json += "\",\"boot_id\":\"";
  json += s_bootId;
  json += '"';
  appendKey(json, "sequence");
  json += String((unsigned long)(s_sequence + 1));

  // timestamp は NTP 同期できている時だけ入れる（未同期はサーバ受信時刻に任せる）
  if (timeIsValid()) {
    appendKey(json, "timestamp");
    json += '"';
    json += formatIsoJst(time(nullptr));
    json += '"';
  }

  const bool present = r->commOk;
  appendFloatOrNull(json, "soil_temperature_c", r->temperatureC, 1, present);
  appendFloatOrNull(json, "soil_moisture_pct", r->moisturePct, 1, present);
  appendIntOrNull(json, "soil_ec_us_cm", (long)r->ecUsCm, present);
  appendFloatOrNull(json, "soil_ph", r->ph, 1, present);
  appendIntOrNull(json, "nitrogen_est_mg_kg", (long)r->nitrogen, present);
  appendIntOrNull(json, "phosphorus_est_mg_kg", (long)r->phosphorus, present);
  appendIntOrNull(json, "potassium_est_mg_kg", (long)r->potassium, present);
  appendIntOrNull(json, "salt_est_raw", (long)r->saltRaw, present);

  if (activeModelManifest().length() && activeModelManifest() != "v2|0") {
    appendKey(json, "model_config");
    json += '"'; json += activeModelManifest(); json += '"';
  }
  if (s_extraSensors || activeModelManifest().indexOf('|', 3) >= 0) {
    appendKey(json, "sensor_values");
    json += '{';
    bool firstValue = true;
    auto append = [&](uint8_t flag, const char *key, float value) {
      if (!(s_extraSensors & flag)) return;
      if (!firstValue) json += ',';
      firstValue = false;
      json += '"';
      json += key;
      json += "\":";
      json += isfinite(value) ? String(value, 2) : String("null");
    };
    append(LIGHT, "illuminance", r->illuminance);
    append(AIR_TEMP, "air-temp", r->airTemperature);
    append(AIR_RH, "air-rh", r->relativeHumidity);
    appendModelValues(json, firstValue);
    json += '}';
  }
  appendKey(json, "sensor_ok");
  json += ((s_extraSensors & NO_SOIL) ? s_lastSensingOk : r->commOk) ? "true" : "false";

#if TANOKAMI_TRANSPORT == TANOKAMI_WIFI
  appendKey(json, "wifi_rssi_dbm");
  json += String((long)WiFi.RSSI());
#endif
  appendKey(json, "firmware_version");
  json += '"';
  json += FIRMWARE_VERSION;
  json += '"';

  // 実際に動いている周期を申告する（API_CONTRACT.md §4.1・案C）。
  // サーバはこの値で通信停止を判定するため、設定と実態のずれを検出できる。
  appendKey(json, "interval_minutes");
  json += String((unsigned long)(SAMPLE_INTERVAL_MS / 60000UL));

  appendKey(json, "errors");
  json += '[';
  bool first = true;
  if (r->errors & ERR_CRC) {
    json += "\"CRC_ERROR\"";
    first = false;
  }
  if (r->errors & ERR_TIMEOUT) {
    if (!first) json += ',';
    json += "\"TIMEOUT\"";
    first = false;
  }
  if (r->errors & ERR_RANGE) {
    if (!first) json += ',';
    json += "\"OUT_OF_RANGE\"";
  }
  json += "]}";
  return json;
}

// ============================================================
// 送信
// ============================================================
#if TANOKAMI_TRANSPORT == TANOKAMI_WIFI
String buildServerUrl() {
  String url = strlen(SERVER_CA_PEM) > 0 ? "https://" : "http://";
  url += SERVER_HOST;
  url += ':';
  url += String((long)SERVER_PORT);
  url += API_PATH;
  return url;
}

int httpPostJson(const String &payload) {
  if (!wifiConnected()) {
    return -1;
  }
  const bool useTLS = strlen(SERVER_CA_PEM) > 0;
  if (s_deviceKey[0] && !useTLS) {
    Serial.println(F("[https] configure the receiver CA before using a device key"));
    return -1;
  }
  WiFiClient plain;
  WiFiClientSecure secure;
  if (useTLS) secure.setCACert(SERVER_CA_PEM);
  WiFiClient &client = useTLS ? static_cast<WiFiClient &>(secure) : plain;
  HTTPClient http;
  http.setFollowRedirects(HTTPC_DISABLE_FOLLOW_REDIRECTS);
  const String url = buildServerUrl();
  if (!http.begin(client, url)) {
    Serial.println(F("[http] begin failed"));
    return -1;
  }
  http.setTimeout(HTTP_TIMEOUT_MS);
  http.setReuse(false);
  http.addHeader("Content-Type", "application/json");
  if (s_deviceKey[0]) {
    http.addHeader("X-Api-Key", s_deviceKey);
  }

  const char *configHeaders[] = {"X-Tanokami-Sensor-Config", "X-Tanokami-Replay", "X-Tanokami-Pins", "X-Tanokami-Probe"};
  http.collectHeaders(configHeaders, 4);
  String preview;
  if (useTLS && s_deviceKey[0] && !legacyProbe) {
    http.addHeader(configHeaders[3], "1");
    http.addHeader("X-Tanokami-Probe-Limit", "16");
  }
#ifdef TANOKAMI_COMMON_WIFI
  if (!payload.startsWith("{\"readings\":") && !payload.startsWith("{\"schema_version\":2,"))
    http.addHeader(configHeaders[2],sensorPins.report(s_prefs));
#endif
  http.addHeader(configHeaders[0], legacyProbe ? "1" : "2");
  const int status = http.POST(payload);
  s_replaySupported = http.header("X-Tanokami-Replay") == "supported";
  if (status < 0) {
    Serial.printf("[http] transport error %d (%s)\n", status, http.errorToString(status).c_str());
  } else if (status >= 200 && status < 300) {
    const bool replay = payload.startsWith("{\"readings\":") || payload.startsWith("{\"schema_version\":2,");
    if (!replay) {
      const String header = http.header(configHeaders[0]);
      if (!legacyProbe && !header.length()) legacyProbe = 6;
      else if (legacyProbe) --legacyProbe;
      applySensorConfig(header);
      if (useTLS && s_deviceKey[0] && http.header(configHeaders[2]).length()==0)
        preview = http.header(configHeaders[3]);
#ifdef TANOKAMI_COMMON_WIFI
      sensorPins.stage(s_prefs,http.header(configHeaders[2]));
#endif
    }
    // Avoid buffering the per-record JSON response for an entire batch.
    if (replay) {
      if (http.header("X-Tanokami-Replay") != "stored") { http.end(); client.stop(); return -1; }
    }
    Serial.printf("[http] status=%d\n", status);
  } else {
    Serial.printf("[http] status=%d url=%s\n", status, url.c_str());
  }
  http.end();
  client.stop();
  // A trial reading never enters the history or the retry queue. Its delivery
  // must not change the result of the normal measurement that requested it.
  if (preview.length()) {
    const String result = previewReadings(preview);
    if (result.length() && http.begin(client, url)) {
      http.setFollowRedirects(HTTPC_DISABLE_FOLLOW_REDIRECTS);
      http.addHeader("Content-Type", "application/json");
      http.addHeader("X-Api-Key", s_deviceKey);
      http.addHeader("X-Tanokami-Probe", "result");
      http.POST(result);
      http.end();
      client.stop();
    }
  }
  return status;
}

SendResult sendWithRetry(const String &payload) {
  for (uint8_t attempt = 1; attempt <= HTTP_MAX_ATTEMPTS; attempt++) {
    const int status = httpPostJson(payload);
    if (status >= 200 && status < 300) {
      return SEND_OK;
    }
    if (status >= 300 && status < 500) {
      // 3xx/4xx（401 の API キー不一致・422 のスキーマ違反など）は再送しても通らない。
      // 即時の再試行を止める。保存済みの記録は履歴送信で扱う。
      Serial.printf("[http] not retryable status=%d\n", status);
      return SEND_REJECTED;
    }
    if (attempt < HTTP_MAX_ATTEMPTS) {
      const uint32_t backoff = (uint32_t)HTTP_RETRY_BASE_MS << (attempt - 1);  // 500, 1000
      Serial.printf("[http] retry %u/%u in %lums\n", (unsigned)attempt,
                    (unsigned)HTTP_MAX_ATTEMPTS, (unsigned long)backoff);
      delay(backoff);
    }
  }
  return SEND_RETRY;   // 5xx・タイムアウト・接続失敗
}
#else
SendResult sendLoRa(const String &payload) {
  if (!loraKeyReady || !radio.begin(LORA_REWRITE_RADIO_CONFIG)) return SEND_RETRY;
  if (!payload.length() || payload.length() > MessageLimit) {
    Serial.println(F("[lora] reading exceeds the radio message limit"));
    return SEND_REJECTED;
  }
  delay(esp_random() % 800);  // 複数子機の再送が同時刻に集中するのを抑える
  uint64_t exchange = (uint64_t(esp_random()) << 32) | esp_random();
  if (!exchange) exchange = 1;
  if (!radio.send(LORA_GATEWAY_ADDRESS, Kind::Reading, radio.address(), exchange,
                  loraKey, reinterpret_cast<const uint8_t *>(payload.c_str()), payload.length())) return SEND_RETRY;

  loraReply.reset();
  const uint32_t started = millis();
  while (millis() - started < ReplyTimeout) {
    Fragment part;
    if (!radio.receive(part)) { delay(3); continue; }
    if (part.address != radio.address() || part.exchange != exchange || part.kind == Kind::Reading
        || !radio.authentic(loraKey) || !loraReply.add(part, millis())) continue;
    if (part.kind == Kind::Rejected) return SEND_REJECTED;

    const uint8_t *body = loraReply.data();
    const size_t size = loraReply.size();
    if (size < 4 || !validConfigText(body + 4, size - 4)) continue;
    const uint32_t seconds = read32(body);
    if (seconds >= MinClock && seconds < MaxClock && llabs(int64_t(time(nullptr)) - seconds) > 5) {
      const timeval clock{static_cast<time_t>(seconds), 0};
      settimeofday(&clock, nullptr);
    }
    if (size > 4) {
      String config;
      if (config.concat(reinterpret_cast<const char *>(body + 4), size - 4)) applySensorConfig(config);
    }
    return SEND_OK;
  }
  return SEND_RETRY;
}

SendResult sendWithRetry(const String &payload) {
  // ACK が無ければ既存の待ち行列が同じ boot_id / sequence の本文を再送する。
  return sendLoRa(payload);
}
#endif

// ============================================================
// 未送信リングバッファ
// ============================================================
void printHistoryStatus() {
  Serial.printf("[history] version=%s ready=%u first=%lu last=%lu cursor=%lu damaged=%u legacy=%u free=%lu\n",
      FIRMWARE_VERSION, unsigned(s_logReady), (unsigned long)s_log.oldest(),
      (unsigned long)s_log.newest(), (unsigned long)s_ack, s_log.corruptSegments(),
      unsigned(s_pendingCount), s_logReady ? (unsigned long)(LittleFS.totalBytes()-LittleFS.usedBytes()) : 0UL);
}

bool openMeasurementLog() {
  // Format only a completely erased data partition. A mount error must never
  // erase an existing file system, calibration, pairing, or Wi-Fi settings.
  const esp_partition_t *part = esp_partition_find_first(
      ESP_PARTITION_TYPE_DATA, ESP_PARTITION_SUBTYPE_DATA_SPIFFS, "spiffs");
  if (!part || part->size < 0x160000) return false;
  if (!LittleFS.begin(false)) {
    uint8_t buf[512];
    for (size_t pos = 0; pos < part->size; pos += sizeof(buf)) {
      if (esp_partition_read(part, pos, buf, sizeof(buf)) != ESP_OK) return false;
      for (uint8_t b : buf) if (b != 0xff) return false;
      if (!(pos % 65536)) delay(1);
    }
    if (!LittleFS.format() || !LittleFS.begin(false)) return false;
  }
  if (!s_log.begin("/littlefs")) return false;
  s_ack = s_prefs.getUInt("logAck", 0);
  if (s_ack > s_log.newest()) checkpointLog(0);
  Serial.printf("[history] first=%lu last=%lu ack=%lu damaged=%u\n",
      (unsigned long)s_log.oldest(), (unsigned long)s_log.newest(),
      (unsigned long)s_ack, s_log.corruptSegments());
  return true;
}

void checkpointLog(uint32_t id) {
  // Cursor covers receipts and explicitly quarantined local-only records.
  // A lost checkpoint causes a duplicate, never deletion of the sample.
  s_ack = id;
  if (!s_prefs.putUInt("logAck", id)) Serial.println(F("[history] checkpoint failed"));
}

void flushMeasurementLog() {
#if TANOKAMI_TRANSPORT == TANOKAMI_WIFI
  if (!wifiConnected()) return;
  static bool single = false;
  const unsigned limit = single ? 1 : 12;
  String batch;
  if (!batch.reserve(8192)) return;
  batch = "{\"readings\":[";
#else
  const unsigned limit = 1;
  String batch;
#endif
  unsigned count = 0;
  uint32_t through = s_ack;
  while (count < limit) {
    uint32_t id = 0, uptime = 0;
    auto status = s_log.after(through, id, uptime, s_replayFrame);
    if (status == tanokami::MeasurementLog::Empty) break;
    if (status != tanokami::MeasurementLog::Found) {
      if (!count && status == tanokami::MeasurementLog::Damaged) {
        Serial.printf("[history] damaged id=%lu, skipped\n", (unsigned long)id);
        checkpointLog(id);
      } else Serial.println(F("[history] read error"));
      break;
    }
    String row(s_replayFrame);
    if (row.length() != strlen(s_replayFrame)) break;
    if (!row.startsWith(String("{\"schema_version\":1,\"device_id\":\"") + DEVICE_ID + "\"")) {
      // Never forward a different device's retained data with a new device key.
      if (!count) { Serial.println(F("[history] foreign device, local only")); checkpointLog(id); }
      break;
    }
    if (row.indexOf("\"timestamp\":") == -1) {
      const String boot = String("\"boot_id\":\"") + s_bootId + "\"";
      if (row.indexOf(boot) < 0) {
        // A power cycle before the first clock sync loses the absolute time.
        if (!count) { Serial.println(F("[history] no time anchor, local only")); checkpointLog(id); }
        break;
      }
      if (!timeIsValid()) break;
      const time_t at = time(nullptr) - (millis() - uptime) / 1000UL;
      String suffix = String(",\"timestamp\":\"") + formatIsoJst(at) + "\"}";
      if (!row.reserve(row.length() + suffix.length())) break;
      row.remove(row.length() - 1);
      row += suffix;
    }
    // v2 is a history-only insert, including over the existing LoRa bridge.
    row.setCharAt(strlen("{\"schema_version\":"), '2');
#if TANOKAMI_TRANSPORT == TANOKAMI_WIFI
    if (batch.length() + row.length() + 3 > 8192) break;
    if (count) batch += ',';
    batch += row;
#else
    if (row.length() > MessageLimit) {
      Serial.println(F("[history] exceeds LoRa limit, local only"));
      checkpointLog(id);
      return;
    }
    batch = row;
#endif
    through = id;
    ++count;
  }
  if (!count) return;
#if TANOKAMI_TRANSPORT == TANOKAMI_WIFI
  batch += "]}";
  const int code = httpPostJson(batch);
  if (code != 200) {
    if (code == 422 && s_replaySupported) {
      // Isolate a permanently invalid row. Keep the local copy, and let later
      // records through. Older receivers rejecting v2 must never advance us.
      if (count == 1) {
        Serial.printf("[history] rejected id=%lu, local only\n", (unsigned long)through);
        checkpointLog(through);
        single = false;
        return;
      }
      single = true;
    }
    Serial.printf("[history] retry later status=%d\n", code);
    return;
  }
  single = false;
#else
  const SendResult result = sendLoRa(batch);
  if (result == SEND_RETRY) return;
  if (result == SEND_REJECTED) {
    Serial.printf("[history] rejected id=%lu, local only\n", (unsigned long)through);
    checkpointLog(through);
    return;
  }
#endif
  checkpointLog(through);
  Serial.printf("[history] confirmed=%u through=%lu\n", count, (unsigned long)through);
}

bool pendingPush(const String &payload) {
  if (payload.length() >= PENDING_PAYLOAD_MAX) {
    Serial.println(F("[queue] payload too long, dropped"));
    return false;
  }
  if (s_pendingCount == PENDING_CAPACITY) {
    // 満杯なら最古を捨てて空きを作る（件数が増えないので NVS 側の並びはそのまま使える）
    s_pending[s_pendingHead].payload = String();
    s_pendingHead = (uint16_t)((s_pendingHead + 1) % PENDING_CAPACITY);
    s_pendingCount--;
    Serial.println(F("[queue] full: oldest dropped"));
  }
  const uint16_t slot = (uint16_t)((s_pendingHead + s_pendingCount) % PENDING_CAPACITY);
  s_pending[slot].payload = payload;
  if (s_pending[slot].payload.length() != payload.length()) return false;
  s_pendingCount++;
  s_pendingDirty = true;              // NVS へは loop 側でまとめて書く（フラッシュ消耗対策）
  return true;
}

void pendingPop() {
  if (s_pendingCount == 0) {
    return;
  }
  s_pending[s_pendingHead].payload = String();
  s_pendingHead = (uint16_t)((s_pendingHead + 1) % PENDING_CAPACITY);
  s_pendingCount--;
  s_pendingDirty = true;
}

const char *pendingPeek() {
  if (s_pendingCount == 0) {
    return nullptr;
  }
  return s_pending[s_pendingHead].payload.c_str();
}

// Store each frame separately; publish a bank only after every frame has been written.
bool pendingPersist() {
  uint8_t old = s_prefs.getUChar("qstate", 0);
  uint8_t bank = old && (old - 1) / 5 == 0 ? 1 : 0;
  uint8_t keep = 0;
  size_t bytes = 0;
  while (keep < PENDING_NVS_KEEP && keep < s_pendingCount) {
    const uint16_t slot = (s_pendingHead + s_pendingCount - keep - 1) % PENDING_CAPACITY;
    bytes += s_pending[slot].payload.length() + 1;
    if (bytes > PENDING_NVS_LIMIT) break;
    ++keep;
  }
  // The inactive bank may still hold large records from a previous save.
  for (uint8_t i = keep; i < PENDING_NVS_KEEP; ++i) {
    const char key[] = {'q', char('0' + bank), char('0' + i), 0};
    if (s_prefs.isKey(key) && !s_prefs.remove(key)) return false;
  }
  for (uint8_t i = 0; i < keep; ++i) {
    uint16_t slot = (s_pendingHead + s_pendingCount - keep + i) % PENDING_CAPACITY;
    const String &payload = s_pending[slot].payload;
    char key[] = {'q', char('0' + bank), char('0' + i), 0};
    if (s_prefs.putBytes(key, payload.c_str(), payload.length() + 1) != payload.length() + 1) return false;
  }
  return s_prefs.putUChar("qstate", 1 + bank * 5 + keep) != 0;
}

void pendingRestore() {
  uint8_t state = s_prefs.getUChar("qstate", 0);
  if (state >= 1 && state <= 10) {
    char frame[PENDING_PAYLOAD_MAX];
    for (uint8_t i = 0; i < (state - 1) % 5; ++i) {
      char key[] = {'q', char('0' + (state - 1) / 5), char('0' + i), 0};
      size_t n = s_prefs.getBytesLength(key);
      if (n > 1 && n <= sizeof(frame) && s_prefs.getBytes(key, frame, n) == n && frame[n-1] == 0) pendingPush(String(frame));
    }
    s_pendingDirty = false;
    return;
  }
  // Migrate the previous firmware's newline-delimited queue on the next save.
  const String blob = s_prefs.getString("pending", "");
  if (blob.length() == 0) {
    return;
  }
  // NVS の並びは「新しい順」。古い順に詰め直すため、いったん配列へ入れて逆順に積む。
  String items[PENDING_NVS_KEEP];
  uint8_t itemCount = 0;
  int start = 0;
  while (start < (int)blob.length() && itemCount < PENDING_NVS_KEEP) {
    int end = blob.indexOf('\n', start);
    if (end < 0) {
      end = blob.length();
    }
    items[itemCount++] = blob.substring(start, end);
    start = end + 1;
  }
  for (int i = (int)itemCount - 1; i >= 0; i--) {   // 古い → 新しい の順で積む
    if (items[i].length() == 0 || items[i].length() >= PENDING_PAYLOAD_MAX) {
      continue;
    }
    pendingPush(items[i]);
  }
  Serial.printf("[queue] restored %u item(s) from NVS\n", (unsigned)s_pendingCount);
}

void flushPending() {
#if TANOKAMI_TRANSPORT == TANOKAMI_WIFI
  if (!wifiConnected()) {
    return;
  }
  const uint8_t limit = 5;
#else
  const uint8_t limit = 1;
#endif
  uint8_t processed = 0;
  while (s_pendingCount > 0 && processed < limit) {
    const char *payload = pendingPeek();
    if (payload == nullptr) {
      break;
    }
    String copy(payload);        // pop で消える前にコピー
    if (!copy.startsWith(String("{\"schema_version\":1,\"device_id\":\"") + DEVICE_ID + "\"") ||
        copy.indexOf("\"timestamp\":") < 0) {
      Serial.println(F("[queue] cannot attribute legacy sample or establish time"));
      pendingPop();
      ++processed;
      continue;
    }
    copy.setCharAt(strlen("{\"schema_version\":"), '2');
    s_lastSendResult = sendWithRetry(copy);
    if (s_lastSendResult == SEND_RETRY
#if TANOKAMI_TRANSPORT == TANOKAMI_WIFI
        || (s_lastSendResult == SEND_REJECTED && !s_replaySupported)
#endif
    ) {
      Serial.println(F("[queue] flush stopped (send failed)"));
      return;
    }
    pendingPop();
    processed++;
    if (s_lastSendResult == SEND_REJECTED) {
      Serial.println(F("[queue] head rejected by server -> dropped"));
    } else {
      Serial.printf("[queue] flushed 1 (pending=%u)\n", (unsigned)s_pendingCount);
    }
  }
}

// リングバッファの変更を NVS へ反映する（変わっていなければ何もしない）
void persistIfDirty() {
  if (!s_pendingDirty) {
    return;
  }
  static uint32_t nextAttempt = 0;
  if (int32_t(millis() - nextAttempt) < 0) return;
  nextAttempt = millis() + 30000;
  if (pendingPersist()) s_pendingDirty = false;
}

// ============================================================
// 時刻
// ============================================================
bool timeIsValid() {
  return (uint32_t)time(nullptr) > TIME_VALID_EPOCH;
}

// epoch(UTC) を JST の ISO8601 へ。タイムゾーンDBに依存しないよう手計算する。
String formatIsoJst(time_t epoch) {
  const time_t t = epoch + JST_OFFSET_SEC;
  const int64_t days = (int64_t)(t / 86400);
  const int32_t secs = (int32_t)(t % 86400);

  // Howard Hinnant の civil_from_days
  const int64_t z = days + 719468;
  const int64_t era = (z >= 0 ? z : z - 146096) / 146097;
  const uint32_t doe = (uint32_t)(z - era * 146097);
  const uint32_t yoe = (doe - doe / 1460 + doe / 36524 - doe / 146096) / 365;
  const int64_t year = (int64_t)yoe + era * 400;
  const uint32_t doy = doe - (365 * yoe + yoe / 4 - yoe / 100);
  const uint32_t mp = (5 * doy + 2) / 153;
  const uint32_t day = doy - (153 * mp + 2) / 5 + 1;
  const uint32_t month = (mp < 10) ? mp + 3 : mp - 9;
  const int64_t y = (month <= 2) ? year + 1 : year;

  char buf[32];
  snprintf(buf, sizeof(buf), "%04d-%02u-%02uT%02u:%02u:%02u+09:00",
           (int)y, (unsigned)month, (unsigned)day,
           (unsigned)(secs / 3600), (unsigned)((secs / 60) % 60), (unsigned)(secs % 60));
  return String(buf);
}

// ============================================================
// Wi-Fi
// ============================================================
#if TANOKAMI_TRANSPORT == TANOKAMI_WIFI
bool wifiConnected() {
  return WiFi.status() == WL_CONNECTED;
}

void maintainWifi() {
  if (wifiConnected()) {
    return;
  }
  const uint32_t now = millis();
  if ((int32_t)(now - s_nextWifiRetryAt) < 0) {
    return;
  }
  s_nextWifiRetryAt = now + WIFI_RETRY_INTERVAL_MS;
  Serial.println(F("[wifi] connecting..."));
  WiFi.disconnect();
  WiFi.begin(s_wifiSsid, s_wifiPassword);
  const uint32_t deadline = millis() + WIFI_CONNECT_TIMEOUT_MS;
  while (!wifiConnected() && (int32_t)(millis() - deadline) < 0) {
    delay(100);
    updateLed();                        // 待っている間も LED を動かす
  }
  if (wifiConnected()) {
    Serial.printf("[wifi] connected, ip=%s rssi=%d\n",
                  WiFi.localIP().toString().c_str(), WiFi.RSSI());
  } else {
    Serial.println(F("[wifi] connect timeout"));
  }
}
#endif

// ============================================================
// LED（非ブロッキング）
//   0=正常: 5秒ごとに短く1回 / 1=初回・通信待ち: ゆっくり点滅 / 2=センサー異常: 短く3回
// ============================================================
void setLedMode(uint8_t mode) {
  if (LED_PIN < 0) return;
  if (s_ledMode != mode) {
    s_ledMode = mode;
    digitalWrite(LED_PIN, LED_ON_LEVEL == HIGH ? LOW : HIGH);  // 切替時に消灯
  }
}

void updateLed() {
  if (LED_PIN < 0) return;
  uint8_t mode;
  if (!s_hasSample) {
    mode = 1;                     // 起動直後は「待ち」扱い（センサー異常の誤表示を避ける）
  } else if (!s_lastSensingOk) {
    mode = 2;
  } else if (s_lastSendResult != SEND_OK
#if TANOKAMI_TRANSPORT == TANOKAMI_WIFI
             || !wifiConnected()
#endif
  ) {
    mode = 1;
  } else {
    mode = 0;
  }
  setLedMode(mode);

  const uint32_t now = millis();
  bool on = false;
  if (s_ledMode == 0) {
    on = (now % 5000UL) < 60UL;
  } else if (s_ledMode == 1) {
    on = (now % 2000UL) < 1000UL;
  } else {
    const uint32_t phase = now % 3000UL;
    on = (phase < 120UL) || (phase >= 400UL && phase < 520UL) || (phase >= 800UL && phase < 920UL);
  }
  digitalWrite(LED_PIN, on ? LED_ON_LEVEL : (LED_ON_LEVEL == HIGH ? LOW : HIGH));
}

// ============================================================
// boot_id（再起動ごとに変わる短い識別子）
// ============================================================
String makeBootId() {
  char buf[20];
  snprintf(buf, sizeof(buf), "b-%08x%08x", (unsigned)esp_random(), (unsigned)esp_random());
  return String(buf);
}
