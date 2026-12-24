# Unraid NAS (`<nas-ip>`): NUT client setup

Do this once. It makes Unraid watch the virtual UPS `storage` served by the backend VM and shut down cleanly (stopping the array) when that UPS reports `OB LB`.

`<backend-vm-ip>` below is the LAN IP of the backend VM (the host that runs the Docker containers, not a VM on the Proxmox host). It must be a fixed IP (DHCP reservation).

## Prerequisites

- Unraid 7.3.4 or newer.
- The backend stack is running and its NUT container publishes port `3493` on `<backend-vm-ip>`.
- You know `NUT_USER` (default `upsmon_remote`) and `NUT_PASSWORD` from `deploy/.env`.
- Unraid can reach `<backend-vm-ip>:3493`.

## 1. Install the plugin

1. In the Unraid web UI open the Apps tab (Community Applications) and search for **"Network UPS Tools (NUT) v3"** (author andrebrait).
2. Install it.

Do not use the older "NUT for UNRAID" plugin (desertwitch). It reached end of support on 2026-11-30.

## 2. Turn off the APC daemon

Go to Settings, then UPS Settings. Set "Start APC UPS daemon" to **No**. The NUT plugin warns if apcupsd is running, and the two must not both run.

## 3. Configure the NUT plugin

Open the NUT plugin's settings page (from the Settings page, under the UPS or NUT entry added by the plugin). Set:

| Setting | Value |
|---|---|
| NUT Mode | `Slave` |
| NUT Master IP | `<backend-vm-ip>` |
| UPS Name | `storage` |
| NUT Monitor Username | `NUT_USER` (default `upsmon_remote`) |
| NUT Monitor Password | `NUT_PASSWORD` |
| Shutdown Mode | `None (the UPS decides)` |

Notes:

- Fill the **NUT Monitor** username and password fields. Do not use the separate "Slave" user fields.
- **Shutdown Mode must be "None (the UPS decides)".** In this mode Unraid shuts down only when the UPS reports `LB`. The plugin's default, "Time on Battery" (240 s), would shut Unraid down 4 minutes after it sees `OB`, on its own clock: possibly before Proxmox and its VMs have stopped, and inside the wait if you lengthen `SHUTDOWN_AFTER`.
- Leave the other settings alone unless you know you need them. Apply or save the settings, then make sure the NUT service is started (the plugin's start/enable control, if it shows as stopped).

## 4. Verify

1. On the plugin's page use "Connection Test". It should succeed.
2. The plugin's status/dashboard should show the UPS with status `OL`.
3. From an Unraid terminal:

   ```sh
   upsc storage@<backend-vm-ip>
   ```

   Expected output includes:

   ```
   ups.status: OL
   battery.charge: 100
   battery.runtime: 3600
   ```

- `Init SSL without certificate database` printed on stderr is harmless; ignore it on every `upsc` call.
- `Error: Driver not connected` means the backend is stopped or stale. Check the backend containers.
- If the connection test fails with an authentication error, recheck the NUT Monitor username/password against `deploy/.env`.

## What happens during an outage

Unraid is deliberately released last, so it outlives the VMs on the Proxmox host (for example a VM whose media apps read from the NAS shares).

1. About 30 s after the ESP32 stops sending heartbeats, the backend declares an outage. `storage` goes to `OB` right away (Unraid sees it at its next poll, within a few seconds); you get the first email.
2. For the next 3 minutes (`SHUTDOWN_AFTER`) `storage` stays `OB`. Nothing shuts down.
3. If power returns in that window, status goes back to `OL` and nothing happens.
4. After 3 minutes Proxmox (`compute`) goes to `OB LB` and shuts down along with its VMs.
5. `storage` goes to `OB LB` only once Proxmox (`<proxmox-ip>:8006`, from `STORAGE_WAITS_FOR`) has stopped answering (plus 30 s), which happens only after Proxmox has shut its VMs down; or 3 minutes after Proxmox's shutdown started (`STORAGE_MAX_WAIT`), whichever comes first. Unraid then stops the array and powers off (about 2 to 3 minutes).
6. Once the power is back, the ESP32's next heartbeat puts both UPSes back to `OL`. If the ESP32 is not back (dead or unplugged), they stay `OB LB` and a server you power on shuts itself down again: first snooze on the override page (`http://<backend-vm-ip>:8080/override`), then power the servers on. See [After an outage, if the ESP32 is not back](../README.md#after-an-outage-if-the-esp32-is-not-back).

## Early shutdown if contact is lost

This is the fail-safe. If Unraid loses contact with the virtual UPS while the last known status was `OB` (anywhere in the outage window, not only after `LB`), it treats the UPS as critical and shuts down. That covers the backend dying mid-outage. The Unraid NUT v3 plugin ships NUT 2.8.1 or newer, so this happens on the first failed poll (NUT 2.8.0 would wait `DEADTIME`, 15 s). If the last known status was `OL`, Unraid only logs "communications lost" warnings.

## Testing without shutting down

See the "End-to-end test" section of [testing.md](testing.md#end-to-end-test). Do not simulate an outage on the real NAS until you have read it: reaching `OB LB` really shuts Unraid down. A safe check at any time is "Connection Test" and `upsc storage@<backend-vm-ip>` showing `OL`.
