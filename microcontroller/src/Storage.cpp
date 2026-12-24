#include "Storage.h"
#include <Preferences.h>

namespace store {
namespace {

constexpr const char* kNamespace = "lsd";
constexpr const char* kKeySsid = "ssid";
constexpr const char* kKeyPass = "pass";
constexpr const char* kKeyBackend = "backend";

}  // namespace

ConfigLoad loadConfig(String& ssid, String& pass, String& backend) {
    Preferences prefs;
    // Opened read-write even for reads: a read-only open fails (and logs) when the namespace
    // does not exist yet, which is the normal state of a fresh board.
    if (!prefs.begin(kNamespace, false)) return ConfigLoad::Error;
    String s = prefs.getString(kKeySsid, "");
    String p = prefs.getString(kKeyPass, "");
    String b = prefs.getString(kKeyBackend, "");
    prefs.end();
    // saveConfig() writes the SSID last, so an SSID without a backend URL cannot come from a save that
    // was cut short; it is still incomplete, so the board goes back to setup rather than run without
    // anywhere to send heartbeats.
    if (s.isEmpty() || b.isEmpty()) return ConfigLoad::NotFound;
    ssid = s;
    pass = p;
    backend = b;
    return ConfigLoad::Found;
}

bool saveConfig(const String& ssid, const String& pass, const String& backend) {
    if (ssid.isEmpty() || backend.isEmpty()) return false;
    Preferences prefs;
    if (!prefs.begin(kNamespace, false)) return false;
    // Password and backend first, SSID last: loadConfig() treats a stored SSID as "configuration
    // exists", so the SSID is the commit marker and a power cut in between never leaves an SSID
    // without its password or backend. putString() returns 0 both for an empty string and for a
    // failure, so every write is verified by reading it back.
    bool ok = true;
    if (pass.isEmpty()) prefs.remove(kKeyPass);  // a missing key reads back as ""
    else ok = prefs.putString(kKeyPass, pass) == pass.length();
    ok = ok && prefs.getString(kKeyPass, "") == pass;
    if (ok) ok = prefs.putString(kKeyBackend, backend) == backend.length() && prefs.getString(kKeyBackend, "") == backend;
    if (ok) ok = prefs.putString(kKeySsid, ssid) == ssid.length() && prefs.getString(kKeySsid, "") == ssid;
    prefs.end();
    return ok;
}

bool eraseAll() {
    Preferences prefs;
    if (!prefs.begin(kNamespace, false)) return false;
    const bool ok = prefs.clear();
    prefs.end();
    return ok;
}

}  // namespace store
