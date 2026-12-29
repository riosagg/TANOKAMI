// USB receiver for the E220-900T22S(JP). The PC confirms storage before the radio ACK.
#include <Arduino.h>
#include <TanokamiLoRa.h>
#include <stdlib.h>
#include <string.h>
#if __has_include("config_local.h")
#include "config_local.h"
#endif

using namespace tanokami_lora;

#ifndef LORA_GATEWAY_ADDRESS
#define LORA_GATEWAY_ADDRESS 1
#endif
#ifndef LORA_CHANNEL
#define LORA_CHANNEL 0
#endif
#ifndef LORA_REWRITE_RADIO_CONFIG
#define LORA_REWRITE_RADIO_CONFIG false
#endif
#ifndef TANOKAMI_LORA_PEERS
#define TANOKAMI_LORA_PEERS {2, "soil-node-01", ""}
#endif

#if defined(ARDUINO_XIAO_ESP32C3)
#if !defined(ARDUINO_USB_CDC_ON_BOOT) || !ARDUINO_USB_CDC_ON_BOOT
#error "Enable USB CDC On Boot on XIAO ESP32C3"
#endif
static HardwareSerial &radioUart = Serial1;
static const RadioPins pins{20, 21, 4, 5};
#elif defined(CONFIG_IDF_TARGET_ESP32S3)
static HardwareSerial &radioUart = Serial2;
static const RadioPins pins{16, 15, 10, 11};
#else
#error "The USB gateway supports XIAO ESP32C3 or ESP32-S3"
#endif
static_assert(LORA_GATEWAY_ADDRESS > 0 && LORA_GATEWAY_ADDRESS < 0xffff
              && LORA_CHANNEL >= 0 && LORA_CHANNEL <= MaxChannel, "Invalid gateway address or channel");

struct Peer {
  uint16_t address;
  const char *id;
  const char *keyHex;
  Key key{};
};
#ifdef RADIO_GATEWAY
// The receiver restores additional peers after authenticating the gateway.
static Peer peers[8] = {TANOKAMI_LORA_PEERS};
static char peerNames[7][21];
static bool addPeer(const char *line) {
  // TANOKAMI_PEER <address> <id> <key> <HMAC of preceding text>
  const char *payload=line+14;
  if (strlen(payload)!=152 || payload[0]<'3' || payload[0]>'9' ||
      payload[1]!=' ' || payload[22]!=' ' || payload[87]!=' ') return true;
  Key tag{};
  uint8_t expected[32];
  if (!parseKey(payload+88,tag) || mbedtls_md_hmac(mbedtls_md_info_from_type(MBEDTLS_MD_SHA256),
      (const uint8_t*)usbPair.key,64,(const uint8_t*)line,14+87,expected)) return true;
  uint8_t diff=0;
  for (size_t i=0;i<sizeof(expected);i++) diff|=expected[i]^tag.bytes[i];
  if (diff) return true;
  uint16_t addr=payload[0]-'0';
  char id[21]={},hex[65]={};
  memcpy(id,payload+2,20); memcpy(hex,payload+23,64);
  Key key{};
  bool ok=validDeviceId(id) && parseKey(hex,key);
  mbedtls_platform_zeroize(hex,sizeof(hex));
  if (!ok) return true;
  Peer &slot=peers[addr-2];
  for (const auto &p:peers) {
    if (!p.address) continue;
    if (&p==&slot) {
      if (strcmp(id,p.id) || memcmp(key.bytes,p.key.bytes,KeySize)) return true;
    } else if (!strcmp(id,p.id) || !memcmp(key.bytes,p.key.bytes,KeySize)) return true;
  }
  strcpy(peerNames[addr-3],id);
  slot={addr,peerNames[addr-3],nullptr,key};
  Serial.printf("TANOKAMI_PEER_OK %u %s\n",unsigned(addr),id);
  return true;
}
#else
static Peer peers[] = {TANOKAMI_LORA_PEERS};
#endif
static E220 radio(radioUart, pins, LORA_GATEWAY_ADDRESS, LORA_CHANNEL);
static Assembly readings[sizeof(peers)/sizeof(peers[0])];
static bool configured = false, radioReady = false;
static uint32_t nextSetupAt = 0;

static constexpr uint32_t PcReplyTimeout = 22000;
static constexpr char UploadPrefix[] = "DATA\t";
static constexpr char ReplyPrefix[] = "ACK\t";

static struct {
  const Peer *peer = nullptr;
  uint64_t exchange = 0;
  uint32_t started = 0;
} pending;

bool configurePeers();
const Peer *pairedPeer(uint16_t address);
void formatExchange(char *buffer, size_t size, uint16_t address, uint64_t exchange);
void readUsb();
void handleReply(const char *line);
void receiveReading();

void setup() {
  Serial.begin(115200);
  configured = configurePeers();
}

