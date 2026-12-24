# Testing

## Firmware on-board checklist

> **If the NUT clients are already set up, read this first.** Unplugging, resetting (step 9) or
> reconfiguring the ESP32, or switching the Wi-Fi off (step 11), stops the heartbeats and starts the
> outage countdown: `OUTAGE` after 30 s, and the servers are told to shut down 3 minutes later. Before
> such a step, take a **timed snooze (1 h or 4 h)** on the override page
> (`http://<backend VM IP>:8080/override`) and resume once the board sends heartbeats again. Step 10
> needs monitoring active (not snoozed): plug the board back in within a minute or so of seeing
> `OUTAGE`, well before the 3-minute shutdown.

The native tests (`~/.platformio/penv/bin/pio test -e native -d microcontroller`) cover the pure logic
in `microcontroller/lib/core`. Everything below runs only on the ESP32-C3 Super Mini (Wi-Fi glue, NVS,
HTTP, button, LED, watchdog), so check it on a real board after any firmware change and before moving
to another `espressif32` platform version.

You need: the board on USB, a phone, the backend stack running (`docker compose -f deploy/docker-compose.yml up -d --build`
from the repo root; the `docker compose` commands below assume the same `-f` option), and, for step 9,
the optional push button wired between GPIO0 and GND (see Hardware in the README).

1. **Flash and watch the log.**
   `~/.platformio/penv/bin/pio run -e wifiduino32c3 -t upload -d microcontroller`, then
   `~/.platformio/penv/bin/pio device monitor -d microcontroller` (115200 baud). After any ROM/boot
   lines the log shows `Power Sentinel board XXXX, firmware 1.0.0`, and no `[wdt] could not arm the
   task watchdog` line appears (in either mode).
2. **Fresh board → setup mode.** On a board with no saved settings (or after step 9) the log says
   `No saved configuration: entering setup mode` and `[setup] open AP "PowerSentinel-XXXX" at
   192.168.4.1`, a Wi-Fi network named `PowerSentinel-XXXX` (same `XXXX` as in the log) appears, and
   the LED blinks fast (100 ms on / 100 ms off).
3. **Captive portal.** Join `PowerSentinel-XXXX` from the phone. The "Power Sentinel" setup page
   opens on its own (or browse to any `http://` address). The network list fills in; Rescan works.
4. **Invalid backend address is refused before any Wi-Fi attempt.** Pick your home Wi-Fi, type the
   correct password and a bad backend address (for example `192.168.1.20:8080` without `http://`,
   or `http://192.168.1.20:8080/api`). Press Connect: the "Connecting…" message shows only while the
   request is in flight, then "Check the backend address" appears under the field and the form is
   usable again (the page does not start polling the connection status). The log shows
   `[setup] connect request rejected (400)` and no `[setup] connect requested` line; the phone stays on
   the setup network. Picking a network again clears the error. An empty field shows the same error
   without contacting the board.
5. **Valid configuration → restart → normal mode.** Enter the backend as `http://<backend VM IP>:8080`
   and Connect. The page shows "Connected to …"; about 8 s later the board restarts. The log shows
   `Saved Wi-Fi "…", backend http://…: entering normal mode`, `[hb] every 5 s to
   http://…:8080/api/heartbeat`, `[wifi] connecting to "…"`, then `[wifi] connected, ip …`. The LED
   blinks slowly (500 ms on / 500 ms off) until the first heartbeat is answered.
6. **Heartbeats arrive.** The board's log shows `[hb] seq=1 code=204`, `seq=2`, … every 5 s.
   Pass criterion: repeating `curl http://<backend VM IP>:8080/api/status` shows `"state":"ONLINE"`,
   `"device_id"` equal to the board ID from the log (`XXXX`), and `last_heartbeat` advancing every
   ~5 s (`last_heartbeat_age_s` stays under ~5). The backend logs nothing for a normal heartbeat (only
   state-change `event` lines and unusable bodies), so its container log is not a check here.
7. **LED per heartbeat.** While the backend answers, the LED is off except a short flash every 5 s,
   one per acknowledged heartbeat.
8. **Backend stopped → LED off, board keeps trying.** `docker compose -f deploy/docker-compose.yml stop backend`: the log shows
   `[hb] seq=N code=-1` (or another negative code) every ~5 s and the LED stays off. Start the backend
   again (`… start backend`): codes go back to `204` and the flashes return without touching the board.
9. **10 s reset.** Hold the GPIO0 button for 10 s (in normal or setup mode). The log shows
   `[button] 10 s hold: erasing Wi-Fi and backend settings, restarting` (and no `[button] ERASE FAILED`
   line), the board restarts into setup mode and `PowerSentinel-XXXX` appears again with the fast
   blink. A short press does nothing (no log line). Without the button, check the USB route instead:
   `~/.platformio/penv/bin/pio run -e wifiduino32c3 -t erase -d microcontroller`, then flash again as in
   step 1; the board starts in setup mode as in step 2.
