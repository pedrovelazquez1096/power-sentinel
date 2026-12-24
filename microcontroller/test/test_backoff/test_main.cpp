#include <unity.h>
#include "RetryBackoff.h"

void setUp() {}
void tearDown() {}

using dd::RetryBackoff;

void test_doubles_from_one_second_and_caps_at_fifteen() {
    RetryBackoff b;
    const uint32_t expected[] = {1000, 2000, 4000, 8000, 15000, 15000, 15000};
    for (uint32_t e : expected) TEST_ASSERT_EQUAL_UINT32(e, b.next());
}

void test_reset_starts_again_at_one_second() {
    RetryBackoff b;
    for (int i = 0; i < 10; ++i) b.next();
    b.reset();
    TEST_ASSERT_EQUAL_UINT32(1000, b.next());
    TEST_ASSERT_EQUAL_UINT32(2000, b.next());
}

void test_stays_capped_after_many_failures() {
    RetryBackoff b;
    for (int i = 0; i < 1000; ++i) TEST_ASSERT_TRUE(b.next() <= RetryBackoff::kMaxMs);
    TEST_ASSERT_EQUAL_UINT32(15000, b.next());
}

int main(int, char**) {
    UNITY_BEGIN();
    RUN_TEST(test_doubles_from_one_second_and_caps_at_fifteen);
    RUN_TEST(test_reset_starts_again_at_one_second);
    RUN_TEST(test_stays_capped_after_many_failures);
    return UNITY_END();
}
