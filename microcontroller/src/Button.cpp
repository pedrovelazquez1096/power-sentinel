#include "Button.h"
#include "ButtonLogic.h"
#include "Storage.h"

namespace button {
namespace {
constexpr uint8_t kPin = 0;
dd::ButtonLogic logic;
}  // namespace

void begin() {
    pinMode(kPin, INPUT_PULLUP);
}

void poll(uint32_t nowMs) {
    if (logic.update(digitalRead(kPin) == LOW, nowMs) == dd::ButtonEvent::LongHold) {
        Serial.println("[button] 10 s hold: erasing Wi-Fi and backend settings, restarting");
        if (!store::eraseAll()) {
            // Restart anyway: a reboot may clear a transient NVS fault, and the board must not hang here.
            Serial.println("[button] ERASE FAILED: NVS could not be cleared; the saved settings may still be used");
        }
        Serial.flush();
        ESP.restart();
    }
}

}  // namespace button
