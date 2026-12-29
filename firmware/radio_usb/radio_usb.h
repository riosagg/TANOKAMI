#pragma once
#include <Arduino.h>
#include <Preferences.h>
#include <esp_mac.h>
#include <esp_ota_ops.h>
#include <mbedtls/md.h>
#include <mbedtls/platform_util.h>

// Only public binaries are distributed. One immutable per-board NVS record.
struct RadioRecord {
  char role[8], id[21], key[65], models[769];
  uint8_t address; // radioV1 ended just before this byte
};
static RadioRecord usbPair{};
static char boardMac[18], boardProfile[16];
static bool writable = false;
static constexpr char roleName[] =
#ifdef RADIO_GATEWAY
  "gateway";
#else
  "child";
#endif

static bool validRadioRecord(const RadioRecord &r) {
  return r.address>=2 && r.address<=9 && !r.role[7] && !strcmp(r.role,roleName) &&
         !r.id[20] && !strncmp(r.id,"soil-node-",10) &&
         strspn(r.id+10,"0123456789abcdef")==10 &&
         !r.key[64] && strspn(r.key,"0123456789abcdef")==64 &&
         !r.models[768] && !strncmp(r.models,"v2|",3);
}
static bool loadRadio() {
  uint8_t mac[6];
  if (esp_efuse_mac_get_default(mac)!=ESP_OK) return false;
  snprintf(boardMac,sizeof(boardMac),"%02x:%02x:%02x:%02x:%02x:%02x",
           mac[0],mac[1],mac[2],mac[3],mac[4],mac[5]);
  snprintf(boardProfile,sizeof(boardProfile),"%s-usb-%u",
#ifdef CONFIG_IDF_TARGET_ESP32C3
           "C3",
#else
           "S3",
#endif
           unsigned(ESP.getFlashChipSize()/1048576));
  Preferences p;
  if (!p.begin("soilnode",false)) return false;
  bool ok = false;
  if (!p.isKey("radioV1")) {
    writable=!p.isKey("usbC3v2") && !p.isKey("usbWifi1") && !p.isKey("setupId") &&
             !p.isKey("seq") && !p.isKey("models");
  } else {
    const size_t n=p.getBytesLength("radioV1");
    usbPair.address=2;
    ok=(n==offsetof(RadioRecord,address) || n==sizeof(usbPair)) &&
       p.getBytes("radioV1",&usbPair,n)==n && validRadioRecord(usbPair);
    if (!ok) mbedtls_platform_zeroize(&usbPair,sizeof(usbPair));
  }
  p.end();
  return ok;
}

static void radioHello() {
  if (usbPair.id[0] || writable)
    Serial.printf("TANOKAMI_RADIO_READY %s %s %s %s 0.9.1\n",roleName,boardMac,
                  usbPair.id[0]?usbPair.id:"new",boardProfile);
}
#ifdef RADIO_GATEWAY
static bool addPeer(const char *line);
static bool gatewayCommand(const char *line) {
  if (!strncmp(line,"TANOKAMI_PEER ",14)) return addPeer(line);
  if (!strcmp(line,"TANOKAMI_RADIO_HELLO") || !strcmp(line,"TANOKAMI_BOARD_HELLO")) {radioHello();return true;}
  const char prefix[]="TANOKAMI_BRIDGE ";
  if (strncmp(line,prefix,sizeof(prefix)-1)) return false;
  const char *challenge=line+sizeof(prefix)-1;
  if (strlen(challenge)!=64 || strspn(challenge,"0123456789abcdef")!=64) return true;
  uint8_t proof[32];
  const auto *sha=mbedtls_md_info_from_type(MBEDTLS_MD_SHA256);
  if (sha && !mbedtls_md_hmac(sha,(const uint8_t*)usbPair.key,64,(const uint8_t*)line,strlen(line),proof)) {
    Serial.print("TANOKAMI_BRIDGE_OK ");
    for (uint8_t b:proof) Serial.printf("%02x",b);
    Serial.println();
  }
  return true;
}
#endif
