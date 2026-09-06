# Router Panel for DD-WRT

`ddwrt-r7000p` is the Netgear R7000P DD-WRT variant of Baton Panel. It runs as
one embedded Go binary on Linux ARMv7 and manages the router without systemd.

This branch removes the cellular and hotspot management surface that does not
exist on the router: 4G Modem, SMS, calls, and hotspot settings. Dashboard,
interfaces, files, terminal, system tools, Apple location, Wi-Fi Calling
observation, and the Mihomo proxy panel remain available.

## Verified Router Facts

The target router currently runs DD-WRT `r65953` on `armv7l`:

- `eth1` is the 2.4GHz AP and `eth2` is the 5GHz AP.
- `eth1` is on `br0` at `10.37.64.0/24`; `eth2` is moved to its dedicated
  `br1` bridge at `192.168.50.0/24`.
- The firmware has no usable TPROXY or `physdev` kernel extension, so it cannot
  safely distinguish 5GHz clients while both radios share one bridge.
- `/` is a full read-only squashfs image. Install the panel on persistent
  `/opt` (recommended: USB storage) or an enabled writable `/jffs` volume.

The proxy implementation therefore uses a dedicated 5GHz bridge (`br1`) and
Mihomo TUN policy routing. Only source traffic from the `br1` subnet is routed
to the Mihomo TUN device. The existing 2.4GHz `br0` network is not changed.

## Required DD-WRT Network Layout

Configure this in DD-WRT before deploying the proxy:

1. In **Setup -> Networking**, create bridge `br1` with `192.168.50.1/24`.
2. Move the verified 5GHz interface `eth2` from `br0` to `br1`.
3. Enable a DHCP range for `br1`, for example `192.168.50.64` through
   `192.168.50.253`.
4. Keep `eth1` on the existing `br0` bridge and its `10.37.64.0/24` DHCP
   range unchanged.

After applying the DD-WRT configuration, `brctl show` should place `eth1` on
`br0` and `eth2` on `br1`. If a different subnet is used, update
`scripts/ddwrt/mihomo.env` before deployment.

## Build

```bash
./scripts/build-ddwrt.sh
./scripts/fetch-mihomo-ddwrt.sh
```

The CPU is ARMv7, but DD-WRT does not expose VFP in `/proc/cpuinfo`; the panel
therefore builds as `linux/arm` with `GOARM=5` for compatibility. The Mihomo
script likewise downloads the official `mihomo-linux-armv5` compatibility asset.

## Deploy

The deploy script refuses to use volatile `/tmp`; create and mount a writable
persistent target first. USB-backed storage is recommended. DD-WRT may assign
the same USB drive a different device name such as `sda1` or `sdb1` after a
reboot, so do not rely on that name remaining fixed. The panel resolves its
active installation through `/tmp/baton-panel` at startup.

```bash
BATON_DDWRT_HOME=/opt/baton-panel ./scripts/deploy-ddwrt.sh my-ddwrt
```

It preserves an existing `config.yaml`, `mihomo/config.yaml`, and
`mihomo/mihomo.env`, then starts the panel at `https://10.37.64.1:8080`.

To start the panel after every router reboot, add the following script in
**Administration -> Commands -> Save Startup**. It waits for the USB drive and
finds the installation regardless of whether DD-WRT names it `sda1` or `sdb1`:

```sh
(
  attempts=0
  while [ "$attempts" -lt 90 ]; do
    for base in /tmp/mnt/sd*/baton-panel; do
      [ -x "$base/bin/ddwrt-startup" ] || continue
      BATON_DDWRT_HOME="$base" "$base/bin/ddwrt-startup" >/tmp/baton-panel-startup.log 2>&1 &
      exit 0
    done
    sleep 2
    attempts=$((attempts + 1))
  done
) &
```

## Proxy Behaviour

The panel starts and stops `mihomo-control` instead of a systemd unit. On
start it waits for Mihomo's `Mihomo` TUN device and installs:

- `ip rule from 192.168.50.0/24 lookup 789`
- a default route through the TUN device in table `789`
- direct routes for the 5GHz bridge and the existing `br0` LAN

On stop it removes only that rule and route table, returning 5GHz clients to
the router's normal WAN path. Node add/delete and selector changes are applied
to the persistent installation's `mihomo/config.yaml` and restart Mihomo
atomically.

`scripts/ddwrt/mihomo.env` is the only place to change the proxy bridge,
subnets, table, or TUN device name.

## Apple Location (Optional)

The Apple location module stays available for clients on `br1`. Before turning
it on in the panel, add the following line in **Services -> Services ->
Additional DNSMasq Options**, then save and apply the DD-WRT setting:

```text
conf-dir=/opt/baton-panel/dnsmasq
```

The deploy script creates that persistent directory. When the module is
enabled, it writes only its own hostname override there and sends dnsmasq a
SIGHUP; disabling it removes that one file and reloads dnsmasq again. The
current router uses DD-WRT HTTP on port 80, so port 443 is available for the
location TLS listener. Do not enable DD-WRT's built-in HTTPS management or
another port-443 service while Apple location interception is enabled.

## Notes

- The router branch does not modify DD-WRT NVRAM, radio settings, DHCP, or
  firewall configuration by itself.
- The R7000P's 256MB RAM is adequate for the panel and Mihomo, but persistent
  storage is required for binaries, node configuration, certificates, and
  shared files.
