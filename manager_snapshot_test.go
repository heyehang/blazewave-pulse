package blazewavepulse

import (
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
)

func assertSnapshotMatchesBuckets(t *testing.T, sm *manager, round int) {
	t.Helper()
	snap := sm.sessions()
	all := sm.GetAllSessions()
	if len(snap) != sm.Count() || len(snap) != len(all) {
		t.Fatalf("round %d: snapshot=%d count=%d buckets=%d", round, len(snap), sm.Count(), len(all))
	}
	for _, s := range snap {
		if all[s.key] != s {
			t.Fatalf("round %d: snapshot has %q not in buckets", round, s.key)
		}
	}
}

func TestManagerSnapshotConcurrentPutDelete(t *testing.T) {
	const sessions = 256
	for round := 0; round < 50; round++ {
		sm := newManager(32)
		var wg sync.WaitGroup
		for i := 0; i < sessions; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				sm.Put(fmt.Sprintf("s-%d", i), createMockSession(fmt.Sprintf("s-%d", i)))
			}(i)
		}
		wg.Wait()
		assertSnapshotMatchesBuckets(t, sm, round)

		for i := 0; i < sessions; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				key := fmt.Sprintf("s-%d", i)
				if i%2 == 0 {
					sm.Delete(key)
				} else {
					sm.Put(key, createMockSession(key))
				}
			}(i)
		}
		wg.Wait()
		assertSnapshotMatchesBuckets(t, sm, round)
		if sm.Count() != sessions/2 {
			t.Fatalf("round %d: count=%d", round, sm.Count())
		}
	}
}

func TestManagerSnapshotSeesCompletedPuts(t *testing.T) {
	const sessions = 5000
	sm := newManager(32)
	var done atomic.Int64
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for r := 0; r < 4; r++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				want := done.Load()
				if got := len(sm.sessions()); int64(got) < want {
					t.Errorf("snapshot has %d sessions, %d Puts had completed", got, want)
					return
				}
			}
		}()
	}
	for i := 0; i < sessions; i++ {
		key := fmt.Sprintf("s-%d", i)
		sm.Put(key, createMockSession(key))
		done.Add(1)
	}
	close(stop)
	wg.Wait()
	assertSnapshotMatchesBuckets(t, sm, 0)
}

func TestManagerTagIndexSameKeyRace(t *testing.T) {
	sm := newManager(32)
	var wg sync.WaitGroup
	for i := 0; i < 2000; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			s := createMockSession("k")
			s.tags["room"] = struct{}{}
			sm.Put("k", s)
		}()
		go func() {
			defer wg.Done()
			sm.Delete("k")
		}()
	}
	wg.Wait()

	tagged := sm.taggedSessions([]string{"room"})
	cur, ok := sm.Get("k")
	switch {
	case !ok && len(tagged) != 0:
		t.Fatalf("no session but tag index has %d", len(tagged))
	case ok && (len(tagged) != 1 || tagged[0] != cur):
		t.Fatalf("tag index %v does not match current session", tagged)
	}
	assertSnapshotMatchesBuckets(t, sm, 0)
}
