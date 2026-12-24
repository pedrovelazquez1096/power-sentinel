#pragma once
#include <cstdint>
#include <string>

namespace dd {

constexpr const char* kFwVersion = "1.0.0";

// {"device_id":"A3F2","uptime_ms":12345,"rssi":-61,"fw_version":"1.0.0","seq":7}
std::string heartbeatJson(const std::string& deviceId, uint32_t uptimeMs, int32_t rssi, uint32_t seq);

// "http://192.168.1.20:8080" -> "http://192.168.1.20:8080/api/heartbeat"
std::string heartbeatUrl(const std::string& normalizedBackend);

}  // namespace dd
