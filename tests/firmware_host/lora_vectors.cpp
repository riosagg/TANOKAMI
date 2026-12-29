#include "LoRaPacket.h"

#include <assert.h>
#include <stdio.h>
#include <string.h>

using namespace tanokami_lora;

bool decode(Packet &packet, const uint8_t *bytes, size_t size, Fragment &fragment) {
  for (size_t i = 0; i < size; ++i) assert(!packet.push(bytes[i], fragment));
  return packet.push(0, fragment);
}

int main() {
  Key key{}, different{};
  assert(parseKey("000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f", key));
  assert(parseKey("ff0102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f", different));
  assert(!parseKey("", different));
  assert(validDeviceId("soil-node-01"));
  assert(!validDeviceId("SOIL-NODE-01"));

  Packet packet;
  Assembly reading;
  uint8_t message[MessageLimit];
  for (size_t i = 0; i < sizeof(message); ++i) message[i] = uint8_t((i * 7) % 251);
  const uint8_t count = (sizeof(message) + ChunkSize - 1) / ChunkSize;
  const uint64_t exchange = 0x0123456789abcdef;
  uint8_t encoded[EncodedLimit];
  Fragment stored{};
  for (uint8_t i = 0; i < count; ++i) {
    const size_t offset = size_t(i) * ChunkSize;
    const Fragment initial{Kind::Reading, 2, exchange, i, count, message + offset,
                          i + 1 == count ? sizeof(message) - offset : ChunkSize};
    const size_t size = encode(initial, key, encoded);
    assert(size + 5 <= 200 && size > 0);
    assert(decode(packet, encoded, size, stored));
    assert(packet.authentic(key) && !packet.authentic(different));
    assert(stored.address == 2 && stored.exchange == exchange && stored.part == i);
    assert(reading.add(stored, 100 + i * 500) == (i + 1 == count));
  }
  assert(reading.size() == sizeof(message) && memcmp(reading.data(), message, sizeof(message)) == 0);

  // A second, unrelated exchange and a missing piece cannot complete an assembly.
  const Fragment first{Kind::Reading, 2, exchange, 0, 2, message, ChunkSize};
  Fragment last{Kind::Reading, 2, exchange + 1, 1, 2, message, 12};
  assert(!reading.add(first, 0));
  assert(!reading.add(last, 1));
  last.exchange = exchange;
  assert(!reading.add(last, AssemblyTimeout));
  assert(!reading.add(first, 40000));
  assert(reading.add(last, 40001));

  const char config[] = "v2|8|sht3x,0@0123456789abcdef";
  uint8_t receipt[sizeof(config) + 3];
  write32(receipt, 1770000000);
  memcpy(receipt + 4, config, sizeof(config) - 1);
  const Fragment ack{Kind::Accepted, 2, exchange, 0, 1, receipt, sizeof(receipt)};
  const size_t size = encode(ack, key, encoded);
  assert(decode(packet, encoded, size, stored) && packet.authentic(key));
  assert(stored.kind == Kind::Accepted && read32(stored.data) == 1770000000);
  assert(validConfigText(stored.data + 4, stored.size - 4));
  encoded[size - 1] ^= encoded[size - 1] == 0x80 ? 1 : 0x80;
  assert(!decode(packet, encoded, size, stored) || !packet.authentic(key));

  // Excess UART bytes are discarded until the next delimiter, then parsing resumes.
  for (size_t i = 0; i <= EncodedLimit; ++i) assert(!packet.push(1, stored));
  assert(!packet.push(0, stored));
  const Fragment rejected{Kind::Rejected, 2, exchange, 0, 1, nullptr, 0};
  const size_t rejectedSize = encode(rejected, key, encoded);
  assert(decode(packet, encoded, rejectedSize, stored) && packet.authentic(key));
  assert(reading.add(stored, 40002) && stored.kind == Kind::Rejected && reading.size() == 0);
  puts("LoRa vectors passed: authentication, fragments, ACK and bounded resynchronization.");
}
