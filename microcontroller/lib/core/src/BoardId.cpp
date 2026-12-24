#include "BoardId.h"

namespace dd {

std::string boardIdFromMac(const uint8_t mac[6]) {
    static const char* kHex = "0123456789ABCDEF";
    std::string id;
    for (int i = 4; i < 6; i++) {
        id += kHex[mac[i] >> 4];
        id += kHex[mac[i] & 0x0f];
    }
    return id;
}

std::string deviceName(const std::string& id) {
    return "PowerSentinel-" + id;
}

std::string hostName(const std::string& id) {
    std::string lower = id;
    for (char& c : lower) {
        if (c >= 'A' && c <= 'Z') c = static_cast<char>(c - 'A' + 'a');
    }
    return "powersentinel-" + lower;
}

}  // namespace dd
