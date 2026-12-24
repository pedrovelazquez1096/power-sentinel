#include "Watchdog.h"
#include <Arduino.h>

namespace watchdog {
namespace {
// Above the worst-case blocking heartbeat POST in normal mode: lwIP's DNS wait (15 s, if the backend
// was entered as a hostname) + 3 s connect + 3 s response.
constexpr uint32_t kTimeoutS = 30;
}  // namespace

// Core 2.0.17 starts the task watchdog at boot (5 s, panic) without subscribing loopTask, so init
// only changes the timeout. esp_task_wdt_add() returns ESP_ERR_INVALID_ARG if this task is already
// subscribed (enableLoopWDT()), which is just as good. Anything else is logged; the board still runs.
void start() {
    const esp_err_t initErr = esp_task_wdt_init(kTimeoutS, true);
    const esp_err_t addErr = esp_task_wdt_add(nullptr);
    if (initErr != ESP_OK || (addErr != ESP_OK && addErr != ESP_ERR_INVALID_ARG)) {
        Serial.printf("[wdt] could not arm the task watchdog (init %d, add %d)\n", initErr, addErr);
    }
}

}  // namespace watchdog
