#pragma once
#include <Arduino.h>

// Accept the whole receiver configuration before changing any bus ownership.
bool configureModels(const String &manifest, uint8_t &legacyMask);
const String &activeModelManifest();
bool modbusReadHoldingRegisters(uint8_t slave, uint16_t startReg, uint16_t count, uint16_t *out, uint8_t *errorBits);
String previewReadings(const String &request);
uint8_t activeSoilAddress();
void readModels();
void appendModelValues(String &json, bool &first);
bool modelReadingsAvailable();
