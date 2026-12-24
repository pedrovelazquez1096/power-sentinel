#pragma once
#include <cstdint>

namespace dd {

// Exponential retry delay for the Wi-Fi reconnect: 1 s, 2 s, 4 s, 8 s, then capped at 15 s.
// The cap is kept short so the board rejoins soon after the access point is back: the backend
// shuts the servers down after 3.5 minutes of heartbeat silence by default (OUTAGE_AFTER +
// SHUTDOWN_AFTER).
// next() returns the delay to wait before the next attempt and doubles it for the one after;
// reset() (after a successful connection) starts the schedule again at 1 s.
class RetryBackoff {
public:
    static constexpr uint32_t kFirstMs = 1000;
    static constexpr uint32_t kMaxMs = 15000;

    uint32_t next() {
        const uint32_t d = current_;
        current_ = current_ >= kMaxMs / 2 ? kMaxMs : current_ * 2;
        return d;
    }
    void reset() { current_ = kFirstMs; }

private:
    uint32_t current_ = kFirstMs;
};

}  // namespace dd
