#include <unity.h>
#include <string>
#include "Heartbeat.h"

void setUp() {}
void tearDown() {}

void test_heartbeat_json_exact_body() {
    TEST_ASSERT_EQUAL_STRING(
        "{\"device_id\":\"A3F2\",\"uptime_ms\":12345,\"rssi\":-61,\"fw_version\":\"1.0.0\",\"seq\":7}",
        dd::heartbeatJson("A3F2", 12345, -61, 7).c_str());
}

void test_heartbeat_json_large_unsigned_values_stay_integers() {
    TEST_ASSERT_EQUAL_STRING(
        "{\"device_id\":\"X\",\"uptime_ms\":4294967295,\"rssi\":0,\"fw_version\":\"1.0.0\",\"seq\":4294967295}",
        dd::heartbeatJson("X", 4294967295u, 0, 4294967295u).c_str());
}

void test_heartbeat_url_appends_path() {
    TEST_ASSERT_EQUAL_STRING("http://192.168.100.50:8080/api/heartbeat",
                             dd::heartbeatUrl("http://192.168.100.50:8080").c_str());
}

int main(int, char**) {
    UNITY_BEGIN();
    RUN_TEST(test_heartbeat_json_exact_body);
    RUN_TEST(test_heartbeat_json_large_unsigned_values_stay_integers);
    RUN_TEST(test_heartbeat_url_appends_path);
    return UNITY_END();
}
