#include "model_reader.h"
#include "model_catalog.h"
#include "model_signals.h"
#include "config.h"
#include <Wire.h>
#include <OneWire.h>
#include <SDI12.h>
#include <time.h>

namespace {
using signals::bounded;

struct Setup {
  const ModelDef *def = nullptr;
  uint8_t slot = 0;
  double param[2] = {};
  String token;
  float value[10] = {};
  signals::DayTotal day;
  uint32_t previousMs = 0, previousCount = 0, readyAt = 0;
  uint64_t totalPulses = 0;
  bool started = false, pending = false, signalAvailable = false;
};
Setup sensors[maxModelsPerDevice];
int count = 0;
String manifest;
SDI12 sdi;
bool sdiActive = false, counting = false;
volatile uint32_t pulseCount = 0;
void IRAM_ATTR countPulse() { ++pulseCount; }

bool usesSdi(Driver d) {
  return d == Driver::tension || d == Driver::soilOxygen || d == Driver::atmos ||
         d == Driver::ndvi || d == Driver::sap;
}

bool parseSetup(const String &token, Setup &s) {
  int pos = token.indexOf(',');
  if (pos < 1) return false;
  String id = token.substring(0, pos);
  for (const auto &def : modelDefs) if (id == def.id) { s.def = &def; break; }
  if (!s.def) return false;
  int separator = token.indexOf('@');
  if (separator >= 0) {
    if (token.length() - separator != 17) return false;
    for (unsigned i = separator + 1; i < token.length(); ++i) if (!isxdigit(token[i])) return false;
  }
  String tail = token.substring(pos + 1, separator < 0 ? token.length() : separator);
  const char *p = tail.c_str();
  if (*p < '0' || *p > '9') return false;
  s.slot = *p++ - '0';
  if (s.slot > s.def->slotMax) return false;
  for (int i = 0; i < s.def->params; ++i) {
    if (*p++ != ',') return false;
    char *end = nullptr;
    s.param[i] = strtod(p, &end);
    if (end == p || !isfinite(s.param[i]) || s.param[i] < s.def->low[i] || s.param[i] > s.def->high[i]) return false;
    p = end;
  }
  if (*p || (s.def->driver == Driver::loop && s.param[0] >= s.param[1]) ||
      (s.def->driver == Driver::level && s.param[1] > s.param[0] - 21)) return false;
  s.token = token;
  return true;
}

bool sendBytes(uint8_t addr, const uint8_t *data, size_t n) {
  Wire.beginTransmission(addr);
  Wire.write(data, n);
  return Wire.endTransmission() == 0;
}
bool receive(uint8_t addr, uint8_t *buf, size_t n) {
  if (Wire.requestFrom(addr, n) != n) return false;
  for (size_t i = 0; i < n; ++i) buf[i] = Wire.read();
  return true;
}
bool regRead(uint8_t addr, uint8_t reg, uint8_t *buf, size_t n) {
  Wire.beginTransmission(addr);
  Wire.write(reg);
  return Wire.endTransmission(false) == 0 && receive(addr, buf, n);
}
bool regWrite(uint8_t addr, uint8_t reg, uint8_t val) {
  uint8_t pair[] = {reg, val};
  return sendBytes(addr, pair, 2);
}
bool command(uint8_t addr, uint16_t cmd) {
  uint8_t bytes[] = {uint8_t(cmd >> 8), uint8_t(cmd)};
  return sendBytes(addr, bytes, 2);
}
uint16_t word(const uint8_t *b) { return (uint16_t(b[0]) << 8) | b[1]; }
bool crcWord(const uint8_t *b) { return signals::crc8(b, 2, 0x31, 0xff) == b[2]; }

float adcMv(uint8_t slot, bool diff) {
  constexpr uint8_t addr = 0x48;
  uint16_t cfg = 0x8103 | (uint16_t(diff ? 0 : 4 + slot) << 12) |
      (uint16_t(diff ? 5 : 1) << 9) | (4 << 5);
  uint8_t req[] = {1, uint8_t(cfg >> 8), uint8_t(cfg)}, buf[2];
  if (!sendBytes(addr, req, 3)) return NAN;
  delay(10);
  if (!regRead(addr, 1, buf, 2) || !(buf[0] & 0x80) || !regRead(addr, 0, buf, 2)) return NAN;
  int16_t raw = static_cast<int16_t>(word(buf));
  if (raw == INT16_MAX || raw == INT16_MIN) return NAN;
  return raw * (diff ? 0.0078125f : 0.125f);
}

float daily(Setup &s, float rate) {
  time_t t = time(nullptr);
  if (t < TIME_VALID_EPOCH) { s.day = {}; return NAN; }
  return s.day.add(t + JST_OFFSET_SEC, rate, SAMPLE_INTERVAL_MS / 1000);
}
void analogReadout(Setup &s) {
  Driver d = s.def->driver;
  float mv = adcMv(s.slot, d == Driver::heatFlux);
  float a = s.param[0], b = s.param[1];
  switch (d) {
    case Driver::loop: s.value[0] = signals::scaleLoop(mv, a, b); break;
    case Driver::heatFlux: s.value[0] = mv * 1000 / a; break;
    case Driver::ppfd:
      s.value[0] = bounded(mv, 0, 800) * 5;
      s.value[1] = daily(s, s.value[0] / 1000000); break;
    case Driver::solar: s.value[0] = bounded(mv, 0, 400) * 5; break;
    case Driver::sun: {
      float state = NAN;
      if (isfinite(bounded(mv, -20, 100))) state = 0;
      if (isfinite(bounded(mv, 900, 1100))) state = 1;
      s.signalAvailable = isfinite(state);
      s.value[0] = daily(s, state / 3600); break;
    }
    case Driver::pressure: s.value[0] = (bounded(mv, 250, 2250) - 250) * 0.8f; break;
    case Driver::animalTemp: s.value[0] = bounded(mv / 50, 25, 45); break;
    case Driver::leafWet: {
      float rate = isfinite(bounded(mv, 0, 3000)) ? (mv >= a ? 1.0f / 60 : 0) : NAN;
      s.signalAvailable = isfinite(rate);
      s.value[0] = daily(s, rate); break;
    }
    case Driver::stem: s.value[0] = a + signals::scaleLoop(mv, 0, 5) - (b - 4) * 0.3125f; break;
    case Driver::fruit: s.value[0] = signals::scaleLoop(mv, 7, 45); break;
    default: break;
  }
}

String ezoResponse(uint8_t addr, const char *cmd, unsigned waitMs) {
  if (!sendBytes(addr, reinterpret_cast<const uint8_t *>(cmd), strlen(cmd))) return "";
  delay(waitMs);
  uint8_t buf[32];
  if (!receive(addr, buf, sizeof(buf)) || buf[0] != 1) return "";
  String result;
  for (size_t i = 1; i < sizeof(buf) && buf[i]; ++i) result += char(buf[i]);
  return result;
}
float readEzo(Driver d) {
  uint8_t addr = d == Driver::ph ? 99 : d == Driver::ec ? 100 : d == Driver::dissolved ? 97 : 98;
  if (d == Driver::ec || d == Driver::dissolved) {
    String outputs = ezoResponse(addr, "O,?", 310);
    outputs.toUpperCase();
    if (outputs != (d == Driver::ec ? "?O,EC" : "?O,MG")) return NAN;
  }
  String response = ezoResponse(addr, "R", 1000);
  char *end = nullptr;
  float v = strtof(response.c_str(), &end);
  if (end == response.c_str() || *end || !isfinite(v)) return NAN;
  return d == Driver::ec ? v / 1000 : v;
}

float readOneWire() {
  OneWire bus(SENSOR_AUX1);
  uint8_t rom[8], other[8], bytes[9];
  // Multiple devices require ROM selection; this profile owns exactly one physical probe.
  if (!bus.search(rom) || rom[0] != 0x28 || OneWire::crc8(rom, 7) != rom[7] || bus.search(other)) return NAN;
  if (!bus.reset()) return NAN;
  bus.select(rom);
  bus.write(0x44);
  if (bus.read_bit()) return NAN; // an externally powered DS18B20 pulls low during conversion
  delay(760);
  if (!bus.read_bit() || !bus.reset()) return NAN;
  bus.select(rom);
  bus.write(0xbe);
  for (auto &v : bytes) v = bus.read();
  if (OneWire::crc8(bytes, 8) != bytes[8] || bytes[7] != 0x10) return NAN;
  return bounded(static_cast<int16_t>(uint16_t(bytes[1]) << 8 | bytes[0]) / 16.0f, -55, 125);
}


// The physical endpoint and conversion are independent of product names.
// A preview runs the same reader as a saved link, without changing the active manifest.
struct ReadingLink {
  String key, method;
  int address = 0, reg = 0;
  double gain = 1, offset = 0;
  float measured = NAN;
};
ReadingLink links[maxModelsPerDevice];
int linkCount = 0;

bool parseLink(const String &token, ReadingLink &link, bool stored) {
  if (!token.startsWith("r~") || token.length() > 160) return false;
  int end = token.indexOf('@');
  if (stored) {
    if (end < 0 || token.length() != end + 17) return false;
    for (unsigned i = end+1; i < token.length(); ++i) if (!isxdigit(token[i])) return false;
  } else {
    if (end >= 0) return false;
    end = token.length();
  }
  int a = token.indexOf('~', 2);
  if (a < 3 || a > 49) return false;
  link.key = token.substring(2, a);
  for (int i = 2; i < a; ++i) {
    char c = token[i];
    if (!(c >= 'a' && c <= 'z') && !(c >= '0' && c <= '9') && !(c == '-' && i > 2)) return false;
  }
  int b = token.indexOf('~', a+1);
  if (b < 0 || b >= end) return false;
  link.method = token.substring(a+1, b);
  double fields[4];
  for (int i=0; i<4; ++i) {
    int stop = i==3 ? end : token.indexOf('~', b+1);
    if (stop <= b+1 || stop > end) return false;
    String field = token.substring(b+1, stop);
    char *tail = nullptr;
    fields[i] = strtod(field.c_str(), &tail);
    if (tail == field.c_str() || *tail || !isfinite(fields[i]) || fabs(fields[i]) > 1e6) return false;
    b = stop;
  }
  link.address = int(fields[0]); link.reg = int(fields[1]);
  link.gain = fields[2]; link.offset = fields[3];
  const int addr = link.address;
  if (addr != fields[0] || link.reg != fields[1] || link.reg < 0 || link.reg > 65535) return false;
  const String &k = link.key, &m = link.method;
  bool soil = k=="moist" || k=="temp" || k=="ec" || k=="ph" || k=="n" || k=="p" || k=="k" || k=="salt";
  if (!soil && link.gain != 0) {
    if (m=="u16" || m=="s16") return addr >= 1 && addr <= 247;
    if (m=="adc") return addr >= 0 && addr <= 3 && !link.reg;
  }
  if (link.reg || link.gain != 1 || link.offset != 0) return false;
  if (m=="soil8") return soil && addr>=1 && addr<=247;
  if (m=="sht") return (k=="air-temp" || k=="air-rh") && (addr==0x44 || addr==0x45);
  if (m=="lux") return k=="illuminance" && (addr==0x23 || addr==0x5c);
  return m=="ds" && (k=="water-temp" || k=="air-temp") && !addr;
}

// Adjacent outputs from one address share one conversion, including a failed
// read. This frame lives only for one sampling pass or one preview request.
struct ProbeFrame {
  int soil = -1, sht = -1;
  bool soilOK = false, shtOK = false;
  uint16_t regs[8]{};
  uint8_t data[6]{};
};

float measureLink(const ReadingLink &link, ProbeFrame &frame) {
  const auto &m = link.method;
  const int addr = link.address;
  if (m=="sht") {
    auto *bytes = frame.data;
    if (frame.sht != addr) {
      frame.sht = addr;
      frame.shtOK = false;
      if (!command(addr, 0x2400)) return NAN;
      delay(16);
      frame.shtOK = receive(addr, bytes, 6) && crcWord(bytes) && crcWord(bytes+3);
    }
    if (!frame.shtOK) return NAN;
    return link.key=="air-temp" ? -45.0f+175.0f*word(bytes)/65535.0f : 100.0f*word(bytes+3)/65535.0f;
  }
  if (m=="lux") {
    uint8_t bytes[2];
    bytes[0]=0x20;
    if (!sendBytes(addr, bytes, 1)) return NAN;
    delay(180);
    if (!receive(addr, bytes, 2) || word(bytes)==65535) return NAN;
    return word(bytes)/1.2f;
  }
  if (m=="ds") return sdiActive ? NAN : readOneWire();
  double raw;
  if (m=="adc") raw = adcMv(addr, false);
  else {
    uint8_t errors = 0;
    if (m=="soil8") {
      auto *regs = frame.regs;
      if (frame.soil != addr) {
        frame.soil = addr;
        delay(MODBUS_INTER_FRAME_MS);
        frame.soilOK = modbusReadHoldingRegisters(addr, 0, 8, regs, &errors);
      }
      if (!frame.soilOK) return NAN;
      const String &k = link.key;
      if (k=="temp") return int16_t(regs[0])/10.0f;
      if (k=="moist") return regs[1]/10.0f;
      if (k=="ph") return regs[7]/10.0f;
      return regs[k=="ec" ? 2 : k=="salt" ? 3 : k=="n" ? 4 : k=="p" ? 5 : 6];
    }
    delay(MODBUS_INTER_FRAME_MS);
    uint16_t reg = 0;
    if (!modbusReadHoldingRegisters(addr, link.reg, 1, &reg, &errors)) return NAN;
    raw = m=="s16" ? int(int16_t(reg)) : int(reg);
  }
  double value = raw * link.gain + link.offset;
  return isfinite(value) && fabs(value)<=1e12 ? float(value) : NAN;
}

void readDigitalI2C(Setup &s) {
  uint8_t buf[24] = {};
  float *v = s.value;
  Driver d = s.def->driver;
  switch (d) {
    case Driver::bh:
      buf[0] = 1;
      if (!sendBytes(BH1750_ADDRESS, buf, 1)) break;
      buf[0] = 0x20;
      if (sendBytes(BH1750_ADDRESS, buf, 1)) { delay(180); if (receive(BH1750_ADDRESS, buf, 2)) v[0] = word(buf) / 1.2f; }
      break;
    case Driver::sht:
      if (!command(SHT3X_ADDRESS, 0x2400)) break;
      delay(16);
      if (!receive(SHT3X_ADDRESS, buf, 6)) break;
      if (crcWord(buf)) v[0] = -45 + 175.0f * word(buf) / 65535;
      if (crcWord(buf + 3)) v[1] = 100.0f * word(buf + 3) / 65535;
      if (isfinite(v[0]) && isfinite(v[1])) {
        float sat = signals::saturation(v[0]), actual = sat * v[1] / 100;
        v[2] = signals::dewPoint(actual); v[3] = sat - actual;
      }
      break;
    case Driver::scd:
      if (!command(0x62, 0x219d)) break;
      delay(5100);
      if (!command(0x62, 0xec05)) break;
      delay(2);
      if (receive(0x62, buf, 9) && crcWord(buf) && word(buf) != 0) v[0] = word(buf);
      break;
    case Driver::uv:
      if (!regRead(0x53, 6, buf, 1) || (buf[0] >> 4) != 0xb ||
          !regWrite(0x53, 0, 0) || !regWrite(0x53, 5, 4) || !regWrite(0x53, 4, 4) ||
          !regWrite(0x53, 0, 0x0a)) break;
      delay(520);
      if (regRead(0x53, 7, buf, 1) && (buf[0] & 8) && regRead(0x53, 0x10, buf, 3)) {
        uint32_t raw = buf[0] | (buf[1] << 8) | ((buf[2] & 15) << 16);
        if (raw < 0xfffff) v[0] = raw / 2300.0f;
      }
      break;
    case Driver::ir: {
      if (!regRead(0x5a, 0x07, buf, 3) || (buf[1] & 0x80)) break;
      uint8_t frame[] = {0xb4, 0x07, 0xb5, buf[0], buf[1]};
      if (signals::crc8(frame, 5, 0x07, 0) == buf[2]) v[0] = (buf[1] * 256 + buf[0]) * 0.02f - 273.15f;
      break;
    }
    case Driver::height: case Driver::level: {
      buf[0] = 0x51;
      if (!sendBytes(0x70, buf, 1)) break;
      delay(125);
      if (!receive(0x70, buf, 2)) break;
      // At either manufacturer's range limit the actual distance may be outside the beam range.
      float height = s.param[0] - bounded(word(buf), 21, 764);
      if (height < 0) break;
      v[0] = height;
      if (d == Driver::level) v[1] = bounded(100 * height / s.param[1], 0, 100);
      break;
    }
    case Driver::power: {
      if (!regRead(0x40, 2, buf, 2)) break;
      uint16_t status = word(buf);
      if (!(status & 2) || (status & 1) || !regRead(0x40, 1, buf, 2)) break;
      float volts = (status >> 3) * 0.004f;
      float amps = static_cast<int16_t>(word(buf)) * 0.0001f; // 10 µV/bit, 0.1 Ω
      v[0] = volts * amps;
      break;
    }
    case Driver::pm: {
      if (!s.started) {
        uint8_t start[] = {0, 0x10, 5, 0, 0};
        start[4] = signals::crc8(start + 2, 2, 0x31, 0xff);
        if (!sendBytes(0x69, start, sizeof(start))) break;
        s.started = true; delay(8500);
      }
      if (!command(0x69, 0x0202)) { s.started = false; break; }
      delay(20);
      if (!receive(0x69, buf, 3) || !crcWord(buf) || word(buf) != 1) { s.started = false; break; }
      if (!command(0x69, 0x0300)) break;
      delay(20);
      // SPS30 supports an early stop after the last required 16-bit word.
      if (receive(0x69, buf, 6) && crcWord(buf + 3)) v[0] = word(buf + 3);
      break;
    }
    default: v[0] = readEzo(d); break;
  }
}


String sdiReply(uint8_t slot, const char *op) {
  String cmd = String(char('0' + slot)) + op;
  sdi.clearBuffer();
  sdi.sendCommand(cmd);
  String reply;
  uint32_t began = millis();
  while (millis() - began < 600) {
    while (sdi.available() > 0) {
      int c = sdi.read();
      if (c == '\n') return reply.length() && reply[0] == cmd[0] ? reply : String();
      if (c == '\r') continue;
      if (c < 32 || c > 126 || reply.length() >= 90) return "";
      reply += char(c);
    }
    delay(1);
  }
  return "";
}
int startSdi(uint8_t slot, const char *op) {
  String ack = sdiReply(slot, op);
  size_t expected = op[0] == 'C' ? 6 : 5;
  if (ack.length() != expected) return -1;
  for (size_t i = 1; i < expected; ++i) if (!isdigit(ack[i])) return -1;
  if (ack.substring(4).toInt() == 0) return -1;
  return ack.substring(1, 4).toInt();
}
int dataSdi(uint8_t slot, const char *op, float *out, int capacity) {
  String line = sdiReply(slot, op);
  return line.length() > 1 ? signals::fields(line.c_str() + 1, out, capacity) : -1;
}
bool reflectance(uint8_t slot, int orientation, float *out) {
  int seconds = startSdi(slot, "M!");
  if (seconds < 0 || seconds > 3) return false;
  delay(seconds * 1000 + 15);
  float values[5];
  if (dataSdi(slot, "D0!", values, 5) < 3 || values[2] != orientation) return false;
  out[0] = values[0]; out[1] = values[1]; return true;
}
void readSdi(Setup &s) {
  Driver d = s.def->driver;
  float *v = s.value, fields[16];
  if (d == Driver::ndvi) {
    float up[2], down[2];
    if (reflectance(0, 2, up) && reflectance(1, 1, down)) v[0] = signals::ndvi(up[0], up[1], down[0], down[1]);
    return;
  }
  // A long C! conversion remains pending while the node services its other sensors and Wi-Fi.
  if (!s.pending) {
    int wait = startSdi(s.slot, d == Driver::sap ? "C!" : "M!");
    if (wait < 0) { s.previousMs = 0; return; }
    s.readyAt = millis() + wait * 1000UL + 20;
    s.pending = true;
    if (wait <= 2) delay(wait * 1000 + 20);
  }
  if (int32_t(millis() - s.readyAt) < 0) return;
  s.pending = false;
  int n = dataSdi(s.slot, "D0!", fields, 16);
  if (n < 1) { s.previousMs = 0; return; }
  switch (d) {
    case Driver::tension: v[0] = -bounded(fields[0], -2000, -9); break;
    case Driver::soilOxygen: v[0] = bounded(fields[0], 0, 100); break;
    case Driver::sap: {
      v[0] = fields[0] * 1000 * s.param[0];
      int wait = startSdi(s.slot, "C!");
      if (wait >= 0) {
        s.pending = true;
        s.readyAt = millis() + wait * 1000UL + 20;
      }
      break;
    }
    case Driver::atmos: {
      if (n < 3) { s.previousMs = 0; break; }
      v[0] = bounded(fields[0], 0, 2000);
      v[1] = bounded(fields[1], 0, 10000);
      uint32_t now = millis(), elapsed = now - s.previousMs;
      if (s.previousMs && elapsed) v[2] = v[1] * 3600000 / elapsed;
      s.previousMs = now;
      if (dataSdi(s.slot, "D1!", fields, 16) >= 3) {
        v[3] = bounded(fields[0], 0, 100); v[4] = bounded(fields[1], 0, 360);
      }
      if (dataSdi(s.slot, "D2!", fields, 16) >= 3) {
        v[5] = bounded(fields[0], -50, 70);
        v[6] = bounded(fields[2], 40, 120) * 10;
        float sat = signals::saturation(v[5]), vapour = bounded(fields[1], 0, 20);
        v[7] = bounded(vapour / sat * 100, 0, 100);
        if (isfinite(v[7])) { v[8] = sat - vapour; v[9] = signals::dewPoint(vapour); }
      }
      break;
    }
    default: break;
  }
}
void sample(Setup &s) {
  s.signalAvailable = false;
  for (auto &v : s.value) v = NAN;
  Driver d = s.def->driver;
  if (usesSdi(d)) { readSdi(s); return; }
  switch (d) {
    case Driver::soil: break; // soil_node.ino supplies the original fields and quality flags
    case Driver::heatFlux: case Driver::loop: case Driver::solar: case Driver::ppfd:
    case Driver::sun: case Driver::pressure: case Driver::leafWet: case Driver::stem:
    case Driver::fruit: case Driver::animalTemp: analogReadout(s); break;
    case Driver::onewire: s.value[0] = readOneWire(); break;
    case Driver::door: {
      int first = digitalRead(SENSOR_AUX2); delay(20);
      if (first == digitalRead(SENSOR_AUX2)) s.value[0] = first == HIGH ? 1 : 0;
      break;
    }
    case Driver::flow: {
      uint32_t now = millis(), snapshot = pulseCount;
      uint32_t pulses = snapshot - s.previousCount, elapsed = now - s.previousMs;
      s.totalPulses += pulses;
      if (elapsed) s.value[0] = pulses * (60000.0f / 450) / elapsed;
      s.value[1] = s.totalPulses / 450.0;
      s.previousCount = snapshot; s.previousMs = now;
      break;
    }
    default: readDigitalI2C(s); break;
  }
}
} // namespace


