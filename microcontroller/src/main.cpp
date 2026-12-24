#include <Arduino.h>
#include <esp_mac.h>
#include <string>
#include "BoardId.h"
#include "Button.h"
#include "Heartbeat.h"
#include "Led.h"
#include "NormalMode.h"
#include "SetupMode.h"
#include "Storage.h"

namespace {

std::string gBoardId;

}  // namespace

void setup() {
#if ARDUINO_USB_CDC_ON_BOOT
    // Serial is the USB port. Until a serial monitor reads it, output waits in this buffer (the
    // core keeps the newest bytes), so the boot lines below still show when the monitor is opened
    // after the board has started, or reconnects after a reset. The core's default is 256 bytes.
    Serial.setTxBufferSize(2048);
#endif
    Serial.begin(115200);
#if ARDUINO_USB_CDC_ON_BOOT && defined(CORE_DEBUG_LEVEL) && CORE_DEBUG_LEVEL > 0
    Serial.setDebugOutput(true);  // the core's own log lines go to the USB port too, not to UART0
#endif

    // The STA base MAC straight from eFuse: valid before the Wi-Fi driver has been started.
    uint8_t mac[6] = {};
    esp_read_mac(mac, ESP_MAC_WIFI_STA);
    gBoardId = dd::boardIdFromMac(mac);
    Serial.printf("\nPower Sentinel board %s, firmware %s\n", gBoardId.c_str(), dd::kFwVersion);

    button::begin();
    led::begin();

    // Only a healthy NVS that holds no configuration starts setup mode (the open AP). An NVS error must
    // never do that (a board never falls back to setup on its own), so retry, then restart.
    String ssid, pass, backend;
    store::ConfigLoad loaded = store::ConfigLoad::Error;
    for (int attempt = 0; attempt < 3 && loaded == store::ConfigLoad::Error; ++attempt) {
        if (attempt > 0) delay(500);
        loaded = store::loadConfig(ssid, pass, backend);
        if (loaded == store::ConfigLoad::Error) Serial.printf("NVS open failed (attempt %d of 3)\n", attempt + 1);
    }
    if (loaded == store::ConfigLoad::Error) {
        Serial.println("NVS unavailable: restarting in 3 s (setup mode is NOT started)");
        Serial.flush();
        delay(3000);
        ESP.restart();
    }
    if (loaded == store::ConfigLoad::NotFound) {
        Serial.println("No saved configuration: entering setup mode");
        runSetupMode(gBoardId);  // never returns; polls the button itself
    }

    Serial.printf("Saved Wi-Fi \"%s\", backend %s: entering normal mode\n", ssid.c_str(), backend.c_str());
    runNormalMode(gBoardId, ssid, pass, backend);  // never returns; polls the button itself
}

// Never reached: runSetupMode() and runNormalMode() each run their own loop forever.
void loop() {}
