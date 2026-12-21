package blazewavepulse

import (
	"context"
	"net"
	"net/http"
	"runtime"
	"testing"
	"time"

	"github.com/heyehang/blazewave/v2"
)

func TestStopReclaimsEngineGoroutines(t *testing.T) {
	waitGoroutinesSettle()
	start := runtime.NumGoroutine()
	fallbackBefore := fallbackEngine.main.ready.Load()
	t.Logf("start goroutines=%d fallback_started=%v", start, fallbackBefore)

	run := func(label string) int {
		before := runtime.NumGoroutine()
		bwp := New()
		req, _ := http.NewRequest(http.MethodGet, "/ws", nil)
		config := DefaultConfig().SessionConfig
		for i := 0; i < 8; i++ {
			session := newSessionWithConfig(newMockConn(), req, nil, nil, config, bwp.stats, bwp.engine)
			bwp.manager.Put(session.key, session)
			if err := session.SendBinary(context.Background(), 1, 1, int32(i+1), []byte("leak")); err != nil {
				t.Fatal(err)
			}
		}
		if err := bwp.Broadcast(context.Background(), &Proto{Version: 1, Operation: 1, Sequence: 1, Body: []byte("broadcast")}); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(time.Second)
		for time.Now().Before(deadline) {
			idle := true
			bwp.manager.Range(func(session *Session) bool {
				if session.outbound != nil && session.outbound.Size() > 0 {
					idle = false
					return false
				}
				if session.writeStarted.Load() != 0 {
					idle = false
					return false
				}
				return true
			})
			if idle {
				break
			}
			time.Sleep(2 * time.Millisecond)
		}
		running := runtime.NumGoroutine()
		t.Logf("%s before=%d running goroutines=%d fallback_started=%v", label, before, running, fallbackEngine.main.ready.Load())
		bwp.Stop()
		waitGoroutinesSettle()
		after := runtime.NumGoroutine()
		t.Logf("%s after Stop goroutines=%d fallback_started=%v", label, after, fallbackEngine.main.ready.Load())
		return after
	}

	after1 := run("first")
	after2 := run("second")
	const slack = 12
	if after1 > start+slack {
		t.Fatalf("after first Stop goroutines=%d start=%d", after1, start)
	}
	if after2 > after1+slack {
		t.Fatalf("goroutines accumulated: first=%d second=%d", after1, after2)
	}
	if !fallbackBefore && fallbackEngine.main.ready.Load() {
		t.Fatal("fallbackEngine started on the instance path")
	}
}

func TestStopReclaimsRealConnGoroutines(t *testing.T) {
	for _, tc := range []struct {
		name      string
		heartbeat time.Duration
	}{
		{name: "heartbeat_off", heartbeat: 0},
		{name: "heartbeat_on", heartbeat: time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			waitGoroutinesSettle()
			start := runtime.NumGoroutine()
			first := runRealConnInstance(t, tc.heartbeat, 16)
			second := runRealConnInstance(t, tc.heartbeat, 16)
			t.Logf("start=%d running=%d/%d afterStop=%d/%d", start, first.running, second.running, first.after, second.after)
			const slack = 4
			if first.after > start+slack {
				t.Fatalf("after first Stop goroutines=%d start=%d", first.after, start)
			}
			if second.after > first.after+slack {
				t.Fatalf("goroutines accumulated: first=%d second=%d", first.after, second.after)
			}
		})
	}
}

type realConnRun struct {
	running int
	after   int
}

func runRealConnInstance(t *testing.T, heartbeat time.Duration, conns int) realConnRun {
	t.Helper()
	config := DefaultConfig()
	config.HeartbeatInterval = heartbeat
	config.HeartbeatTimeout = 2 * heartbeat
	bwp := NewBlazeWavePulse(config)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = bwp.HandleRequest(w, r)
	})}
	go func() { _ = srv.Serve(ln) }()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	clients := make([]*blazewave.Conn, 0, conns)
	got := make(chan struct{}, conns)
	for i := 0; i < conns; i++ {
		conn, _, err := blazewave.Dial(ctx, "ws://"+ln.Addr().String()+"/", nil)
		if err != nil {
			t.Fatal(err)
		}
		clients = append(clients, conn)
		go func(conn *blazewave.Conn) {
			first := true
			for {
				if _, _, err := conn.Read(ctx); err != nil {
					return
				}
				if first {
					first = false
					got <- struct{}{}
				}
			}
		}(conn)
	}
	deadline := time.Now().Add(2 * time.Second)
	for bwp.GetSessionCount() < conns && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if n := bwp.GetSessionCount(); n != conns {
		t.Fatalf("sessions=%d want %d", n, conns)
	}
	if err := bwp.Broadcast(ctx, &Proto{Version: 1, Operation: 1, Sequence: 1, Body: []byte("leak")}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < conns; i++ {
		select {
		case <-got:
		case <-ctx.Done():
			t.Fatalf("received %d/%d", i, conns)
		}
	}
	running := runtime.NumGoroutine()
	for _, conn := range clients {
		_ = conn.CloseNow()
	}
	bwp.Stop()
	_ = srv.Close()
	cancel()
	waitGoroutinesSettle()
	return realConnRun{running: running, after: runtime.NumGoroutine()}
}

func waitGoroutinesSettle() {
	prev := runtime.NumGoroutine()
	for i := 0; i < 20; i++ {
		time.Sleep(10 * time.Millisecond)
		n := runtime.NumGoroutine()
		if n <= prev {
			prev = n
			if i > 2 {
				return
			}
			continue
		}
		prev = n
	}
}
