#pragma once
// v1: all seven bus pins are specified together as GPIO numbers.
// Never claim USB, flash, strap, input-only or console pins. Keep in sync with Go.
#include <Arduino.h>
#include <Preferences.h>

struct SensorPins {
#if CONFIG_IDF_TARGET_ESP32C3
  static constexpr const char* chip = "C3";
#if ARDUINO_USB_CDC_ON_BOOT
  int pins[7] = {21,20,4,6,7,3,10};
#else
  int pins[7] = {0,1,4,6,7,3,10};
#endif
#elif CONFIG_IDF_TARGET_ESP32S3
  static constexpr const char* chip = "S3";
  int pins[7] = {17,18,4,8,9,6,7};
#else
#error Unsupported common Wi-Fi target
#endif
  static constexpr const char* link = ARDUINO_USB_CDC_ON_BOOT ? "usb" : "uart";
  static bool allowed(int p) {
#if CONFIG_IDF_TARGET_ESP32C3
    return p==0 || p==1 || (p>=3 && p<=7) || p==10 ||
           (ARDUINO_USB_CDC_ON_BOOT && (p==20 || p==21));
#else
    return p==1 || p==2 || (p>=4 && p<=18) || p==21 || (p>=39 && p<=42);
#endif
  }
  String encode() const {
    String s;
    for (int p : pins) { if (s.length()) s+=','; s+=String(p); }
    return s;
  }
  bool parse(const String& s) {
    if (s.length()<13 || s.length()>20) return false;
    int pos=0;
    for (int i=0;i<7;i++) {
      int end=s.indexOf(',',pos);
      if ((i<6) != (end>=0)) return false;
      int p=s.substring(pos,end<0?s.length():end).toInt();
      if (!allowed(p)) return false;
      for (int j=0;j<i;j++) if (pins[j]==p) return false;
      pins[i]=p;
      pos=end+1;
    }
    return s==encode();
  }
  void load(Preferences &prefs) {
    SensorPins saved;
    if (saved.parse(prefs.getString("gpioV1",""))) *this=saved;
  }
  String profile() const {
    return String(chip)+"-"+link+"-"+String(ESP.getFlashChipSize()/(1024*1024));
  }
  String report(Preferences &prefs) const {
    return profile()+";"+encode()+";"+prefs.getString("gpioV1",encode());
  }
  void stage(Preferences &prefs,const String &command) const {
    String prefix=profile()+";";
    if (!command.startsWith(prefix)) return;
    String value=command.substring(prefix.length());
    SensorPins candidate;
    if (candidate.parse(value) && prefs.getString("gpioV1",encode())!=value)
      prefs.putString("gpioV1",value);  // Take effect only at the next cold start/reset.
  }
};
extern SensorPins sensorPins;
#undef MODBUS_TX_PIN
#undef MODBUS_RX_PIN
#undef RS485_DE_PIN
#undef RS485_RE_PIN
#undef SENSOR_AUX1
#undef SENSOR_AUX2
#define MODBUS_TX_PIN sensorPins.pins[0]
#define MODBUS_RX_PIN sensorPins.pins[1]
#define RS485_DE_PIN sensorPins.pins[2]
#define RS485_RE_PIN sensorPins.pins[2]
#define SENSOR_AUX1 sensorPins.pins[5]
#define SENSOR_AUX2 sensorPins.pins[6]
