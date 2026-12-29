#include "radio_usb.h"
#define setup runSetup
#define loop runLoop
#include "application.h"
#undef setup
#undef loop

static bool paired=false;
static bool announced=false;

void setup() {
  Serial.begin(115200);
  paired=loadRadio();
#ifndef RADIO_GATEWAY
  if (paired) radio.setNodeAddress(usbPair.address);
#endif
  if (paired) runSetup();
}

static void processRadioCommand(char *line) {
  if (!strcmp(line,"TANOKAMI_RADIO_HELLO") || (!paired && !strcmp(line,"TANOKAMI_BOARD_HELLO"))) {
    radioHello(); announced=true; return;
  }
#ifndef RADIO_GATEWAY
  if (paired) {
    if (!strcmp(line,"TANOKAMI_HISTORY_STATUS")) printHistoryStatus();
    if (!strcmp(line,"TANOKAMI_BOARD_HELLO"))
      Serial.printf("TANOKAMI_BOARD_READY %s %s %s\n",boardMac,usbPair.id,boardProfile);
    if (!strcmp(line,"TANOKAMI_UPDATE_INFO")) {
      const auto *app=esp_ota_get_running_partition();
      if (app) Serial.printf("TANOKAMI_UPDATE_READY %s %s %s %lu\n",usbPair.id,FIRMWARE_VERSION,boardMac,(unsigned long)app->address);
    }
    return;
  }
#endif
  const char prefix[]="TANOKAMI_RADIO_SET ";
  if (paired || !writable || !announced || strncmp(line,prefix,sizeof(prefix)-1)) return;
  announced=false;
  char *rest=line+sizeof(prefix)-1;
  char *role=strsep(&rest," "),*mac=strsep(&rest," "),*id=strsep(&rest," "),*key=strsep(&rest," ");
  if (!rest || !key || !id || !role || !mac) return;
  uint8_t address=2;
#ifndef RADIO_GATEWAY
  if (rest[0]>='3' && rest[0]<='9' && rest[1]==':') {
    address=rest[0]-'0';
    rest+=2;
  }
#endif
  if (strcmp(mac,boardMac) || strcmp(role,roleName) || strlen(id)!=20 ||
      strlen(key)!=64 || strlen(rest)>768) return;
  RadioRecord r{};
  r.address=address;
  strcpy(r.role,roleName); strcpy(r.id,id); strcpy(r.key,key); strcpy(r.models,rest);
  Preferences p;
  bool ok=validRadioRecord(r) && p.begin("soilnode",false) && !p.isKey("radioV1") &&
          p.putBytes("radioV1",&r,sizeof(r))==sizeof(r);
  p.end();
  mbedtls_platform_zeroize(&r,sizeof(r));
  if (ok) {
    writable=false;
    Serial.println("TANOKAMI_RADIO_SAVED");
    Serial.flush(); delay(200); ESP.restart();
  }
}

void loop() {
#ifdef RADIO_GATEWAY
  if (paired) {runLoop();return;}
#endif
  static char line[960];
  static size_t used=0;
  static bool overflow=false;
  for (size_t count=0; count<sizeof(line) && Serial.available(); ++count) {
    int c=Serial.read();
    if (c=='\n') {
      line[used]=0;
      if (!overflow) processRadioCommand(line);
      mbedtls_platform_zeroize(line,sizeof(line));
      used=0; overflow=false;
    } else if (c!='\r') {
      if (c<=0 || used+1>=sizeof(line)) overflow=true;
      else line[used++]=char(c);
    }
  }
  if (paired) runLoop();
  else delay(5);
}
