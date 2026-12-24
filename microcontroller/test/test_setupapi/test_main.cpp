#include <unity.h>
#include <ArduinoJson.h>
#include <string>
#include <vector>
#include "SetupApi.h"

void setUp() {}
void tearDown() {}

using dd::NetworkInfo;

void test_scan_json_dedupes_by_ssid_keeping_strongest_drops_empty_and_sorts_desc() {
    std::vector<NetworkInfo> in = {
        {"Home", -70, true, 6},
        {"", -30, false, 1},
        {"Cafe", -60, false, 11},
        {"Home", -50, true, 1},   // stronger duplicate wins
        {"Far", -90, true, 3},
        {"Home", -80, true, 9},
    };
    std::string s = dd::scanResultsJson(in);
    JsonDocument d;
    TEST_ASSERT_TRUE(deserializeJson(d, s) == DeserializationError::Ok);
    TEST_ASSERT_EQUAL_STRING("done", d["status"].as<const char*>());
    JsonArray a = d["networks"].as<JsonArray>();
    TEST_ASSERT_EQUAL_UINT32(3, a.size());
    TEST_ASSERT_EQUAL_STRING("Home", a[0]["ssid"].as<const char*>());
    TEST_ASSERT_EQUAL_INT(-50, a[0]["rssi"].as<int>());
    TEST_ASSERT_TRUE(a[0]["secure"].as<bool>());
    TEST_ASSERT_EQUAL_INT(1, a[0]["ch"].as<int>());
    TEST_ASSERT_EQUAL_STRING("Cafe", a[1]["ssid"].as<const char*>());
    TEST_ASSERT_FALSE(a[1]["secure"].as<bool>());
    TEST_ASSERT_EQUAL_INT(11, a[1]["ch"].as<int>());
    TEST_ASSERT_EQUAL_STRING("Far", a[2]["ssid"].as<const char*>());
}

void test_scan_json_empty_list() {
    TEST_ASSERT_EQUAL_STRING("{\"status\":\"done\",\"networks\":[]}", dd::scanResultsJson({}).c_str());
}

void test_scan_json_field_order() {
    std::string s = dd::scanResultsJson({{"A", -40, true, 5}});
    TEST_ASSERT_EQUAL_STRING(
        "{\"status\":\"done\",\"networks\":[{\"ssid\":\"A\",\"rssi\":-40,\"secure\":true,\"ch\":5}]}", s.c_str());
}

void test_scan_json_escapes_quotes_backslashes_and_utf8_ssid() {
    const std::string ssid = "Caf\xC3\xA9 \"5G\"\\";  // Café "5G"\ (UTF-8)
    std::string s = dd::scanResultsJson({{ssid, -55, true, 2}});
    JsonDocument d;
    TEST_ASSERT_TRUE(deserializeJson(d, s) == DeserializationError::Ok);
    TEST_ASSERT_EQUAL_STRING(ssid.c_str(), d["networks"][0]["ssid"].as<const char*>());
}

void test_failure_reason_mapping() {
    for (int r : {15, 202, 204}) TEST_ASSERT_EQUAL_STRING("wrong-password", dd::connectFailureReason((uint8_t)r));
    for (int r : {201, 210, 211, 212}) TEST_ASSERT_EQUAL_STRING("not-found", dd::connectFailureReason((uint8_t)r));
    TEST_ASSERT_EQUAL_STRING("timeout", dd::connectFailureReason(8));
    TEST_ASSERT_EQUAL_STRING("timeout", dd::connectFailureReason(0));  // unknown reasons fall back to timeout
}

// A valid "backend" member, appended to the connect bodies that test ssid/password handling.
#define BK ",\"backend\":\"http://10.0.0.2:8080\""

