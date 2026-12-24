#include <unity.h>
#include "WifiLink.h"

void setUp() {}
void tearDown() {}

using dd::WifiLink;
using Event = dd::WifiLink::Event;
using State = dd::WifiLink::State;

// Drives the link from a fresh start (attempt begun at t = 0) to Waiting via one failed attempt.
static WifiLink failedOnce(uint32_t at) {
    WifiLink l;
    l.start(0);
    l.poll(at, false, true);
    return l;
}

void test_start_is_connecting() {
    WifiLink l;
    l.start(0);
    TEST_ASSERT_TRUE(l.state() == State::Connecting);
    const WifiLink::Step s = l.poll(100, false, false);
    TEST_ASSERT_TRUE(s.event == Event::None);
    TEST_ASSERT_FALSE(s.abort);
    TEST_ASSERT_FALSE(s.begin);
}

// The finding: the core's auto-reconnect restarts the attempt inside its event handler before our
// callback runs, so a failed attempt must be aborted or the core keeps scanning through our wait.
void test_failed_attempt_aborts_the_cores_restart_and_waits_one_second() {
    WifiLink l;
    l.start(0);
    const WifiLink::Step s = l.poll(500, false, true);
    TEST_ASSERT_TRUE(s.event == Event::Failed);
    TEST_ASSERT_TRUE(s.abort);
    TEST_ASSERT_FALSE(s.begin);
    TEST_ASSERT_EQUAL_UINT32(1000, s.retryInMs);
    TEST_ASSERT_TRUE(l.state() == State::Waiting);
}

void test_lost_connection_aborts_the_cores_restart_and_waits() {
    WifiLink l;
    l.start(0);
    l.poll(10, true, false);
    const WifiLink::Step s = l.poll(5000, false, false);
    TEST_ASSERT_TRUE(s.event == Event::Lost);
    TEST_ASSERT_TRUE(s.abort);
    TEST_ASSERT_FALSE(s.begin);
    TEST_ASSERT_EQUAL_UINT32(1000, s.retryInMs);
    TEST_ASSERT_TRUE(l.state() == State::Waiting);
}

void test_timed_out_attempt_aborts_and_waits() {
    WifiLink l;
    l.start(0);
    TEST_ASSERT_TRUE(l.poll(WifiLink::kAttemptTimeoutMs - 1, false, false).event == Event::None);
    const WifiLink::Step s = l.poll(WifiLink::kAttemptTimeoutMs, false, false);
    TEST_ASSERT_TRUE(s.event == Event::TimedOut);
    TEST_ASSERT_TRUE(s.abort);
    TEST_ASSERT_EQUAL_UINT32(1000, s.retryInMs);
}

// An attempt the core started on its own during the wait (it slipped in after our abort) is
// stopped as soon as it is seen to fail, without starting one of ours or advancing the backoff.
void test_stray_failure_while_waiting_is_aborted() {
    WifiLink l = failedOnce(0);
    const WifiLink::Step s = l.poll(300, false, true);
    TEST_ASSERT_TRUE(s.event == Event::StrayFailure);
    TEST_ASSERT_TRUE(s.abort);
    TEST_ASSERT_FALSE(s.begin);
    TEST_ASSERT_TRUE(l.state() == State::Waiting);
    const WifiLink::Step r = l.poll(1000, false, false);
    TEST_ASSERT_TRUE(r.event == Event::Retry);  // the retry time did not move
}

void test_nothing_happens_while_waiting() {
    WifiLink l = failedOnce(0);
    const WifiLink::Step s = l.poll(999, false, false);
    TEST_ASSERT_TRUE(s.event == Event::None);
    TEST_ASSERT_FALSE(s.abort);
    TEST_ASSERT_FALSE(s.begin);
}

void test_retry_when_due_aborts_then_begins() {
    WifiLink l = failedOnce(0);
    const WifiLink::Step s = l.poll(1000, false, false);
    TEST_ASSERT_TRUE(s.event == Event::Retry);
    TEST_ASSERT_TRUE(s.abort);
    TEST_ASSERT_TRUE(s.begin);
    TEST_ASSERT_TRUE(l.state() == State::Connecting);
}

