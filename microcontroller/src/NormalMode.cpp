#include "NormalMode.h"
#include <HTTPClient.h>
#include <WiFi.h>
#include <WiFiClient.h>
#include "BoardId.h"
#include "Button.h"
#include "Heartbeat.h"
#include "IntervalClock.h"
#include "Led.h"
#include "StatusLed.h"
#include "Watchdog.h"
#include "WifiLink.h"

namespace {

constexpr uint32_t kHeartbeatPeriodMs = 5000;
constexpr uint16_t kHttpConnectTimeoutMs = 3000;  // the core default is 5 s
constexpr uint16_t kHttpTimeoutMs = 3000;         // the core default is 5 s
constexpr uint8_t kReasonAssocLeave = 8;          // WIFI_REASON_ASSOC_LEAVE: our own WiFi.disconnect()

std::string gBoardId;
std::string gHost;
String gSsid, gPass;
String gHeartbeatUrl;

// ---- Wi-Fi link ------------------------------------------------------------------------------

dd::WifiLink gLink;  // decides when attempts begin and are aborted; see WifiLink.h

// Written only by the Wi-Fi event task, read by loop(): single aligned stores. A counter rather than
// a flag, so loop() never clears it and a failure reported while loop() reads it is not lost.
volatile uint32_t gStaFailures = 0;
volatile uint8_t gStaReason = 0;
uint32_t gStaFailuresSeen = 0;

// Starts one attempt; false when the call could not start it. Only a configuring attempt passes the
// credentials. Every later one is WiFi.reconnect() (esp_wifi_disconnect + esp_wifi_connect), because
// both WiFi.begin() overloads skip esp_wifi_connect() while WiFi.status() reads WL_CONNECTED, and the
// core leaves it there after an AUTH_EXPIRE deauth (WiFiGeneric.cpp, STA_DISCONNECTED handler).
bool beginAttempt(bool configure) {
    Serial.printf("[wifi] connecting to \"%s\"\n", gSsid.c_str());
    if (!configure) return WiFi.reconnect();
    return WiFi.begin(gSsid.c_str(), gPass.isEmpty() ? nullptr : gPass.c_str()) != WL_CONNECT_FAILED;
}

// Whether the station holds an IP. Not WiFi.status() == WL_CONNECTED: the core leaves that stale
// after an AUTH_EXPIRE deauth. STA_HAS_IP_BIT is set on GOT_IP and cleared on every STA_DISCONNECTED
// and STA_LOST_IP, whatever the reason.
bool stationHasIp() { return (WiFi.getStatusBits() & STA_HAS_IP_BIT) != 0; }

// Logs and performs one Step of the link.
void performStep(const dd::WifiLink::Step& s, uint32_t now, uint8_t reason) {
    using Event = dd::WifiLink::Event;
    switch (s.event) {
        case Event::None:
        case Event::Retry:  // beginAttempt() logs it
            break;
        case Event::Connected:
            Serial.printf("[wifi] connected, ip %s\n", WiFi.localIP().toString().c_str());
            break;
        case Event::Lost:
            Serial.println("[wifi] connection lost");
            break;
        case Event::Failed:
            Serial.printf("[wifi] attempt failed: %u %s\n", reason,
                          WiFi.disconnectReasonName(static_cast<wifi_err_reason_t>(reason)));
            break;
        case Event::TimedOut:
            Serial.println("[wifi] attempt timed out");
            break;
        case Event::StrayFailure:
            Serial.println("[wifi] stopped a reconnect the core started on its own");
            break;
        case Event::BeginFailed:
            Serial.println("[wifi] could not start the attempt");
            break;
    }
    // The core's auto-reconnect has already restarted a failed or lost attempt inside its event
    // handler. WiFi.disconnect(false) stops it with ASSOC_LEAVE, which the core never retries and our
    // callback ignores, so only our backoff decides when the next attempt starts.
    if (s.abort) WiFi.disconnect(false);
    if (s.retryInMs != 0) {
        Serial.printf("[wifi] retrying in %lu s\n", static_cast<unsigned long>(s.retryInMs / 1000));
    }
    if (s.begin) {
        const dd::WifiLink::Step b = gLink.attemptBegun(now, beginAttempt(s.configure));
        if (b.event != Event::None) performStep(b, now, reason);  // never asks to begin again
    }
}

void serviceWifi(uint32_t now) {
    const uint32_t failures = gStaFailures;
    const bool failed = failures != gStaFailuresSeen;
    gStaFailuresSeen = failures;
    performStep(gLink.poll(now, stationHasIp(), failed), now, gStaReason);
}

// ---- heartbeat -------------------------------------------------------------------------------

dd::IntervalClock gBeat(kHeartbeatPeriodMs);
bool gHadIp = false;      // whether the station held an IP on the previous pass
uint32_t gSeq = 1;        // seq of the next heartbeat; the first one after boot is 1
dd::LedMode gMode = dd::LedMode::Connecting;
uint32_t gLastAck = 0;    // when the last 2xx arrived
bool gHaveAck = false;

// One POST; true on a 2xx. Blocks for up to ~6 s (connect + response timeouts), plus DNS if the
// backend was entered as a hostname.
bool sendHeartbeat() {
    const uint32_t seq = gSeq++;
    const std::string body = dd::heartbeatJson(gBoardId, millis(), WiFi.RSSI(), seq);
    WiFiClient client;  // declared first: must outlive `http`
    HTTPClient http;
    http.setConnectTimeout(kHttpConnectTimeoutMs);
    http.setTimeout(kHttpTimeoutMs);
    int code = HTTPC_ERROR_CONNECTION_REFUSED;
    if (http.begin(client, gHeartbeatUrl)) {
        http.addHeader("Content-Type", "application/json");
        code = http.POST(String(body.c_str()));
    } else {
        Serial.printf("[hb] could not parse the URL %s\n", gHeartbeatUrl.c_str());
    }
    http.end();
    Serial.printf("[hb] seq=%lu code=%d\n", static_cast<unsigned long>(seq), code);
    return code >= 200 && code < 300;
}

void serviceHeartbeat(uint32_t now) {
    if (!stationHasIp()) {
        gHadIp = false;
        gMode = dd::LedMode::Connecting;
        return;
    }
    if (!gHadIp) {
        // (Re)connected: the first heartbeat goes out now rather than 5 s later, keeping the gap the
        // backend sees after a reboot or a Wi-Fi drop as short as possible.
        gHadIp = true;
        gBeat.start(now - kHeartbeatPeriodMs);
    }
    if (!gBeat.due(now)) return;
    if (sendHeartbeat()) {
        gLastAck = millis();  // after the POST, so the LED flash is not swallowed by its duration
        gHaveAck = true;
        gMode = dd::LedMode::Online;
    } else {
        gMode = dd::LedMode::BackendUnreachable;
    }
    gBeat.markDone(now);
}

}  // namespace

