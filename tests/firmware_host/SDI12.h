#pragma once
#include "Arduino.h"
class SDI12 {
  std::string line;
  size_t offset=0;
public:
  SDI12() = default;
  void begin(int){} void end(){}
  void clearBuffer(){line.clear();offset=0;}
  void sendCommand(String &cmd);
  int available(){return int(line.size()-offset);}
  int read(){return line.at(offset++);}
};