// Bounded, receiver-issued preview only. No preferences, sample log or model writes.
String previewReadings(const String &request) {
  if (request.length() > 512 || request.indexOf('|') != 16) return "";
  for (int i=0; i<16; ++i) if (!isxdigit(request[i])) return "";
  // Two possible addresses, each with up to eight outputs. Keep the TLS
  // task's stack bounded. Validate the entire request before any bus I/O.
  constexpr int limit = 16;
  auto tests = new (std::nothrow) ReadingLink[limit];
  if (!tests) return "";
  int count = 0, pos = 16;
  while (pos >= 0) {
    int next = request.indexOf('|', pos+1);
    if (count == limit || !parseLink(request.substring(pos+1, next < 0 ? request.length() : next), tests[count], false)) {
      delete[] tests;
      return "";
    }
    ++count;
    pos = next;
  }
  if (count > 3) {
    for (int i=0; i<count; ++i) {
      if (tests[i].method != tests[0].method || (tests[i].method!="soil8" && tests[i].method!="sht")) {
        delete[] tests;
        return "";
      }
    }
  }
  ProbeFrame frame;
  String json = "{\"probe_id\":\"";
  json += request.substring(0,16);
  json += "\",\"values\":[";
  for (int i=0;i<count;++i) {
    const float value = measureLink(tests[i], frame);
    if (i) json += ',';
    json += isfinite(value) ? String(value, 6) : String("null");
  }
  delete[] tests;
  json += "]}";
  return json;
}

