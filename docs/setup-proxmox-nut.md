# Proxmox host (`<proxmox-ip>`): NUT client setup

Do this once. It makes Proxmox watch the virtual UPS `compute` served by the backend VM and shut itself down (and the VMs on it, such as a VM whose apps use NAS shares; in the example, a ZimaOS VM) when that UPS reports `OB LB`.

`<proxmox-ip>` below is the LAN IP of this Proxmox host; put `<proxmox-ip>:8006` in `STORAGE_WAITS_FOR`. `<backend-vm-ip>` is the LAN IP of the backend VM (the host that runs the Docker containers, not a VM on this Proxmox host). Both must be fixed IPs (DHCP reservations).

## Prerequisites

- The backend stack is running (`docker compose up -d --build` in `deploy/`) and its NUT container publishes port `3493` on `<backend-vm-ip>`.
- You know `NUT_USER` (default `upsmon_remote`) and `NUT_PASSWORD` from `deploy/.env`.
- Root SSH (or the web shell) on the Proxmox host.
- Proxmox can reach `<backend-vm-ip>:3493`.

## 1. Install the client

```sh
apt update
apt install nut-client
```

## 2. Set netclient mode

Edit `/etc/nut/nut.conf` so it contains exactly one active `MODE` line:

```
MODE=netclient
```

Only the NUT client (`nut-monitor`) is needed. `nut-server` and `nut-driver` are not used in netclient mode and can stay disabled.

## 3. Configure upsmon

Edit `/etc/nut/upsmon.conf`. Add (or replace the existing example lines for) these two settings. Use your real password and the backend VM IP; keep `1`, `compute` and `secondary` as written:

```
MONITOR compute@<backend-vm-ip> 1 upsmon_remote <password> secondary
SHUTDOWNCMD "/sbin/shutdown -h +0"
```

If you changed `NUT_USER` in `deploy/.env`, use that name instead of `upsmon_remote`.

The file now holds the password, so restrict it:

```sh
chown root:nut /etc/nut/upsmon.conf
chmod 640 /etc/nut/upsmon.conf
```

## 4. Start the monitor

```sh
systemctl enable --now nut-monitor
systemctl status nut-monitor
```

`status` should say `active (running)`. If you edit `SHUTDOWNCMD` later, a reload is not enough: run `systemctl restart nut-monitor`.

## 5. Verify

From the Proxmox host:

```sh
upsc compute@<backend-vm-ip>
```

Expected: a list of variables including

```
ups.status: OL
battery.charge: 100
battery.runtime: 3600
```

- `Init SSL without certificate database` printed on stderr is harmless; ignore it on every `upsc` call.
- `OL` is the normal status. During an outage it becomes `OB` (for the 3-minute window, `SHUTDOWN_AFTER`), then `OB LB` when this server must shut down.
- `Error: Driver not connected` means the backend is stopped or stale (no fresh heartbeat processing for `BACKEND_STALE_AFTER`). Check the backend containers.
- Also check `journalctl -u nut-monitor -n 20`: it should show no "communications lost" or authentication errors. Authentication errors mean the user/password in `upsmon.conf` don't match `deploy/.env`.

## 6. VM shutdown behaviour

When Proxmox shuts down, `pve-guests` stops every running VM before the host (and its web UI on `:8006`) goes down: it sends a shutdown request and force-stops the VM after its Shutdown timeout. The backend only watches `:8006`, so this timeout bounds how long the NAS waits for Proxmox. In the Proxmox web UI:

Do this for each VM whose apps use the NAS shares (in the example, a ZimaOS VM):

1. Select the VM, then Options.
2. Edit "Start/Shutdown order" and set "Shutdown timeout" to `90` seconds or less. A typical VM (such as ZimaOS) stops in well under 30 s, so this only matters if it hangs. The NAS waits at most 3 minutes (`STORAGE_MAX_WAIT`) for Proxmox, counted from the moment `compute` goes `OB LB`. Proxmox reacts within about 30 s and force-stops the VM after at most 90 s, so the VM is off about two minutes into that wait, even if the host itself is slow to power off and the wait runs out first. A longer timeout risks the NAS going first. If the field is empty, Proxmox uses its default of 180 s, which is too long, so set it explicitly. If Proxmox stops other VMs before this one (a different shutdown order), their timeouts add to this.

   The same from the Proxmox host shell (`<vmid>` is the VM's ID):

   ```sh
   qm set <vmid> --startup down=90
   ```

   This replaces the whole "Start/Shutdown order" setting, so add `order=` and `up=` (comma-separated, e.g. `order=2,up=30,down=90`) if you had set them.
3. Edit "QEMU Guest Agent". Turn it on only if `qemu-guest-agent` is actually running inside the VM. If it is enabled but the agent isn't running, Proxmox waits the full timeout and then force-stops the VM. If unsure, leave it off so a normal ACPI shutdown is used.

## What happens during an outage

1. About 30 s after the ESP32 stops sending heartbeats, the backend declares an outage. `compute` (and `storage`) go to `OB` right away (Proxmox sees it at its next poll, within a few seconds) and you get the first email.
2. The backend waits 3 minutes (`SHUTDOWN_AFTER`). `compute` (and `storage`) stay `OB` for this window. Nothing shuts down, and Proxmox logs that it is on battery.
3. If power returns during the window, status goes back to `OL` and nothing shuts down.
4. After 3 minutes, `compute` reads `OB LB`. Proxmox runs `SHUTDOWNCMD`; its VMs are stopped (each up to the timeout above), then the host powers off.
5. Unraid (`storage`) follows later, once Proxmox (`:8006`) has stopped answering (plus 30 s), which happens only after Proxmox has shut its VMs down; or 3 minutes after Proxmox's shutdown started (`STORAGE_MAX_WAIT`), whichever comes first.
6. Once the power is back, the ESP32's next heartbeat puts both UPSes back to `OL`. If the ESP32 is not back (dead or unplugged), they stay `OB LB` and a server you power on shuts itself down again: first snooze on the override page (`http://<backend-vm-ip>:8080/override`), then power the servers on. See [After an outage, if the ESP32 is not back](../README.md#after-an-outage-if-the-esp32-is-not-back).

## Early shutdown if contact is lost

This is the fail-safe. If Proxmox loses contact with the virtual UPS while the last known status was `OB` (anywhere in the outage window, not only after `LB`), it treats the UPS as critical and shuts down. That covers the backend dying mid-outage. With NUT 2.8.1 or newer (Proxmox VE 9) this happens on the first failed poll; with NUT 2.8.0 (Proxmox VE 8) after `DEADTIME` (15 s). If the last known status was `OL`, Proxmox only logs "communications lost" warnings.

## Testing without shutting down

See the "End-to-end test" section of [testing.md](testing.md#end-to-end-test). Until you have read it, do not simulate an outage on real hardware: reaching `OB LB` really shuts the host down. A safe check at any time is `upsc compute@<backend-vm-ip>` showing `OL`.
