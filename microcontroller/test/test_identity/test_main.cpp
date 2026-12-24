#include <unity.h>
#include "BoardId.h"

void setUp() {}
void tearDown() {}

void test_board_id_from_mac_uses_last_two_bytes_uppercase() {
    const uint8_t mac[6] = {0x24, 0x58, 0x7c, 0x11, 0xa3, 0xf2};
    TEST_ASSERT_EQUAL_STRING("A3F2", dd::boardIdFromMac(mac).c_str());
}

void test_board_id_pads_small_bytes() {
    const uint8_t mac[6] = {0, 0, 0, 0, 0x01, 0x0a};
    TEST_ASSERT_EQUAL_STRING("010A", dd::boardIdFromMac(mac).c_str());
}

void test_device_name() {
    TEST_ASSERT_EQUAL_STRING("PowerSentinel-A3F2", dd::deviceName("A3F2").c_str());
}

void test_host_name_is_lowercase() {
    TEST_ASSERT_EQUAL_STRING("powersentinel-a3f2", dd::hostName("A3F2").c_str());
}

int main(int, char**) {
    UNITY_BEGIN();
    RUN_TEST(test_board_id_from_mac_uses_last_two_bytes_uppercase);
    RUN_TEST(test_board_id_pads_small_bytes);
    RUN_TEST(test_device_name);
    RUN_TEST(test_host_name_is_lowercase);
    return UNITY_END();
}
