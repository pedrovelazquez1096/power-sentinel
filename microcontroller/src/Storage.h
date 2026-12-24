#pragma once
#include <Arduino.h>

// Persistent settings in NVS (Preferences namespace "lsd"): "ssid", "pass" and "backend".
namespace store {

enum class ConfigLoad {
    Found,     // a non-empty SSID and a non-empty backend URL are stored (`pass` may be empty: open network)
    NotFound,  // NVS is healthy but holds no complete configuration: fresh board or after a reset
    Error,     // NVS could not be opened: NOT the same as "no configuration" (never start setup mode for it)
};
// Writes the outputs only when Found.
ConfigLoad loadConfig(String& ssid, String& pass, String& backend);

// Writes the password, then the backend URL, then the SSID as the commit marker, and verifies each by
// reading it back. Returns false if anything failed (the caller must not treat the settings as saved).
bool saveConfig(const String& ssid, const String& pass, const String& backend);

// Wipes the whole namespace: Wi-Fi credentials and backend URL. False if NVS could not be opened or
// cleared (the settings may still be there).
bool eraseAll();

}  // namespace store
