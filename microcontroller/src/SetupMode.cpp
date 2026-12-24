#include "SetupMode.h"
#include <Arduino.h>
#include <ArduinoJson.h>
#include <DNSServer.h>
#include <WebServer.h>
#include <WiFi.h>
#include <esp_wifi.h>
#include <cstring>
#include <vector>
#include "BoardId.h"
#include "Button.h"
#include "Led.h"
#include "SetupApi.h"
#include "SetupPage.h"
#include "Storage.h"
#include "Watchdog.h"

namespace {

constexpr uint32_t kConnectTimeoutMs = 20000;   // give up on a connection attempt after 20 s
constexpr uint32_t kRestartDelayMs = 8000;      // keep serving "connected" this long, then restart
constexpr uint32_t kBeginDelayMs = 300;         // let the 202 reply leave before the AP changes channel
constexpr uint32_t kScanCacheMaxAgeMs = 60000;  // a cached scan older than this is redone on request
// {"ssid"<=32,"password"<=64,"backend"<=128} bytes plus JSON escaping: even with every SSID and
// password byte sent as \uXXXX (6x) and every backend "/" as "\/", the body stays under 900 bytes.
constexpr size_t kMaxConnectBody = 1024;

enum class ConnState { Idle, Connecting, Connected, Failed };

WebServer server(80);
DNSServer dns;

std::string gApName;
String gHomeUrl;
uint8_t gApChannel = 1;

// Scan cache. gNets is kept across rescans so /api/connect can still look up a channel.
std::vector<dd::NetworkInfo> gNets;
bool gHaveCache = false;   // gNets is a complete, fresh result that may be served
bool gScanning = false;    // an async scan is in flight
uint32_t gScanAt = 0;

// Connection state machine.
ConnState gConn = ConnState::Idle;
std::string gSsid, gPass;
std::string gBackend;           // normalized by parseConnectRequest()
uint8_t gChannel = 0;           // channel of the chosen network, 0 = unknown
bool gBeginIssued = false;
uint32_t gBeginDueAt = 0;       // when WiFi.begin() may run (after the 202 has been sent)
uint32_t gAttemptStartedAt = 0;
uint32_t gConnectedAt = 0;
const char* gFailReason = "timeout";
String gIp;

// Written from the Wi-Fi event task, read from loop(). A single aligned 16-bit store.
volatile int16_t gDisconnectReason = -1;

bool isFuture(uint32_t now, uint32_t due) { return static_cast<int32_t>(now - due) < 0; }

// ---- scanning -------------------------------------------------------------------------------

void collectScan() {
    const int16_t n = WiFi.scanComplete();
    gNets.clear();
    for (int16_t i = 0; i < n; ++i) {
        dd::NetworkInfo info;
        info.ssid = WiFi.SSID(i).c_str();
        info.rssi = WiFi.RSSI(i);
        info.secure = WiFi.encryptionType(i) != WIFI_AUTH_OPEN;
        info.channel = static_cast<uint8_t>(WiFi.channel(i));
        gNets.push_back(std::move(info));
    }
    WiFi.scanDelete();
    gScanning = false;
    gHaveCache = true;
    gScanAt = millis();
}

void startScan() {
    gHaveCache = false;
    gScanning = WiFi.scanNetworks(true) != WIFI_SCAN_FAILED;
}

void sendJson(int code, const String& body) {
    server.sendHeader("Cache-Control", "no-store");
    server.send(code, "application/json", body);
}

void handleScan() {
    const uint32_t now = millis();
    const bool refresh = server.hasArg("refresh") && server.arg("refresh") == "1";

    if (gScanning) {
        const int16_t c = WiFi.scanComplete();
        if (c >= 0) collectScan();
        else if (c == WIFI_SCAN_FAILED) gScanning = false;
    }
    // A scan hops channels, which would break a connection attempt in progress: never start one then.
    const bool locked = gConn == ConnState::Connecting || gConn == ConnState::Connected;
    const bool stale = gHaveCache && now - gScanAt > kScanCacheMaxAgeMs;
    if (!locked && !gScanning && (refresh || stale || !gHaveCache)) startScan();

    if (gHaveCache) {
        const std::string json = dd::scanResultsJson(gNets);
        sendJson(200, String(json.c_str()));
    } else {
        sendJson(202, F("{\"status\":\"scanning\"}"));
    }
}

// ---- connecting -----------------------------------------------------------------------------

// Strongest cached scan entry for `ssid`, or nullptr if it was not in the last scan.
const dd::NetworkInfo* findNetwork(const std::string& ssid) {
    const dd::NetworkInfo* best = nullptr;
    for (const auto& n : gNets) {
        if (n.ssid == ssid && (best == nullptr || n.rssi > best->rssi)) best = &n;
    }
    return best;
}

void failAttempt(const char* reason) {
    Serial.printf("[setup] connect failed: %s\n", reason);
    WiFi.disconnect(false);  // stop the automatic reconnect attempts; the AP stays up
    gFailReason = reason;
    gConn = ConnState::Failed;
}

void handleConnect() {
    if (gConn == ConnState::Connecting || gConn == ConnState::Connected) {
        sendJson(409, F("{\"status\":\"busy\"}"));
        return;
    }
    const String body = server.arg("plain");
    std::string ssid, pass, backend;
    // An invalid request (including a backend URL that does not validate) is refused here, before
    // anything touches the Wi-Fi; the page shows "Check the backend address" for a 400.
    if (body.length() == 0 || body.length() > kMaxConnectBody ||
        !dd::parseConnectRequest(std::string(body.c_str(), body.length()), ssid, pass, backend)) {
        Serial.println("[setup] connect request rejected (400)");
        sendJson(400, F("{\"error\":\"bad-request\"}"));
        return;
    }
    gSsid = std::move(ssid);
    gPass = std::move(pass);
    gBackend = std::move(backend);
    const dd::NetworkInfo* net = findNetwork(gSsid);
    gChannel = net ? net->channel : 0;
    gDisconnectReason = -1;
    gBeginIssued = false;
    Serial.printf("[setup] connect requested: \"%s\" (channel %u), backend %s\n", gSsid.c_str(), gChannel,
                  gBackend.c_str());

    // A password that cannot possibly work (empty or too short for a secured network) would only
    // surface as a 20 s timeout. Fail at once with the reason the page shows for a bad password.
    // For a network missing from the cache the security is unknown: an empty password is let through
    // (it may be an open network), a non-empty one must still be well-formed.
    const bool acceptable = net ? dd::wifiPasswordAcceptable(gPass, net->secure)
                                : (gPass.empty() || dd::isValidWpaPassphrase(gPass));
    if (!acceptable) {
        failAttempt("wrong-password");
        sendJson(202, F("{\"status\":\"connecting\"}"));  // the page then reads the failure from /status
        return;
    }
    if (net && !net->secure) gPass.clear();  // an open network ignores any password
    gBeginDueAt = millis() + kBeginDelayMs;
    gConn = ConnState::Connecting;
    sendJson(202, F("{\"status\":\"connecting\"}"));
}

void handleConnectStatus() {
    // "ssid" lets a freshly loaded page (after a reload or a dropped connection) print the result.
    JsonDocument doc;
    switch (gConn) {
        case ConnState::Idle: doc["status"] = "idle"; break;
        case ConnState::Connecting:
            doc["status"] = "connecting";
            doc["ssid"] = gSsid;
            break;
        case ConnState::Connected:
            doc["status"] = "connected";
            doc["ip"] = gIp;
            doc["ssid"] = gSsid;
            break;
        case ConnState::Failed:
            doc["status"] = "failed";
            doc["reason"] = gFailReason;
            doc["ssid"] = gSsid;
            break;
    }
    String out;
    serializeJson(doc, out);
    sendJson(200, out);
}

void beginAttempt(uint32_t now) {
    // The ESP32 has one radio: the AP must already sit on the target's channel, or the phone
    // would lose the AP while the station side is tuned elsewhere.
    if (gScanning) {
        esp_wifi_scan_stop();
        WiFi.scanDelete();
        gScanning = false;
    }
    if (gChannel != 0 && gChannel != gApChannel) {
        WiFi.softAP(gApName.c_str(), nullptr, gChannel);
        gApChannel = gChannel;
    }
    gDisconnectReason = -1;
    gAttemptStartedAt = now;
    gBeginIssued = true;
    // WL_CONNECT_FAILED means the driver rejected the arguments themselves (before any radio activity).
    if (WiFi.begin(gSsid.c_str(), gPass.empty() ? nullptr : gPass.c_str()) == WL_CONNECT_FAILED) {
        failAttempt("wrong-password");
    }
}

void serviceConnection(uint32_t now) {
    if (gConn == ConnState::Connecting) {
        if (!gBeginIssued) {
            if (!isFuture(now, gBeginDueAt)) beginAttempt(now);
            return;
        }
        if (WiFi.status() == WL_CONNECTED) {
            gIp = WiFi.localIP().toString();
            if (!store::saveConfig(String(gSsid.c_str()), String(gPass.c_str()), String(gBackend.c_str()))) {
                Serial.println("[setup] could not save the settings to NVS");
                failAttempt("timeout");
                return;
            }
            Serial.printf("[setup] connected to \"%s\", ip %s; restarting in 8 s\n", gSsid.c_str(), gIp.c_str());
            gConnectedAt = now;
            gConn = ConnState::Connected;
            return;
        }
        // Fail fast on a definitive reason; anything else (transient or unknown) waits for the timeout.
        const int16_t reason = gDisconnectReason;
        if (reason >= 0) {
            const char* mapped = dd::connectFailureReason(static_cast<uint8_t>(reason));
            if (strcmp(mapped, "timeout") != 0) {
                failAttempt(mapped);
                return;
            }
        }
        if (now - gAttemptStartedAt >= kConnectTimeoutMs) failAttempt("timeout");
    } else if (gConn == ConnState::Connected) {
        if (now - gConnectedAt >= kRestartDelayMs) {
            Serial.println("[setup] restarting into normal mode");
            Serial.flush();
            ESP.restart();
        }
    }
}

// ---- pages ----------------------------------------------------------------------------------

void handleRoot() {
    server.sendHeader("Cache-Control", "no-store");
    server.send_P(200, "text/html", kSetupPage);
}

// Captive-portal probes (and any unknown path) are bounced to the setup page.
void handleRedirect() {
    server.sendHeader("Location", gHomeUrl, true);
    server.sendHeader("Cache-Control", "no-store");
    server.send(302, "text/plain", "");
}

}  // namespace

