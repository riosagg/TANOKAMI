#pragma once
#include "Arduino.h"
#include <vector>
struct FakeWire {
  uint8_t address=0;
  std::vector<uint8_t> tx, rx;
  size_t offset=0;
  void beginTransmission(uint8_t addr){address=addr; tx.clear();}
  void write(const uint8_t *p,size_t n){tx.insert(tx.end(),p,p+n);}
  void write(uint8_t v){tx.push_back(v);}
  int endTransmission(bool stop=true);
  size_t requestFrom(uint8_t addr,size_t n);
  int read(){return rx.at(offset++);}
};
extern FakeWire Wire;
