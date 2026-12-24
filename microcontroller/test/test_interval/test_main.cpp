#include <unity.h>
#include "IntervalClock.h"

void setUp() {}
void tearDown() {}

void test_not_due_before_period_due_at_period() {
    dd::IntervalClock c(2000);
    c.start(1000);
    TEST_ASSERT_FALSE(c.due(2999));
    TEST_ASSERT_TRUE(c.due(3000));
}

void test_late_poll_does_not_drift_the_schedule() {
    dd::IntervalClock c(2000);
    c.start(0);
    TEST_ASSERT_TRUE(c.due(2150));   // polled 150 ms late
    c.markDone(2150);
    TEST_ASSERT_FALSE(c.due(3999));  // next deadline is 4000, not 4150
    TEST_ASSERT_TRUE(c.due(4000));
}

void test_long_stall_reanchors_without_a_burst() {
    dd::IntervalClock c(2000);
    c.start(0);
    c.markDone(9000);                // more than one period behind
    TEST_ASSERT_FALSE(c.due(9000));
    TEST_ASSERT_FALSE(c.due(10999));
    TEST_ASSERT_TRUE(c.due(11000));
}

void test_wraparound() {
    dd::IntervalClock c(2000);
    c.start(0xFFFFFC00u);            // 1024 ms before the wrap
    TEST_ASSERT_FALSE(c.due(0x000002FFu));
    TEST_ASSERT_TRUE(c.due(0x000003E8u));  // 1024 + 1000 = 2024 ms elapsed
    c.markDone(0x000003E8u);
    TEST_ASSERT_FALSE(c.due(0x00000B9Fu));  // next deadline: start + 2 periods = 0xBA0
    TEST_ASSERT_TRUE(c.due(0x00000BA0u));
}

int main(int, char**) {
    UNITY_BEGIN();
    RUN_TEST(test_not_due_before_period_due_at_period);
    RUN_TEST(test_late_poll_does_not_drift_the_schedule);
    RUN_TEST(test_long_stall_reanchors_without_a_burst);
    RUN_TEST(test_wraparound);
    return UNITY_END();
}