// Only our own attempts set the pace: 1, 2, 4, 8, 15, 15 ... s between them while the AP stays down.
void test_attempts_follow_the_backoff_schedule() {
    WifiLink l;
    l.start(0);
    uint32_t t = 0;
    const uint32_t expected[] = {1000, 2000, 4000, 8000, 15000, 15000};
    for (uint32_t e : expected) {
        t += 200;
        const WifiLink::Step f = l.poll(t, false, true);  // our attempt fails
        TEST_ASSERT_TRUE(f.event == Event::Failed);
        TEST_ASSERT_EQUAL_UINT32(e, f.retryInMs);
        const uint32_t due = t + e;
        // the core keeps restarting behind our back; each restart is aborted, none of ours begins
        for (uint32_t u = t + 100; u < due; u += e / 4) {
            const WifiLink::Step x = l.poll(u, false, true);
            TEST_ASSERT_TRUE(x.event == Event::StrayFailure);
            TEST_ASSERT_FALSE(x.begin);
        }
        const WifiLink::Step r = l.poll(due, false, false);
        TEST_ASSERT_TRUE(r.event == Event::Retry);
        TEST_ASSERT_TRUE(r.begin);
        t = due;
    }
}

void test_connection_resets_the_backoff() {
    WifiLink l;
    l.start(0);
    uint32_t t = 0;
    for (int i = 0; i < 5; ++i) {
        const WifiLink::Step f = l.poll(t += 10, false, true);
        t += f.retryInMs;
        l.poll(t, false, false);  // retry
    }
    const WifiLink::Step c = l.poll(t += 10, true, false);
    TEST_ASSERT_TRUE(c.event == Event::Connected);
    TEST_ASSERT_FALSE(c.abort);
    TEST_ASSERT_TRUE(l.state() == State::Online);
    TEST_ASSERT_TRUE(l.poll(t += 10, true, false).event == Event::None);
    const WifiLink::Step lost = l.poll(t += 10, false, false);
    TEST_ASSERT_EQUAL_UINT32(1000, lost.retryInMs);
}

// A connection made by an attempt the core started during the wait is still a connection.
void test_connected_while_waiting_goes_online() {
    WifiLink l = failedOnce(0);
    const WifiLink::Step s = l.poll(500, true, false);
    TEST_ASSERT_TRUE(s.event == Event::Connected);
    TEST_ASSERT_TRUE(l.state() == State::Online);
}

void test_retry_time_survives_millis_wrap() {
    WifiLink l;
    const uint32_t t0 = 0xFFFFFF00u;
    l.start(t0);
    l.poll(t0, false, true);  // retry due at t0 + 1000, which wraps
    TEST_ASSERT_TRUE(l.poll(t0 + 999, false, false).event == Event::None);
    TEST_ASSERT_TRUE(l.poll(t0 + 1000, false, false).event == Event::Retry);
}

// The first attempt stores the credentials in the driver (WiFi.begin(ssid, pass)).
void test_start_begins_with_the_credentials() {
    WifiLink l;
    const WifiLink::Step s = l.start(0);
    TEST_ASSERT_TRUE(s.begin);
    TEST_ASSERT_TRUE(s.configure);
    TEST_ASSERT_FALSE(s.abort);
    TEST_ASSERT_TRUE(l.state() == State::Connecting);
}

// Fix round 2: WiFi.begin() does nothing while the core's status() is stale at WL_CONNECTED (left
// there by an AUTH_EXPIRE deauth), so once the config is stored every retry is a forced reconnect.
void test_retries_after_a_stored_config_do_not_reconfigure() {
    WifiLink l;
    l.start(0);
    TEST_ASSERT_TRUE(l.attemptBegun(0, true).event == Event::None);
    l.poll(500, false, true);
    const WifiLink::Step r = l.poll(1500, false, false);
    TEST_ASSERT_TRUE(r.event == Event::Retry);
    TEST_ASSERT_TRUE(r.begin);
    TEST_ASSERT_FALSE(r.configure);
}

