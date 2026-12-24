#pragma once
#include <cstdint>

namespace dd {

enum class LedMode { Setup, Connecting, Online, BackendUnreachable };

// Setup: 100 ms on / 100 ms off. Connecting: 500 / 500. Online: off except lit for 50 ms after
// lastAckMs when haveAck. BackendUnreachable: off. Unsigned maths (wraparound-safe).
bool ledLit(LedMode mode, uint32_t nowMs, uint32_t lastAckMs, bool haveAck);

}  // namespace dd
