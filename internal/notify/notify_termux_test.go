package notify

import (
	"slices"
	"testing"
)

func TestNotifyOnAndroidUsesTermuxNotification(t *testing.T) {
	defer restore()()
	goos = "android"
	getenv = func(string) string { return "" }
	rec := &cmdRecorder{known: map[string]bool{"termux-notification": true}}
	rec.install()
	var emitted []string
	emitSeq = func(seq string) error {
		emitted = append(emitted, seq)
		return nil
	}

	Notify(Event{ID: "sess1", Session: "api", Tool: "claude", Kind: Waiting, Dir: "/work/app"})
	calls := rec.calls()
	if len(calls) != 1 || calls[0][0] != "termux-notification" {
		t.Fatalf("calls = %v, want one termux-notification call", calls)
	}
	if !slices.Contains(calls[0], "--id") || !slices.Contains(calls[0], "am-sess1") {
		t.Fatalf("args = %v, want session id flag", calls[0])
	}
	if len(emitted) != 0 {
		t.Fatalf("bell emitted despite termux-notification succeeding: %q", emitted)
	}
}

func TestNotifyOnAndroidFallsBackToBellWithoutTermuxAPI(t *testing.T) {
	defer restore()()
	goos = "android"
	getenv = func(string) string { return "" }
	rec := &cmdRecorder{known: map[string]bool{}}
	rec.install()
	var emitted []string
	emitSeq = func(seq string) error {
		emitted = append(emitted, seq)
		return nil
	}

	Notify(Event{ID: "sess1", Session: "api", Tool: "claude", Kind: Finished})
	if len(emitted) != 1 || emitted[0] != "\a" {
		t.Fatalf("emitted = %q, want bell fallback", emitted)
	}
}
