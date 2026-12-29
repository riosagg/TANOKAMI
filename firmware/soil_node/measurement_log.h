#pragma once

// LittleFS VFS (or a host directory for fault-injection tests). Only the active
// segment is appended to. The acknowledgement cursor never deletes a sample.
#include <stdint.h>
#include <stdio.h>
#include <string.h>
#include <errno.h>
#ifdef _WIN32
#include <io.h>
#else
#include <unistd.h>
#endif

namespace tanokami {
class MeasurementLog {
 public:
  static constexpr size_t MaxJson = 3799;
  static constexpr unsigned PerFile = 64;
  // At rollover one segment is reused. 45 complete segments still cover 10 days.
  static constexpr unsigned Slots = 46;
  static constexpr unsigned ByteLimit = 22 * 1024;
  static constexpr unsigned GuaranteedFrame = ByteLimit / PerFile;
  enum Result { Empty, Found, Damaged, IOError };

  bool begin(const char *base) {
    if (strlen(base) > 192) return false;
    strcpy(root, base);
    last = 0;
    damaged = 0;
    for (unsigned i = 0; i < Slots; ++i) {
      files[i] = {};
      char path[224];
      name(i, path);
      FILE *fp = fopen(path, "rb");
      if (!fp) {
        if (errno != ENOENT) return false;
        continue;
      }
      Segment &s = files[i];
      long end = 0;
      while (s.count < PerFile) {
        const size_t n = fread(frame, 1, Header, fp);
        if (n == 0 && feof(fp)) break;
        const uint32_t id = n == Header ? get32(frame) : 0;
        if (n == Header && frame[10] == 'T' && frame[11] != 1) {
          fclose(fp); // Never truncate a newer format on a firmware downgrade.
          return false;
        }
        if (n != Header || !id || slot(id) != i ||
            (!s.count ? (id - 1) % PerFile != 0 : id != s.first + s.count) ||
            !readBytes(fp)) {
          if (ferror(fp)) { fclose(fp); return false; }
          // Never continue appending behind an incomplete record.
          if (!s.sealed) ++damaged;
          s.sealed = true;
          break;
        }
        if (checksum(length()) != get32(frame + 12)) {
          // Keep scanning at record boundaries so one bad CRC does not
          // hide subsequent valid measurements. after() checks it again.
          if (!s.sealed) ++damaged;
          s.sealed = true;
        }
        if (!s.count) s.first = id;
        s.offsets[s.count++] = static_cast<uint16_t>(end);
        end += Header + length();
        if (end > ByteLimit) { fclose(fp); return false; }
        s.bytes = static_cast<uint16_t>(end);
        if (id > last) last = id;
      }
      if (fclose(fp)) return false;
    }
    return true;
  }

  uint32_t newest() const { return last; }
  uint32_t oldest() const {
    uint32_t first = 0;
    for (const auto &s : files) if (s.count && (!first || s.first < first)) first = s.first;
    return first;
  }
  unsigned corruptSegments() const { return damaged; }

  // A nonzero id is returned only after the entire frame was committed.
  uint32_t append(const char *json, uint32_t uptime) {
    size_t size = encode(json);
    if (!size || last > UINT32_MAX - PerFile) return 0;
    uint32_t id = last + 1;
    if (last) {
      const Segment &tail = files[slot(last)];
      if (tail.sealed || tail.count == PerFile || tail.bytes + Header + size > ByteLimit)
        id = tail.first + PerFile;
    }
    Segment &s = files[slot(id)];
    const bool fresh = (id - 1) % PerFile == 0;
    put32(frame, id);
    put32(frame + 4, uptime);
    frame[8] = uint8_t(size);
    frame[9] = uint8_t(size >> 8);
    frame[10] = 'T';
    frame[11] = 1;  // format + dictionary version
    put32(frame + 12, checksum(size));
    char path[224];
    name(slot(id), path);
    FILE *fp = fopen(path, fresh ? "wb" : "ab");
    if (!fp) return 0;
    bool ok = fwrite(frame, 1, Header + size, fp) == Header + size && fflush(fp) == 0;
#ifdef _WIN32
    if (ok) ok = _commit(_fileno(fp)) == 0;
#else
    if (ok) ok = fsync(fileno(fp)) == 0;
#endif
    if (fclose(fp) || !ok) return 0; // caller must remount/rescan before another append
    if (fresh) { s = {}; s.first = id; }
    s.offsets[s.count++] = s.bytes;
    s.bytes += static_cast<uint16_t>(Header + size);
    last = id;
    return id;
  }