// The AUTH_EXPIRE case: the station loses its IP while the core's status() still reads WL_CONNECTED
// and the core's own restart does nothing. The glue feeds "has an IP", so the drop is seen; the
// link then schedules a forced reconnect.
void test_drop_while_online_retries_with_a_forced_reconnect() {
    WifiLink l;
    l.start(0);
    l.attemptBegun(0, true);
    l.poll(10, true, false);
    const WifiLink::Step lost = l.poll(5000, false, true);
    TEST_ASSERT_TRUE(lost.event == Event::Lost);
    TEST_ASSERT_TRUE(lost.abort);
    TEST_ASSERT_EQUAL_UINT32(1000, lost.retryInMs);
    const WifiLink::Step r = l.poll(6000, false, false);
    TEST_ASSERT_TRUE(r.event == Event::Retry);
    TEST_ASSERT_TRUE(r.begin);
    TEST_ASSERT_FALSE(r.configure);
}

// A begin call that reports failure is a failed attempt: the backoff advances and the board retries.
void test_a_begin_that_fails_counts_as_a_failed_attempt() {
    WifiLink l;
    l.start(0);
    l.attemptBegun(0, true);
    l.poll(200, false, true);                    // failed, retry in 1 s
    TEST_ASSERT_TRUE(l.poll(1200, false, false).event == Event::Retry);
    const WifiLink::Step b = l.attemptBegun(1200, false);
    TEST_ASSERT_TRUE(b.event == Event::BeginFailed);
    TEST_ASSERT_TRUE(b.abort);
    TEST_ASSERT_FALSE(b.begin);
    TEST_ASSERT_EQUAL_UINT32(2000, b.retryInMs);
    TEST_ASSERT_TRUE(l.state() == State::Waiting);
    TEST_ASSERT_TRUE(l.poll(3199, false, false).event == Event::None);
    TEST_ASSERT_TRUE(l.poll(3200, false, false).event == Event::Retry);
}

// If the first begin(ssid, pass) failed, the config may not be stored: the next attempt sets it again.
void test_a_failed_first_begin_reconfigures_on_the_next_attempt() {
    WifiLink l;
    l.start(0);
    const WifiLink::Step b = l.attemptBegun(0, false);
    TEST_ASSERT_TRUE(b.event == Event::BeginFailed);
    TEST_ASSERT_EQUAL_UINT32(1000, b.retryInMs);
    const WifiLink::Step r = l.poll(1000, false, false);
    TEST_ASSERT_TRUE(r.begin);
    TEST_ASSERT_TRUE(r.configure);
    l.attemptBegun(1000, true);
    l.poll(1100, false, true);
    TEST_ASSERT_FALSE(l.poll(3100, false, false).configure);
}

int main(int, char**) {
    UNITY_BEGIN();
    RUN_TEST(test_start_begins_with_the_credentials);
    RUN_TEST(test_retries_after_a_stored_config_do_not_reconfigure);
    RUN_TEST(test_drop_while_online_retries_with_a_forced_reconnect);
    RUN_TEST(test_a_begin_that_fails_counts_as_a_failed_attempt);
    RUN_TEST(test_a_failed_first_begin_reconfigures_on_the_next_attempt);
    RUN_TEST(test_start_is_connecting);
    RUN_TEST(test_failed_attempt_aborts_the_cores_restart_and_waits_one_second);
    RUN_TEST(test_lost_connection_aborts_the_cores_restart_and_waits);
    RUN_TEST(test_timed_out_attempt_aborts_and_waits);
    RUN_TEST(test_stray_failure_while_waiting_is_aborted);
    RUN_TEST(test_nothing_happens_while_waiting);
    RUN_TEST(test_retry_when_due_aborts_then_begins);
    RUN_TEST(test_attempts_follow_the_backoff_schedule);
    RUN_TEST(test_connection_resets_the_backoff);
    RUN_TEST(test_connected_while_waiting_goes_online);
    RUN_TEST(test_retry_time_survives_millis_wrap);
    return UNITY_END();
}
