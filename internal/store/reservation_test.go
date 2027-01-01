package store

import (
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// Agents reserving the same path at the same moment are the collision the
// lease exists to report. Each holder opens its own handle on the shared
// database, the way separate processes do, so a conflict read that ran
// before someone else's write would leave both of them believing the path
// was theirs alone.
func TestConcurrentReservationsLeaveOnlyTheFirstHolderUnaware(t *testing.T) {
	const holders, rounds = 8, 20
	path := filepath.Join(t.TempDir(), "test.db")
	stores := make([]*Store, holders)
	for index := range stores {
		st, err := Open(path)
		if err != nil {
			t.Fatalf("Open: %v", err)
		}
		t.Cleanup(func() { st.Close() })
		stores[index] = st
	}

	for round := range rounds {
		pattern := fmt.Sprintf("internal/store/round%d.go", round)
		now := time.Now()
		clashCounts := make([]int, holders)
		failures := make([]error, holders)
		start := make(chan struct{})
		var ready, running sync.WaitGroup
		for index := range stores {
			ready.Add(1)
			running.Add(1)
			go func(index int) {
				defer running.Done()
				ready.Done()
				<-start
				clashes, err := stores[index].Reserve([]Reservation{{
					ID:         fmt.Sprintf("r%d-%d", round, index),
					SessionID:  fmt.Sprintf("s%d", index),
					Pattern:    pattern,
					Mode:       ReservationExclusive,
					AcquiredAt: now,
					ExpiresAt:  now.Add(time.Hour),
				}}, false)
				clashCounts[index], failures[index] = len(clashes), err
			}(index)
		}
		ready.Wait()
		close(start)
		running.Wait()

		unaware := 0
		for index, err := range failures {
			if err != nil {
				t.Fatalf("holder %d: %v", index, err)
			}
			if clashCounts[index] == 0 {
				unaware++
			}
		}
		if unaware != 1 {
			t.Fatalf("round %d: %d of %d holders were never told about the clash; only the one that got there first may miss it",
				round, unaware, holders)
		}
	}
}

// A strict reserve takes nothing at all when one of its paths clashes: the
// free path in the same call is not leased either, and a lease the caller
// already held keeps the note it had instead of being renewed on the way.
func TestStrictReserveTakesNothingWhenAPathClashes(t *testing.T) {
	st := newTestStore(t)
	now := time.Now()
	if _, err := st.Reserve([]Reservation{{
		ID: "held0001", SessionID: "rival", Pattern: "internal/cli/*.go",
		Mode: ReservationExclusive, AcquiredAt: now, ExpiresAt: now.Add(time.Hour),
	}}, false); err != nil {
		t.Fatalf("seed the rival lease: %v", err)
	}
	if _, err := st.Reserve([]Reservation{{
		ID: "mine0001", SessionID: "me", Pattern: "docs/usage.md", Note: "old",
		Mode: ReservationExclusive, AcquiredAt: now, ExpiresAt: now.Add(time.Hour),
	}}, false); err != nil {
		t.Fatalf("seed the caller's lease: %v", err)
	}

	asked := []Reservation{
		{ID: "mine0002", SessionID: "me", Pattern: "docs/usage.md", Note: "new",
			Mode: ReservationExclusive, AcquiredAt: now, ExpiresAt: now.Add(2 * time.Hour)},
		{ID: "mine0003", SessionID: "me", Pattern: "internal/cli/main.go",
			Mode: ReservationExclusive, AcquiredAt: now, ExpiresAt: now.Add(time.Hour)},
	}
	conflicts, err := st.Reserve(asked, true)
	if err != nil {
		t.Fatalf("Reserve strict: %v", err)
	}
	if len(conflicts) != 1 || conflicts[0].ID != "held0001" {
		t.Fatalf("conflicts = %+v, want the rival lease alone", conflicts)
	}
	live, err := st.Reservations(now)
	if err != nil {
		t.Fatalf("Reservations: %v", err)
	}
	if len(live) != 2 {
		t.Fatalf("a refused reserve wrote leases: %+v", live)
	}
	for _, reservation := range live {
		if reservation.SessionID == "me" && (reservation.Note != "old" || reservation.Pattern != "docs/usage.md") {
			t.Fatalf("a refused reserve renewed a held lease: %+v", reservation)
		}
		if reservation.Pattern == "internal/cli/main.go" {
			t.Fatalf("a refused reserve leased a free path: %+v", reservation)
		}
	}

	// Every path free of conflict: the same strict call grants them all.
	free, err := st.Reserve([]Reservation{
		{ID: "mine0004", SessionID: "me", Pattern: "docs/usage.md", Note: "new",
			Mode: ReservationExclusive, AcquiredAt: now, ExpiresAt: now.Add(2 * time.Hour)},
	}, true)
	if err != nil || len(free) != 0 {
		t.Fatalf("strict reserve without a clash = %+v, %v", free, err)
	}
}

// One foreign lease overlapping two of the caller's patterns is one
// holder, not two, so it comes back once.
func TestReserveReportsOneOverlappingLeaseOnce(t *testing.T) {
	st := newTestStore(t)
	now := time.Now()
	if _, err := st.Reserve([]Reservation{{
		ID: "held0001", SessionID: "rival", Pattern: "internal/cli",
		Mode: ReservationExclusive, AcquiredAt: now, ExpiresAt: now.Add(time.Hour),
	}}, false); err != nil {
		t.Fatalf("seed the rival lease: %v", err)
	}
	conflicts, err := st.Reserve([]Reservation{
		{ID: "mine0001", SessionID: "me", Pattern: "internal/*",
			Mode: ReservationExclusive, AcquiredAt: now, ExpiresAt: now.Add(time.Hour)},
		{ID: "mine0002", SessionID: "me", Pattern: "internal/cli",
			Mode: ReservationExclusive, AcquiredAt: now, ExpiresAt: now.Add(time.Hour)},
	}, false)
	if err != nil {
		t.Fatalf("Reserve: %v", err)
	}
	if len(conflicts) != 1 || conflicts[0].ID != "held0001" {
		t.Fatalf("conflicts = %+v, want the rival lease once", conflicts)
	}
}
