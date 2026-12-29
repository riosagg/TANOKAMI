#pragma once
// Included only in USB-provisioned Wi-Fi applications. No inbound port or user URL.
#include <esp_ota_ops.h>
#include <mbedtls/pk.h>
#include <mbedtls/sha256.h>
#include "ota_public_key.h"
#ifndef CONFIG_BOOTLOADER_APP_ROLLBACK_ENABLE
#error OTA requires ESP-IDF automatic rollback
#endif

// Arduino's default hook would confirm before our setup or first reading.
extern "C" bool verifyRollbackLater() { return true; }

namespace WifiOta {
static bool trial, sent, failed;
static uint32_t nextPoll;
#ifdef TANOKAMI_COMMON_WIFI
static const char family[] = "common";
static String profile() { return sensorPins.profile(); }
#else
static const char family[] = "legacy";
static String profile() {
#if CONFIG_IDF_TARGET_ESP32C3
  return "C3-usb-4";
#else
  return "S3-usb-4";
#endif
}
#endif

static bool layoutOK() {
  const auto *a=esp_ota_get_running_partition(), *b=esp_ota_get_next_update_partition(nullptr);
  return a && b && a->size==0x140000 && b->size==a->size &&
    ((a->address==0x10000 && b->address==0x150000) || (a->address==0x150000 && b->address==0x10000));
}
static void begin() {
  esp_ota_img_states_t state;
  trial=esp_ota_get_state_partition(esp_ota_get_running_partition(),&state)==ESP_OK &&
        state==ESP_OTA_IMG_PENDING_VERIFY;
}
static void guard() {
  if (trial && millis() >= 150000) {
    esp_ota_mark_app_invalid_rollback_and_reboot();
    ESP.restart();
  }
}
static void reading(bool durable) {
  if (!durable) return;
  if (trial) {
    if (esp_ota_mark_app_valid_cancel_rollback()!=ESP_OK) return;
    trial=false;
  }
  sent=true;
}
static bool saveReceiver() {
#if !defined(TANOKAMI_COMMON_WIFI) && !defined(TANOKAMI_OTA_PORTABLE)
  // One-time transition from the per-device Windows build. Leave usbWifi1 intact.
  if (strlen(SERVER_CA_PEM)>2048 || strlen(SERVER_HOST)>255 || strlen(DEVICE_ID)>64) return false;
  if (!s_prefs.putString("otaId",DEVICE_ID) || !s_prefs.putString("otaHost",SERVER_HOST) ||
      !s_prefs.putString("otaCA",SERVER_CA_PEM) || !s_prefs.putUInt("otaPort",SERVER_PORT)) return false;
  return s_prefs.getString("otaId","")==DEVICE_ID && s_prefs.getString("otaHost","")==SERVER_HOST &&
    s_prefs.getString("otaCA","")==SERVER_CA_PEM && s_prefs.getUInt("otaPort",0)==SERVER_PORT;
#else
  return true;
#endif
}
static bool verify(const uint8_t *digest, const String &signature) {
  uint8_t der[72];
  if (signature.length()<16 || signature.length()>144 || signature.length()%2) return false;
  for (size_t i=0;i<signature.length();i+=2) {
    const char *hex="0123456789abcdef";
    const char *a=strchr(hex,signature[i]), *b=strchr(hex,signature[i+1]);
    if (!a || !b) return false;
    der[i/2]=((a-hex)<<4)|(b-hex);
  }
  mbedtls_pk_context pk;
  mbedtls_pk_init(&pk);
  bool valid=mbedtls_pk_parse_public_key(&pk,(const uint8_t*)otaPublicKey,sizeof(otaPublicKey))==0 &&
    mbedtls_pk_verify(&pk,MBEDTLS_MD_SHA256,digest,32,der,signature.length()/2)==0;
  mbedtls_pk_free(&pk);
  return valid;
}
static bool install(HTTPClient &http) {
  const String target=http.header("X-Tanokami-Version");
  const String current=FIRMWARE_VERSION;
  const int size=http.getSize();
  // Each family updates only within its own release line; never reinstall or downgrade.
  if (!layoutOK() || size<1024 || size>0x140000 || target.length()<5 || target.length()>9 ||
      !target.startsWith(current.substring(0,4)) ||
      target.substring(4)!=String(target.substring(4).toInt()) ||
      target.substring(4).toInt()<=current.substring(4).toInt()) return false;
  const auto *slot=esp_ota_get_next_update_partition(nullptr);
  auto *stream=http.getStreamPtr();
  esp_ota_handle_t handle;
  if (!stream || esp_ota_begin(slot,OTA_WITH_SEQUENTIAL_WRITES,&handle)!=ESP_OK) return false;
  String prefix=String("TANOKAMI-OTA-1\n")+family+"\n"+profile()+"\n"+target+"\n";
  mbedtls_sha256_context ctx;
  mbedtls_sha256_init(&ctx);
  bool ok=mbedtls_sha256_starts(&ctx,0)==0 &&
          mbedtls_sha256_update(&ctx,(const uint8_t*)prefix.c_str(),prefix.length())==0;
  uint8_t buf[1024], digest[32];
  uint32_t start=millis(), last=start;
  int remaining=size;
  while (ok && remaining && millis()-start<100000 && millis()-last<10000) {
    int n=stream->read(buf,remaining>1024?1024:remaining);
    if (n<=0) { if (!stream->connected()) break; delay(5); continue; }
    last=millis();
    ok=mbedtls_sha256_update(&ctx,buf,n)==0 && esp_ota_write(handle,buf,n)==ESP_OK;
    remaining-=n;
  }
  ok=ok && !remaining && mbedtls_sha256_finish(&ctx,digest)==0 &&
     verify(digest,http.header("X-Tanokami-Signature"));
  mbedtls_sha256_free(&ctx);
  if (!ok) { esp_ota_abort(handle); return false; }
  return esp_ota_end(handle)==ESP_OK && saveReceiver() && esp_ota_set_boot_partition(slot)==ESP_OK;
}
static void poll() {
  if (!sent || trial || (int32_t)(millis()-nextPoll)<0 || !wifiConnected() ||
      !s_deviceKey[0] || !strlen(SERVER_CA_PEM)) return;
  nextPoll=millis()+60000;
  bool ready=layoutOK() && s_logReady && !s_log.corruptSegments() && !s_pendingCount &&
             s_ack==s_log.newest() && (int32_t)(s_nextSampleAt-millis())>120000;
  WiFiClientSecure secure;
  secure.setCACert(SERVER_CA_PEM);
  HTTPClient http;
  http.setFollowRedirects(HTTPC_DISABLE_FOLLOW_REDIRECTS);
  http.setReuse(false);
  http.setTimeout(10000);
  if (!http.begin(secure,String("https://")+SERVER_HOST+":"+String(SERVER_PORT)+"/api/v1/ota/poll")) return;
  const char *headers[]={"X-Tanokami-Version","X-Tanokami-Signature"};
  http.collectHeaders(headers,2);
  http.addHeader("X-Api-Key",s_deviceKey);
  http.addHeader("X-Tanokami-Device",DEVICE_ID);
  http.addHeader("X-Tanokami-Family",family);
  http.addHeader("X-Tanokami-Profile",profile());
  http.addHeader("X-Tanokami-Version",FIRMWARE_VERSION);
  http.addHeader("X-Tanokami-State",failed?"failed":ready?"ready":"waiting");
  const int status=http.POST("");
  if (status==204) failed=false;
  if (status==200 && ready && !failed) {
    if (install(http)) {
      http.end();
      ESP.restart();
    }
    failed=true;
    nextPoll=millis()+3000;
  }
  http.end();
}
}