  Result after(uint32_t cursor, uint32_t &id, uint32_t &uptime, char (&json)[MaxJson+1]) {
    const Segment *next = nullptr;
    for (const auto &s : files) {
      if (!s.count || s.first + s.count - 1 <= cursor) continue;
      if (!next || s.first < next->first) next = &s;
    }
    if (!next) return Empty;
    id = cursor < next->first ? next->first : cursor + 1;
    char path[224];
    name(slot(id), path);
    FILE *fp = fopen(path, "rb");
    if (!fp) return IOError;
    bool ok = fseek(fp, next->offsets[id-next->first], SEEK_SET) == 0 &&
              fread(frame, 1, Header, fp) == Header && get32(frame) == id &&
              readBytes(fp) && checksum(length()) == get32(frame+12);
    const bool error = ferror(fp);
    if (fclose(fp) || error) return IOError;
    if (!ok || !decode(json)) return Damaged;
    uptime = get32(frame+4);
    return Found;
  }

 private:
  struct Segment {
    uint32_t first;
    uint16_t offsets[PerFile], bytes;
    uint8_t count;
    bool sealed;
  };
  static constexpr unsigned Header = 16;
  Segment files[Slots]{};
  char root[193]{};
  uint8_t frame[Header + MaxJson + 1]{};
  uint32_t last = 0;
  unsigned damaged = 0;

  static unsigned slot(uint32_t id) { return ((id-1)/PerFile)%Slots; }
  void name(unsigned i, char *path) const { snprintf(path, 224, "%s/tnlog-%02u.bin", root, i); }
  static uint32_t get32(const uint8_t *p) {
    return uint32_t(p[0]) | uint32_t(p[1])<<8 | uint32_t(p[2])<<16 | uint32_t(p[3])<<24;
  }
  static void put32(uint8_t *p, uint32_t v) {
    for (unsigned i=0; i<4; ++i) p[i]=uint8_t(v>>(8*i));
  }
  size_t length() const { return size_t(frame[8]) | size_t(frame[9])<<8; }
  uint32_t checksum(size_t size) const {
    uint32_t c = ~uint32_t(0);
    for (size_t i=0; i<Header+size; ++i) {
      if (i>=12 && i<16) continue;
      c ^= frame[i];
      for (int k=0;k<8;++k) c=(c>>1)^((c&1) ? 0xedb88320u : 0u);
    }
    return ~c;
  }
  bool readBytes(FILE *fp) {
    const size_t n = length();
    return n>1 && n<=MaxJson+1 && frame[10]=='T' && frame[11]==1 &&
           fread(frame+Header,1,n,fp)==n;
  }

  // Lossless JSON key substitution. The original ids, model configuration,
  // nulls and quality information survive firmware/configuration changes.
  static const char *token(unsigned i) {
    static const char *const keys[] = {
      "{\"schema_version\":1", ",\"device_id\":", ",\"site_id\":", ",\"sensor_id\":",
      ",\"boot_id\":", ",\"sequence\":", ",\"timestamp\":", ",\"soil_temperature_c\":",
      ",\"soil_moisture_pct\":", ",\"soil_ec_us_cm\":", ",\"soil_ph\":",
      ",\"nitrogen_est_mg_kg\":", ",\"phosphorus_est_mg_kg\":", ",\"potassium_est_mg_kg\":",
      ",\"salt_est_raw\":", ",\"model_config\":", ",\"sensor_values\":", ",\"sensor_ok\":",
      ",\"wifi_rssi_dbm\":", ",\"firmware_version\":", ",\"interval_minutes\":", ",\"errors\":",
      "null", "true", "false"
    };
    return i<sizeof(keys)/sizeof(keys[0]) ? keys[i] : nullptr;
  }
  size_t encode(const char *json) {
    const size_t len = strlen(json);
    if (!len || len>MaxJson) return 0;
    uint8_t *dst=frame+Header;
    dst[0]=1;
    size_t n=1;
    for (const char *p=json; *p;) {
      if (uint8_t(*p)<32) { // literal frame, including whitespace/control bytes
        dst[0]=0;
        memcpy(dst+1,json,len);
        return len+1;
      }
      unsigned i=0;
      while (const char *key=token(i)) {
        if (*key==*p && strncmp(p,key,strlen(key))==0) break;
        ++i;
      }
      if (const char *key=token(i)) { dst[n++]=uint8_t(i+1); p+=strlen(key); }
      else dst[n++]=uint8_t(*p++);
    }
    return n;
  }
  bool decode(char *json) const {
    const uint8_t *src=frame+Header;
    if (*src>1) return false;
    size_t n=0;
    for (size_t i=1;i<length();++i) {
      if (*src && src[i]<32) {
        const char *key=token(src[i]-1);
        if (!key || n+strlen(key)>MaxJson) return false;
        memcpy(json+n,key,strlen(key));
        n+=strlen(key);
      } else {
        if (n>=MaxJson || !src[i]) return false;
        json[n++]=char(src[i]);
      }
    }
    json[n]=0;
    return true;
  }
};
} // namespace tanokami
