//go:build load

package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"runtime"
	"strconv"
	"sync"
	"time"

	blazewavepulse "github.com/heyehang/blazewave-pulse/v2"
)

type serverStats struct {
	NowNs        int64  `json:"now_ns"`
	GOMAXPROCS   int    `json:"gomaxprocs"`
	Sessions     int    `json:"sessions"`
	Goroutines   int    `json:"goroutines"`
	FDs          int    `json:"fds"`
	RSSKB        int    `json:"rss_kb"`
	HeapInuse    uint64 `json:"heap_inuse"`
	CPUNs        int64  `json:"cpu_ns"`
	RingFull     uint64 `json:"ring_full"`
	RingGrow     uint64 `json:"ring_grow"`
	WriteErrors  uint64 `json:"write_errors"`
	WriteStalled uint64 `json:"write_stalled"`
}

type runResult struct {
	Rate          int         `json:"rate"`
	Seconds       int         `json:"seconds"`
	Payload       int         `json:"payload"`
	Messages      int         `json:"messages"`
	SessionsStart int         `json:"sessions_start"`
	CPUNs         int64       `json:"cpu_ns"`
	WallNs        int64       `json:"wall_ns"`
	ServerP50Ns   int64       `json:"server_p50_ns"`
	ServerP99Ns   int64       `json:"server_p99_ns"`
	ServerMaxNs   int64       `json:"server_max_ns"`
	DrainP50Ns    int64       `json:"drain_p50_ns"`
	DrainP90Ns    int64       `json:"drain_p90_ns"`
	DrainMaxNs    int64       `json:"drain_max_ns"`
	Drains        int         `json:"drains"`
	After         serverStats `json:"after"`
}

type benchServer struct {
	bwp *blazewavepulse.BlazeWavePulse
	run sync.Mutex
}

func runServer(args []string) error {
	fs := flag.NewFlagSet("server", flag.ExitOnError)
	addr := fs.String("addr", "127.0.0.1:8080", "WebSocket listen address")
	ctl := fs.String("ctl", "127.0.0.1:8081", "control listen address")
	procs := fs.Int("procs", 4, "GOMAXPROCS for the server")
	heartbeat := fs.Duration("heartbeat", 0, "heartbeat interval, 0 disables")
	ring := fs.Int("ring", 8, "initial ring slots per session")
	maxRing := fs.Int("max-ring", 1024, "max ring slots per session")
	_ = fs.Parse(args)

	runtime.GOMAXPROCS(*procs)
	config := blazewavepulse.DefaultConfig()
	config.HeartbeatInterval = *heartbeat
	config.HeartbeatTimeout = 2 * *heartbeat
	config.SessionConfig.RingConfig.RingSize = *ring
	config.SessionConfig.RingConfig.MaxRingSize = *maxRing
	s := &benchServer{bwp: blazewavepulse.NewBlazeWavePulse(config)}
	defer s.bwp.Stop()

	wsLn, err := net.Listen("tcp", *addr)
	if err != nil {
		return err
	}
	ctlLn, err := net.Listen("tcp", *ctl)
	if err != nil {
		return err
	}
	ws := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = s.bwp.HandleRequest(w, r)
	})}
	quit := make(chan struct{})
	var quitOnce sync.Once
	mux := http.NewServeMux()
	mux.HandleFunc("/time", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]int64{"now_ns": time.Now().UnixNano()})
	})
	mux.HandleFunc("/stats", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, s.stats())
	})
	mux.HandleFunc("/run", s.handleRun)
	mux.HandleFunc("/quit", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]bool{"ok": true})
		quitOnce.Do(func() { close(quit) })
	})
	ctlSrv := &http.Server{Handler: mux}
	go func() { _ = ws.Serve(wsLn) }()
	go func() { _ = ctlSrv.Serve(ctlLn) }()
	fmt.Fprintf(os.Stderr, "pulse-bench server ws=%s ctl=%s gomaxprocs=%d heartbeat=%s\n", wsLn.Addr(), ctlLn.Addr(), *procs, *heartbeat)
	<-quit
	_ = ctlSrv.Close()
	_ = ws.Close()
	return nil
}

func (s *benchServer) stats() serverStats {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	st := s.bwp.Stats()
	return serverStats{
		NowNs: time.Now().UnixNano(), GOMAXPROCS: runtime.GOMAXPROCS(0),
		Sessions: s.bwp.GetSessionCount(), Goroutines: runtime.NumGoroutine(), FDs: openFDs(),
		RSSKB: rssKB(), HeapInuse: m.HeapInuse, CPUNs: int64(processCPU()),
		RingFull: st.RingFull, RingGrow: st.RingGrow, WriteErrors: st.WriteErrors, WriteStalled: st.WriteStalled,
	}
}

// handleRun broadcasts at rate for seconds, then waits grace for the last
// writes before closing the timing window. One run at a time.
func (s *benchServer) handleRun(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	rate, _ := strconv.Atoi(q.Get("rate"))
	seconds, _ := strconv.Atoi(q.Get("seconds"))
	payload, _ := strconv.Atoi(q.Get("payload"))
	if payload < 8 {
		payload = 64
	}
	if rate <= 0 || seconds <= 0 {
		http.Error(w, "rate and seconds must be positive", http.StatusBadRequest)
		return
	}
	if !s.run.TryLock() {
		http.Error(w, "a run is in progress", http.StatusConflict)
		return
	}
	defer s.run.Unlock()

	period := time.Second / time.Duration(rate)
	gap := period / 2
	blazewavepulse.TakeOutboundWindow(gap)
	res := runResult{Rate: rate, Seconds: seconds, Payload: payload, Messages: rate * seconds, SessionsStart: s.bwp.GetSessionCount()}
	// Keep about a million raw server samples per run however large it is.
	blazewavepulse.SetOutboundSampleEvery(res.Messages * res.SessionsStart / 1_000_000)
	var drains []time.Duration
	body := make([]byte, payload)
	cpu0, wall0 := processCPU(), time.Now()
	ticker := time.NewTicker(period)
	for seq := 1; seq <= res.Messages; seq++ {
		select {
		case <-ticker.C:
		case <-r.Context().Done():
			ticker.Stop()
			return
		}
		now := time.Now()
		if seq%rate == 0 {
			drains = append(drains, blazewavepulse.FoldOutboundSpans(gap, now.Add(-time.Second).UnixNano())...)
		}
		binary.BigEndian.PutUint64(body, uint64(now.UnixNano()))
		_ = s.bwp.Broadcast(context.Background(), &blazewavepulse.Proto{Version: 1, Operation: 1, Sequence: int32(seq), Body: body})
	}
	ticker.Stop()
	time.Sleep(500 * time.Millisecond)
	res.CPUNs, res.WallNs = int64(processCPU()-cpu0), int64(time.Since(wall0))
	timing, rest := blazewavepulse.TakeOutboundWindow(gap)
	drains = append(drains, rest...)
	res.ServerP50Ns, res.ServerP99Ns, res.ServerMaxNs = int64(timing.TotalP50), int64(timing.TotalP99), int64(timing.TotalMax)
	d := durationsNs(drains)
	res.DrainP50Ns, res.DrainP90Ns, res.DrainMaxNs, res.Drains = int64(at(d, 50, 100)), int64(at(d, 90, 100)), int64(at(d, 100, 100)), len(d)
	res.After = s.stats()
	writeJSON(w, res)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(v); err != nil && !errors.Is(err, http.ErrHandlerTimeout) {
		fmt.Fprintln(os.Stderr, "write response:", err)
	}
}
