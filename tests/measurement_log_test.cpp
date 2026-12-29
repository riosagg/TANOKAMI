// Build with C++17. Runs against the exact log implementation used by the board.
#include "../firmware/soil_node/measurement_log.h"
#include <cassert>
#include <chrono>
#include <filesystem>
#include <fstream>
#include <string>
using tanokami::MeasurementLog;
namespace fs = std::filesystem;

std::string sample(unsigned n) {
  return R"({"schema_version":1,"device_id":"soil-node-01","site_id":"field-01","sensor_id":"soil-rs485-01","boot_id":"b-fedcba0987654321","sequence":)" +
      std::to_string(n) +
      R"(,"timestamp":"2026-12-19T09:05:00+09:00","soil_temperature_c":null,"soil_moisture_pct":0,"soil_ec_us_cm":65535,"soil_ph":6.4,"nitrogen_est_mg_kg":65535,"phosphorus_est_mg_kg":65535,"potassium_est_mg_kg":65535,"salt_est_raw":null,"sensor_ok":true,"wifi_rssi_dbm":-120,"firmware_version":"0.5.0","interval_minutes":5,"errors":["CRC_ERROR","TIMEOUT","OUT_OF_RANGE"]})";
}

int main() {
  const auto dir = fs::temp_directory_path() /
      ("tn-log-" + std::to_string(std::chrono::steady_clock::now().time_since_epoch().count()));
  if (!fs::create_directory(dir)) return 1;
  const auto root = dir.string();
  char json[MeasurementLog::MaxJson+1];
  uint32_t id, uptime;
  {
    MeasurementLog log;
    assert(log.begin(root.c_str()));
    assert(log.after(0,id,uptime,json) == MeasurementLog::Empty);
    for (unsigned n=1; n<=3202; ++n) {
      assert(log.append(sample(n).c_str(),n*300000)==n);
      if (n>=2880) assert(log.newest()-log.oldest()+1>=2880);
    }
  }
  MeasurementLog reboot;
  assert(reboot.begin(root.c_str()));
  assert(reboot.newest()==3202 && reboot.oldest()==321 && reboot.corruptSegments()==0);
  uint32_t cursor=0;
  for (unsigned n=321; n<=3202; ++n) {
    assert(reboot.after(cursor,id,uptime,json)==MeasurementLog::Found);
    assert(id==n && uptime==n*300000 && sample(n)==json);
    cursor=id;
  }
  assert(reboot.after(cursor,id,uptime,json)==MeasurementLog::Empty);
  // Power cut halfway through the final write. Preserve the preceding row.
  auto tail = dir/"tnlog-04.bin";
  fs::resize_file(tail,fs::file_size(tail)-12);
  assert(reboot.begin(root.c_str()));
  assert(reboot.newest()==3201 && reboot.corruptSegments()==1);
  assert(reboot.after(3200,id,uptime,json)==MeasurementLog::Found && sample(3201)==json);
  assert(reboot.append(sample(3203).c_str(),0)==3265);
  // Bit error in one record must not mask the rest of the segment.
  std::fstream f(dir/"tnlog-06.bin",std::ios::in|std::ios::out|std::ios::binary);
  f.seekp(19); f.put(0); f.close();
  assert(reboot.begin(root.c_str()) && reboot.corruptSegments()==2);
  assert(reboot.after(384,id,uptime,json)==MeasurementLog::Damaged && id==385);
  assert(reboot.after(385,id,uptime,json)==MeasurementLog::Found && sample(386)==json);
  assert(reboot.after(3201,id,uptime,json)==MeasurementLog::Found && sample(3203)==json);
  std::string big(MeasurementLog::MaxJson,'a');
  big[1]='\n';
  assert(reboot.append(big.c_str(),0)==3266);
  assert(reboot.begin(root.c_str()));
  assert(reboot.after(3265,id,uptime,json)==MeasurementLog::Found && big==json);
  assert(!reboot.append((big+"b").c_str(),0));
  fs::remove_all(dir);
  puts("OK: 3202 appends, 2882 retained on reboot, torn write, CRC, null/zero and frame limit");
}
