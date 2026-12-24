#pragma once
#include <esp_task_wdt.h>

// Task watchdog for the mode loops: a loop pass that stalls for 30 s reboots the board, so a firmware
// hang is a bounded gap instead of an endless silence: up to 5 s since the last heartbeat + 30 s
// watchdog + about 1 s boot + the Wi-Fi join (a few seconds), about 40 s; about a minute if the first
// join attempt runs into its 20 s timeout. That gap exceeds OUTAGE_AFTER (30 s), so a hang may raise a
// false outage alarm, but the servers are told to shut down only after OUTAGE_AFTER + SHUTDOWN_AFTER
// of silence (3.5 minutes with the default 3-minute SHUTDOWN_AFTER), so it never shuts them down.
namespace watchdog {

// Call once, at the start of a mode, from the task that runs its loop.
void start();

// Call on every loop pass.
inline void feed() { esp_task_wdt_reset(); }

}  // namespace watchdog
