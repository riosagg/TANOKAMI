#pragma once
#include <math.h>
#include <stdint.h>
#include <stdlib.h>

namespace signals {
inline float bounded(float value, float low, float high) {
  return isfinite(value) && value >= low && value <= high ? value : NAN;
}
inline uint8_t crc8(const uint8_t *data, size_t size, uint8_t poly, uint8_t crc) {
  for (size_t i = 0; i < size; ++i) {
    crc ^= data[i];
    for (int b = 0; b < 8; ++b) crc = (crc & 0x80) ? (crc << 1) ^ poly : crc << 1;
  }
  return crc;
}
inline float scaleLoop(float millivolts, float low, float high) {
  float ma = bounded(millivolts / 150.0f, 4.0f - 0.01f, 20.0f + 0.01f);
  return isfinite(ma) ? low + (fminf(20, fmaxf(4, ma)) - 4) * (high - low) / 16 : NAN;
}
inline float saturation(float temp) {
  return 0.6108f * expf(17.27f * temp / (237.3f + temp));
}
inline float dewPoint(float vapour) {
  if (!(vapour > 0)) return NAN;
  float logRatio = logf(vapour / 0.6108f);
  return 237.3f * logRatio / (17.27f - logRatio);
}
inline float ndvi(float redIn, float nirIn, float redOut, float nirOut) {
  if (!(redIn > 0 && nirIn > 0 && redOut >= 0 && nirOut >= 0)) return NAN;
  float red = redOut / redIn, nir = nirOut / nirIn;
  return red + nir > 0 ? (nir - red) / (nir + red) : NAN;
}
// Signed fields in an SDI-12 Dn response, excluding address and CR/LF.
inline int fields(const char *p, float *out, int capacity) {
  int count = 0;
  while (*p) {
    if (count >= capacity || (*p != '+' && *p != '-')) return -1;
    char *end = nullptr;
    float value = strtof(p, &end);
    if (p == end || !isfinite(value)) return -1;
    out[count++] = value == -9999 || value == -9998 ? NAN : value;
    p = end;
  }
  return count;
}
struct DayTotal {
  long long previous = 0;
  float previousRate = NAN;
  double sum = 0;
  bool covered = false;
  float add(long long localTime, float rate, unsigned intervalSeconds) {
    bool continuous = previous > 0 && localTime > previous &&
        localTime - previous <= intervalSeconds + intervalSeconds / 2 + 5 &&
        isfinite(rate) && isfinite(previousRate);
    long long seconds = localTime % 86400;
    if (!previous || localTime / 86400 != previous / 86400) {
      sum = 0;
      covered = (seconds == 0 && isfinite(rate)) || continuous;
    } else if (!continuous) covered = false;
    // Rectangle rule over observed intervals. A missing observation invalidates the daily total.
    if (continuous) sum += previousRate * fmin(double(seconds), double(localTime - previous));
    previous = localTime;
    previousRate = rate;
    return covered && isfinite(rate) ? sum : NAN;
  }
};
}