void runNormalMode(const std::string& boardId, const String& ssid, const String& pass, const String& backend) {
    watchdog::start();
    gBoardId = boardId;
    gHost = dd::hostName(boardId);
    gSsid = ssid;
    gPass = pass;
    gHeartbeatUrl = String(dd::heartbeatUrl(std::string(backend.c_str(), backend.length())).c_str());
    Serial.printf("[hb] every %lu s to %s\n", static_cast<unsigned long>(kHeartbeatPeriodMs / 1000),
                  gHeartbeatUrl.c_str());

    WiFi.onEvent(
        [](arduino_event_id_t, arduino_event_info_t info) {
            const uint8_t reason = info.wifi_sta_disconnected.reason;
            if (reason == kReasonAssocLeave) return;  // our own disconnect, not a failure
            gStaReason = reason;  // record only; loop() decides
            gStaFailures = gStaFailures + 1;
        },
        ARDUINO_EVENT_WIFI_STA_DISCONNECTED);

    WiFi.persistent(false);  // the credentials live in store::, never in the Wi-Fi driver's own NVS
    WiFi.setHostname(gHost.c_str());
    WiFi.mode(WIFI_STA);
    WiFi.setSleep(false);  // wall-powered: no need for modem sleep, which delays traffic by up to a DTIM interval
    WiFi.setAutoReconnect(true);

    const uint32_t start = millis();
    performStep(gLink.start(start), start, 0);

    for (;;) {
        watchdog::feed();
        const uint32_t now = millis();
        button::poll(now);  // a 10 s hold erases everything and restarts; works in this mode too
        serviceWifi(now);
        serviceHeartbeat(now);
        // millis(), not `now`: gLastAck is taken after the POST, which may have run in this pass.
        led::update(gMode, millis(), gLastAck, gHaveAck);
        delay(2);
    }
}
