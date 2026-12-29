#pragma once

#include <stddef.h>
#include <stdint.h>

namespace tanokami_lora {

constexpr size_t ChunkSize = 160;
constexpr size_t MessageLimit = 3799;
constexpr size_t ConfigLimit = 768;
constexpr size_t KeySize = 32;
constexpr size_t TagSize = 16;
constexpr size_t HeaderSize = 13;
constexpr size_t EncodedLimit = HeaderSize + ChunkSize + TagSize + 1;
constexpr uint32_t ReplyTimeout = 30000;
constexpr uint32_t AssemblyTimeout = 25000;
constexpr uint32_t MinClock = 1577836800;  // 2020-01-01 UTC
constexpr uint32_t MaxClock = 4102444800;  // 2100-01-01 UTC
constexpr uint8_t MaxChannel = 14;         // BW125, 920.6 to 923.4 MHz

enum class Kind : uint8_t { Reading = 0x11, Accepted = 0x12, Rejected = 0x13 };

struct Key { uint8_t bytes[KeySize]; };

struct Fragment {
  Kind kind;
  uint16_t address;
  uint64_t exchange;
  uint8_t part, count;
  const uint8_t *data;
  size_t size;
};

bool parseKey(const char *hex, Key &key);
bool validDeviceId(const char *id);
bool validConfigText(const uint8_t *data, size_t size);
inline bool validAddress(uint16_t address) { return address != 0 && address != 0xffff; }
inline uint32_t read32(const uint8_t *bytes) {
  return (uint32_t(bytes[0]) << 24) | (uint32_t(bytes[1]) << 16)
      | (uint32_t(bytes[2]) << 8) | bytes[3];
}
void write32(uint8_t *bytes, uint32_t value);

// Frames use COBS between 0x00 delimiters. These functions work on the encoded body.
size_t encode(const Fragment &fragment, const Key &key, uint8_t *encoded);
class Packet {
 public:
  bool push(uint8_t byte, Fragment &fragment);
  bool authentic(const Key &key) const;
  void reset();

 private:
  uint8_t encoded_[EncodedLimit], decoded_[EncodedLimit - 1];
  size_t used_ = 0, decodedSize_ = 0;
  bool overflow_ = false;
};

class Assembly {
 public:
  bool add(const Fragment &fragment, uint32_t now);
  void reset();
  const uint8_t *data() const { return data_; }
  size_t size() const { return size_; }

 private:
  uint8_t data_[MessageLimit];
  size_t size_ = 0;
  uint16_t address_ = 0;
  uint64_t exchange_ = 0;
  Kind kind_ = Kind::Reading;
  uint8_t next_ = 0, count_ = 0;
  uint32_t started_ = 0;
};

}  // namespace tanokami_lora