void test_parse_connect_request_accepts_empty_password_rejects_missing_ssid() {
    std::string ssid, pw, backend;
    TEST_ASSERT_TRUE(dd::parseConnectRequest("{\"ssid\":\"Home\",\"password\":\"secret\"" BK "}", ssid, pw, backend));
    TEST_ASSERT_EQUAL_STRING("Home", ssid.c_str());
    TEST_ASSERT_EQUAL_STRING("secret", pw.c_str());
    TEST_ASSERT_EQUAL_STRING("http://10.0.0.2:8080", backend.c_str());

    ssid.clear(); pw = "x";
    TEST_ASSERT_TRUE(dd::parseConnectRequest("{\"ssid\":\"Open\",\"password\":\"\"" BK "}", ssid, pw, backend));
    TEST_ASSERT_EQUAL_STRING("Open", ssid.c_str());
    TEST_ASSERT_EQUAL_STRING("", pw.c_str());

    TEST_ASSERT_TRUE(dd::parseConnectRequest("{\"ssid\":\"Open\"" BK "}", ssid, pw, backend));  // absent password == open
    TEST_ASSERT_EQUAL_STRING("", pw.c_str());

    ssid = "keep"; pw = "keep"; backend = "keep";
    TEST_ASSERT_FALSE(dd::parseConnectRequest("{\"password\":\"x\"" BK "}", ssid, pw, backend));
    TEST_ASSERT_FALSE(dd::parseConnectRequest("{\"ssid\":\"\",\"password\":\"x\"" BK "}", ssid, pw, backend));
    TEST_ASSERT_FALSE(dd::parseConnectRequest("{\"ssid\":5,\"password\":\"x\"" BK "}", ssid, pw, backend));
    TEST_ASSERT_FALSE(dd::parseConnectRequest("{\"ssid\":\"A\",\"password\":5" BK "}", ssid, pw, backend));
    TEST_ASSERT_FALSE(dd::parseConnectRequest("not json", ssid, pw, backend));
    TEST_ASSERT_FALSE(dd::parseConnectRequest("", ssid, pw, backend));
    TEST_ASSERT_FALSE(dd::parseConnectRequest("[1,2]", ssid, pw, backend));
    TEST_ASSERT_FALSE(dd::parseConnectRequest(
        "{\"ssid\":\"123456789012345678901234567890123\",\"password\":\"\"" BK "}", ssid, pw, backend));  // 33 bytes
    TEST_ASSERT_EQUAL_STRING("keep", ssid.c_str());  // outputs untouched on failure
    TEST_ASSERT_EQUAL_STRING("keep", pw.c_str());
    TEST_ASSERT_EQUAL_STRING("keep", backend.c_str());
}

static void assertRejected(const std::string& url) {
    std::string out = "keep";
    TEST_ASSERT_FALSE_MESSAGE(dd::normalizeBackendUrl(url, out), url.c_str());
    TEST_ASSERT_EQUAL_STRING_MESSAGE("keep", out.c_str(), url.c_str());  // untouched on failure
}

static void assertAccepted(const std::string& url, const std::string& expected) {
    std::string out;
    TEST_ASSERT_TRUE_MESSAGE(dd::normalizeBackendUrl(url, out), url.c_str());
    TEST_ASSERT_EQUAL_STRING_MESSAGE(expected.c_str(), out.c_str(), url.c_str());
}

void test_backend_url_ip_and_port() {
    assertAccepted("http://192.168.100.50:8080", "http://192.168.100.50:8080");
    assertAccepted("http://0.0.0.0:1", "http://0.0.0.0:1");
    assertAccepted("http://255.255.255.255:65535", "http://255.255.255.255:65535");
    assertAccepted("http://10.0.0.2", "http://10.0.0.2");
    assertRejected("http://256.1.1.1:8080");   // octet out of range
    assertRejected("http://1.2.3:8080");        // three octets
    assertRejected("http://1.2.3.4.5:8080");    // five octets
    assertRejected("http://01.2.3.4");          // leading zero (octal on some stacks)
    assertRejected("http://1.2.3.4:");          // empty port
    assertRejected("http://1.2.3.4:80a");       // non-digit port
    assertRejected("http://1.2.3.4:+80");
    assertRejected("http://1.2.3.4:123456");
}

