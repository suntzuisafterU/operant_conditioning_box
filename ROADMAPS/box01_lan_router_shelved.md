# RATS Roadmap

Living document. Tracks intended directions, attempted approaches, and lessons from approaches that did not pan out.

---

## Attempted: box-01 as isolated LAN router (status: did not work out)

### Goal

Use the box-01 Raspberry Pi (router crew leader) as the gateway/DHCP/DNS provider for an isolated wired LAN connecting box-02..N (and, for debug, a directly-plugged laptop). WiFi on each Pi remains the path to the internet; eth0 is the intra-fleet bus.

### Design

Implemented in [scripts/rpi_first_boot.sh](scripts/rpi_first_boot.sh) under the `if [ "$DESIRED_HOSTNAME" = "box-01" ]` branch:

- **NetworkManager profile `lan`** binds `eth0` to static `192.168.50.1/24`, with `ipv4.gateway ""`, `ipv4.never-default yes`, `ipv4.route-metric 400` so the LAN never steals the default route from WiFi.
- **`dnsmasq` on eth0** with `bind-interfaces`, `domain=lan`, `local=/lan/`, `expand-hosts`, DHCP pool `192.168.50.50-200/12h`. No upstream `server=` lines (isolated).
- Client Pis (box-02..N) take the generic static-IP path ([L168-232](scripts/rpi_first_boot.sh#L168-L232)), which sets `ipv4.never-default yes` and `ipv4.ignore-auto-dns yes` on their eth0 so WiFi keeps default route + DNS.
- Box-01 first-boot is skipped from the generic static-IP block ([L168](scripts/rpi_first_boot.sh#L168)) since it owns the gateway address itself.

### What broke

1. **NetworkManager profile collision.** The default auto-created profile (e.g. "Wired connection 1", `ipv4.method auto`) was not deleted before adding `lan`. On boot, the auto profile sometimes won eth0 — leaving the interface in DHCP-client mode waiting for a lease that never came. Eth0 had no IP, dnsmasq's `bind-interfaces` had nothing to bind to, and any client (or laptop) plugged in got APIPA.

2. **DHCP gateway push.** `dhcp-option=option:router,192.168.50.1` was sent to clients. With no NAT or forwarding on box-01, this default route blackholed client internet traffic. On clients also on WiFi, the eth0-pushed default could shadow the WiFi default depending on metric — symptom looked like "internet died when cable plugged in".

3. **DHCP DNS push.** `dhcp-option=option:dns-server,192.168.50.1` forced clients to use a resolver with no upstream — all non-`.lan` lookups returned SERVFAIL. Clients lacking `ipv4.ignore-auto-dns yes` (i.e. plain DHCP, no static config) lost public DNS resolution.

4. **Silent dnsmasq install/start failure.** Both `apt-get install dnsmasq` and `systemctl enable --now dnsmasq` only logged warnings on failure. Box-01 would come up with a static IP but no DHCP server; the failure was not surfaced until a client failed to lease.

5. **Windows laptop direct-cable case.** Combination of (1) and (4) meant the laptop saw link but no DHCP, fell back to APIPA `169.254.x.x`, and could not reach `192.168.50.1`. Even with the link working, Windows mDNS support is patchy (requires Bonjour or Win10 1803+), so `box-01.local` was unreliable.

### Mitigations applied

The first-boot script was patched (commits TBD) to:

- Delete every NM profile bound to `eth0` other than `lan` before activation.
- Add explicit `ipv4.ignore-auto-dns yes`, `ipv4.dns ""`, `ipv6.method ignore`, `connection.autoconnect yes`, `connection.autoconnect-priority 100` on the `lan` profile.
- Suppress DHCP options 3 and 6 (`dhcp-option=3`, `dhcp-option=6`) so clients keep their own gateway and DNS.
- Add `dhcp-authoritative` for faster lease recovery after box-01 reboot.
- Promote dnsmasq install/start failures from `warn` to `die` (box-01 is unusable without it).

### Why this is shelved anyway

Even with the patches, the box-01-as-router design is operationally fragile:

- Single point of failure for the entire fleet LAN.
- Requires every client to either be on the generic static-IP path (with `ipv4.never-default yes`) or to never DHCP from box-01 — easy to get wrong on re-provision.
- Direct-cable debug from a Windows host is awkward (mDNS + IP-only-reachable + no internet through the cable).
- Adds a dnsmasq dependency and a custom NM profile-collision dance to first-boot, which already does enough.
- No NAT / forwarding means the LAN is isolated — limiting the use cases for which a router is actually needed.

### Current state

- box-01 router code remains in [scripts/rpi_first_boot.sh](scripts/rpi_first_boot.sh) behind the `box-01` hostname check.
- Treat as not-recommended. Do not flash new boxes with hostname `box-01` expecting a working router until either (a) the design is replaced or (b) the patched script has been re-verified end-to-end against a Windows laptop and at least one client Pi.

### Next direction (TBD)

Options to consider, none committed:

- Drop the router role entirely; have all Pis use WiFi for both fleet coordination and internet, with mDNS for discovery.
- Use a real off-the-shelf small switch/router for the LAN segment and leave the Pis as pure clients.
- If a Pi-based router is still wanted, redesign around `systemd-networkd` (more predictable than NM for headless static config) and add explicit NAT/forwarding so the LAN is not isolation-only.
