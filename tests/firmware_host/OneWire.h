#pragma once
#include "Arduino.h"
class OneWire {
  bool found=false, started=false; size_t n=0;
  const uint8_t scratch[9]={0x91,0x01,0x4b,0x46,0x7f,0xff,0x0c,0x10,0x70}; // 25.0625 C
public:
  explicit OneWire(int){}
  static uint8_t crc8(const uint8_t *p,int length){
    uint8_t crc=0;
    for(int i=0;i<length;i++){crc^=p[i]; for(int b=0;b<8;b++) crc=crc&1?(crc>>1)^0x8c:crc>>1;}
    return crc;
  }
  bool search(uint8_t *rom){if(found)return false; found=true; memset(rom,0,8);rom[0]=0x28;rom[7]=crc8(rom,7);return true;}
  bool reset(){return true;}
  void select(uint8_t*){}
  void write(uint8_t cmd){if(cmd==0x44)started=true;}
  int read_bit(){if(started){started=false;return 0;}return 1;}
  uint8_t read(){return scratch[n++];}
};
