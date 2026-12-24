#include <unity.h>
#include "ButtonLogic.h"

void setUp() {}
void tearDown() {}

using dd::ButtonEvent;
using dd::ButtonLogic;

// Feeds a constant raw state every 10 ms over [from, to] and returns the events seen.
static int countEvents(ButtonLogic& b, bool pressed, uint32_t from, uint32_t to,
                       ButtonEvent want, uint32_t base = 0) {
    int n = 0;
    for (uint32_t t = from; t <= to; t += 10) {
        if (b.update(pressed, base + t) == want) n++;
    }
    return n;
}

void test_short_press_emits_on_release() {
    ButtonLogic b;
    TEST_ASSERT_EQUAL(0, (int)b.update(false, 0));
    TEST_ASSERT_EQUAL(0, countEvents(b, true, 0, 400, ButtonEvent::ShortPress));
    TEST_ASSERT_TRUE(b.isPressed());
    // Released at t=410 (physically); the debounced release is accepted 30 ms later.
    TEST_ASSERT_EQUAL(1, countEvents(b, false, 410, 600, ButtonEvent::ShortPress));
    TEST_ASSERT_FALSE(b.isPressed());
    TEST_ASSERT_EQUAL(0, countEvents(b, false, 610, 2000, ButtonEvent::ShortPress));
}

void test_short_press_is_emitted_exactly_at_the_release_update() {
    ButtonLogic b;
    b.update(true, 0);
    b.update(true, 30);
    b.update(true, 400);
    TEST_ASSERT_EQUAL(0, (int)b.update(false, 405));
    TEST_ASSERT_EQUAL(0, (int)b.update(false, 434));
    TEST_ASSERT_EQUAL(1, (int)b.update(false, 435));
    TEST_ASSERT_EQUAL(0, (int)b.update(false, 500));
}

void test_bounce_is_ignored() {
    ButtonLogic b;
    for (uint32_t t = 0; t <= 25; t += 5) {
        TEST_ASSERT_EQUAL(0, (int)b.update((t / 5) % 2 == 0, t));
    }
    TEST_ASSERT_FALSE(b.isPressed());
    TEST_ASSERT_EQUAL(0, (int)b.update(false, 100));
}

void test_long_hold_emits_once_at_10s() {
    ButtonLogic b;
    int shorts = 0, longs = 0;
    for (uint32_t t = 0; t <= 9990; t += 10) {
        ButtonEvent e = b.update(true, t);
        if (e == ButtonEvent::LongHold) longs++;
        if (e == ButtonEvent::ShortPress) shorts++;
    }
    TEST_ASSERT_EQUAL(0, longs);
    TEST_ASSERT_EQUAL(ButtonEvent::LongHold, b.update(true, 10000));
    TEST_ASSERT_EQUAL(ButtonEvent::None, b.update(true, 10010));
    TEST_ASSERT_EQUAL(ButtonEvent::None, b.update(true, 20000));
    TEST_ASSERT_EQUAL(ButtonEvent::None, b.update(false, 20010));
    TEST_ASSERT_EQUAL(ButtonEvent::None, b.update(false, 20100));
    TEST_ASSERT_EQUAL(0, shorts);
    TEST_ASSERT_FALSE(b.isPressed());
}

void test_press_between_1s_and_10s_emits_nothing() {
    ButtonLogic b;
    b.update(false, 0);
    TEST_ASSERT_EQUAL(0, countEvents(b, true, 10, 3000, ButtonEvent::ShortPress));
    uint32_t t = 3010;
    int events = 0;
    for (; t <= 3300; t += 10) {
        if (b.update(false, t) != ButtonEvent::None) events++;
    }
    TEST_ASSERT_EQUAL(0, events);
    TEST_ASSERT_FALSE(b.isPressed());
}

void test_uint32_wraparound() {
    ButtonLogic b;
    const uint32_t base = 0xFFFFFF00u;
    b.update(false, base);
    int shorts = 0;
    // press from base+10 .. base+210 (crosses the 2^32 boundary), release afterwards
    for (uint32_t d = 10; d <= 210; d += 10) {
        if (b.update(true, base + d) == ButtonEvent::ShortPress) shorts++;
    }
    TEST_ASSERT_TRUE(b.isPressed());
    TEST_ASSERT_EQUAL_UINT32(200, b.heldMs(base + 210));
    for (uint32_t d = 220; d <= 400; d += 10) {
        if (b.update(false, base + d) == ButtonEvent::ShortPress) shorts++;
    }
    TEST_ASSERT_EQUAL(1, shorts);
}

void test_long_hold_across_wraparound() {
    ButtonLogic b;
    const uint32_t base = 0xFFFFF000u;
    int longs = 0;
    b.update(false, base);
    for (uint32_t d = 10; d <= 10100; d += 10) {
        if (b.update(true, base + d) == ButtonEvent::LongHold) longs++;
    }
    TEST_ASSERT_EQUAL(1, longs);
}

void test_held_ms() {
    ButtonLogic b;
    TEST_ASSERT_EQUAL_UINT32(0, b.heldMs(500));
    b.update(true, 100);
    b.update(true, 130);
    TEST_ASSERT_EQUAL_UINT32(400, b.heldMs(500));
    b.update(false, 600);
    b.update(false, 630);
    TEST_ASSERT_EQUAL_UINT32(0, b.heldMs(700));
}

// Press lasts `pressMs` (raw edge to raw edge); returns the event emitted at the debounced release.
static ButtonEvent releaseEventAfter(uint32_t pressMs) {
    ButtonLogic b;
    b.update(false, 0);
    b.update(true, 0);
    b.update(true, 30);
    b.update(true, pressMs - 1);
    ButtonEvent first = b.update(false, pressMs);
    ButtonEvent second = b.update(false, pressMs + ButtonLogic::kDebounceMs);
    TEST_ASSERT_EQUAL(ButtonEvent::None, first);
    return second;
}

void test_press_of_999ms_is_short() {
    TEST_ASSERT_EQUAL(ButtonEvent::ShortPress, releaseEventAfter(999));
}

void test_press_of_exactly_1000ms_is_not_short() {
    TEST_ASSERT_EQUAL(ButtonEvent::None, releaseEventAfter(1000));
}

int main(int, char**) {
    UNITY_BEGIN();
    RUN_TEST(test_short_press_emits_on_release);
    RUN_TEST(test_short_press_is_emitted_exactly_at_the_release_update);
    RUN_TEST(test_bounce_is_ignored);
    RUN_TEST(test_long_hold_emits_once_at_10s);
    RUN_TEST(test_press_between_1s_and_10s_emits_nothing);
    RUN_TEST(test_uint32_wraparound);
    RUN_TEST(test_long_hold_across_wraparound);
    RUN_TEST(test_held_ms);
    RUN_TEST(test_press_of_999ms_is_short);
    RUN_TEST(test_press_of_exactly_1000ms_is_not_short);
    return UNITY_END();
}
