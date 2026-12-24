#pragma once
#include <string>

// Setup mode: an open Wi-Fi access point "PowerSentinel-XXXX" with a captive-portal page where the
// user picks their Wi-Fi from a phone and types the backend address.
//
// Never returns. On a successful connection it saves the credentials and the backend URL, keeps
// reporting "connected" for 8 s so the page can show the result, then restarts the board (which then
// boots into normal mode). Everything runs single-threaded from this loop: DNS, HTTP, the button, the
// LED, the task watchdog and the connection state machine are all polled; the only code outside the
// loop is a Wi-Fi event callback that records the last disconnect reason into a volatile variable.
[[noreturn]] void runSetupMode(const std::string& boardId);
