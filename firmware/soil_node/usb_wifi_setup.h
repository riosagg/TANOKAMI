#pragma once

#include <Arduino.h>
#include <Preferences.h>
#include <esp_ota_ops.h>
#include <esp_mac.h>
#include <mbedtls/base64.h>
#include <mbedtls/platform_util.h>

// USB setup uses a fixed, base64-encoded record of three NUL-terminated UTF-8 fields.
// The same field sizes are used in setup_esp32.ps1. Never echo incoming USB data.
struct UsbWifiSettings {
  char ssid[33];
  char password[65];
  char apiKey[257];

  bool valid() const {
    return ssid[0] && memchr(ssid, 0, sizeof(ssid)) &&
           memchr(password, 0, sizeof(password)) &&
           apiKey[0] && memchr(apiKey, 0, sizeof(apiKey)) &&
           !strpbrk(apiKey, "\r\n");
  }
};
static_assert(sizeof(UsbWifiSettings) == 355, "USB setup record size");

#ifdef TANOKAMI_COMMON_WIFI
#include <mbedtls/x509_crt.h>
// USB CDC and external USB-UART use separate builds to avoid UART0 pin conflicts.
// USB v2. One atomic NVS blob; failed enrollment cannot activate partial settings.
struct CommonRecord {
  UsbWifiSettings network;
  char id[21], host[256], port[6], ca[2049], models[769];

  bool valid() const {
    if (!network.valid() || id[20] || strncmp(id, "soil-node-", 10) ||
        strspn(id + 10, "0123456789abcdef") != 10 ||
        strlen(network.apiKey) != 64 || strspn(network.apiKey, "0123456789abcdef") != 64 ||
        !host[0] || host[255] || strspn(host, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789.-:[]") != strlen(host) ||
        !port[0] || port[5] || strspn(port, "0123456789") != strlen(port) ||
        atoi(port) < 1 || atoi(port) > 65535 || ca[2048] || models[768] ||
        strncmp(ca, "-----BEGIN CERTIFICATE-----", 27) || strncmp(models, "v2|", 3)) return false;
    mbedtls_x509_crt crt;
    mbedtls_x509_crt_init(&crt);
    bool ok = mbedtls_x509_crt_parse(&crt, (const unsigned char*)ca, strlen(ca)+1) == 0;
    mbedtls_x509_crt_free(&crt);
    return ok;
  }
};
static_assert(sizeof(CommonRecord) == 3456, "USB v2 record size");
#endif

class UsbWifiSetup {
 public:
#ifdef TANOKAMI_COMMON_WIFI
  CommonRecord record{};
  UsbWifiSettings& settings = record.network;

  void load(Preferences& prefs) {
    uint8_t raw[6];
    if (esp_efuse_mac_get_default(raw) != ESP_OK) return;
    snprintf(mac, sizeof(mac), "%02x:%02x:%02x:%02x:%02x:%02x",
             raw[0],raw[1],raw[2],raw[3],raw[4],raw[5]);
    if (!prefs.isKey(storageKey)) {
      available = !prefs.isKey("usbWifi1") && !prefs.isKey("setupId") &&
                  !prefs.isKey("models") && !prefs.isKey("seq");
      return;
    }
    if (prefs.getBytesLength(storageKey) == sizeof(record) &&
        prefs.getBytes(storageKey, &record, sizeof(record)) == sizeof(record) && record.valid()) {
      available = true;
    } else mbedtls_platform_zeroize(&record, sizeof(record));
  }
#else
  UsbWifiSettings settings{};

  void load(Preferences& prefs) {
    if (prefs.getBytesLength(storageKey) != sizeof(settings) ||
        prefs.getBytes(storageKey, &settings, sizeof(settings)) != sizeof(settings) ||
        !settings.valid()) {
      mbedtls_platform_zeroize(&settings, sizeof(settings));
    }
  }

#endif
  void poll(Preferences& prefs, const char* deviceId) {
    while (Serial.available() > 0) {
      const int byte = Serial.read();
      if (byte == '\n') {
        if (length < sizeof(line)) {
          line[length] = '\0';
          handleLine(prefs, deviceId);
        }
        mbedtls_platform_zeroize(line, sizeof(line));
        length = 0;
      } else if (byte >= 0 && byte != '\r' && length < sizeof(line)) {
        line[length++] = static_cast<char>(byte);
      }
    }
  }

