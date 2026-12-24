#include "StatusLed.h"

namespace dd {

namespace {
constexpr uint32_t kSetupHalfPeriodMs = 100;
constexpr uint32_t kConnectingHalfPeriodMs = 500;
constexpr uint32_t kAckFlashMs = 50;

bool blink(uint32_t nowMs, uint32_t halfPeriodMs) { return (nowMs % (2 * halfPeriodMs)) < halfPeriodMs; }
}  // namespace

bool ledLit(LedMode mode, uint32_t nowMs, uint32_t lastAckMs, bool haveAck) {
    switch (mode) {
        case LedMode::Setup: return blink(nowMs, kSetupHalfPeriodMs);
        case LedMode::Connecting: return blink(nowMs, kConnectingHalfPeriodMs);
        case LedMode::Online: return haveAck && static_cast<uint32_t>(nowMs - lastAckMs) < kAckFlashMs;
        case LedMode::BackendUnreachable: return false;
    }
    return false;
}

}  // namespace dd
