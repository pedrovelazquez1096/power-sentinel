#pragma once
#include <cstdint>

namespace dd {

// Fixed-rate schedule on a millisecond clock (unsigned maths, safe across uint32_t wraparound).
// markDone() advances the deadline by one period instead of restarting from "now", so the rate does
// not drift with how late the caller polled. If the caller has fallen more than one period behind
// (a long stall) it re-anchors on `nowMs`, so it never fires a burst of catch-up ticks.
class IntervalClock {
public:
    explicit IntervalClock(uint32_t periodMs) : period_(periodMs) {}

    void start(uint32_t nowMs) { last_ = nowMs; }
    bool due(uint32_t nowMs) const { return nowMs - last_ >= period_; }
    // Call after handling a tick that was due at `nowMs`.
    void markDone(uint32_t nowMs) {
        last_ += period_;
        if (nowMs - last_ >= period_) last_ = nowMs;
    }

private:
    uint32_t period_;
    uint32_t last_ = 0;
};

}  // namespace dd
