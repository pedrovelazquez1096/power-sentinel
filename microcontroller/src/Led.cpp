#include "Led.h"

namespace led {
namespace {
constexpr uint8_t kPin = 8;
bool gLit = false;
}  // namespace

void begin() {
    pinMode(kPin, OUTPUT);
    digitalWrite(kPin, HIGH);  // active low: HIGH = off
    gLit = false;
}

void update(dd::LedMode mode, uint32_t nowMs, uint32_t lastAckMs, bool haveAck) {
    const bool lit = dd::ledLit(mode, nowMs, lastAckMs, haveAck);
    if (lit == gLit) return;
    gLit = lit;
    digitalWrite(kPin, lit ? LOW : HIGH);
}

}  // namespace led