void runSetupMode(const std::string& boardId) {
    watchdog::start();
    gApName = dd::deviceName(boardId);
    const std::string host = dd::hostName(boardId);

    WiFi.onEvent(
        [](arduino_event_id_t, arduino_event_info_t info) {
            gDisconnectReason = info.wifi_sta_disconnected.reason;  // record only; loop() decides
        },
        ARDUINO_EVENT_WIFI_STA_DISCONNECTED);

    WiFi.persistent(false);  // credentials are stored by store::saveConfig, never by the Wi-Fi driver
    WiFi.setHostname(host.c_str());
    WiFi.mode(WIFI_AP_STA);
    WiFi.setSleep(false);
    WiFi.softAP(gApName.c_str());  // open network
    gApChannel = 1;
    gHomeUrl = "http://" + WiFi.softAPIP().toString() + "/";

    dns.setErrorReplyCode(DNSReplyCode::NoError);
    dns.start(53, "*", WiFi.softAPIP());

    server.on("/", HTTP_GET, handleRoot);
    server.on("/api/scan", HTTP_GET, handleScan);
    server.on("/api/connect", HTTP_POST, handleConnect);
    server.on("/api/connect/status", HTTP_GET, handleConnectStatus);
    for (const char* path : {"/generate_204", "/gen_204", "/hotspot-detect.html", "/connecttest.txt",
                             "/ncsi.txt", "/redirect", "/fwlink"}) {
        server.on(path, HTTP_ANY, handleRedirect);
    }
    server.onNotFound(handleRedirect);
    server.begin();

    Serial.printf("[setup] open AP \"%s\" at %s\n", gApName.c_str(), WiFi.softAPIP().toString().c_str());

    for (;;) {
        watchdog::feed();
        const uint32_t now = millis();
        button::poll(now);  // a 10 s hold erases everything and restarts; works in this mode too
        led::update(dd::LedMode::Setup, now, 0, false);
        dns.processNextRequest();
        server.handleClient();
        serviceConnection(now);
        delay(2);
    }
}
