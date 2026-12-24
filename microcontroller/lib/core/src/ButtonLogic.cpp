#include "ButtonLogic.h"

namespace dd {

ButtonEvent ButtonLogic::update(bool pressedRaw, uint32_t nowMs) {
    if (pressedRaw != lastRaw_) {
        lastRaw_ = pressedRaw;
        rawSince_ = nowMs;
    }

    if (pressedRaw != stable_ && nowMs - rawSince_ >= kDebounceMs) {
        stable_ = pressedRaw;
        if (stable_) {
            pressStart_ = rawSince_;  // the physical press began when the raw state flipped
            longFired_ = false;
            return ButtonEvent::None;
        }
        // Debounced release. The press length is measured up to the physical release.
        const uint32_t pressedFor = rawSince_ - pressStart_;
        if (!longFired_ && pressedFor < kShortMaxMs) return ButtonEvent::ShortPress;
        return ButtonEvent::None;
    }

    if (stable_ && !longFired_ && nowMs - pressStart_ >= kLongHoldMs) {
        longFired_ = true;
        return ButtonEvent::LongHold;
    }
    return ButtonEvent::None;
}

}  // namespace dd
