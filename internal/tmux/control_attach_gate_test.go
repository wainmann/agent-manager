package tmux

import (
	"context"
	"errors"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestAttachNotificationsSafe(t *testing.T) {
	for version, safe := range map[string]bool{
		"3.1c": false, "3.5a": false, "3.6": false, "3.6b": false,
		"3.7": true, "3.7a\n": true, "3.8": true, "4.0": true,
		"next-3.6": false, "next-3.7": true,
		"": false, "master": false, "unknown format": false,
	} {
		want := safe && Binary == "tmux"
		if got := attachNotificationsSafe(version); got != want {
			t.Errorf("attachNotificationsSafe(%q) = %t, want %t", version, got, want)
		}
	}
}

func TestAttachGateBypassKeepsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := enterGateContext(ctx, testSocket, true, true)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled gate = %v, want context.Canceled", err)
	}
}

func TestAttachGateSafeServerBypassesInProcessHandshake(t *testing.T) {
	releaseHandshake, err := enterGateContext(context.Background(), testSocket, true, false)
	if err != nil {
		t.Fatal(err)
	}
	defer releaseHandshake()
	for _, safe := range []bool{false, true} {
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		release, err := enterGateContext(ctx, testSocket, false, safe)
		cancel()
		if safe {
			if err != nil {
				t.Fatal(err)
			}
			release()
		} else if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("legacy gate = %v, want deadline exceeded", err)
		}
	}
}

func TestAttachGateFollowsTheServersVersion(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("psmux control mode is unavailable")
	}
	driver := requireTmux(t)
	id := "versiongate" + strings.ReplaceAll(time.Now().Format("150405.000000"), ".", "")
	if err := driver.Create(id, paneDir(), "cat >/dev/null", nil, 80, 24); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { driver.Kill(id) })
	control, err := driver.OpenControl(id)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = control.Close() })
	version, err := control.Command(`display-message -p "#{version}"`)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	control.PrintedCaptureLeaks(ctx)
	safe := attachNotificationsSafe(version)
	if got := driver.attachProbe.Load().notificationsSafe(); got != safe || control.attachProbe != &driver.attachProbe {
		t.Fatalf("server %q: gate bypass = %t, want %t shared with its driver", version, got, safe)
	}

	operations := []struct {
		name string
		run  func() error
	}{
		{"forked command", func() error { return driver.SendKeys(id, "x") }},
		{"control command", func() error { _, err := control.Command("display-message -p ready"); return err }},
		{"attach and close", func() error {
			other, err := driver.OpenControl(id)
			if err != nil {
				return err
			}
			return other.Close()
		}},
		{"close", control.Close},
	}
	for _, operation := range operations {
		held, release := holdGateInOtherProcess(t, driver)
		if err := <-held; err != nil {
			t.Fatal(err)
		}
		t.Run(operation.name, func(t *testing.T) {
			defer release()
			finished := make(chan error, 1)
			go func() { finished <- operation.run() }()
			if !safe {
				requireHeld(t, finished, "legacy server bypassed the attach gate")
				release()
			}
			select {
			case err := <-finished:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("operation did not finish")
			}
		})
	}
}

func TestAttachGateRechecksAfterTheVerifiedClientExits(t *testing.T) {
	var driver Driver
	first := newFakeServer()
	setProbeSocket(t, first.control)
	first.control.attachProbe = &driver.attachProbe
	first.control.printedCapture = &driver.printedCapture
	first.send("%begin 1 0 0", "%end 1 0 0")
	answer := askPrintedCapture(first.control)
	waitWritten(t, first, "#{version}")
	first.send("%begin 2 1 0", "3.7", "%end 2 1 0")
	<-answer
	if got, want := driver.attachProbe.Load().notificationsSafe(), Binary == "tmux"; got != want {
		t.Fatalf("modern probe = %t, want %t", got, want)
	}
	first.control.abort(errors.New("server exited"))
	if driver.attachProbe.Load().notificationsSafe() {
		t.Fatal("exited server still bypasses the gate")
	}
	second := newFakeServer()
	setProbeSocket(t, second.control)
	second.control.attachProbe = &driver.attachProbe
	second.control.printedCapture = &driver.printedCapture
	second.send("%begin 1 0 0", "%end 1 0 0")
	answer = askPrintedCapture(second.control)
	waitWritten(t, second, "#{version}")
	second.send("%begin 2 1 0", "3.5a", "%end 2 1 0")
	if got, want := <-answer, Binary == "tmux"; got != want {
		t.Fatalf("replacement capture leak = %t, want %t", got, want)
	}
	if driver.attachProbe.Load().notificationsSafe() {
		t.Fatal("older replacement bypasses the gate")
	}
}

func TestAttachGateRechecksAReplacedSocketBeforeItsClientExits(t *testing.T) {
	first := newFakeServer()
	setProbeSocket(t, first.control)
	first.send("%begin 1 0 0", "%end 1 0 0")
	answer := askPrintedCapture(first.control)
	waitWritten(t, first, "#{version}")
	first.send("%begin 2 1 0", "3.7", "%end 2 1 0")
	<-answer
	replacement := first.control.socketFile + ".replacement"
	if err := os.WriteFile(replacement, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(replacement, first.control.socketFile); err != nil {
		t.Fatal(err)
	}
	if first.control.exited() {
		t.Fatal("test requires the old control to stay open")
	}
	if first.control.notificationsSafe() {
		t.Fatal("replaced socket still bypasses the gate")
	}
	answer = askPrintedCapture(first.control)
	waitWritten(t, first, "#{version}\"\ndisplay-message -p \"#{version}")
	first.send("%begin 3 2 0", "3.5a", "%end 3 2 0")
	<-answer
	if first.control.notificationsSafe() {
		t.Fatal("older replacement bypasses the gate")
	}
}

// A platform without a socket file has no replacement to notice, so the
// probe stays valid until its client exits. Windows reaches this path.
func TestAttachProbeWithoutASocketFileLastsUntilItsClientExits(t *testing.T) {
	server := newFakeServer()
	if server.control.socketFile != "" {
		t.Fatal("a parser-only control should have no socket file")
	}
	server.send("%begin 1 0 0", "%end 1 0 0")
	answer := askPrintedCapture(server.control)
	waitWritten(t, server, "#{version}")
	server.send("%begin 2 1 0", "3.7", "%end 2 1 0")
	<-answer
	if got, want := server.control.notificationsSafe(), Binary == "tmux"; got != want {
		t.Fatalf("probe without a socket file = %t, want %t", got, want)
	}
	if got := server.control.PrintedCaptureLeaks(context.Background()); got {
		t.Fatal("tmux 3.7 was read as a server that keeps its captures")
	}
	if asked := strings.Count(server.writes.String(), "#{version}"); asked != 1 {
		t.Fatalf("the server was asked %d times, want once", asked)
	}
	server.control.abort(errors.New("server exited"))
	if server.control.notificationsSafe() {
		t.Fatal("exited client still bypasses the gate")
	}
}
