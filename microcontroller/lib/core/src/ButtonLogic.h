#pragma once
#include <cstdint>

namespace dd {

enum class ButtonEvent { None, ShortPress, LongHold };

// Debounced push-button state machine. Pure logic: the caller samples the pin and feeds
// `pressedRaw` (true = physically pressed, i.e. the GPIO reads LOW) with a millisecond clock.
// All time maths uses unsigned subtraction, so it is safe across the uint32_t wraparound.
class ButtonLogic {
public:
    static constexpr uint32_t kDebounceMs = 30;
    static constexpr uint32_t kShortMaxMs = 1000;
    static constexpr uint32_t kLongHoldMs = 10000;

    // ShortPress: emitted when a debounced release is accepted after a press shorter than kShortMaxMs
    // (strictly: a press of exactly kShortMaxMs emits nothing).
    // LongHold: emitted once, at the first update where the press has lasted >= kLongHoldMs.
    // A press that produced LongHold, or lasted from kShortMaxMs up to kLongHoldMs, emits
    // nothing on release.
    ButtonEvent update(bool pressedRaw, uint32_t nowMs);

    // Debounced state.
    bool isPressed() const { return stable_; }
    // Time since the press began (0 when not pressed).
    uint32_t heldMs(uint32_t nowMs) const { return stable_ ? nowMs - pressStart_ : 0; }

private:
    bool stable_ = false;       // debounced state
    bool lastRaw_ = false;      // raw state at the previous update
    uint32_t rawSince_ = 0;     // when the raw state last changed
    uint32_t pressStart_ = 0;   // when the raw press that became stable began
    bool longFired_ = false;
};

}  // namespace dd