void loop() {
  if (!radioReady) {
#ifdef RADIO_GATEWAY
    readUsb();
#endif
    if (int32_t(millis() - nextSetupAt) >= 0) {
      radioReady = configured && radio.begin(LORA_REWRITE_RADIO_CONFIG);
      if (radioReady) Serial.println(F("# LoRa gateway ready"));
      else if (!configured) Serial.println(F("# Check paired device IDs, addresses and radio keys"));
      else Serial.println(F("# E220 setup failed; check power, pins and antenna"));
      nextSetupAt = millis() + 10000;
    }
    delay(10);
    return;
  }
  if (pending.peer && millis() - pending.started >= PcReplyTimeout) pending.peer = nullptr;
  readUsb();
  receiveReading();
  delay(2);
}

bool configurePeers() {
  for (size_t i = 0; i < sizeof(peers) / sizeof(peers[0]); ++i) {
    Peer &p = peers[i];
#ifdef RADIO_GATEWAY
    if (i && !p.address) continue;
#endif
    if (!validAddress(p.address) || p.address == LORA_GATEWAY_ADDRESS || !validDeviceId(p.id)
        || !parseKey(p.keyHex, p.key)) return false;
    for (size_t j = 0; j < i; ++j) {
      const Peer &other = peers[j];
      if (p.address == other.address || strcmp(p.id, other.id) == 0
          || memcmp(p.key.bytes, other.key.bytes, KeySize) == 0) return false;
    }
  }
  return true;
}

const Peer *pairedPeer(uint16_t address) {
  for (const Peer &p : peers) if (p.address && p.address == address) return &p;
  return nullptr;
}

void formatExchange(char *buffer, size_t size, uint16_t address, uint64_t exchange) {
  snprintf(buffer, size, "%04x\t%08lx%08lx\t", unsigned(address),
           static_cast<unsigned long>(exchange >> 32), static_cast<unsigned long>(uint32_t(exchange)));
}

void receiveReading() {
  Fragment part;
  while (radio.receive(part)) {
    if (pending.peer || part.kind != Kind::Reading || !Serial) continue;
    const Peer *peer = pairedPeer(part.address);
    if (!peer || !radio.authentic(peer->key)) continue;
    Assembly &reading=readings[peer-peers];
    if (!reading.add(part, millis())) continue;
    const uint8_t *payload = reading.data();
    const size_t size = reading.size();
    if (size < 2 || payload[0] != '{' || payload[size - 1] != '}') continue;
    bool singleLine = true;
    for (size_t i = 0; i < size; ++i) if (payload[i] < 0x20) singleLine = false;
    if (!singleLine) continue;

    char context[23];
    formatExchange(context, sizeof(context), part.address, part.exchange);
    Serial.print(UploadPrefix);
    Serial.print(context);
    Serial.print(peer->id);
    Serial.write('\t');
    Serial.write(payload, size);
    Serial.write('\n');
    pending = {peer, part.exchange, millis()};
  }
}

void readUsb() {
  static char line[ConfigLimit + 80];
  static size_t used = 0;
  static bool overflow = false;
  // Keep polling the radio even if the USB line is malformed or keeps arriving.
  for (size_t budget = sizeof(line); budget && Serial.available(); --budget) {
    const int byte = Serial.read();
    if (byte == '\n') {
      if (!overflow) {
        if (used && line[used - 1] == '\r') --used;
        line[used] = 0;
#ifdef RADIO_GATEWAY
        if (!gatewayCommand(line))
#endif
          handleReply(line);
      }
#ifdef RADIO_GATEWAY
      mbedtls_platform_zeroize(line,sizeof(line));
#endif
      used = 0;
      overflow = false;
    } else if (!overflow && byte > 0 && used + 1 < sizeof(line)) {
      line[used++] = char(byte);
    } else {
      overflow = true;
    }
  }
}

void handleReply(const char *line) {
  if (!pending.peer || strncmp(line, ReplyPrefix, sizeof(ReplyPrefix) - 1) != 0) return;
  line += sizeof(ReplyPrefix) - 1;
  char context[23];
  formatExchange(context, sizeof(context), pending.peer->address, pending.exchange);
  const size_t prefixLength = strlen(context);
  if (strncmp(line, context, prefixLength) != 0) return;
  line += prefixLength;

  const Peer &peer = *pending.peer;
  const uint64_t exchange = pending.exchange;
  bool sent;
  if (strcmp(line, "R") == 0) {
    sent = radio.send(peer.address, Kind::Rejected, peer.address, exchange, peer.key, nullptr, 0);
  } else {
    if (strncmp(line, "A\t", 2) != 0) return;
    const char *epoch = line + 2;
    if (*epoch < '0' || *epoch > '9') return;
    char *end = nullptr;
    const unsigned long seconds = strtoul(epoch, &end, 10);
    if (*end != '\t' || seconds < MinClock || seconds >= MaxClock) return;
    const char *config = end + 1;
    const size_t size = strlen(config);
    if (!validConfigText(reinterpret_cast<const uint8_t *>(config), size)) return;
    uint8_t reply[4 + ConfigLimit];
    write32(reply, uint32_t(seconds));
    memcpy(reply + 4, config, size);
    sent = radio.send(peer.address, Kind::Accepted, peer.address, exchange, peer.key, reply, 4 + size);
  }
  if (!sent) Serial.println(F("# LoRa reply could not be sent"));
  pending.peer = nullptr;
}
