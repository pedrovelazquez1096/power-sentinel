#pragma once
#include <cstdint>
#include "RetryBackoff.h"

namespace dd {

// The normal-mode Wi-Fi supervisor, as a pure state machine. poll() is called once per loop pass
// with whether the station is connected (it holds an IP; the glue must not use WiFi.status(), see
// below) and whether an attempt failed since the last poll; the
// returned Step says what the glue must do (abort = WiFi.disconnect(false), begin = start an
// attempt) and what to log. After every begin the glue reports the call's result to attemptBegun().
//
// The Arduino core's auto-reconnect restarts a failed attempt inside its own event handler, before
// any user callback runs. Every time the link gives up on an attempt (failed, lost, timed out) it
// therefore asks for an abort, and while Waiting it aborts any attempt the core started on its own
// as soon as that one fails. The abort is an ASSOC_LEAVE, which the core never retries, so only
// our attempts, spaced by RetryBackoff (1, 2, 4, 8, 15, 15 ... s), set how often the board tries.
//
// Only an attempt with `configure` stores the credentials (WiFi.begin(ssid, pass)). Once one has
// stored them, every later attempt is a forced reconnect (WiFi.reconnect()). The reason: after a
// deauth with reason AUTH_EXPIRE the core 2.0.17 leaves WiFi.status() at WL_CONNECTED, and both
// WiFi.begin() overloads then return without connecting, so a begin-based retry would never run.
class WifiLink {
public:
    static constexpr uint32_t kAttemptTimeoutMs = 20000;  // give up on one attempt after 20 s

    enum class State { Connecting, Waiting, Online };
    enum class Event { None, Connected, Lost, Failed, TimedOut, Retry, StrayFailure, BeginFailed };

    struct Step {
        Event event = Event::None;
        bool abort = false;      // stop any attempt in flight, including the core's own reconnect
        bool begin = false;      // start a new attempt (after the abort), then call attemptBegun()
        bool configure = false;  // with begin: store the credentials (begin(ssid, pass)), not reconnect
        uint32_t retryInMs = 0;  // Lost / Failed / TimedOut / BeginFailed: the wait that starts now
    };

    // The first attempt starts at `now`: the caller performs the returned begin.
    Step start(uint32_t now) {
        state_ = State::Connecting;
        attemptStartedAt_ = now;
        return beginStep();
    }

    // The result of the begin the last Step asked for. A begin that could not start an attempt is
    // a failed attempt: the link waits for the next backoff delay and tries again.
    Step attemptBegun(uint32_t now, bool ok) {
        Step s;
        if (ok) {
            if (pendingConfigure_) configured_ = true;
        } else if (state_ == State::Connecting) {
            giveUp(now, Event::BeginFailed, s);
        }
        return s;
    }

    Step poll(uint32_t now, bool connected, bool attemptFailed) {
        Step s;
        if (connected) {
            if (state_ != State::Online) {
                state_ = State::Online;
                backoff_.reset();
                s.event = Event::Connected;
            }
            return s;
        }
        switch (state_) {
            case State::Online:
                giveUp(now, Event::Lost, s);
                break;
            case State::Connecting:
                if (attemptFailed) giveUp(now, Event::Failed, s);
                else if (now - attemptStartedAt_ >= kAttemptTimeoutMs) giveUp(now, Event::TimedOut, s);
                break;
            case State::Waiting:
                if (static_cast<int32_t>(now - retryAt_) >= 0) {
                    s = beginStep();
                    s.event = Event::Retry;
                    s.abort = true;
                    state_ = State::Connecting;
                    attemptStartedAt_ = now;
                } else if (attemptFailed) {
                    s.event = Event::StrayFailure;
                    s.abort = true;
                }
                break;
        }
        return s;
    }

    State state() const { return state_; }

private:
    Step beginStep() {
        Step s;
        s.begin = true;
        s.configure = !configured_;
        pendingConfigure_ = s.configure;
        return s;
    }

    void giveUp(uint32_t now, Event e, Step& s) {
        s.event = e;
        s.abort = true;
        s.retryInMs = backoff_.next();
        retryAt_ = now + s.retryInMs;
        state_ = State::Waiting;
    }

    State state_ = State::Connecting;
    RetryBackoff backoff_;
    uint32_t attemptStartedAt_ = 0;
    uint32_t retryAt_ = 0;
    bool configured_ = false;        // a begin(ssid, pass) has stored the credentials in the driver
    bool pendingConfigure_ = false;  // the begin last asked for was a configuring one
};

}  // namespace dd
