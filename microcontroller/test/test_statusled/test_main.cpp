#include <unity.h>
#include "StatusLed.h"

void setUp() {}
void tearDown() {}

using dd::LedMode;
using dd::ledLit;

void test_setup_blinks_100_100() {
    TEST_ASSERT_TRUE(ledLit(LedMode::Setup, 0, 0, false));
    TEST_ASSERT_TRUE(ledLit(LedMode::Setup, 99, 0, false));
    TEST_ASSERT_FALSE(ledLit(LedMode::Setup, 100, 0, false));
    TEST_ASSERT_TRUE(ledLit(LedMode::Setup, 200, 0, false));
}

void test_connecting_blinks_500_500() {
    TEST_ASSERT_TRUE(ledLit(LedMode::Connecting, 0, 0, false));
    TEST_ASSERT_TRUE(ledLit(LedMode::Connecting, 499, 0, false));
    TEST_ASSERT_FALSE(ledLit(LedMode::Connecting, 500, 0, false));
    TEST_ASSERT_TRUE(ledLit(LedMode::Connecting, 1000, 0, false));
}

void test_online_flashes_50ms_after_ack() {
    TEST_ASSERT_TRUE(ledLit(LedMode::Online, 1000, 1000, true));
    TEST_ASSERT_TRUE(ledLit(LedMode::Online, 1049, 1000, true));
    TEST_ASSERT_FALSE(ledLit(LedMode::Online, 1050, 1000, true));
    TEST_ASSERT_FALSE(ledLit(LedMode::Online, 1000, 1000, false));
}

void test_online_wraparound() {
    TEST_ASSERT_TRUE(ledLit(LedMode::Online, 0x10, 0xFFFFFFF0u, true));
    TEST_ASSERT_FALSE(ledLit(LedMode::Online, 0x40, 0xFFFFFFF0u, true));
}

void test_backend_unreachable_never_lit() {
    TEST_ASSERT_FALSE(ledLit(LedMode::BackendUnreachable, 0, 0, true));
    TEST_ASSERT_FALSE(ledLit(LedMode::BackendUnreachable, 10, 10, true));
}

int main(int, char**) {
    UNITY_BEGIN();
    RUN_TEST(test_setup_blinks_100_100);
    RUN_TEST(test_connecting_blinks_500_500);
    RUN_TEST(test_online_flashes_50ms_after_ack);
    RUN_TEST(test_online_wraparound);
    RUN_TEST(test_backend_unreachable_never_lit);
    return UNITY_END();
}
