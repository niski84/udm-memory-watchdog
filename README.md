# udm-memory-watchdog

On-device memory watchdog for UniFi Dream Machine Pro. Monitors `/proc/meminfo` and issues `unifi-os restart` when available memory drops below a configurable threshold.

## Why

The UDM Pro has 4 GB of RAM and runs Network, Protect, IPS (Suricata), MongoDB, PostgreSQL, and several other services simultaneously. Known memory leaks in `unifi-protect` and the Java-based Network application (`ace.jar`) cause available memory to gradually decline over 12-24 hours until the system becomes unresponsive.

We hit this problem repeatedly on our own UDM Pro (87%+ memory usage with 1.7 GB swap active) and found [pridkett/udm-pro-memory-monitor](https://github.com/pridkett/udm-pro-memory-monitor), which monitors via SSH from an external host. We wanted the watchdog to run directly **on** the UDM Pro itself so there are no external dependencies and it can react faster. This project is that rewrite.

## How it works

- Reads `/proc/meminfo` locally (no SSH, no external dependencies)
- If `MemAvailable` drops below the threshold, runs `unifi-os restart` (software-only restart, not a hardware reboot)
- Rate-limited: max N restarts per rolling 24-hour window (default 3)
- Dry-run mode for safe testing
- Installs as a systemd service with `/data/on_boot.d/` persistence so it survives firmware updates

> **Full-featured version**: This watchdog is also integrated into [UniFi Smash Deck](https://github.com/niski84/unifi-smash-deck), which adds a web UI, SSH-based remote deployment, system.properties editing, process scan analysis, and more.

## Install

SSH into your UDM Pro and run:

```bash
# Download the ARM64 binary (or build from source)
curl -Lo /tmp/udm-memory-watchdog \
  https://github.com/niski84/udm-memory-watchdog/releases/latest/download/udm-memory-watchdog-arm64
chmod +x /tmp/udm-memory-watchdog

# Install with defaults (threshold=512MB, interval=240s, max 3 restarts/day)
/tmp/udm-memory-watchdog install

# Or customize:
/tmp/udm-memory-watchdog install --threshold 384 --interval 180 --max-restarts 5
```

This creates:
- `/data/udm-memory-watchdog/` — binary, log file, config (persists across firmware updates)
- `/etc/systemd/system/udm-memory-watchdog.service` — systemd unit (re-created on boot)
- `/data/on_boot.d/50-udm-memory-watchdog.sh` — re-installs service after firmware updates

## Commands

```
udm-memory-watchdog run          # Run daemon (what systemd calls)
udm-memory-watchdog check        # One-shot: check memory, restart if needed, exit
udm-memory-watchdog status       # Print memory + service status as JSON
udm-memory-watchdog install      # Set up systemd service + on_boot.d persistence
udm-memory-watchdog uninstall    # Stop and remove everything
udm-memory-watchdog version      # Print version
```

### Flags

| Flag | Default | Description |
|------|---------|-------------|
| `--threshold` | 512 | MemAvailable threshold in MB |
| `--interval` | 240 | Poll interval in seconds |
| `--max-restarts` | 3 | Max restarts per 24h (0 = unlimited) |
| `--dry-run` | false | Log intent but don't actually restart |

## Build from source

```bash
# Native (for testing)
make build

# ARM64 for UDM Pro
make build-arm64

# Then SCP to your UDM:
scp udm-memory-watchdog-arm64 root@192.168.1.1:/tmp/udm-memory-watchdog
ssh root@192.168.1.1 '/tmp/udm-memory-watchdog install'
```

## Uninstall

```bash
ssh root@<your-udm-ip> '/data/udm-memory-watchdog/udm-memory-watchdog uninstall'
```

## Logs

```bash
# Live tail
tail -f /data/udm-memory-watchdog/watchdog.log

# Or via journalctl
journalctl -u udm-memory-watchdog -f
```

## Credits

Inspired by [pridkett/udm-pro-memory-monitor](https://github.com/pridkett/udm-pro-memory-monitor). The key difference is this runs on-device rather than from an external SSH client, and installs as a persistent systemd service.

Persistence across firmware updates uses the [on_boot.d](https://github.com/unifi-utilities/unifios-utilities) pattern from the UniFi community.
