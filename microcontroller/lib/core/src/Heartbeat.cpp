#include "Heartbeat.h"
#include <ArduinoJson.h>

namespace dd {

std::string heartbeatJson(const std::string& deviceId, uint32_t uptimeMs, int32_t rssi, uint32_t seq) {
    JsonDocument d;
    d["device_id"] = deviceId;
    d["uptime_ms"] = uptimeMs;
    d["rssi"] = rssi;
    d["fw_version"] = kFwVersion;
    d["seq"] = seq;
    std::string out;
    serializeJson(d, out);
    return out;
}

std::string heartbeatUrl(const std::string& normalizedBackend) {
    return normalizedBackend + "/api/heartbeat";
}

}  // namespace dd
