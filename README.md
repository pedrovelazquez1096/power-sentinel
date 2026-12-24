# Power Sentinel

An ESP32-C3 plugged into a wall socket sends a heartbeat to a Go backend every 5 seconds. When the
heartbeats stop for 30 seconds the backend declares a power outage, emails you (AWS SES), waits
3 minutes in case power returns, and then makes the servers shut down cleanly: it publishes two
virtual UPSes over NUT, and Proxmox and Unraid (both NUT clients) shut themselves down when their UPS
reports "on battery, low battery". Unraid is released last, after Proxmox (which stops its VMs, such as
a media VM that uses the NAS shares, before itself) has stopped. A LAN-only override page lets you
snooze the shutdown from your phone.

> **Use at your own risk.** This software shuts down your servers. Test it
> ([docs/testing.md](docs/testing.md)) before you rely on it. It comes with no warranty (see
> [License](#license)).

The diagram shows an example topology: a battery-backed laptop running Proxmox VE hosts the backend
in a ZimaOS VM; a separate Proxmox host runs VMs whose apps use the NAS shares; an Unraid NAS stores
the data. Any always-on Docker host that outlives the outage can run the backend, and any NUT client
can watch the two UPSes.

```
 wall socket ──USB── ESP32-C3 ──Wi-Fi──► router/switch (on PSU) ──► laptop (battery, Proxmox VE)
                         │  POST /api/heartbeat every 5 s              └─ ZimaOS VM (backend host)
                         ▼                                                  docker compose
                                                                            ├─ backend (Go)   :8080
                                                                            │   state machine, SES email,
                                                                            │   override page, probes,
                                                                            │   writes 2 virtual-UPS files
                                                                            └─ nut (upsd + 2× dummy-ups) :3493
                                                                                 UPS "compute", UPS "storage"
              Proxmox host (nut-client) ── watches "compute" ◄── polls :3493
                 └─ on host shutdown: stops its VMs (e.g. a media VM), then itself
              NAS (Unraid, NUT v3 plugin) ── watches "storage" ◄── polls :3493
                 (goes LB only after <proxmox-ip>:8006 is down, or a max delay)
```

The settings and their defaults are in the [settings table](#deploy); how long the whole sequence
takes is in [Timing budget](#timing-budget).

## Quick start

1. Wire and flash the ESP32 ([Hardware](#hardware), [Flashing and first setup](#flashing-and-first-setup)).
2. Prepare the backend host and SES ([Backend host](#backend-host), [AWS SES](#aws-ses)).
3. Deploy the stack ([Deploy](#deploy)).
4. Set up the NUT clients: [Proxmox](docs/setup-proxmox-nut.md) and [Unraid](docs/setup-unraid-nut.md).
5. Run the [automated integration test](docs/testing.md#automated-integration-test), then the
   [end-to-end test](docs/testing.md#end-to-end-test) before you rely on it. The automated test only
   needs loopback port 18080 and publishes nothing on the LAN, but **never run it while the real stack
   is running on the same host**; prefer a development machine (or run it before setting up the NUT
   clients).

## Hardware

- ESP32-C3 Super Mini, powered over USB from a **wall adapter, not from the backup PSU**. That is the
  whole point: when the grid goes away, the board loses power and the heartbeats stop.
- Factory reset (erase the Wi-Fi and backend settings and return to setup mode), two ways:
  - **Optional push button:** solder a push button between **GPIO0** and GND, then hold it for 10 s.
    The board's own RST and BOOT buttons do not do this.
  - **Without the button** (for example a pinless board in the [enclosure](hardware/enclosure/README.md)):
    erase the flash and reflash over USB. Hold BOOT while plugging in if the port does not appear.

    ```sh
    pio run -e wifiduino32c3 -t erase -d microcontroller
    pio run -e wifiduino32c3 -t upload -d microcontroller
    ```

  **Unplugging, resetting or reconfiguring the ESP32 stops the heartbeats and starts the outage
  countdown** (outage after 30 s, servers told to shut down 3 min later): once the servers are set
  up, first take a timed snooze (1 h or 4 h) on the [override page](#override-page), and resume when
  the board sends heartbeats again.
- Enclosure: a 3D-printable two-colour case for the pinless board is in
  [hardware/enclosure](hardware/enclosure/README.md). Its lightning bolt sits over the GPIO8 LED
  and glows with it.
- On-board LED on **GPIO8** (active-low): fast blink = setup mode, slow blink = connecting to Wi-Fi,
  a short flash every 5 s = heartbeat acknowledged, off = on Wi-Fi but the backend is not answering.

## Flashing and first setup

PlatformIO CLI (if `pio` isn't on your `PATH`, it's usually at `~/.platformio/penv/bin/pio`):

```sh
pio run -e wifiduino32c3 -t upload -d microcontroller
pio device monitor -d microcontroller        # 115200 baud
```

A board with no saved settings opens a Wi-Fi network `PowerSentinel-XXXX`. Join it from your phone;
the "Power Sentinel" setup page opens (or browse to any `http://` address). Pick your Wi-Fi, enter its
password and the backend address as `http://<backend-vm-ip>:8080` (a trailing `/` is fine; any other
path is rejected), then Connect. The board restarts and starts sending heartbeats. The full on-board
check list is in [docs/testing.md](docs/testing.md#firmware-on-board-checklist).

## Backend host

The backend runs as Docker containers on a host that stays up during the outage. In the example
topology that is a ZimaOS VM on a laptop running Proxmox VE: the laptop's battery keeps it alive.
Any Docker host with its own battery or UPS works; the steps below are for the laptop example.

- The laptop must not sleep when the lid is closed. In `/etc/systemd/logind.conf` set:

  ```
  HandleLidSwitch=ignore
  HandleLidSwitchExternalPower=ignore
  HandleLidSwitchDocked=ignore
  ```

  then run `systemctl restart systemd-logind`.
- In Proxmox, set the backend VM's option "Start at boot" to Yes.
- Give the VM a **DHCP reservation**: the ESP32 and both NUT clients point at its IP.
- Do not run the backend on the Proxmox host or NAS it shuts down. In the example it is a separate VM
  on the laptop, not one of the VMs on the Proxmox host (such as the media VM).

## AWS SES

The backend sends email through SES (SESv2 `SendEmail`). Setup in the AWS console, in the region you
will put in `AWS_REGION`:

1. Verify the sender identity (an address or a domain) and use it as `EMAIL_FROM`.
2. A new SES account is in the **sandbox**: you can only send to verified identities, so verify each
   address in `EMAIL_TO` too, or request production access to lift the restriction. The sandbox also
   caps the sending quota, which is plenty for a few emails per outage.
3. Create an IAM user for the backend with only the permission to send, for example:

   ```json
   {
     "Version": "2012-10-17",
     "Statement": [
       { "Effect": "Allow", "Action": "ses:SendEmail", "Resource": "*" }
     ]
   }
   ```

   You can narrow `Resource` to your identity's ARN.
4. Create an access key for that user and put it in `deploy/.env` as `AWS_ACCESS_KEY_ID` and
   `AWS_SECRET_ACCESS_KEY`. Never commit `deploy/.env`.

To try everything without AWS, set `DRY_RUN_EMAIL=true`: emails are logged (with their subject) instead
of sent, and `EMAIL_FROM`, `EMAIL_TO` and `AWS_*` are not required.

Emails are prefixed `[Power Sentinel] `: "Power outage detected", "Shutting down Proxmox (and its VMs);
NAS follows", "Proxmox is down; shutting down the NAS", "Power restored, shutdown cancelled", "Power
restored — servers were told to shut down; power them on", and "Shutdown snoozed by you until ...".

## Deploy

On the backend host, over SSH (in the example a ZimaOS VM; ZimaOS's app-import UI cannot build
images, so use compose directly):

```sh
git clone https://github.com/pedrovelazquez1096/power-sentinel.git
cd power-sentinel
cp deploy/.env.example deploy/.env      # then edit it: PUBLIC_URL, STORAGE_WAITS_FOR, NUT_PASSWORD, email
docker compose -f deploy/docker-compose.yml up -d --build
```

Settings in `deploy/.env` (every one is documented in [deploy/.env.example](deploy/.env.example)):

| Variable | Default | Meaning |
|---|---|---|
| `PUBLIC_URL` | (required) | Backend URL as reachable from your phone; used in email links |
| `SENTINEL_PORT` | `8080` | Host port the backend is published on. If another app already uses 8080, pick a free port and use it everywhere this README says `:8080` (`PUBLIC_URL`, the ESP32's backend address, the override page) |
| `NUT_PASSWORD` | (required) | Password the servers' upsmon logs in with |
| `NUT_USER` | `upsmon_remote` | NUT monitoring user |
| `EMAIL_FROM`, `EMAIL_TO`, `AWS_REGION`, `AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY` | | SES settings; not needed with `DRY_RUN_EMAIL=true` |
| `DRY_RUN_EMAIL` | `false` | Log emails instead of sending |
| `OUTAGE_AFTER` | `30s` | Heartbeat silence that means an outage |
| `SHUTDOWN_AFTER` | `3m` | Wait after detection before Proxmox is told to shut down |
| `STARTUP_GRACE` | `60s` | Wait for a first heartbeat after a backend (re)start |
| `STORAGE_WAITS_FOR` | (required) | host:port targets (comma-separated) that must be down before the NAS goes, e.g. `<proxmox-ip>:8006`; Proxmox stops its VMs before its web UI, so `:8006` alone covers them |
| `STORAGE_MAX_WAIT`, `STORAGE_MARGIN` | `3m`, `30s` | Longest wait for those targets, and the extra delay after they are down |
| `BACKEND_STALE_AFTER` | `30s` | A UPS file older than this reads `Driver not connected` |
| `TZ` | `UTC` | Time zone for times in emails and the override page |
| `HTTP_PORT`, `STATE_FILE`, `UPS_DIR` | `8080`, `/data/state.json`, `/var/run/ups-state` | Leave as is: `docker-compose.yml` (container port, volume mounts) and the backend image's healthcheck depend on these. To change the port on the host, use `SENTINEL_PORT` |

The NUT container renders `/etc/nut/ups.conf` and `upsd.users` itself from these variables at start
(`backend/cmd/nut-supervisor`); there is no static `ups.conf` in the repo.

Check it:

```sh
curl http://<backend-vm-ip>:8080/healthz
curl http://<backend-vm-ip>:8080/api/status      # "state":"ONLINE" once the ESP32 is sending
upsc compute@<backend-vm-ip>                     # from a server with nut-client; expect ups.status: OL
upsc storage@<backend-vm-ip>
```

`upsc` prints `Init SSL without certificate database` on stderr; that is harmless. `Error: Driver not
connected` means the backend is stopped or stale. The backend does not log normal heartbeats, so use
`/api/status` to see them.

Then configure the servers: [Proxmox](docs/setup-proxmox-nut.md), [Unraid](docs/setup-unraid-nut.md).

## Override page

`http://<backend-vm-ip>:8080/override` (also linked from the outage emails) shows the current state and
lets you snooze the shutdown for 1 h or 4 h, or resume. During an outage, a snooze or a shutdown it also
offers "until the ESP32 is back", which ends at the board's next heartbeat. It has no authentication, so
keep it LAN-only and do not forward port 8080 to the internet; posts coming from another site (a
different `Origin`) are refused.

You can snooze at any time, even once the shutdown has begun. A snooze does not stop a shutdown already
under way, but both UPSes go back to `OL`, so servers you power on afterwards stay up. Once Proxmox (and
its VMs) have been told to shut down but the NAS has not yet (`storage` still `OB`), a snooze also means
the NAS is not told to shut down while it lasts. The page explains which case you are in.

### After an outage, if the ESP32 is not back

If power is back but the ESP32 is not sending heartbeats (dead, unplugged, or on a socket that is still
off), the backend still believes the grid is down and keeps reporting `OB LB`: every server you power on
would see "low battery" and shut itself down again. Before powering the servers on, open
`http://<backend-vm-ip>:8080/override` and snooze ("until the ESP32 is back", or 1 h / 4 h). Then power
the servers on, and fix the ESP32.

**Only snooze if the power is really back:** while snoozed nothing shuts down, so if the grid is still
out the servers run until the backup battery dies.

A timed snooze that runs out with still no heartbeat starts a fresh outage (new email, new 3-minute
wait), so pick "until the ESP32 is back" or snooze again in time. Until the ESP32 is back nothing is
protected (a real outage would not be noticed), so fix or replace it soon.

## Timing budget

The backup PSU must last at least about 10 minutes with everything on. Worst case: about 30 s
detection + 3 min wait + at most 3 min before Unraid is released + about 30 s for Unraid to react +
Unraid array stop (2 to 3 min), about 10 minutes in total. Unraid is usually released sooner: once
Proxmox is off (typically 1 to 2 min) plus the 30 s margin. The normal case is about 8 to 9 minutes.

In one real test (main breaker off), a backup PSU with this load dropped to about 30% within 10
minutes. Measure your own: run a real outage test, see how long your backup power lasts, and shorten
or lengthen `SHUTDOWN_AFTER` to fit, keeping a few minutes of margin. If your backup PSU lasts much
longer, a longer `SHUTDOWN_AFTER` (for example `10m`) rides out more short blips.

`STORAGE_MAX_WAIT` is 3 minutes, so the VMs on the Proxmox host must be off within it for the NAS to
outlive them. Set each such VM's Shutdown timeout to 90 s or less; a typical VM (in the example, a
ZimaOS VM) stops in well under 30 s (see the [Proxmox guide](docs/setup-proxmox-nut.md)).

Any heartbeat silence looks like a power outage, not only a real one. If the ESP32 cannot reach the
backend for about 3.5 minutes (`OUTAGE_AFTER` + `SHUTDOWN_AFTER`), because the Wi-Fi, the router or
the LAN is down, the servers shut down. During a Wi-Fi loss the ESP32 waits at most 15 s between
attempts (after the first few shorter waits), so once the router is back it rejoins within about 15
to 20 s, at worst about 40 s, and sends a heartbeat right away. Add up to 5 s since the last
heartbeat before the loss, and a router that is down for about 2 3/4 minutes can be enough. Routers often take 2 to 3
minutes to boot, so snooze on the [override page](#override-page) before rebooting the router or
working on the network.

## Documentation

- [Proxmox NUT client setup](docs/setup-proxmox-nut.md)
- [Unraid NUT client setup](docs/setup-unraid-nut.md)
- [Testing](docs/testing.md): firmware checklist, automated integration test, end-to-end test
- Backend unit tests: `cd backend && go test ./...`; firmware native tests:
  `~/.platformio/penv/bin/pio test -e native -d microcontroller`

## License

MIT, see [LICENSE](LICENSE). The hardware (the enclosure design in [hardware/enclosure](hardware/enclosure))
is covered by the same license.

Use at your own risk: this software shuts down your servers. Test it ([docs/testing.md](docs/testing.md))
before you rely on it. Security issues: see [SECURITY.md](SECURITY.md).
