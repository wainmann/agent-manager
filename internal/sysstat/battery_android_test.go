//go:build android

package sysstat

import (
	"errors"
	"testing"
	"time"

	"github.com/distatus/battery"
)

func TestParseTermuxBattery(t *testing.T) {
	raw := []byte(`{"present":true,"percentage":81,"status":"CHARGING"}`)
	got, err := parseTermuxBattery(raw)
	if err != nil {
		t.Fatalf("parseTermuxBattery: %v", err)
	}
	if len(got) != 1 || got[0].Current != 81 || got[0].Full != 100 || got[0].State.Raw != battery.Charging {
		t.Fatalf("got = %+v", got)
	}

	rawDischarging := []byte(`{"present":true,"percentage":42,"status":"DISCHARGING"}`)
	got, err = parseTermuxBattery(rawDischarging)
	if err != nil {
		t.Fatalf("parseTermuxBattery discharging: %v", err)
	}
	if got[0].State.Raw != battery.Discharging {
		t.Fatalf("state = %v, want Discharging", got[0].State.Raw)
	}

	if _, err := parseTermuxBattery([]byte(`{"present":false,"percentage":0,"status":"UNKNOWN"}`)); err == nil {
		t.Fatal("expected error when battery is absent")
	}
	if _, err := parseTermuxBattery([]byte(`{"present":true,"status":"DISCHARGING"}`)); err == nil {
		t.Fatal("expected error when percentage is missing")
	}
	if _, err := parseTermuxBattery([]byte(`{"present":true,"percentage":null,"status":"DISCHARGING"}`)); err == nil {
		t.Fatal("expected error when percentage is null")
	}
	gotZero, err := parseTermuxBattery([]byte(`{"present":true,"percentage":0,"status":"DISCHARGING"}`))
	if err != nil || len(gotZero) != 1 || gotZero[0].Current != 0 {
		t.Fatalf("explicit 0%% = %+v, err = %v", gotZero, err)
	}
	if _, err := parseTermuxBattery([]byte(`{"percentage":150,"status":"FULL"}`)); err == nil {
		t.Fatal("expected error when percentage is out of range")
	}
}

func TestCachedAndroidBatteryCachesProbe(t *testing.T) {
	origProbe := androidBatteryProbe
	t.Cleanup(func() {
		androidBatteryProbe = origProbe
		androidBatteryCache.mu.Lock()
		androidBatteryCache.at = time.Time{}
		androidBatteryCache.last = nil
		androidBatteryCache.err = nil
		androidBatteryCache.mu.Unlock()
	})
	androidBatteryCache.mu.Lock()
	androidBatteryCache.at = time.Time{}
	androidBatteryCache.mu.Unlock()

	calls := 0
	androidBatteryProbe = func() ([]*battery.Battery, error) {
		calls++
		return []*battery.Battery{{Current: 75, Full: 100, State: battery.State{Raw: battery.Discharging}}}, nil
	}
	if _, err := cachedAndroidBattery(); err != nil {
		t.Fatal(err)
	}
	if _, err := cachedAndroidBattery(); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("probe called %d times within cache window, want 1", calls)
	}
}

func TestCachedAndroidBatteryCachesProbeError(t *testing.T) {
	origProbe := androidBatteryProbe
	t.Cleanup(func() {
		androidBatteryProbe = origProbe
		androidBatteryCache.mu.Lock()
		androidBatteryCache.at = time.Time{}
		androidBatteryCache.last = nil
		androidBatteryCache.err = nil
		androidBatteryCache.mu.Unlock()
	})
	androidBatteryCache.mu.Lock()
	androidBatteryCache.at = time.Time{}
	androidBatteryCache.mu.Unlock()

	wantErr := errors.New("termux-api unavailable")
	calls := 0
	androidBatteryProbe = func() ([]*battery.Battery, error) {
		calls++
		return nil, wantErr
	}
	if _, err := cachedAndroidBattery(); !errors.Is(err, wantErr) {
		t.Fatalf("first error = %v, want %v", err, wantErr)
	}
	if _, err := cachedAndroidBattery(); !errors.Is(err, wantErr) {
		t.Fatalf("second error = %v, want %v", err, wantErr)
	}
	if calls != 1 {
		t.Fatalf("failing probe called %d times within cache window, want 1", calls)
	}
}
