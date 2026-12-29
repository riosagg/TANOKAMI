#pragma once
#include <algorithm>
#include <cassert>
#include <cctype>
#include <cmath>
#include <cstdio>
#include <cstring>
#include <cstdint>
#include <cstdlib>
#include <string>
#include <new>
#define IRAM_ATTR
enum { HIGH=1, LOW=0, RISING=1, INPUT_PULLUP=2 };
using std::isfinite;
class String {
  std::string s;
public:
  String() = default;
  String(const std::string &v):s(v){}
  String(const char *v):s(v){}
  String(char v):s(1,v){}
  String(int v):s(std::to_string(v)){}
  String(float v, int decimals) { char buf[100]; snprintf(buf,sizeof(buf),"%.*f",decimals,double(v)); s=buf; }
  size_t length() const { return s.size(); }
  const char *c_str() const { return s.c_str(); }
  char operator[](size_t n) const { return s[n]; }
  bool startsWith(const char *p) const { return s.find(p)==0; }
  int indexOf(char c, int pos=0) const { auto n=s.find(c,pos); return n==s.npos ? -1 : int(n); }
  String substring(unsigned a, unsigned b=~0u) const { return s.substr(a,b-a); }
  long toInt() const { return atol(s.c_str()); }
  void toUpperCase() { for(auto &c:s) c=char(toupper(c)); }
  String &operator+=(const String &r) { s+=r.s; return *this; }
  friend String operator+(String a,const String &b) { return a+=b; }
  bool operator==(const String &r) const { return s==r.s; }
  bool operator!=(const String &r) const { return !(*this==r); }
};
extern uint32_t clockMs;
extern void (*pulseISR)();
inline uint32_t millis(){ return clockMs; }
inline void delay(unsigned long n){ clockMs+=n; }
inline void pinMode(int,int){}
inline int digitalRead(int){ return HIGH; }
inline int digitalPinToInterrupt(int n){ return n; }
inline void attachInterrupt(int,void (*fn)(),int){ pulseISR=fn; }
inline void detachInterrupt(int){ pulseISR=nullptr; }
