#pragma once

#include <Arduino.h>
#include "LoRaPacket.h"

namespace tanokami_lora {

struct RadioPins { int8_t rx, tx, mode, aux; };

// At both ends M0 and M1 are connected to the same mode output.
class E220 {
 public:
  E220(HardwareSerial &serial, RadioPins pins, uint16_t address, uint8_t channel)
      : serial_(serial), pins_(pins), address_(address), channel_(channel) {}

  uint16_t address() const { return address_; }
  void setNodeAddress(uint16_t node) { if (!started_ && validAddress(node)) address_ = node; }
  bool begin(bool forceRadioSettings = false);
  bool receive(Fragment &fragment);
  bool authentic(const Key &key) const { return packet_.authentic(key); }
  bool send(uint16_t destination, Kind kind, uint16_t node, uint64_t exchange,
            const Key &key, const uint8_t *data, size_t size);

 private:
  bool ready(uint32_t timeout);
  bool command(const uint8_t *request, size_t size, uint8_t reg, uint8_t count, uint8_t *reply);
  HardwareSerial &serial_;
  RadioPins pins_;
  uint16_t address_;
  uint8_t channel_;
  Packet packet_;
  bool uartOpen_ = false;
  bool started_ = false;
};

}  // namespace tanokami_lora
