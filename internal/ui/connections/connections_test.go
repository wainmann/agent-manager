package connections

import (
	"testing"
	"time"

	remote "github.com/YoanWai/agent-manager/internal/remote/value"
)

var (
	box = remote.Connection{Name: "box", Destination: "me@box"}
	gpu = remote.Connection{Name: "gpu", Destination: "me@gpu"}
)

func TestRepointingAConnectionDropsItsLastRefresh(t *testing.T) {
	var c Connections
	c.SetList([]remote.Connection{box, gpu})
	c.Refreshed("box", c.Gen(), Host{OK: true})
	c.Refreshed("gpu", c.Gen(), Host{OK: true})
	c.SetList([]remote.Connection{{Name: "box", Destination: "me@other"}, gpu})
	if _, seen := c.Host("box"); seen {
		t.Fatal("box kept the refresh of its old destination")
	}
	if _, seen := c.Host("gpu"); !seen {
		t.Fatal("gpu lost its refresh to an edit of box")
	}
}

func TestARefreshForAnEarlierListIsDropped(t *testing.T) {
	var c Connections
	c.SetList([]remote.Connection{box})
	gen := c.Gen()
	c.SetList([]remote.Connection{box})
	if c.Refreshed("box", gen, Host{OK: true}) {
		t.Fatal("a refresh started before the list changed landed")
	}
}

func TestOneRefreshAtATimeAndAFailedHostRests(t *testing.T) {
	var c Connections
	c.SetList([]remote.Connection{box})
	now := time.Now()
	if !c.StartRefresh("box", now) || c.StartRefresh("box", now) {
		t.Fatal("want one refresh in flight")
	}
	if c.StartRefresh("gone", now) {
		t.Fatal("a connection not listed was refreshed")
	}
	c.Refreshed("box", c.Gen(), Host{Err: "box: unreachable over SSH", Failures: 1, Attempted: now})
	if c.StartRefresh("box", now) {
		t.Fatal("a host that just failed was refreshed again at once")
	}
	if !c.StartRefresh("box", now.Add(remote.RetryWait(1))) {
		t.Fatal("a host past its wait was not refreshed")
	}
	if refusal, offline := c.Offline("box"); !offline || refusal != "box: unreachable over SSH" {
		t.Fatalf("offline = %q, %v", refusal, offline)
	}
}

// A host never reached yet is still tried.
func TestAnUnseenHostIsNotOffline(t *testing.T) {
	var c Connections
	c.SetList([]remote.Connection{box})
	if _, offline := c.Offline("box"); offline {
		t.Fatal("a host never refreshed refused calls")
	}
}

func TestAQuietHostIsPolledLessOften(t *testing.T) {
	var c Connections
	c.SetList([]remote.Connection{box})
	now := time.Now()
	idle := Host{OK: true, Sessions: []Session{{ID: "s1", Status: "idle"}}}
	c.StartPoll("box", now)
	c.Refreshed("box", c.Gen(), idle)
	if c.StartPoll("box", now.Add(500*time.Millisecond)) {
		t.Fatal("a host refreshed half a second ago was polled again")
	}
	for _, wait := range []time.Duration{2 * time.Second, 4 * time.Second, 8 * time.Second, 8 * time.Second} {
		if c.StartPoll("box", now.Add(wait-2*time.Second)) {
			t.Fatalf("polled a pass before %v passed", wait)
		}
		now = now.Add(wait)
		if !c.StartPoll("box", now) {
			t.Fatalf("not polled after %v", wait)
		}
		c.Refreshed("box", c.Gen(), idle)
	}
	running := Host{OK: true, Sessions: []Session{{ID: "s1", Status: "running"}}}
	if !c.StartRefresh("box", now) {
		t.Fatal("a refresh after an action waited for the poll")
	}
	c.Refreshed("box", c.Gen(), running)
	if !c.StartPoll("box", now.Add(2*time.Second)) {
		t.Fatal("a host whose rows changed kept the long wait")
	}
}

func TestAQuietHostStaysSlowAcrossAListChange(t *testing.T) {
	var c Connections
	c.SetList([]remote.Connection{box})
	now := time.Now()
	c.Refreshed("box", c.Gen(), Host{OK: true})
	c.SetList([]remote.Connection{box, gpu})
	c.StartPoll("box", now)
	c.Refreshed("box", c.Gen(), Host{OK: true})
	if c.StartPoll("box", now.Add(time.Second)) {
		t.Fatal("a quiet host was polled on every pass after the list changed")
	}
}

func TestAnUnevenPassStillPollsAChangedHostOnTheNextOne(t *testing.T) {
	var c Connections
	c.SetList([]remote.Connection{box})
	start := time.Now()
	c.StartPoll("box", start.Add(600*time.Millisecond))
	c.Refreshed("box", c.Gen(), Host{OK: true})
	if !c.StartPoll("box", start.Add(2100*time.Millisecond)) {
		t.Fatal("a pass 1.5s after the last poll skipped a host whose rows changed")
	}
}
