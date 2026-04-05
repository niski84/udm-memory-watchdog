package watchdog

import (
	"fmt"
	"os"
	"strings"
)

// MemStats holds parsed /proc/meminfo values in KB.
type MemStats struct {
	TotalKB     int64
	FreeKB      int64
	AvailableKB int64
	BuffersKB   int64
	CachedKB    int64
	SwapTotalKB int64
	SwapFreeKB  int64
}

// AvailableMB returns MemAvailable in megabytes.
func (m MemStats) AvailableMB() int { return int(m.AvailableKB / 1024) }

// UsedPct returns the used-memory percentage.
func (m MemStats) UsedPct() float64 {
	if m.TotalKB == 0 {
		return 0
	}
	used := m.TotalKB - m.AvailableKB
	return float64(used) / float64(m.TotalKB) * 100
}

// SwapUsedMB returns swap in use in megabytes.
func (m MemStats) SwapUsedMB() int { return int((m.SwapTotalKB - m.SwapFreeKB) / 1024) }

// ReadMemInfo reads and parses /proc/meminfo from the local filesystem.
func ReadMemInfo() (MemStats, error) {
	return ReadMemInfoFrom("/proc/meminfo")
}

// ReadMemInfoFrom parses meminfo from an arbitrary path (useful for testing).
func ReadMemInfoFrom(path string) (MemStats, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return MemStats{}, fmt.Errorf("read %s: %w", path, err)
	}
	return ParseMemInfo(string(raw)), nil
}

// ParseMemInfo parses the text content of /proc/meminfo.
func ParseMemInfo(raw string) MemStats {
	m := MemStats{}
	fields := map[string]*int64{
		"MemTotal":     &m.TotalKB,
		"MemFree":      &m.FreeKB,
		"MemAvailable": &m.AvailableKB,
		"Buffers":      &m.BuffersKB,
		"Cached":       &m.CachedKB,
		"SwapTotal":    &m.SwapTotalKB,
		"SwapFree":     &m.SwapFreeKB,
	}
	for _, line := range strings.Split(raw, "\n") {
		parts := strings.Fields(line)
		if len(parts) < 2 {
			continue
		}
		key := strings.TrimSuffix(parts[0], ":")
		if ptr, ok := fields[key]; ok {
			fmt.Sscanf(parts[1], "%d", ptr)
		}
	}
	return m
}
