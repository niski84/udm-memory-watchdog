package watchdog

import (
	"fmt"
	"log"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// Config holds all watchdog tuning parameters.
type Config struct {
	ThresholdMB  int  `json:"threshold_mb"`
	IntervalSecs int  `json:"interval_secs"`
	MaxRestarts  int  `json:"max_restarts_day"` // per rolling 24h; 0 = unlimited
	DryRun       bool `json:"dry_run"`
}

// DefaultConfig returns safe production defaults.
func DefaultConfig() Config {
	return Config{
		ThresholdMB:  512,
		IntervalSecs: 240,
		MaxRestarts:  3,
		DryRun:       false,
	}
}

// Event is a single watchdog log entry.
type Event struct {
	At          time.Time `json:"at"`
	Type        string    `json:"type"` // check | warn | restart | skip | error
	MemAvailMB  int       `json:"mem_avail_mb,omitempty"`
	ThresholdMB int       `json:"threshold_mb,omitempty"`
	Message     string    `json:"message"`
}

// Monitor is the core watchdog daemon.
type Monitor struct {
	mu           sync.Mutex
	cfg          Config
	events       []Event
	restartCount int
	restartTimes []time.Time
	lastMemMB    int
	lastCheckAt  time.Time
	running      bool
	stopCh       chan struct{}
	logger       *log.Logger
}

// NewMonitor creates a monitor with the given config and logger.
func NewMonitor(cfg Config, logger *log.Logger) *Monitor {
	return &Monitor{
		cfg:    cfg,
		logger: logger,
	}
}

// Status returns a snapshot of the monitor's state.
func (m *Monitor) Status() (running bool, lastMemMB int, restartCount int, events []Event) {
	m.mu.Lock()
	defer m.mu.Unlock()
	evts := make([]Event, len(m.events))
	copy(evts, m.events)
	return m.running, m.lastMemMB, m.restartCount, evts
}

// RunOnce performs a single memory check and returns whether a restart was triggered.
func (m *Monitor) RunOnce() (restarted bool, err error) {
	mem, err := ReadMemInfo()
	if err != nil {
		m.addEvent(Event{At: now(), Type: "error", Message: "meminfo read: " + err.Error()})
		return false, err
	}
	return m.evaluate(mem), nil
}

// Run starts the polling loop. Blocks until Stop() is called.
func (m *Monitor) Run() {
	m.mu.Lock()
	if m.running {
		m.mu.Unlock()
		return
	}
	m.running = true
	m.stopCh = make(chan struct{})
	m.mu.Unlock()

	m.log("watchdog started — threshold=%dMB interval=%ds max_restarts=%d dry_run=%v",
		m.cfg.ThresholdMB, m.cfg.IntervalSecs, m.cfg.MaxRestarts, m.cfg.DryRun)
	m.addEvent(Event{At: now(), Type: "started",
		Message: fmt.Sprintf("threshold=%dMB interval=%ds", m.cfg.ThresholdMB, m.cfg.IntervalSecs)})

	// Immediate first check
	if mem, err := ReadMemInfo(); err == nil {
		m.evaluate(mem)
	}

	interval := time.Duration(m.cfg.IntervalSecs) * time.Second
	if interval < 30*time.Second {
		interval = 30 * time.Second
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-m.stopCh:
			m.log("watchdog stopped")
			m.addEvent(Event{At: now(), Type: "stopped", Message: "watchdog stopped"})
			return
		case <-ticker.C:
			if mem, err := ReadMemInfo(); err == nil {
				m.evaluate(mem)
			} else {
				m.addEvent(Event{At: now(), Type: "error", Message: "meminfo: " + err.Error()})
			}
		}
	}
}

// Stop halts the polling loop.
func (m *Monitor) Stop() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.running {
		close(m.stopCh)
		m.running = false
	}
}

// evaluate checks memory and restarts if needed. Returns true if restart was triggered.
func (m *Monitor) evaluate(mem MemStats) bool {
	availMB := mem.AvailableMB()
	threshold := m.cfg.ThresholdMB

	m.mu.Lock()
	m.lastMemMB = availMB
	m.lastCheckAt = now()
	m.mu.Unlock()

	if availMB >= threshold {
		m.log("check: %dMB available (threshold %dMB) — OK", availMB, threshold)
		m.addEvent(Event{
			At: now(), Type: "check",
			MemAvailMB: availMB, ThresholdMB: threshold,
			Message: fmt.Sprintf("OK — %dMB available", availMB),
		})
		return false
	}

	// Below threshold
	m.log("WARNING: %dMB available (threshold %dMB)", availMB, threshold)

	// Rate limit check
	if m.cfg.MaxRestarts > 0 {
		m.mu.Lock()
		cutoff := now().Add(-24 * time.Hour)
		recent := 0
		for _, t := range m.restartTimes {
			if t.After(cutoff) {
				recent++
			}
		}
		m.mu.Unlock()
		if recent >= m.cfg.MaxRestarts {
			m.log("SKIP: daily restart limit (%d) reached", m.cfg.MaxRestarts)
			m.addEvent(Event{
				At: now(), Type: "skip",
				MemAvailMB: availMB, ThresholdMB: threshold,
				Message: fmt.Sprintf("low memory (%dMB) but daily limit %d reached", availMB, m.cfg.MaxRestarts),
			})
			return false
		}
	}

	if m.cfg.DryRun {
		m.log("DRY-RUN: would issue 'unifi-os restart' (mem=%dMB)", availMB)
		m.addEvent(Event{
			At: now(), Type: "skip",
			MemAvailMB: availMB, ThresholdMB: threshold,
			Message: fmt.Sprintf("DRY-RUN: would restart (mem=%dMB)", availMB),
		})
		return false
	}

	// Issue restart
	m.log("RESTARTING: issuing 'unifi-os restart'")
	out, err := exec.Command("unifi-os", "restart").CombinedOutput()
	outStr := strings.TrimSpace(string(out))

	m.mu.Lock()
	m.restartCount++
	m.restartTimes = append(m.restartTimes, now())
	// Trim old entries
	cutoff := now().Add(-25 * time.Hour)
	filtered := m.restartTimes[:0]
	for _, t := range m.restartTimes {
		if t.After(cutoff) {
			filtered = append(filtered, t)
		}
	}
	m.restartTimes = filtered
	count := m.restartCount
	m.mu.Unlock()

	msg := fmt.Sprintf("unifi-os restart issued (total: %d)", count)
	if err != nil {
		msg += " error: " + err.Error()
	}
	if outStr != "" {
		msg += " output: " + outStr
	}
	m.log(msg)
	m.addEvent(Event{
		At: now(), Type: "restart",
		MemAvailMB: availMB, ThresholdMB: threshold,
		Message: msg,
	})
	return true
}

func (m *Monitor) addEvent(e Event) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.events = append([]Event{e}, m.events...)
	if len(m.events) > 200 {
		m.events = m.events[:200]
	}
}

func (m *Monitor) log(format string, args ...any) {
	if m.logger != nil {
		m.logger.Printf(format, args...)
	}
}

func now() time.Time { return time.Now().UTC() }
