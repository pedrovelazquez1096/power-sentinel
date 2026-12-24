#pragma once
#include <cstdint>
#include <string>

namespace dd {

// Last two MAC bytes as 4 uppercase hex characters, e.g. "A3F2".
std::string boardIdFromMac(const uint8_t mac[6]);
// "PowerSentinel-A3F2" (setup AP SSID)
std::string deviceName(const std::string& id);
// "powersentinel-a3f2" (DHCP/mDNS hostname)
std::string hostName(const std::string& id);

}  // namespace dd