void test_backend_url_hostname_no_port() {
    assertAccepted("http://sentinel.lan", "http://sentinel.lan");
    assertAccepted("http://sentinel", "http://sentinel");
    assertAccepted("http://my-server.home.arpa:8080", "http://my-server.home.arpa:8080");
    assertAccepted("http://Sentinel-2.LAN", "http://Sentinel-2.LAN");
    assertRejected("http://-sentinel.lan");     // leading hyphen
    assertRejected("http://sentinel-.lan");     // trailing hyphen
    assertRejected("http://sentinel..lan");     // empty label
    assertRejected("http://.sentinel");
    assertRejected("http://sentinel.");         // trailing dot = empty label
    assertRejected("http://sent_inel.lan");     // underscore
    assertRejected("http://" + std::string(64, 'a') + ".lan");  // label > 63
    assertAccepted("http://" + std::string(63, 'a') + ".lan", "http://" + std::string(63, 'a') + ".lan");
}

void test_backend_url_trailing_slash_is_stripped() {
    assertAccepted("http://192.168.100.50:8080/", "http://192.168.100.50:8080");
    assertAccepted("http://sentinel.lan/", "http://sentinel.lan");
    assertRejected("http://192.168.100.50:8080//");  // only a single trailing slash
    assertRejected("http:///");
}

void test_backend_url_with_path_is_rejected() {
    assertRejected("http://1.2.3.4:8080/api");
    assertRejected("http://1.2.3.4:8080/api/");
    assertRejected("http://sentinel.lan/api/heartbeat");
    assertRejected("http://1.2.3.4:8080?x=1");
    assertRejected("http://1.2.3.4:8080/?x=1");
    assertRejected("http://1.2.3.4:8080#top");
    assertRejected("http://user@1.2.3.4:8080");
    assertRejected("http://user:pw@sentinel.lan");
}

void test_backend_url_rejects_https_and_garbage() {
    assertRejected("https://1.2.3.4");
    assertRejected("1.2.3.4:8080");
    assertRejected("http://");
    assertRejected("http://:80");
    assertRejected("http://a b");
    assertRejected("http://1.2.3.4:0");
    assertRejected("http://1.2.3.4:70000");
    assertRejected("");
    assertRejected("HTTP://1.2.3.4");
    assertRejected("ftp://x");
    assertRejected(" http://1.2.3.4");
    assertRejected("http://1.2.3.4 ");
    assertRejected("http://[::1]:8080");
    assertRejected(std::string("http://1.2.3.4\0", 15));  // embedded NUL
}

void test_backend_url_too_long_rejected() {
    // "http://" (7) + 60 + "." + 60 = 128 bytes: the longest accepted input.
    const std::string host = std::string(60, 'a') + "." + std::string(60, 'b');
    const std::string max = "http://" + host;
    TEST_ASSERT_EQUAL_UINT32(128, max.size());
    assertAccepted(max, max);

    const std::string tooLong = max + "b";
    TEST_ASSERT_EQUAL_UINT32(129, tooLong.size());
    assertRejected(tooLong);

    // The limit applies to the whole input, before the trailing slash is stripped.
    const std::string slashed = max + "/";
    TEST_ASSERT_EQUAL_UINT32(129, slashed.size());
    assertRejected(slashed);
}

void test_parse_connect_with_backend() {
    std::string ssid, pw, backend;
    TEST_ASSERT_TRUE(dd::parseConnectRequest(
        "{\"ssid\":\"Home\",\"password\":\"secret123\",\"backend\":\"http://192.168.100.50:8080/\"}", ssid, pw, backend));
    TEST_ASSERT_EQUAL_STRING("Home", ssid.c_str());
    TEST_ASSERT_EQUAL_STRING("secret123", pw.c_str());
    TEST_ASSERT_EQUAL_STRING("http://192.168.100.50:8080", backend.c_str());
}

void test_parse_connect_missing_backend_fails() {
    std::string ssid = "keep", pw = "keep", backend = "keep";
    TEST_ASSERT_FALSE(dd::parseConnectRequest("{\"ssid\":\"Home\",\"password\":\"secret123\"}", ssid, pw, backend));
    TEST_ASSERT_FALSE(dd::parseConnectRequest(
        "{\"ssid\":\"Home\",\"password\":\"secret123\",\"backend\":null}", ssid, pw, backend));
    TEST_ASSERT_FALSE(dd::parseConnectRequest(
        "{\"ssid\":\"Home\",\"password\":\"secret123\",\"backend\":8080}", ssid, pw, backend));  // not a string
    TEST_ASSERT_EQUAL_STRING("keep", ssid.c_str());
    TEST_ASSERT_EQUAL_STRING("keep", pw.c_str());
    TEST_ASSERT_EQUAL_STRING("keep", backend.c_str());
}

