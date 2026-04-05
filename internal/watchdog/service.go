package watchdog

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const (
	// InstallDir is under /data/ so it persists across firmware updates.
	InstallDir  = "/data/udm-memory-watchdog"
	BinaryPath  = InstallDir + "/udm-memory-watchdog"
	LogPath     = InstallDir + "/watchdog.log"
	ConfigPath  = InstallDir + "/config.json"
	ServiceName = "udm-memory-watchdog"
	ServicePath = "/etc/systemd/system/" + ServiceName + ".service"
	OnBootDir   = "/data/on_boot.d"
	OnBootPath  = OnBootDir + "/50-udm-memory-watchdog.sh"
)

// ServiceUnit returns the systemd unit file content for the given config.
func ServiceUnit(cfg Config) string {
	args := fmt.Sprintf("run --threshold %d --interval %d --max-restarts %d",
		cfg.ThresholdMB, cfg.IntervalSecs, cfg.MaxRestarts)
	if cfg.DryRun {
		args += " --dry-run"
	}
	return fmt.Sprintf(`[Unit]
Description=UDM Memory Watchdog
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
ExecStart=%s %s
Restart=always
RestartSec=30
StandardOutput=append:%s
StandardError=append:%s

[Install]
WantedBy=multi-user.target
`, BinaryPath, args, LogPath, LogPath)
}

// OnBootScript returns the shell script for /data/on_boot.d/ that re-installs
// the systemd service after a firmware update wipes /etc/systemd/system/.
func OnBootScript() string {
	return fmt.Sprintf(`#!/bin/bash
# Re-install UDM Memory Watchdog service after firmware update.
# This script is run by unifios-utilities / unifi-common on every boot.
if [ -x %s ]; then
    %s install --quiet
fi
`, BinaryPath, BinaryPath)
}

// Install sets up the binary, systemd service, and on_boot.d persistence script.
// If quiet is true, suppress stdout output.
func Install(cfg Config, selfPath string, quiet bool) error {
	say := func(format string, args ...any) {
		if !quiet {
			fmt.Printf(format+"\n", args...)
		}
	}

	// 1. Create install directory
	if err := os.MkdirAll(InstallDir, 0o755); err != nil {
		return fmt.Errorf("mkdir %s: %w", InstallDir, err)
	}

	// 2. Copy binary to install dir (unless already there)
	absSelf, _ := filepath.Abs(selfPath)
	if absSelf != BinaryPath {
		say("copying binary → %s", BinaryPath)
		data, err := os.ReadFile(absSelf)
		if err != nil {
			return fmt.Errorf("read self: %w", err)
		}
		if err := os.WriteFile(BinaryPath, data, 0o755); err != nil {
			return fmt.Errorf("write %s: %w", BinaryPath, err)
		}
	}

	// 3. Write systemd unit
	say("writing systemd unit → %s", ServicePath)
	if err := os.WriteFile(ServicePath, []byte(ServiceUnit(cfg)), 0o644); err != nil {
		return fmt.Errorf("write service: %w", err)
	}

	// 4. Write on_boot.d script for persistence across firmware updates
	if err := os.MkdirAll(OnBootDir, 0o755); err == nil {
		say("writing on_boot.d script → %s", OnBootPath)
		_ = os.WriteFile(OnBootPath, []byte(OnBootScript()), 0o755)
	}

	// 5. Reload systemd and enable + start the service
	say("enabling and starting service")
	run("systemctl", "daemon-reload")
	run("systemctl", "enable", ServiceName)
	run("systemctl", "start", ServiceName)

	say("installed successfully")
	return nil
}

// Uninstall stops and removes the service, on_boot.d script, and optionally the binary.
func Uninstall(removeBinary bool, quiet bool) error {
	say := func(format string, args ...any) {
		if !quiet {
			fmt.Printf(format+"\n", args...)
		}
	}

	// 1. Stop and disable systemd service
	say("stopping service")
	run("systemctl", "stop", ServiceName)
	run("systemctl", "disable", ServiceName)
	os.Remove(ServicePath)
	run("systemctl", "daemon-reload")

	// 2. Remove on_boot.d script
	say("removing on_boot.d script")
	os.Remove(OnBootPath)

	// 3. Optionally remove binary + install dir
	if removeBinary {
		say("removing %s", InstallDir)
		os.RemoveAll(InstallDir)
	} else {
		say("keeping %s (binary and logs preserved)", InstallDir)
	}

	say("uninstalled successfully")
	return nil
}

// ServiceStatus returns the current systemd service status (active/inactive/failed/not-found).
func ServiceStatus() string {
	out, _ := exec.Command("systemctl", "is-active", ServiceName).CombinedOutput()
	return strings.TrimSpace(string(out))
}

// IsInstalled returns true if the binary exists at the install path.
func IsInstalled() bool {
	_, err := os.Stat(BinaryPath)
	return err == nil
}

func run(name string, args ...string) {
	_ = exec.Command(name, args...).Run()
}
