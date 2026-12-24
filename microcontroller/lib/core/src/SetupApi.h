#pragma once
#include <cstdint>
#include <string>
#include <vector>

namespace dd {

struct NetworkInfo {
    std::string ssid;
    int32_t rssi;
    bool secure;
    uint8_t channel;
};

// Body of GET /api/scan when the scan has finished:
//   {"status":"done","networks":[{"ssid","rssi","secure","ch"}]}
// Deduped by SSID (strongest kept), empty SSIDs dropped, sorted by RSSI descending.
std::string scanResultsJson(std::vector<NetworkInfo> networks);

// Maps a WiFi disconnect reason code to "wrong-password", "not-found" or "timeout" (the default).
const char* connectFailureReason(uint8_t wifiReason);

// Validates the backend base URL typed on the setup page. Accepts exactly
//   "http://" <host> [":" <port>] ["/"]
// where <host> is a dotted-quad IPv4 literal (four 0..255 octets, no leading zeros) or a hostname
// (dot-separated labels of 1..63 letters, digits and hyphens, no label starting or ending with a
// hyphen), and <port> is 1..65535 in decimal digits. The whole input is at most 128 bytes. Only
// lowercase "http://"; no userinfo, path, query or fragment: a single trailing "/" is the only thing
// allowed after host[:port], and it is stripped. A host whose last label is all digits must be a
// valid IPv4 literal. On success writes the URL without the trailing slash to `normalized`;
// on failure leaves `normalized` untouched.
bool normalizeBackendUrl(const std::string& url, std::string& normalized);

// Parses POST /api/connect {"ssid","password","backend"}. ssid must be a non-empty string of at
// most 32 bytes; password must be a string of at most 64 bytes, and may be empty or absent (open
// network); backend is required, must be a string and must pass normalizeBackendUrl() (the
// normalized form is returned). ssid, password and backend are written only on success.
bool parseConnectRequest(const std::string& body, std::string& ssid, std::string& password,
                         std::string& backend);

// WPA/WPA2 personal passphrase rule: 8..63 bytes, or exactly 64 hex digits (a raw PSK).
bool isValidWpaPassphrase(const std::string& password);

// Whether `password` can possibly work for a network: an open network (secure == false) ignores it,
// a secured one needs isValidWpaPassphrase(). An empty password is therefore only valid for open networks.
bool wifiPasswordAcceptable(const std::string& password, bool secure);

}  // namespace dd
