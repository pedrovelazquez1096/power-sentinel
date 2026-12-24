#include "SetupApi.h"
#include <ArduinoJson.h>
#include <algorithm>
#include <cctype>

namespace dd {

std::string scanResultsJson(std::vector<NetworkInfo> networks) {
    std::vector<NetworkInfo> best;
    for (auto& n : networks) {
        if (n.ssid.empty()) continue;
        auto it = std::find_if(best.begin(), best.end(),
                               [&](const NetworkInfo& b) { return b.ssid == n.ssid; });
        if (it == best.end()) best.push_back(std::move(n));
        else if (n.rssi > it->rssi) *it = std::move(n);
    }
    std::stable_sort(best.begin(), best.end(),
                     [](const NetworkInfo& a, const NetworkInfo& b) { return a.rssi > b.rssi; });

    JsonDocument doc;
    doc["status"] = "done";
    JsonArray arr = doc["networks"].to<JsonArray>();
    for (const auto& n : best) {
        JsonObject o = arr.add<JsonObject>();
        o["ssid"] = n.ssid;
        o["rssi"] = n.rssi;
        o["secure"] = n.secure;
        o["ch"] = n.channel;
    }
    std::string out;
    serializeJson(doc, out);
    return out;
}

const char* connectFailureReason(uint8_t r) {
    switch (r) {
        case 15:   // 4WAY_HANDSHAKE_TIMEOUT
        case 202:  // AUTH_FAIL
        case 204:  // HANDSHAKE_TIMEOUT
            return "wrong-password";
        case 201:  // NO_AP_FOUND
        case 210:  // NO_AP_FOUND_W_COMPATIBLE_SECURITY
        case 211:  // NO_AP_FOUND_IN_AUTHMODE_THRESHOLD
        case 212:  // NO_AP_FOUND_IN_RSSI_THRESHOLD
            return "not-found";
        default:
            return "timeout";
    }
}

namespace {

constexpr size_t kMaxBackendUrlLen = 128;
constexpr size_t kMaxLabelLen = 63;

bool isDigit(char c) { return c >= '0' && c <= '9'; }
bool isAlpha(char c) { return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z'); }

bool allDigits(const std::string& s) {
    return !s.empty() && std::all_of(s.begin(), s.end(), isDigit);
}

// Value of a short all-digit string (callers bound the length, so no overflow and no exceptions).
uint32_t digitsValue(const std::string& s) {
    uint32_t v = 0;
    for (char c : s) v = v * 10 + static_cast<uint32_t>(c - '0');
    return v;
}

// Splits on '.', keeping empty parts (so "a..b" and "a." yield an empty label).
std::vector<std::string> splitLabels(const std::string& host) {
    std::vector<std::string> labels(1);
    for (char c : host) {
        if (c == '.') labels.emplace_back();
        else labels.back() += c;
    }
    return labels;
}

// Four decimal octets 0..255 without leading zeros (lwIP's inet_aton would read "010" as octal).
bool isIpv4Literal(const std::vector<std::string>& labels) {
    if (labels.size() != 4) return false;
    for (const auto& o : labels) {
        if (!allDigits(o) || o.size() > 3) return false;
        if (o.size() > 1 && o[0] == '0') return false;
        if (digitsValue(o) > 255) return false;
    }
    return true;
}

bool isHostnameLabel(const std::string& l) {
    if (l.empty() || l.size() > kMaxLabelLen) return false;
    if (l.front() == '-' || l.back() == '-') return false;
    return std::all_of(l.begin(), l.end(), [](char c) { return isAlpha(c) || isDigit(c) || c == '-'; });
}

bool isValidHost(const std::string& host) {
    if (host.empty()) return false;
    const std::vector<std::string> labels = splitLabels(host);
    // A numeric last label means the host is meant as an IPv4 literal ("1.2.3", "999.1.1.1"):
    // it must then be a valid one rather than fall through to the hostname rules.
    if (allDigits(labels.back())) return isIpv4Literal(labels);
    return std::all_of(labels.begin(), labels.end(), isHostnameLabel);
}

bool isValidPort(const std::string& port) {
    if (!allDigits(port) || port.size() > 5) return false;
    const uint32_t v = digitsValue(port);
    return v >= 1 && v <= 65535;
}

}  // namespace

bool normalizeBackendUrl(const std::string& url, std::string& normalized) {
    static const std::string kScheme = "http://";
    if (url.size() > kMaxBackendUrlLen) return false;
    if (url.compare(0, kScheme.size(), kScheme) != 0) return false;

    std::string authority = url.substr(kScheme.size());
    if (!authority.empty() && authority.back() == '/') authority.pop_back();  // single trailing '/'
    // Anything else after host[:port] (another '/', a path, '?', '#', userinfo '@', spaces, NUL...)
    // leaves a character that neither the host nor the port rules accept.

    std::string host = authority;
    const size_t colon = authority.find(':');
    if (colon != std::string::npos) {
        host = authority.substr(0, colon);
        if (!isValidPort(authority.substr(colon + 1))) return false;
    }
    if (!isValidHost(host)) return false;

    normalized = kScheme + authority;
    return true;
}

bool parseConnectRequest(const std::string& body, std::string& ssid, std::string& password,
                         std::string& backend) {
    JsonDocument doc;
    if (deserializeJson(doc, body) != DeserializationError::Ok) return false;
    if (!doc.is<JsonObject>()) return false;
    if (!doc["ssid"].is<const char*>()) return false;
    std::string s = doc["ssid"].as<const char*>();
    if (s.empty() || s.size() > 32) return false;
    std::string p;
    if (!doc["password"].isNull()) {
        if (!doc["password"].is<const char*>()) return false;
        p = doc["password"].as<const char*>();
        if (p.size() > 64) return false;
    }
    if (!doc["backend"].is<const char*>()) return false;
    std::string b;
    if (!normalizeBackendUrl(doc["backend"].as<const char*>(), b)) return false;
    ssid = std::move(s);
    password = std::move(p);
    backend = std::move(b);
    return true;
}

bool isValidWpaPassphrase(const std::string& pw) {
    if (pw.size() >= 8 && pw.size() <= 63) return true;
    if (pw.size() != 64) return false;
    return std::all_of(pw.begin(), pw.end(), [](unsigned char c) { return std::isxdigit(c) != 0; });
}

bool wifiPasswordAcceptable(const std::string& pw, bool secure) {
    return !secure || isValidWpaPassphrase(pw);
}

}  // namespace dd
