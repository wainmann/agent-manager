//go:build android

package sysstat

import (
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/distatus/battery"
)

const (
	androidBatteryRefresh   = 15 * time.Second
	androidBatteryTimeout   = 2 * time.Second
	androidBatteryWaitDelay = 500 * time.Millisecond
)

// batterySource is swappable in tests for a fake battery source.
var batterySource = cachedAndroidBattery

var androidBatteryProbe = readTermuxBattery

var androidBatteryCache struct {
	mu   sync.Mutex
	at   time.Time
	last []*battery.Battery
	err  error
}

func cachedAndroidBattery() ([]*battery.Battery, error) {
	androidBatteryCache.mu.Lock()
	defer androidBatteryCache.mu.Unlock()
	if !androidBatteryCache.at.IsZero() && time.Since(androidBatteryCache.at) < androidBatteryRefresh {
		return androidBatteryCache.last, androidBatteryCache.err
	}
	androidBatteryCache.last, androidBatteryCache.err = androidBatteryProbe()
	androidBatteryCache.at = time.Now()
	return androidBatteryCache.last, androidBatteryCache.err
}

// readTermuxBattery queries Termux:API when available, because SELinux blocks
// unprivileged reads of /sys/class/power_supply on modern Android.
// termux-api forks a helper child that holds stderr, so the command runs in
// its own process group with a bounded WaitDelay to avoid stalling the poller.
func readTermuxBattery() ([]*battery.Battery, error) {
	path, err := exec.LookPath("termux-battery-status")
	if err != nil {
		return battery.GetAll()
	}
	ctx, cancel := context.WithTimeout(context.Background(), androidBatteryTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, path)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = androidBatteryWaitDelay
	cmd.Cancel = func() error {
		if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
			return err
		}
		return nil
	}
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	return parseTermuxBattery(out)
}

func parseTermuxBattery(data []byte) ([]*battery.Battery, error) {
	var reading struct {
		Percentage *float64 `json:"percentage"`
		Status     string   `json:"status"`
		Present    *bool    `json:"present"`
	}
	if err := json.Unmarshal(data, &reading); err != nil {
		return nil, err
	}
	if reading.Present != nil && !*reading.Present {
		return nil, errors.New("no battery present")
	}
	if reading.Percentage == nil {
		return nil, errors.New("missing battery percentage")
	}
	pct := *reading.Percentage
	if pct < 0 || pct > 100 {
		return nil, errors.New("battery percentage out of range")
	}
	state := battery.Unknown
	switch strings.ToUpper(strings.TrimSpace(reading.Status)) {
	case "CHARGING":
		state = battery.Charging
	case "DISCHARGING":
		state = battery.Discharging
	case "FULL":
		state = battery.Full
	case "NOT_CHARGING":
		state = battery.Idle
	}
	return []*battery.Battery{{
		Current: pct,
		Full:    100,
		State:   battery.State{Raw: state},
	}}, nil
}