bool configureModels(const String &wire, uint8_t &legacyMask) {
  if (!wire.startsWith("v2|") || wire.length() > 768) return false;
  int end = wire.indexOf('|', 3);
  String flags = wire.substring(3, end < 0 ? wire.length() : end);
  int mask = flags.toInt();
  if (mask < 0 || mask > 15 || flags != String(mask)) return false;
  if (wire == manifest) { legacyMask = mask; return true; }

  // Keep stack use small on ESP32, especially when parsing a response inside the TLS handler.
  auto next = new (std::nothrow) Setup[maxModelsPerDevice];
  if (!next) return false;
  auto newLinks = new (std::nothrow) ReadingLink[maxModelsPerDevice];
  if (!newLinks) { delete[] next; return false; }
  int size = 0, numLinks = 0;
  bool valid = true, needSdi = false, needPulse = false, needContact = false;
  while (end >= 0) {
    int start = end + 1;
    end = wire.indexOf('|', start);
    String token = wire.substring(start, end < 0 ? wire.length() : end);
    if (size + numLinks >= maxModelsPerDevice) { valid = false; break; }
    if (token.startsWith("r~")) {
#if TANOKAMI_TRANSPORT == TANOKAMI_WIFI
      if (!parseLink(token, newLinks[numLinks], true)) { valid=false; break; }
      for (int i=0; i<numLinks; ++i) if (newLinks[i].key == newLinks[numLinks].key) valid=false;
      if (!valid) break;
      ++numLinks;
      continue;
#else
      valid=false; break;
#endif
    }
    if (!parseSetup(token, next[size])) { valid = false; break; }
    for (int j = 0; j < size; ++j) if (next[j].def == next[size].def) valid = false;
    if (!valid) break;
    for (int j = 0; j < count; ++j) if (sensors[j].token == token) next[size] = sensors[j];
    Driver d = next[size].def->driver;
#if TANOKAMI_TRANSPORT == TANOKAMI_LORA
    if ((loraUsesPin(SENSOR_AUX1) && (usesSdi(d) || d == Driver::onewire))
        || (loraUsesPin(SENSOR_AUX2) && (d == Driver::flow || d == Driver::door))) {
      valid = false;
      break;
    }
#endif
    needSdi |= usesSdi(d); needPulse |= d == Driver::flow; needContact |= d == Driver::door;
    ++size;
  }
  if (valid) {
    if (needSdi != sdiActive) { if (needSdi) sdi.begin(SENSOR_AUX1); else sdi.end(); sdiActive = needSdi; }
    if (needPulse != counting) {
      if (needPulse) {
        pinMode(SENSOR_AUX2, INPUT_PULLUP); pulseCount = 0;
        attachInterrupt(digitalPinToInterrupt(SENSOR_AUX2), countPulse, RISING);
        for (int i = 0; i < size; ++i) if (next[i].def->driver == Driver::flow) next[i].previousMs = millis();
      } else detachInterrupt(digitalPinToInterrupt(SENSOR_AUX2));
      counting = needPulse;
    }
    if (needContact) pinMode(SENSOR_AUX2, INPUT_PULLUP);
    for (int i = 0; i < size; ++i) sensors[i] = next[i];
    for (int i=0; i<numLinks; ++i) links[i] = newLinks[i];
    linkCount = numLinks;
    count = size; manifest = wire; legacyMask = mask;
  }
  delete[] newLinks;
  delete[] next;
  return valid;
}
const String &activeModelManifest() { return manifest; }
uint8_t activeSoilAddress() {
  for (int i=0; i<linkCount; ++i) if (links[i].method=="soil8") return links[i].address;
  return MODBUS_SLAVE_ADDR;
}
void readModels() {
  // The soil reader supplies the original dedicated fields and quality flags.
  ProbeFrame frame;
  for (int i=0; i<linkCount; ++i) if (links[i].method!="soil8") links[i].measured = measureLink(links[i], frame);
  for (int i = 0; i < count; ++i) sample(sensors[i]);
}
bool modelReadingsAvailable() {
  for (int i=0; i<linkCount; ++i) if (links[i].method!="soil8" && !isfinite(links[i].measured)) return false;
  for (int i = 0; i < count; ++i) {
    const auto &s = sensors[i];
    if (s.def->driver == Driver::soil) continue;
    bool any = s.signalAvailable || s.pending;
    for (int j = 0; j < s.def->outputs; ++j) any |= isfinite(s.value[j]);
    if (!any) return false;
  }
  return true;
}
void appendModelValues(String &json, bool &first) {
  for (int i=0; i<linkCount; ++i) {
    const auto &link = links[i];
    if (link.method=="soil8") continue;
    if (!first) json += ',';
    first=false;
    json += '"'; json += link.key; json += "\":";
    json += isfinite(link.measured) ? String(link.measured, 6) : String("null");
  }
  for (int i = 0; i < count; ++i) {
    const auto &s = sensors[i];
    if (s.def->driver == Driver::soil) continue;
    for (int j = 0; j < s.def->outputs; ++j) {
      if (!first) json += ',';
      first = false;
      json += '"'; json += s.def->keys[j]; json += "\":";
      json += isfinite(s.value[j]) ? String(s.value[j], 4) : String("null");
    }
  }
}
