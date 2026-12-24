#pragma once
#include <Arduino.h>
#include <string>

// Normal mode: joins the saved Wi-Fi and, while the station holds an IP, POSTs a heartbeat to
// {backend}/api/heartbeat every 5 s. When the heartbeats stop, the backend concludes the grid is down.
//
// Never returns, and never falls back to setup mode on its own: while the Wi-Fi is down it retries
// with a 1 s, 2 s, 4 s, 8 s, 15 s, 15 s ... backoff between attempts (each given up after 20 s, see
// WifiLink). That gap is NOT bounded like a hang: it lasts as long as the access point is away, plus
// the rejoin. Once the AP is back, the board rejoins within about 15 to 20 s (at most a 15 s wait,
// possibly after a scan that just missed the AP, then a join of a few seconds including DHCP), at
// worst about 40 s (an attempt that missed the AP runs into its 20 s timeout, then the 15 s wait,
// then the join), and the first heartbeat goes out as soon as it holds an IP. Counting up to 5 s since the last heartbeat before the loss, a Wi-Fi loss
// of about 2 3/4 minutes can already exceed the 3.5 minutes of silence (OUTAGE_AFTER + the default
// 3-minute SHUTDOWN_AFTER) that shuts the servers down. A failed heartbeat is logged and the next
// one goes out on schedule (no queue). Only the 10 s button hold (handled in button::poll) erases
// the board and restarts into setup mode.
//
// Everything is polled single-threaded from this loop: the Wi-Fi supervisor, the heartbeat, the
// button, the status LED and the task watchdog (30 s, so a hung loop reboots the board: a bounded
// gap of about 40 s to a minute, longer than OUTAGE_AFTER but well inside the 3.5 minutes of silence,
// OUTAGE_AFTER + the default 3-minute SHUTDOWN_AFTER, after which the servers shut down). The only
// code outside it is a Wi-Fi event callback that records the last disconnect reason.
[[noreturn]] void runNormalMode(const std::string& boardId, const String& ssid, const String& pass,
                                const String& backend);
