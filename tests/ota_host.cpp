// Host simulation for the actual firmware state machine. SDK operations are test doubles.
// TestOTACatalog independently verifies the real release signatures with Go crypto/ecdsa.
#include <algorithm>
#include <cassert>
#include <cstdint>
#include <cstring>
#include <iostream>
#include <string>
struct String:std::string {
  using std::string::string;
  String(std::string v):std::string(v){}
  String(long v):std::string(std::to_string(v)){}
  String substring(size_t i,size_t end=npos) const {return substr(i,end-i);}
  long toInt() const {return atol(c_str());}
  bool startsWith(const String& s) const {return find(s)==0;}
};
#define CONFIG_BOOTLOADER_APP_ROLLBACK_ENABLE 1
#define ESP_OK 0
#define ESP_OTA_IMG_PENDING_VERIFY 1
#define OTA_WITH_SEQUENTIAL_WRITES -1
#define TANOKAMI_COMMON_WIFI 1
#define FIRMWARE_VERSION "0.8.4"
#define SERVER_CA_PEM "fixture"
#define DEVICE_ID "soil-node-01"
#define SERVER_HOST "fixture.invalid"
#define SERVER_PORT 8443L
#define HTTPC_DISABLE_FOLLOW_REDIRECTS 0
#define MBEDTLS_MD_SHA256 1
struct Partition{int address,size;};
Partition a{0x10000,0x140000}, b{0x150000,0x140000};
int activated,aborted,confirmed,rollback,restarted,received,requests;
bool signatureOK=true,writeOK=true,endOK=true;
uint32_t clockMs=0;
uint32_t millis(){return clockMs;}
void delay(int ms){clockMs+=ms;}
using esp_ota_handle_t=int;
using esp_ota_img_states_t=int;
Partition* esp_ota_get_running_partition(){return &a;}
Partition* esp_ota_get_next_update_partition(void*){return &b;}
int esp_ota_get_state_partition(Partition*,int* state){*state=1;return 0;}
int esp_ota_mark_app_valid_cancel_rollback(){confirmed++;return 0;}
int esp_ota_mark_app_invalid_rollback_and_reboot(){rollback++;return 0;}
int esp_ota_begin(const Partition* p,int,int* handle){assert(p==&b);*handle=1;received=0;return 0;}
int esp_ota_write(int,const uint8_t*,int n){received+=n;return writeOK?0:1;}
void esp_ota_abort(int){aborted++;}
int esp_ota_end(int){return endOK?0:1;}
int esp_ota_set_boot_partition(const Partition* p){assert(p==&b);activated++;return 0;}
using mbedtls_pk_context=int;
using mbedtls_sha256_context=int;
void mbedtls_pk_init(int*){}
void mbedtls_pk_free(int*){}
int mbedtls_pk_parse_public_key(int*,const uint8_t*,size_t){return 0;}
int mbedtls_pk_verify(int*,int,const uint8_t*,size_t,const uint8_t*,size_t){return signatureOK?0:1;}
void mbedtls_sha256_init(int* ctx){*ctx=0;}
void mbedtls_sha256_free(int*){}
int mbedtls_sha256_starts(int*,int){return 0;}
int mbedtls_sha256_update(int* ctx,const uint8_t* p,size_t n){
 if(!(*ctx)++)assert(std::string((const char*)p,n)=="TANOKAMI-OTA-1\ncommon\nC3-usb-4\n0.8.5\n");
 return 0;
}
int mbedtls_sha256_finish(int*,uint8_t*){return 0;}
struct {void restart(){restarted++;}} ESP;
struct {String profile(){return "C3-usb-4";}} sensorPins;
struct {int corruptSegments(){return 0;}int newest(){return 2;}} s_log;
int s_ack=1,s_pendingCount=0;
uint32_t s_nextSampleAt=300000;
bool s_logReady=true;
const char* s_deviceKey="fixture";
bool wifiConnected(){return true;}
struct WiFiClientSecure{void setCACert(const char*){}};
struct HTTPClient{
 int size=2345,available=2345;
 String version="0.8.5";
 String header(String h){return h=="X-Tanokami-Version"?version:String(140,'a');}
 int getSize(){return size;}
 HTTPClient* getStreamPtr(){return this;}
 int read(uint8_t* buf,int n){n=std::min(n,available);memset(buf,42,n);available-=n;return n;}
 bool connected(){return available>0;}
 void setFollowRedirects(int){}
 void setReuse(bool){}
 void setTimeout(int){}
 bool begin(WiFiClientSecure&,String){return true;}
 void collectHeaders(const char**,int){}
 void addHeader(String,String){}
 int POST(String){requests++;return 200;}
 void end(){}
};
#include "wifi_ota.h"
int main(){
 using namespace WifiOta;
 assert(verifyRollbackLater());
 begin();reading(false);assert(trial&&!confirmed);
 clockMs=150001;guard();assert(rollback==1&&restarted==1);
 clockMs=0;begin();reading(true);assert(!trial&&confirmed==1);
 HTTPClient h;
 h.version="0.8.4";assert(!install(h));
 h.version="0.8.3";assert(!install(h));
 h.version="0.5.9";assert(!install(h));
 h.version="0.8.5";h.size=0x140001;assert(!install(h));
 h=HTTPClient{};h.available=129;assert(!install(h));
 h=HTTPClient{};signatureOK=false;assert(!install(h));signatureOK=true;
 h=HTTPClient{};writeOK=false;assert(!install(h));writeOK=true;
 h=HTTPClient{};endOK=false;assert(!install(h));endOK=true;
 assert(aborted==3&&!activated);
 poll();assert(requests==1&&!activated); // Unsynced measurements block even a 200 response.
 s_ack=2;clockMs=60000;poll();
 assert(activated==1&&received==2345&&restarted==2);
 std::swap(a,b);
 h=HTTPClient{};assert(install(h)&&activated==2);
 b.address=a.address;assert(!install(h)&&activated==2);
 std::cout<<"OTA device simulation OK\n";
}
