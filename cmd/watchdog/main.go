package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/niski84/udm-memory-watchdog/internal/watchdog"
)

const version = "1.0.0"

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(1)
	}

	switch os.Args[1] {
	case "run":
		cmdRun(os.Args[2:])
	case "check":
		cmdCheck(os.Args[2:])
	case "status":
		cmdStatus()
	case "install":
		cmdInstall(os.Args[2:])
	case "uninstall":
		cmdUninstall(os.Args[2:])
	case "version":
		fmt.Println("udm-memory-watchdog", version)
	case "help", "-h", "--help":
		usage()
	default:
		fmt.Fprintf(os.Stderr, "unknown command: %s\n", os.Args[1])
		usage()
		os.Exit(1)
	}
}

func usage() {
	fmt.Print(`udm-memory-watchdog — on-device memory watchdog for UniFi Dream Machine Pro

Usage:
  udm-memory-watchdog <command> [flags]

Commands:
  run          Run the watchdog daemon (used by systemd)
  check        One-shot: check memory, restart if below threshold, then exit
  status       Show memory info and service status
  install      Install as systemd service with on_boot.d persistence
  uninstall    Stop and remove the service
  version      Print version

Flags (for run, check, install):
  --threshold    MemAvailable threshold in MB (default: 512)
  --interval     Poll interval in seconds (default: 240, run only)
  --max-restarts Max restarts per 24h (default: 3, 0=unlimited)
  --dry-run      Log intent but don't actually restart

`)
}

func configFlags(fs *flag.FlagSet) *watchdog.Config {
	cfg := watchdog.DefaultConfig()
	fs.IntVar(&cfg.ThresholdMB, "threshold", cfg.ThresholdMB, "MemAvailable threshold (MB)")
	fs.IntVar(&cfg.IntervalSecs, "interval", cfg.IntervalSecs, "Poll interval (seconds)")
	fs.IntVar(&cfg.MaxRestarts, "max-restarts", cfg.MaxRestarts, "Max restarts per 24h (0=unlimited)")
	fs.BoolVar(&cfg.DryRun, "dry-run", cfg.DryRun, "Log only, don't restart")
	return &cfg
}

func cmdRun(args []string) {
	fs := flag.NewFlagSet("run", flag.ExitOnError)
	cfg := configFlags(fs)
	_ = fs.Parse(args)

	logger := log.New(os.Stdout, "", log.LstdFlags|log.LUTC)
	m := watchdog.NewMonitor(*cfg, logger)

	// Graceful shutdown on SIGTERM/SIGINT
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGTERM, syscall.SIGINT)
	go func() {
		<-sig
		logger.Println("received signal, stopping")
		m.Stop()
	}()

	m.Run() // blocks until Stop()
}

func cmdCheck(args []string) {
	fs := flag.NewFlagSet("check", flag.ExitOnError)
	cfg := configFlags(fs)
	_ = fs.Parse(args)

	logger := log.New(os.Stdout, "", log.LstdFlags|log.LUTC)
	m := watchdog.NewMonitor(*cfg, logger)
	restarted, err := m.RunOnce()
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
	if restarted {
		os.Exit(2) // non-zero to indicate restart was triggered
	}
}

func cmdStatus() {
	mem, err := watchdog.ReadMemInfo()
	if err != nil {
		fmt.Fprintf(os.Stderr, "error reading meminfo: %v\n", err)
		os.Exit(1)
	}

	svcStatus := watchdog.ServiceStatus()
	installed := watchdog.IsInstalled()

	info := map[string]any{
		"installed":       installed,
		"service_status":  svcStatus,
		"mem_total_mb":    mem.TotalKB / 1024,
		"mem_available_mb": mem.AvailableMB(),
		"mem_free_mb":     mem.FreeKB / 1024,
		"mem_used_pct":    fmt.Sprintf("%.1f%%", mem.UsedPct()),
		"swap_used_mb":    mem.SwapUsedMB(),
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(info)
}

func cmdInstall(args []string) {
	fs := flag.NewFlagSet("install", flag.ExitOnError)
	cfg := configFlags(fs)
	quiet := fs.Bool("quiet", false, "Suppress output")
	_ = fs.Parse(args)

	self, err := os.Executable()
	if err != nil {
		fmt.Fprintf(os.Stderr, "cannot determine executable path: %v\n", err)
		os.Exit(1)
	}

	if err := watchdog.Install(*cfg, self, *quiet); err != nil {
		fmt.Fprintf(os.Stderr, "install failed: %v\n", err)
		os.Exit(1)
	}
}

func cmdUninstall(args []string) {
	fs := flag.NewFlagSet("uninstall", flag.ExitOnError)
	removeBinary := fs.Bool("remove-binary", true, "Also remove binary and logs")
	quiet := fs.Bool("quiet", false, "Suppress output")
	_ = fs.Parse(args)

	if err := watchdog.Uninstall(*removeBinary, *quiet); err != nil {
		fmt.Fprintf(os.Stderr, "uninstall failed: %v\n", err)
		os.Exit(1)
	}
}