void test_parse_connect_invalid_backend_fails() {
    std::string ssid = "keep", pw = "keep", backend = "keep";
    TEST_ASSERT_FALSE(dd::parseConnectRequest(
        "{\"ssid\":\"Home\",\"password\":\"secret123\",\"backend\":\"ftp://x\"}", ssid, pw, backend));
    TEST_ASSERT_FALSE(dd::parseConnectRequest(
        "{\"ssid\":\"Home\",\"password\":\"secret123\",\"backend\":\"\"}", ssid, pw, backend));
    TEST_ASSERT_FALSE(dd::parseConnectRequest(
        "{\"ssid\":\"Home\",\"password\":\"secret123\",\"backend\":\"http://1.2.3.4:8080/api\"}", ssid, pw, backend));
    TEST_ASSERT_EQUAL_STRING("keep", ssid.c_str());
    TEST_ASSERT_EQUAL_STRING("keep", pw.c_str());
    TEST_ASSERT_EQUAL_STRING("keep", backend.c_str());
}

void test_wpa_passphrase_rules() {
    TEST_ASSERT_FALSE(dd::isValidWpaPassphrase(""));
    TEST_ASSERT_FALSE(dd::isValidWpaPassphrase("1234567"));                        // 7
    TEST_ASSERT_TRUE(dd::isValidWpaPassphrase("12345678"));                        // 8
    TEST_ASSERT_TRUE(dd::isValidWpaPassphrase(std::string(63, 'x')));              // 63
    TEST_ASSERT_FALSE(dd::isValidWpaPassphrase(std::string(64, 'x')));             // 64 but not hex
    TEST_ASSERT_TRUE(dd::isValidWpaPassphrase(std::string(64, 'a')));              // 64 hex
    TEST_ASSERT_TRUE(dd::isValidWpaPassphrase("0123456789abcdefABCDEF0123456789abcdefABCDEF0123456789abcdefABCD"));
    TEST_ASSERT_FALSE(dd::isValidWpaPassphrase(std::string(65, 'a')));
}

void test_password_acceptable_depends_on_security() {
    TEST_ASSERT_TRUE(dd::wifiPasswordAcceptable("", false));          // open network
    TEST_ASSERT_FALSE(dd::wifiPasswordAcceptable("", true));          // secured needs a password
    TEST_ASSERT_FALSE(dd::wifiPasswordAcceptable("short", true));
    TEST_ASSERT_TRUE(dd::wifiPasswordAcceptable("longenough", true));
}

int main(int, char**) {
    UNITY_BEGIN();
    RUN_TEST(test_scan_json_dedupes_by_ssid_keeping_strongest_drops_empty_and_sorts_desc);
    RUN_TEST(test_scan_json_empty_list);
    RUN_TEST(test_scan_json_field_order);
    RUN_TEST(test_scan_json_escapes_quotes_backslashes_and_utf8_ssid);
    RUN_TEST(test_failure_reason_mapping);
    RUN_TEST(test_parse_connect_request_accepts_empty_password_rejects_missing_ssid);
    RUN_TEST(test_wpa_passphrase_rules);
    RUN_TEST(test_password_acceptable_depends_on_security);
    RUN_TEST(test_backend_url_ip_and_port);
    RUN_TEST(test_backend_url_hostname_no_port);
    RUN_TEST(test_backend_url_trailing_slash_is_stripped);
    RUN_TEST(test_backend_url_with_path_is_rejected);
    RUN_TEST(test_backend_url_rejects_https_and_garbage);
    RUN_TEST(test_backend_url_too_long_rejected);
    RUN_TEST(test_parse_connect_with_backend);
    RUN_TEST(test_parse_connect_missing_backend_fails);
    RUN_TEST(test_parse_connect_invalid_backend_fails);
    return UNITY_END();
}
