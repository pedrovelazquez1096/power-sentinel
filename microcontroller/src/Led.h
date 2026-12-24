#pragma once
#include <Arduino.h>
#include "StatusLed.h"

// On-board status LED on GPIO8, active LOW (lit when the pin is driven low). The pattern for each
// mode is decided by dd::ledLit() (lib/core/src/StatusLed.h).
namespace led {

void begin();  // pin as output, LED off

// Call on every loop pass. Writes the pin only when the LED should change.
void update(dd::LedMode mode, uint32_t nowMs, uint32_t lastAckMs, bool haveAck);

}  // namespace led