10. **Outage detection end to end.** With the board configured and `/api/status` showing `ONLINE`,
    unplug the board's wall adapter. After ~30 s (`OUTAGE_AFTER`) `/api/status` shows `OUTAGE`.
    Plug it back in: the first heartbeat goes out as soon as the Wi-Fi is up and the state returns to
    `ONLINE`.
11. **Wi-Fi drop and recovery.** Switch the router's Wi-Fi off for a minute: the log shows
    `[wifi] connection lost`, `[wifi] retrying in 1 s`, then failed or timed-out attempts with growing
    waits (`retrying in 2 s`, `4 s`, `8 s`, then capped at `15 s` once the Wi-Fi has been off long
    enough), and the LED blinks slowly. Switch it
    back on: the board reconnects on its own, usually within about 15 to 20 s (at worst about 40 s),
    and heartbeats resume.

## Automated integration test

```sh
bash deploy/test/integration.sh
```

Needs Docker (compose v2.24+), `curl`, and **loopback port 18080 free**. Nothing is published on the
LAN: the test backend listens on `127.0.0.1:18080` only and its NUT server publishes no port (the
script runs `upsc` inside the container), so neither the real ESP32 nor real NUT clients can reach it.
It builds the real images, runs them as the separate project `power-sentinel-test` with `DRY_RUN_EMAIL=true` and
short timers, posts heartbeats, then stops them and checks with `upsc` that the two virtual UPSes go
through `OL/OL`, `OB/OB`, `OB LB/OB`, `OB LB/OB LB` and back to `OL/OL`, and that the NUT watchdog
drops a UPS whose backend stopped. The "NAS" probe target is a throwaway container the script stops.
It exits non-zero on any mismatch and prints `INTEGRATION OK` on success.

> **Warning:** never run it while the real stack is running on the same host (it builds and starts
> containers from the same compose file and shares the Docker daemon). Prefer a development machine,
> or run it on the backend VM before setting up the NUT clients.

## End-to-end test

This is the real-hardware rehearsal on your own servers. Reaching `OB LB` on a UPS really shuts down the
server watching it, so make the shutdowns harmless first. `<backend-vm-ip>` is the backend VM's IP.

1. **Make Proxmox's shutdown a no-op.** In `/etc/nut/upsmon.conf` on the Proxmox host, replace
   `SHUTDOWNCMD "/sbin/shutdown -h +0"` with `SHUTDOWNCMD "/usr/bin/logger -t nut-test SHUTDOWN"`,
   then `systemctl restart nut-monitor`. A reload does not pick up `SHUTDOWNCMD`.
2. **Unraid has no dry run.** First press "Connection Test" in the NUT plugin (it must succeed and show
   `OL`). Then choose one:
   - replace `SHUTDOWNCMD` through the plugin's manual-configuration editor with the same
     `/usr/bin/logger -t nut-test SHUTDOWN` and restart the NUT service; or
   - accept one real shutdown, with the array in a safe state (no parity check, no mover, no running
     VMs or containers you care about).
3. **Shorten the wait.** In `deploy/.env` set `SHUTDOWN_AFTER=1m`, then
   `docker compose -f deploy/docker-compose.yml up -d` to apply it. Make sure `/api/status` shows
   `ONLINE`.
4. **Watch.** In one terminal on Proxmox: `watch -n 2 upsc compute@<backend-vm-ip> ups.status`. In one
   on Unraid: `watch -n 2 upsc storage@<backend-vm-ip> ups.status` (ignore the `Init SSL without
   certificate database` stderr line).
5. **Cut the power signal.** Unplug the ESP32's wall adapter.
6. **Expect, in order:**
   - about 30 s later, `/api/status` shows `OUTAGE` and you get "[Power Sentinel] Power outage
     detected"; `compute` and `storage` both go straight to `OB` (allow a few seconds for the `upsc` poll to show it);
   - about 1 minute after detection, you get "Shutting down Proxmox (and its VMs); NAS follows";
     `compute` goes `OB LB`, and Proxmox logs `nut-test SHUTDOWN` (`journalctl -t nut-test`);
   - `storage` stays `OB` until Proxmox (`:8006`) stops answering plus 30 s, or 3
     minutes, whichever is first. With the logging-only `SHUTDOWNCMD` Proxmox keeps answering, so
     expect the 3-minute limit; then `storage` goes `OB LB`, you get "Proxmox is down; shutting down
     the NAS", and Unraid logs (or really performs) its shutdown. Unraid must go `LB` only after
     Proxmox's `LB`.