 private:
#ifdef TANOKAMI_COMMON_WIFI
  static constexpr const char* storageKey = "usbC3v2";
  char mac[18]{};
  bool available = false;
  char line[64 + 4 * ((sizeof(CommonRecord) + 2) / 3)]{};
#else
  static constexpr const char* storageKey = "usbWifi1";
  char line[32 + 4 * ((sizeof(UsbWifiSettings) + 2) / 3)]{};
#endif
  size_t length = 0;
  bool awaitingSettings = false;

  void handleLine(Preferences& prefs, const char* deviceId) {
    // Read-only proof that the expected application booted with a valid
    // credential record. No Wi-Fi name, network address or key leaves NVS.
    if (strcmp(line, "TANOKAMI_UPDATE_INFO") == 0) {
      awaitingSettings = false;
      uint8_t addr[6];
      const auto* app = esp_ota_get_running_partition();
      if (!deviceId[0] || !settings.valid() || !app || esp_efuse_mac_get_default(addr) != ESP_OK) return;
      Serial.printf("TANOKAMI_UPDATE_READY %s %s %02x:%02x:%02x:%02x:%02x:%02x %lu\n",
                    deviceId, FIRMWARE_VERSION, addr[0], addr[1], addr[2], addr[3], addr[4], addr[5],
                    (unsigned long)app->address);
      return;
    }
    if (strcmp(line, "TANOKAMI_HISTORY_STATUS") == 0) {
      printHistoryStatus();
      return;
    }
#ifdef TANOKAMI_COMMON_WIFI
    if (!available) return;
    if (strcmp(line, "TANOKAMI_BOARD_HELLO") == 0) {
      awaitingSettings = true;
      Serial.printf("TANOKAMI_BOARD_READY %s %s %s\n", mac, deviceId[0] ? deviceId : "new", sensorPins.profile().c_str());
      return;
    }
    const String prefix = String("TANOKAMI_BOARD_SET ") + mac + " ";
    if (!awaitingSettings || strncmp(line, prefix.c_str(), prefix.length())) return;
    awaitingSettings = false;
    static CommonRecord incoming;
    size_t decoded = 0;
    uint8_t mask = 0;
    bool saved = mbedtls_base64_decode((unsigned char*)&incoming, sizeof(incoming), &decoded,
      (const unsigned char*)line + prefix.length(), length - prefix.length()) == 0 &&
      decoded == sizeof(incoming) && incoming.valid();
    // A retry can change Wi-Fi only, never the destination, key or initial models.
    if (saved && deviceId[0]) {
      saved = !strcmp(incoming.network.apiKey, settings.apiKey) &&
              !memcmp(incoming.id, record.id, sizeof(record.id)) &&
              !strcmp(incoming.host,record.host) && !strcmp(incoming.port,record.port) &&
              !strcmp(incoming.ca,record.ca) && !strcmp(incoming.models,record.models);
    } else if (saved) saved = configureModels(incoming.models, mask);
    saved = saved && prefs.putBytes(storageKey, &incoming, sizeof(incoming)) == sizeof(incoming);
    mbedtls_platform_zeroize(&incoming, sizeof(incoming));
#else
    if (strcmp(line, "TANOKAMI_WIFI_HELLO") == 0) {
      awaitingSettings = true;
      Serial.print(F("TANOKAMI_WIFI_READY "));
      Serial.println(deviceId);
      return;
    }
    constexpr char setPrefix[] = "TANOKAMI_WIFI_SET ";
    constexpr size_t prefixLength = sizeof(setPrefix) - 1;
    if (!awaitingSettings || strncmp(line, setPrefix, prefixLength) != 0) return;
    awaitingSettings = false;
    UsbWifiSettings incoming{};
    size_t decoded = 0;
    const bool saved = mbedtls_base64_decode(
      reinterpret_cast<unsigned char*>(&incoming), sizeof(incoming), &decoded,
      reinterpret_cast<const unsigned char*>(line + prefixLength), length - prefixLength
    ) == 0 && decoded == sizeof(incoming) && incoming.valid() &&
      prefs.putBytes(storageKey, &incoming, sizeof(incoming)) == sizeof(incoming);
    mbedtls_platform_zeroize(&incoming, sizeof(incoming));
#endif
    if (!saved) {
      Serial.println(F("TANOKAMI_WIFI_FAILED"));
      return;
    }
    Serial.println(F("TANOKAMI_WIFI_SAVED"));
    Serial.flush();
    delay(350);
    ESP.restart();
  }
};
