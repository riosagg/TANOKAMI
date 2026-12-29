// Compile this file and the production model_reader.cpp with tests/firmware_host on the include path.
#include "model_reader.h"
#include "model_signals.h"
#include "Wire.h"
#include "SDI12.h"
#include <iostream>
#include <map>

FakeWire Wire;
int soilFrames=0, shtFrames=0;
bool modbusReadHoldingRegisters(uint8_t slave,uint16_t reg,uint16_t n,uint16_t *out,uint8_t*){
 if(n==8 && reg==0){
   ++soilFrames;
   if(slave!=2)return false;
   uint16_t frame[]={uint16_t(-12),239,632,0,45,61,153,60};
   std::copy(frame,frame+8,out);
   return true;
 }
 if(slave==7 && n==1 && reg>=100 && reg<116){out[0]=reg-100;return true;}
 if(slave!=7 || n!=1 || reg!=12)return false;
 out[0]=0xffe2;return true;
}
uint32_t clockMs=300;
void (*pulseISR)()=nullptr;
std::string device;
bool broken=false;
int adcRaw=9600;  // 1200 mV = 8 mA on a 150-ohm shunt
int FakeWire::endTransmission(bool) { return broken ? 2 : 0; }
size_t FakeWire::requestFrom(uint8_t addr,size_t n) {
  if(broken || tx.empty()) return 0;
  offset=0; rx.clear();
  auto pair = [&](unsigned w){rx={uint8_t(w>>8),uint8_t(w)};};
  auto words = [&](std::initializer_list<uint16_t> values){
    for(unsigned w:values){uint8_t b[]={uint8_t(w>>8),uint8_t(w)};rx.push_back(b[0]);rx.push_back(b[1]);rx.push_back(signals::crc8(b,2,0x31,0xff));}
  };
  switch(addr) {
    case 0x23: assert(tx[0]==0x20); pair(120); break;
    case 0x44: ++shtFrames;assert(tx==(std::vector<uint8_t>{0x24,0})); words({0x6666,0x8000});break;
    case 0x62:
      if(device=="scd41"){assert(tx==(std::vector<uint8_t>{0xec,5}));words({600,30000,50000});break;}
      [[fallthrough]];
    case 0x61:case 0x63:case 0x64:{
      std::string cmd(tx.begin(),tx.end()), val;
      if(cmd=="O,?") val=addr==0x61?"?O,mg":"?O,EC";
      else {assert(cmd=="R"); val=addr==0x64?"1400":addr==0x62?"-12.5":"7.45";}
      rx.push_back(1);rx.insert(rx.end(),val.begin(),val.end());rx.resize(n);break;
    }
    case 0x48: if(tx[0]==1)pair(0x8000);else {assert(tx[0]==0);pair(adcRaw);} break;
    case 0x53: if(tx[0]==6)rx={0xb2};else if(tx[0]==7)rx={8};else{assert(tx[0]==0x10);rx={0xfc,8,0};}break;
    case 0x70: assert(tx[0]==0x51);pair(60);break;
    case 0x40: pair(tx[0]==2 ? (3000<<3)|2 : 10000);break;
    case 0x5a:{
      assert(tx[0]==7);uint8_t crcData[]={0xb4,7,0xb5,0x3c,0x3a};rx={0x3c,0x3a,signals::crc8(crcData,5,7,0)};break;
    }
    case 0x69: if(tx[0]==2)words({1});else{assert(tx[0]==3);words({2,12});}break;
    default: assert(false);
  }
  return std::min(n,rx.size());
}
void SDI12::sendCommand(String &cmd) {
  std::string c=cmd.c_str(), op=c.substr(1), data;
  if (broken) return;
  if(op=="M!")data="0013";
  else if(op=="C!")data="00503";
  else if(device=="teros21")data="-35.4+22.4";
  else if(device=="so431")data="+20.95+60+20";
  else if(device=="ixsf30")data="+0.7+1.0+0";
  else if(device=="srs-pair")data=c[0]=='0'?"+100+200+2":"+10+80+1";
  else if(op=="D0!")data="+200+1.5+0";
  else if(op=="D1!")data="+4+45+8";
  else if(op=="D2!")data="+20+1.2+100.5";
  else assert(false);
  line=c.substr(0,1)+data+"\r\n";
}
std::string read(const char *token) {
  device=std::string(token).substr(0,std::string(token).find(','));
  uint8_t mask=0;
  if(!configureModels(String("v2|8|")+token+"@0123456789abcdef",mask) || mask!=8){std::cerr<<"Rejected profile "<<token<<"\n";abort();}
  readModels(); String out; bool first=true;appendModelValues(out,first);return out.c_str();
}
void check(const char *token, const char *field) {
  auto out=read(token);
  if(out.find(field)==std::string::npos){std::cerr<<token<<" -> "<<out<<"\n";abort();}
}
int main() {
  assert(previewReadings("bad").length()==0);
  assert(previewReadings("0123456789abcdef|r~water-level~u16~0~12~1~0").length()==0);
  assert(previewReadings("0123456789abcdef|r~air-temp~sht~68~0~1~0")=="{\"probe_id\":\"0123456789abcdef\",\"values\":[25.000000]}");
  assert(previewReadings("0123456789abcdef|r~moist~soil8~2~0~1~0")=="{\"probe_id\":\"0123456789abcdef\",\"values\":[23.900000]}");
  const String both=previewReadings("0123456789abcdef|r~air-temp~sht~68~0~1~0|r~air-rh~sht~68~0~1~0");
  assert(shtFrames==2 && std::string(both.c_str()).find("[25.000000,50.000")!=std::string::npos);
  std::string batch="0123456789abcdef";
  for(auto addr:{"2","1"})for(auto metric:{"moist","temp","ec","ph","n","p","k","salt"})
    batch+=std::string("|r~")+metric+"~soil8~"+addr+"~0~1~0";
  assert(previewReadings(batch.c_str())=="{\"probe_id\":\"0123456789abcdef\",\"values\":[23.900000,-1.200000,632.000000,6.000000,45.000000,61.000000,153.000000,0.000000,null,null,null,null,null,null,null,null]}");
  assert(soilFrames==3);
  assert(previewReadings((batch+"|r~temp~soil8~3~0~1~0").c_str()).length()==0 && soilFrames==3);
  check("r~temp~soil8~12~0~1~0","");
  assert(activeSoilAddress()==12);
  check("r~water-temp~ds~0~0~1~0","\"water-temp\":25.062500");
  check("r~water-level~s16~7~12~0.1~-3","\"water-level\":-6.000000");
  check("r~water-level~adc~0~0~0.01~0","\"water-level\":12.000000");
  auto active=activeModelManifest();
  broken=true;
  assert(previewReadings("0123456789abcdef|r~illuminance~lux~35~0~1~0|r~illuminance~lux~92~0~1~0")=="{\"probe_id\":\"0123456789abcdef\",\"values\":[null,null]}");
  assert(activeModelManifest()==active);
  broken=false;
  check("bh1750,0","\"illuminance\":100.0000");
  check("sht3x,0","\"air-temp\":25.0000"); check("scd41,0","\"co2\":600");
  check("ltr390,0","\"uv-index\":1.0000");
  check("sps30,0","\"pm25\":12"); check("ina219,0","\"electric-power\":12");
  check("ezo-ec,0","1.4000");check("ezo-do,0","7.4500");check("ezo-ph,0","7.4500");
  check("water-orp,0","-12.5000");check("soil-orp,0","-12.5000");check("mlx90614,0","25.0");
  check("mb7040-tank,0,100,50","\"tank-level\":80");check("mb7040-crop,0,100","40.0000");
  check("ds18-water,0","25.0625");check("ds18-grain,0","25.0625");
  check("teros21,3","35.4000");check("so431,2","20.9500");
  check("atmos41,4","\"air-pressure\":1005");check("srs-pair,0","0.6000");
  check("ixsf30,3,1","null");delay(6000);check("ixsf30,3,1","700.0000");
  for(auto id:{"turbimax","nitratax","cc421","tlb4-crop","tlb4-animal","poly-nh3","poly-h2s","poly-o2","hydromix"})
    check((std::string(id)+",2,0,100").c_str(),"25.0000");
  check("sen0257,1","760.0000"); adcRaw=14800;check("tc1000,1","37.0000");adcRaw=9600;
  check("sd5m,0,10,4","11.2500");check("fism,0","16.5000");check("hfp01,0,50","1500.0000");
  adcRaw=800;check("sq110,0","\"ppfd\":500");check("sp110,1","500.0000");
  check("lws,0,200","null");check("csd3,0","null");check("reed375,0","1.0000");
  read("sen0217,0");delay(60000);for(int i=0;i<450;i++)pulseISR();check("sen0217,0","\"water-flow\":1.0000");
  broken=true;check("bh1750,0","null");check("sht3x,0","\"air-rh\":null");check("teros21,3","null");
  assert(std::isnan(signals::scaleLoop(0,0,100)));assert(std::isnan(signals::ndvi(0,100,0,10)));
  signals::DayTotal day;
  assert(std::isnan(day.add(86390,1,300)));assert(day.add(86410,1,300)==10);
  assert(std::isnan(day.add(86510,NAN,300)));assert(std::isnan(day.add(86710,1,300)));
  uint8_t mask=0;auto previous=activeModelManifest();
  assert(!configureModels("v2|8|unknown,0",mask)); assert(activeModelManifest()==previous);
  assert(!configureModels("v2|8|sht3x,0@zz",mask));assert(activeModelManifest()==previous);
  const String eightModels = "v2|8|bh1750,0|sht3x,0|scd41,0|ltr390,0|mlx90614,0|sps30,0|mb7040-tank,0,100,50|ezo-ph,0";
  assert(configureModels(eightModels, mask));
  const String sixteenModels = eightModels + "|ezo-ec,0|ezo-do,0|ina219,0|reed375,0|teros21,0|so431,1|sq110,0|sp110,1";
  assert(configureModels(sixteenModels, mask));
  assert(!configureModels(sixteenModels + "|csd3,2", mask));
  assert(activeModelManifest() == sixteenModels);
  const String mixed = eightModels + "|r~moist~soil8~2~0~1~0@0123456789abcdef|r~temp~soil8~2~0~1~0@0123456789abcdef"
    "|r~ec~soil8~2~0~1~0@0123456789abcdef|r~ph~soil8~2~0~1~0@0123456789abcdef"
    "|r~n~soil8~2~0~1~0@0123456789abcdef|r~p~soil8~2~0~1~0@0123456789abcdef"
    "|r~k~soil8~2~0~1~0@0123456789abcdef|r~water-temp~ds~0~0~1~0@0123456789abcdef";
  assert(configureModels(mixed,mask));
  assert(!configureModels(mixed + "|ezo-do,0",mask));
  assert(activeModelManifest() == mixed);
  std::string sixteenLinks="v2|8";
  for (int i=0;i<16;++i) {
    sixteenLinks+="|r~test-"+std::to_string(i)+"~u16~7~"+std::to_string(100+i)+"~1~0@0123456789abcdef";
  }
  assert(sixteenLinks.size()<=768 && configureModels(sixteenLinks.c_str(),mask));
  assert(!configureModels((sixteenLinks+"|r~test-16~u16~7~116~1~0@0123456789abcdef").c_str(),mask));
  readModels();
  assert(modelReadingsAvailable());
  String fields;
  bool firstField=true;
  appendModelValues(fields,firstField);
  std::string actual=fields.c_str();
  for(int i=0;i<16;++i) {
    assert(actual.find("\"test-"+std::to_string(i)+"\":"+std::to_string(i)+".000000")!=std::string::npos);
  }
  assert(configureModels(eightModels, mask));
  std::cout<<"Firmware readout vectors passed\n";
}