7. **Restore power.** Plug the ESP32 back in. The state returns to `ONLINE`, both UPSes go back to
   `OL`, and you get "Power restored — servers were told to shut down; power them on". To also try the
   "Power restored, shutdown cancelled" variant (plug the adapter back in before `SHUTDOWN_AFTER`
   passes), first run `systemctl restart nut-monitor` on Proxmox and restart the NUT service on Unraid,
   so that a lingering forced-shutdown state from the run above cannot taint it. Keep the logger
   no-op `SHUTDOWNCMD` and `SHUTDOWN_AFTER=1m` for that run.
   To also try the way out of a boot loop (power back, ESP32 not), restart the NUT clients the same
   way, repeat step 5 with the logger no-op still in place, and leave the ESP32 unplugged. **Snooze
   while `compute` reads `OB LB` and `storage` still reads `OB`** (`SHUTDOWN_COMPUTE`; with the logger
   no-op Proxmox keeps answering, so you have up to 3 minutes), so that `storage` never reaches
   `OB LB` even if Unraid's real shutdown command is in place. Open the override page: above the
   buttons a warning says Proxmox (and its VMs) have already been told to shut down, the NAS has not
   and will not be while snoozed, and to snooze only if the power is really back; the snooze buttons
   (including "until the ESP32 is back") are enabled. Choose "Snooze until the ESP32 is back":
   `/api/status` shows `SNOOZED`, both `upsc` read `OL`, and you get "Shutdown snoozed by you until
   the ESP32 is back" with the same sentences. Plug the ESP32 back in: the state returns to `ONLINE`
   (no further email). Then continue with step 8.
8. **Restore the real settings.** General rule, here and after steps 9 and 10: **never restore the
   real settings unless `/api/status` shows `"state":"ONLINE"` and both `upsc compute@<backend-vm-ip>`
   and `upsc storage@<backend-vm-ip>` read `OL`** (with the ESP32 plugged in). Then: set
   `SHUTDOWN_AFTER=3m` (the default, or the value you chose for your backup power) in `deploy/.env`
   and `docker compose -f deploy/docker-compose.yml up -d`;
   wait until `/api/status` is `ONLINE` and both UPSes read `OL` again; only then put Proxmox's
   `SHUTDOWNCMD "/sbin/shutdown -h +0"` back and `systemctl restart nut-monitor`, and restore
   Unraid's shutdown command (and restart its NUT service). Check `upsc` still shows `OL` on both.
9. **Backend dies mid-outage (repeat steps 1 to 5 first).** **Warning: run this step only with the
   logger no-op `SHUTDOWNCMD` on both hosts.** With real settings (including Unraid's "accept one real
   shutdown" option) it shuts the server(s) down for real. While the UPSes read `OB` (before
   `SHUTDOWN_AFTER` passes), stop only the backend, so the NUT freshness watchdog is what reacts:
   `docker compose -f deploy/docker-compose.yml stop backend`. The NUT container keeps serving the
   last `OB` until the files are `BACKEND_STALE_AFTER` (30 s) old, plus up to 2 s; then `upsc` on
   both hosts prints `Error: Driver not connected`. The servers have lost contact while the last known
   status was `OB`, so they treat it as critical and run `SHUTDOWNCMD`: with the no-op, the logged
   `nut-test SHUTDOWN` line (`journalctl -t nut-test` on Proxmox), immediately with NUT 2.8.1 or
   newer, after `DEADTIME` of 15 s on 2.8.0. Then, **with the logger no-op still in place**: plug the
   ESP32 back in, start the backend (`docker compose -f deploy/docker-compose.yml start backend`),
   and wait until `/api/status` shows `ONLINE` and both `upsc` read `OL`. Run `systemctl restart
   nut-monitor` on Proxmox and restart the NUT service on Unraid to clear the forced-shutdown state.
   Only then restore the real settings as in step 8.
10. **Backend dies while `OL` (safe with real settings).** This is safe only because the status stays
    `OL`: the clients merely warn and never run `SHUTDOWNCMD`. With power fine (`/api/status` shows
    `ONLINE`), run `docker compose -f deploy/docker-compose.yml stop backend`. About 30 s
    (`BACKEND_STALE_AFTER`) plus up to 2 s later `upsc` prints `Error: Driver not connected`; the
    servers only log "communications lost" warnings and do not shut down. Run
    `docker compose -f deploy/docker-compose.yml start backend` and wait until `/api/status` shows
    `ONLINE` and both `upsc` read `OL` again.
    Optional sub-case, NUT itself gone (immediate loss of contact):
    `docker compose -f deploy/docker-compose.yml stop nut`; `upsc` fails at once and the servers
    again only warn. `docker compose -f deploy/docker-compose.yml start nut` and wait for `OL` on both.
