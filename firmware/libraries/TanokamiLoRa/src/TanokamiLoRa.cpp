#include "TanokamiLoRa.h"
#include <string.h>

namespace tanokami_lora {
namespace {
constexpr uint32_t ModemBaud = 9600;
constexpr uint32_t ModemTimeout = 3500;
// SF7/BW125 and the selected lower band leave time for a full packet and the modem's pause.
constexpr uint32_t PacketSpacing = 650;
static_assert(3 + 2 + EncodedLimit <= 200, "One fixed-mode UART write must fit the E220 limit");
}  // namespace

bool E220::ready(uint32_t timeout) {
  const uint32_t start = millis();
  do {
    if (digitalRead(pins_.aux) == HIGH) {
      delay(2);
      if (digitalRead(pins_.aux) == HIGH) return true;
    }
    delay(1);
  } while (millis() - start < timeout);
  return false;
}

bool E220::command(const uint8_t *request, size_t size, uint8_t reg, uint8_t count, uint8_t *reply) {
  while (serial_.available()) serial_.read();
  if (serial_.write(request, size) != size) return false;
  serial_.flush(true);
  uint8_t response[11];
  const size_t length = 3 + count;
  if (serial_.readBytes(response, length) != length || response[0] != 0xc1
      || response[1] != reg || response[2] != count || !ready(ModemTimeout)) return false;
  memcpy(reply, response + 3, count);
  return true;
}

bool E220::begin(bool forceRadioSettings) {
  if (started_) return true;
  if (!validAddress(address_) || channel_ > MaxChannel) return false;
  pinMode(pins_.mode, OUTPUT);
  digitalWrite(pins_.mode, HIGH);
  pinMode(pins_.aux, INPUT);
  if (!uartOpen_) {
    serial_.setRxBufferSize(512);
    serial_.setTimeout(550);
    serial_.begin(ModemBaud, SERIAL_8N1, pins_.rx, pins_.tx);
    uartOpen_ = true;
  }
  delay(120);
  uint8_t version;
  const uint8_t readVersion[] = {0xc1, 0x08, 1};
  if (!ready(ModemTimeout) || !command(readVersion, sizeof(readVersion), 8, 1, &version)
      || (version != 0x10 && version != 0x12 && version != 0x20)) return false;

  // At 9600 8N1, 0x68 selects SF7/BW125. Fixed destination, RSSI off, 200-byte packets.
  const uint8_t desired[] = {0xc0, 0, 8, uint8_t(address_ >> 8), uint8_t(address_),
                             0x68, 0x01, channel_, 0x43, 0, 0};
  uint8_t registers[8];
  const uint8_t readSettings[] = {0xc1, 0, 6};
  if (!command(readSettings, sizeof(readSettings), 0, 6, registers)) return false;
  if (forceRadioSettings || memcmp(registers, desired + 3, 6) != 0) {
    if (!command(desired, sizeof(desired), 0, 8, registers)
        || memcmp(registers, desired + 3, 6) != 0) return false;
  }
  digitalWrite(pins_.mode, LOW);
  delay(50);
  started_ = ready(ModemTimeout);
  packet_.reset();
  return started_;
}

bool E220::receive(Fragment &fragment) {
  while (serial_.available()) {
    const int byte = serial_.read();
    if (byte >= 0 && packet_.push(uint8_t(byte), fragment)) return true;
  }
  return false;
}

bool E220::send(uint16_t destination, Kind kind, uint16_t node, uint64_t exchange,
                const Key &key, const uint8_t *data, size_t size) {
  if (!started_ || !validAddress(destination) || size > MessageLimit) return false;
  const uint8_t count = size ? (size + ChunkSize - 1) / ChunkSize : 1;
  uint8_t packet[3 + 2 + EncodedLimit] = {uint8_t(destination >> 8), uint8_t(destination),
                                          channel_, 0};
  for (uint8_t i = 0; i < count; ++i) {
    const size_t offset = size_t(i) * ChunkSize, left = size - offset;
    const Fragment fragment{kind, node, exchange, i, count,
                            data ? data + offset : nullptr, left < ChunkSize ? left : ChunkSize};
    const size_t encoded = encode(fragment, key, packet + 4);
    if (!encoded || !ready(ModemTimeout)) return false;
    packet[4 + encoded] = 0;
    const uint32_t sentAt = millis();
    if (serial_.write(packet, encoded + 5) != encoded + 5) return false;
    serial_.flush(true);
    delay(12);  // Let the modem process the idle gap before checking AUX.
    if (!ready(ModemTimeout)) return false;
    const uint32_t elapsed = millis() - sentAt;
    if (elapsed < PacketSpacing) delay(PacketSpacing - elapsed);
  }
  return true;
}

}  // namespace tanokami_lora
