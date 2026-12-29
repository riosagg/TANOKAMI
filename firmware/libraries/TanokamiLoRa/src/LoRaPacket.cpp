#include "LoRaPacket.h"

#include <mbedtls/md.h>
#include <string.h>

namespace tanokami_lora {
namespace {
constexpr size_t MaxParts = (MessageLimit + ChunkSize - 1) / ChunkSize;

bool validFragment(const Fragment &part) {
  if (!validAddress(part.address) || !part.exchange || !part.count || part.count > MaxParts
      || part.part >= part.count || part.size > ChunkSize
      || size_t(part.part) * ChunkSize + part.size > MessageLimit) return false;
  if (part.kind == Kind::Rejected) return part.count == 1 && part.size == 0;
  if (part.kind != Kind::Reading && part.kind != Kind::Accepted) return false;
  return part.size && part.data && (part.part + 1 == part.count || part.size == ChunkSize);
}

bool sign(const Key &key, const uint8_t *data, size_t size, uint8_t *tag) {
  const mbedtls_md_info_t *sha256 = mbedtls_md_info_from_type(MBEDTLS_MD_SHA256);
  uint8_t digest[32];
  if (!sha256 || mbedtls_md_hmac(sha256, key.bytes, KeySize, data, size, digest) != 0) return false;
  memcpy(tag, digest, TagSize);
  return true;
}

int hexDigit(char value) {
  if (value >= '0' && value <= '9') return value - '0';
  if (value >= 'a' && value <= 'f') return value - 'a' + 10;
  if (value >= 'A' && value <= 'F') return value - 'A' + 10;
  return -1;
}

bool alnumLower(char value) {
  return (value >= 'a' && value <= 'z') || (value >= '0' && value <= '9');
}
}  // namespace

bool parseKey(const char *hex, Key &key) {
  if (strlen(hex) != 2 * KeySize) return false;
  Key parsed{};
  uint8_t any = 0;
  for (size_t i = 0; i < KeySize; ++i) {
    const int high = hexDigit(hex[2 * i]), low = hexDigit(hex[2 * i + 1]);
    if (high < 0 || low < 0) return false;
    parsed.bytes[i] = uint8_t((high << 4) | low);
    any |= parsed.bytes[i];
  }
  if (!any) return false;
  key = parsed;
  return true;
}

bool validDeviceId(const char *id) {
  const size_t size = strlen(id);
  if (size < 2 || size > 63 || !alnumLower(id[0])) return false;
  for (size_t i = 1; i < size; ++i) {
    if (!alnumLower(id[i]) && id[i] != '-') return false;
  }
  return true;
}

bool validConfigText(const uint8_t *data, size_t size) {
  if (!size) return true;
  if (size < 4 || size > ConfigLimit || memcmp(data, "v2|", 3) != 0) return false;
  for (size_t i = 3; i < size; ++i) {
    const char c = char(data[i]);
    if (!alnumLower(c) && c != '.' && c != '+' && c != '-' && c != ',' && c != '|' && c != '@')
      return false;
  }
  return true;
}

void write32(uint8_t *bytes, uint32_t value) {
  for (int i = 3; i >= 0; --i) { bytes[i] = uint8_t(value); value >>= 8; }
}

size_t encode(const Fragment &fragment, const Key &key, uint8_t *encoded) {
  if (!validFragment(fragment)) return 0;
  uint8_t raw[HeaderSize + ChunkSize + TagSize];
  raw[0] = uint8_t(fragment.kind);
  raw[1] = uint8_t(fragment.address >> 8);
  raw[2] = uint8_t(fragment.address);
  write32(raw + 3, uint32_t(fragment.exchange >> 32));
  write32(raw + 7, uint32_t(fragment.exchange));
  raw[11] = fragment.part;
  raw[12] = fragment.count;
  if (fragment.size) memcpy(raw + HeaderSize, fragment.data, fragment.size);
  const size_t signedSize = HeaderSize + fragment.size;
  if (!sign(key, raw, signedSize, raw + signedSize)) return 0;

  // A frame is shorter than 254 bytes, so only zero bytes end a block.
  size_t codePosition = 0, used = 1;
  uint8_t code = 1;
  for (size_t i = 0; i < signedSize + TagSize; ++i) {
    if (raw[i] == 0) {
      encoded[codePosition] = code;
      codePosition = used++;
      code = 1;
    } else {
      encoded[used++] = raw[i];
      ++code;
    }
  }
  encoded[codePosition] = code;
  return used;
}

bool Packet::push(uint8_t byte, Fragment &fragment) {
  if (byte) {
    if (used_ == sizeof(encoded_)) overflow_ = true;
    else if (!overflow_) encoded_[used_++] = byte;
    return false;
  }

  const size_t length = overflow_ ? 0 : used_;
  reset();
  size_t read = 0, written = 0;
  while (read < length) {
    const size_t run = encoded_[read++] - 1;
    if (run > length - read) return false;
    memcpy(decoded_ + written, encoded_ + read, run);
    written += run;
    read += run;
    if (read < length) decoded_[written++] = 0;
  }
  if (written < HeaderSize + TagSize) return false;
  fragment = {Kind(decoded_[0]), uint16_t((decoded_[1] << 8) | decoded_[2]),
              (uint64_t(read32(decoded_ + 3)) << 32) | read32(decoded_ + 7),
              decoded_[11], decoded_[12], decoded_ + HeaderSize, written - HeaderSize - TagSize};
  if (!validFragment(fragment)) return false;
  decodedSize_ = written;
  return true;
}

bool Packet::authentic(const Key &key) const {
  if (!decodedSize_) return false;
  const size_t signedSize = decodedSize_ - TagSize;
  uint8_t tag[TagSize];
  if (!sign(key, decoded_, signedSize, tag)) return false;
  uint8_t difference = 0;
  for (size_t i = 0; i < TagSize; ++i) difference |= tag[i] ^ decoded_[signedSize + i];
  return difference == 0;
}

void Packet::reset() {
  used_ = decodedSize_ = 0;
  overflow_ = false;
}

bool Assembly::add(const Fragment &part, uint32_t now) {
  if (!validFragment(part)) return false;
  if (part.part == 0) {
    size_ = 0;
    address_ = part.address;
    exchange_ = part.exchange;
    kind_ = part.kind;
    count_ = part.count;
    next_ = 0;
    started_ = now;
  }
  if (part.address != address_ || part.exchange != exchange_ || part.kind != kind_
      || part.count != count_ || part.part != next_ || now - started_ >= AssemblyTimeout) return false;
  if (part.size) memcpy(data_ + size_, part.data, part.size);
  size_ += part.size;
  return ++next_ == count_;
}

void Assembly::reset() { size_ = next_ = count_ = 0; }

}  // namespace tanokami_lora
